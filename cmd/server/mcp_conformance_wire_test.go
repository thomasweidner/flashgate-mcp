package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

func TestMCPConformanceMutationResultBudgetPrecedesEffects(t *testing.T) {
	tests := []struct {
		tool string
		args string
	}{
		{"write_file", `{"root_id":"work","path":"new.txt","content":"new"}`},
		{"create_directory", `{"root_id":"work","path":"new-directory"}`},
		{"delete_path", `{"root_id":"work","path":"seed.txt"}`},
		{"copy_path", `{"source_root_id":"work","target_root_id":"work","source":"seed.txt","target":"new.txt"}`},
		{"move_path", `{"source_root_id":"work","target_root_id":"work","source":"seed.txt","target":"new.txt"}`},
	}
	for _, version := range mcpConformanceVersions {
		t.Run(version, func(t *testing.T) {
			registry, _, root := mcpEffectiveRegistry(t, false, wireFileLimit, fs.DefaultLimits(), version)
			router := mcpRouter(registry, version == revision.Stateless)
			before := fixtureEntryNames(t, root)
			for _, test := range tests {
				t.Run(test.tool, func(t *testing.T) {
					checkMCPResultBudgetRefusal(t, router, version, test.tool, test.args, 80)
					if after := fixtureEntryNames(t, root); !slices.Equal(before, after) {
						t.Fatalf("refusal changed the fixture entries: %v, want %v", after, before)
					}
					data, err := os.ReadFile(filepath.Join(root, "seed.txt"))
					if err != nil || string(data) != "seed" {
						t.Fatalf("refusal changed the seed: %q, %v", data, err)
					}
				})
			}
		})
	}
}

func TestMCPConformanceReadResultBudgetWithholdsSuccessData(t *testing.T) {
	tests := []struct {
		tool string
		args string
	}{
		{"list_directory", `{"root_id":"work","path":"."}`},
		{"read_file", `{"root_id":"work","path":"seed.txt"}`},
		{"get_path_info", `{"root_id":"work","path":"seed.txt"}`},
		{"list_roots", `{}`},
		{"get_root_info", `{"root_id":"work"}`},
	}
	for _, version := range mcpConformanceVersions {
		t.Run(version, func(t *testing.T) {
			registry, _, _ := mcpEffectiveRegistry(t, true, wireFileLimit, fs.DefaultLimits(), version)
			r := mcpRouter(registry, version == revision.Stateless)
			for _, test := range tests {
				t.Run(test.tool, func(t *testing.T) {
					checkMCPResultBudgetRefusal(t, r, version, test.tool, test.args, 1)
				})
			}
		})
	}
}

func checkMCPResultBudgetRefusal(t *testing.T, r *router.Router, version, tool, args string, limit int64) {
	t.Helper()
	params := `{"name":` + strconv.Quote(tool) + `,"arguments":` + args + `}`
	ctx := resource.WithResultLimit(t.Context(), limit)
	response := mcpOperationWire(t, ctx, r, strings.NewReader(mcpRequest("tools/call", params, version)), version)
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(response["result"], &envelope); err != nil ||
		string(response["id"]) != "1" || response["error"] != nil {
		t.Fatalf("expected a correlated tool refusal: %v", err)
	}
	mcpCheckRevisionResult(t, envelope, version, false)
	result, err := mcptest.DecodeCallToolResult(mcpResultEnvelope(t, envelope))
	if err != nil || !result.IsError || envelope["structuredContent"] != nil {
		t.Fatalf("expected a tool refusal without success data: %v", err)
	}
	body, ok := result.TextContent.(map[string]any)
	if !ok || len(body) != 2 || body["category"] != "limit_exceeded" || body["message"] != "filesystem error: limit exceeded" {
		t.Fatalf("unexpected result-budget refusal: %v", body)
	}
}

