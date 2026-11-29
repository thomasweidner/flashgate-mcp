package main

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	filesystem "github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
)

func TestProductionAuthorizationMatrix(t *testing.T) {
	registry, _ := authorizationWireRegistry(t, nil, "work")
	var routes []mcptest.AuthorizationRoute
	var fixtures []mcptest.AuthorizationFixture
	toolCases := mcpToolCases()
	registered := make(map[string]bool)
	for _, registration := range filesystemTools(wireFileLimit) {
		name := registration.build(nil).Name()
		if _, duplicate := registered[name]; duplicate {
			t.Fatalf("duplicate production tool %q", name)
		}
		registered[name] = false
	}
	for _, version := range revision.ProductionPolicy().Supported() {
		view, err := registry.PrepareView(handlers.Context{Context: t.Context(), ProtocolVersion: version})
		if err != nil {
			t.Fatal(err)
		}
		composition := view.Composition()
		binding, ok := composition.Route("")
		if !ok {
			t.Fatal("production filesystem catalog has no execution route")
		}
		for _, tool := range view.List() {
			if _, known := registered[tool.Name()]; !known {
				t.Fatalf("unbound production catalog registration %q", tool.Name())
			}
			registered[tool.Name()] = true
			for _, operation := range view.OperationKeys(tool.Name()) {
				if !binding.Declared(operation) || !binding.Eligible(operation) {
					t.Fatalf("operation is not bound to its execution route: %+v", operation)
				}
				routes = append(routes, mcptest.AuthorizationRoute{
					Tool: tool.Name(), Operation: operation, Origin: composition.Origin(),
					Backend: binding.Backend(), Protocol: composition.Protocol(), Delivery: "stdio",
				})
			}
		}
		for _, name := range slices.Sorted(maps.Keys(toolCases)) {
			// The stat fixture has two result variants on the same operation.
			// Stat's independent missing-object case is also executed below.
			byKey := map[execution.OperationKey]int{}
			for _, wire := range toolCases[name].operations {
				route := mcptest.AuthorizationRoute{
					Tool: name, Operation: wire.key, Origin: execution.InheritedSTDIO,
					Backend: execution.CurrentProcess, Protocol: execution.Protocol(version), Delivery: "stdio",
				}
				if index, bound := byKey[wire.key]; bound {
					fixtures[index].Cases = append(fixtures[index].Cases,
						authorizationWireCase(route, wire, "allow-"+wire.variant, "work", mcptest.AuthorizationAllowed))
					continue
				}
				byKey[wire.key] = len(fixtures)
				fixtures = append(fixtures, authorizationWireCases(t, route, wire))
			}
		}
	}
	for name, admitted := range registered {
		if !admitted {
			t.Errorf("production tool %q has no admitted test route", name)
		}
	}
	mcptest.RunAuthorizationMatrix(t, routes, fixtures)
}

func TestProductionAuthorizationAfterStaleDiscovery(t *testing.T) {
	const version = protocol.ProtocolVersion
	const call = `{"name":"write_file","arguments":{"root_id":"work","path":"new.txt","content":"payload"}}`
	write, _, writeRoot := mcpEffectiveRegistry(t, false, 1024, filesystem.DefaultLimits(), version)
	oldRouter := mcpRouter(write, false)
	list := mcpResult(t, oldRouter, "tools/list", "{}", version)
	var entries []protocol.Tool
	if err := json.Unmarshal(list["tools"], &entries); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(entry protocol.Tool) bool { return entry.Name == "write_file" }) {
		t.Fatal("initial catalog did not allow selection of write_file")
	}
	var admitted mcpObservedExecution
	result := mcpResultContext(t, admitted.context(t.Context()), oldRouter, "tools/call", call, version)
	key := execution.OperationKey{Name: fsapp.WriteOperation, Variant: execution.DefaultVariant}
	if err := admitted.check(key, "complete", true); err != nil {
		t.Fatal(err)
	}
	if result["structuredContent"] == nil {
		t.Fatal("admitted call did not publish its write receipt")
	}
	if got, err := os.ReadFile(filepath.Join(writeRoot, "new.txt")); err != nil || string(got) != "payload" {
		t.Fatalf("admitted control did not write fixture data: %v", err)
	}

	read, _, root := mcpEffectiveRegistry(t, true, 1024, filesystem.DefaultLimits(), version)
	before := authorizationDiskState(t, root)
	var denied mcpObservedExecution
	response := mcpWireContext(t, denied.context(t.Context()), mcpRouter(read, false), mcpRequest("tools/call", call, version), 1)[0]
	var denial protocol.Error
	if err := json.Unmarshal(response["error"], &denial); err != nil || denial.Code != protocol.ErrInvalidParams ||
		denial.Message != "invalid params" || response["result"] != nil ||
		len(denied.operations) != 0 || len(denied.results) != 0 || !maps.Equal(before, authorizationDiskState(t, root)) {
		t.Fatalf("stale discovery reached a protected route: %s (%v)", canonicalMCP(t, response), err)
	}
}

