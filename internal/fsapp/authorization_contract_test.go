package fsapp

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

func TestFilesystemAuthorizationDeclarations(t *testing.T) {
	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		t.Fatal(err)
	}
	operations, err := fs.BindOperations(catalog)
	if err != nil {
		t.Fatal(err)
	}
	routes, err := bindRoutes(nil, operations)
	if err != nil {
		t.Fatal(err)
	}
	read := capability.FilesRead
	write := capability.FilesWrite
	type operandRight struct {
		role  execution.OperandRole
		right capability.ID
	}
	type expectation struct {
		rights   []capability.ID
		risk     capability.Risk
		operands []operandRight
	}
	readOne := expectation{[]capability.ID{read}, capability.RiskRead, []operandRight{{execution.Single, read}}}
	writeOne := expectation{[]capability.ID{write}, capability.RiskMutation, []operandRight{{execution.Single, write}}}
	copyPair := expectation{[]capability.ID{read, write}, capability.RiskMutation, []operandRight{{execution.Source, read}, {execution.Target, write}}}
	movePair := expectation{[]capability.ID{write}, capability.RiskMutation, []operandRight{{execution.Source, write}, {execution.Target, write}}}
	want := map[execution.OperationKey]expectation{
		{Name: ListOperation, Variant: execution.DefaultVariant}:   readOne,
		{Name: ReadOperation, Variant: execution.DefaultVariant}:   readOne,
		{Name: StatOperation, Variant: execution.DefaultVariant}:   readOne,
		{Name: WriteOperation, Variant: execution.DefaultVariant}:  writeOne,
		{Name: WriteOperation, Variant: "overwrite"}:               writeOne,
		{Name: MkdirOperation, Variant: execution.DefaultVariant}:  writeOne,
		{Name: DeleteOperation, Variant: execution.DefaultVariant}: writeOne,
		{Name: DeleteOperation, Variant: "recursive"}:              writeOne,
		{Name: CopyOperation, Variant: execution.DefaultVariant}:   copyPair,
		{Name: CopyOperation, Variant: "overwrite"}:                copyPair,
		{Name: MoveOperation, Variant: execution.DefaultVariant}:   movePair,
		{Name: MoveOperation, Variant: "overwrite"}:                movePair,
	}
	for _, declared := range routes.Declarations {
		expected, ok := want[declared.Key]
		if !ok {
			t.Errorf("unexpected or duplicate filesystem declaration %+v", declared.Key)
			continue
		}
		delete(want, declared.Key)
		t.Run(string(declared.Key.Name)+"/"+string(declared.Key.Variant), func(t *testing.T) {
			if !slices.Equal(declared.Operation.Requirement().IDs(), expected.rights) ||
				declared.Operation.Risk() != expected.risk || len(declared.Operands) != len(expected.operands) {
				t.Fatalf("declaration requires rights %v, risk %v and %d operands; want %v, %v and %d",
					declared.Operation.Requirement().IDs(), declared.Operation.Risk(), len(declared.Operands),
					expected.rights, expected.risk, len(expected.operands))
			}
			for i, operand := range declared.Operands {
				right := expected.operands[i]
				if operand.Kind != execution.Filesystem || operand.Role != right.role ||
					!slices.Equal(operand.Requirement.IDs(), []capability.ID{right.right}) {
					t.Errorf("operand %d has kind %q, role %q and rights %v; want filesystem, %q and %q",
						i, operand.Kind, operand.Role, operand.Requirement.IDs(), right.role, right.right)
				}
			}
		})
	}
	for key := range want {
		t.Errorf("missing filesystem declaration %+v", key)
	}
}

func TestFilesystemDirectAuthorizationPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		allowed      bool
	}{
		{"all rights and sufficient ceiling", "base_profile_id='write'\nmax_risk='mutation'\n", true},
		{"partial rights with high ceiling", "base_profile_id='read'\nmax_risk='high'\n", false},
		{"all rights with insufficient ceiling", "base_profile_id='write'\nmax_risk='read'\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source.txt")
			target := filepath.Join(root, "target.txt")
			const value = "authorized-source"
			testconfig.Write(t, source, []byte(value))
			path := filepath.Join(t.TempDir(), "settings.toml")
			testconfig.Write(t, path, []byte("[files]\ndefault_root_id='work'\nwork.path="+strconv.Quote(root)+
				"\nwork.allowed_capabilities=['files.read','files.write']\n[profiles]\n"+tc.config))
			cfg, err := config.Load(config.Source{Role: config.Direct, Path: path})
			if err != nil {
				t.Fatal(err)
			}
			registry, err := roots.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			service, err := NewDirect(registry, cfg.Profile())
			if err != nil {
				t.Fatal(err)
			}
			var calls []execution.OperationKey
			ctx := execution.ObserveOperations(t.Context(), func(key execution.OperationKey) { calls = append(calls, key) })
			direct, err := service.ForRequest(ctx, execution.MCP20251125)
			if err != nil {
				t.Fatal(err)
			}
			err = direct.Copy(fs.Operand{RootID: "work", Path: "source.txt"}, fs.Operand{RootID: "work", Path: "target.txt"}, false)
			if !tc.allowed {
				if !errors.Is(err, fs.ErrRootAccessDenied) || len(calls) != 0 {
					t.Fatalf("denied copy reached execution: %v, %v", err, calls)
				}
				if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("denied copy target exists or cannot be checked: %v", err)
				}
				return
			}
			want := execution.OperationKey{Name: CopyOperation, Variant: execution.DefaultVariant}
			if err != nil || !slices.Equal(calls, []execution.OperationKey{want}) {
				t.Fatalf("admitted copy did not execute its bound operation: %v, %v", err, calls)
			}
			got, err := os.ReadFile(target)
			if err != nil || string(got) != value {
				t.Fatalf("admitted copy did not publish the expected target: %q, %v", got, err)
			}
		})
	}
}
