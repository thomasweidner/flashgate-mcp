package execution_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/runtimecheck"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

type syntheticBackend[C, R any] struct {
	value   R
	effects *atomic.Int32
}

func (b syntheticBackend[C, R]) Execute(_ context.Context, invocation execution.Invocation[C]) (execution.Completion[R], error) {
	b.effects.Add(1)
	return execution.Complete(invocation.Binding(), b.value), nil
}

func TestSharedCoreUsesAdapterComposition(t *testing.T) {
	const feature runtimecheck.ComponentID = "fixture-component"
	key := execution.OperationKey{Name: "fixture.verify", Variant: execution.DefaultVariant}
	owner, err := execution.NewRuntime("shared-diagnostic-generation")
	if err != nil {
		t.Fatal(err)
	}
	var effects atomic.Int32
	type ingress struct {
		runtime   runtimecheck.Runtime
		component runtimecheck.Component
	}
	bind := func(principal execution.PrincipalID, backend execution.BackendID, role config.Role, profile string) ingress {
		t.Helper()
		source := filepath.Join(t.TempDir(), "check.toml")
		testconfig.Write(t, source, fmt.Appendf(nil, "[files]\ndefault_root_id = 'first'\nfirst.path = %q\n[profiles]\nbase_profile_id = %q\n", t.TempDir(), profile))
		load := func() (config.Config, error) {
			return config.Load(config.Source{Role: role, Path: source, LocalStorageOnly: true})
		}
		cfg, err := load()
		if err != nil {
			t.Fatal(err)
		}
		session, err := execution.BindCatalogFixtureSession(owner, principal, execution.InheritedSTDIO, nil)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := execution.NewPolicyBinding(owner, cfg.Profile())
		if err != nil {
			t.Fatal(err)
		}
		session, err = session.WithPolicy(policy)
		if err != nil {
			t.Fatal(err)
		}
		operation, err := cfg.Profile().Catalog().NewOperation(capability.RiskMutation, capability.FilesWrite)
		if err != nil {
			t.Fatal(err)
		}
		routes := execution.Routes[execution.OperationKey]{
			Declarations: []execution.Declaration{{Key: key, Operation: operation}},
			Key:          func(key execution.OperationKey) execution.OperationKey { return key },
			Resolve:      func(context.Context, execution.OperationKey) ([]execution.Resource, error) { return nil, nil },
		}
		dispatch, err := execution.NewDispatcher(policy, backend, routes, execution.Registration[execution.OperationKey, string]{
			ID: backend, Identity: execution.Identity{Account: principal, Binding: "fixture-effective"},
			Operations: []execution.OperationKey{key}, Backend: syntheticBackend[execution.OperationKey, string]{"verified", &effects},
		})
		if err != nil {
			t.Fatal(err)
		}
		binding, err := dispatch.BindDiagnostic(session)
		if err != nil {
			t.Fatal(err)
		}
		request, err := session.DiagnosticRequest(512)
		if err != nil || request.Caller().ID() != principal {
			t.Fatalf("fixture caller has wrong identity: %v", err)
		}
		component := runtimecheck.Component{ID: feature, Binding: binding,
			Observe: func(ctx context.Context) runtimecheck.Observation {
				observed := runtimecheck.Observation{Support: "supported"}
				if dispatch.CheckDiagnosticAdmission(ctx, request, key) == nil {
					observed.Allowed++
				} else {
					observed.Denied++
				}
				return observed
			},
			Probe: func(ctx context.Context) runtimecheck.ProbeResult {
				value, err := dispatch.Dispatch(ctx, request, key, nil)
				if err != nil {
					return runtimecheck.ProbeResult{Code: "denied"}
				}
				return runtimecheck.ProbeResult{Code: "ok", Checked: true, Detail: value}
			},
		}
		return ingress{component: component, runtime: runtimecheck.Runtime{Role: role, Configuration: load,
			RootError: func(err error) error { t.Fatalf("root binding failed: %v", err); return err },
			Compose: func(_ *roots.Registry, _ config.Config, _ runtimecheck.ComponentID) (runtimecheck.Composition, func(), error) {
				return runtimecheck.Composition{Binding: binding, Components: []runtimecheck.Component{component}}, nil, nil
			}}}
	}
	reader := bind("fixture-reader", execution.ServiceAccount, config.SystemService, "read")
	writer := bind("fixture-writer", execution.UserWorker, config.UserHost, "write")
	for _, ctx := range []struct {
		adapter                ingress
		backend                execution.BackendID
		allowed, denied        int
		outcome, probe, result string
	}{
		{reader, execution.ServiceAccount, 0, 1, "denied", "not_checked", ""},
		{writer, execution.UserWorker, 1, 0, "ok", "checked", "verified"},
	} {
		before := effects.Load()
		passive := runtimecheck.Run(t.Context(), "", ctx.adapter.runtime)
		finding := passive.Components[feature]
		if passive.Code != "ok" || passive.Backend != ctx.backend || finding.Support != "supported" ||
			finding.Allowed != ctx.allowed || finding.Denied != ctx.denied || finding.Probe != "not_checked" ||
			finding.Detail != nil || effects.Load() != before {
			t.Fatalf("unexpected passive component: %+v", passive)
		}
		active := runtimecheck.Run(t.Context(), feature, ctx.adapter.runtime)
		finding = active.Components[feature]
		detail, _ := finding.Detail.(string)
		if active.Code != ctx.outcome || finding.Probe != ctx.probe || detail != ctx.result || effects.Load() != before+int32(ctx.allowed) {
			t.Fatalf("unexpected active component: %+v", active)
		}
	}
	readerRuntime := reader.runtime
	foreign := writer.component
	foreign.ID = "fixture-foreign"
	readerRuntime.Compose = func(*roots.Registry, config.Config, runtimecheck.ComponentID) (runtimecheck.Composition, func(), error) {
		return runtimecheck.Composition{Binding: reader.component.Binding, Components: []runtimecheck.Component{reader.component, foreign}}, nil, nil
	}
	if report := runtimecheck.Run(t.Context(), foreign.ID, readerRuntime); report.Code != "startup_failed" ||
		len(report.Components) != 0 || effects.Load() != 1 {
		t.Fatalf("a foreign ingress component crossed the caller binding: %+v", report)
	}
}

