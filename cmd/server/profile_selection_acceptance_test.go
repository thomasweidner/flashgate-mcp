package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

const writeSelectionRoot = "work.allowed_capabilities = ['files.read', 'files.write']\n"
const noSelectionAudit = "[audit]\nenabled = false\n"
const hideWriteTools = "excluded_tools = ['write_file','create_directory','delete_path','copy_path','move_path']\n"
const hideAllTools = "excluded_tools = ['list_directory','read_file','get_path_info','write_file','create_directory','delete_path','copy_path','move_path','list_roots','get_root_info']\n"

func selectionResponses(t *testing.T, path string, requests ...string) []map[string]json.RawMessage {
	t.Helper()
	lines := selectionFrames(t, path, strings.Join(requests, "\n")+"\n")
	if len(lines) != len(requests) {
		t.Fatalf("expected %d frames, got %v", len(requests), lines)
	}
	responses := make([]map[string]json.RawMessage, len(lines))
	for i, line := range lines {
		if err := json.Unmarshal([]byte(line), &responses[i]); err != nil {
			t.Fatal(err)
		}
		if string(responses[i]["id"]) != fmt.Sprint(i+1) {
			t.Fatalf("unexpected response correlation in %s", line)
		}
	}
	return responses
}

func selectionResult(t *testing.T, response map[string]json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var result map[string]json.RawMessage
	if response["error"] != nil || json.Unmarshal(response["result"], &result) != nil || result == nil {
		t.Fatalf("expected tool result: %v", response)
	}
	return result
}

func assertSelectionRPCError(t *testing.T, response map[string]json.RawMessage, code int) {
	t.Helper()
	var failure protocol.Error
	if json.Unmarshal(response["error"], &failure) != nil || failure.Code != code || response["result"] != nil || len(failure.Data) != 0 {
		t.Fatalf("unexpected or disclosing RPC error: %v", response)
	}
}

func assertSelectionCatalog(t *testing.T, response map[string]json.RawMessage, want []string) {
	t.Helper()
	var catalog wireCatalogFixture
	if err := json.Unmarshal(response["result"], &catalog); err != nil || catalog.Tools == nil {
		t.Fatalf("expected catalog array: %s (%v)", response["result"], err)
	}
	var names []string
	for _, tool := range catalog.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Equal(names, want) {
		t.Fatalf("effective catalog %v, want %v", names, want)
	}
}

func assertSelectionEffect(t *testing.T, response map[string]json.RawMessage, field string) {
	t.Helper()
	result := selectionResult(t, response)
	var content map[string]json.RawMessage
	if string(result["isError"]) == "true" || json.Unmarshal(result["structuredContent"], &content) != nil ||
		string(content[field]) != "true" {
		t.Fatalf("expected successful %s receipt: %s", field, response["result"])
	}
}