func authorizationWireCases(t *testing.T, route mcptest.AuthorizationRoute, wire mcpOperationCase) mcptest.AuthorizationFixture {
	t.Helper()
	fixture := mcptest.AuthorizationFixture{
		Route: route, Required: authorizationWireObligations(route.Operation.Name),
	}
	add := func(name, root string, boundary mcptest.AuthorizationBoundary) {
		fixture.Cases = append(fixture.Cases, authorizationWireCase(route, wire, name, root, boundary))
	}
	add("allow-"+wire.variant, "work", mcptest.AuthorizationAllowed)
	// The security oracle is independent of the production declarations and
	// catalog. The fixture arguments and result assertions reuse conformance.
	switch route.Operation.Name {
	case fsapp.ListOperation, fsapp.ReadOperation, fsapp.StatOperation:
		add("no-read", "writer", mcptest.AuthorizationDeniedBeforeDispatch)
	case fsapp.WriteOperation, fsapp.MkdirOperation, fsapp.DeleteOperation, fsapp.MoveOperation:
		add("no-write", "reader", mcptest.AuthorizationDeniedBeforeDispatch)
		add("write-only", "writer", mcptest.AuthorizationAllowed)
	case fsapp.CopyOperation:
		add("no-source-read", "writer", mcptest.AuthorizationDeniedBeforeDispatch)
		add("no-target-write", "reader", mcptest.AuthorizationDeniedBeforeDispatch)
	default:
		t.Fatalf("missing filesystem security expectations for %+v", route.Operation)
	}
	switch route.Operation.Name {
	case fsapp.ReadOperation, fsapp.StatOperation, fsapp.DeleteOperation, fsapp.CopyOperation, fsapp.MoveOperation:
		add("excluded-source", "guarded", mcptest.AuthorizationDeniedAfterDispatch)
	}
	switch route.Operation.Name {
	case fsapp.WriteOperation, fsapp.MkdirOperation, fsapp.CopyOperation, fsapp.MoveOperation:
		add("excluded-target", "guarded-target", mcptest.AuthorizationDeniedAfterDispatch)
	}
	// Stat denial must conceal the difference between an existing and an
	// absent object. Each call has its corresponding allowed control.
	if route.Operation.Name == fsapp.StatOperation && wire.variant == "existing" {
		var missing mcpOperationCase
		for _, candidate := range mcpToolCases()[route.Tool].operations {
			if candidate.variant == "missing" {
				missing = candidate
			}
		}
		if missing.key != wire.key {
			t.Fatal("missing stat fixture")
		}
		fixture.Cases = append(fixture.Cases,
			authorizationWireCase(route, missing, "no-read-absent", "writer", mcptest.AuthorizationDeniedBeforeDispatch))
	}
	return fixture
}

