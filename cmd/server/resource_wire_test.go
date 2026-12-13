package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

func resourceWire(t *testing.T, root, settings, params, id string) ([]byte, json.RawMessage) {
	t.Helper()
	return resourceWireVersion(t, root, settings, params, id, protocol.ProtocolVersion)
}

func resourceWireVersion(t *testing.T, root, settings, params, id, version string) ([]byte, json.RawMessage) {
	t.Helper()
	document := configDocument(t, root, "work.allowed_capabilities=['files.read','files.write']\n"+settings)
	source := writeConfig(t, document)
	deps := defaultBootstrapDependencies(source)
	policy := revision.ProductionPolicy()
	if version == revision.Stateless {
		policy = mcpCandidatePolicy()
		deps.admitTools = func(registry *tools.Registry) error {
			return admitProfileForRevisions(registry, policy)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(params), &fields); err != nil {
			t.Fatal(err)
		}
		fields["_meta"] = json.RawMessage(`{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`)
		encoded, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		params = string(encoded)
	}
	deps.newRouter = func(name, version string, registry *tools.Registry) *router.Router {
		return mcpDispatchFixtureRouter(name, version, registry, policy)
	}
	input := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"method":"tools/call","params":%s}`+"\n", id, params)
	var reader io.Reader = strings.NewReader(input)
	if version == protocol.ProtocolVersion {
		reader = legacySession(reader)
	}
	var out, diagnostics bytes.Buffer
	if err := runWithIO(context.Background(), reader, &out, &diagnostics, deps); err != nil {
		t.Fatal(err)
	}
	wire := out.Bytes()
	if version == protocol.ProtocolVersion {
		var err error
		wire, err = afterLegacyHandshake(wire)
		if err != nil {
			t.Fatal(err)
		}
	}
	if diagnostics.Len() != 0 || bytes.Count(wire, []byte("\n")) != 1 {
		t.Fatal("incomplete STDIO frame", out.String(), diagnostics.String())
	}
	var response struct {
		Result json.RawMessage
		Error  *protocol.Error
	}
	if err := json.Unmarshal(wire, &response); err != nil {
		t.Fatal(err)
	}
	return wire, response.Result
}

const directoryCallID = `"directory-fixture"`
const directoryContent = `[{"type":"text","text":"See structuredContent for the result."}]`

type directoryWireFixture struct {
	root      string
	path      string
	count     int
	scanBytes int
	payload   []byte
}

type directoryWireBudgets struct{ entries, scan, result, frame int }

func directoryWireEntries(count int) []fs.Entry {
	entries := make([]fs.Entry, count)
	for i := range entries {
		entries[i] = fs.Entry{Name: fmt.Sprintf("entry-%05d.txt", i)}
	}
	return entries
}

func directoryWirePayload(t *testing.T, entries []fs.Entry) []byte {
	t.Helper()
	payload, err := json.Marshal(struct {
		Entries []fs.Entry `json:"entries"`
	}{entries})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func newDirectoryWireFixture(t *testing.T, path string, count int) directoryWireFixture {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, path)
	if path != "." {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	entries := directoryWireEntries(count)
	fixture := directoryWireFixture{root: root, path: path, count: count}
	for _, entry := range entries {
		if err := os.WriteFile(filepath.Join(dir, entry.Name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		fixture.scanBytes += len(entry.Name)
	}
	fixture.payload = directoryWirePayload(t, entries)
	return fixture
}

func directoryWireBounds(fixture directoryWireFixture) directoryWireBudgets {
	return directoryWireBudgets{entries: fixture.count, scan: fixture.scanBytes}
}

func directoryWireCall(t *testing.T, version string, fixture directoryWireFixture, limit directoryWireBudgets) ([]byte, json.RawMessage) {
	t.Helper()
	settings := fmt.Sprintf("max_list_entries=%d\nwork.max_scan_size=%d\n", limit.entries, limit.scan)
	if limit.result != 0 {
		settings += fmt.Sprintf("work.max_result_size=%d\n", limit.result)
	}
	if limit.frame != 0 {
		settings += fmt.Sprintf("[protocol]\nmax_response_size=%d\n", limit.frame)
	}
	params := fmt.Sprintf(`{"name":"list_directory","arguments":{"root_id":"work","path":%q}}`, fixture.path)
	return resourceWireVersion(t, fixture.root, settings, params, directoryCallID, version)
}

func checkDirectoryWire(t *testing.T, version, id string, count int, payload, frame []byte, result json.RawMessage) json.RawMessage {
	t.Helper()
	prefix := `{"jsonrpc":"2.0","id":` + id + `,"result":`
	if !bytes.HasPrefix(frame, []byte(prefix)) || !bytes.HasSuffix(frame, []byte("}\n")) ||
		len(frame) != len(prefix)+len(result)+len("}\n") {
		t.Fatalf("unexpected directory response frame: result bytes=%d frame bytes=%d", len(result), len(frame))
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(result, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["content"]) != directoryContent || !bytes.Equal(fields["structuredContent"], payload) {
		t.Fatalf("listing differs from the fixture of %d files", count)
	}
	if version != revision.Stateless {
		if len(fields) != 2 {
			t.Fatal("unexpected legacy result fields")
		}
		return nil
	}
	var meta map[string]map[string]string
	if len(fields) != 4 || string(fields["resultType"]) != `"complete"` || json.Unmarshal(fields["_meta"], &meta) != nil {
		t.Fatal("unexpected stateless result envelope")
	}
	server := meta["io.modelcontextprotocol/serverInfo"]
	if len(meta) != 1 || len(server) != 2 || server["name"] == "" || server["version"] == "" {
		t.Fatal("missing stateless server identity")
	}
	return fields["_meta"]
}

func checkExpandedDirectoryWire(t *testing.T, version string, reference, fixture directoryWireFixture, referenceFrame, referenceResult []byte, referenceMeta json.RawMessage) {
	t.Helper()
	growth := len(fixture.payload) - len(reference.payload)
	limit := directoryWireBudgets{fixture.count, fixture.scanBytes, len(referenceResult) + growth, len(referenceFrame) + growth}
	frame, result := directoryWireCall(t, version, fixture, limit)
	if meta := checkDirectoryWire(t, version, directoryCallID, fixture.count, fixture.payload, frame, result); !bytes.Equal(meta, referenceMeta) {
		t.Fatal("server identity changed for the larger result")
	}
	if len(result) != limit.result || len(frame) != limit.frame {
		t.Fatalf("exact directory bounds differ: result %d/%d, frame %d/%d", len(result), limit.result, len(frame), limit.frame)
	}
	t.Logf("entries=%d scan_bytes=%d result_bytes=%d frame_bytes=%d", fixture.count, fixture.scanBytes, len(result), len(frame))
}

func TestMCPConformanceNativeDirectoryBudgets(t *testing.T) {
	small := newDirectoryWireFixture(t, "small", 8)
	multiBatch := newDirectoryWireFixture(t, ".", 129)
	const framePrefix = `{"jsonrpc":"2.0","id":` + directoryCallID + `,"result":`
	for _, version := range mcpConformanceVersions {
		t.Run(version, func(t *testing.T) {
			smallFrame, smallResult := directoryWireCall(t, version, small, directoryWireBounds(small))
			smallMeta := checkDirectoryWire(t, version, directoryCallID, small.count, small.payload, smallFrame, smallResult)
			t.Run("multi-batch", func(t *testing.T) {
				checkExpandedDirectoryWire(t, version, small, multiBatch, smallFrame, smallResult, smallMeta)
			})
			for _, name := range []string{"entry-budget", "scan-budget", "result-budget", "frame-budget"} {
				t.Run(name, func(t *testing.T) {
					limit := directoryWireBudgets{small.count, small.scanBytes, len(smallResult), len(smallFrame)}
					switch name {
					case "entry-budget":
						limit.entries--
					case "scan-budget":
						limit.scan--
					case "result-budget":
						limit.result--
					case "frame-budget":
						limit.frame--
					}
					frame, result := directoryWireCall(t, version, small, limit)
					if !bytes.HasPrefix(frame, []byte(framePrefix)) || !bytes.HasSuffix(frame, []byte("}\n")) || len(frame) > limit.frame {
						t.Fatalf("directory limit produced an unexpected response frame of %d bytes", len(frame))
					}
					if version == revision.Stateless {
						var fields map[string]json.RawMessage
						if err := json.Unmarshal(result, &fields); err != nil {
							t.Fatal(err)
						}
						if string(fields["resultType"]) != `"complete"` || !bytes.Equal(fields["_meta"], smallMeta) {
							t.Fatal("directory limit error lost its stateless completion metadata")
						}
						result = mcpResultEnvelope(t, fields)
					}
					payload, err := mcptest.DecodeCallToolResult(result)
					if err != nil || !payload.IsError || payload.HasStructuredContent {
						t.Fatalf("directory limit did not return a bounded tool error: %v", err)
					}
					failure, _ := payload.TextContent.(map[string]any)
					if len(failure) != 2 || failure["category"] != "limit_exceeded" || failure["message"] != "filesystem error: limit exceeded" {
						t.Fatal("unexpected directory limit error")
					}
				})
			}
		})
	}
}

type directoryResultFilesystem struct {
	fs.FileSystem
	entries []fs.Entry
}

func (f directoryResultFilesystem) List(fs.Operand) ([]fs.Entry, error) {
	return f.entries, nil
}

func TestMCPConformanceDirectoryResultProtocol(t *testing.T) {
	// Each directory entry accounts for eight JSON input-parser tokens.
	// Use a complete valid outgoing result larger than that input budget.
	count := strictjson.DefaultMaxTokens/8 + 1
	entries := directoryWireEntries(count)
	payload := directoryWirePayload(t, entries)
	const params = `{"name":"list_directory","arguments":{"root_id":"work","path":"."}}`
	for _, version := range mcpConformanceVersions {
		t.Run(version, func(t *testing.T) {
			limits := fs.DefaultLimits()
			limits.MaxResultSize = int64(len(payload) + 1024)
			registry, _ := mcpWireRegistry(t, true, 1024, limits, func(base fs.FileSystem) fs.FileSystem {
				return directoryResultFilesystem{FileSystem: base, entries: entries}
			})
			input := mcpRequest("tools/call", params, version)
			if version == protocol.ProtocolVersion {
				transcript, err := io.ReadAll(legacySession(strings.NewReader(input)))
				if err != nil {
					t.Fatal(err)
				}
				input = string(transcript)
			}
			wire, err := mcpStdout(t.Context(), mcpRouter(registry, version == revision.Stateless), input)
			if err != nil {
				t.Fatal(err)
			}
			if version == protocol.ProtocolVersion {
				wire, err = afterLegacyHandshake(wire)
				if err != nil {
					t.Fatal(err)
				}
			}
			var response struct {
				Result json.RawMessage
			}
			if bytes.Count(wire, []byte("\n")) != 1 || json.Unmarshal(wire, &response) != nil {
				t.Fatalf("expected one complete protocol frame, got %d bytes", len(wire))
			}
			checkDirectoryWire(t, version, "1", count, payload, wire, response.Result)
		})
	}
}

func TestResourceStatelessCompletionBoundaries(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "source"), []byte("<>\n\u2028"), 0600); err != nil {
		t.Fatal(err)
	}
	const params = `{"name":"read_file","arguments":{"root_id":"work","path":"source"}}`
	const id = `"<id>"`
	baseline, result := resourceWireVersion(t, root, "", params, id, revision.Stateless)
	if !bytes.Contains(result, []byte(`"resultType":"complete"`)) || bytes.Contains(result, []byte(`"isError":true`)) {
		t.Fatal(string(result))
	}
	for _, delta := range []int{0, -1} {
		out, r := resourceWireVersion(t, root, fmt.Sprintf("work.max_result_size=%d\n", len(result)+delta), params, id, revision.Stateless)
		if delta == 0 {
			if !bytes.Equal(out, baseline) {
				t.Fatal("exact completed result denied")
			}
		} else if !bytes.Contains(r, []byte("limit_exceeded")) {
			t.Fatal("revision metadata escaped root cap", string(r))
		}
		out, r = resourceWireVersion(t, root, fmt.Sprintf("[protocol]\nmax_response_size=%d\n", len(baseline)+delta), params, id, revision.Stateless)
		if delta == 0 {
			if !bytes.Equal(out, baseline) {
				t.Fatal("exact completed frame denied")
			}
		} else if bytes.Equal(out, baseline) || bytes.Contains(r, []byte(`"size":`)) {
			t.Fatal("completed frame bypass")
		}
	}
	const write = `{"name":"write_file","arguments":{"root_id":"work","path":"target","content":"ok"}}`
	baseline, result = resourceWireVersion(t, root, "[profiles]\nbase_profile_id='write'\n", write, id, revision.Stateless)
	if err := os.Remove(filepath.Join(root, "target")); err != nil {
		t.Fatal(err)
	}
	for _, settings := range []string{fmt.Sprintf("work.max_result_size=%d\n", len(result)-1), fmt.Sprintf("[protocol]\nmax_response_size=%d\n", len(baseline)-1)} {
		out, _ := resourceWireVersion(t, root, settings+"[profiles]\nbase_profile_id='write'\n", write, id, revision.Stateless)
		if bytes.Contains(out, []byte(`"written":true`)) {
			t.Fatal("oversize completed write receipt succeeded")
		}
		if _, err := os.Stat(filepath.Join(root, "target")); !os.IsNotExist(err) {
			t.Fatal("revision overhead denied after mutation", err)
		}
	}
}

func TestResourceResultAndFramedWireBoundaries(t *testing.T) {
	root := t.TempDir()
	content := []byte("<>\n\x00\u2028\"\\")
	if err := os.WriteFile(filepath.Join(root, "source"), content, 0600); err != nil {
		t.Fatal(err)
	}
	const params = `{"name":"read_file","arguments":{"root_id":"work","path":"source","max_bytes":1000000}}`
	id := fmt.Sprintf("%q", strings.Repeat("<", 48))
	baseline, result := resourceWire(t, root, "", params, id)
	if bytes.Contains(result, []byte(`"isError":true`)) {
		t.Fatal(string(result))
	}
	for _, delta := range []int{0, -1} {
		out, r := resourceWire(t, root, fmt.Sprintf("work.max_result_size=%d\n", len(result)+delta), params, id)
		if delta == 0 {
			if !bytes.Equal(out, baseline) {
				t.Fatal("exact result changed wire")
			}
		} else if !bytes.Contains(r, []byte("limit_exceeded")) {
			t.Fatal("escaping bypass", string(r))
		}
		out, r = resourceWire(t, root, fmt.Sprintf("[protocol]\nmax_response_size=%d\n", len(baseline)+delta), params, id)
		if delta == 0 {
			if !bytes.Equal(out, baseline) {
				t.Fatal("exact frame denied", string(out))
			}
		} else if bytes.Equal(out, baseline) || bytes.Contains(r, []byte(`"size":`)) {
			t.Fatal("frame overflow returned payload")
		}
	}
}

func TestResourceWireDenialsHaveNoMutationAndNoStartupWrite(t *testing.T) {
	for _, field := range []string{"work.max_result_size=1\n", "[protocol]\nmax_response_size=200\n"} {
		root := t.TempDir()
		out, _ := resourceWire(t, root, field+"[profiles]\nbase_profile_id='write'\n", `{"name":"write_file","arguments":{"root_id":"work","path":"denied","content":"abc"}}`, `"bounded-receipt"`)
		if bytes.Contains(out, []byte(`"written":true`)) {
			t.Fatal("denied write success")
		}
		if _, err := os.Stat(filepath.Join(root, "denied")); !os.IsNotExist(err) {
			t.Fatal("result denial changed files", err)
		}
	}
	root := t.TempDir()
	document := configDocument(t, root, "max_file_size='10MiB'\nmax_scan_size='1,234 B'\n")
	source := writeConfig(t, document)
	before, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if err := runWithIO(context.Background(), strings.NewReader(""), &out, &diagnostics, defaultBootstrapDependencies(source)); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(source)
	if err != nil || string(actual) != document || !before.ModTime().Equal(after.ModTime()) || !os.SameFile(before, after) {
		t.Fatal("startup rewrote size spelling")
	}
}
