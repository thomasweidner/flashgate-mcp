package revision

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

func TestCompletionOverheadUsesActualWireFields(t *testing.T) {
	for _, method := range []string{"tools/call", "tools/list"} {
		for _, name := range []string{"flashgate", "<>\"\\\u2028", strings.Repeat("v", 128)} {
			value := protocol.CallToolResult{Content: []protocol.ContentBlock{protocol.NewTextContent("<payload>\n")}, StructuredContent: json.RawMessage(`{"size":10}`)}
			before, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			after, rpcErr := Complete(value, method, name, "version")
			if rpcErr != nil {
				t.Fatal(rpcErr)
			}
			encoded, err := json.Marshal(after)
			if err != nil {
				t.Fatal(err)
			}
			if got := CompletionOverhead(method, name, "version"); got != int64(len(encoded)-len(before)) {
				t.Fatal(method, name, got, len(encoded)-len(before))
			}
		}
	}
}

func TestInspectRequiresValidPerRequestMetadata(t *testing.T) {
	bad := []string{
		`{"_meta":null}`,
		`{"_meta":[]}`,
		`{"_meta":{"io.modelcontextprotocol/clientCapabilities":{}}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":1,"io.modelcontextprotocol/clientCapabilities":{}}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":null,"io.modelcontextprotocol/clientCapabilities":{}}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":[]}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":[],"io.modelcontextprotocol/clientInfo":{}}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":1,"version":"1"}}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/logLevel":"trace"}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{"extensions":{"unqualified":{}}}}}`,
		`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"bad/name!":true}}`,
	}
	for _, raw := range bad {
		_, rpcErr := Inspect(json.RawMessage(raw))
		if rpcErr == nil || rpcErr.Code != protocol.ErrInvalidParams {
			t.Fatalf("expected invalid params for %s: %#v", raw, rpcErr)
		}
	}
	valid := `{"name":"read_file","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{"extensions":{"com.example/tool":{}}},"io.modelcontextprotocol/clientInfo":{"name":"client","version":"1"},"io.modelcontextprotocol/logLevel":"notice","com.example/future":true}}`
	request, rpcErr := Inspect(json.RawMessage(valid))
	if rpcErr != nil || request.Version() != Stateless || string(request.Params()) != valid {
		t.Fatalf("unexpected stateless request: %#v %#v", request, rpcErr)
	}
	for _, version := range []string{"2025-11-25", "future", "draft-x", "2026-99-99", "unknown-revision", ""} {
		encoded, _ := json.Marshal(map[string]any{"_meta": map[string]any{
			protocolVersionKey: version, clientCapabilitiesKey: map[string]any{},
		}})
		request, rpcErr := Inspect(encoded)
		if rpcErr != nil || !request.IsStateless() || request.Version() != version {
			t.Fatalf("string version %q was rejected before policy evaluation: %#v %#v", version, request, rpcErr)
		}
	}
}

func TestUnsupportedListsEnabledRevisions(t *testing.T) {
	for _, policy := range []Policy{ProductionPolicy(), NewPolicy(protocol.ProtocolVersion)} {
		for _, requested := range []string{"2025-11-25", "future", "draft-x", "2026-99-99"} {
			rpcErr := Unsupported(requested, policy)
			if rpcErr.Code != protocol.ErrUnsupportedProtocolVersion {
				t.Fatalf("unexpected error code: %#v", rpcErr)
			}
			var data struct {
				Requested string   `json:"requested"`
				Supported []string `json:"supported"`
			}
			if err := json.Unmarshal(rpcErr.Data, &data); err != nil || data.Requested != requested {
				t.Fatalf("unexpected unsupported data: %s: %v", rpcErr.Data, err)
			}
			expected := []string{protocol.ProtocolVersion}
			if policy.Enabled(Stateless) {
				expected = append(expected, Stateless)
			}
			if len(data.Supported) != len(expected) || strings.Join(data.Supported, ",") != strings.Join(expected, ",") {
				t.Fatalf("incorrect supported revisions: %s", rpcErr.Data)
			}
		}
	}
}

func TestCompleteDoesNotMutateDomainResult(t *testing.T) {
	domain := map[string]any{"tools": []any{}}
	result, rpcErr := Complete(domain, "tools/list", "flashgate", "test")
	if rpcErr != nil || len(domain) != 1 {
		t.Fatalf("domain result mutated or failed: %#v %#v", domain, rpcErr)
	}
	wire := result.(map[string]json.RawMessage)
	if string(wire["resultType"]) != `"complete"` || string(wire["ttlMs"]) != `0` || string(wire["cacheScope"]) != `"private"` {
		t.Fatalf("missing stateless fields: %#v", wire)
	}
}

func TestDirectSTDIOPolicyIsPlatformBound(t *testing.T) {
	for _, platform := range []string{"windows", "linux", "darwin"} {
		for _, architecture := range []string{"amd64", "arm64"} {
			policy := DirectSTDIOPolicy(platform, architecture)
			modern := architecture == "amd64" && platform != "darwin"
			if !policy.Enabled(protocol.ProtocolVersion) || policy.Enabled(Stateless) != modern {
				t.Fatalf("unexpected revisions on %s/%s: %v", platform, architecture, policy.Supported())
			}
		}
	}
}

func TestCompletePreservesLargeBoundedStructuredResult(t *testing.T) {
	type entry struct {
		Name  string `json:"name"`
		Size  int    `json:"size"`
		IsDir bool   `json:"is_dir"`
	}
	listing := struct {
		Entries []entry `json:"entries"`
	}{Entries: make([]entry, 40_000)}
	for index := range listing.Entries {
		listing.Entries[index] = entry{Name: "record-" + strconv.Itoa(index), Size: index}
	}
	want, err := json.Marshal(listing)
	if err != nil {
		t.Fatal(err)
	}
	domain := protocol.CallToolResult{
		Content:           []protocol.ContentBlock{protocol.NewTextContent("Directory entries")},
		StructuredContent: want,
	}
	body, err := json.Marshal(domain)
	if err != nil {
		t.Fatal(err)
	}
	limit := int64(len(body)) + CompletionOverhead("tools/call", "flashgate", "test")
	ctx := resource.WithWireResultLimit(context.Background(), limit)
	result, rpcErr := CompleteContext(ctx, domain, "tools/call", "flashgate", "test")
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	wire := result.(map[string]json.RawMessage)
	if !bytes.Equal(wire["structuredContent"], want) || string(wire["resultType"]) != `"complete"` {
		t.Fatal("completion changed the structured result or its result class")
	}
	encoded, err := json.Marshal(wire)
	if err != nil || int64(len(encoded)) != limit {
		t.Fatalf("completed result length %d does not match budget %d: %v", len(encoded), limit, err)
	}

	tight := resource.WithWireResultLimit(context.Background(), int64(len(body)-1))
	if _, rpcErr := CompleteContext(tight, domain, "tools/call", "flashgate", "test"); rpcErr == nil {
		t.Fatal("over-budget result was accepted")
	}
}