// The domain contract defines roles and denial boundaries independently of
// the runnable wire cases. Omitting a case must leave its obligation intact.
func authorizationWireObligations(operation execution.OperationID) []mcptest.AuthorizationObligation {
	pre := mcptest.AuthorizationDeniedBeforeDispatch
	late := mcptest.AuthorizationDeniedAfterDispatch
	return map[execution.OperationID][]mcptest.AuthorizationObligation{
		fsapp.ListOperation:   {{Name: "no-read", Boundary: pre}},
		fsapp.ReadOperation:   {{Name: "no-read", Boundary: pre}, {Name: "excluded-source", Boundary: late}},
		fsapp.StatOperation:   {{Name: "no-read", Boundary: pre}, {Name: "no-read-absent", Boundary: pre}, {Name: "excluded-source", Boundary: late}},
		fsapp.WriteOperation:  {{Name: "no-write", Boundary: pre}, {Name: "excluded-target", Boundary: late}},
		fsapp.MkdirOperation:  {{Name: "no-write", Boundary: pre}, {Name: "excluded-target", Boundary: late}},
		fsapp.DeleteOperation: {{Name: "no-write", Boundary: pre}, {Name: "excluded-source", Boundary: late}},
		fsapp.CopyOperation:   {{Name: "no-source-read", Boundary: pre}, {Name: "no-target-write", Boundary: pre}, {Name: "excluded-source", Boundary: late}, {Name: "excluded-target", Boundary: late}},
		fsapp.MoveOperation:   {{Name: "no-write", Boundary: pre}, {Name: "excluded-source", Boundary: late}, {Name: "excluded-target", Boundary: late}},
	}[operation]
}

func TestProductionAuthorizationRequiresCopyTargetDenial(t *testing.T) {
	key := execution.OperationKey{Name: fsapp.CopyOperation, Variant: "overwrite"}
	route := mcptest.AuthorizationRoute{
		Tool: "copy_path", Operation: key, Origin: execution.InheritedSTDIO,
		Backend: execution.CurrentProcess, Protocol: execution.MCP20251125, Delivery: "stdio",
	}
	wire := mcpToolCases()[route.Tool].operations
	index := slices.IndexFunc(wire, func(test mcpOperationCase) bool { return test.key == key })
	if index < 0 {
		t.Fatal("copy overwrite fixture is missing")
	}
	fixture := authorizationWireCases(t, route, wire[index])
	routes := []mcptest.AuthorizationRoute{route}
	if err := mcptest.ValidateAuthorizationMatrix(routes, []mcptest.AuthorizationFixture{fixture}); err != nil {
		t.Fatal(err)
	}
	fixture.Cases = slices.DeleteFunc(fixture.Cases, func(test mcptest.AuthorizationCase) bool {
		return test.Name == "no-target-write"
	})
	if err := mcptest.ValidateAuthorizationMatrix(routes, []mcptest.AuthorizationFixture{fixture}); err == nil ||
		!strings.Contains(err.Error(), "no-target-write") {
		t.Fatalf("coverage gate must reject a missing overwrite target denial: %v", err)
	}
}

func authorizationWireCase(route mcptest.AuthorizationRoute, wire mcpOperationCase, name, rootID string, boundary mcptest.AuthorizationBoundary) mcptest.AuthorizationCase {
	outcome := "access_denied"
	if boundary == mcptest.AuthorizationAllowed {
		outcome = wire.variant
	}
	return mcptest.AuthorizationCase{
		Name: name, Boundary: boundary, Outcome: outcome,
		Exercise: func(t *testing.T) mcptest.AuthorizationObservation {
			registry, root := authorizationWireRegistry(t, wire.setup, rootID)
			args := json.RawMessage(wire.success.arguments)
			params := canonicalMCP(t, map[string]any{"name": route.Tool, "arguments": args})
			before := authorizationDiskState(t, root)
			var observed mcpObservedExecution
			result := mcpResultContext(t, observed.context(t.Context()), mcpRouter(registry, false),
				"tools/call", string(params), string(route.Protocol))
			after := authorizationDiskState(t, root)
			observation := mcptest.AuthorizationObservation{
				Operations: observed.operations, Results: observed.results, PoststateChanged: !maps.Equal(before, after),
			}
			if boundary == mcptest.AuthorizationAllowed {
				decoded, err := mcpDecodeSuccess(t, mcpResultEnvelope(t, result), wire.success)
				if err != nil || decoded.IsError {
					t.Fatalf("allowed request did not return its declared result: %s (%v)", canonicalMCP(t, result), err)
				}
				body := decoded.StructuredContent.(map[string]any)
				if string(canonicalMCP(t, body[wire.success.field])) != string(canonicalMCP(t, wire.success.want)) {
					t.Fatalf("allowed request returned the wrong %s field", wire.success.field)
				}
				want := authorizationAllowedPoststate(t, route.Operation.Name, args, before)
				if !maps.Equal(after, want) {
					t.Fatalf("unexpected targets or effects: got %v, want %v", after, want)
				}
				return observation
			}
			decoded, err := mcptest.DecodeCallToolResult(canonicalMCP(t, result))
			if err != nil || !decoded.IsError {
				t.Fatalf("denial did not return a safe error envelope: %v", err)
			}
			body := decoded.TextContent.(map[string]any)
			observation.Denial, _ = body["category"].(string)
			observation.Disclosed = body["message"] != "filesystem error: access denied"
			return observation
		},
	}
}

