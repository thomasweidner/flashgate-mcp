package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

type catalogFixtureBackend func(context.Context, execution.Invocation[execution.VariantID]) (execution.Completion[string], error)

func (f catalogFixtureBackend) Execute(ctx context.Context, invocation execution.Invocation[execution.VariantID]) (execution.Completion[string], error) {
	return f(ctx, invocation)
}

type annotatedCatalogTool struct {
	*testTool
	annotations protocol.ToolAnnotations
}

type catalogDiscoveryMetadataKey struct{}

func (tool annotatedCatalogTool) Definition() protocol.Tool {
	definition := tool.testTool.Definition()
	definition.Annotations = tool.annotations
	return definition
}

func TestCatalogRejectsMalformedRegistrations(t *testing.T) {
	bind := func(handlers.Context) (execution.CatalogContext, error) {
		return execution.CatalogContext{}, execution.ErrMismatch
	}
	handle := func(handlers.Context, execution.CatalogInvocation, json.RawMessage) (ToolResult, error) {
		t.Fatal("composition must not invoke a handler")
		return ToolResult{}, nil
	}
	validate := func(*CatalogView) error { return execution.ErrMismatch }
	tool := &testTool{name: "fixture", inputSchema: map[string]any{"type": "object"}}
	key := execution.OperationKey{Name: "fixture.inspect", Variant: execution.DefaultVariant}
	representation := CatalogRepresentation{
		Support: CatalogSupport{
			Revision: execution.MCP20251125, Backend: execution.CurrentProcess,
			Origin: execution.InheritedSTDIO, Platform: runtime.GOOS,
		},
		Metadata: tool, Variants: []execution.OperationKey{key}, Outcomes: []CatalogOutcome{{key, defaultVariant}},
	}
	var absent *testTool
	noMetadata := representation
	noMetadata.Metadata = absent
	noSchema := representation
	noSchema.Metadata = &testTool{name: tool.name}
	invalidSchema := representation
	invalidSchema.Metadata = &testTool{name: tool.name, inputSchema: func() {}}
	wrongName := representation
	wrongName.Support.Revision = execution.MCP20260728
	wrongName.Metadata = &testTool{name: "another_fixture", inputSchema: tool.inputSchema}
	duplicateVariant := representation
	duplicateVariant.Variants = []execution.OperationKey{key, key}
	noOutcomes := representation
	noOutcomes.Outcomes = nil
	wrongOutcome := representation
	wrongOutcome.Outcomes = []CatalogOutcome{{key, "unknown"}}
	duplicateOutcome := representation
	duplicateOutcome.Outcomes = []CatalogOutcome{{key, defaultVariant}, {key, defaultVariant}}
	for _, tc := range []struct {
		name string
		reps []CatalogRepresentation
	}{
		{"empty", nil},
		{"typed nil metadata", []CatalogRepresentation{noMetadata}},
		{"missing input schema", []CatalogRepresentation{noSchema}},
		{"unencodable input schema", []CatalogRepresentation{invalidSchema}},
		{"another name in another revision", []CatalogRepresentation{representation, wrongName}},
		{"duplicate variant", []CatalogRepresentation{duplicateVariant}},
		{"missing outcomes", []CatalogRepresentation{noOutcomes}},
		{"unknown result", []CatalogRepresentation{wrongOutcome}},
		{"duplicate outcome", []CatalogRepresentation{duplicateOutcome}},
		{"duplicate support scope", []CatalogRepresentation{representation, representation}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if catalog, err := NewCatalog(bind, validate, &CatalogTool{Representations: tc.reps, Handle: handle}); err == nil || catalog != nil {
				t.Fatalf("invalid definition produced a catalog: %v", err)
			}
		})
	}
	definition := &CatalogTool{Representations: []CatalogRepresentation{representation}, Handle: handle}
	if _, err := NewCatalog(nil, validate, definition); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("composition accepted a missing request binder: %v", err)
	}
	if _, err := NewCatalog(bind, nil, definition); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("composition accepted a missing activation validator: %v", err)
	}
}

func TestCatalogAdmissionAndInvocationShareExactViews(t *testing.T) {
	testCatalogAdmissionAndInvocation(t, "", protocol.ToolAnnotations{})
}