func TestBL382SpecialVariantSelection(t *testing.T) {
	wantTools := []string{"list_directory", "read_file", "get_path_info", "write_file", "create_directory",
		"delete_path", "copy_path", "move_path", "list_roots", "get_root_info"}
	var unrestricted []map[string]json.RawMessage
	for _, row := range []struct {
		name, selection string
		denySpecial     bool
	}{
		{"omitted", "", false},
		{"empty", "excluded_tools = []\nexcluded_operations = []\n", false},
		{"global", "excluded_operations = ['overwrite','recursive']\n", true},
		{"specific", "excluded_operations = ['write_file:overwrite','copy_path:overwrite','move_path:overwrite','delete_path:recursive']\n", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "tree"), 0o700); err != nil {
				t.Fatal(err)
			}
			for name, content := range map[string]string{
				"seed.txt": "copy source", "moving.txt": "move source", "ordinary-move.txt": "ordinary move",
				"overwrite.txt": "old write", "copy.txt": "old copy", "move.txt": "old move",
				"remove.txt": "ordinary delete", "tree/child.txt": "recursive child",
			} {
				testconfig.Write(t, filepath.Join(root, name), []byte(content))
			}
			path := writeConfig(t, configDocument(t, root, writeSelectionRoot+profileSettings(false)+row.selection+noSelectionAudit))
			before := authorizationDiskState(t, root)
			assertPassiveProfileCheck(t, path, 0, "ok")
			if after := authorizationDiskState(t, root); !maps.Equal(before, after) {
				t.Fatal("passive check changed the restricted root")
			}
			frames := selectionResponses(t, path,
				selectionCall(1, "write_file", `{"root_id":"work","path":"overwrite.txt","content":"new write","overwrite":true}`),
				selectionCall(2, "copy_path", `{"source_root_id":"work","target_root_id":"work","source":"seed.txt","target":"copy.txt","overwrite":true}`),
				selectionCall(3, "move_path", `{"source_root_id":"work","target_root_id":"work","source":"moving.txt","target":"move.txt","overwrite":true}`),
				selectionCall(4, "delete_path", `{"root_id":"work","path":"tree","recursive":true}`),
				`{"jsonrpc":"2.0","id":5,"method":"tools/list"}`,
				selectionCall(6, "write_file", `{"root_id":"work","path":"new.txt","content":"ordinary write"}`),
				selectionCall(7, "copy_path", `{"source_root_id":"work","target_root_id":"work","source":"seed.txt","target":"new-copy.txt"}`),
				selectionCall(8, "move_path", `{"source_root_id":"work","target_root_id":"work","source":"ordinary-move.txt","target":"new-move.txt"}`),
				selectionCall(9, "delete_path", `{"root_id":"work","path":"remove.txt"}`))
			for i, field := range []string{"written", "copied", "moved", "deleted"} {
				if row.denySpecial {
					discoveryError(t, selectionResult(t, frames[i]), "access_denied")
				} else {
					assertSelectionEffect(t, frames[i], field)
				}
				assertSelectionEffect(t, frames[i+5], field)
			}
			assertSelectionCatalog(t, frames[4], wantTools)
			want := maps.Clone(before)
			want["new.txt"] = authorizationDiskEntry{content: "ordinary write"}
			want["new-copy.txt"] = before["seed.txt"]
			want["new-move.txt"] = before["ordinary-move.txt"]
			delete(want, "ordinary-move.txt")
			delete(want, "remove.txt")
			if !row.denySpecial {
				want["overwrite.txt"] = authorizationDiskEntry{content: "new write"}
				want["copy.txt"] = before["seed.txt"]
				want["move.txt"] = before["moving.txt"]
				delete(want, "moving.txt")
				delete(want, "tree/child.txt")
				delete(want, "tree")
			}
			if got := authorizationDiskState(t, root); !maps.Equal(got, want) {
				t.Fatalf("unexpected native poststate: got %v, want %v", got, want)
			}
			switch row.name {
			case "omitted":
				unrestricted = frames
			case "empty":
				if !bytes.Equal(canonicalMCP(t, unrestricted), canonicalMCP(t, frames)) {
					t.Fatal("empty selection changed the unrestricted catalog or results")
				}
			}
		})
	}
}

