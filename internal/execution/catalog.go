package execution

import (
	"context"
	"crypto/rand"
	"runtime"
	"slices"
	"sync/atomic"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
)

type operationObserverKey struct{}

// ObserveOperations attaches an in-process observer for operations that reached
// the authorized backend. The backend may return an ordinary domain error.
func ObserveOperations(ctx context.Context, observe func(OperationKey)) context.Context {
	return context.WithValue(ctx, operationObserverKey{}, observe)
}

// CatalogComposition identifies an immutable set of execution routes for a
// protocol and ingress origin. It contains no principal or per-request state.
type CatalogComposition struct {
	routes   *CatalogRoutes
	protocol Protocol
	origin   Origin
}

func (c CatalogComposition) Protocol() Protocol { return c.protocol }
func (c CatalogComposition) Origin() Origin     { return c.origin }
func (c CatalogComposition) Platform() string   { return runtime.GOOS }

func (c CatalogComposition) Policy() capability.Policy {
	return c.routes.policy.profile.Policy()
}

type CatalogRouteID string

// CatalogRoute identifies a selected typed dispatcher and its complete
// resolver, policy and backend binding without exposing its command type.
type CatalogRoute struct{ binding *dispatchBinding }

func (r CatalogRoute) Backend() BackendID               { return r.binding.backend }
func (r CatalogRoute) Representation() RepresentationID { return r.binding.representation }

func (r CatalogRoute) Declared(key OperationKey) bool {
	if r.binding == nil {
		return false
	}
	_, ok := r.binding.declarations.byKey[key]
	return ok
}

func (r CatalogRoute) Eligible(key OperationKey) bool {
	if r.binding == nil {
		return false
	}
	declaration, declared := r.binding.declarations.byKey[key]
	return declared && r.binding.operationAdmission(declaration) == nil
}

// RootSourcesCovered verifies that the full effective transport view and its
// derived discovery routes agree on the exact rooted operation sources.
func (c CatalogComposition) RootSourcesCovered(active map[CatalogRoute]map[OperationKey]bool) bool {
	if c.routes == nil {
		return false
	}
	for _, route := range c.routes.routes {
		if discovery := route.binding.discovery; discovery != nil && discovery.eligible() {
			if (len(active[route]) == 0 && !route.discoveryExcluded()) || !discovery.activeSourcesCovered(active) {
				return false
			}
		}
	}
	for source, operations := range active {
		for key := range operations {
			declaration := source.binding.declarations.byKey[key]
			if !slices.ContainsFunc(declaration.Operands, rootOperand) || declaration.RootUse.Excluded {
				continue
			}
			if !declaration.RootUse.Discoverable || !c.coversRootSource(source, active) {
				return false
			}
		}
	}
	return true
}

func (c CatalogComposition) coversRootSource(source CatalogRoute, active map[CatalogRoute]map[OperationKey]bool) bool {
	covered := false
	for _, route := range c.routes.routes {
		if derivation := route.binding.discovery; derivation != nil && (len(active[route]) != 0 || route.discoveryExcluded()) {
			if !slices.Contains(derivation.sources, source) {
				return false
			}
			covered = true
		}
	}
	return covered
}

// Configuration may deliberately hide all discovery tools. Their bound
// derivation still proves coverage for independently enabled rooted tools.
func (r CatalogRoute) discoveryExcluded() bool {
	selection := r.binding.policy.profile.Policy().Selection()
	for _, key := range r.binding.declarations.keys {
		if !selection.Excludes(key) {
			return false
		}
	}
	return true
}

func (b *dispatchBinding) operationAdmission(declaration Declaration) error {
	policy := b.policy.profile.Policy()
	selection := policy.Selection()
	if selection.Excludes(declaration.Key) ||
		(declaration.Uses != nil && selection.Excludes(declaration.Uses.contract.origin)) {
		return policyDenial{}
	}
	if declaration.RootDiscovery {
		if b.discovery == nil || !b.discovery.eligible() {
			return ErrDenied
		}
	} else if !policy.Allows(declaration.Operation) {
		return policyDenial{risk: declaration.Operation.Risk() > policy.Ceiling()}
	}
	if _, supported := b.operations[declaration.Key]; !supported {
		return ErrUnsupported
	}
	// All currently bound dispatchers implement the bounded synchronous route.
	// A declared task requirement cannot silently execute on this route.
	_, err := declaration.Strategy.selectExecution(true, false, false)
	return err
}

// CatalogRoutes is built once at trusted composition and reused for each
// request assigned to its policy. Route IDs are local to the composition.
type CatalogRoutes struct {
	policy      *PolicyBinding
	routes      map[CatalogRouteID]CatalogRoute
	denialAudit ingressAudit
}

