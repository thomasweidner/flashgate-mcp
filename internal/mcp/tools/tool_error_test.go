package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
)

func errorCategory(err error) filesystemErrorCategory {
	var expected *toolExecutionError
	if errors.As(err, &expected) && expected != nil {
		return expected.category
	}
	return ""
}

func TestRootDiscoveryPreservesSafeFailureClasses(t *testing.T) {
	tests := []struct {
		cause error
		want  filesystemErrorCategory
	}{
		{rootdiscovery.ErrInvalidQuery, "invalid_arguments"},
		{execution.ErrRootNotVisible, "not_found"},
		{resource.ErrLimitExceeded, "limit_exceeded"},
		{audit.ErrUnavailable, "access_denied"},
	}
	for _, test := range tests {
		wrapped := fmt.Errorf("private provider details: %w", test.cause)
		mapped := rootDiscoveryError(wrapped)
		if errorCategory(mapped) != test.want || strings.Contains(mapped.Error(), "private provider details") {
			t.Fatalf("root discovery error for %v = %v, want %s", test.cause, mapped, test.want)
		}
	}
	unexpected := errors.New("unknown discovery failure")
	if got := rootDiscoveryError(unexpected); got != unexpected {
		t.Fatalf("unexpected discovery failure was classified: %v", got)
	}
}

