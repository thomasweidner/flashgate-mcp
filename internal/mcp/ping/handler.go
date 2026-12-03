// Package ping implements the initialized-revision MCP ping receiver.
package ping

import (
	"encoding/json"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

// Handler returns an empty result for a validated ping request.
type Handler struct{}

func (Handler) Method() string { return "ping" }

func (Handler) Handle(ctx handlers.Context, params json.RawMessage) (any, *protocol.Error) {
	if _, rpcErr := protocol.ParamsObject(params, strictjson.LimitsFor(ctx.Context)); rpcErr != nil {
		return nil, rpcErr
	}
	return struct{}{}, nil
}
