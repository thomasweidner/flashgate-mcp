package router

import (
	"encoding/json"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

func TestDiscoverRespectsProtocolEra(t *testing.T) {
	legacy := NewWithPolicy("flashgate", "test", revision.NewPolicy(protocol.ProtocolVersion))
	modern := NewWithPolicy("flashgate", "test", revision.NewPolicy(protocol.ProtocolVersion, revision.Stateless))
	oldRequest, err := revision.Inspect(nil)
	if err != nil {
		t.Fatal(err)
	}
	newRequest, err := revision.Inspect(json.RawMessage(`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []revision.Request{oldRequest, newRequest} {
		_, rpcErr := legacy.DispatchRevision(request, "server/discover", handlers.Context{})
		if rpcErr == nil || rpcErr.Code != protocol.ErrMethodNotFound {
			t.Fatalf("legacy-only discovery probe exposed modern era: %#v", rpcErr)
		}
	}
	_, rpcErr := modern.DispatchRevision(oldRequest, "server/discover", handlers.Context{})
	if rpcErr == nil || rpcErr.Code != protocol.ErrInvalidParams {
		t.Fatalf("candidate discovery without modern metadata: %#v", rpcErr)
	}
	result, rpcErr := modern.DispatchRevision(newRequest, "server/discover", handlers.Context{})
	if rpcErr != nil || result == nil {
		t.Fatalf("candidate discovery rejected complete metadata: %#v %#v", result, rpcErr)
	}
	for _, method := range []string{"tasks/get", "tasks/update", "tasks/cancel", "subscriptions/listen"} {
		result, rpcErr := modern.DispatchRevision(newRequest, method, handlers.Context{})
		if result != nil || rpcErr == nil || rpcErr.Code != protocol.ErrMethodNotFound {
			t.Fatalf("inactive %s returned %#v, %#v", method, result, rpcErr)
		}
	}
}

func TestRouterDispatchesRegisteredHandler(t *testing.T) {
	t.Parallel()

	router := New()
	handler := &testHandler{
		method: "test/method",
		result: map[string]any{
			"ok": true,
		},
	}

	router.Register(handler)

	result, rpcErr := router.Dispatch(
		"test/method",
		handlers.Context{},
		json.RawMessage(`{"value":"abc"}`),
	)

	if rpcErr != nil {
		t.Fatalf("expected no error, got %v", rpcErr)
	}

	resultMap, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("expected result map, got %#v", result)
	}

	if resultMap["ok"] != true {
		t.Fatalf("expected ok=true, got %#v", resultMap["ok"])
	}

	if handler.called != 1 {
		t.Fatalf("expected handler to be called once, got %d", handler.called)
	}

	if string(handler.params) != `{"value":"abc"}` {
		t.Fatalf("expected params to be forwarded unchanged, got %s", string(handler.params))
	}
}

func TestStatelessDiscoveryRejectsUnsupportedContinuation(t *testing.T) {
	r := NewWithPolicy("flashgate", "test", revision.NewPolicy(revision.Stateless))
	list := &testHandler{method: "tools/list", result: map[string]any{"tools": []any{}}}
	r.Register(list)
	for _, method := range []string{"server/discover", "tools/list"} {
		for _, field := range []string{"task", "requestState", "inputResponses"} {
			params := json.RawMessage(`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"` +
				field + `":null}`)
			result, err := r.Dispatch(method, handlers.Context{}, params)
			if result != nil || err == nil || err.Code != protocol.ErrInvalidParams || list.called != 0 {
				t.Fatalf("%s accepted unsupported %s: %#v, %#v", method, field, result, err)
			}
		}
	}
}

func TestRouterReturnsMethodNotFoundForUnknownMethod(t *testing.T) {
	t.Parallel()

	router := New()

	result, rpcErr := router.Dispatch(
		"missing/method",
		handlers.Context{},
		nil,
	)

	if result != nil {
		t.Fatalf("expected nil result, got %#v", result)
	}

	if rpcErr == nil {
		t.Fatal("expected rpc error")
	}

	if rpcErr.Code != protocol.ErrMethodNotFound {
		t.Fatalf("expected ErrMethodNotFound, got %d", rpcErr.Code)
	}
}

