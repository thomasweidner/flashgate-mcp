package server

import (
	"context"
	"errors"
	"io"

	"github.com/thomasweidner/flashgate-mcp/internal/diagnostics"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/transport"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

// Server is the MCP server runtime.
type Server struct {
	transport            *transport.Transport
	router               *router.Router
	maxMessageBytes      int64
	maxArgumentBytes     int64
	maxCatalogFrameBytes int64
	diagnostics          *diagnostics.Logger
}

// Options contains optional server runtime limits and diagnostics.
type Options struct {
	MaxMessageBytes      int64
	MaxArgumentBytes     int64
	MaxResponseBytes     int64
	MaxCatalogFrameBytes int64
	Diagnostics          *diagnostics.Logger
}

// New creates a new MCP server.
func New(in io.Reader, out io.Writer, router *router.Router) *Server {
	return NewWithOptions(in, out, router, Options{})
}

// NewWithOptions creates a new MCP server with explicit runtime options.
func NewWithOptions(in io.Reader, out io.Writer, router *router.Router, options Options) *Server {
	return &Server{
		transport:            transport.NewWithLimits(in, out, options.MaxMessageBytes, options.MaxResponseBytes),
		router:               router,
		maxMessageBytes:      options.MaxMessageBytes,
		maxArgumentBytes:     options.MaxArgumentBytes,
		maxCatalogFrameBytes: options.MaxCatalogFrameBytes,
		diagnostics:          options.Diagnostics,
	}
}

// Run starts the MCP request loop.
func (s *Server) Run(ctx context.Context) error {
	state := awaitInitialize
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		message, err := s.transport.ReadMessage()
		if err != nil {
			if err == io.EOF {
				return nil
			}

			if errors.Is(err, transport.ErrMessageTooLarge) {
				s.logDebug("jsonrpc message limit exceeded")
				if writeErr := s.writeError(ctx, nil, &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "invalid request"}); writeErr != nil {
					return writeErr
				}
				continue
			}

			return err
		}

		if err := s.process(ctx, message, &state); err != nil {
			return err
		}
	}
}

func (s *Server) handleRequest(ctx context.Context, request protocol.Request, selected revision.Request) (response protocol.Response) {
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logDebug("handler panic recovered")
			response = protocol.Response{
				JSONRPC: protocol.JSONRPCVersion,
				ID:      request.ID,
				Error: &protocol.Error{
					Code:    protocol.ErrInternalError,
					Message: "internal error",
				},
			}
		}
	}()

	result, rpcErr := s.router.DispatchRevision(
		selected,
		request.Method,
		handlers.Context{Context: ctx},
	)

	if rpcErr != nil {
		return protocol.Response{
			JSONRPC: protocol.JSONRPCVersion,
			ID:      request.ID,
			Error:   rpcErr,
		}
	}
	if result == nil {
		return protocol.Response{JSONRPC: protocol.JSONRPCVersion, ID: request.ID, Error: &protocol.Error{
			Code: protocol.ErrInternalError, Message: "internal error",
		}}
	}

	return protocol.Response{
		JSONRPC: protocol.JSONRPCVersion,
		ID:      request.ID,
		Result:  result,
	}
}

func (s *Server) logDebug(format string, args ...any) {
	if s.diagnostics != nil {
		s.diagnostics.Debugf(format, args...)
	}
}
