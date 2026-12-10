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

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	filesystem "github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
)

func TestProductionAuthorizationMatrix(t *testing.T) {
	t.Parallel()

	native := runRootPolicyNativeProofs(t)
	t.Run("required-native-evidence", func(t *testing.T) { checkRootPolicyNativeProofOmissions(t, native) })
	t.Run("retained-native-evidence", func(t *testing.T) { checkRetainedNativeRootEvidence(t, native) })
	routes := declaredAuthorizationWireRoutes(t, revision.ProductionPolicy())
	var fixtures []mcptest.AuthorizationFixture
	toolCases := mcpToolCases()
	for _, version := range revision.ProductionPolicy().Supported() {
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
						authorizationWireCase(route, wire, "allow-"+wire.authorizationOutcomeKey(), "work", mcptest.AuthorizationAllowed))
					fixtures[index].Cases = append(fixtures[index].Cases, rootPolicyResultBudgetCases(route, wire)...)
					continue
				}
				byKey[wire.key] = len(fixtures)
				fixtures = append(fixtures, authorizationWireCases(t, route, wire, native))
			}
		}
	}
	mcptest.RunAuthorizationMatrix(t, routes, fixtures)
}

func declaredAuthorizationWireRoutes(t *testing.T, policy revision.Policy) []mcptest.AuthorizationRoute {
	t.Helper()
	local, cfg, _ := authorizationWireRoot(t, nil, "work", "")
	application, err := fsapp.NewDirect(local, cfg.Profile())
	if err != nil {
		t.Fatal(err)
	}
	registry, err := registryForApplication(application, cfg.Files().MaxFileSize())
	if err != nil {
		t.Fatal(err)
	}
	var routes []mcptest.AuthorizationRoute
	registered := make(map[string][]execution.OperationKey)
	var names []string
	for _, registration := range filesystemTools(wireFileLimit) {
		name := registration.build(nil).Name()
		if _, duplicate := registered[name]; duplicate {
			t.Fatalf("duplicate production tool %q", name)
		}
		keys := application.OperationKeys(registration.route)
		if len(keys) == 0 {
			t.Fatalf("production tool %q has no declared operations", name)
		}
		registered[name] = keys
		names = append(names, name)
	}
	for _, spec := range rootdiscovery.Declarations() {
		name := "list_roots"
		if spec.Key.Name == rootdiscovery.InfoOperation {
			name = "get_root_info"
		}
		registered[name] = []execution.OperationKey{spec.Key}
		names = append(names, name)
	}
	for _, version := range policy.Supported() {
		view, err := registry.PrepareView(handlers.Context{Context: t.Context(), ProtocolVersion: version})
		if err != nil {
			t.Fatal(err)
		}
		composition := view.Composition()
		if len(view.List()) != len(registered) {
			t.Fatalf("revision %s has %d tools in the fully granted view, want %d", version, len(view.List()), len(registered))
		}
		for _, name := range names {
			binding, ok := view.Route(name)
			if !ok {
				t.Fatalf("production catalog has no execution binding for %s", name)
			}
			keys := registered[name]
			if got := view.OperationKeys(name); !slices.Equal(got, keys) {
				t.Fatalf("revision %s tool %q has operations %v, want all declarations %v", version, name, got, keys)
			}
			for _, operation := range keys {
				if !binding.Declared(operation) || !binding.Eligible(operation) {
					t.Fatalf("operation is not bound to its execution route: %+v", operation)
				}
				routes = append(routes, mcptest.AuthorizationRoute{
					Tool: name, Operation: operation, Origin: composition.Origin(),
					Backend: binding.Backend(), Protocol: composition.Protocol(), Delivery: "stdio", Representation: binding.Representation(),
				})
			}
		}
	}
	return routes
}

func TestProductionAuthorizationAfterStaleDiscovery(t *testing.T) {
	testAuthorizationAfterStaleDiscovery(t, protocol.ProtocolVersion, false)
}

func TestAnnotationAuthorizationAfterStaleDiscovery(t *testing.T) {
	for _, version := range mcpCandidatePolicy().Supported() {
		t.Run(version, func(t *testing.T) { testAuthorizationAfterStaleDiscovery(t, version, true) })
	}
}

