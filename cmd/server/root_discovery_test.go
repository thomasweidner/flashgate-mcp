package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
)

func discoveryRouter(t *testing.T, version, root, settings string, acquisitions *atomic.Int64) *router.Router {
	t.Helper()
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: writeConfig(t, configDocument(t, root, settings))})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := roots.NewWithNativeAcquisitionObserver(cfg, func(config.RootID, string) { acquisitions.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	tools, err := createToolRegistry(registry, cfg.Files().MaxFileSize(), cfg.Profile())
	if err != nil {
		t.Fatal(err)
	}
	policy := revision.ProductionPolicy()
	if version == revision.Stateless {
		policy = mcpCandidatePolicy()
	}
	if err := admitProfileForRevisions(tools, policy); err != nil {
		t.Fatal(err)
	}
	return mcpRouter(tools, version == revision.Stateless)
}

func discoveryCall(t *testing.T, r *router.Router, version, tool, args string) map[string]json.RawMessage {
	t.Helper()
	var result map[string]json.RawMessage
	if err := json.Unmarshal(discoveryWireResult(t, r, version, tool, args), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func discoveryWireResult(t *testing.T, r *router.Router, version, tool, args string) json.RawMessage {
	t.Helper()
	response := discoveryWireResponse(t, r, version, tool, args)
	if response["error"] != nil {
		t.Fatalf("%s: unexpected RPC error: %s", tool, response["error"])
	}
	return response["result"]
}

func discoveryWireResponse(t *testing.T, r *router.Router, version, tool, args string) map[string]json.RawMessage {
	t.Helper()
	params := fmt.Sprintf(`"name":%q,"arguments":%s`, tool, args)
	if version == revision.Stateless {
		params += fmt.Sprintf(`,"_meta":{"io.modelcontextprotocol/protocolVersion":%q,"io.modelcontextprotocol/clientCapabilities":{}}`, version)
	}
	request := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{` + params + "}}\n"
	return mcpOperationWire(t, t.Context(), r, strings.NewReader(request), version)
}

func discoveryObject[R any](t *testing.T, result map[string]json.RawMessage) R {
	t.Helper()
	var value R
	if err := json.Unmarshal(result["structuredContent"], &value); err != nil {
		t.Fatalf("expected discovery success: %s (%v)", result, err)
	}
	return value
}

func discoveryError(t *testing.T, result map[string]json.RawMessage, category string) {
	t.Helper()
	if string(result["isError"]) != "true" || result["structuredContent"] != nil ||
		!bytes.Contains(result["content"], []byte(`\"category\":\"`+category+`\"`)) {
		t.Fatalf("expected %s: %s", category, result)
	}
}

func TestNamedRootDiscoveryWire(t *testing.T) {
	for _, version := range mcpCandidatePolicy().Supported() {
		for _, writable := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/write=%v", version, writable), func(t *testing.T) {
				root := t.TempDir()
				host := quotedConfigPath(t, root)
				settings := "work.allowed_capabilities = ['files.read', 'files.write']\n" +
					"work.title = 'work'\nalpha.path = " + host + "\nalpha.policy_id = 'private_policy'\n" +
					"alpha.max_file_size = 4096\n" +
					"hidden.path = " + host + "\nhidden.title = 'concealed title'\nhidden.allowed_capabilities = []\n" +
					"incoming.path = " + host + "\nincoming.title = 'Incoming <&>'\nincoming.allowed_capabilities = ['files.write']\n" +
					"incoming.allowed_extensions = []\nincoming.allow_files_without_extension = true\n" +
					profileSettings(!writable) +
					"[policy.private_policy]\nallowed_capabilities = ['files.read']\nmax_file_size = 8192\n" +
					"allowed_extensions = ['.txt']\nfollow_symbolic_links = true\nexcluded_paths = ['protected-name']\n"
				var acquisitions atomic.Int64
				r := discoveryRouter(t, version, root, settings, &acquisitions)

				// Invoke before tools/list and inspect the concrete field projection.
				infoResult := discoveryCall(t, r, version, "get_root_info",
					`{"root_id":"alpha","fields":["link_policy","file_types","limits"]}`)
				info := discoveryObject[rootdiscovery.Info](t, infoResult)
				if info.RootID != "alpha" || !info.Read || info.Write || !slices.Equal(info.Capabilities, []capability.ID{"files.read"}) ||
					!slices.Equal(info.AvailableFields, rootdiscovery.Groups()) || info.Limits["max_file_size"] != 4096 ||
					info.Limits["max_write_size"] != 0 || info.Limits["max_delete_entries"] != 0 || info.Limits["max_list_entries"] == 0 ||
					info.FileTypes == nil || !slices.Equal(info.FileTypes.AllowedExtensions, []string{".txt"}) ||
					info.FileTypes.AllowExtensionless || info.LinkPolicy == nil || !info.LinkPolicy.FollowSymlinks {
					t.Fatalf("wrong effective projection: %+v", info)
				}
				for _, hidden := range []string{"private_policy", "protected-name", "max_temp_size", "concealed title", host} {
					if bytes.Contains(infoResult["structuredContent"], []byte(hidden)) {
						t.Fatalf("protected property surfaced: %s", infoResult["structuredContent"])
					}
				}

				// Exact lexicographic pagination is invariant to hidden aliases.
				page := discoveryObject[rootdiscovery.Page](t, discoveryCall(t, r, version, "list_roots", `{"limit":1}`))
				if len(page.Roots) != 1 || page.Roots[0].RootID != "alpha" || page.Next != "alpha" {
					t.Fatalf("unexpected first page: %+v", page)
				}
				from := func(cursor string) map[string]json.RawMessage {
					return discoveryCall(t, r, version, "list_roots", fmt.Sprintf(`{"after_root_id":%q}`, cursor))
				}
				rest := from("hidden")
				if !bytes.Equal(rest["structuredContent"], from("hidden0")["structuredContent"]) {
					t.Fatal("configured hidden cursor changes the result")
				}
				last := discoveryObject[rootdiscovery.Page](t, rest)
				wantIDs := []config.RootID{"work"}
				if writable {
					wantIDs = []config.RootID{"incoming", "work"}
				}
				var gotIDs []config.RootID
				for _, row := range last.Roots {
					gotIDs = append(gotIDs, row.RootID)
				}
				if !slices.Equal(gotIDs, wantIDs) || last.Next != "" || last.Roots[len(last.Roots)-1].Title != "" ||
					bytes.Contains(rest["structuredContent"], []byte("available_fields")) {
					t.Fatalf("unexpected final page: %+v", last)
				}
				if writable {
					incoming := discoveryObject[rootdiscovery.Info](t, discoveryCall(t, r, version, "get_root_info", `{"root_id":"incoming","fields":["file_types","limits"]}`))
					if incoming.Read || !incoming.Write || incoming.Title != "Incoming <&>" ||
						!slices.Equal(incoming.Capabilities, []capability.ID{"files.write"}) || incoming.FileTypes == nil ||
						incoming.FileTypes.AllowedExtensions == nil || len(incoming.FileTypes.AllowedExtensions) != 0 ||
						!incoming.FileTypes.AllowExtensionless || incoming.Limits["max_list_entries"] != 0 || incoming.Limits["max_write_size"] == 0 {
						t.Fatalf("incorrect write-only projection: %+v", incoming)
					}
				}
				work := discoveryObject[rootdiscovery.Info](t, discoveryCall(t, r, version, "get_root_info", `{"root_id":"work","fields":["file_types"]}`))
				if work.FileTypes == nil || work.FileTypes.AllowedExtensions != nil || !work.FileTypes.AllowExtensionless {
					t.Fatalf("unrestricted type policy lost: %+v", work.FileTypes)
				}
				hidden := discoveryCall(t, r, version, "get_root_info", `{"root_id":"hidden","fields":["limits"]}`)
				absent := discoveryCall(t, r, version, "get_root_info", `{"root_id":"unknown","fields":["limits"]}`)
				discoveryError(t, hidden, "not_found")
				if !bytes.Equal(canonicalMCP(t, hidden), canonicalMCP(t, absent)) {
					t.Fatal("hidden and absent detail responses differ")
				}
				duplicate := discoveryWireResponse(t, r, version, "get_root_info", `{"root_id":"work","root_id":"hidden"}`)
				var parseErr protocol.Error
				if err := json.Unmarshal(duplicate["error"], &parseErr); err != nil || parseErr.Code != protocol.ErrParseError ||
					string(duplicate["id"]) != "null" || duplicate["result"] != nil {
					t.Fatal("duplicate root selector reached discovery")
				}
				for _, args := range []string{`{"root_id":"WORK"}`,
					`{"root_id":"work","fields":["limits","limits"]}`, `{"root_id":"work","fields":[null]}`,
					`{"root_id":"work","fields":["location"]}`, `{"root_id":"work","unexpected":true}`} {
					discoveryError(t, discoveryCall(t, r, version, "get_root_info", args), "invalid_arguments")
				}
				for _, args := range []string{`{"limit":0}`, `{"limit":257}`, `{"limit":1.0}`, `{"after_root_id":""}`, `{"after_root_id":null}`} {
					discoveryError(t, discoveryCall(t, r, version, "list_roots", args), "invalid_arguments")
				}
				limited := mcpResultContext(t, resource.WithResultLimit(t.Context(), 80), r, "tools/call",
					`{"name":"get_root_info","arguments":{"root_id":"work"}}`, version)
				discoveryError(t, limited, "limit_exceeded")
				var parallel sync.WaitGroup
				for range 8 {
					parallel.Go(func() {
						snapshot := from("hidden")
						if !bytes.Equal(snapshot["structuredContent"], rest["structuredContent"]) {
							t.Error("identical parallel queries returned different projections")
						}
					})
				}
				parallel.Wait()
				if acquisitions.Load() != 0 {
					t.Fatalf("metadata discovery acquired %d native paths", acquisitions.Load())
				}
			})
		}
		checkListRootsResultLimit(t, version)
	}
}

