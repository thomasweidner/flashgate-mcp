package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/catalogbudget"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/entry"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/initialize"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/server"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/transport"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
)

type instructionWorkload struct {
	name, revision, profile, method, params string
}

const instructionInitializeParams = `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"client","version":"1"}}`

var instructionWorkloads = []instructionWorkload{
	{"initialize:read", protocol.ProtocolVersion, "read", "initialize", instructionInitializeParams},
	{"initialize:write", protocol.ProtocolVersion, "write", "initialize", instructionInitializeParams},
	{"discover:read", revision.Stateless, "read", "server/discover", "{}"},
	{"discover:write", revision.Stateless, "write", "server/discover", "{}"},
	{"profile-instructions:diagnostic-surface", protocol.ProtocolVersion, "write", "initialize", instructionInitializeParams},
}

func TestBL216Coverage(t *testing.T) {
	for _, workload := range instructionWorkloads {
		t.Run(workload.name, func(t *testing.T) {
			registry, _, _ := mcpEffectiveRegistry(t, workload.profile == "read", wireFileLimit, fs.DefaultLimits(), workload.revision)
			r := mcpRouter(registry, workload.revision == revision.Stateless)
			frame, result, text := instructionResponse(t, r, mcpRequest(workload.method, workload.params, workload.revision))
			want := fixtureInstructionText(t, workload.revision, workload.profile)
			if text != want || strings.Contains(text, "maxBytes") ||
				strings.Contains(text, "run_check") || strings.Contains(text, "run_active_check") ||
				strings.Contains(text, "seed.txt") || !utf8.ValidString(text) {
				t.Fatalf("profile instructions differ from their independent fixture: %q", text)
			}
			second, _, _ := instructionResponse(t, r, mcpRequest(workload.method, workload.params, workload.revision))
			if !bytes.Equal(frame, second) || len(result) == 0 {
				t.Fatal("instruction response changed across equivalent requests")
			}
		})
	}
}

func TestBL216Budget(t *testing.T) {
	for _, workload := range instructionWorkloads {
		t.Run(workload.name, func(t *testing.T) {
			start := time.Now()
			registry, _, _ := mcpEffectiveRegistry(t, workload.profile == "read", wireFileLimit, fs.DefaultLimits(), workload.revision)
			r := mcpRouter(registry, workload.revision == revision.Stateless)
			input := mcpRequest(workload.method, workload.params, workload.revision)
			input = strings.Replace(input, `"id":1`, `"id":"<é>&"`, 1)
			frame, result, text := instructionResponse(t, r, input)
			if len(text) > entry.MaxInstructionBytes || len(result) > entry.MaxResultBytes ||
				len(frame) > entry.MaxFrameBytes || !bytes.Contains(frame, []byte(`"id":"\u003cé\u003e\u0026"`)) ||
				time.Since(start) > 10*time.Second {
				t.Fatalf("entry budget or ID escaping changed: instructions=%d result=%d frame=%d", len(text), len(result), len(frame))
			}
			t.Logf("instructions=%d bytes, approximate tokens=%d, result=%d bytes, frame=%d bytes",
				len(text), catalogbudget.ApproxTokens(uint64(len(text))), len(result), len(frame))
		})
	}
}

func TestBL216RestrictiveInstructions(t *testing.T) {
	tests := []struct {
		name, selection string
		omit            []int
	}{
		{"global", selectionWorkloads[0].profile, []int{13, 15, 16, 17, 20, 23}},
		{"variant", selectionWorkloads[1].profile, []int{6, 23}},
		{"no-root-discovery", "excluded_tools = ['list_roots','get_root_info']\n", []int{3, 4}},
		{"empty", "excluded_tools = ['list_directory','read_file','get_path_info','write_file','create_directory','delete_path','copy_path','move_path']\n",
			[]int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path, _ := selectionFixture(t, test.selection)
			cfg, err := config.Load(config.Source{Role: config.Direct, Path: path})
			if err != nil {
				t.Fatal(err)
			}
			local, err := roots.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			for _, workload := range []instructionWorkload{instructionWorkloads[1], instructionWorkloads[3]} {
				registry, err := createToolRegistry(local, wireFileLimit, cfg.Profile())
				if err != nil {
					t.Fatal(err)
				}
				policy := revision.ProductionPolicy()
				if workload.revision == revision.Stateless {
					policy = mcpCandidatePolicy()
				}
				if err := admitProfileForRevisions(registry, policy); err != nil {
					t.Fatal(err)
				}
				full := strings.Split(fixtureInstructionText(t, workload.revision, "write"), "\n")
				var retained []string
				for i, clause := range full {
					keep := true
					for _, omit := range test.omit {
						keep = keep && i+1 != omit
					}
					if keep {
						retained = append(retained, clause)
					}
				}
				_, _, text := instructionResponse(t, mcpRouter(registry, workload.revision == revision.Stateless),
					mcpRequest(workload.method, workload.params, workload.revision))
				if want := strings.Join(retained, "\n"); text != want {
					t.Fatalf("%s emitted unexpected guidance: %q, want %q", workload.revision, text, want)
				}
			}
		})
	}
}

