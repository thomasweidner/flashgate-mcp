package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

func TestRegistryRegisterAndGet(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	tool := &testTool{
		name: "test_tool",
	}

	requireRegistration(t, registry, tool)

	got, ok := registry.Get("test_tool")
	if !ok {
		t.Fatal("expected tool to exist")
	}

	if got != tool {
		t.Fatalf("expected registered tool, got %#v", got)
	}
}

func TestRegistryGetUnknownTool(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()

	got, ok := registry.Get("missing_tool")
	if ok {
		t.Fatal("expected tool not to exist")
	}

	if got != nil {
		t.Fatalf("expected nil tool, got %#v", got)
	}
}

func TestRegistryListReturnsToolsInRegistrationOrder(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()

	first := &testTool{name: "first"}
	second := &testTool{name: "second"}
	third := &testTool{name: "third"}

	requireRegistration(t, registry, first)
	requireRegistration(t, registry, second)
	requireRegistration(t, registry, third)

	list := registry.List()

	if len(list) != 3 {
		t.Fatalf("expected 3 tools, got %d", len(list))
	}

	expected := []Tool{first, second, third}

	for i, tool := range expected {
		if list[i] != tool {
			t.Fatalf("expected tool %d to be %#v, got %#v", i, tool, list[i])
		}
	}
}

func TestRegistryRejectsExistingToolWithoutChangingOrder(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()

	first := &testTool{
		name:        "test_tool",
		description: "first",
	}

	other := &testTool{
		name:        "other_tool",
		description: "other",
	}

	second := &testTool{
		name:        "test_tool",
		description: "second",
	}

	requireRegistration(t, registry, first)
	requireRegistration(t, registry, other)
	if err := registry.Register(second); err == nil {
		t.Fatal("expected conflicting registration to fail")
	}

	got, ok := registry.Get("test_tool")
	if !ok {
		t.Fatal("expected tool to exist")
	}

	if got != first {
		t.Fatalf("expected first tool, got %#v", got)
	}

	list := registry.List()

	if len(list) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(list))
	}

	if list[0] != first {
		t.Fatalf("expected original tool to keep first position, got %#v", list[0])
	}

	if list[1] != other {
		t.Fatalf("expected other tool to remain second, got %#v", list[1])
	}
}

func TestBoundRegistryRequiresTheValidatedCallPath(t *testing.T) {
	registry := NewRegistry()
	metadata := &testTool{name: "fixture"}
	if err := registry.Register(nil); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("empty standalone registration = %v", err)
	}
	if err := registry.RegisterBound(metadata, nil); !errors.Is(err, execution.ErrMismatch) || len(registry.List()) != 0 {
		t.Fatalf("missing bound handler published metadata: %v", err)
	}
	ordinary := createDirectoryResult{Path: "fixture", Created: true}
	calls := 0
	if err := registry.RegisterBound(metadata, func(ctx handlers.Context, args json.RawMessage) (ToolResult, error) {
		calls++
		if ctx.Context == nil || ctx.ProtocolVersion != protocol.ProtocolVersion || string(args) != `{"path":"fixture"}` {
			t.Errorf("bound handler received an unexpected ingress context or arguments: revision = %q", ctx.ProtocolVersion)
		}
		return NewToolResult(defaultVariant, ordinary), nil
	}); err != nil {
		t.Fatal(err)
	}
	visible, ok := registry.Get(metadata.Name())
	if !ok || visible.Name() != metadata.Name() {
		t.Fatal("bound registration did not publish metadata")
	}
	if _, err := visible.Execute(t.Context(), json.RawMessage(`{"path":"fixture"}`)); !errors.Is(err, execution.ErrMismatch) || calls != 0 || metadata.called != 0 {
		t.Fatalf("metadata lookup reached direct execution: %v", err)
	}
	result, rpcErr := NewCallHandler(registry).Handle(handlers.Context{Context: t.Context(), ProtocolVersion: protocol.ProtocolVersion},
		json.RawMessage(`{"name":"fixture","arguments":{"path":"fixture"}}`))
	wire, ok := result.(protocol.CallToolResult)
	if rpcErr != nil || !ok || calls != 1 || metadata.called != 0 {
		t.Fatalf("validated call did not dispatch the bound handler exactly once: %v", rpcErr)
	}
	assertWrappedToolResult(t, wire, ordinary)
}