func TestRetainedStateErrorsUseNormalizedToolResults(t *testing.T) {
	for cause, category := range map[error]string{
		execution.ErrInvalidStateReference: "invalid_arguments",
		execution.ErrStateAccessDenied:     "access_denied",
		execution.ErrStateNotFound:         "not_found",
		&execution.RetainedActionError{}:   "operation_failed",
	} {
		registry := NewRegistry()
		requireRegistration(t, registry, &testTool{name: "test_tool", err: fmt.Errorf("private path and hash: %w", cause)})
		result, rpcErr := NewCallHandler(registry).Handle(handlers.Context{}, json.RawMessage(`{"name":"test_tool"}`))
		if rpcErr != nil {
			t.Fatalf("tool error escaped into RPC: %v", rpcErr)
		}
		data, err := json.Marshal(result)
		if err != nil || !strings.Contains(string(data), category) || strings.Contains(string(data), "private path") {
			t.Fatalf("unsafe %s result: %s, %v", category, data, err)
		}
	}
}
func TestRetainedActionProgressProducesSafeToolReceipts(t *testing.T) {
	t.Parallel()
	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := config.BindEffectiveProfile("reader", catalog, capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := execution.NewRuntime("retained-receipt")
	if err != nil {
		t.Fatal(err)
	}
	session, actor, err := execution.BindDirectSTDIO(runtime)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := execution.NewPolicyBinding(runtime, profile)
	if err != nil {
		t.Fatal(err)
	}
	session, err = session.WithPolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	request := func(t *testing.T) execution.Request {
		t.Helper()
		result, err := session.Request(execution.MCP20251125, 4096)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	createKey := execution.OperationKey{Name: "fixture.create", Variant: execution.DefaultVariant}
	useKey := execution.OperationKey{Name: "fixture.deliver", Variant: execution.DefaultVariant}
	contract, err := execution.NewStateContract("job", "receipt-v1", createKey, execution.PrincipalOwned,
		execution.StateActionSpec{Key: useKey})
	if err != nil {
		t.Fatal(err)
	}
	operation, err := catalog.NewOperation(capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	routes := execution.Routes[execution.VariantID]{
		Declarations: []execution.Declaration{
			{Key: createKey, Operation: operation, Creates: contract},
			{Key: useKey, Operation: operation, Uses: contract.Action(useKey)},
		},
		Key: func(command execution.VariantID) execution.OperationKey {
			if command == "create" {
				return createKey
			}
			return useKey
		},
		Resolve: func(context.Context, execution.VariantID) ([]execution.Resource, error) { return nil, nil },
		ResolveState: func(context.Context, execution.VariantID, execution.StateScope) ([]execution.Resource, error) {
			return nil, nil
		},
	}
	private := errors.New("private fixture backend detail")
	effects := 0
	backend := catalogFixtureBackend(func(ctx context.Context, call execution.Invocation[execution.VariantID]) (execution.Completion[string], error) {
		if call.Command() == "cancel" {
			return execution.Completion[string]{}, context.Canceled
		}
		if err := call.AdmitEffect(ctx); err != nil {
			return execution.Completion[string]{}, err
		}
		effects++
		if call.Command() == "uncertain" {
			return execution.Completion[string]{}, private
		}
		return execution.Complete(call.Binding(), "private fixture result"), nil
	})
	dispatcher, err := execution.NewDispatcher(policy, execution.CurrentProcess, routes,
		execution.Registration[execution.VariantID, string]{
			ID: execution.CurrentProcess, Identity: actor, Backend: backend, Operations: routes.OperationKeys(),
		})
	if err != nil {
		t.Fatal(err)
	}
	_, state, err := dispatcher.DispatchRetaining(t.Context(), request(t), "create", nil,
		func(string) execution.StateSubject { return execution.StateSubject{ID: "fixture-subject"} })
	if err != nil || state == nil {
		t.Fatalf("creating retained fixture state: %v", err)
	}
	reference := contract.NewReference()
	for _, test := range []struct {
		command  execution.VariantID
		category string
		effects  int
		releases int
	}{
		{"cancel", "cancelled", 0, 0},
		{"uncertain", "effect_uncertain", 1, 0},
		{"complete", "result_unavailable", 1, 1},
	} {
		t.Run(string(test.command), func(t *testing.T) {
			before, releases := effects, 0
			cause := dispatcher.DispatchRetained(t.Context(), request(t), test.command, reference,
				func(_ context.Context, actual string) (execution.StateLease[execution.VariantID], bool) {
					return execution.StateLease[execution.VariantID]{State: state, Command: test.command,
						Validate: func(context.Context, execution.StateScope) error { return nil },
						Unlock:   func() {},
					}, actual == reference
				}, func(string) error {
					releases++
					return private
				})
			if cause == nil || effects-before != test.effects || releases != test.releases {
				t.Fatalf("retained action progress: effects = %d, releases = %d, error = %v", effects-before, releases, cause)
			}
			registry := NewRegistry()
			requireRegistration(t, registry, &testTool{name: "fixture_tool", err: cause})
			result, rpcErr := NewCallHandler(registry).Handle(handlers.Context{}, json.RawMessage(`{"name":"fixture_tool"}`))
			receipt, ok := result.(protocol.CallToolResult)
			if rpcErr != nil || !ok || !receipt.IsError || len(receipt.Content) != 1 || len(receipt.StructuredContent) != 0 {
				t.Fatalf("expected a safe tool-level retained-action receipt: %v, %v", result, rpcErr)
			}
			block, ok := receipt.Content[0].(protocol.TextContent)
			var fields map[string]string
			if !ok || json.Unmarshal([]byte(block.Text), &fields) != nil || fields["category"] != test.category ||
				len(fields) != 2 || fields["message"] == "" || strings.Contains(block.Text, "private fixture") {
				t.Fatalf("unexpected retained-action receipt for %s: %v", test.command, receipt.Content)
			}
		})
	}
}

func TestExpectedFilesystemErrorsAndRawFailures(t *testing.T) {
	cases := []struct {
		cause    error
		category filesystemErrorCategory
	}{
		{fs.ErrNotFound, categoryNotFound}, {os.ErrNotExist, categoryNotFound},
		{fs.ErrFileExists, categoryAlreadyExists}, {os.ErrExist, categoryAlreadyExists},
		{os.ErrPermission, categoryAccessDenied},
		{fs.ErrPathIsDirectory, categoryUnsupportedPathType}, {fs.ErrPathIsNotDirectory, categoryUnsupportedPathType},
		{fs.ErrCopyDirectoryUnsupported, categoryUnsupportedPathType}, {fs.ErrMoveTypeMismatch, categoryUnsupportedPathType},
		{fs.ErrDirectoryNotEmpty, categoryUnsupportedPathType},
		{fs.ErrCrossVolumeMoveUnsupported, categoryUnsupportedOperation},
		{fs.ErrFileTooLarge, categoryLimitExceeded}, {fs.ErrLimitExceeded, categoryLimitExceeded},
		{fs.ErrInvalidNameEncoding, categoryInvalidTextEncoding},
		{fs.ErrSamePath, categoryInvalidPath}, {fs.ErrMoveIntoSelf, categoryInvalidPath}, {fs.ErrMovePathChanged, categoryInvalidPath},
	}
	for _, tc := range cases {
		raw := fmt.Errorf("private-root OS provider token: %w", tc.cause)
		got := mapFilesystemError(raw)
		if errorCategory(got) != tc.category || strings.Contains(got.Error(), "private-root") {
			t.Fatalf("unsafe mapping: %v", got)
		}
	}
	raw := errors.New("private-root OS provider credential")
	if mapFilesystemError(raw) != raw {
		t.Fatal("unexpected cause must remain internal")
	}
	for _, cause := range []error{raw, fmt.Errorf("wrapped: %w", raw), (*toolExecutionError)(nil), &toolExecutionError{}} {
		registry := NewRegistry()
		requireRegistration(t, registry, &testTool{name: "test_tool", err: cause})
		result, rpcErr := NewCallHandler(registry).Handle(handlers.Context{}, json.RawMessage(`{"name":"test_tool","arguments":{}}`))
		if result != nil || rpcErr == nil || rpcErr.Code != protocol.ErrInternalError || rpcErr.Message != "internal error" {
			t.Fatalf("unsafe internal boundary: %v %#v", result, rpcErr)
		}
	}
}

func TestMutationToolsRefuseAnOversizeReceiptBeforeCallingTheFilesystem(t *testing.T) {
	t.Parallel()
	longPath := strings.Repeat("x", maxMetadataBytes)
	part := strings.Repeat("x", maxMetadataBytes*2/3)
	one := map[string]string{"root_id": "work", "path": longPath}
	two := map[string]string{"source_root_id": "work", "target_root_id": "work", "source": "a" + part, "target": "b" + part}
	for _, test := range []struct {
		name      string
		build     func(fs.FileSystem) Tool
		arguments map[string]string
	}{
		{"mkdir", func(files fs.FileSystem) Tool { return NewCreateDirectoryTool(files) }, one},
		{"delete", func(files fs.FileSystem) Tool { return NewDeletePathTool(files) }, one},
		{"move", func(files fs.FileSystem) Tool { return NewMovePathTool(files) }, two},
		{"copy", func(files fs.FileSystem) Tool { return NewCopyPathTool(files) }, two},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, err := json.Marshal(test.arguments)
			if err != nil {
				t.Fatal(err)
			}
			files := newFakeFileSystem()
			result, err := test.build(files).Execute(t.Context(), raw)
			if errorCategory(err) != "limit_exceeded" || result.prepared != nil || result.variant != "" {
				t.Fatalf("oversize receipt returned a result or the wrong failure: %v", err)
			}
			if files.mkdirPath != "" || files.deletePath != "" || files.moveSource != "" || files.copySource != "" {
				t.Fatal("an oversized receipt reached the filesystem")
			}
		})
	}
}

func TestReadToolWithholdsContentWhenTheBackendExceedsTheRequestedByteCount(t *testing.T) {
	t.Parallel()
	files := newFakeFileSystem()
	files.readContent = []byte("private fixture content")
	registry := NewRegistry()
	requireRegistration(t, registry, NewReadFileTool(files, 32))
	result, rpcErr := NewCallHandler(registry).Handle(handlers.Context{},
		json.RawMessage(`{"name":"read_file","arguments":{"root_id":"work","path":"selected.txt","max_bytes":4}}`))
	receipt, ok := result.(protocol.CallToolResult)
	if rpcErr != nil || !ok || !receipt.IsError || len(receipt.StructuredContent) != 0 || len(receipt.Content) != 1 {
		t.Fatalf("invalid backend result did not produce a safe tool error: %v, %v", result, rpcErr)
	}
	text, ok := receipt.Content[0].(protocol.TextContent)
	var fields map[string]string
	if !ok || json.Unmarshal([]byte(text.Text), &fields) != nil || fields["category"] != "limit_exceeded" ||
		strings.Contains(text.Text, string(files.readContent)) || files.readMaxBytes != 4 {
		t.Fatalf("over-read was not withheld at the requested bound: %v", receipt.Content)
	}
}

func TestFilesystemIOErrorReceiptPreservesPolicyAndEffect(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cause    error
		effect   fs.IOEffect
		category string
		wire     string
	}{
		{"policy_before_effect", os.ErrPermission, fs.IONoEffect, "access_denied", ""},
		{"policy_after_partial_effect", os.ErrPermission, fs.IOPartial, "access_denied", "PARTIAL"},
		{"unconfirmed_effect", errors.New("private I/O detail"), fs.IOUncertain, "effect_uncertain", "UNCERTAIN"},
		{"invalid_effect", os.ErrPermission, fs.IOEffect("invalid"), "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cause := fmt.Errorf("private provider detail: %w", tc.cause)
			mapped := mapFilesystemError(fs.NewIOFailure(tc.effect, false, cause))
			registry := NewRegistry()
			requireRegistration(t, registry, &testTool{name: "test_tool", err: mapped})
			result, rpcErr := NewCallHandler(registry).Handle(handlers.Context{}, json.RawMessage(`{"name":"test_tool"}`))
			if tc.category == "" {
				if result != nil || rpcErr == nil || rpcErr.Code != protocol.ErrInternalError || rpcErr.Message != "internal error" {
					t.Fatalf("invalid effect reached a tool receipt: %v, %v", result, rpcErr)
				}
				return
			}
			receipt, ok := result.(protocol.CallToolResult)
			if rpcErr != nil || !ok || !receipt.IsError || len(receipt.Content) != 1 || len(receipt.StructuredContent) != 0 {
				t.Fatalf("unexpected tool receipt: %v, %v", result, rpcErr)
			}
			block, ok := receipt.Content[0].(protocol.TextContent)
			if !ok || strings.Contains(block.Text, "private") {
				t.Fatalf("unsafe tool content: %v", receipt.Content)
			}
			var fields map[string]string
			if err := json.Unmarshal([]byte(block.Text), &fields); err != nil {
				t.Fatal(err)
			}
			wantFields := 2
			if tc.wire != "" {
				wantFields++
			}
			if len(fields) != wantFields || fields["category"] != tc.category || fields["effect"] != tc.wire || fields["message"] == "" {
				t.Fatalf("unexpected wire fields: %v", fields)
			}
		})
	}
}