func TestCatalogRequiresAnOutcomeForEveryDeclaredOperationAndResult(t *testing.T) {
	first := execution.OperationKey{Name: "fixture.inspect", Variant: "first"}
	second := execution.OperationKey{Name: "fixture.inspect", Variant: "second"}
	const alternate = "alternate"
	metadata := &resultTestTool{
		testTool: testTool{name: "fixture_inspect", inputSchema: map[string]any{"type": "object"}},
		contract: metadataContract(defaultVariant, alternate),
	}
	representation := CatalogRepresentation{
		Support: CatalogSupport{Revision: execution.MCP20251125, Backend: execution.CurrentProcess,
			Origin: execution.InheritedSTDIO, Platform: runtime.GOOS},
		Metadata: metadata, Variants: []execution.OperationKey{first, second},
	}
	bind := func(handlers.Context) (execution.CatalogContext, error) {
		t.Fatal("registration entered the request binder")
		return execution.CatalogContext{}, execution.ErrMismatch
	}
	validate := func(*CatalogView) error {
		t.Fatal("registration entered the activation validator")
		return execution.ErrMismatch
	}
	for _, test := range []struct {
		name     string
		outcomes []CatalogOutcome
		want     bool
	}{
		{"operation omitted", []CatalogOutcome{{first, defaultVariant}, {first, alternate}}, false},
		{"result omitted", []CatalogOutcome{{first, defaultVariant}, {second, defaultVariant}}, false},
		{"complete contract", []CatalogOutcome{{first, defaultVariant}, {second, alternate}}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			selected := representation
			selected.Outcomes = test.outcomes
			registry, err := NewCatalog(bind, validate, &CatalogTool{
				Representations: []CatalogRepresentation{selected},
				Handle: func(handlers.Context, execution.CatalogInvocation, json.RawMessage) (ToolResult, error) {
					t.Fatal("registration called the tool handler")
					return ToolResult{}, execution.ErrMismatch
				},
			})
			if test.want {
				if err != nil || registry == nil || !registry.IsCatalog() {
					t.Fatalf("complete tool result contract was denied: %v", err)
				}
			} else if registry != nil || !errors.Is(err, execution.ErrMismatch) {
				t.Fatalf("incomplete tool result contract was admitted: %v", err)
			}
		})
	}
}

