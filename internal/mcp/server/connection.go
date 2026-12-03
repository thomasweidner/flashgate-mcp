package server

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/transport"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

func (s *Server) process(ctx context.Context, message []byte, state *phase) error {
	limits := strictjson.Limits{Bytes: s.maxMessageBytes}
	request, rpcErr := protocol.ParseRequest(message, limits)
	if rpcErr != nil {
		s.logDebug("jsonrpc envelope error code=%d", rpcErr.Code)
		return s.writeError(ctx, request.ID, rpcErr)
	}

	if request.ID == nil {
		// Notifications never cause a response or enter domain dispatch.
		if request.Method == initialized && *state == awaitInitialized {
			selected, rpcErr := revision.InspectWithLimits(request.Params, limits)
			if rpcErr == nil && !selected.IsStateless() {
				*state = operating
				return nil
			}
		}
		s.logDebug("jsonrpc notification ignored")
		return nil
	}
	if request.Method == "tools/call" && s.maxArgumentBytes > 0 &&
		int64(len(request.Params)) > s.maxArgumentBytes {
		return s.writeError(ctx, request.ID, protocol.InvalidParams())
	}
	selected, rpcErr := revision.InspectWithLimits(request.Params, limits)
	if rpcErr != nil {
		return s.writeError(ctx, request.ID, rpcErr)
	}
	if !selected.IsStateless() {
		if rpcErr := selected.ValidateMethod(request.Method, s.maxArgumentBytes, limits); rpcErr != nil {
			return s.writeError(ctx, request.ID, rpcErr)
		}
	}
	if rpcErr := s.admitRequest(request, selected, *state); rpcErr != nil {
		return s.writeError(ctx, request.ID, rpcErr)
	}

	allowance, err := s.resultAllowance(request.ID)
	if err != nil {
		return err
	}
	ctx = resource.WithWireResultLimit(ctx, allowance)
	ctx = strictjson.WithLimits(ctx, limits)
	response := s.handleRequest(ctx, request, selected)
	wroteOriginal, err := s.writeResponse(ctx, response)
	if err == nil && wroteOriginal && response.Error == nil &&
		!selected.IsStateless() && request.Method == "initialize" {
		*state = awaitInitialized
	}
	return err
}

func (s *Server) resultAllowance(id json.RawMessage) (int64, error) {
	limit := s.transport.ResponseLimit()
	if int64(len(id)) > limit-int64(len(resultFrameOverhead)+len("{}")) {
		return 0, transport.ErrResponseTooLarge
	}
	encodedID := encodedIDSize(id)
	if encodedID > limit-int64(len(resultFrameOverhead)+len("{}")) {
		return 0, transport.ErrResponseTooLarge
	}
	return limit - encodedID - int64(len(resultFrameOverhead)), nil
}

const resultFrameOverhead = `{"jsonrpc":"2.0","id":,"result":}` + "\n"

// A validated string ID has already escaped control bytes and quotes. The
// legacy-compatible encoder adds HTML and JSONP escaping to raw ID strings.
func encodedIDSize(id json.RawMessage) int64 {
	size := int64(len(id))
	if len(id) == 0 || id[0] != '"' {
		return size
	}
	for i, b := range id {
		switch b {
		case '<', '>', '&':
			size += 5
		case 0xe2:
			if i+2 < len(id) && id[i+1] == 0x80 && (id[i+2] == 0xa8 || id[i+2] == 0xa9) {
				size += 3
			}
		}
	}
	return size
}

func (s *Server) writeResponse(ctx context.Context, response protocol.Response) (bool, error) {
	if response.ID == nil {
		response.ID = json.RawMessage("null")
	}
	if response.Error != nil && (response.Error.Unrepresentable ||
		int64(len(response.ID))+int64(len(response.Error.Data))+int64(len(response.Error.Message)) >=
			s.transport.ResponseLimit()) {
		return false, transport.ErrResponseTooLarge
	}
	err := s.transport.WriteMessageContext(ctx, response)
	if !errors.Is(err, transport.ErrResponseTooLarge) && !errors.Is(err, transport.ErrResponseEncoding) {
		return err == nil, err
	}
	s.logDebug("jsonrpc response failed bounded serialization")
	if response.Error != nil {
		// Error data can be required by the revision. An incomplete error is
		// not a valid alternative to an oversized complete error.
		return false, err
	}
	response.Result = nil
	response.Error = &protocol.Error{Code: protocol.ErrInternalError, Message: "internal error"}
	return false, s.transport.WriteMessageContext(ctx, response)
}

func (s *Server) writeError(ctx context.Context, id json.RawMessage, rpcErr *protocol.Error) error {
	_, err := s.writeResponse(ctx, protocol.Response{JSONRPC: protocol.JSONRPCVersion, ID: id, Error: rpcErr})
	return err
}