func checkListRootsResultLimit(t *testing.T, version string) {
	t.Helper()
	root := t.TempDir()
	host := quotedConfigPath(t, root)
	settings := "work.allowed_capabilities = []\nalpha.path = " + host + "\nalpha.title = 'Alpha \"<&>\"'\n" +
		"beta.path = " + host + "\nhidden.path = " + host + "\nhidden.allowed_capabilities = []\nhidden.max_result_size = 1\n" +
		"zeta.path = " + host + "\n"
	var acquisitions atomic.Int64
	const firstArgs = `{"limit":2}`
	const nextArgs = `{"after_root_id":"beta","limit":2}`
	reference := discoveryRouter(t, version, root, settings, &acquisitions)
	first := discoveryWireResult(t, reference, version, "list_roots", firstArgs)
	next := discoveryWireResult(t, reference, version, "list_roots", nextArgs)
	if len(first) <= len(next) || !bytes.Contains(first, []byte(`\u003c\u0026\u003e`)) {
		t.Fatalf("%s: expected escaped first page and a smaller continuation: %s / %s", version, first, next)
	}
	for _, delta := range []int{0, -1} {
		limited := discoveryRouter(t, version, root, settings+fmt.Sprintf(
			"alpha.max_result_size = %d\nbeta.max_result_size = %d\nzeta.max_result_size = %d\n",
			len(first)+512, len(first)+delta, len(next)), &acquisitions)
		if delta == 0 {
			if result := discoveryWireResult(t, limited, version, "list_roots", firstArgs); !bytes.Equal(result, first) {
				t.Fatalf("%s: exact result limit changed the first page: %s", version, result)
			}
			page := discoveryObject[rootdiscovery.Page](t, discoveryCall(t, limited, version, "list_roots", firstArgs))
			if len(page.Roots) != 2 || page.Roots[0].RootID != "alpha" || page.Roots[1].RootID != "beta" || page.Next != "beta" {
				t.Fatalf("%s: incorrect bounded page: %+v", version, page)
			}
		} else {
			discoveryError(t, discoveryCall(t, limited, version, "list_roots", firstArgs), "limit_exceeded")
		}
		if result := discoveryWireResult(t, limited, version, "list_roots", nextArgs); !bytes.Equal(result, next) {
			t.Fatalf("%s: roots before the cursor influenced the continuation: %s", version, result)
		}
		discoveryError(t, discoveryCall(t, limited, version, "list_roots", `{}`), "limit_exceeded")
	}
	if acquisitions.Load() != 0 {
		t.Fatal("result-limit validation acquired a native path")
	}
}