func TestCatalogWithholdsItsViewWhenTheTrustedRequestBinderFails(t *testing.T) {
	key := execution.OperationKey{Name: "fixture.inspect", Variant: execution.DefaultVariant}
	metadata := &testTool{name: "fixture_inspect", inputSchema: map[string]any{"type": "object"}}
	bindCalls := 0
	registry, err := NewCatalog(func(handlers.Context) (execution.CatalogContext, error) {
		bindCalls++
		return execution.CatalogContext{}, errors.New("private binder detail")
	}, func(*CatalogView) error {
		t.Error("an unbound view reached the activation validator")
		return nil
	}, &CatalogTool{
		Representations: []CatalogRepresentation{{
			Support: CatalogSupport{Revision: execution.MCP20251125, Backend: execution.CurrentProcess,
				Origin: execution.InheritedSTDIO, Platform: runtime.GOOS},
			Metadata: metadata, Variants: []execution.OperationKey{key}, Outcomes: []CatalogOutcome{{key, defaultVariant}},
		}},
		Handle: func(handlers.Context, execution.CatalogInvocation, json.RawMessage) (ToolResult, error) {
			t.Error("an unbound view reached a tool handler")
			return ToolResult{}, execution.ErrMismatch
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Activate(); !errors.Is(err, execution.ErrMismatch) || bindCalls != 0 {
		t.Fatalf("activation without ingress contexts = %v, binder calls = %d", err, bindCalls)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, test := range []struct {
		name    string
		context context.Context
		want    error
		calls   int
	}{
		{"absent request context", nil, execution.ErrMismatch, 0},
		{"cancelled request context", cancelled, context.Canceled, 0},
		{"trusted binder error", t.Context(), execution.ErrMismatch, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := handlers.Context{Context: test.context, ProtocolVersion: string(execution.MCP20251125)}
			view, err := registry.PrepareView(ctx)
			if view != nil || !errors.Is(err, test.want) || bindCalls != test.calls || len(registry.List()) != 0 {
				t.Fatalf("unbound request exposed a catalog view: %v, binder calls = %d", err, bindCalls)
			}
			if err.Error() != test.want.Error() {
				t.Fatal("catalog view exposed a private binder error")
			}
		})
	}
}

func TestCatalogViewRequiresSupportedRoutesAndDeclaredOperations(t *testing.T) {
	t.Parallel()
	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := config.BindEffectiveProfile("reader", catalog, capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	lifecycle, err := execution.NewRuntime("catalog-support-proof")
	if err != nil {
		t.Fatal(err)
	}
	session, actor, err := execution.BindDirectSTDIO(lifecycle)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := execution.NewPolicyBinding(lifecycle, profile)
	if err != nil {
		t.Fatal(err)
	}
	session, err = session.WithPolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	key := execution.OperationKey{Name: "fixture.inspect", Variant: execution.DefaultVariant}
	operation, err := catalog.NewOperation(capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	routes := execution.Routes[execution.VariantID]{
		Declarations: []execution.Declaration{{Key: key, Operation: operation}},
		Key:          func(execution.VariantID) execution.OperationKey { return key },
		Resolve:      func(context.Context, execution.VariantID) ([]execution.Resource, error) { return nil, nil },
	}
	backend := catalogFixtureBackend(func(context.Context, execution.Invocation[execution.VariantID]) (execution.Completion[string], error) {
		t.Fatal("catalog preparation entered the backend")
		return execution.Completion[string]{}, nil
	})
	dispatcher, err := execution.NewDispatcher(policy, execution.CurrentProcess, routes,
		execution.Registration[execution.VariantID, string]{
			ID: execution.CurrentProcess, Identity: actor, Backend: backend, Operations: routes.OperationKeys(),
		})
	if err != nil {
		t.Fatal(err)
	}
	bind := func(ctx handlers.Context) (execution.CatalogContext, error) {
		request, err := session.Request(execution.Protocol(ctx.ProtocolVersion), 4096)
		if err != nil {
			return execution.CatalogContext{}, err
		}
		return dispatcher.CatalogContext(request)
	}
	metadata := &testTool{name: "fixture_inspect", inputSchema: map[string]any{"type": "object"}}
	for _, test := range []struct {
		name           string
		route          execution.CatalogRouteID
		representation execution.RepresentationID
		key            execution.OperationKey
		count          int
		wantErr        error
	}{
		{"unlinked route", "unlinked", "", key, 0, nil},
		{"unsupported representation", "", "unbound", key, 0, nil},
		{"undeclared operation", "", "", execution.OperationKey{Name: "fixture.unbound", Variant: execution.DefaultVariant}, 0, execution.ErrMismatch},
		{"complete binding", "", "", key, 1, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			registry, err := NewCatalog(bind, func(view *CatalogView) error {
				if len(view.List()) != test.count {
					t.Errorf("activation validated %d tools, want %d", len(view.List()), test.count)
				}
				return nil
			}, &CatalogTool{
				Route: test.route,
				Representations: []CatalogRepresentation{{
					Support: CatalogSupport{Revision: execution.MCP20251125, Backend: execution.CurrentProcess,
						Origin: execution.InheritedSTDIO, Platform: runtime.GOOS, Representation: test.representation},
					Metadata: metadata, Variants: []execution.OperationKey{test.key},
					Outcomes: []CatalogOutcome{{test.key, defaultVariant}},
				}},
				Handle: func(handlers.Context, execution.CatalogInvocation, json.RawMessage) (ToolResult, error) {
					t.Fatal("catalog activation entered the tool handler")
					return ToolResult{}, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := handlers.Context{Context: t.Context(), ProtocolVersion: string(execution.MCP20251125)}
			err = registry.Activate(ctx)
			if !errors.Is(err, test.wantErr) || len(registry.List()) != test.count {
				t.Fatalf("catalog activation = %v, visible tools = %d, want %v and %d",
					err, len(registry.List()), test.wantErr, test.count)
			}
			if _, found := registry.Get(metadata.Name()); found != (test.count == 1) {
				t.Fatal("visible catalog and tool lookup disagree")
			}
		})
	}
}

func TestCatalogAnnotationIndependentAuthorization(t *testing.T) {
	for bits := range 1 << 4 {
		hints := protocol.ToolAnnotations{
			ReadOnlyHint: bits&1 != 0, DestructiveHint: bits&2 != 0,
			IdempotentHint: bits&4 != 0, OpenWorldHint: bits&8 != 0,
		}
		t.Run(fmt.Sprintf("hints-%04b", bits), func(t *testing.T) {
			testCatalogAdmissionAndInvocation(t, "Untrusted authorization claim", hints)
		})
	}
}

func testCatalogAdmissionAndInvocation(t *testing.T, title string, hints protocol.ToolAnnotations) {
	t.Helper()
	const inspect capability.ID = "fixture.inspect"
	reviewed, err := capability.NewCatalog(append(capability.BaseDefinitions(),
		capability.Definition{ID: inspect, Description: "Inspect synthetic data.", MinimumRisk: capability.RiskRead})...)
	if err != nil {
		t.Fatal(err)
	}
	baseOperation, err := reviewed.NewOperation(capability.RiskRead, inspect)
	if err != nil {
		t.Fatal(err)
	}
	highOperation, err := reviewed.NewOperation(capability.RiskHigh, inspect, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	base := execution.OperationKey{Name: "fixture.inspect", Variant: execution.DefaultVariant}
	high := execution.OperationKey{Name: base.Name, Variant: "detail"}
	internal := execution.OperationKey{Name: "fixture.internal", Variant: execution.DefaultVariant}
	var resolutions, backendCalls atomic.Int32
	routes := execution.Routes[execution.VariantID]{
		Declarations: []execution.Declaration{
			{Key: base, Operation: baseOperation}, {Key: high, Operation: highOperation},
			{Key: internal, Operation: baseOperation},
		},
		Key: func(variant execution.VariantID) execution.OperationKey {
			return execution.OperationKey{Name: base.Name, Variant: variant}
		},
		Resolve: func(context.Context, execution.VariantID) ([]execution.Resource, error) {
			resolutions.Add(1)
			return nil, nil
		},
	}
	type fixtureID int
	type fixtureKey struct{}
	runtimes := make(map[fixtureID]func(execution.Protocol) (execution.CatalogContext, error))
	dispatchers := make(map[fixtureID]*execution.Dispatcher[execution.VariantID, string])
	sessions := make(map[fixtureID]execution.Session)
	lifecycle, err := execution.NewRuntime("fixture-generation")
	if err != nil {
		t.Fatal(err)
	}
	for id, settings := range []struct {
		ceiling        capability.Risk
		representation execution.RepresentationID
		grants         []capability.ID
		operations     []execution.OperationKey
	}{
		{capability.RiskRead, "", []capability.ID{inspect}, []execution.OperationKey{base}},
		{capability.RiskHigh, "native", []capability.ID{inspect, capability.FilesRead}, []execution.OperationKey{base, high}},
		{capability.RiskHigh, "native", []capability.ID{inspect, capability.FilesRead}, []execution.OperationKey{base}},
		{capability.RiskRead, "", []capability.ID{capability.FilesRead}, []execution.OperationKey{base}},
		{capability.RiskHigh, "native", []capability.ID{inspect, capability.FilesRead}, []execution.OperationKey{base}},
		{capability.RiskHigh, "native", []capability.ID{inspect}, []execution.OperationKey{base, high}},
		{capability.RiskHigh, "native", []capability.ID{inspect}, []execution.OperationKey{base}},
		{capability.RiskRead, "native", []capability.ID{inspect, capability.FilesRead}, []execution.OperationKey{base, high}},
	} {
		profile, err := config.BindEffectiveProfile("same", reviewed, settings.ceiling, settings.grants...)
		if err != nil {
			t.Fatal(err)
		}
		session, identity, err := execution.BindDirectSTDIO(lifecycle)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := execution.NewPolicyBinding(lifecycle, profile)
		if err != nil {
			t.Fatal(err)
		}
		session, err = session.WithPolicy(policy)
		if err != nil {
			t.Fatal(err)
		}
		backend := catalogFixtureBackend(func(_ context.Context, call execution.Invocation[execution.VariantID]) (execution.Completion[string], error) {
			backendCalls.Add(1)
			binding := call.Binding()
			wantRisk, wantRights := capability.RiskRead, []capability.ID{inspect}
			if call.Command() == high.Variant {
				wantRisk, wantRights = capability.RiskHigh, []capability.ID{capability.FilesRead, inspect}
			}
			if binding.Key().Variant != call.Command() || binding.Key().Name != base.Name ||
				binding.Operation().Risk() != wantRisk || !slices.Equal(binding.Operation().Requirement().IDs(), wantRights) ||
				len(binding.Resources()) != 0 || binding.Backend() != execution.CurrentProcess || binding.EffectiveIdentity() != identity {
				t.Fatalf("typed operation lost its declared rights, risk or scope: %+v", binding.Key())
			}
			return execution.Complete(binding, "synthetic authorized result"), nil
		})
		dispatcher, err := execution.NewDispatcher(policy, execution.CurrentProcess, routes,
			execution.Registration[execution.VariantID, string]{
				ID: execution.CurrentProcess, Identity: identity, Backend: backend,
				Representation: settings.representation, Operations: settings.operations,
			})
		if err != nil {
			t.Fatal(err)
		}
		dispatchers[fixtureID(id)] = dispatcher
		sessions[fixtureID(id)] = session
		runtimes[fixtureID(id)] = func(revision execution.Protocol) (execution.CatalogContext, error) {
			request, err := session.Request(revision, 4096)
			if err != nil {
				return execution.CatalogContext{}, err
			}
			return dispatcher.CatalogContext(request)
		}
	}
	request := func(id fixtureID, revision execution.Protocol) handlers.Context {
		return handlers.Context{Context: context.WithValue(t.Context(), fixtureKey{}, id), ProtocolVersion: string(revision)}
	}
	bind := func(ctx handlers.Context) (execution.CatalogContext, error) {
		id, ok := ctx.Context.Value(fixtureKey{}).(fixtureID)
		if !ok || runtimes[id] == nil {
			return execution.CatalogContext{}, execution.ErrMismatch
		}
		return runtimes[id](execution.Protocol(ctx.ProtocolVersion))
	}
	support := func(revision execution.Protocol, representation execution.RepresentationID) CatalogSupport {
		return CatalogSupport{Revision: revision, Backend: execution.CurrentProcess, Origin: execution.InheritedSTDIO, Platform: runtime.GOOS, Representation: representation}
	}
	inputSchema := map[string]any{"type": "object"}
	metadata := annotatedCatalogTool{&testTool{name: "fixture_inspect", title: title, description: "Current representation", inputSchema: inputSchema}, hints}
	native := annotatedCatalogTool{&testTool{name: metadata.name, title: title, description: "Native adapter representation", inputSchema: inputSchema}, hints}
	newer := annotatedCatalogTool{&testTool{name: metadata.name, title: title, description: "Candidate representation", inputSchema: inputSchema}, hints}
	var calls atomic.Int32
	baseOutcome := []CatalogOutcome{{base, defaultVariant}}
	bothOutcomes := []CatalogOutcome{{base, defaultVariant}, {high, defaultVariant}}
	tool := &CatalogTool{
		Representations: []CatalogRepresentation{
			{Support: support(execution.MCP20251125, ""), Metadata: metadata, Variants: []execution.OperationKey{base, high}, Outcomes: bothOutcomes},
			{Support: support(execution.MCP20251125, "native"), Metadata: native, Variants: []execution.OperationKey{base, high}, Outcomes: bothOutcomes},
			{Support: support(execution.MCP20260728, ""), Metadata: newer, Variants: []execution.OperationKey{base}, Outcomes: baseOutcome},
		},
		Handle: func(ctx handlers.Context, binding execution.CatalogInvocation, args json.RawMessage) (ToolResult, error) {
			if !binding.Allows(base) {
				t.Error("handler received a variant outside its effective view")
			}
			key := base
			if string(args) == `{"detail":true}` {
				key = high
			}
			if !binding.Allows(key) {
				return ToolResult{}, execution.ErrUnsupported
			}
			id, _ := ctx.Context.Value(fixtureKey{}).(fixtureID)
			if _, err := dispatchers[id].Dispatch(ctx.Context, binding.Request(), key.Variant, nil); err != nil {
				return ToolResult{}, err
			}
			calls.Add(1)
			return NewToolResult(defaultVariant, createDirectoryResult{Path: "fixture", Created: true}), nil
		},
	}
	validate := func(view *CatalogView) error {
		if !slices.Contains(view.OperationKeys(metadata.name), base) {
			return execution.ErrMismatch
		}
		return nil
	}
	registry, err := NewCatalog(bind, validate, tool, tool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewCatalog(bind, validate, tool, &CatalogTool{Representations: tool.Representations, Handle: tool.Handle}); err == nil {
		t.Fatal("accepted an independent definition for the same name")
	}
	inputSchema["type"] = "mutated"
	read := request(0, execution.MCP20251125)
	write := request(1, execution.MCP20251125)
	candidate := request(0, execution.MCP20260728)
	limited := request(4, execution.MCP20251125)
	noGrantWithSupport := request(5, execution.MCP20251125)
	noGrantOrSupport := request(6, execution.MCP20251125)
	lowCeiling := request(7, execution.MCP20251125)
	active := []handlers.Context{read, write, candidate, limited, noGrantWithSupport, noGrantOrSupport, lowCeiling}
	for i, ctx := range active {
		view, err := registry.PrepareView(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := []execution.OperationKey{base}
		if i == 1 {
			want = append(want, high)
		}
		if len(view.List()) != 1 || !slices.Equal(view.OperationKeys(metadata.name), want) {
			t.Fatal("wrong authorized operation inventory")
		}
		if got := view.List()[0].Definition(); got.Annotations != hints || got.Title != title {
			t.Fatalf("metadata treatment did not reach discovery: %+v", got)
		}
	}
	if view, err := registry.PrepareView(request(3, execution.MCP20251125)); err != nil || len(view.List()) != 0 {
		t.Fatalf("technical support admitted a tool without its functional grant: %v", err)
	}
	call := NewCallHandler(registry)
	args := json.RawMessage(`{"name":"fixture_inspect"}`)
	if _, rpcErr := call.Handle(read, args); rpcErr == nil {
		t.Fatal("call succeeded before exact view admission")
	}
	if len(registry.List()) != 0 {
		t.Fatal("unadmitted catalog definitions leaked through the registry")
	}
	if _, ok := registry.Get(metadata.name); ok {
		t.Fatal("unadmitted definition could be resolved")
	}
	if err := registry.Activate(read, read); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("duplicate views were admitted: %v", err)
	}
	other, err := NewCatalog(bind, func(*CatalogView) error { return execution.ErrDenied }, tool)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Activate(read); !errors.Is(err, execution.ErrDenied) || len(other.List()) != 0 {
		t.Fatalf("unvalidated composition was admitted: %v", err)
	}
	if err := registry.Activate(active...); err != nil {
		t.Fatal(err)
	}
	readView, _, err := registry.activeView(read)
	if err != nil {
		t.Fatal(err)
	}
	sameView, _, err := registry.activeView(read)
	if err != nil || sameView != readView {
		t.Fatal("an admitted composition did not reuse its immutable view")
	}
	writeView, _, err := registry.activeView(write)
	if err != nil || writeView == readView || writeView.Fingerprint() == readView.Fingerprint() {
		t.Fatal("a different effective operation set shared the content identity or view")
	}
	modernView, _, err := registry.activeView(candidate)
	if err != nil || modernView.Fingerprint() == readView.Fingerprint() ||
		modernView.InstructionFingerprint() == readView.InstructionFingerprint() ||
		modernView.PrivateCache() {
		t.Fatal("generic composition reused another revision or claimed positive freshness")
	}
	if err := registry.Activate(active...); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("a sealed admission could be replaced: %v", err)
	}
	for _, ctx := range []handlers.Context{read, write, candidate, limited} {
		if _, rpcErr := call.Handle(ctx, args); rpcErr != nil {
			t.Fatal(rpcErr)
		}
	}
	if calls.Load() != 4 || resolutions.Load() != 4 || backendCalls.Load() != 4 {
		t.Fatal("direct admitted calls did not reach the bound resolver and backend")
	}
	detail := json.RawMessage(`{"name":"fixture_inspect","arguments":{"detail":true}}`)
	for _, denied := range []struct {
		name string
		ctx  handlers.Context
	}{
		{"missing support", limited},
		{"missing right", noGrantWithSupport},
		{"missing right and support", noGrantOrSupport},
		{"insufficient ceiling", lowCeiling},
	} {
		if result, err := call.Handle(denied.ctx, detail); err == nil || result != nil ||
			calls.Load() != 4 || resolutions.Load() != 4 || backendCalls.Load() != 4 {
			t.Fatalf("optional variant crossed resolution, dispatch or release with %s", denied.name)
		}
	}
	if _, err := call.Handle(write, detail); err != nil || calls.Load() != 5 || resolutions.Load() != 5 || backendCalls.Load() != 5 {
		t.Fatalf("proved optional variant did not reach its selected backend: %v", err)
	}
	stale := request(2, execution.MCP20251125)
	if view, err := registry.PrepareView(stale); err != nil || !slices.Equal(view.OperationKeys(metadata.name), []execution.OperationKey{base}) {
		t.Fatalf("optional operation selected by backend type alone: %v", err)
	}
	if _, rpcErr := call.Handle(stale, args); rpcErr == nil || rpcErr.Code != protocol.ErrInvalidParams {
		t.Fatal("a fresh but unadmitted generation resolved a tool")
	}
	if _, rpcErr := NewListHandler(registry).Handle(stale, nil); rpcErr == nil {
		t.Fatal("an unadmitted generation could read a previous composition")
	}
	currentList, rpcErr := NewListHandler(registry).Handle(read, nil)
	actual, err := json.Marshal(currentList)
	if err != nil || rpcErr != nil || !strings.Contains(string(actual), "Current representation") ||
		!strings.Contains(string(actual), `"type":"object"`) || strings.Contains(string(actual), "mutated") {
		t.Fatalf("discovery lost immutable representation bytes: %s, %v, %v", actual, rpcErr, err)
	}
	if _, err := registry.PrepareView(request(1, execution.MCP20260728)); err != nil {
		t.Fatal(err)
	}
	if _, rpcErr := call.Handle(request(1, execution.MCP20260728), args); rpcErr == nil {
		t.Fatal("unsupported backend and revision resolved a direct call")
	}
	if _, rpcErr := call.Handle(request(3, execution.MCP20251125), args); rpcErr == nil || calls.Load() != 5 {
		t.Fatal("discovery metadata admitted a direct call without its functional grant")
	}
	if title != "" {
		route := mcptest.AuthorizationRoute{
			Operation: routes.Declarations[0].Key, Origin: execution.InheritedSTDIO, Backend: execution.CurrentProcess,
			Protocol: execution.MCP20251125, Delivery: "direct",
		}
		fixture := mcptest.AuthorizationFixture{Route: route}
		for _, scenario := range []struct {
			name     string
			id       fixtureID
			boundary mcptest.AuthorizationBoundary
			want     error
			outcome  string
		}{
			{"bound-grant", 0, mcptest.AuthorizationAllowed, nil, "synthetic authorized result"},
			{"missing-functional-grant", 3, mcptest.AuthorizationDeniedBeforeDispatch, execution.ErrDenied, execution.ErrDenied.Error()},
		} {
			fixture.Required = append(fixture.Required, mcptest.AuthorizationObligation{Name: scenario.name, Boundary: scenario.boundary})
			fixture.Cases = append(fixture.Cases, mcptest.AuthorizationCase{
				Name: scenario.name, Boundary: scenario.boundary, Outcome: scenario.outcome,
				Exercise: func(t *testing.T) mcptest.AuthorizationObservation {
					req, err := sessions[scenario.id].Request(route.Protocol, 4096)
					if err != nil {
						t.Fatal(err)
					}
					var observed mcptest.AuthorizationObservation
					ctx := context.WithValue(t.Context(), catalogDiscoveryMetadataKey{}, metadata.Definition())
					ctx = execution.ObserveOperations(ctx, func(key execution.OperationKey) {
						observed.Operations = append(observed.Operations, key)
					})
					value, err := dispatchers[scenario.id].Dispatch(ctx, req, base.Variant, nil)
					if !errors.Is(err, scenario.want) {
						t.Fatalf("typed dispatch returned %v, want %v", err, scenario.want)
					}
					if scenario.want != nil {
						if value != "" {
							t.Fatal("denied dispatch released a result")
						}
						observed.Denial = err.Error()
					} else {
						observed.Results = []string{value}
					}
					return observed
				},
			})
		}
		if err := mcptest.ValidateAuthorizationMatrix([]mcptest.AuthorizationRoute{route}, nil); err == nil {
			t.Fatal("extension route acquired coverage without a BL-171 fixture")
		}
		mcptest.RunAuthorizationMatrix(t, []mcptest.AuthorizationRoute{route}, []mcptest.AuthorizationFixture{fixture})
	}
	unknown := execution.OperationKey{Name: "fixture.unknown", Variant: execution.DefaultVariant}
	broken := &CatalogTool{
		Handle: tool.Handle, Representations: []CatalogRepresentation{
			{Support: support(execution.MCP20251125, ""), Metadata: metadata,
				Variants: []execution.OperationKey{unknown}, Outcomes: []CatalogOutcome{{unknown, defaultVariant}}},
		},
	}
	invalid, err := NewCatalog(bind, validate, broken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := invalid.PrepareView(read); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("unknown operation acquired an effective view: %v", err)
	}
}
