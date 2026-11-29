package mcptest

import (
	"fmt"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
)

// AuthorizationRoute identifies an operation on a concrete execution and
// delivery path. Tool is empty for routes without a public tool name.
type AuthorizationRoute struct {
	Operation execution.OperationKey
	Origin    execution.Origin
	Backend   execution.BackendID
	Protocol  execution.Protocol
	Delivery  string
	Tool      string
}

type AuthorizationBoundary uint8

const (
	AuthorizationAllowed AuthorizationBoundary = iota + 1
	AuthorizationDeniedBeforeDispatch
	AuthorizationDeniedAfterDispatch
)

type AuthorizationObservation struct {
	Operations       []execution.OperationKey
	Results          []string
	Denial           string
	Disclosed        bool
	PoststateChanged bool
}

type AuthorizationCase struct {
	Name     string
	Boundary AuthorizationBoundary
	Outcome  string
	Exercise func(*testing.T) AuthorizationObservation
}

type AuthorizationFixture struct {
	Route    AuthorizationRoute
	Required []AuthorizationObligation
	Cases    []AuthorizationCase
}

// AuthorizationObligation describes a required case independently of the
// fixture code that executes it.
type AuthorizationObligation struct {
	Name     string
	Boundary AuthorizationBoundary
}

// RunAuthorizationMatrix requires an executed allow and pre-dispatch denial
// for each observed route. Domain fixtures can require additional cases for
// operand roles, native effects or delivery.
func RunAuthorizationMatrix(t *testing.T, routes []AuthorizationRoute, fixtures []AuthorizationFixture) {
	t.Helper()
	if err := ValidateAuthorizationMatrix(routes, fixtures); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		route := fixture.Route
		name := fmt.Sprintf("%s/%s/%s/%s/%s/%s/%s", route.Origin, route.Backend, route.Protocol, route.Delivery,
			route.Tool, route.Operation.Name, route.Operation.Variant)
		t.Run(name, func(t *testing.T) {
			for _, scenario := range fixture.Cases {
				var started, completed bool
				passed := t.Run(scenario.Name, func(t *testing.T) {
					started = true
					observation := scenario.Exercise(t)
					completed = true
					if err := checkAuthorizationObservation(route, scenario, observation); err != nil {
						t.Error(err)
					}
				})
				if passed && started && !completed {
					t.Errorf("authorization case %q was skipped", scenario.Name)
				}
			}
		})
	}
}

// ValidateAuthorizationMatrix compares the required routes and obligations
// against executable fixture bindings before any test case runs.
func ValidateAuthorizationMatrix(routes []AuthorizationRoute, fixtures []AuthorizationFixture) error {
	if len(routes) == 0 {
		return fmt.Errorf("authorization matrix has no execution routes")
	}
	bound := make(map[AuthorizationRoute]bool, len(routes))
	for _, route := range routes {
		if route.Operation.Name == "" || route.Operation.Variant == "" || route.Origin == "" ||
			route.Backend == "" || route.Protocol == "" || route.Delivery == "" {
			return fmt.Errorf("incomplete authorization route %+v", route)
		}
		if _, found := bound[route]; found {
			return fmt.Errorf("duplicate execution route %+v", route)
		}
		bound[route] = false
	}
	for _, fixture := range fixtures {
		route := fixture.Route
		seen, known := bound[route]
		if !known || seen {
			return fmt.Errorf("unknown or duplicate authorization fixture %+v", route)
		}
		bound[route] = true
		cases := make(map[string]AuthorizationBoundary, len(fixture.Cases))
		var allowed, denied bool
		for _, scenario := range fixture.Cases {
			if scenario.Name == "" || scenario.Outcome == "" || scenario.Exercise == nil || cases[scenario.Name] != 0 {
				return fmt.Errorf("invalid or duplicate case %q for %+v", scenario.Name, route)
			}
			switch scenario.Boundary {
			case AuthorizationAllowed:
				allowed = true
			case AuthorizationDeniedBeforeDispatch:
				denied = true
			case AuthorizationDeniedAfterDispatch:
			default:
				return fmt.Errorf("unknown boundary in %q for %+v", scenario.Name, route)
			}
			cases[scenario.Name] = scenario.Boundary
		}
		if !allowed || !denied {
			return fmt.Errorf("missing allow or pre-dispatch denial case for %+v", route)
		}
		required := make(map[string]bool, len(fixture.Required))
		for _, obligation := range fixture.Required {
			name := obligation.Name
			if required[name] || cases[name] == 0 || cases[name] != obligation.Boundary {
				return fmt.Errorf("missing, duplicate or mismatched required case %q for %+v", name, route)
			}
			required[name] = true
		}
	}
	for _, route := range routes {
		if !bound[route] {
			return fmt.Errorf("missing executable authorization fixture for %+v", route)
		}
	}
	return nil
}

func checkAuthorizationObservation(route AuthorizationRoute, scenario AuthorizationCase, got AuthorizationObservation) error {
	var wantOperations []execution.OperationKey
	if scenario.Boundary != AuthorizationDeniedBeforeDispatch {
		wantOperations = []execution.OperationKey{route.Operation}
	}
	if !slices.Equal(got.Operations, wantOperations) {
		return fmt.Errorf("operations %v, want %v at authorization boundary %d", got.Operations, wantOperations, scenario.Boundary)
	}
	if scenario.Boundary == AuthorizationAllowed {
		if got.Denial != "" || !slices.Equal(got.Results, []string{scenario.Outcome}) {
			return fmt.Errorf("allowed result %q with denial %q, want %q", got.Results, got.Denial, scenario.Outcome)
		}
		return nil
	}
	if got.Denial != scenario.Outcome || len(got.Results) != 0 || got.Disclosed || got.PoststateChanged {
		return fmt.Errorf("denial %q, results %v, disclosure %t, poststate changed %t; want %q and unchanged poststate",
			got.Denial, got.Results, got.Disclosed, got.PoststateChanged, scenario.Outcome)
	}
	return nil
}
