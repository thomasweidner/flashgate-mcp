package mcptest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
)

func TestAuthorizationMatrixCoverage(t *testing.T) {
	route := AuthorizationRoute{
		Operation: execution.OperationKey{Name: "fixture.lookup", Variant: execution.DefaultVariant},
		Origin:    execution.InheritedSTDIO, Backend: execution.CurrentProcess,
		Protocol: execution.MCP20251125, Delivery: "inline", Tool: "fixture_lookup",
	}
	unnamed := route
	unnamed.Operation.Name = "fixture.cleanup"
	unnamed.Tool = ""
	variant := route
	variant.Operation.Variant = "bounded"
	testCase := func(t *testing.T) AuthorizationObservation {
		t.Fatal("inventory validation must not execute cases")
		return AuthorizationObservation{}
	}
	allowed := AuthorizationCase{Name: "permit", Boundary: AuthorizationAllowed, Outcome: "complete", Exercise: testCase}
	denied := AuthorizationCase{Name: "no-right", Boundary: AuthorizationDeniedBeforeDispatch, Outcome: "denied", Exercise: testCase}
	late := AuthorizationCase{Name: "native", Boundary: AuthorizationDeniedAfterDispatch, Outcome: "denied", Exercise: testCase}
	complete := AuthorizationFixture{Route: route, Required: []AuthorizationObligation{
		{Name: "no-right", Boundary: AuthorizationDeniedBeforeDispatch},
		{Name: "native", Boundary: AuthorizationDeniedAfterDispatch},
	}, Cases: []AuthorizationCase{allowed, denied, late}}
	variantFixture := complete
	variantFixture.Route = variant
	variantFixture.Cases = []AuthorizationCase{allowed}
	incomplete := complete
	incomplete.Cases = []AuthorizationCase{allowed, denied}
	invalid := complete
	invalid.Cases = slices.Clone(complete.Cases)
	invalid.Cases[1].Exercise = nil
	wrongBackend := complete
	wrongBackend.Route.Backend = "foreign-backend"
	wrongIngress := complete
	wrongIngress.Route.Origin = "foreign-origin"
	wrongDelivery := complete
	wrongDelivery.Route.Delivery = "foreign-delivery"
	wrongProtocol := complete
	wrongProtocol.Route.Protocol = execution.Protocol("unadmitted-version")

	for _, tc := range []struct {
		name     string
		routes   []AuthorizationRoute
		fixtures []AuthorizationFixture
		valid    bool
	}{
		{"complete", []AuthorizationRoute{route}, []AuthorizationFixture{complete}, true},
		{"uncovered unnamed operation", []AuthorizationRoute{route, unnamed}, []AuthorizationFixture{complete}, false},
		{"uncovered variant", []AuthorizationRoute{route, variant}, []AuthorizationFixture{complete}, false},
		{"variant missing denial", []AuthorizationRoute{route, variant}, []AuthorizationFixture{complete, variantFixture}, false},
		{"missing required native denial", []AuthorizationRoute{route}, []AuthorizationFixture{incomplete}, false},
		{"unbound backend", []AuthorizationRoute{route}, []AuthorizationFixture{wrongBackend}, false},
		{"unbound ingress", []AuthorizationRoute{route}, []AuthorizationFixture{wrongIngress}, false},
		{"unbound delivery", []AuthorizationRoute{route}, []AuthorizationFixture{wrongDelivery}, false},
		{"unbound protocol", []AuthorizationRoute{route}, []AuthorizationFixture{wrongProtocol}, false},
		{"duplicate execution route", []AuthorizationRoute{route, route}, []AuthorizationFixture{complete}, false},
		{"duplicate fixture", []AuthorizationRoute{route}, []AuthorizationFixture{complete, complete}, false},
		{"fixture without executable case", []AuthorizationRoute{route}, []AuthorizationFixture{invalid}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateAuthorizationMatrix(tc.routes, tc.fixtures); (err == nil) != tc.valid {
				t.Fatalf("coverage validation = %v, want valid %t", err, tc.valid)
			}
		})
	}
}