func TestBL382SelectionRootProjectionAndStrictRequests(t *testing.T) {
	root, hidden := t.TempDir(), t.TempDir()
	const present = "private-present.txt"
	testconfig.Write(t, filepath.Join(root, present), []byte("private-object"))
	settings := writeSelectionRoot + "work.excluded_paths = ['private-present.txt','private-absent.txt']\n" +
		"hidden.path = " + quotedConfigPath(t, hidden) + "\nhidden.allowed_capabilities = []\n" +
		profileSettings(false) + hideWriteTools + noSelectionAudit
	path := writeConfig(t, configDocument(t, root, settings))
	frames := selectionResponses(t, path,
		selectionCall(1, "read_file", `{"root_id":"work","path":"private-present.txt"}`),
		selectionCall(2, "read_file", `{"root_id":"work","path":"private-absent.txt"}`),
		selectionCall(3, "get_root_info", `{"root_id":"hidden","fields":["limits"]}`),
		selectionCall(4, "get_root_info", `{"root_id":"absent","fields":["limits"]}`),
		selectionCall(5, "get_root_info", `{"root_id":"work","fields":["limits","file_types"]}`),
		selectionCall(6, "list_roots", `{}`),
		selectionCall(7, "write_file", `{"root_id":"work","path":"new.txt","content":"private-object"}`),
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"write_file","arguments":false}}`,
		selectionCall(9, "read_file", `{"root_id":"work","path":false}`),
		`{"jsonrpc":"2.0","id":10,"method":"tools/list"}`)
	for i, category := range []string{"access_denied", "not_found"} {
		a, b := selectionResult(t, frames[2*i]), selectionResult(t, frames[2*i+1])
		discoveryError(t, a, category)
		if !bytes.Equal(canonicalMCP(t, a), canonicalMCP(t, b)) {
			t.Fatal("restricted fixture changed protected present/absent parity")
		}
	}
	result := selectionResult(t, frames[4])
	info := discoveryObject[rootdiscovery.Info](t, result)
	if !info.Read || info.Write || !slices.Equal(info.Capabilities, []capability.ID{capability.FilesRead}) ||
		info.Limits["max_file_size"] == 0 || info.Limits["max_write_size"] != 0 || info.Limits["max_delete_entries"] != 0 || info.FileTypes == nil {
		t.Fatalf("unexpected surviving root fields: %+v", info)
	}
	page := discoveryObject[rootdiscovery.Page](t, selectionResult(t, frames[5]))
	if len(page.Roots) != 1 || page.Roots[0].RootID != "work" || page.Roots[0].Write || !page.Roots[0].Read {
		t.Fatalf("unexpected root inventory: %+v", page)
	}
	for _, marker := range []string{present, hidden, root, "private-object"} {
		if bytes.Contains(result["structuredContent"], []byte(marker)) {
			t.Fatal("protected native fixture metadata surfaced")
		}
	}
	assertSelectionRPCError(t, frames[6], protocol.ErrInvalidParams)
	assertSelectionRPCError(t, frames[7], protocol.ErrInvalidParams)
	discoveryError(t, selectionResult(t, frames[8]), "invalid_arguments")
	assertSelectionCatalog(t, frames[9], []string{"list_directory", "read_file", "get_path_info", "list_roots", "get_root_info"})
	if state := authorizationDiskState(t, root); len(state) != 2 || state[present].content != "private-object" {
		t.Fatalf("unexpected native poststate: %v", state)
	}
}

func TestBL382SelectionDoesNotGrantMissingAuthority(t *testing.T) {
	const selection = "excluded_operations = ['copy_path:overwrite']\n"
	for _, row := range []struct{ name, settings string }{
		{"capability", writeSelectionRoot + "[profiles]\nbase_profile_id = 'read'\n" + selection},
		{"risk", writeSelectionRoot + profileSettings(false) + "max_risk = 'read'\n" + selection},
		{"root", "work.allowed_capabilities = ['files.read']\n" + profileSettings(false) + selection},
		{"empty_catalog", writeSelectionRoot + profileSettings(false) + hideAllTools},
	} {
		t.Run(row.name, func(t *testing.T) {
			root := t.TempDir()
			path := writeConfig(t, configDocument(t, root, row.settings+noSelectionAudit))
			assertPassiveProfileCheck(t, path, 0, "ok")
			checkEmpty(t, root)
			frames := selectionResponses(t, path,
				selectionCall(1, "write_file", `{"root_id":"work","path":"new.txt","content":"must remain absent"}`),
				`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
			switch row.name {
			case "capability", "risk":
				assertSelectionRPCError(t, frames[0], protocol.ErrInvalidParams)
				assertSelectionCatalog(t, frames[1], []string{"list_directory", "read_file", "get_path_info", "list_roots", "get_root_info"})
			case "root":
				discoveryError(t, selectionResult(t, frames[0]), "access_denied")
				assertSelectionCatalog(t, frames[1], []string{"list_directory", "read_file", "get_path_info", "write_file", "create_directory", "delete_path", "copy_path", "move_path", "list_roots", "get_root_info"})
			case "empty_catalog":
				assertSelectionRPCError(t, frames[0], protocol.ErrInvalidParams)
				assertSelectionCatalog(t, frames[1], nil)
			}
			if got := authorizationDiskState(t, root); len(got) != 1 {
				t.Fatalf("missing authority produced a native effect: %v", got)
			}
		})
	}
}