func TestBL216UnboundEntry(t *testing.T) {
	local, profile := testRootProfile(t, t.TempDir(), fs.DefaultLimits(), true)
	registry, err := createToolRegistry(local, wireFileLimit, profile)
	if err != nil {
		t.Fatal(err)
	}
	for _, workload := range []instructionWorkload{instructionWorkloads[0], instructionWorkloads[2]} {
		response := runRevisionWire(t, mcpRouter(registry, workload.revision == revision.Stateless),
			strings.TrimSpace(mcpRequest(workload.method, workload.params, workload.revision)))[0]
		if response["result"] != nil || !bytes.Contains(response["error"], []byte(`"code":-32603`)) {
			t.Fatalf("unbound entry emitted guidance: %v", response)
		}
	}
}

func TestBL216EntryWireLimits(t *testing.T) {
	tests := []struct {
		name, text, id, params string
		runtime                int64
		noFrame                bool
	}{
		{"escaped result", strings.Repeat("<", 2800), "entry", instructionInitializeParams, 0, false},
		{"stricter runtime", strings.Repeat("a", 500), "entry", instructionInitializeParams, 512, false},
		{"oversize escaped ID", "eligible guidance", strings.Repeat("<", 3000), instructionInitializeParams, 0, true},
		{"oversize ID on invalid params", "eligible guidance", strings.Repeat("<", 3000), "{}", 0, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := router.NewWithPolicy("flashgate", "fixture", revision.ProductionPolicy())
			r.Register(initialize.NewWithInstructions("flashgate", "fixture", func(handlers.Context) (string, *protocol.Error) {
				return test.text, nil
			}))
			rawID, err := json.Marshal(test.id)
			if err != nil {
				t.Fatal(err)
			}
			input := strings.Replace(mcpRequest("initialize", test.params, protocol.ProtocolVersion), `"id":1`, `"id":`+string(rawID), 1)
			var output bytes.Buffer
			err = server.NewWithOptions(strings.NewReader(input), &output, r, server.Options{MaxResponseBytes: test.runtime}).Run(t.Context())
			if test.noFrame {
				if !errors.Is(err, transport.ErrResponseTooLarge) || output.Len() != 0 {
					t.Fatalf("oversize entry error escaped the frame gate: size=%d, error=%v", output.Len(), err)
				}
				return
			}
			var response protocol.Response
			if err != nil || json.Unmarshal(output.Bytes(), &response) != nil ||
				response.Result != nil || response.Error == nil || response.Error.Code != protocol.ErrInternalError ||
				!bytes.Equal(response.ID, rawID) || output.Len() > entry.MaxFrameBytes ||
				(test.runtime != 0 && int64(output.Len()) > test.runtime) {
				t.Fatalf("entry did not return a bounded error: size=%d, error=%v", output.Len(), err)
			}
		})
	}
}

func BenchmarkBL216Instructions(b *testing.B) {
	for _, workload := range instructionWorkloads {
		b.Run(workload.name, func(b *testing.B) {
			local, profile := testRootProfile(b, b.TempDir(), fs.DefaultLimits(), workload.profile == "read")
			input := mcpRequest(workload.method, workload.params, workload.revision)
			revisions := revision.ProductionPolicy()
			if workload.revision == revision.Stateless {
				revisions = mcpCandidatePolicy()
			}
			b.ReportAllocs()
			var totalBytes, totalTokens int64
			for b.Loop() {
				registry, err := createToolRegistry(local, wireFileLimit, profile)
				if err != nil {
					b.Fatal(err)
				}
				if err := admitProfileForRevisions(registry, revisions); err != nil {
					b.Fatal(err)
				}
				r := mcpRouter(registry, workload.revision == revision.Stateless)
				_, _, text := instructionResponse(b, r, input)
				totalBytes += int64(len(text))
				totalTokens += int64(catalogbudget.ApproxTokens(uint64(len(text))))
			}
			b.ReportMetric(float64(totalBytes)/float64(b.N), "instruction-B/op")
			b.ReportMetric(float64(totalTokens)/float64(b.N), "approx-tokens/op")
		})
	}
}

func instructionResponse(t testing.TB, r *router.Router, input string) ([]byte, json.RawMessage, string) {
	t.Helper()
	frame, err := mcpStdout(t.Context(), r, input)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *protocol.Error `json:"error"`
	}
	var entryResult struct {
		Instructions string `json:"instructions"`
	}
	if !bytes.HasSuffix(frame, []byte("\n")) || bytes.Count(frame, []byte("\n")) != 1 ||
		json.Unmarshal(frame, &envelope) != nil || envelope.Error != nil ||
		json.Unmarshal(envelope.Result, &entryResult) != nil || entryResult.Instructions == "" {
		t.Fatalf("missing complete instruction response: %s", frame)
	}
	return frame, envelope.Result, entryResult.Instructions
}

func fixtureInstructionText(t testing.TB, version, profile string) string {
	t.Helper()
	raw, err := profileWireFixtures.ReadFile("testdata/mcp/" + version + "-" + profile + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Entry struct {
			Instructions string `json:"instructions"`
		} `json:"entry"`
	}
	if json.Unmarshal(raw, &fixture) != nil || fixture.Entry.Instructions == "" {
		t.Fatal("invalid independent instruction snapshot")
	}
	return fixture.Entry.Instructions
}