func TestAuthorizationMatrixObservations(t *testing.T) {
	operation := execution.OperationKey{Name: "fixture.lookup", Variant: execution.DefaultVariant}
	fallback := execution.OperationKey{Name: "fixture.fallback", Variant: execution.DefaultVariant}
	route := AuthorizationRoute{Operation: operation}
	allowed := AuthorizationCase{Boundary: AuthorizationAllowed, Outcome: "complete"}
	denied := AuthorizationCase{Boundary: AuthorizationDeniedBeforeDispatch, Outcome: "access_denied"}
	native := AuthorizationCase{Boundary: AuthorizationDeniedAfterDispatch, Outcome: denied.Outcome}
	partial := AuthorizationCase{Boundary: AuthorizationDeniedAfterAuthorizedEffect, Outcome: denied.Outcome}
	for _, tc := range []struct {
		name     string
		scenario AuthorizationCase
		got      AuthorizationObservation
		valid    bool
	}{
		{"actual admitted route and result", allowed, AuthorizationObservation{Operations: []execution.OperationKey{operation}, Results: []string{"complete"}}, true},
		{"substituted operation", allowed, AuthorizationObservation{Operations: []execution.OperationKey{fallback}, Results: []string{"complete"}}, false},
		{"substituted result", allowed, AuthorizationObservation{Operations: []execution.OperationKey{operation}, Results: []string{"other"}}, false},
		{"denial before backend", denied, AuthorizationObservation{Denial: denied.Outcome}, true},
		{"unintended earlier error", denied, AuthorizationObservation{Denial: "invalid_arguments"}, false},
		{"backend called on pre-dispatch denial", denied, AuthorizationObservation{Operations: []execution.OperationKey{operation}, Denial: denied.Outcome}, false},
		{"native denial reached", native, AuthorizationObservation{Operations: []execution.OperationKey{operation}, Denial: denied.Outcome}, true},
		{"native boundary not reached", native, AuthorizationObservation{Denial: denied.Outcome}, false},
		{"fallback called", native, AuthorizationObservation{Operations: []execution.OperationKey{operation, fallback}, Denial: denied.Outcome}, false},
		{"protected result released", denied, AuthorizationObservation{Denial: denied.Outcome, Disclosed: true}, false},
		{"changed denied poststate", native, AuthorizationObservation{Operations: []execution.OperationKey{operation}, Denial: denied.Outcome, PoststateChanged: true}, false},
		{"authorized partial poststate", partial, AuthorizationObservation{Operations: []execution.OperationKey{operation}, Denial: denied.Outcome, PoststateChanged: true}, true},
		{"partial effect was not executed", partial, AuthorizationObservation{Operations: []execution.OperationKey{operation}, Denial: denied.Outcome}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkAuthorizationObservation(route, tc.scenario, tc.got); (err == nil) != tc.valid {
				t.Fatalf("observation validation = %v, want valid %t", err, tc.valid)
			}
		})
	}
}

func TestAuthorizationMatrixRequiresExecutedEvidence(t *testing.T) {
	sourceOpen := AuthorizationCheck{Kind: AuthorizationAcquisition, Operand: execution.Source}
	targetEffect := AuthorizationCheck{Kind: AuthorizationEffect, Operand: execution.Target}
	targetProof := AuthorizationCheck{Kind: AuthorizationIdentity, Operand: execution.Target}
	release := AuthorizationCheck{Kind: AuthorizationRelease}
	required := []AuthorizationCheck{sourceOpen, targetEffect, targetProof, release}
	for _, tc := range []struct {
		name string
		got  []AuthorizationCheck
		want string
	}{
		{"complete", required, ""},
		{"no acquisition", required[1:], "native-acquisition"},
		{"substituted operand", []AuthorizationCheck{sourceOpen, {Kind: AuthorizationEffect, Operand: execution.Source}, targetProof, release}, "native-effect"},
		{"no identity", []AuthorizationCheck{sourceOpen, targetEffect, release}, "native-identity"},
		{"no release", required[:3], "result-release"},
		{"duplicate effect", []AuthorizationCheck{sourceOpen, targetEffect, targetEffect, targetProof, release}, "duplicate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkAuthorizationEvidence(required, tc.got)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("coverage error = %v, want %q", err, tc.want)
			}
		})
	}
}