func TestBL382SelectionAuditWithUntrustedHints(t *testing.T) {
	root, locked, store := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "audit")
	const payload = "selection-audit-private-payload"
	const target = "selection-audit-private-target.txt"
	testconfig.Write(t, filepath.Join(root, target), []byte("original"))
	settings := writeSelectionRoot + "locked.path = " + quotedConfigPath(t, locked) + "\nlocked.allowed_capabilities = ['files.read']\n" +
		profileSettings(false) + "excluded_operations = ['write_file:overwrite']\n" +
		"[audit]\nstore_path = " + quotedConfigPath(t, store) + "\nfailure_policy = 'audit_required'\nrequired_operations = ['filesystem.write']\n"
	path := writeConfig(t, configDocument(t, root, settings))
	var requests []string
	for i, meta := range []string{"", `,"_meta":{"fixture.example/discovery":{"name":"write_file","annotations":{"readOnlyHint":true,"destructiveHint":false}},"fixture.example/freshness":{"approvedEarlier":true,"cacheScope":"public"}}`} {
		for j, args := range []string{
			fmt.Sprintf(`{"root_id":"work","path":"allowed-%d.txt","content":%q}`, i, payload),
			fmt.Sprintf(`{"root_id":"work","path":%q,"content":%q,"overwrite":true}`, target, payload),
			fmt.Sprintf(`{"root_id":"locked","path":%q,"content":%q}`, target, payload),
		} {
			requests = append(requests, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"write_file","arguments":%s%s}}`, i*3+j+1, args, meta))
		}
	}
	frames := selectionResponses(t, path, requests...)
	for i := 0; i < len(frames); i += 3 {
		assertSelectionEffect(t, frames[i], "written")
		for _, j := range []int{1, 2} {
			result := selectionResult(t, frames[i+j])
			discoveryError(t, result, "access_denied")
			if !bytes.Equal(canonicalMCP(t, result), canonicalMCP(t, selectionResult(t, frames[j]))) {
				t.Fatal("hint altered the opaque denial")
			}
		}
	}
	state := authorizationDiskState(t, root)
	if len(state) != 4 || state[target].content != "original" || state["allowed-0.txt"].content != payload ||
		state["allowed-1.txt"].content != payload || len(authorizationDiskState(t, locked)) != 1 {
		t.Fatalf("audit or client hints changed actual selection or root rights: %v", state)
	}
	groups := make(map[string][]wireAuditEvent)
	for _, event := range readWireAudit(t, store, root, locked, target, payload, "fixture.example", "approvedEarlier") {
		if event.Phase == "segment" {
			continue
		}
		if event.Operation != "filesystem.write" || event.Profile != "write" || event.Policy == "" || len(event.Request) == 0 {
			t.Fatalf("unbound selection audit decision: %+v", event)
		}
		groups[string(event.Request)] = append(groups[string(event.Request)], event)
	}
	var allowed, excluded, rootDenied int
	for _, events := range groups {
		decision := events[0]
		switch {
		case decision.Phase == "decision" && decision.Reason == audit.Allowed && decision.Variant == "default":
			if len(events) != 3 || events[1].Phase != "intent" || events[2].Phase != "outcome" || events[2].Reason != audit.Completed {
				t.Fatalf("allowed selection lost correlated effect evidence: %+v", events)
			}
			assertAuditWriteCorrelation(t, events)
			allowed++
		case len(events) == 1 && decision.Phase == "decision" && decision.Variant == "overwrite" && decision.Reason == audit.GrantDenied:
			excluded++
		case len(events) == 1 && decision.Phase == "decision" && decision.Variant == "default" && decision.Reason == audit.RootDenied:
			rootDenied++
		default:
			t.Fatalf("unexpected selection audit lifecycle: %+v", events)
		}
	}
	if allowed != 2 || excluded != 2 || rootDenied != 2 {
		t.Fatalf("audit admitted, excluded and root-denied groups = %d, %d, %d", allowed, excluded, rootDenied)
	}
}
