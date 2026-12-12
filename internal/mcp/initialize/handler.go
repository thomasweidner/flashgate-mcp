package initialize

import (
	"encoding/json"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

const method = "initialize"

// Handler handles MCP initialize requests.
type Handler struct {
	serverName    string
	serverVersion string
	instructions  func(handlers.Context) (string, *protocol.Error)
}

// NewHandler creates a new initialize handler.
func NewHandler(serverName string, serverVersion string) *Handler {
	return NewWithInstructions(serverName, serverVersion, nil)
}

// NewWithInstructions binds initialization to the active tool catalog.
func NewWithInstructions(serverName, serverVersion string, instructions func(handlers.Context) (string, *protocol.Error)) *Handler {
	return &Handler{
		serverName:    serverName,
		serverVersion: serverVersion,
		instructions:  instructions,
	}
}

// Method returns the JSON-RPC method handled by this handler.
func (h *Handler) Method() string {
	return method
}

// Handle processes an initialize request.
func (h *Handler) Handle(ctx handlers.Context, rawParams json.RawMessage) (any, *protocol.Error) {
	limits := strictjson.LimitsFor(ctx.Context)
	fields, rpcErr := protocol.ParamsObject(rawParams, limits)
	if rpcErr != nil {
		return nil, rpcErr
	}

	if rpcErr := protocol.ValidateInitialize(fields, limits); rpcErr != nil {
		return nil, rpcErr
	}

	var instructions string
	if h.instructions != nil {
		instructions, rpcErr = h.instructions(ctx)
		if rpcErr != nil {
			return nil, rpcErr
		}
	}
	return response{
		ProtocolVersion: protocol.ProtocolVersion,
		Capabilities: serverCapabilities{
			Tools: toolsCapability{},
		},
		ServerInfo: implementation{
			Name:    h.serverName,
			Version: h.serverVersion,
		},
		Instructions: instructions,
	}, nil
}

type response struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    serverCapabilities `json:"capabilities"`
	ServerInfo      implementation     `json:"serverInfo"`
	Instructions    string             `json:"instructions,omitempty"`
}

type serverCapabilities struct {
	Tools toolsCapability `json:"tools"`
}

type toolsCapability struct{}

type implementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}