// BindCatalogRoutes requires a single policy and a common recorder across routes.
// The recorder may be absent on all routes when audit is disabled.
func BindCatalogRoutes(routes map[CatalogRouteID]CatalogRoute) (*CatalogRoutes, error) {
	if len(routes) == 0 {
		return nil, ErrMismatch
	}
	bound := &CatalogRoutes{routes: make(map[CatalogRouteID]CatalogRoute, len(routes))}
	seen := make(map[CatalogRoute]bool, len(routes))
	for id, route := range routes {
		if route.binding == nil || route.binding.policy == nil {
			return nil, ErrMismatch
		}
		recorder := route.binding.ingressAudit().recorder
		if bound.policy == nil {
			bound.policy = route.binding.policy
			bound.denialAudit.recorder = recorder
		} else if route.binding.policy != bound.policy || recorder != bound.denialAudit.recorder {
			return nil, ErrMismatch
		}
		bound.routes[id] = route
		seen[route] = true
	}
	for _, route := range bound.routes {
		if route.binding.discovery != nil {
			for _, source := range route.binding.discovery.sources {
				if !seen[source] {
					return nil, ErrMismatch
				}
			}
		}
	}
	if bound.denialAudit.recorder != nil {
		if defaultRoute, ok := bound.routes[""]; ok {
			// Preserve the existing direct composition's policy label.
			bound.denialAudit.policyID = defaultRoute.binding.id
		} else {
			// A catalog denial occurs before a route is selected.
			bound.denialAudit.policyID = PolicyID(rand.Text())
		}
	}
	return bound, nil
}

func (r *CatalogRoutes) Context(request Request) (CatalogContext, error) {
	if r == nil || request.diagnostic || !r.policy.accepts(request) || request.invocation != nil {
		return CatalogContext{}, ErrMismatch
	}
	return CatalogContext{request: request, composition: CatalogComposition{
		routes: r, protocol: request.Protocol(), origin: request.Caller().Origin(),
	}}, nil
}

func (c CatalogComposition) Route(id CatalogRouteID) (CatalogRoute, bool) {
	if c.routes == nil {
		return CatalogRoute{}, false
	}
	route, ok := c.routes.routes[id]
	return route, ok
}

// CatalogContext is issued by the route set for an authenticated, assigned
// request. It carries the exact request separately from its composition.
type CatalogContext struct {
	request     Request
	composition CatalogComposition
}

func (c CatalogContext) Composition() CatalogComposition { return c.composition }
func (c CatalogContext) Valid() bool {
	return c.composition.routes != nil
}

func (c CatalogContext) SameScope(other CatalogContext) bool {
	return c.Valid() && c.composition == other.composition && c.request.correlation == other.request.correlation
}

func (c CatalogContext) Declared(key OperationKey) bool {
	route, _ := c.composition.Route("")
	return route.Declared(key)
}

func (c CatalogContext) Eligible(key OperationKey) bool {
	route, _ := c.composition.Route("")
	return route.Eligible(key)
}

type catalogInvocationKey struct{}

type catalogInvocationBinding struct {
	route     CatalogRoute
	variants  []OperationKey
	attempted atomic.Bool
}

// CatalogInvocation carries a fresh request restricted to the exact route and
// variants admitted for one tool entry.
type CatalogInvocation struct{ request Request }

func (c CatalogContext) BindInvocation(id CatalogRouteID, variants []OperationKey) (CatalogInvocation, error) {
	route, ok := c.composition.Route(id)
	if !ok || len(variants) == 0 {
		return CatalogInvocation{}, ErrMismatch
	}
	for _, key := range variants {
		if !route.Eligible(key) {
			return CatalogInvocation{}, ErrMismatch
		}
	}
	request := c.request
	request.invocation = &catalogInvocationBinding{route: route, variants: slices.Clone(variants)}
	return CatalogInvocation{request}, nil
}

func (i CatalogInvocation) Request() Request { return i.request }

func (i CatalogInvocation) Context(ctx context.Context) context.Context {
	if ctx == nil || i.request.invocation == nil || ctx.Value(catalogInvocationKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, catalogInvocationKey{}, i.request.invocation)
}

func (i CatalogInvocation) Matches(route CatalogRoute) bool {
	return i.request.invocation != nil && i.request.invocation.route == route
}

func (i CatalogInvocation) Allows(key OperationKey) bool {
	return i.request.invocation != nil && slices.Contains(i.request.invocation.variants, key)
}

func (d *Dispatcher[C, R]) CatalogRoute() CatalogRoute { return CatalogRoute{d.binding} }

func (d *Dispatcher[C, R]) acceptsInvocation(ctx context.Context, request Request) bool {
	if ctx == nil {
		return false
	}
	if bound, _ := ctx.Value(catalogInvocationKey{}).(*catalogInvocationBinding); bound != nil && bound != request.invocation {
		return false
	}
	return request.invocation == nil || (CatalogInvocation{request}).Matches(d.CatalogRoute())
}

func (d *Dispatcher[C, R]) CatalogContext(request Request) (CatalogContext, error) {
	if d == nil {
		return CatalogContext{}, ErrMismatch
	}
	return d.catalog.Context(request)
}

// Backend identifies the actual selected registration. It is not a grant.
func (d *Dispatcher[C, R]) Backend() BackendID { return d.selected.ID }

func (d *Dispatcher[C, R]) OperationKeys(name OperationID) []OperationKey {
	var keys []OperationKey
	for _, key := range d.authorizer.declarations.keys {
		if key.Name == name {
			keys = append(keys, key)
		}
	}
	return keys
}