func TestNamedRootDiscoveryEmptyAndFullPagination(t *testing.T) {
	root, version := t.TempDir(), revision.ProductionPolicy().Supported()[0]
	var acquisitions atomic.Int64
	empty := discoveryRouter(t, version, root, "work.allowed_capabilities = []\n", &acquisitions)
	page := discoveryObject[rootdiscovery.Page](t, discoveryCall(t, empty, version, "list_roots", "{}"))
	if page.Roots == nil || len(page.Roots) != 0 || page.Next != "" {
		t.Fatalf("authorized empty view: %+v", page)
	}
	var settings strings.Builder
	host := quotedConfigPath(t, root)
	for i := 1; i < config.MaxRoots; i++ {
		fmt.Fprintf(&settings, "r%03d.path = %s\n", i, host)
	}
	full := discoveryRouter(t, version, root, settings.String(), &acquisitions)
	var seen []config.RootID
	cursor := config.RootID("")
	for {
		args := "{}"
		if cursor != "" {
			args = fmt.Sprintf(`{"after_root_id":%q}`, cursor)
		}
		page := discoveryObject[rootdiscovery.Page](t, discoveryCall(t, full, version, "list_roots", args))
		if len(page.Roots) != rootdiscovery.DefaultLimit {
			t.Fatalf("page size %d", len(page.Roots))
		}
		for _, row := range page.Roots {
			if len(seen) != 0 && row.RootID <= seen[len(seen)-1] {
				t.Fatal("page skipped its exclusive order")
			}
			seen = append(seen, row.RootID)
		}
		if page.Next == "" {
			break
		}
		if page.Next != seen[len(seen)-1] || len(seen) >= config.MaxRoots {
			t.Fatal("invalid continuation")
		}
		cursor = page.Next
	}
	if len(seen) != config.MaxRoots || seen[0] != "r001" || seen[len(seen)-1] != "work" || acquisitions.Load() != 0 {
		t.Fatalf("full discovery returned %d IDs or performed native acquisition", len(seen))
	}
}

