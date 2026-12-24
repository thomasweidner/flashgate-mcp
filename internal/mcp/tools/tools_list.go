package tools

import (
	"encoding/json"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

// ListHandler handles the MCP tools/list method.
type ListHandler struct {
	registry *Registry
}

// NewListHandler creates a new tools/list handler.
func NewListHandler(registry *Registry) *ListHandler {
	return &ListHandler{
		registry: registry,
	}
}

// Method returns the MCP method name.
func (h *ListHandler) Method() string {
	return "tools/list"
}

// Handle handles the tools/list request.
func (h *ListHandler) Handle(ctx handlers.Context, rawParams json.RawMessage) (any, *protocol.Error) {
	fields, rpcErr := protocol.ParamsObject(rawParams, strictjson.LimitsFor(ctx.Context))
	if rpcErr != nil {
		return nil, rpcErr
	}
	if ctx.ProtocolVersion == revision.Stateless {
		if rpcErr := protocol.ValidateInlineRequest(fields); rpcErr != nil {
			return nil, rpcErr
		}
	}
	if rpcErr := protocol.ValidateListCursor(fields); rpcErr != nil {
		return nil, rpcErr
	}

	if h.registry.IsCatalog() {
		view, _, err := h.registry.activeView(ctx)
		if err != nil {
			return nil, invalidParamsError()
		}
		return view.ListResult(), nil
	}
	registeredTools := h.registry.List()

	result := make([]protocol.Tool, 0, len(registeredTools))
	for _, tool := range registeredTools {
		result = append(result, tool.Definition())
	}

	return map[string]any{
		"tools": result,
	}, nil
}

// ListResult projects the same complete catalog for admission and dispatch.
func (v *CatalogView) ListResult() any {
	result := map[string]any{"tools": v.wireDefinitions()}
	if v.privateCache {
		return revision.StableCatalogResult{Result: result}
	}
	return result
}