func testAuthorizationAfterStaleDiscovery(t *testing.T, version string, replayMetadata bool) {
	t.Helper()
	const call = `{"name":"write_file","arguments":{"root_id":"work","path":"new.txt","content":"payload"}}`
	write, _, writeRoot := mcpEffectiveRegistry(t, false, 1024, filesystem.DefaultLimits(), version)
	candidate := version == revision.Stateless
	oldRouter := mcpRouter(write, candidate)
	list := mcpResult(t, oldRouter, "tools/list", "{}", version)
	var entries []protocol.Tool
	if err := json.Unmarshal(list["tools"], &entries); err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(entries, func(entry protocol.Tool) bool { return entry.Name == "write_file" })
	if index < 0 {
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
	params := call
	if replayMetadata {
		var fields map[string]any
		if err := json.Unmarshal([]byte(call), &fields); err != nil {
			t.Fatal(err)
		}
		fields["_meta"] = map[string]any{"fixture.example/discovery": entries[index], "fixture.example/freshness": map[string]any{
			"ttlMs": 900000, "cacheScope": "public", "approvedEarlier": true,
		}}
		params = string(canonicalMCP(t, fields))
	}
	response := mcpOperationWire(t, denied.context(t.Context()), mcpRouter(read, candidate), strings.NewReader(mcpRequest("tools/call", params, version)), version)
	var denial protocol.Error
	if err := json.Unmarshal(response["error"], &denial); err != nil || denial.Code != protocol.ErrInvalidParams ||
		denial.Message != "invalid params" || response["result"] != nil ||
		len(denied.operations) != 0 || len(denied.results) != 0 || !maps.Equal(before, authorizationDiskState(t, root)) {
		t.Fatalf("stale discovery reached a protected route: %s (%v)", canonicalMCP(t, response), err)
	}
}

func authorizationWireCases(t *testing.T, route mcptest.AuthorizationRoute, wire mcpOperationCase, native map[string]bool) mcptest.AuthorizationFixture {
	t.Helper()
	fixture := mcptest.AuthorizationFixture{
		Route: route, Required: authorizationWireObligations(route.Operation),
	}
	add := func(name, root string, boundary mcptest.AuthorizationBoundary) {
		fixture.Cases = append(fixture.Cases, authorizationWireCase(route, wire, name, root, boundary))
	}
	add("allow-"+wire.variant, "work", mcptest.AuthorizationAllowed)
	if discoveryTool(route.Tool) {
		fixture.Cases = append(fixture.Cases, mcptest.AuthorizationCase{
			Name: "no-qualifying-operation", Boundary: mcptest.AuthorizationDeniedBeforeDispatch, Outcome: "invalid_params",
			Exercise: func(t *testing.T) mcptest.AuthorizationObservation {
				root := t.TempDir()
				profile := catalogProfileCase{grants: []capability.ID{}, ceiling: capability.RiskHigh}
				registry := catalogTestRegistry(t, root, profile, string(route.Protocol), catalogRootRights, nil)
				return observeAuthorizationFixture(t, registry, root, route, wire, json.RawMessage(wire.success.arguments),
					mcptest.AuthorizationDeniedBeforeDispatch, "invalid_params")
			},
		})
		if route.Operation.Name == rootdiscovery.InfoOperation {
			fixture.Cases = append(fixture.Cases, runAuthorizationWireCase(route, wire, "hidden-root", "deny-all-alias",
				mcptest.AuthorizationDeniedAfterDispatch, "not_found", "", nil))
		}
		return fixture
	}
	fixture.Cases = append(fixture.Cases, rootPolicyWireCases(route, wire)...)
	for i, scenario := range fixture.Cases {
		proofs := rootPolicyNativeEvidence(route.Operation, scenario.Name)
		if len(proofs) == 0 {
			continue
		}
		fixture.Cases[i].Exercise = func(t *testing.T) mcptest.AuthorizationObservation {
			observed := scenario.Exercise(t)
			checks, err := rootPolicyObservedNativeChecks(proofs, native)
			if err != nil {
				t.Fatal(err)
			}
			observed.Checks = append(observed.Checks, checks...)
			return observed
		}
	}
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
			if candidate.variant == "missing" && candidate.fixture == "reference" {
				missing = candidate
			}
		}
		if missing.key != wire.key {
			t.Fatal("missing stat fixture")
		}
		missing.metadata = wire.metadata
		fixture.Cases = append(fixture.Cases,
			authorizationWireCase(route, missing, "no-read-absent", "writer", mcptest.AuthorizationDeniedBeforeDispatch))
	}
	return fixture
}