func fixtureEntryNames(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestMCPConformanceWireNegatives(t *testing.T) {
	t.Run("read-file-encoding", verifyReadFileEncoding)
	t.Run("strict-request-admission", verifyStrictRequestAdmission)
	t.Run("unsupported-tool-lifecycle", verifyUnsupportedToolLifecycle)
	t.Run("bounded-response-loss", verifyBoundedResponseLoss)
	for _, candidate := range []bool{false, true} {
		version := protocol.ProtocolVersion
		if candidate {
			version = revision.Stateless
		}
		registry, _, _ := mcpEffectiveRegistry(t, false, wireFileLimit, fs.DefaultLimits(), version)
		r := mcpRouter(registry, candidate)
		for _, test := range []struct {
			method string
			params string
			code   int
		}{
			{"unknown/method", `{}`, protocol.ErrMethodNotFound},
			{"resources/list", `{}`, protocol.ErrMethodNotFound},
			{"prompts/list", `{}`, protocol.ErrMethodNotFound},
			{"subscriptions/listen", `{}`, protocol.ErrMethodNotFound},
			{"tools/call", `{"name":"unknown","arguments":{}}`, protocol.ErrInvalidParams},
			{"tools/call", `{"name":"read_file","arguments":{"root_id":"work","path":42}}`, 0},
			{"tools/call", `{"name":"read_file","arguments":{"root_id":"work","path":"seed.txt","unexpected":true}}`, 0},
			{"tools/call", `{"name":"read_file","arguments":{"root_id":"work","path":"seed.txt","maxBytes":4}}`, 0},
			{"tools/call", `{"name":"read_file","arguments":{"root_id":"work","path":"seed.txt","max_bytes":4,"maxBytes":4}}`, 0},
		} {
			response := mcpOperationWire(t, t.Context(), r, strings.NewReader(mcpRequest(test.method, test.params, version)), version)
			if test.code == 0 {
				var result map[string]json.RawMessage
				if response["error"] != nil || json.Unmarshal(response["result"], &result) != nil || string(result["isError"]) != "true" || result["structuredContent"] != nil {
					t.Fatalf("registered-tool argument error lost its CallToolResult contract: %s", response["result"])
				}
				mcpCheckRevisionResult(t, result, version, false)
				continue
			}
			var rpcError protocol.Error
			if err := json.Unmarshal(response["error"], &rpcError); err != nil || rpcError.Code != test.code {
				t.Fatalf("%s/%s: expected %d: %s", version, test.method, test.code, response["error"])
			}
		}
		mcpWire(t, r, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"+`{"jsonrpc":"2.0","method":"unknown/notification"}`+"\n", 0)
		for _, raw := range []string{`{`, `[]`, `{"jsonrpc":"1.0","id":1,"method":"tools/list"}`, `{"jsonrpc":"2.0","id":{},"method":"tools/list"}`} {
			response := mcpWire(t, r, raw+"\n", 1)[0]
			var rpcError protocol.Error
			if err := json.Unmarshal(response["error"], &rpcError); err != nil || (rpcError.Code != protocol.ErrParseError && rpcError.Code != protocol.ErrInvalidRequest) {
				t.Fatalf("malformed envelope accepted: %s", response["error"])
			}
		}
	}
}

func verifyUnsupportedToolLifecycle(t *testing.T) {
	for _, version := range mcpConformanceVersions {
		t.Run(version, func(t *testing.T) {
			registry, _, root := mcpEffectiveRegistry(t, false, wireFileLimit, fs.DefaultLimits(), version)
			r := mcpRouter(registry, version == revision.Stateless)
			fields := []string{
				`"task":{"ttl":1000}`, `"task":null`,
				`"requestState":"opaque","inputResponses":{}`, `"requestState":false`,
				`"inputResponses":{}`, `"inputResponses":[]`,
			}
			for i, field := range fields {
				name := "rejected-" + strconv.Itoa(i)
				params := `{"name":"write_file","arguments":{"root_id":"work","path":"` + name + `","content":"data"},` + field + `}`
				response := mcpOperationWire(t, t.Context(), r, strings.NewReader(mcpRequest("tools/call", params, version)), version)
				var rpcErr protocol.Error
				if err := json.Unmarshal(response["error"], &rpcErr); err != nil || rpcErr.Code != protocol.ErrInvalidParams || string(response["id"]) != "1" {
					t.Fatalf("%s: expected correlated Invalid params: %s", field, response["error"])
				}
				if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
					t.Fatalf("%s: rejected call had a native effect: %v", field, err)
				}
			}
			const allowed = `{"name":"write_file","_meta":{"example.org/description":"fixture"},"arguments":{"root_id":"work","path":"ordinary","content":"data"}}`
			response := mcpOperationWire(t, t.Context(), r, strings.NewReader(mcpRequest("tools/call", allowed, version)), version)
			if !bytes.Contains(response["result"], []byte(`"written":true`)) {
				t.Fatalf("ordinary authorized call failed: %s", response["error"])
			}
			if data, err := os.ReadFile(filepath.Join(root, "ordinary")); err != nil || string(data) != "data" {
				t.Fatalf("ordinary write unavailable: %v", err)
			}
		})
	}
}

func verifyStrictRequestAdmission(t *testing.T) {
	root := t.TempDir()
	path := writeConfig(t, configDocument(t, root, "work.allowed_capabilities=['files.read','files.write']\n"+profileSettings(false)))
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write_file","arguments":{"root_id":"work","path":"rejected","\u0070ath":"also-rejected","content":"x"}}}` + "\r\n" +
		`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"write_file","arguments":{"root_id":"work","path":"notification","content":"x"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":90071992547409931234567890,"method":"tools/call","params":{"name":"write_file","arguments":{"root_id":"work","path":"admitted","content":"�"}}}` + "\n"
	var out, diagnostics bytes.Buffer
	if err := runWithIO(t.Context(), legacySession(strings.NewReader(input)), &out, &diagnostics, defaultBootstrapDependencies(path)); err != nil {
		t.Fatal(err)
	}
	wire, err := afterLegacyHandshake(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	responses := mcpResponses(t, wire, 2)
	var rpcErr protocol.Error
	if err := json.Unmarshal(responses[0]["error"], &rpcErr); err != nil || rpcErr.Code != protocol.ErrParseError ||
		string(responses[0]["id"]) != "null" || string(responses[1]["id"]) != "90071992547409931234567890" ||
		!bytes.Contains(responses[1]["result"], []byte(`"written":true`)) {
		t.Fatalf("unexpected transcript: %s", wire)
	}
	if data, err := os.ReadFile(filepath.Join(root, "admitted")); err != nil || string(data) != "�" {
		t.Fatalf("valid UTF-8 write unavailable: %v", err)
	}
	for _, file := range []string{"rejected", "also-rejected", "notification"} {
		if _, err := os.Stat(filepath.Join(root, file)); !os.IsNotExist(err) {
			t.Fatalf("rejected request had a native effect: %s: %v", file, err)
		}
	}
}

func verifyBoundedResponseLoss(t *testing.T) {
	root := t.TempDir()
	path := writeConfig(t, configDocument(t, root, "work.allowed_capabilities=['files.read','files.write']\n"+profileSettings(false)))
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write_file","arguments":{"root_id":"work","path":"first","content":"persisted"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"write_file","arguments":{"root_id":"work","path":"second","content":"do not dispatch"}}}` + "\n"
	fault := errors.New("injected post-initialize write failure")
	out := &failAfterHandshake{fault: fault}
	var diagnostics bytes.Buffer
	err := runWithIO(t.Context(), legacySession(strings.NewReader(input)), out, &diagnostics, defaultBootstrapDependencies(path))
	if !errors.Is(err, fault) || out.failedWrites != 1 {
		t.Fatalf("failed writes=%d, error=%v", out.failedWrites, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "first")); err != nil || string(data) != "persisted" {
		t.Fatalf("admitted effect lost after transport failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "second")); !os.IsNotExist(err) {
		t.Fatalf("effect after transport failure: %v", err)
	}
}

type failAfterHandshake struct {
	handshakeWritten bool
	failedWrites     int
	fault            error
}

func (w *failAfterHandshake) Write(p []byte) (int, error) {
	if !w.handshakeWritten {
		w.handshakeWritten = true
		return len(p), nil
	}
	w.failedWrites++
	return 0, w.fault
}

func verifyReadFileEncoding(t *testing.T) {
	for _, version := range mcpConformanceVersions {
		for _, readOnly := range []bool{false, true} {
			registry, _, root := mcpEffectiveRegistry(t, readOnly, wireFileLimit, fs.DefaultLimits(), version)
			r := mcpRouter(registry, version == revision.Stateless)
			valid := []byte("\ufeffGruß 💾\r\n<&>\x00\u2028")
			invalid := append([]byte("private-body-marker"), 0xff)
			for _, fixture := range []struct {
				file string
				data []byte
			}{
				{"utf8.txt", valid},
				{"empty.txt", nil},
				{"invalid.txt", invalid},
			} {
				if err := os.WriteFile(filepath.Join(root, fixture.file), fixture.data, 0o600); err != nil {
					t.Fatal(err)
				}
				result := mcpResult(t, r, "tools/call",
					`{"name":"read_file","arguments":{"root_id":"work","path":"`+fixture.file+`"}}`, version)
				mcpCheckRevisionResult(t, result, version, false)
				envelope := mcpResultEnvelope(t, result)
				if fixture.file == "invalid.txt" {
					decoded, err := mcptest.DecodeCallToolResult(envelope)
					if err != nil || !decoded.IsError || decoded.HasStructuredContent {
						t.Fatalf("%s read-only=%t: invalid bytes were not rejected: %s, %v", version, readOnly, envelope, err)
					}
					body := decoded.TextContent.(map[string]any)
					if body["category"] != "invalid_text_encoding" || body["message"] != "file text is not valid UTF-8" {
						t.Fatalf("invalid encoding must return only its safe category and message: %s", envelope)
					}
					continue
				}
				decoded, err := mcptest.DecodeSplitCallToolResult(envelope)
				if err != nil || decoded.IsError || decoded.TextContent != string(fixture.data) ||
					string(result["structuredContent"]) != `{"size":`+strconv.Itoa(len(fixture.data))+`}` {
					t.Fatalf("%s read-only=%t: file text or raw size changed: %s, %v", version, readOnly, envelope, err)
				}
			}
		}
	}
}

func TestMCPConformanceFilesystemNameRoundTrip(t *testing.T) {
	const name = "Gr\u00fc\u00dfe-\ufffd.txt"
	for _, version := range mcpConformanceVersions {
		t.Run(version, func(t *testing.T) {
			registry, _, root := mcpEffectiveRegistry(t, true, wireFileLimit, fs.DefaultLimits(), version)
			if err := os.Rename(filepath.Join(root, "seed.txt"), filepath.Join(root, name)); err != nil {
				t.Fatal(err)
			}
			router := mcpRouter(registry, version == revision.Stateless)
			list := mcpResult(t, router, "tools/call", `{"name":"list_directory","arguments":{"root_id":"work","path":"."}}`, version)
			mcpCheckRevisionResult(t, list, version, false)
			listReceipt, err := mcptest.DecodeSplitCallToolResult(mcpResultEnvelope(t, list))
			if err != nil || listReceipt.IsError || !listReceipt.HasStructuredContent {
				t.Fatalf("invalid listing envelope: %v", err)
			}
			var listing struct {
				Entries []fs.Entry `json:"entries"`
			}
			if err := json.Unmarshal(list["structuredContent"], &listing); err != nil ||
				len(listing.Entries) != 1 || listing.Entries[0] != (fs.Entry{Name: name, Size: 4}) {
				t.Fatalf("listing did not preserve the exact Unicode name: %v, %v", listing, err)
			}

			encodedName, err := json.Marshal(listing.Entries[0].Name)
			if err != nil {
				t.Fatal(err)
			}
			stat := mcpResult(t, router, "tools/call",
				`{"name":"get_path_info","arguments":{"root_id":"work","path":`+string(encodedName)+`}}`, version)
			mcpCheckRevisionResult(t, stat, version, false)
			statReceipt, err := mcptest.DecodeCallToolResult(mcpResultEnvelope(t, stat))
			if err != nil || statReceipt.IsError || !statReceipt.HasStructuredContent {
				t.Fatalf("invalid metadata envelope: %v", err)
			}
			var metadata struct {
				Path   string `json:"path"`
				Exists bool   `json:"exists"`
				fs.Metadata
			}
			if err := json.Unmarshal(stat["structuredContent"], &metadata); err != nil ||
				!metadata.Exists || metadata.Path != name || metadata.Metadata != (fs.Metadata{Name: name, Size: 4}) {
				t.Fatalf("metadata did not preserve the listed Unicode identity: %v, %v", metadata, err)
			}
		})
	}
}

func TestMCPConformanceLegacyNegotiation(t *testing.T) {
	registry, _, _ := mcpEffectiveRegistry(t, false, wireFileLimit, fs.DefaultLimits(), protocol.ProtocolVersion)
	r := mcpRouter(registry, false)
	for _, proposed := range []string{protocol.ProtocolVersion, revision.Stateless, "2030-01-01"} {
		result := mcpResult(t, r, "initialize", `{"protocolVersion":"`+proposed+`","capabilities":{},"clientInfo":{"name":"contract","version":"1"}}`, protocol.ProtocolVersion)
		if string(result["protocolVersion"]) != `"2025-11-25"` {
			t.Fatalf("invalid exact-revision negotiation: %s", result["protocolVersion"])
		}
		mcpCheckRevisionResult(t, result, protocol.ProtocolVersion, false)
	}
}

func TestMCPConformanceCrossRevisionStateless(t *testing.T) {
	registry, _, _ := mcpEffectiveRegistry(t, true, wireFileLimit, fs.DefaultLimits(), revision.Stateless)
	r := mcpRouter(registry, true)
	// Ordinary requests succeed before discovery; an intervening legacy request
	// cannot enable, disable or supply metadata for the following request.
	requests := mcpRequest("tools/list", `{}`, revision.Stateless) +
		mcpRequest("initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}`, protocol.ProtocolVersion) +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		mcpRequest("tools/list", `{}`, protocol.ProtocolVersion) +
		mcpRequest("tools/list", `{}`, revision.Stateless)
	responses := mcpWire(t, r, requests, 4)
	for i, version := range []string{revision.Stateless, protocol.ProtocolVersion, protocol.ProtocolVersion, revision.Stateless} {
		var result map[string]json.RawMessage
		if err := json.Unmarshal(responses[i]["result"], &result); err != nil {
			t.Fatal(err)
		}
		mcpCheckRevisionResult(t, result, version, version == revision.Stateless)
	}
	// Self-reported client extensions and capabilities cannot expose write tools.
	request := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write_file","arguments":{"root_id":"work","path":"blocked.txt","content":"x"},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{"tools":{},"extensions":{"io.modelcontextprotocol/tasks":{}}}}}}` + "\n"
	response := mcpWire(t, r, request, 1)[0]
	var rpcError protocol.Error
	if err := json.Unmarshal(response["error"], &rpcError); err != nil || rpcError.Code != protocol.ErrInvalidParams {
		t.Fatal("client metadata bypassed read-only profile")
	}
}

// The helper process executes the real startup/configuration and STDIO loop.
// The candidate is never injected into this path.
func TestMCPConformanceProcessHelper(t *testing.T) {
	if os.Getenv("FLASHGATE_MCP_CONFORMANCE_HELPER") != "1" {
		return
	}
	os.Exit(runMain(context.Background(), []string{"--config", os.Args[len(os.Args)-1]}, os.Stdout, os.Stderr, run))
}

func TestMCPConformanceSTDIOProcess(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, readOnly := range []bool{false, true} {
		_, root := mcpRegistry(t, readOnly)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		settings := profileSettings(readOnly)
		if !readOnly {
			settings = "work.allowed_capabilities = ['files.read', 'files.write']\n" + settings
		}
		configPath := writeConfig(t, configDocument(t, root, settings))
		command := exec.CommandContext(ctx, executable, "-test.run=^TestMCPConformanceProcessHelper$", "--", configPath)
		command.WaitDelay = time.Second
		for _, entry := range os.Environ() {
			key := strings.ToUpper(strings.SplitN(entry, "=", 2)[0])
			if !strings.HasPrefix(key, "MCP_") && key != "FLASHGATE_MCP_CONFORMANCE_HELPER" {
				command.Env = append(command.Env, entry)
			}
		}
		command.Env = append(command.Env, "FLASHGATE_MCP_CONFORMANCE_HELPER=1")
		command.Stdin = strings.NewReader(
			mcpRequest("initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"contract","version":"1"}}`, protocol.ProtocolVersion) +
				`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
				mcpRequest("tools/list", `{}`, protocol.ProtocolVersion) +
				mcpRequest("tools/call", `{"name":"write_file","arguments":{"root_id":"work","path":"new.txt","content":"x"}}`, protocol.ProtocolVersion) +
				mcpRequest("server/discover", `{}`, revision.Stateless) +
				mcpRequest("tools/list", `{}`, revision.Stateless))
		var stdout, stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		err := command.Run()
		cancel()
		if err != nil || stderr.Len() != 0 {
			t.Fatalf("STDIO process failed: %v; stderr=%q", err, stderr.String())
		}
		lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
		if len(lines) != 5 {
			t.Fatalf("STDIO purity/count: %q", stdout.String())
		}
		responses := make([]struct {
			JSONRPC string          `json:"jsonrpc"`
			Result  json.RawMessage `json:"result"`
			Error   *protocol.Error `json:"error"`
		}, len(lines))
		for i, line := range lines {
			if err := json.Unmarshal([]byte(line), &responses[i]); err != nil || responses[i].JSONRPC != "2.0" {
				t.Fatalf("nonprotocol stdout: %q", line)
			}
		}
		var list struct {
			Tools []protocol.Tool `json:"tools"`
		}
		if err := json.Unmarshal(responses[1].Result, &list); err != nil {
			t.Fatal(err)
		}
		if err := mcpInventory(list.Tools, mcpToolCases(), readOnly); err != nil {
			t.Fatal(err)
		}
		if readOnly {
			if responses[2].Error == nil || responses[2].Error.Code != protocol.ErrInvalidParams {
				t.Fatal("STDIO read-only write accepted")
			}
		} else if responses[2].Error != nil || !bytes.Contains(responses[2].Result, []byte(`"written":true`)) {
			t.Fatal("STDIO default write failed")
		}
		if !revision.ProductionPolicy().Enabled(revision.Stateless) {
			if responses[3].Error == nil || responses[3].Error.Code != protocol.ErrMethodNotFound ||
				responses[4].Error == nil || responses[4].Error.Code != protocol.ErrUnsupportedProtocolVersion {
				t.Fatal("unqualified platform exposed the modern revision")
			}
			continue
		}
		for i := 3; i <= 4; i++ {
			var fields map[string]json.RawMessage
			if responses[i].Error != nil || json.Unmarshal(responses[i].Result, &fields) != nil ||
				string(fields["ttlMs"]) != "86400000" || string(fields["cacheScope"]) != `"private"` {
				t.Fatalf("modern result %d lacks qualified freshness: %s (%v)", i, responses[i].Result, responses[i].Error)
			}
			if bytes.Contains(fields["capabilities"], []byte(`"extensions"`)) {
				t.Fatal("modern discovery advertised an inactive extension")
			}
		}
		var modernList struct {
			Tools []protocol.Tool `json:"tools"`
		}
		if err := json.Unmarshal(responses[4].Result, &modernList); err != nil {
			t.Fatal(err)
		}
		if err := mcpInventory(modernList.Tools, mcpToolCases(), readOnly); err != nil {
			t.Fatal(err)
		}
	}
}
