package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/entry"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/operation"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

type outcomeFixtureFS struct{ fs.FileSystem }

func (outcomeFixtureFS) LimitsForRoot(config.RootID) (resource.Limits, error) {
	return fs.DefaultLimits().ResourceLimits(), nil
}

func (outcomeFixtureFS) Stat(path fs.Operand) (fs.Metadata, error) {
	if path.Path == "absent.txt" {
		return fs.Metadata{}, fs.ErrNotFound
	}
	return fs.Metadata{Name: "fixture"}, nil
}

type outcomeFixtureBackend struct{}

func (outcomeFixtureBackend) Execute(_ context.Context, call execution.Invocation[execution.OperationKey]) (execution.Completion[bool], error) {
	return execution.Complete(call.Binding(), true), nil
}

func TestMCPConformanceConditionalOperationOutcomes(t *testing.T) {
	profile := decodeTestConfig(t, "").Profile()
	run, err := execution.NewRuntime("outcome-fixture")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := execution.NewPolicyBinding(run, profile)
	if err != nil {
		t.Fatal(err)
	}
	session, identity, err := execution.BindDirectSTDIO(run)
	if err != nil {
		t.Fatal(err)
	}
	session, err = session.WithPolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	base := execution.OperationKey{Name: "fixture.lookup", Variant: execution.DefaultVariant}
	optional := execution.OperationKey{Name: base.Name, Variant: "optional"}
	operation, err := profile.Catalog().NewOperation(capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	keys := []execution.OperationKey{base, optional}
	dispatch, err := execution.NewDispatcher(policy, execution.CurrentProcess, execution.Routes[execution.OperationKey]{
		Declarations: []execution.Declaration{{Key: base, Operation: operation}, {Key: optional, Operation: operation}},
		Key:          func(key execution.OperationKey) execution.OperationKey { return key },
		Resolve:      func(context.Context, execution.OperationKey) ([]execution.Resource, error) { return nil, nil },
	}, execution.Registration[execution.OperationKey, bool]{
		ID: execution.CurrentProcess, Identity: identity, Operations: keys, Backend: outcomeFixtureBackend{},
	})
	if err != nil {
		t.Fatal(err)
	}
	required := []tools.CatalogOutcome{
		{Operation: base, Result: "existing"}, {Operation: optional, Result: "existing"}, {Operation: optional, Result: "missing"},
	}
	metadata := tools.NewGetPathInfoTool(outcomeFixtureFS{})
	representation := tools.CatalogRepresentation{
		Support: tools.CatalogSupport{
			Revision: execution.MCP20251125, Backend: execution.CurrentProcess, Origin: execution.InheritedSTDIO, Platform: runtime.GOOS,
		},
		Metadata: metadata, Variants: keys, Outcomes: required,
	}
	makeCase := func(key execution.OperationKey, result, fixture, path string) mcpOperationCase {
		return mcpOperationCase{key: key, variant: result, fixture: fixture, success: mcpSuccessCase{
			arguments: `{"root_id":"work","path":"` + path + `"}`, field: "exists", want: result == "existing",
		}}
	}
	cases := []mcpOperationCase{
		makeCase(base, "existing", "reference", "base.txt"),
		makeCase(optional, "existing", "optional", "option.txt"),
		makeCase(optional, "missing", "optional", "absent.txt"),
		makeCase(optional, "existing", "repeated", "repeated.txt"),
	}
	contract := metadata.ResultContract()
	if err := mcpFixtureCoverage(contract, cases, required); err != nil {
		t.Fatal(err)
	}
	bind := func(ctx handlers.Context) (execution.CatalogContext, error) {
		request, err := session.Request(execution.Protocol(ctx.ProtocolVersion), 4096)
		if err != nil {
			return execution.CatalogContext{}, err
		}
		return dispatch.CatalogContext(request)
	}
	master, err := tools.NewCatalog(bind, func(view *tools.CatalogView) error {
		var rows []wireOperationCase
		for _, fixture := range cases {
			rows = append(rows, fixture.binding())
		}
		return checkOperationCases(view.Outcomes(metadata.Name()), rows, func(wireOperationCase) error { return nil })
	}, &tools.CatalogTool{
		Representations: []tools.CatalogRepresentation{representation},
		Handle: func(ctx handlers.Context, invocation execution.CatalogInvocation, args json.RawMessage) (tools.ToolResult, error) {
			key := optional
			if bytes.Contains(args, []byte("base.txt")) {
				key = base
			}
			if _, err := dispatch.Dispatch(ctx.Context, invocation.Request(), key, nil); err != nil {
				return tools.ToolResult{}, err
			}
			return metadata.Execute(ctx.Context, args)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	legacy := revision.NewPolicy(protocol.ProtocolVersion)
	if err := admitProfileForRevisions(master, legacy); err != nil {
		t.Fatal(err)
	}
	r := createRouterForRevisions("flashgate", "conformance-fixture", master, legacy)
	var budgets activationBudgets
	if err := json.Unmarshal([]byte(wireBudgetManifest), &budgets); err != nil {
		t.Fatal(err)
	}
	budgetName := func(row wireOperationCase) string {
		return "tools/call/get_path_info/" + row.Variant + "/" + row.Fixture
	}
	var measured []wireOperationCase
	for _, fixture := range cases {
		var observed mcpObservedExecution
		result := mcpResultContext(t, observed.context(t.Context()), r, "tools/call",
			`{"name":"get_path_info","arguments":`+fixture.success.arguments+`}`, protocol.ProtocolVersion)
		if err := observed.check(fixture.key, fixture.variant, true); err != nil {
			t.Fatal(err)
		}
		otherKey := base
		if fixture.key == base {
			otherKey = optional
		}
		if observed.check(otherKey, fixture.variant, true) == nil || observed.check(fixture.key, "different", true) == nil {
			t.Fatal("mismatched operation or result was accepted with the same wire bytes")
		}
		row := fixture.binding()
		row.Response = canonicalMCP(t, result)
		measured = append(measured, row)
		budgets.Cases[budgetName(row)] = budgets.Cases["tools/call/get_path_info/"+row.Variant+"/reference"]
	}
	verifyBudget := func(row wireOperationCase) error {
		index := slices.IndexFunc(contract, func(variant tools.ResultVariant) bool { return variant.Name == row.Variant })
		return budgets.check("production/"+protocol.ProtocolVersion+"/read/stdio-lf", budgetName(row), wireVariantBinding(contract[index]), row.Response)
	}
	if err := checkOperationCases(required, measured, verifyBudget); err != nil {
		t.Fatal(err)
	}
	wrong := slices.Clone(measured)
	wrong[2].Operation = wireOperationKey(base)
	for _, rows := range [][]wireOperationCase{measured[:2], wrong, append(slices.Clone(measured), measured[0])} {
		if checkOperationCases(required, rows, verifyBudget) == nil {
			t.Fatal("incomplete, wrong or duplicate outcomes were accepted")
		}
	}
	delete(budgets.Cases, budgetName(measured[2]))
	if checkOperationCases(required, measured, verifyBudget) == nil {
		t.Fatal("an observed outcome without its budget was accepted")
	}
}

func TestEffectiveProfilesOnSTDIO(t *testing.T) {
	for _, tc := range []struct {
		name, settings string
		writable       bool
	}{
		{"default", "[profiles.future]\nallowed_capabilities = ['search.run', 'system.read']\n", false},
		{"explicit read ceiling", "[profiles]\nmax_risk = 'read'\n", false},
		{"builtin write", profileSettings(false), true},
		{"custom write", "[profiles]\nbase_profile_id = 'dev'\n[profiles.dev]\nallowed_capabilities = ['files.write', 'files.read']\n", true},
		{"composed write", "[profiles]\nbase_profile_id = 'read'\nadditional_profile_ids = ['changes']\n[profiles.changes]\nallowed_capabilities = ['files.write']\n", true},
		{"tightened write", "[profiles]\nbase_profile_id = 'write'\nmax_risk = 'read'\n", false},
		{"high ceiling with default grants", "[profiles]\nmax_risk = 'high'\n", false},
		{"high ceiling with write grants", "[profiles]\nbase_profile_id = 'write'\nmax_risk = 'high'\n", true},
	} {
		for _, multiple := range []bool{false, true} {
			variant := "one root"
			if multiple {
				variant = "multiple roots"
			}
			t.Run(tc.name+"/"+variant, func(t *testing.T) {
				root := t.TempDir()
				settings := "work.allowed_capabilities = ['files.read', 'files.write', 'search.run']\n" + tc.settings
				if multiple {
					settings = "second.path = " + quotedConfigPath(t, t.TempDir()) + "\n" + settings
				}
				path := filepath.Join(root, "flashgate.toml")
				document := configDocument(t, root, settings+"[audit]\nenabled = false\n")
				testconfig.Write(t, path, []byte(document))
				testconfig.Write(t, filepath.Join(root, "ordinary.txt"), []byte("ordinary sibling"))
				input := strings.Join([]string{
					`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
					`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_file","arguments":{"root_id":"work","path":"ordinary.txt"}}}`,
					`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_file","arguments":{"root_id":"work","path":"flashgate.toml"}}}`,
					`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"write_file","arguments":{"root_id":"work","path":"created.txt","content":"new"}}}`,
					`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_processes","arguments":{}}}`,
					`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"stop_external_process","arguments":{}}}`,
				}, "\n") + "\n"
				var output, diagnostics bytes.Buffer
				if err := runWithIO(context.Background(), legacySession(strings.NewReader(input)), &output, &diagnostics, defaultBootstrapDependencies(path)); err != nil {
					t.Fatalf("runWithIO failed with error type %T", err)
				}
				responses, err := afterLegacyHandshake(output.Bytes())
				if err != nil {
					t.Fatal(err)
				}
				lines := strings.Split(strings.TrimSpace(string(responses)), "\n")
				if len(lines) != 6 || diagnostics.Len() != 0 {
					t.Fatalf("unexpected STDIO boundaries: %d frames, diagnostics=%q", len(lines), diagnostics.String())
				}
				var discovery struct {
					Result struct{ Tools []protocol.Tool }
				}
				if err := json.Unmarshal([]byte(lines[0]), &discovery); err != nil {
					t.Fatal(err)
				}
				var names []string
				for _, tool := range discovery.Result.Tools {
					names = append(names, tool.Name)
				}
				want := []string{"list_directory", "read_file", "get_path_info"}
				if tc.writable {
					want = append(want, "write_file", "create_directory", "delete_path", "copy_path", "move_path")
				}
				want = append(want, "list_roots", "get_root_info")
				if !slices.Equal(names, want) {
					t.Fatalf("catalog = %v, want %v", names, want)
				}
				if !strings.Contains(lines[1], "ordinary sibling") || !strings.Contains(lines[2], "access_denied") ||
					!strings.Contains(lines[4], `"code":-32602`) || !strings.Contains(lines[5], `"code":-32602`) {
					t.Fatal("unexpected ordinary, configuration or future-tool call result")
				}
				for _, line := range lines {
					assertNoHostPathLeak(t, line)
				}
				created, err := os.ReadFile(filepath.Join(root, "created.txt"))
				if tc.writable {
					if err != nil || string(created) != "new" || !strings.Contains(lines[3], `"written":true`) {
						t.Fatalf("write failed: %s, %v", lines[3], err)
					}
				} else if !errors.Is(err, os.ErrNotExist) || !strings.Contains(lines[3], `"code":-32602`) {
					t.Fatalf("read view accepted a direct mutation: %s, %v", lines[3], err)
				}
			})
		}
	}
}

func TestStartupRejectsUnmeasuredExplicitGrants(t *testing.T) {
	for _, tc := range []struct{ grants, ceiling string }{
		{"[]", ""},
		{"['files.write']", ""},
		{"['files.read', 'search.run']", ""},
		{"['files.read', 'processes.control']", ""},
		{"['files.read', 'processes.control']", "max_risk = 'high'\n"},
		{"['files.read', 'files.write', 'processes.control']", "max_risk = 'high'\n"},
	} {
		path := writeConfig(t, configDocument(t, t.TempDir(), "[profiles]\nbase_profile_id = 'private'\n"+tc.ceiling+"[profiles.private]\nallowed_capabilities = "+tc.grants+"\n"))
		var stdout, stderr bytes.Buffer
		deps := defaultBootstrapDependencies(path)
		exitCode := runMain(context.Background(), nil, &stdout, &stderr, func(ctx context.Context, _ string) error {
			return runWithIO(ctx, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), &stdout, io.Discard, deps)
		})
		if exitCode != 6 || stdout.Len() != 0 || stderr.String() != "flashgate-mcp: startup failed ("+string(config.CategoryInvalidProfile)+")\n" {
			t.Fatalf("unmeasured profile produced exit=%d, stdout=%q, stderr=%q", exitCode, stdout.String(), stderr.String())
		}
	}
}

func TestProfileWireAdmission(t *testing.T) {
	for _, readOnly := range []bool{true, false} {
		registry, _ := effectiveFixtureCatalog(t, readOnly, wireFileLimit, protocol.ProtocolVersion)
		if len(registry.List()) == 0 {
			t.Fatal("admission published an empty fixture catalog")
		}
	}
}

func TestProfileWireRejectsCatalogFieldOverflowWithValidEnvelopeBudget(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		version  string
		profile  string
		readOnly bool
	}{
		{protocol.ProtocolVersion, "read", true},
		{string(execution.MCP20260728), "write", false},
	} {
		t.Run(test.version, func(t *testing.T) {
			_, view := effectiveFixtureCatalog(t, test.readOnly, wireFileLimit, test.version)
			fixture, err := profileWireFixtures.ReadFile("testdata/mcp/" + test.version + "-" + test.profile + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var budgets activationBudgets
			if err := json.Unmarshal([]byte(wireBudgetManifest), &budgets); err != nil {
				t.Fatal(err)
			}
			class := "catalog-" + test.profile
			entry := budgets.Classes[class]
			if entry.Catalog == nil || entry.Catalog.MaxNameBytes <= 1 {
				t.Fatal("fixture has no measured tool-name budget")
			}
			entry.Catalog.MaxNameBytes = 1
			budgets.Classes[class] = entry
			data, err := json.Marshal(budgets)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkProfileWire(view, test.version, test.profile, fixture, data); err == nil ||
				!strings.Contains(err.Error(), "catalog name bytes") {
				t.Fatalf("profile activation accepted a catalog above its aggregate name budget: %v", err)
			}
		})
	}
}

func TestProfileWireRejectsMissingAndOverBudgetBindings(t *testing.T) {
	const name = "read"
	const path = "production/" + protocol.ProtocolVersion + "/" + name + "/stdio-lf"
	_, view := effectiveFixtureCatalog(t, true, wireFileLimit, protocol.ProtocolVersion)
	fixture, err := profileWireFixtures.ReadFile("testdata/mcp/" + protocol.ProtocolVersion + "-" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, want string
		mutate     func(*activationBudgets, *wireSnapshot)
	}{
		{"missing executable path", "missing profile wire path", func(b *activationBudgets, _ *wireSnapshot) { delete(b.Paths, path) }},
		{"missing entry case", "missing profile wire case", func(b *activationBudgets, _ *wireSnapshot) { delete(b.Cases, "initialize///entry") }},
		{"missing call fixture", "missing profile wire case", func(_ *activationBudgets, s *wireSnapshot) { delete(s.Calls["read_file"], "success") }},
		{"stale revision", "invalid profile wire binding", func(_ *activationBudgets, s *wireSnapshot) { s.Revision = "unknown" }},
		{"wrong catalog class", "catalog budget class differs", func(b *activationBudgets, _ *wireSnapshot) {
			key := "tools/list///" + name
			entry := b.Cases[key]
			entry.Class = "catalog-write"
			b.Cases[key] = entry
		}},
		{"missing operation inventory", "operation fixture inventory", func(_ *activationBudgets, s *wireSnapshot) { delete(s.OperationCases, "read_file") }},
		{"stale operation variant", "invalid or duplicate operation fixture", func(_ *activationBudgets, s *wireSnapshot) {
			s.OperationCases["read_file"][0].Operation = "filesystem.read/stale"
		}},
		{"wrong operation result", "invalid or duplicate operation fixture", func(_ *activationBudgets, s *wireSnapshot) {
			s.OperationCases["read_file"][0].Variant = "wrong"
		}},
		{"catalog oversize", "over-budget profile wire case", func(b *activationBudgets, _ *wireSnapshot) {
			class := b.Cases["tools/list///"+name].Class
			budget := b.Classes[class]
			budget.MaxResult = 1
			b.Classes[class] = budget
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var budgets activationBudgets
			var snapshot wireSnapshot
			if err := json.Unmarshal([]byte(wireBudgetManifest), &budgets); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(fixture, &snapshot); err != nil {
				t.Fatal(err)
			}
			tc.mutate(&budgets, &snapshot)
			budgetBytes, _ := json.Marshal(budgets)
			fixtureBytes, _ := json.Marshal(snapshot)
			if err := checkProfileWire(view, protocol.ProtocolVersion, name, fixtureBytes, budgetBytes); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestProfileWireRejectsInconsistentEffectiveFixtures(t *testing.T) {
	const profile = "read"
	const version = protocol.ProtocolVersion
	_, view := effectiveFixtureCatalog(t, true, wireFileLimit, version)
	fixture, err := profileWireFixtures.ReadFile("testdata/mcp/" + version + "-" + profile + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkProfileWire(view, "unbound", profile, fixture, []byte(wireBudgetManifest)); err == nil ||
		err.Error() != "wire binding differs from the effective composition" {
		t.Fatalf("mismatched composition returned %v", err)
	}
	for _, test := range []struct {
		name, want string
		change     func(*testing.T, *activationBudgets, *wireSnapshot)
	}{
		{"missing entry instruction limit", "missing exact entry instruction and wire limit binding", func(_ *testing.T, b *activationBudgets, _ *wireSnapshot) {
			class := b.Cases["initialize///entry"].Class
			entry := b.Classes[class]
			entry.Instructions = nil
			b.Classes[class] = entry
		}},
		{"stale entry instructions", "entry instruction snapshot differs from its independent fixtures", func(_ *testing.T, _ *activationBudgets, s *wireSnapshot) {
			s.Entry = json.RawMessage(`{"instructions":"Obsolete instructions."}`)
		}},
		{"missing catalog field limits", "missing catalog field limits", func(_ *testing.T, b *activationBudgets, _ *wireSnapshot) {
			entry := b.Classes["catalog-read"]
			entry.Catalog = nil
			b.Classes["catalog-read"] = entry
		}},
		{"missing result inventory", "profile catalog or fixture inventory differs", func(_ *testing.T, _ *activationBudgets, s *wireSnapshot) {
			delete(s.Calls, "read_file")
		}},
		{"unmeasured tool definition", "unmeasured tool definition", func(t *testing.T, _ *activationBudgets, s *wireSnapshot) {
			var listing struct {
				Tools []protocol.Tool `json:"tools"`
			}
			if err := json.Unmarshal(s.ToolsList, &listing); err != nil || len(listing.Tools) == 0 {
				t.Fatalf("load fixture catalog: %v", err)
			}
			listing.Tools[0].Description = "Changed."
			data, err := json.Marshal(listing)
			if err != nil {
				t.Fatal(err)
			}
			s.ToolsList = data
		}},
		{"duplicate reference response", "duplicate reference response", func(t *testing.T, _ *activationBudgets, s *wireSnapshot) {
			rows := s.OperationCases["read_file"]
			for i := range rows {
				if rows[i].Fixture == "reference" {
					rows[i].Response = json.RawMessage("{}")
					return
				}
			}
			t.Fatal("read_file fixture has no reference response")
		}},
		{"extra unbound result", "incomplete profile result fixtures", func(_ *testing.T, _ *activationBudgets, s *wireSnapshot) {
			s.Calls["read_file"]["unbound"] = json.RawMessage("{}")
		}},
		{"invalid denial result", "invalid profile result fixture tools/call/read_file/error/denied", func(_ *testing.T, _ *activationBudgets, s *wireSnapshot) {
			s.Calls["read_file"]["denied"] = json.RawMessage("[]")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var budgets activationBudgets
			var snapshot wireSnapshot
			if err := json.Unmarshal([]byte(wireBudgetManifest), &budgets); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(fixture, &snapshot); err != nil {
				t.Fatal(err)
			}
			test.change(t, &budgets, &snapshot)
			budgetBytes, err := json.Marshal(budgets)
			if err != nil {
				t.Fatal(err)
			}
			fixtureBytes, err := json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkProfileWire(view, version, profile, fixtureBytes, budgetBytes); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("profile wire check returned %v, want %q", err, test.want)
			}
		})
	}
}

func TestProfileInstructionFixtureRejectsInvalidClauses(t *testing.T) {
	for _, test := range []struct {
		name, want string
		change     func([]map[string]any) []map[string]any
	}{
		{"missing clause", "invalid entry instruction fixture inventory", func(clauses []map[string]any) []map[string]any {
			return clauses[:len(clauses)-1]
		}},
		{"duplicate text", "invalid or duplicate entry instruction fixture", func(clauses []map[string]any) []map[string]any {
			clauses[1]["text"] = clauses[0]["text"]
			return clauses
		}},
		{"unbound conditional clause", "invalid or duplicate entry instruction fixture", func(clauses []map[string]any) []map[string]any {
			delete(clauses[1], "all")
			delete(clauses[1], "any")
			return clauses
		}},
		{"oversize projection", "entry instructions exceed their fixture budget", func(clauses []map[string]any) []map[string]any {
			clauses[0]["text"] = strings.Repeat("x", entry.MaxInstructionBytes+1)
			return clauses
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var clauses []map[string]any
			if err := json.Unmarshal(instructionClauseFixture, &clauses); err != nil || len(clauses) != 23 {
				t.Fatalf("load original instruction clauses: %v", err)
			}
			data, err := json.Marshal(test.change(clauses))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := expectedProfileInstructions(data, wireCatalogFixture{}, nil); err == nil || err.Error() != test.want {
				t.Fatalf("instruction fixture check returned %v, want %q", err, test.want)
			}
		})
	}
}

func TestProfileInstructionProjectionRequiresOperationFixtures(t *testing.T) {
	catalog := wireCatalogFixture{Tools: []protocol.Tool{{Name: "read_file"}}}
	for _, test := range []struct {
		name, want string
		cases      map[string][]wireOperationCase
	}{
		{"missing operation", "missing base operation fixtures", nil},
		{"malformed variant", "invalid base operation identity", map[string][]wireOperationCase{
			"read_file": {{Operation: "filesystem.read/invalid/variant"}},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := projectWireCatalog(catalog, test.cases, operation.Selection{}); err == nil || err.Error() != test.want {
				t.Fatalf("operation fixture projection returned %v, want %q", err, test.want)
			}
		})
	}
}
