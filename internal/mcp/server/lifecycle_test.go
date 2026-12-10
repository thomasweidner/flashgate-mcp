package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/initialize"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/transport"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

func TestLegacyLifecycleAndRejectedRequestIsolation(t *testing.T) {
	const call = `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"fixture"}}` + "\n"
	const invalidNotification = `{"jsonrpc":"2.0","method":"notifications/initialized","params":{"_meta":false}}` + "\n"
	const noCapabilities = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"test","version":"1"}}}` + "\n"
	const duplicate = `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"fixture","arguments":{"path":"a","\u0070ath":"b"}}}` + "\n"
	const requestWithNotificationMethod = `{"jsonrpc":"2.0","id":4,"method":"notifications/initialized"}` + "\n"
	r := router.New()
	r.Register(initialize.NewHandler("fixture", "1"))
	tool := &testHandler{method: "tools/call", result: struct{}{}}
	r.Register(tool)
	input := initializedFrame + call + noCapabilities + initializeFrame + invalidNotification +
		requestWithNotificationMethod + call + initializedFrame + initializeFrame + duplicate + call
	var output bytes.Buffer
	if err := New(strings.NewReader(input), &output, r).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	responses := decodeResponses(t, output.String())
	want := []int{protocol.ErrInvalidRequest, protocol.ErrInvalidParams, 0,
		protocol.ErrInvalidRequest, protocol.ErrInvalidRequest, protocol.ErrInvalidRequest,
		protocol.ErrParseError, 0}
	if tool.called != 1 || len(responses) != len(want) {
		t.Fatalf("dispatches=%d, stdout=%q", tool.called, output.String())
	}
	for i, response := range responses {
		if (want[i] == 0) != (response.Error == nil) || response.Error != nil && response.Error.Code != want[i] {
			t.Errorf("response %d: %+v", i, response)
		}
	}
}

func TestUnsupportedToolLifecycleStopsBeforeHandler(t *testing.T) {
	for _, version := range []string{protocol.ProtocolVersion, revision.Stateless} {
		t.Run(version, func(t *testing.T) {
			r := router.NewWithPolicy("fixture", "1", revision.NewPolicy(version))
			r.Register(initialize.NewHandler("fixture", "1"))
			tool := &testHandler{method: "tools/call", result: struct{}{}}
			r.Register(tool)
			var input strings.Builder
			meta := `"example.org/description":"fixture"`
			if version == revision.Stateless {
				meta += `,"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}`
			} else {
				input.WriteString(initializeFrame + initializedFrame)
			}
			const call = `{"jsonrpc":"2.0","id":"fixture","method":"tools/call","params":{"name":"fixture","_meta":{`
			input.WriteString(call + meta + `},"task":{},"requestState":"opaque","inputResponses":{}}}` + "\n")
			var output bytes.Buffer
			if err := New(strings.NewReader(input.String()), &output, r).Run(t.Context()); err != nil {
				t.Fatal(err)
			}
			responses := decodeResponses(t, output.String())
			if tool.called != 0 || len(responses) == 0 {
				t.Fatalf("dispatches=%d, stdout=%q", tool.called, output.String())
			}
			last := responses[len(responses)-1]
			if last.Error == nil || last.Error.Code != protocol.ErrInvalidParams {
				t.Fatalf("lifecycle rejection missing: %q", output.String())
			}
		})
	}
}

