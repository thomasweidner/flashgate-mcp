package ping

import (
	"encoding/json"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

func TestPingReturnsEmptyResultOnlyForValidParameters(t *testing.T) {
	t.Parallel()

	handler := Handler{}
	if handler.Method() != "ping" {
		t.Fatalf("registered method = %q", handler.Method())
	}
	ctx := handlers.Context{Context: t.Context(), ProtocolVersion: protocol.ProtocolVersion}
	for _, raw := range []json.RawMessage{nil, json.RawMessage(`{}`)} {
		result, err := handler.Handle(ctx, raw)
		if _, ok := result.(struct{}); err != nil || !ok {
			t.Fatalf("valid ping result = %#v, error = %+v", result, err)
		}
	}
	if result, err := handler.Handle(ctx, json.RawMessage(`[]`)); result != nil || err == nil || err.Code != protocol.ErrInvalidParams {
		t.Fatalf("invalid ping result = %#v, error = %+v", result, err)
	}
}