func TestCallHandlerProjectsUnwrappedBackendCancellationAsASafeToolResult(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		err      error
		category string
	}{
		{"caller cancelled", context.Canceled, "cancelled"},
		{"deadline exhausted", context.DeadlineExceeded, "timed_out"},
	} {
		t.Run(test.name, func(t *testing.T) {
			registry := NewRegistry()
			tool := &testTool{name: "fixture", err: test.err}
			requireRegistration(t, registry, tool)
			value, rpcErr := NewCallHandler(registry).Handle(handlers.Context{Context: t.Context()},
				json.RawMessage(`{"name":"fixture","arguments":{}}`))
			result, ok := value.(protocol.CallToolResult)
			if rpcErr != nil || !ok || !result.IsError || len(result.Content) != 1 ||
				len(result.StructuredContent) != 0 || tool.called != 1 {
				t.Fatalf("backend cancellation failed to produce a safe tool result: %v", rpcErr)
			}
			block, ok := result.Content[0].(protocol.TextContent)
			if !ok {
				t.Fatal("cancellation was published as non-text content")
			}
			var fields map[string]string
			if err := json.Unmarshal([]byte(block.Text), &fields); err != nil ||
				len(fields) != 2 || fields["category"] != test.category || fields["message"] == "" {
				t.Fatalf("cancellation returned the wrong safe result fields: %v, %v", fields, err)
			}
		})
	}
}

func TestCatalogMetadataPreservesAnImmutablePublicDescriptionAndSchema(t *testing.T) {
	t.Parallel()
	source := &testTool{name: "fixture", description: "Fixture description", inputSchema: map[string]any{"type": "object"}}
	frozen, err := snapshotCatalogMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	source.description = "changed"
	source.inputSchema.(map[string]any)["type"] = "array"
	first, ok := frozen.InputSchema().(map[string]any)
	if !ok || first["type"] != "object" || frozen.Description() != "Fixture description" {
		t.Fatal("catalog metadata changed with its source")
	}
	first["type"] = "boolean"
	second, ok := frozen.InputSchema().(map[string]any)
	if !ok || second["type"] != "object" {
		t.Fatal("mutating a readback changed stored catalog metadata")
	}
}

func TestRootDiscoveryMetadataCannotSupplyAnInvocationRoute(t *testing.T) {
	t.Parallel()
	var empty CatalogView
	if _, found := empty.Route("list_roots"); found {
		t.Fatal("an absent catalog entry exposed a route")
	}
	for _, tool := range []Tool{
		NewListRootsTool(nil, execution.Request{}),
		NewGetRootInfoTool(nil, execution.Request{}),
	} {
		if definition := tool.Definition(); definition.Name == "" || definition.InputSchema == nil {
			t.Fatal("definition metadata is required even without an invocation")
		}
		result, err := tool.Execute(t.Context(), json.RawMessage(`{}`))
		if !errors.Is(err, execution.ErrMismatch) || result.prepared != nil {
			t.Fatalf("unbound discovery tool %q released a result or unexpected error: %v", tool.Name(), err)
		}
	}
}

type testTool struct {
	name        string
	title       string
	description string
	inputSchema any
	result      resultObject
	err         error
	called      int
	arguments   json.RawMessage
}

func (t *testTool) Name() string {
	return t.name
}

func (t *testTool) Title() string {
	return t.title
}

func (t *testTool) Description() string {
	return t.description
}

func (t *testTool) InputSchema() any {
	return t.inputSchema
}

func (t *testTool) Definition() protocol.Tool {
	return protocol.Tool{
		Name:        t.name,
		Title:       t.title,
		Description: t.description,
		InputSchema: t.inputSchema,
	}
}

func (t *testTool) ResultContract() ResultContract {
	return metadataContract(defaultVariant)
}

func (t *testTool) Execute(_ context.Context, arguments json.RawMessage) (ToolResult, error) {
	t.called++
	t.arguments = append(json.RawMessage(nil), arguments...)

	if t.err != nil {
		return ToolResult{}, t.err
	}

	return NewToolResult(defaultVariant, t.result), nil
}

func requireRegistration(t testing.TB, registry *Registry, tool Tool) {
	t.Helper()
	if err := registry.Register(tool); err != nil {
		t.Fatal(err)
	}
}
