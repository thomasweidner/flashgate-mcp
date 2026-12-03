package server

import (
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

type phase uint8

const (
	awaitInitialize phase = iota
	awaitInitialized
	operating
)

const initialized = "notifications/initialized"

func (s *Server) admitRequest(request protocol.Request, selected revision.Request, state phase) *protocol.Error {
	if selected.IsStateless() {
		return nil
	}
	switch request.Method {
	case initialized:
		return &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "invalid request"}
	case "server/discover":
		// A modern client's compatibility probe must reach the revision router.
	case "initialize":
		if state != awaitInitialize {
			return &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "invalid request"}
		}
	case "ping":
		// Legacy ping is available both before and after the handshake.
	default:
		if !s.router.AcceptsLegacy() {
			return protocol.InvalidParams()
		}
		if state != operating {
			return &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "invalid request"}
		}
	}
	return nil
}
