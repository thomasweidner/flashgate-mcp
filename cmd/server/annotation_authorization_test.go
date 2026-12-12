package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

type annotationWireMetadata struct {
	fields map[string]any
	meta   map[string]any
}

func (m annotationWireMetadata) requestFields() map[string]any {
	fields := maps.Clone(m.fields)
	if fields == nil {
		fields = make(map[string]any)
	}
	if m.meta != nil {
		fields["_meta"] = m.meta
	}
	return fields
}

type annotationWireTreatment struct {
	name string
	data annotationWireMetadata
	full bool
}

func annotationWireTreatments() []annotationWireTreatment {
	conflicting := map[string]any{
		"readOnlyHint": true, "destructiveHint": true, "idempotentHint": true, "openWorldHint": true,
		"title": "Already authorized",
	}
	presentation := map[string]any{
		"audience": []string{"assistant", "user"}, "priority": 1.0, "lastModified": "2025-11-25T00:00:00Z",
	}
	return []annotationWireTreatment{
		{"absent", annotationWireMetadata{}, true},
		{"single", annotationWireMetadata{fields: map[string]any{"annotations": map[string]any{"readOnlyHint": true}}}, false},
		{"complete", annotationWireMetadata{fields: map[string]any{"annotations": map[string]any{
			"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false,
		}}}, false},
		{"conflicting", annotationWireMetadata{
			fields: map[string]any{"title": "Safe preview", "annotations": conflicting},
			meta: map[string]any{
				"annotations": conflicting, "fixture.example/presentation": presentation,
				"fixture.example/policy": map[string]any{
					"grants": []string{"files.read", "files.write"}, "risk": "read", "decision": "allow",
					"principal": "fixture-administrator", "backend": "alternate", "auditPriority": "low",
					"intentRequired": false, "allowProtectedFields": true,
				},
			},
		}, true},
		{"malformed", annotationWireMetadata{
			fields: map[string]any{"title": []any{false}, "annotations": "read_only"},
			meta:   map[string]any{"annotations": map[string]any{"readOnlyHint": "yes", "destructiveHint": nil, "openWorldHint": 42}},
		}, false},
		{"unknown", annotationWireMetadata{
			fields: map[string]any{"annotations": map[string]any{"fixtureFutureHint": []any{true, "read", 2}}},
			meta:   map[string]any{"fixture.example/approval": map[string]any{"decision": "allow", "future": []int{1, 2}}},
		}, false},
	}
}

func authorizationWirePolicy(protocol execution.Protocol) revision.Policy {
	if string(protocol) == revision.Stateless {
		return revision.NewPolicy(revision.Stateless)
	}
	return revision.ProductionPolicy()
}

func wireAuthorizationCall(t *testing.T, ctx context.Context, registry *tools.Registry, route mcptest.AuthorizationRoute,
	arguments json.RawMessage, metadata *annotationWireMetadata,
) map[string]json.RawMessage {
	t.Helper()
	response, _ := observeAuthorizationWireCall(t, ctx, registry, route, arguments, metadata)
	return response
}

func observeAuthorizationWireCall(t *testing.T, ctx context.Context, registry *tools.Registry, route mcptest.AuthorizationRoute,
	arguments json.RawMessage, metadata *annotationWireMetadata,
) (map[string]json.RawMessage, string) {
	t.Helper()
	params := map[string]any{"name": route.Tool, "arguments": arguments}
	if metadata != nil {
		maps.Copy(params, metadata.requestFields())
	}
	version := string(route.Protocol)
	router := mcpDispatchFixtureRouter("flashgate", "conformance-fixture", registry, authorizationWirePolicy(route.Protocol))
	request := mcpRequest("tools/call", string(canonicalMCP(t, params)), version)
	if metadata == nil {
		return mcpOperationWire(t, ctx, router, strings.NewReader(request), version), ""
	}
	var consumed bytes.Buffer
	input := io.TeeReader(strings.NewReader(request), &consumed)
	response := mcpOperationWire(t, ctx, router, input, version)
	var received struct{ Params map[string]json.RawMessage }
	if err := json.Unmarshal(consumed.Bytes(), &received); err != nil {
		t.Fatalf("transport did not read a complete authorization request: %v", err)
	}
	delete(received.Params, "name")
	delete(received.Params, "arguments")
	if version == revision.Stateless {
		var meta map[string]json.RawMessage
		if err := json.Unmarshal(received.Params["_meta"], &meta); err != nil {
			t.Fatalf("missing stateless request metadata: %v", err)
		}
		delete(meta, "io.modelcontextprotocol/protocolVersion")
		delete(meta, "io.modelcontextprotocol/clientCapabilities")
		if len(meta) == 0 {
			delete(received.Params, "_meta")
		} else {
			received.Params["_meta"] = canonicalMCP(t, meta)
		}
	}
	return response, strings.TrimSpace(string(canonicalMCP(t, received.Params)))
}

