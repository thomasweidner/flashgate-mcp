package router

import (
	"context"
	"sync"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/discovery"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

// Router dispatches method calls to registered handlers.
type Router struct {
	handlers           map[string]handlers.Handler
	mu                 sync.RWMutex
	policy             revision.Policy
	name               string
	version            string
	toolResultOverhead int64
	instructions       func(handlers.Context) (string, bool, *protocol.Error)
}

// New creates a new router.
func New() *Router {
	return NewWithPolicy("flashgate", "0.0.0-dev", revision.ProductionPolicy())
}

// NewWithPolicy injects an exact revision set into the same production router.
func NewWithPolicy(name, version string, policy revision.Policy) *Router {
	return NewWithInstructions(name, version, policy, nil)
}

// NewWithInstructions binds stateless discovery to the active tool catalog.
func NewWithInstructions(name, version string, policy revision.Policy, instructions func(handlers.Context) (string, bool, *protocol.Error)) *Router {
	var overhead int64
	if policy.Enabled(revision.Stateless) {
		overhead = revision.CompletionOverhead("tools/call", name, version)
	}
	return &Router{
		handlers:           make(map[string]handlers.Handler),
		policy:             policy,
		name:               name,
		version:            version,
		toolResultOverhead: overhead,
		instructions:       instructions,
	}
}

// Register registers a handler.
func (r *Router) Register(handler handlers.Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.handlers[handler.Method()] = handler
}

// AcceptsLegacy reports whether the connection can negotiate the legacy revision.
func (r *Router) AcceptsLegacy() bool {
	return r.policy.Enabled(protocol.ProtocolVersion)
}

// Dispatch dispatches a method call.
func (r *Router) Dispatch(method string, ctx handlers.Context, params []byte) (any, *protocol.Error) {
	limits := strictjson.LimitsFor(ctx.Context)
	request, rpcErr := revision.InspectWithLimits(params, limits)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !request.IsStateless() {
		if rpcErr := request.ValidateMethod(method, 0, limits); rpcErr != nil {
			return nil, rpcErr
		}
	}
	return r.DispatchRevision(request, method, ctx)
}

// DispatchRevision selects the exact wire contract without changing handlers.
func (r *Router) DispatchRevision(request revision.Request, method string, ctx handlers.Context) (any, *protocol.Error) {
	if !request.Valid() {
		return nil, protocol.InvalidParams()
	}
	version := request.Version()
	if method == "server/discover" {
		if !r.policy.Enabled(revision.Stateless) {
			return nil, &protocol.Error{Code: protocol.ErrMethodNotFound, Message: "method not found"}
		}
		if !request.IsStateless() {
			return nil, &protocol.Error{Code: protocol.ErrInvalidParams, Message: "invalid params"}
		}
	}
	if request.IsStateless() && version != revision.Stateless {
		return nil, revision.UnsupportedContext(ctx.Context, version, r.policy)
	}
	if !r.policy.Enabled(version) {
		return nil, revision.UnsupportedContext(ctx.Context, version, r.policy)
	}
	ctx.ProtocolVersion = version
	if version == revision.Stateless {
		if method != "server/discover" && method != "tools/list" && method != "tools/call" {
			return nil, &protocol.Error{Code: protocol.ErrMethodNotFound, Message: "method not found"}
		}
		if rpcErr := request.ValidateMethod(method, 0, strictjson.LimitsFor(ctx.Context)); rpcErr != nil {
			return nil, rpcErr
		}
		if method == "server/discover" {
			result := discovery.Result(r.policy)
			var stable bool
			if r.instructions != nil {
				instructions, qualified, rpcErr := r.instructions(ctx)
				if rpcErr != nil {
					return nil, rpcErr
				}
				result.Instructions = instructions
				stable = qualified
			}
			if stable {
				return revision.CompleteContext(ctx.Context, revision.StableCatalogResult{Result: result}, method, r.name, r.version)
			}
			return revision.CompleteContext(ctx.Context, result, method, r.name, r.version)
		}
	}
	r.mu.RLock()
	handler, ok := r.handlers[method]
	r.mu.RUnlock()

	if !ok {
		return nil, &protocol.Error{
			Code:    protocol.ErrMethodNotFound,
			Message: "method not found",
		}
	}

	if version == revision.Stateless && method == "tools/call" {
		if ctx.Context == nil {
			ctx.Context = context.Background()
		}
		ctx.Context = resource.WithResultOverhead(ctx.Context, r.toolResultOverhead)
	}
	result, rpcErr := handler.Handle(ctx, request.Params())
	if rpcErr != nil || version == protocol.ProtocolVersion {
		return result, rpcErr
	}
	return revision.CompleteContext(ctx.Context, result, method, r.name, r.version)
}