func TestNamedRootTitleValidation(t *testing.T) {
	path := t.TempDir()
	for _, invalid := range []string{
		`""`, `42`, `["words"]`, `" space"`, `"space "`, `"line\nbreak"`,
		`"format\u200Bcharacter"`, fmt.Sprintf("%q", strings.Repeat("é", 65)),
	} {
		if _, err := config.Decode([]byte(configDocument(t, path, "work.title = "+invalid+"\n")), config.Direct); err == nil {
			t.Errorf("accepted invalid title %s", invalid)
		}
	}
	title := strings.Repeat("é", 64)
	cfg, err := config.Decode([]byte(configDocument(t, path, fmt.Sprintf("work.title = %q\n", title))), config.Direct)
	if err != nil || cfg.Files().Roots()[0].Title != title {
		t.Fatalf("rejected maximum printable UTF-8 title: %v", err)
	}
}

func BenchmarkNamedRootDiscovery(b *testing.B) {
	for _, version := range mcpCandidatePolicy().Supported() {
		for _, fixture := range []struct {
			name, arguments string
		}{
			{"list_roots", `{}`},
			{"get_root_info", `{"root_id":"work","fields":["limits","file_types","link_policy"]}`},
		} {
			b.Run(version+"/"+fixture.name, func(b *testing.B) {
				registry, _, _ := mcpEffectiveRegistry(b, false, wireFileLimit, fs.DefaultLimits(), version)
				router := mcpRouter(registry, version == revision.Stateless)
				request := mcpRequest("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, fixture.name, fixture.arguments), version)
				b.ReportAllocs()
				for b.Loop() {
					wire, err := mcpOperationStdout(b.Context(), router, strings.NewReader(request), version)
					if err != nil || !bytes.Contains(wire, []byte(`"structuredContent":`)) {
						b.Fatalf("discovery wire response: %s (%v)", wire, err)
					}
				}
			})
		}
	}
}