func TestRouterRequiresInspectedParamsBeforeDispatch(t *testing.T) {
	router := New()
	handler := &testHandler{method: "tools/list", result: map[string]any{"tools": []any{}}}
	router.Register(handler)
	result, rpcErr := router.Dispatch("tools/list", handlers.Context{}, []byte(`[1]`))
	if result != nil || rpcErr == nil || rpcErr.Code != protocol.ErrInvalidParams || handler.called != 0 {
		t.Fatalf("uninspected array entered tool dispatch: %v", rpcErr)
	}
	result, rpcErr = router.DispatchRevision(revision.Request{}, "tools/list", handlers.Context{})
	if result != nil || rpcErr == nil || rpcErr.Code != protocol.ErrInvalidParams || handler.called != 0 {
		t.Fatalf("zero revision request entered tool dispatch: %v", rpcErr)
	}
	if result, rpcErr := router.Dispatch("tools/list", handlers.Context{}, []byte(`{}`)); rpcErr != nil || result == nil || handler.called != 1 {
		t.Fatalf("validated parameters did not enter the registered handler exactly once: %v", rpcErr)
	}
}

func TestStatelessToolCallWithoutAParentContextKeepsItsWireContract(t *testing.T) {
	router := NewWithPolicy("flashgate", "test", revision.NewPolicy(protocol.ProtocolVersion, revision.Stateless))
	handler := &testHandler{method: "tools/call", result: map[string]any{"content": []any{}}}
	router.Register(handler)
	params := []byte(`{"name":"fixture","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}`)
	result, rpcErr := router.Dispatch("tools/call", handlers.Context{}, params)
	wire, ok := result.(map[string]json.RawMessage)
	if rpcErr != nil || !ok || handler.called != 1 || string(wire["resultType"]) != `"complete"` ||
		string(wire["content"]) != `[]` || len(wire["_meta"]) == 0 || wire["cacheScope"] != nil {
		t.Fatalf("stateless tool result lost its completion contract: %v", rpcErr)
	}
}

func TestRouterReturnsHandlerError(t *testing.T) {
	t.Parallel()

	router := New()
	expectedErr := &protocol.Error{
		Code:    protocol.ErrInvalidParams,
		Message: "invalid params",
	}

	router.Register(&testHandler{
		method: "test/error",
		err:    expectedErr,
	})

	result, rpcErr := router.Dispatch(
		"test/error",
		handlers.Context{},
		json.RawMessage(`{"invalid":true}`),
	)

	if result != nil {
		t.Fatalf("expected nil result, got %#v", result)
	}

	if rpcErr != expectedErr {
		t.Fatalf("expected handler error to be returned unchanged")
	}
}

func TestRouterRegisterOverridesExistingHandler(t *testing.T) {
	t.Parallel()

	router := New()

	first := &testHandler{
		method: "test/method",
		result: "first",
	}

	second := &testHandler{
		method: "test/method",
		result: "second",
	}

	router.Register(first)
	router.Register(second)

	result, rpcErr := router.Dispatch(
		"test/method",
		handlers.Context{},
		nil,
	)

	if rpcErr != nil {
		t.Fatalf("expected no error, got %v", rpcErr)
	}

	if result != "second" {
		t.Fatalf("expected second handler result, got %#v", result)
	}

	if first.called != 0 {
		t.Fatalf("expected first handler not to be called, got %d", first.called)
	}

	if second.called != 1 {
		t.Fatalf("expected second handler to be called once, got %d", second.called)
	}
}

type testHandler struct {
	method string
	result any
	err    *protocol.Error
	called int
	params json.RawMessage
}

func (h *testHandler) Method() string {
	return h.method
}

func (h *testHandler) Handle(_ handlers.Context, params json.RawMessage) (any, *protocol.Error) {
	h.called++
	h.params = append(json.RawMessage(nil), params...)

	if h.err != nil {
		return nil, h.err
	}

	return h.result, nil
}