func TestInitializeLimitAndFlushNeverActivateConnection(t *testing.T) {
	const list = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"
	r := router.New()
	r.Register(initialize.NewHandler("fixture", "1"))
	tool := &testHandler{method: "tools/list", result: struct{}{}}
	r.Register(tool)
	input := initializeFrame + initializedFrame + list
	var output bytes.Buffer
	const limit = 85
	if err := NewWithOptions(strings.NewReader(input), &output, r, Options{MaxResponseBytes: limit}).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	responses := decodeResponses(t, output.String())
	if len(responses) != 2 || responses[0].Error == nil || responses[0].Error.Code != protocol.ErrInternalError ||
		responses[1].Error == nil || responses[1].Error.Code != protocol.ErrInvalidRequest || tool.called != 0 {
		t.Fatalf("dispatches=%d, stdout=%q", tool.called, output.String())
	}
	for _, line := range bytes.SplitAfter(output.Bytes(), []byte{'\n'}) {
		if len(line) > limit {
			t.Fatalf("wrote %d bytes beyond %d", len(line), limit)
		}
	}
	fault := errors.New("injected flush failure")
	if err := New(strings.NewReader(input), failOutput{fault}, r).Run(t.Context()); !errors.Is(err, fault) || tool.called != 0 {
		t.Fatalf("dispatches=%d, error=%v", tool.called, err)
	}
}

type failOutput struct{ cause error }

func (w failOutput) Write([]byte) (int, error) { return 0, w.cause }

func TestUnrepresentableErrorsAndIncompleteInputDoNotDispatch(t *testing.T) {
	const ping = `{"jsonrpc":"2.0","id":2,"method":"ping"}`
	handler := &testHandler{method: "ping", result: struct{}{}}
	r := router.New()
	r.Register(handler)
	for _, input := range []string{
		"{\n" + ping + "\n",
		`{"jsonrpc":"2.0","id":"` + strings.Repeat("<", 81) + `","method":false}` + "\n" + ping + "\n",
	} {
		var output bytes.Buffer
		err := NewWithOptions(strings.NewReader(input), &output, r, Options{MaxResponseBytes: 64}).Run(t.Context())
		if !errors.Is(err, transport.ErrResponseTooLarge) || output.Len() != 0 || handler.called != 0 {
			t.Fatalf("dispatches=%d, stdout=%q, error=%v", handler.called, output.String(), err)
		}
	}
	if err := New(strings.NewReader(ping), io.Discard, r).Run(t.Context()); err != io.ErrUnexpectedEOF || handler.called != 0 {
		t.Fatalf("dispatches=%d, error=%v", handler.called, err)
	}
}

func TestStatelessRequiredErrorDataUsesEntireFrameLimit(t *testing.T) {
	r := router.NewWithPolicy("fixture", "1", revision.NewPolicy(revision.Stateless))
	const input = `{"jsonrpc":"2.0","id":"<fixture>","method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2099-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}` + "\n"
	var full bytes.Buffer
	if err := New(strings.NewReader(input), &full, r).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	baseline := full.Bytes()
	response := decodeSingleResponse(t, string(baseline))
	if response.Error == nil || response.Error.Code != protocol.ErrUnsupportedProtocolVersion ||
		!bytes.Contains(response.Error.Data, []byte(`"supported":["2026-07-28"]`)) {
		t.Fatalf("missing required error data: %s", baseline)
	}
	for _, delta := range []int{0, -1} {
		var out bytes.Buffer
		err := NewWithOptions(strings.NewReader(input), &out, r, Options{MaxResponseBytes: int64(len(baseline) + delta)}).Run(t.Context())
		if delta == 0 && (err != nil || !bytes.Equal(out.Bytes(), baseline)) {
			t.Fatalf("exact error frame rejected: %q, %v", out.Bytes(), err)
		}
		if delta < 0 && (!errors.Is(err, transport.ErrResponseTooLarge) || out.Len() != 0) {
			t.Fatalf("oversized error frame leaked output: %q, %v", out.Bytes(), err)
		}
	}
}

func TestEncodedIDSizeMatchesEncoder(t *testing.T) {
	for _, input := range []string{
		`42`, `90071992547409931234567890`, `1e+9999`, `"\u0061\u003c"`,
		"\"<>&\u2028\u2029�💾\"", `"\\<"`,
	} {
		id := json.RawMessage(input)
		encoded, err := json.Marshal(id)
		if err != nil || int64(len(encoded)) != encodedIDSize(id) {
			t.Fatalf("ID encoding size mismatch for %q: %q, %v", input, encoded, err)
		}
	}
}