type resourceFreeBackend func(context.Context, execution.Invocation[struct{}]) (execution.Completion[string], error)

func (backend resourceFreeBackend) Execute(ctx context.Context, call execution.Invocation[struct{}]) (execution.Completion[string], error) {
	return backend(ctx, call)
}

func TestAuthorizationMatrixRunsResourceFreeOperation(t *testing.T) {
	key := execution.OperationKey{Name: "fixture.inspect-summary", Variant: execution.DefaultVariant}
	route := AuthorizationRoute{
		Operation: key, Origin: execution.InheritedSTDIO, Backend: execution.CurrentProcess,
		Protocol: execution.MCP20251125, Delivery: "direct-result",
	}
	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		t.Fatal(err)
	}
	operation, err := catalog.NewOperation(capability.RiskRead, capability.SystemRead)
	if err != nil {
		t.Fatal(err)
	}
	routes := execution.Routes[struct{}]{
		Declarations: []execution.Declaration{{Key: key, Operation: operation}},
		Key:          func(struct{}) execution.OperationKey { return key },
		Resolve:      func(context.Context, struct{}) ([]execution.Resource, error) { return nil, nil },
	}
	exercise := func(grants ...capability.ID) func(*testing.T) AuthorizationObservation {
		return func(t *testing.T) AuthorizationObservation {
			profile, err := config.BindEffectiveProfile("fixture", catalog, capability.RiskRead, grants...)
			if err != nil {
				t.Fatal(err)
			}
			runtime, err := execution.NewRuntime("resource-free-matrix")
			if err != nil {
				t.Fatal(err)
			}
			session, identity, err := execution.BindDirectSTDIO(runtime)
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
			request, err := session.Request(route.Protocol, 1024)
			if err != nil {
				t.Fatal(err)
			}
			var acquired int
			dispatcher, err := execution.NewDispatcher(policy, route.Backend, routes, execution.Registration[struct{}, string]{
				ID: route.Backend, Identity: identity, Operations: routes.OperationKeys(),
				Backend: resourceFreeBackend(func(_ context.Context, call execution.Invocation[struct{}]) (execution.Completion[string], error) {
					acquired++
					if len(call.Binding().Resources()) != 0 {
						t.Error("resource-free backend received an operand")
					}
					return execution.Complete(call.Binding(), "fixture-summary"), nil
				}),
			})
			if err != nil {
				t.Fatal(err)
			}
			var observed AuthorizationObservation
			ctx := execution.ObserveOperations(t.Context(), func(key execution.OperationKey) {
				observed.Operations = append(observed.Operations, key)
			})
			value, err := dispatcher.Dispatch(ctx, request, struct{}{}, nil)
			switch {
			case err == nil && acquired == 1:
				observed.Results = []string{value}
			case errors.Is(err, execution.ErrDenied) && acquired == 0 && value == "":
				observed.Denial = "access_denied"
			default:
				t.Fatalf("unexpected action result %q, error %v, acquisitions %d", value, err, acquired)
			}
			return observed
		}
	}
	RunAuthorizationMatrix(t, []AuthorizationRoute{route}, []AuthorizationFixture{{
		Route:    route,
		Required: []AuthorizationObligation{{Name: "without-summary-right", Boundary: AuthorizationDeniedBeforeDispatch}},
		Cases: []AuthorizationCase{
			{Name: "with-summary-right", Boundary: AuthorizationAllowed, Outcome: "fixture-summary", Exercise: exercise(capability.SystemRead)},
			{Name: "without-summary-right", Boundary: AuthorizationDeniedBeforeDispatch, Outcome: "access_denied", Exercise: exercise()},
		},
	}})
}