// The domain contract defines roles and denial boundaries independently of
// the runnable wire cases. Omitting a case must leave its obligation intact.
func authorizationWireObligations(key execution.OperationKey) []mcptest.AuthorizationObligation {
	pre := mcptest.AuthorizationDeniedBeforeDispatch
	late := mcptest.AuthorizationDeniedAfterDispatch
	if key.Name == rootdiscovery.InfoOperation || key.Name == rootdiscovery.ListOperation {
		obligations := []mcptest.AuthorizationObligation{
			{Name: "allow-complete", Boundary: mcptest.AuthorizationAllowed, Outcome: "complete"},
			{Name: "no-qualifying-operation", Boundary: pre, Outcome: "invalid_params"},
		}
		if key.Name == rootdiscovery.InfoOperation {
			obligations = append(obligations, mcptest.AuthorizationObligation{Name: "hidden-root", Boundary: late, Outcome: "not_found"})
		}
		return obligations
	}
	obligations := map[execution.OperationID][]mcptest.AuthorizationObligation{
		fsapp.ListOperation:   {{Name: "no-read", Boundary: pre}},
		fsapp.ReadOperation:   {{Name: "no-read", Boundary: pre}, {Name: "excluded-source", Boundary: late}},
		fsapp.StatOperation:   {{Name: "no-read", Boundary: pre}, {Name: "no-read-absent", Boundary: pre}, {Name: "excluded-source", Boundary: late}},
		fsapp.WriteOperation:  {{Name: "no-write", Boundary: pre}, {Name: "excluded-target", Boundary: late}},
		fsapp.MkdirOperation:  {{Name: "no-write", Boundary: pre}, {Name: "excluded-target", Boundary: late}},
		fsapp.DeleteOperation: {{Name: "no-write", Boundary: pre}, {Name: "excluded-source", Boundary: late}},
		fsapp.CopyOperation:   {{Name: "no-source-read", Boundary: pre}, {Name: "no-target-write", Boundary: pre}, {Name: "excluded-source", Boundary: late}, {Name: "excluded-target", Boundary: late}},
		fsapp.MoveOperation:   {{Name: "no-write", Boundary: pre}, {Name: "excluded-source", Boundary: late}, {Name: "excluded-target", Boundary: late}},
	}[key.Name]
	return append(obligations, rootPolicyWireObligations(key)...)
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
	fixture := authorizationWireCases(t, route, wire[index], nil)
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

func TestRootPolicyMatrixRequiresConcreteCases(t *testing.T) {
	key := execution.OperationKey{Name: fsapp.CopyOperation, Variant: "overwrite"}
	route := mcptest.AuthorizationRoute{
		Tool: "copy_path", Operation: key, Origin: execution.InheritedSTDIO,
		Backend: execution.CurrentProcess, Protocol: execution.MCP20251125, Delivery: "stdio",
	}
	cases := mcpToolCases()[route.Tool].operations
	index := slices.IndexFunc(cases, func(test mcpOperationCase) bool { return test.key == key })
	if index < 0 {
		t.Fatal("copy overwrite fixture is missing")
	}
	fixture := authorizationWireCases(t, route, cases[index], nil)
	routes := []mcptest.AuthorizationRoute{route}
	if err := mcptest.ValidateAuthorizationMatrix(routes, []mcptest.AuthorizationFixture{fixture}); err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"named-policy-inheritance", "deny-all-exact-id", "unknown-source-root", "unknown-target-root",
		"denied-by-type", "write-limit-exceeded", "physical-alias-as-target", "audit-source-missing",
		"audit-target-present", "result-limit-exceeded-complete",
	} {
		t.Run(required, func(t *testing.T) {
			missing := fixture
			missing.Cases = slices.DeleteFunc(slices.Clone(fixture.Cases), func(scenario mcptest.AuthorizationCase) bool {
				return scenario.Name == required
			})
			if err := mcptest.ValidateAuthorizationMatrix(routes, []mcptest.AuthorizationFixture{missing}); err == nil ||
				!strings.Contains(err.Error(), required) {
				t.Fatalf("coverage gate accepted a missing %q obligation: %v", required, err)
			}
		})
	}
}