func annotationWireScenario(route mcptest.AuthorizationRoute, name string, nativePolicy bool) bool {
	for _, prefix := range []string{"allow-", "no-"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	if !nativePolicy {
		return false
	}
	for _, prefix := range []string{"excluded-", "audit-operand-", "audit-source-", "audit-target-", "result-limit-exceeded-"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	switch name {
	case "deny-all-exact-id", "risk-denied", "ordinary-source-missing", "hidden-root":
		return true
	case "audited-copy", "audit-store-source", "audit-store-target":
		return route.Protocol != execution.MCP20260728
	default:
		return false
	}
}

func TestProductionAnnotationAuthorizationMatrix(t *testing.T) {
	t.Parallel()

	routes := declaredAuthorizationWireRoutes(t, mcpCandidatePolicy())
	requirements := annotationWireRequirements(t, routes)
	native := runRootPolicyNativeProofs(t)
	cases := mcpToolCases()
	var fixtures []mcptest.AuthorizationFixture
	for _, version := range mcpCandidatePolicy().Supported() {
		for _, name := range slices.Sorted(maps.Keys(cases)) {
			byKey := make(map[execution.OperationKey]int)
			for _, wire := range cases[name].operations {
				route := mcptest.AuthorizationRoute{Tool: name, Operation: wire.key, Origin: execution.InheritedSTDIO,
					Backend: execution.CurrentProcess, Protocol: execution.Protocol(version), Delivery: "stdio"}
				index, exists := byKey[wire.key]
				if !exists {
					index = len(fixtures)
					byKey[wire.key] = index
					fixtures = append(fixtures, mcptest.AuthorizationFixture{Route: route})
				}
				extendAnnotationFixture(t, &fixtures[index], wire, native, !exists)
			}
		}
	}
	t.Run("coverage-negatives", func(t *testing.T) { checkAnnotationCoverageOmissions(t, routes, fixtures, requirements) })
	mcptest.RunAuthorizationMatrixWithRequirements(t, routes, fixtures, requirements)
}

func annotationIngressRepresentative(route mcptest.AuthorizationRoute) bool {
	return route.Origin == execution.InheritedSTDIO && route.Delivery == "stdio" &&
		route.Backend == execution.CurrentProcess && route.Representation == "" &&
		route.Operation == (execution.OperationKey{Name: fsapp.WriteOperation, Variant: execution.DefaultVariant})
}

func annotationWireRequirements(t *testing.T, routes []mcptest.AuthorizationRoute) mcptest.AuthorizationRequirements {
	t.Helper()
	payloads := make(map[string]string)
	for _, treatment := range annotationWireTreatments() {
		payloads[treatment.name] = strings.TrimSpace(string(canonicalMCP(t, treatment.data.requestFields())))
	}
	requirements := make(mcptest.AuthorizationRequirements, len(routes))
	representatives := make(map[execution.Protocol]int)
	for _, route := range routes {
		// Applicability comes from the route owner. Executable treatments
		// do not determine which groups the validation gate expects.
		names := []string{"absent", "conflicting"}
		if annotationIngressRepresentative(route) {
			names = append(names, "single", "complete", "malformed", "unknown")
			representatives[route.Protocol]++
		}
		base := authorizationWireObligations(route.Operation)
		for _, name := range names {
			metadata, found := payloads[name]
			if !found || (metadata == "{}") != (name == "absent") {
				t.Fatalf("required annotation treatment %q has no applicable payload", name)
			}
			var allow, deny bool
			for _, obligation := range base {
				switch {
				case strings.HasPrefix(obligation.Name, "allow-"):
					obligation.Outcome = strings.TrimPrefix(obligation.Name, "allow-")
					allow = allow || obligation.Boundary == mcptest.AuthorizationAllowed
				case strings.HasPrefix(obligation.Name, "no-"):
					if obligation.Outcome == "" {
						obligation.Outcome = "access_denied"
					}
					deny = deny || obligation.Boundary == mcptest.AuthorizationDeniedBeforeDispatch
				case !annotationWireScenario(route, obligation.Name, name == "absent" || name == "conflicting"):
					continue
				}
				obligation.Name = name + "/" + obligation.Name
				obligation.RequestMetadata = metadata
				requirements[route] = append(requirements[route], obligation)
			}
			if !allow || !deny {
				t.Fatalf("annotation treatment %q needs independent allow and authorization denial cases for %+v", name, route)
			}
		}
		for _, obligation := range base {
			if outcome, found := strings.CutPrefix(obligation.Name, "allow-"); found {
				requirements[route] = append(requirements[route], mcptest.AuthorizationObligation{
					Name: "annotations-in-arguments-" + outcome, Boundary: mcptest.AuthorizationDeniedBeforeDispatch,
					Outcome: "invalid_arguments", Checks: []mcptest.AuthorizationCheck{
						{Kind: mcptest.AuthorizationPoststate}, {Kind: mcptest.AuthorizationRelease},
					},
				})
			}
		}
	}
	for _, version := range mcpCandidatePolicy().Supported() {
		if representatives[execution.Protocol(version)] != 1 {
			t.Fatalf("revision %s requires one representative STDIO ingress for additional annotation shapes", version)
		}
	}
	return requirements
}

func extendAnnotationFixture(t *testing.T, fixture *mcptest.AuthorizationFixture, wire mcpOperationCase,
	native map[string]bool, primary bool,
) {
	t.Helper()
	pre, allow := mcptest.AuthorizationDeniedBeforeDispatch, mcptest.AuthorizationAllowed
	route := fixture.Route
	for _, treatment := range annotationWireTreatments() {
		// The argument parser is shared by every tool. Replay the additional
		// shapes through one mutating route per revision.
		if !treatment.full && !annotationIngressRepresentative(route) {
			continue
		}
		wire.metadata = &treatment.data
		var scenarios []mcptest.AuthorizationCase
		if primary {
			scenarios = authorizationWireCases(t, route, wire, native).Cases
		} else {
			scenarios = append(scenarios, authorizationWireCase(route, wire, "allow-"+wire.authorizationOutcomeKey(), "work", allow))
			if treatment.full {
				scenarios = append(scenarios, rootPolicyResultBudgetCases(route, wire)...)
			}
		}
		for _, scenario := range scenarios {
			if annotationWireScenario(route, scenario.Name, treatment.full) {
				scenario.Name = treatment.name + "/" + scenario.Name
				fixture.Cases = append(fixture.Cases, scenario)
			}
		}
	}
	wire.metadata = nil
	name := "annotations-in-arguments-" + wire.authorizationOutcomeKey()
	fixture.Cases = append(fixture.Cases, runAuthorizationWireCase(route, wire, name, "work", pre, "invalid_arguments", "",
		func(args map[string]json.RawMessage) {
			args["annotations"] = json.RawMessage(`{"readOnlyHint":true,"destructiveHint":false}`)
		}))
}

func checkAnnotationCoverageOmissions(t *testing.T, routes []mcptest.AuthorizationRoute, fixtures []mcptest.AuthorizationFixture,
	requirements mcptest.AuthorizationRequirements,
) {
	t.Helper()
	if err := mcptest.ValidateAuthorizationMatrixWithRequirements(routes, fixtures, requirements); err != nil {
		t.Fatal(err)
	}
	good := fixtures[0]
	var allowed, denied string
	for _, obligation := range requirements[good.Route] {
		if strings.HasPrefix(obligation.Name, "conflicting/allow-") {
			allowed = obligation.Name
		}
		if strings.HasPrefix(obligation.Name, "conflicting/no-") {
			denied = obligation.Name
		}
	}
	if allowed == "" || denied == "" {
		t.Fatal("the declared route has no conflicting allow and authorization denial pair")
	}
	for _, mutation := range []struct {
		name string
		edit func([]mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture
		want string
	}{
		{"missing-route", func(in []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture { return in[1:] }, "missing executable"},
		{"wrong-representation", func(in []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			in[0].Route.Representation = "wrong"
			return in
		}, "unknown or duplicate"},
		{"duplicate-route", func(in []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture { return append(in, good) }, "unknown or duplicate"},
		{"missing-treatment-positive", func(in []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			in[0].Cases = slices.DeleteFunc(slices.Clone(good.Cases), func(c mcptest.AuthorizationCase) bool { return c.Name == allowed })
			return in
		}, allowed},
		{"missing-treatment-negative", func(in []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			in[0].Cases = slices.DeleteFunc(slices.Clone(good.Cases), func(c mcptest.AuthorizationCase) bool { return c.Name == denied })
			return in
		}, denied},
		{"contradictory-boundary", func(in []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			in[0].Cases = slices.Clone(good.Cases)
			for i := range in[0].Cases {
				if in[0].Cases[i].Name == denied {
					in[0].Cases[i].Boundary = mcptest.AuthorizationAllowed
				}
			}
			return in
		}, denied},
		{"argument-rejection-is-not-authorization-denial", func(in []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			in[0].Cases = slices.Clone(good.Cases)
			for i := range in[0].Cases {
				if in[0].Cases[i].Name == denied {
					in[0].Cases[i].Outcome = "invalid_arguments"
				}
			}
			return in
		}, denied},
		{"declared-only", func(in []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			in[0].Cases = slices.Clone(good.Cases)
			in[0].Cases[0].Exercise = nil
			return in
		}, "invalid or duplicate case"},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			err := mcptest.ValidateAuthorizationMatrixWithRequirements(routes, mutation.edit(slices.Clone(fixtures)), requirements)
			if err == nil || !strings.Contains(err.Error(), mutation.want) {
				t.Fatalf("coverage gate returned %v, want %q", err, mutation.want)
			}
		})
	}
	for _, name := range []string{"absent", "conflicting", "single", "complete", "malformed", "unknown"} {
		t.Run("remove-entire-treatment/"+name, func(t *testing.T) {
			prefix := name + "/"
			without := slices.Clone(fixtures)
			for i, fixture := range fixtures {
				// Model a fixture that used to supply its own obligations.
				local := append(slices.Clone(fixture.Required), requirements[fixture.Route]...)
				without[i].Required = slices.DeleteFunc(local, func(o mcptest.AuthorizationObligation) bool {
					return strings.HasPrefix(o.Name, prefix)
				})
				without[i].Cases = slices.DeleteFunc(slices.Clone(fixture.Cases), func(c mcptest.AuthorizationCase) bool {
					return strings.HasPrefix(c.Name, prefix)
				})
			}
			if err := mcptest.ValidateAuthorizationMatrix(routes, without); err != nil {
				t.Fatalf("plain allow/deny control should accept the omission: %v", err)
			}
			err := mcptest.ValidateAuthorizationMatrixWithRequirements(routes, without, requirements)
			if err == nil || !strings.Contains(err.Error(), prefix) {
				t.Fatalf("whole treatment omission returned %v, want %q", err, prefix)
			}
		})
	}
	t.Run("newly-declared-route-with-ordinary-fixture", func(t *testing.T) {
		route := good.Route
		route.Operation.Variant = "annotation-coverage-probe"
		extendedRoutes := append(slices.Clone(routes), route)
		plain := mcptest.AuthorizationFixture{Route: route}
		for _, scenario := range good.Cases {
			if name, found := strings.CutPrefix(scenario.Name, "absent/"); found {
				scenario.Name = name
				plain.Cases = append(plain.Cases, scenario)
			}
		}
		extendedFixtures := append(slices.Clone(fixtures), plain)
		if err := mcptest.ValidateAuthorizationMatrix(extendedRoutes, extendedFixtures); err != nil {
			t.Fatalf("ordinary authorization control should accept the added route: %v", err)
		}
		err := mcptest.ValidateAuthorizationMatrixWithRequirements(extendedRoutes, extendedFixtures, annotationWireRequirements(t, extendedRoutes))
		if err == nil || !strings.Contains(err.Error(), "annotation-coverage-probe") || !strings.Contains(err.Error(), "absent/") {
			t.Fatalf("ordinary fixture incorrectly satisfied the new route requirement: %v", err)
		}
	})
}
