package tools

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

const toolsCallMethod = "tools/call"

// CallHandler handles MCP tools/call requests.
type CallHandler struct {
	registry *Registry
}

// NewCallHandler creates a new tools/call handler.
func NewCallHandler(registry *Registry) *CallHandler {
	return &CallHandler{
		registry: registry,
	}
}

// Method returns the JSON-RPC method handled by this handler.
func (h *CallHandler) Method() string {
	return toolsCallMethod
}

// Handle executes the requested tool.
func (h *CallHandler) Handle(ctx handlers.Context, rawParams json.RawMessage) (any, *protocol.Error) {
	params, rpcErr := validateCallParams(rawParams, strictjson.LimitsFor(ctx.Context))
	if rpcErr != nil {
		return nil, rpcErr
	}

	execCtx := ctx.Context
	if execCtx == nil {
		if h.registry.IsCatalog() {
			return nil, invalidParamsError()
		}
		execCtx = context.Background()
	}

	ctx.Context = execCtx
	var entry registeredTool
	var binding execution.CatalogContext
	var ok bool
	if h.registry.IsCatalog() {
		view, scope, err := h.registry.activeView(ctx)
		if err != nil {
			if category := cancellationCategory(err); category != categoryUnknown {
				return callFailure(execCtx, filesystemToolError(category, ""))
			}
			return nil, invalidParamsError()
		}
		binding = scope
		entry, ok = view.entries[params.Name]
	} else {
		entry, ok = h.registry.lookup(params.Name)
	}
	if !ok {
		binding.RecordCatalogDenial()
		return nil, invalidParamsError()
	}
	result, err := entry.invoke(ctx, binding, params.Arguments)
	if err != nil {
		err = mapRetainedStateError(err)
	}
	if err == nil {
		wrapped, wrapErr := entry.contract.wrap(execCtx, result)
		if wrapErr == nil {
			if observe, _ := execCtx.Value(resultObserverKey{}).(func(string)); observe != nil {
				observe(result.Variant())
			}
			return wrapped, nil
		}
		err = wrapErr
		if errors.Is(wrapErr, errToolResultLimit) {
			err = mapFilesystemError(fs.ErrLimitExceeded)
		}
	}
	return callFailure(execCtx, err)
}

func callFailure(ctx context.Context, err error) (any, *protocol.Error) {
	var expected *toolExecutionError
	if !errors.As(err, &expected) || expected == nil {
		if category := cancellationCategory(err); category != categoryUnknown {
			expected = filesystemToolError(category, "")
		}
	}
	if expected != nil {
		wrapped, wrapErr := protocol.NewCallToolEffectErrorResultContext(ctx, string(expected.category), expected.message, string(expected.effect))
		if wrapErr == nil && (expected.effect == "" || wrappedResultFits(wrapped, resource.ResultLimit(ctx, math.MaxInt64))) {
			return wrapped, nil
		}
	}
	return nil, internalToolResultError()
}

type resultObserverKey struct{}

// ObserveResults attaches an in-process observer for validated tool results.
func ObserveResults(ctx context.Context, observe func(string)) context.Context {
	return context.WithValue(ctx, resultObserverKey{}, observe)
}

func (tool registeredTool) invoke(ctx handlers.Context, binding execution.CatalogContext, arguments json.RawMessage) (ToolResult, error) {
	if tool.bound != nil {
		invocation, err := binding.BindInvocation(tool.route, tool.variants)
		if err != nil {
			return ToolResult{}, err
		}
		ctx.Context = invocation.Context(ctx.Context)
		result, err := tool.bound(ctx, invocation, arguments)
		var invalid *toolExecutionError
		if errors.As(err, &invalid) && invalid.category == "invalid_arguments" {
			invocation.RecordInvalidArguments()
		}
		return result, err
	}
	return tool.execute(ctx, arguments)
}

func internalToolResultError() *protocol.Error {
	return &protocol.Error{
		Code:    protocol.ErrInternalError,
		Message: "internal error",
	}
}

type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

func validateCallParams(rawParams json.RawMessage, limits strictjson.Limits) (callParams, *protocol.Error) {
	fields, rpcErr := protocol.ParamsObject(rawParams, limits)
	if rpcErr != nil {
		return callParams{}, rpcErr
	}

	name, arguments, rpcErr := protocol.ParseToolCall(fields)
	if rpcErr != nil {
		return callParams{}, rpcErr
	}

	return callParams{
		Name:      name,
		Arguments: arguments,
	}, nil
}