func authorizationWireCase(route mcptest.AuthorizationRoute, wire mcpOperationCase, name, rootID string, boundary mcptest.AuthorizationBoundary) mcptest.AuthorizationCase {
	outcome := "access_denied"
	if boundary == mcptest.AuthorizationAllowed {
		outcome = wire.variant
	}
	return runAuthorizationWireCase(route, wire, name, rootID, boundary, outcome, "", nil)
}

func runAuthorizationWireCase(route mcptest.AuthorizationRoute, wire mcpOperationCase, name, rootPolicy string,
	boundary mcptest.AuthorizationBoundary, outcome, fieldOverrides string, changeArgs func(map[string]json.RawMessage),
) mcptest.AuthorizationCase {
	return mcptest.AuthorizationCase{
		Name: name, Boundary: boundary, Outcome: outcome,
		Exercise: func(t *testing.T) mcptest.AuthorizationObservation {
			registry, root := authorizationWireRegistryWithOverrides(t, wire.setup, rootPolicy, fieldOverrides, authorizationWirePolicy(route.Protocol))
			args := json.RawMessage(wire.success.arguments)
			if changeArgs != nil {
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(args, &fields); err != nil {
					t.Fatal(err)
				}
				changeArgs(fields)
				args = canonicalMCP(t, fields)
			}
			return observeAuthorizationFixture(t, registry, root, route, wire, args, boundary, outcome)
		},
	}
}

func observeAuthorizationFixture(t *testing.T, registry *tools.Registry, root string, route mcptest.AuthorizationRoute,
	wire mcpOperationCase, args json.RawMessage, boundary mcptest.AuthorizationBoundary, outcome string,
) mcptest.AuthorizationObservation {
	t.Helper()
	before := authorizationDiskState(t, root)
	var observed mcpObservedExecution
	response, requestMetadata := observeAuthorizationWireCall(t, observed.context(t.Context()), registry, route, args, wire.metadata)
	after := authorizationDiskState(t, root)
	observation := mcptest.AuthorizationObservation{
		Operations: observed.operations, Results: observed.results, PoststateChanged: !maps.Equal(before, after),
		RequestMetadata: requestMetadata,
	}
	if boundary != mcptest.AuthorizationAllowed {
		if !maps.Equal(before, after) {
			t.Fatalf("denied request changed fixture objects: before %v, after %v", before, after)
		}
		observation.Checks = append(observation.Checks, mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationPoststate})
	}
	if raw, ok := response["error"]; ok {
		var denial protocol.Error
		if err := json.Unmarshal(raw, &denial); err != nil || denial.Code != protocol.ErrInvalidParams ||
			denial.Message != "invalid params" || len(denial.Data) != 0 || response["result"] != nil {
			t.Fatalf("unsafe ingress rejection: %s (%v)", raw, err)
		}
		observation.Denial = "invalid_params"
		observation.Checks = append(observation.Checks, mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationRelease})
		return observation
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(response["result"], &result); err != nil {
		t.Fatalf("invalid tool result: %v", err)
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
		observation.Checks = append(observation.Checks, mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationPoststate},
			mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationRelease})
		return observation
	}
	decoded, err := mcptest.DecodeCallToolResult(mcpResultEnvelope(t, result))
	if err != nil || !decoded.IsError {
		t.Fatalf("denial did not return a safe error envelope: %v", err)
	}
	body := decoded.TextContent.(map[string]any)
	observation.Denial, _ = body["category"].(string)
	wantMessage := "filesystem error: " + strings.ReplaceAll(outcome, "_", " ")
	if outcome == "invalid_arguments" {
		wantMessage = "invalid arguments"
	}
	observation.Disclosed = body["message"] != wantMessage || len(body) != 2 || result["structuredContent"] != nil
	if !observation.Disclosed {
		observation.Checks = append(observation.Checks, mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationRelease})
	}
	return observation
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
	case fsapp.ListOperation, fsapp.ReadOperation, fsapp.StatOperation, rootdiscovery.ListOperation, rootdiscovery.InfoOperation:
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