func authorizationAllowedPoststate(t *testing.T, operation execution.OperationID, arguments json.RawMessage,
	before map[string]authorizationDiskEntry) map[string]authorizationDiskEntry {
	t.Helper()
	var fields struct{ Path, Content, Source, Target string }
	if err := json.Unmarshal(arguments, &fields); err != nil {
		t.Fatal(err)
	}
	want := maps.Clone(before)
	switch operation {
	case fsapp.ListOperation, fsapp.ReadOperation, fsapp.StatOperation:
	case fsapp.WriteOperation:
		want[fields.Path] = authorizationDiskEntry{content: fields.Content}
	case fsapp.MkdirOperation:
		want[fields.Path] = authorizationDiskEntry{mode: fs.ModeDir}
	case fsapp.DeleteOperation:
		for name := range want {
			if name == fields.Path || strings.HasPrefix(name, fields.Path+"/") {
				delete(want, name)
			}
		}
	case fsapp.CopyOperation, fsapp.MoveOperation:
		source, found := before[fields.Source]
		if !found || !source.mode.IsRegular() {
			t.Fatalf("expected a regular source fixture at %q", fields.Source)
		}
		want[fields.Target] = source
		if operation == fsapp.MoveOperation {
			delete(want, fields.Source)
		}
	default:
		t.Fatalf("missing allowed poststate contract for %q", operation)
	}
	return want
}

func authorizationWireRegistry(t *testing.T, setup func(string) error, rootPolicy string) (*tools.Registry, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "seed.txt"), []byte("seed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		if err := setup(root); err != nil {
			t.Fatal(err)
		}
	}
	// Exclusions protect the physical objects across aliases. Compose a
	// single policy per isolated fixture so a guarded root cannot affect its
	// allowed control through a second name.
	settings := "work.access = ['files.read', 'files.write']\n"
	switch rootPolicy {
	case "work":
	case "reader":
		settings = "work.access = ['files.read']\n"
	case "writer":
		settings = "work.access = ['files.write']\n"
	case "guarded":
		settings += "work.excluded = ['seed.txt', 'directory']\n"
	case "guarded-target":
		settings += "work.excluded = ['written.txt', 'new-directory', 'copied.txt', 'moved.txt']\n"
	default:
		t.Fatalf("unknown fixture policy %q", rootPolicy)
	}
	document := configDocument(t, root, settings+profileSettings(false))
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: writeConfig(t, document)})
	if err != nil {
		t.Fatal(err)
	}
	rootRegistry, err := roots.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := createToolRegistry(rootRegistry, cfg.Files().MaxFileSize(), cfg.Profile())
	if err != nil {
		t.Fatal(err)
	}
	if err := admitProfile(registry); err != nil {
		t.Fatal(err)
	}
	return registry, root
}

type authorizationDiskEntry struct {
	mode    fs.FileMode
	content string
}

func authorizationDiskState(t *testing.T, root string) map[string]authorizationDiskEntry {
	t.Helper()
	state := map[string]authorizationDiskEntry{}
	err := filepath.WalkDir(root, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		entry := authorizationDiskEntry{mode: item.Type()}
		if item.Type().IsRegular() {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			entry.content = string(content)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		state[filepath.ToSlash(relative)] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}