func TestStatelessDispatchRequiresRoomForTheExactEncodedResponseID(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, id string
		limit    int64
		accepted bool
	}{
		{"raw ID exhausts frame", strings.Repeat("x", 80), 80, false},
		{"escaped ID exhausts frame", strings.Repeat("<", 16), 80, false},
		{"escaped ID fits", "<&>\u2028", 512, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := router.NewWithPolicy("fixture", "1", revision.NewPolicy(revision.Stateless))
			handler := &testHandler{method: "tools/list", result: struct{}{}}
			r.Register(handler)
			input := `{"jsonrpc":"2.0","id":"` + test.id +
				`","method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}` + "\n"
			var output bytes.Buffer
			err := NewWithOptions(strings.NewReader(input), &output, r, Options{MaxResponseBytes: test.limit}).Run(t.Context())
			if !test.accepted {
				if !errors.Is(err, transport.ErrResponseTooLarge) || handler.called != 0 || output.Len() != 0 {
					t.Fatalf("oversized correlation ID reached dispatch or stdout: calls %d, bytes %d, error %v",
						handler.called, output.Len(), err)
				}
				return
			}
			if err != nil || handler.called != 1 || int64(output.Len()) > test.limit {
				t.Fatalf("admissible correlation ID did not complete: calls %d, bytes %d, error %v",
					handler.called, output.Len(), err)
			}
			response := decodeSingleResponse(t, output.String())
			var decoded string
			if err := json.Unmarshal(response.ID, &decoded); err != nil || decoded != test.id || response.Error != nil {
				t.Fatalf("stateless response failed to retain the request ID: %q, %v", decoded, err)
			}
		})
	}
}

func TestServerStopsBeforeNextFrameWhenOversizeResponseCannotBeWritten(t *testing.T) {
	t.Parallel()
	const maximum = 128
	const next = `{"jsonrpc":"2.0","id":9,"method":"ping"}` + "\n"
	input := strings.NewReader(strings.Repeat("x", maximum+1) + "\n" + next)
	r := router.New()
	handler := &testHandler{method: "ping", result: struct{}{}}
	r.Register(handler)
	err := NewWithOptions(input, failOutput{io.ErrClosedPipe}, r, Options{MaxMessageBytes: maximum}).Run(t.Context())
	if !errors.Is(err, io.ErrClosedPipe) || handler.called != 0 {
		t.Fatalf("server continued after the framing error response failed: calls %d, error %v", handler.called, err)
	}
}

func TestLegacyServerRejectsTheAbsenceOfAHandlerResult(t *testing.T) {
	t.Parallel()
	r := router.New()
	handler := &testHandler{method: "ping"}
	r.Register(handler)
	const input = `{"jsonrpc":"2.0","id":17,"method":"ping"}` + "\n"
	var output bytes.Buffer
	if err := New(strings.NewReader(input), &output, r).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	response := decodeSingleResponse(t, output.String())
	if handler.called != 1 || string(response.ID) != "17" || response.Result != nil ||
		response.Error == nil || response.Error.Code != protocol.ErrInternalError || response.Error.Message != "internal error" {
		t.Fatalf("legacy response represented a missing result as success: %s", output.String())
	}
}

func TestStatelessOnlyServerDoesNotDispatchLegacyToolCalls(t *testing.T) {
	t.Parallel()
	r := router.NewWithPolicy("fixture", "1", revision.NewPolicy(revision.Stateless))
	handler := &testHandler{method: "tools/list", result: struct{}{}}
	r.Register(handler)
	const input = `{"jsonrpc":"2.0","id":19,"method":"tools/list"}` + "\n"
	var output bytes.Buffer
	if err := New(strings.NewReader(input), &output, r).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	response := decodeSingleResponse(t, output.String())
	if handler.called != 0 || string(response.ID) != "19" || response.Result != nil ||
		response.Error == nil || response.Error.Code != protocol.ErrInvalidParams {
		t.Fatalf("legacy request reached a stateless-only tool handler: %s", output.String())
	}
}