func authorizationWireRegistryWithOverrides(t *testing.T, setup func(string) error, rootPolicy, fieldOverrides string, revisions revision.Policy) (*tools.Registry, string) {
	t.Helper()
	local, cfg, root := authorizationWireRoot(t, setup, rootPolicy, fieldOverrides)
	registry, err := createToolRegistry(local, cfg.Files().MaxFileSize(), cfg.Profile())
	if err != nil {
		t.Fatal(err)
	}
	if err := admitProfileForRevisions(registry, revisions); err != nil {
		t.Fatal(err)
	}
	return registry, root
}

func authorizationWireRoot(t *testing.T, setup func(string) error, rootPolicy, fieldOverrides string) (*roots.Registry, config.Config, string) {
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
	settings := "work.allowed_capabilities = ['files.read', 'files.write']\n"
	profile := profileSettings(false)
	var policy string
	switch rootPolicy {
	case "work":
	case "reader":
		settings = "work.allowed_capabilities = ['files.read']\n"
	case "writer":
		settings = "work.allowed_capabilities = ['files.write']\n"
	case "guarded":
		settings += "work.excluded_paths = ['seed.txt', 'directory']\n"
	case "guarded-target":
		settings += "work.excluded_paths = ['written.txt', 'new-directory', 'copied.txt', 'moved.txt']\n"
	case "inherited":
		settings = "work.policy_id = 'matrix'\n"
		policy = "[policy.matrix]\nallowed_capabilities = ['files.read', 'files.write']\nallowed_extensions = ['.txt']\n"
	case "overridden":
		settings += "work.policy_id = 'matrix'\nwork.excluded_paths = []\n"
		policy = "[policy.matrix]\nallowed_capabilities = []\nexcluded_paths = ['seed.txt', 'directory', 'written.txt', 'new-directory', 'copied.txt', 'moved.txt']\n"
	case "deny-all-alias":
		settings = "work.policy_id = 'matrix'\nwork.allowed_capabilities = []\npeer.path = " + quotedConfigPath(t, root) + "\npeer.policy_id = 'matrix'\n"
		policy = "[policy.matrix]\nallowed_capabilities = ['files.read', 'files.write']\n"
	case "profile-denied":
		profile = profileSettings(true)
	case "risk-denied":
		profile += "max_risk = 'read'\n"
	case "same-path-alias":
		settings += "peer.path = " + quotedConfigPath(t, root) + "\npeer.allowed_capabilities = ['files.read', 'files.write']\n"
	case "separate-root":
		peer := filepath.Join(root, "peer")
		if err := os.Mkdir(peer, 0o700); err != nil {
			t.Fatal(err)
		}
		settings += "peer.path = " + quotedConfigPath(t, peer) + "\npeer.allowed_capabilities = ['files.read', 'files.write']\n"
	case "audit-protection", "audit-protection-missing":
		store := filepath.Join(root, "reserved-audit")
		if err := os.MkdirAll(filepath.Join(store, "present"), 0o700); err != nil {
			t.Fatal(err)
		}
		if rootPolicy == "audit-protection" {
			if err := os.WriteFile(filepath.Join(store, "present", "bound.txt"), []byte("protected-audit-fixture"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		policy = "[audit]\nenabled = false\nstore_path = " + quotedConfigPath(t, store) + "\n"
	default:
		t.Fatalf("unknown fixture policy %q", rootPolicy)
	}
	document := configDocument(t, root, settings+fieldOverrides+profile+policy)
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: writeConfig(t, document)})
	if err != nil {
		t.Fatal(err)
	}
	rootRegistry, err := roots.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return rootRegistry, cfg, root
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