type syntheticStatFilesystem struct{ fs.FileSystem }

func (syntheticStatFilesystem) Stat(fs.Operand) (fs.Metadata, error) {
	return fs.Metadata{Name: "fixture"}, nil
}

func (syntheticStatFilesystem) Write(path fs.Operand, _ []byte, _ bool) error {
	return path.AdmitEffect()
}

func (syntheticStatFilesystem) LimitsForRoot(config.RootID) (resource.Limits, error) {
	return fs.DefaultLimits().ResourceLimits(), nil
}

func TestBL110IndependentPrincipalsUseOneEffectiveMaster(t *testing.T) {
	const generation = "shared-generation"
	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		t.Fatal(err)
	}
	readKey := execution.OperationKey{Name: "fixture.observe", Variant: execution.DefaultVariant}
	optionalKey := execution.OperationKey{Name: readKey.Name, Variant: "optional"}
	writeKey := execution.OperationKey{Name: "fixture.change", Variant: execution.DefaultVariant}
	alternateChangeKey := execution.OperationKey{Name: writeKey.Name, Variant: "alternate"}
	changeVariants := []execution.OperationKey{writeKey, alternateChangeKey}
	const changeRepresentation execution.RepresentationID = "fixture-native"
	readOperation, err := catalog.NewOperation(capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	writeOperation, err := catalog.NewOperation(capability.RiskMutation, capability.FilesRead, capability.FilesWrite)
	if err != nil {
		t.Fatal(err)
	}
	definitions, err := execution.BindDeclarations(catalog,
		execution.Declaration{Key: readKey, Operation: readOperation},
		execution.Declaration{Key: optionalKey, Operation: readOperation},
		execution.Declaration{Key: writeKey, Operation: writeOperation},
		execution.Declaration{Key: alternateChangeKey, Operation: writeOperation})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := execution.NewRuntime(generation)
	if err != nil {
		t.Fatal(err)
	}
	recorder, auditRecords := execution.NewCatalogFixtureRecorder(t, "multi-route-fixture")
	auditing, err := execution.BindAuditing(recorder, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	type changeCommand struct{ key execution.OperationKey }
	type subject struct {
		session    execution.Session
		policy     *execution.PolicyBinding
		dispatcher *execution.Dispatcher[execution.OperationKey, struct{}]
		change     *execution.Dispatcher[changeCommand, string]
		decoy      *execution.Dispatcher[execution.OperationKey, struct{}]
		catalog    *execution.CatalogRoutes
	}
	subjects := make(map[execution.PrincipalID]subject)
	var readEffects, writeEffects, wrongEffects, wrongResolutions atomic.Int32
	for i, id := range []execution.PrincipalID{"fixture-reader", "fixture-writer", "fixture-unadmitted"} {
		grants := []capability.ID{capability.FilesRead}
		ceiling := capability.RiskRead
		if i == 1 {
			grants = append(grants, capability.FilesWrite)
			ceiling = capability.RiskMutation
		}
		profile, err := config.BindEffectiveProfile("same", catalog, ceiling, grants...)
		if err != nil {
			t.Fatal(err)
		}
		session, err := execution.BindCatalogFixtureSession(owner, id, execution.InheritedSTDIO, nil)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := execution.NewPolicyBinding(owner, profile)
		if err != nil {
			t.Fatal(err)
		}
		session, err = session.WithPolicy(policy)
		if err != nil {
			t.Fatal(err)
		}
		readRoutes := execution.Routes[execution.OperationKey]{
			Shared:  definitions,
			Key:     func(key execution.OperationKey) execution.OperationKey { return key },
			Resolve: func(context.Context, execution.OperationKey) ([]execution.Resource, error) { return nil, nil },
			Audit:   auditing,
		}
		registeredRead := execution.Registration[execution.OperationKey, struct{}]{
			ID: execution.CurrentProcess, Identity: execution.Identity{Account: "fixture-operator", Binding: "shared"},
			Backend: syntheticBackend[execution.OperationKey, struct{}]{effects: &readEffects}, Operations: []execution.OperationKey{readKey},
		}
		dispatcher, err := execution.NewDispatcher(policy, execution.CurrentProcess, readRoutes, registeredRead)
		if err != nil {
			t.Fatal(err)
		}
		change, err := execution.NewDispatcher(policy, execution.CurrentProcess, execution.Routes[changeCommand]{
			Shared:  definitions,
			Key:     func(command changeCommand) execution.OperationKey { return command.key },
			Resolve: func(context.Context, changeCommand) ([]execution.Resource, error) { return nil, nil },
			Audit:   auditing,
		}, execution.Registration[changeCommand, string]{
			ID: execution.CurrentProcess, Identity: registeredRead.Identity, Operations: changeVariants,
			Representation: changeRepresentation,
			Backend:        syntheticBackend[changeCommand, string]{value: "changed", effects: &writeEffects},
		})
		if err != nil {
			t.Fatal(err)
		}
		readRoutes.Resolve = func(context.Context, execution.OperationKey) ([]execution.Resource, error) {
			wrongResolutions.Add(1)
			return nil, nil
		}
		registeredRead.Backend = syntheticBackend[execution.OperationKey, struct{}]{effects: &wrongEffects}
		registeredRead.Operations = []execution.OperationKey{readKey, optionalKey}
		decoy, err := execution.NewDispatcher(policy, execution.CurrentProcess, readRoutes, registeredRead)
		if err != nil {
			t.Fatal(err)
		}
		routes := map[execution.CatalogRouteID]execution.CatalogRoute{"inspect": dispatcher.CatalogRoute(), "change": change.CatalogRoute()}
		composition, err := execution.BindCatalogRoutes(routes)
		if err != nil {
			t.Fatal(err)
		}
		routes["inspect"] = decoy.CatalogRoute()
		subjects[id] = subject{session: session, policy: policy, dispatcher: dispatcher, change: change, decoy: decoy, catalog: composition}
	}
	type principalKey struct{}
	type correlationObserverKey struct{}
	request := func(subject execution.PrincipalID) handlers.Context {
		return handlers.Context{
			Context: context.WithValue(t.Context(), principalKey{}, subject), ProtocolVersion: string(execution.MCP20251125),
		}
	}
	bind := func(ctx handlers.Context) (execution.CatalogContext, error) {
		id, _ := ctx.Context.Value(principalKey{}).(execution.PrincipalID)
		subject, known := subjects[id]
		if !known {
			return execution.CatalogContext{}, execution.ErrMismatch
		}
		request, err := subject.session.Request(execution.Protocol(ctx.ProtocolVersion), 4096)
		if err != nil {
			return execution.CatalogContext{}, err
		}
		if observe, ok := ctx.Context.Value(correlationObserverKey{}).(func(uint64)); ok {
			observe(request.Correlation())
		}
		return subject.catalog.Context(request)
	}
	var calls atomic.Int32
	trusted := tools.CatalogSupport{Revision: execution.MCP20251125, Backend: execution.CurrentProcess,
		Origin: execution.InheritedSTDIO, Platform: runtime.GOOS}
	changeSupport := trusted
	changeSupport.Representation = changeRepresentation
	unsupported := trusted
	unsupported.Platform = "fixture-unsupported-platform"
	register := func(route execution.CatalogRouteID, metadata tools.Tool, support tools.CatalogSupport, keys ...execution.OperationKey) *tools.CatalogTool {
		var outcomes []tools.CatalogOutcome
		for _, key := range keys {
			for _, result := range metadata.ResultContract() {
				outcomes = append(outcomes, tools.CatalogOutcome{Operation: key, Result: result.Name})
			}
		}
		return &tools.CatalogTool{
			Route:           route,
			Representations: []tools.CatalogRepresentation{{Support: support, Metadata: metadata, Variants: keys, Outcomes: outcomes}},
			Handle: func(ctx handlers.Context, scope execution.CatalogInvocation, arguments json.RawMessage) (tools.ToolResult, error) {
				request := scope.Request()
				bound := subjects[request.Caller().ID()]
				switch {
				case route == "change":
					var operand struct{ Path string }
					if err := json.Unmarshal(arguments, &operand); err != nil {
						return tools.ToolResult{}, err
					}
					key := writeKey
					if operand.Path == "alternate-fixture" {
						key = alternateChangeKey
					}
					value, err := bound.change.Dispatch(ctx.Context, request, changeCommand{key}, nil)
					if err != nil || value != "changed" {
						return tools.ToolResult{}, execution.ErrMismatch
					}
				case string(arguments) == `{"wrong":true}`:
					_, err := bound.decoy.Dispatch(ctx.Context, request, readKey, nil)
					return tools.ToolResult{}, err
				case string(arguments) == `{"unbound":true}`:
					unbound, err := bound.session.Request(request.Protocol(), 4096)
					if err != nil {
						return tools.ToolResult{}, err
					}
					_, err = bound.decoy.Dispatch(ctx.Context, unbound, readKey, nil)
					return tools.ToolResult{}, err
				default:
					key := readKey
					if string(arguments) == `{"optional":true}` {
						key = optionalKey
					}
					if _, err := bound.dispatcher.Dispatch(ctx.Context, request, key, nil); err != nil {
						return tools.ToolResult{}, err
					}
				}
				calls.Add(1)
				return metadata.Execute(ctx.Context, arguments)
			},
		}
	}
	validate := func(view *tools.CatalogView) error {
		if !slices.Equal(view.OperationKeys("get_path_info"), []execution.OperationKey{readKey}) {
			return execution.ErrMismatch
		}
		write := view.OperationKeys("write_file")
		if len(write) > 0 && !slices.Equal(write, changeVariants) {
			return execution.ErrMismatch
		}
		return nil
	}
	master, err := tools.NewCatalog(bind, validate,
		register("inspect", tools.NewGetPathInfoTool(syntheticStatFilesystem{}), trusted, readKey, optionalKey),
		register("change", tools.NewWriteFileTool(syntheticStatFilesystem{}), changeSupport, changeVariants...),
		register("inspect", tools.NewReadFileTool(nil, 1024), unsupported, readKey))
	if err != nil {
		t.Fatal(err)
	}
	reader, writer := request("fixture-reader"), request("fixture-writer")
	if err := master.Activate(reader, writer); err != nil {
		t.Fatal(err)
	}
	late, err := execution.BindCatalogFixtureSession(owner, "fixture-late", execution.InheritedSTDIO, []execution.GroupID{"fixture-group"})
	if err != nil {
		t.Fatal(err)
	}
	existing := subjects["fixture-reader"]
	late, err = late.WithPolicy(existing.policy)
	if err != nil {
		t.Fatal(err)
	}
	existing.session = late
	subjects["fixture-late"] = existing
	wrong, err := late.Request(execution.MCP20251125, 4096)
	if err != nil {
		t.Fatal(err)
	}
	writerDispatcher := subjects["fixture-writer"].dispatcher
	if _, err := writerDispatcher.CatalogContext(wrong); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("cross-principal policy was accepted by the catalog: %v", err)
	}
	if _, err := writerDispatcher.Dispatch(t.Context(), wrong, writeKey, nil); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("cross-principal policy reached dispatch: %v", err)
	}
	list, call := tools.NewListHandler(master), tools.NewCallHandler(master)
	for _, params := range []string{
		`{"name":"get_path_info","arguments":{"root_id":"work","path":"fixture"}}`,
		`{"name":"write_file","arguments":{"root_id":"work","path":"fixture","content":"x"}}`,
	} {
		if _, err := call.Handle(writer, json.RawMessage(params)); err != nil {
			t.Fatalf("direct call before discovery failed: %v", err)
		}
	}
	for _, args := range []string{`{"wrong":true}`, `{"unbound":true}`, `{"optional":true}`} {
		if _, err := call.Handle(writer, json.RawMessage(`{"name":"get_path_info","arguments":`+args+`}`)); err == nil {
			t.Fatal("a mismatched or unsupported domain route was accepted")
		}
	}
	if wrongEffects.Load() != 0 || wrongResolutions.Load() != 0 || readEffects.Load() != 1 || writeEffects.Load() != 1 {
		t.Fatal("a denied catalog invocation crossed the resolution or effect boundary")
	}
	readerList, rpcErr := list.Handle(reader, nil)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	readerWire, err := json.Marshal(readerList)
	if err != nil {
		t.Fatal(err)
	}
	var requests sync.WaitGroup
	for _, fixture := range []struct {
		context handlers.Context
		names   []string
		initial []byte
	}{
		{reader, []string{"get_path_info"}, readerWire},
		{writer, []string{"get_path_info", "write_file"}, nil},
		{request("fixture-late"), []string{"get_path_info"}, readerWire},
	} {
		requests.Go(func() {
			initial := fixture.initial
			for range 30 {
				value, rpcErr := list.Handle(fixture.context, nil)
				if rpcErr != nil {
					t.Error(rpcErr)
					return
				}
				wire, err := json.Marshal(value)
				if err != nil {
					t.Error(err)
					return
				}
				if initial == nil {
					initial = wire
				} else if !bytes.Equal(wire, initial) {
					t.Errorf("catalog bytes changed for the same principal and composition")
					return
				}
				var result struct{ Tools []protocol.Tool }
				if err := json.Unmarshal(wire, &result); err != nil {
					t.Error(err)
					return
				}
				var names []string
				for _, definition := range result.Tools {
					names = append(names, definition.Name)
				}
				if !slices.Equal(names, fixture.names) {
					t.Errorf("wrong effective tools: %v, wanted %v", names, fixture.names)
					return
				}
			}
		})
	}
	requests.Wait()
	missing := handlers.Context{ProtocolVersion: string(execution.MCP20251125)}
	if _, err := list.Handle(missing, nil); err == nil || err.Code != protocol.ErrInvalidParams {
		t.Fatalf("catalog accepted a missing request context: %v", err)
	}
	for _, denied := range []struct {
		context handlers.Context
		args    json.RawMessage
	}{
		{reader, json.RawMessage(`{"name":"write_file","arguments":{"root_id":"work","path":"fixture","content":"x"}}`)},
		{request("fixture-late"), json.RawMessage(`{"name":"write_file","arguments":{"root_id":"work","path":"fixture","content":"x"}}`)},
		{writer, json.RawMessage(`{"name":"read_file","arguments":{"root_id":"work","path":"fixture"}}`)},
		{request("fixture-unadmitted"), json.RawMessage(`{"name":"get_path_info","arguments":{"root_id":"work","path":"fixture"}}`)},
		{missing, json.RawMessage(`{"name":"get_path_info","arguments":{"root_id":"work","path":"fixture"}}`)},
	} {
		if _, err := call.Handle(denied.context, denied.args); err == nil || err.Code != protocol.ErrInvalidParams {
			t.Fatalf("hidden or unadmitted definition resolved: %v", err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("a hidden or unadmitted call reached a handler")
	}
	if _, err := call.Handle(request("fixture-late"), json.RawMessage(`{"name":"get_path_info","arguments":{"root_id":"work","path":"fixture"}}`)); err != nil || calls.Load() != 3 {
		t.Fatalf("late principal could not use its validated composition: %v", err)
	}
	t.Run("catalog-authorization-coverage", func(t *testing.T) {
		view, err := master.PrepareView(writer)
		if err != nil {
			t.Fatal(err)
		}
		composition := view.Composition()
		inspect, inspectOK := composition.Route("inspect")
		change, ok := composition.Route("change")
		if !inspectOK || !ok || inspect.Representation() != "" || change.Representation() != changeRepresentation ||
			!slices.Equal(view.OperationKeys("get_path_info"), []execution.OperationKey{readKey}) ||
			!slices.Equal(view.OperationKeys("write_file"), changeVariants) {
			t.Fatal("extended catalog has no exact inspect- and change-domain support")
		}
		routeFor := func(key execution.OperationKey) mcptest.AuthorizationRoute {
			tool, binding := "write_file", change
			if key.Name == readKey.Name {
				tool, binding = "get_path_info", inspect
			}
			if !binding.Declared(key) {
				t.Fatalf("extended operation is undeclared: %+v", key)
			}
			return mcptest.AuthorizationRoute{Tool: tool, Operation: key, Origin: composition.Origin(),
				Protocol: composition.Protocol(), Backend: binding.Backend(), Representation: binding.Representation(), Delivery: "catalog-handler"}
		}
		var routes []mcptest.AuthorizationRoute
		requirements := make(mcptest.AuthorizationRequirements)
		addRequirement := func(key execution.OperationKey, result string) {
			route := routeFor(key)
			routes = append(routes, route)
			requirements[route] = []mcptest.AuthorizationObligation{
				{Name: "eligible", Boundary: mcptest.AuthorizationAllowed, Outcome: result},
				{Name: "unavailable", Boundary: mcptest.AuthorizationDeniedBeforeDispatch, Outcome: "invalid_params"},
			}
		}
		addRequirement(readKey, "existing")
		for _, key := range changeVariants {
			addRequirement(key, "complete")
		}
		var fixtures []mcptest.AuthorizationFixture
		for _, input := range []struct {
			key     execution.OperationKey
			args    json.RawMessage
			result  string
			denied  handlers.Context
			effects *atomic.Int32
		}{
			{readKey, json.RawMessage(`{"name":"get_path_info","arguments":{"root_id":"work","path":"fixture"}}`), "existing", request("fixture-unadmitted"), &readEffects},
			{writeKey, json.RawMessage(`{"name":"write_file","arguments":{"root_id":"work","path":"fixture","content":"x"}}`), "complete", reader, &writeEffects},
			{alternateChangeKey, json.RawMessage(`{"name":"write_file","arguments":{"root_id":"work","path":"alternate-fixture","content":"x"}}`), "complete", reader, &writeEffects},
		} {
			exercise := func(subject handlers.Context, allowed bool) func(*testing.T) mcptest.AuthorizationObservation {
				return func(t *testing.T) mcptest.AuthorizationObservation {
					var observation mcptest.AuthorizationObservation
					subject.Context = execution.ObserveOperations(subject.Context, func(key execution.OperationKey) {
						observation.Operations = append(observation.Operations, key)
					})
					subject.Context = tools.ObserveResults(subject.Context, func(result string) {
						observation.Results = append(observation.Results, result)
					})
					before := input.effects.Load()
					result, rpcErr := call.Handle(subject, input.args)
					if allowed {
						if rpcErr != nil || result == nil || input.effects.Load() != before+1 {
							t.Fatalf("eligible variant did not execute its backend and return a result: %v", rpcErr)
						}
						return observation
					}
					if rpcErr == nil || rpcErr.Code != protocol.ErrInvalidParams || result != nil || input.effects.Load() != before {
						t.Fatalf("hidden variant crossed dispatch or release: %v", rpcErr)
					}
					observation.Denial = "invalid_params"
					return observation
				}
			}
			fixtures = append(fixtures, mcptest.AuthorizationFixture{
				Route: routeFor(input.key),
				Cases: []mcptest.AuthorizationCase{
					{Name: "eligible", Boundary: mcptest.AuthorizationAllowed, Outcome: input.result, Exercise: exercise(writer, true)},
					{Name: "unavailable", Boundary: mcptest.AuthorizationDeniedBeforeDispatch, Outcome: "invalid_params", Exercise: exercise(input.denied, false)},
				},
			})
		}
		mcptest.RunAuthorizationMatrixWithRequirements(t, routes, fixtures, requirements)
		if err := mcptest.ValidateAuthorizationMatrixWithRequirements(routes, fixtures[:len(fixtures)-1], requirements); err == nil ||
			!strings.Contains(err.Error(), "missing executable authorization fixture") {
			t.Fatalf("coverage gate missed omission of the alternate change fixture: %v", err)
		}
	})

	t.Run("catalog-denial-audit", func(t *testing.T) {
		type observation struct {
			Phase  audit.Phase
			Reason audit.Reason
		}
		cases := []struct {
			name string
			want []observation
		}{
			{"fixture_unknown_tool", []observation{{audit.Decision, audit.Denied}}},
			{"write_file", []observation{{audit.Decision, audit.Denied}}},
			{"get_path_info", []observation{{audit.Decision, audit.Allowed}, {audit.Outcome, audit.Completed}}},
		}
		wants := make(map[uint64][]observation)
		before := calls.Load()
		for _, tc := range cases {
			var correlation uint64
			ctx := reader
			ctx.Context = context.WithValue(ctx.Context, correlationObserverKey{}, func(request uint64) { correlation = request })
			params := fmt.Sprintf(`{"name":%q,"arguments":{"root_id":"work","path":"fixture-private-audit-argument"}}`, tc.name)
			result, reply := call.Handle(ctx, json.RawMessage(params))
			if tc.want[0].Reason == audit.Denied {
				if result != nil || reply == nil || reply.Code != protocol.ErrInvalidParams ||
					reply.Message != "invalid params" || len(reply.Data) != 0 || reply.Unrepresentable || calls.Load() != before {
					t.Fatalf("catalog refusal disclosed a result or reached the handler: %v", reply)
				}
			} else if result == nil || reply != nil || calls.Load() != before+1 {
				t.Fatalf("allowed control did not reach its handler: %v", reply)
			}
			if correlation == 0 || wants[correlation] != nil {
				t.Fatalf("expected a fresh assigned correlation for %s", tc.name)
			}
			wants[correlation] = tc.want
		}
		seen := make(map[uint64][]observation)
		var denialPolicy, dispatchPolicy string
		for _, line := range auditRecords(t) {
			var event struct {
				observation
				Request                         audit.Reference `json:"correlation"`
				Policy, Profile, Caller, Origin string
			}
			if err := json.Unmarshal(line, &event); err != nil {
				t.Fatal(err)
			}
			want := wants[event.Request.Request]
			if len(want) == 0 {
				continue
			}
			if event.Request.Runtime != generation || event.Profile != "same" || event.Policy == "" ||
				event.Origin != string(execution.InheritedSTDIO) || event.Caller == "" || event.Caller == "fixture-reader" {
				t.Fatalf("unexpected bound audit metadata for request %d", event.Request.Request)
			}
			if want[0].Reason == audit.Denied {
				if denialPolicy != "" && denialPolicy != event.Policy {
					t.Fatal("opaque refusals did not share the composition policy label")
				}
				denialPolicy = event.Policy
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(line, &fields); err != nil {
					t.Fatal(err)
				}
				for key := range fields {
					if !slices.Contains([]string{"v", "id", "at", "correlation", "phase", "reason", "caller", "origin", "policy", "profile"}, key) {
						t.Errorf("opaque refusal exposed audit field %q", key)
					}
				}
				for _, value := range []string{"fixture_unknown_tool", "write_file", "fixture-private-audit-argument"} {
					if bytes.Contains(line, []byte(value)) {
						t.Error("opaque refusal exposed fixture request data")
					}
				}
			} else {
				dispatchPolicy = event.Policy
			}
			seen[event.Request.Request] = append(seen[event.Request.Request], event.observation)
		}
		for request, want := range wants {
			if !slices.Equal(seen[request], want) {
				t.Errorf("unexpected audit phases or reasons for request %d: %v, want %v", request, seen[request], want)
			}
		}
		if denialPolicy == dispatchPolicy {
			t.Error("catalog refusal used an operation route's policy label")
		}
	})
}
