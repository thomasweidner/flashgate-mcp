package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
)

type catalogProfileCase struct {
	name     string
	grants   []capability.ID
	ceiling  capability.Risk
	measured bool
}

func catalogProfileCases() []catalogProfileCase {
	profiles := make([]catalogProfileCase, 0, len(measuredProfiles)+2)
	for _, binding := range measuredProfiles {
		profiles = append(profiles, catalogProfileCase{
			name:   fmt.Sprintf("%s-%v-%d", binding.view, binding.grants, binding.ceiling),
			grants: binding.grants, ceiling: binding.ceiling, measured: true,
		})
	}
	return append(profiles,
		catalogProfileCase{name: "TEST_ONLY-empty", grants: []capability.ID{}, ceiling: capability.RiskHigh},
		catalogProfileCase{name: "TEST_ONLY-write-only", grants: []capability.ID{capability.FilesWrite}, ceiling: capability.RiskHigh},
	)
}

// The independent domain expectations are checked against every filesystem
// declaration by TestFilesystemAuthorizationDeclarations. Catalog admission
// is compared here without calling Policy.Allows or CatalogRoute.Eligible.
func catalogExpectedEligibility(t *testing.T, p catalogProfileCase, key execution.OperationKey) bool {
	t.Helper()
	read, write := capability.FilesRead, capability.FilesWrite
	switch key.Name {
	case rootdiscovery.ListOperation, rootdiscovery.InfoOperation:
		return (slices.Contains(p.grants, read) && p.ceiling >= capability.RiskRead) ||
			(slices.Contains(p.grants, write) && p.ceiling >= capability.RiskMutation)
	case fsapp.ListOperation, fsapp.ReadOperation, fsapp.StatOperation:
		return slices.Contains(p.grants, read)
	case fsapp.CopyOperation:
		return slices.Contains(p.grants, read) && slices.Contains(p.grants, write) && p.ceiling >= capability.RiskMutation
	case fsapp.WriteOperation, fsapp.MkdirOperation, fsapp.DeleteOperation, fsapp.MoveOperation:
		return slices.Contains(p.grants, write) && p.ceiling >= capability.RiskMutation
	default:
		t.Fatalf("missing independent catalog expectation for %+v", key)
		return false
	}
}

func catalogTestRegistry(t *testing.T, root string, p catalogProfileCase, version, rootRights string, probe *catalogAcquisitionProbe) *tools.Registry {
	t.Helper()
	ceiling := map[capability.Risk]string{
		capability.RiskRead: "read", capability.RiskMutation: "mutation", capability.RiskHigh: "high",
	}[p.ceiling]
	grants := canonicalMCP(t, p.grants)
	settings := fmt.Sprintf("work.allowed_capabilities = %s\n[profiles]\nbase_profile_id = 'fixture'\nmax_risk = %q\n[profiles.fixture]\nallowed_capabilities = %s\n",
		rootRights, ceiling, grants)
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: writeConfig(t, configDocument(t, root, settings))})
	if err != nil {
		t.Fatal(err)
	}
	var observe func(config.RootID, string)
	if probe != nil {
		observe = probe.record
	}
	local, err := roots.NewWithNativeAcquisitionObserver(cfg, observe)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := createToolRegistry(local, wireFileLimit, cfg.Profile())
	if err != nil {
		t.Fatal(err)
	}
	err = admitProfileForRevisions(registry, authorizationWirePolicy(execution.Protocol(version)))
	if p.measured && err != nil {
		t.Fatalf("measured profile failed activation: %v", err)
	}
	if !p.measured && (err == nil || !strings.Contains(err.Error(), "unmeasured effective profile")) {
		t.Fatalf("unmeasured composition passed activation or failed elsewhere: %v", err)
	}
	return registry
}

const catalogRootRights = "['files.read', 'files.write']"

func TestNegativeEffectiveCatalog(t *testing.T) {
	t.Parallel()

	profiles := catalogProfileCases()
	wireCases := mcpToolCases()
	versions := revision.NewPolicy(append(revision.ProductionPolicy().Supported(), mcpCandidatePolicy().Supported()...)...)
	routes := declaredAuthorizationWireRoutes(t, versions)
	for _, version := range versions.Supported() {
		t.Run("discovery/"+version, func(t *testing.T) {
			for _, p := range profiles {
				t.Run(p.name, func(t *testing.T) {
					t.Parallel()
					registry := catalogTestRegistry(t, t.TempDir(), p, version, catalogRootRights, nil)
					assertCatalogDiscovery(t, registry, p, version, routes)
				})
			}
		})
	}

	requirements := catalogWireRequirements(t, profiles, routes)
	fixtures := make([]mcptest.AuthorizationFixture, 0, len(routes))
	for _, route := range routes {
		for _, p := range profiles {
			for _, wire := range wireCases[route.Tool].operations {
				if route.Operation != wire.key {
					continue
				}
				if len(fixtures) == 0 || fixtures[len(fixtures)-1].Route != route {
					fixtures = append(fixtures, mcptest.AuthorizationFixture{Route: route})
				}
				boundary, outcome := catalogCallExpectation(t, p, route, wire.variant)
				name := catalogWireCaseName(p, wire.binding())
				index := len(fixtures) - 1
				fixtures[index].Cases = append(fixtures[index].Cases, mcptest.AuthorizationCase{
					Name: name, Boundary: boundary, Outcome: outcome,
					Exercise: func(t *testing.T) mcptest.AuthorizationObservation {
						version := string(route.Protocol)
						root := newCatalogOperationRoot(t, wire)
						var probe catalogAcquisitionProbe
						registry := catalogTestRegistry(t, root, p, version, catalogRootRights, &probe)
						args := json.RawMessage(wire.success.arguments)
						first := observeCatalogAuthorization(t, registry, root, route, wire, args, boundary, outcome, &probe)
						if boundary == mcptest.AuthorizationDeniedBeforeDispatch {
							checkCatalogReplay(t, registry, root, route, wire, args, &probe)
						}
						return first
					},
				})
			}
		}
	}
	mcptest.RunAuthorizationMatrixWithRequirements(t, routes, fixtures, requirements)
	t.Run("coverage-rejects-omissions-and-substitutions", func(t *testing.T) {
		checkCatalogCoverageFailures(t, routes, fixtures, requirements)
	})
}

func checkCatalogReplay(t *testing.T, denied *tools.Registry, root string, route mcptest.AuthorizationRoute, wire mcpOperationCase, args json.RawMessage, probe *catalogAcquisitionProbe) {
	t.Helper()
	version := string(route.Protocol)
	full := catalogProfileCase{grants: []capability.ID{capability.FilesRead, capability.FilesWrite}, ceiling: capability.RiskHigh, measured: true}
	previous := catalogTestRegistry(t, root, full, version, catalogRootRights, probe)
	list := mcpResult(t, mcpRouter(previous, version == revision.Stateless), "tools/list", "{}", version)
	var definitions []struct{ Name string }
	if err := json.Unmarshal(list["tools"], &definitions); err != nil ||
		!slices.ContainsFunc(definitions, func(definition struct{ Name string }) bool { return definition.Name == route.Tool }) {
		t.Fatalf("previous discovery did not advertise the replayed tool %q: %v", route.Tool, err)
	}
	view, err := previous.PrepareView(handlers.Context{Context: t.Context(), ProtocolVersion: version})
	if err != nil || !slices.Contains(view.OperationKeys(route.Tool), route.Operation) {
		t.Fatalf("previous view did not admit the replayed variant %+v: %v", route.Operation, err)
	}
	replay := observeCatalogAuthorization(t, denied, root, route, wire, args, mcptest.AuthorizationDeniedBeforeDispatch, "invalid_params", probe)
	if replay.Denial != "invalid_params" || len(replay.Operations) != 0 || len(replay.Results) != 0 || replay.Disclosed || replay.PoststateChanged {
		t.Fatalf("earlier discovery changed current denial: %+v", replay)
	}
	control := observeCatalogAuthorization(t, previous, root, route, wire, args, mcptest.AuthorizationAllowed, wire.variant, probe)
	if control.Denial != "" || !slices.Equal(control.Operations, []execution.OperationKey{route.Operation}) ||
		!slices.Equal(control.Results, []string{wire.variant}) {
		t.Fatalf("same-root control did not execute the expected operation: %+v", control)
	}
}

func checkCatalogCoverageFailures(t *testing.T, routes []mcptest.AuthorizationRoute, fixtures []mcptest.AuthorizationFixture,
	requirements mcptest.AuthorizationRequirements,
) {
	t.Helper()
	for _, mutation := range []struct {
		name   string
		change func([]mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture
	}{
		{"missing fixture", func(f []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture { return f[1:] }},
		{"duplicate fixture", func(f []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture { return append(f, f[0]) }},
		{"missing exact case", func(f []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			f[0].Cases = f[0].Cases[:len(f[0].Cases)-1]
			return f
		}},
		{"wrong operation variant", func(f []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			f[0].Route.Operation.Variant = "unknown-fixture-variant"
			return f
		}},
		{"wrong backend", func(f []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			f[0].Route.Backend = "synthetic-substitute"
			return f
		}},
		{"wrong representation", func(f []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			f[0].Route.Representation = "synthetic-substitute"
			return f
		}},
		{"wrong revision", func(f []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			f[0].Route.Protocol = "synthetic-substitute"
			return f
		}},
		{"non-executable case", func(f []mcptest.AuthorizationFixture) []mcptest.AuthorizationFixture {
			f[0].Cases = slices.Clone(f[0].Cases)
			f[0].Cases[0].Exercise = nil
			return f
		}},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			changed := mutation.change(slices.Clone(fixtures))
			if err := mcptest.ValidateAuthorizationMatrixWithRequirements(routes, changed, requirements); err == nil {
				t.Fatal("invalid coverage passed")
			}
		})
	}
}

func catalogCallExpectation(t *testing.T, p catalogProfileCase, route mcptest.AuthorizationRoute, resultVariant string) (mcptest.AuthorizationBoundary, string) {
	t.Helper()
	if p.measured && catalogExpectedEligibility(t, p, route.Operation) {
		return mcptest.AuthorizationAllowed, resultVariant
	}
	return mcptest.AuthorizationDeniedBeforeDispatch, "invalid_params"
}

func catalogWireCaseName(p catalogProfileCase, wire wireOperationCase) string {
	return p.name + "/" + wire.Variant + "/" + wire.Fixture
}

// The measured full-profile bindings establish case obligations independently
// of the arguments and executable fixtures in mcpToolCases.
func catalogWireRequirements(t *testing.T, profiles []catalogProfileCase, routes []mcptest.AuthorizationRoute) mcptest.AuthorizationRequirements {
	t.Helper()
	snapshots := make(map[execution.Protocol]wireSnapshot)
	requirements := make(mcptest.AuthorizationRequirements, len(routes))
	for _, route := range routes {
		snapshot, loaded := snapshots[route.Protocol]
		if !loaded {
			raw, err := profileWireFixtures.ReadFile("testdata/mcp/" + string(route.Protocol) + "-write.json")
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &snapshot); err != nil {
				t.Fatal(err)
			}
			snapshots[route.Protocol] = snapshot
		}
		for _, wire := range snapshot.OperationCases[route.Tool] {
			if wire.Operation != wireOperationKey(route.Operation) {
				continue
			}
			for _, p := range profiles {
				boundary, outcome := catalogCallExpectation(t, p, route, wire.Variant)
				requirements[route] = append(requirements[route], catalogCallObligation(route, catalogWireCaseName(p, wire), boundary, outcome))
			}
		}
	}
	return requirements
}

func catalogCallObligation(route mcptest.AuthorizationRoute, name string, boundary mcptest.AuthorizationBoundary, outcome string) mcptest.AuthorizationObligation {
	checks := []mcptest.AuthorizationCheck{
		{Kind: mcptest.AuthorizationPoststate}, {Kind: mcptest.AuthorizationRelease},
	}
	for _, role := range catalogOperandRoles(route.Operation) {
		checks = append(checks, mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationAcquisition, Operand: role})
	}
	return mcptest.AuthorizationObligation{
		Name: name, Boundary: boundary, Outcome: outcome, Checks: checks,
	}
}

type catalogAcquisition struct {
	root config.RootID
	path string
}

type catalogAcquisitionProbe struct {
	events []catalogAcquisition
}

func (p *catalogAcquisitionProbe) record(root config.RootID, relative string) {
	p.events = append(p.events, catalogAcquisition{root, relative})
}

func catalogOperandRoles(key execution.OperationKey) []execution.OperandRole {
	switch key.Name {
	case rootdiscovery.ListOperation, rootdiscovery.InfoOperation:
		return nil
	case fsapp.CopyOperation, fsapp.MoveOperation:
		return []execution.OperandRole{execution.Source, execution.Target}
	default:
		return []execution.OperandRole{execution.Single}
	}
}

func observeCatalogAuthorization(t *testing.T, registry *tools.Registry, root string, route mcptest.AuthorizationRoute,
	wire mcpOperationCase, args json.RawMessage, boundary mcptest.AuthorizationBoundary, outcome string, probe *catalogAcquisitionProbe,
) mcptest.AuthorizationObservation {
	t.Helper()
	probe.events = nil
	result := observeAuthorizationFixture(t, registry, root, route, wire, args, boundary, outcome)
	var fields struct {
		Root                 config.RootID `json:"root_id"`
		SourceRoot           config.RootID `json:"source_root_id"`
		TargetRoot           config.RootID `json:"target_root_id"`
		Path, Source, Target string
	}
	if err := json.Unmarshal(args, &fields); err != nil {
		t.Fatal(err)
	}
	denied := boundary == mcptest.AuthorizationDeniedBeforeDispatch
	if (denied || discoveryTool(route.Tool)) && len(probe.events) != 0 {
		t.Fatalf("denied catalog call acquired native root handles: %v", probe.events)
	}
	for _, role := range catalogOperandRoles(route.Operation) {
		rootID, relative := fields.Root, fields.Path
		switch role {
		case execution.Source:
			rootID, relative = fields.SourceRoot, fields.Source
		case execution.Target:
			rootID, relative = fields.TargetRoot, fields.Target
		}
		if rootID != "work" || relative == "" {
			t.Fatalf("catalog fixture lacks its exact named-root operand %q", role)
		}
		if !denied && !slices.Contains(probe.events, catalogAcquisition{rootID, filepath.Clean(relative)}) {
			t.Fatalf("allowed control did not acquire the bound native operand %s/%s: %v", rootID, relative, probe.events)
		}
		result.Checks = append(result.Checks, mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationAcquisition, Operand: role})
	}
	return result
}

func newCatalogOperationRoot(t *testing.T, wire mcpOperationCase) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "seed.txt"), []byte("seed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if wire.setup != nil {
		if err := wire.setup(root); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func assertCatalogDiscovery(t *testing.T, registry *tools.Registry, p catalogProfileCase, version string, routes []mcptest.AuthorizationRoute) {
	t.Helper()
	want := make(map[string][]execution.OperationKey)
	var names []string
	for _, route := range routes {
		if string(route.Protocol) == version && catalogExpectedEligibility(t, p, route.Operation) {
			if _, known := want[route.Tool]; !known {
				names = append(names, route.Tool)
			}
			want[route.Tool] = append(want[route.Tool], route.Operation)
		}
	}
	view, err := registry.PrepareView(handlers.Context{Context: t.Context(), ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.List()) != len(names) {
		t.Fatalf("effective view contains %d tools, want %v", len(view.List()), names)
	}
	for i, tool := range view.List() {
		if tool.Name() != names[i] || !slices.Equal(view.OperationKeys(tool.Name()), want[names[i]]) {
			t.Fatalf("unexpected definition %q or variants %v, want %q with %v",
				tool.Name(), view.OperationKeys(tool.Name()), names[i], want[names[i]])
		}
	}
	router := mcpRouter(registry, version == revision.Stateless)
	request := mcpRequest("tools/list", "{}", version)
	if !p.measured {
		router = mcpDispatchFixtureRouter("flashgate", "conformance-fixture", registry, authorizationWirePolicy(execution.Protocol(version)))
		response := mcpOperationWire(t, t.Context(), router, strings.NewReader(request), version)
		var rpc protocol.Error
		if err := json.Unmarshal(response["error"], &rpc); err != nil || rpc.Code != protocol.ErrInvalidParams || response["result"] != nil {
			t.Fatalf("unmeasured composition exposed a public catalog: %s", canonicalMCP(t, response))
		}
		return
	}
	response := mcpOperationWire(t, t.Context(), router, strings.NewReader(request), version)
	data := response["result"]
	var list struct{ Tools []protocol.Tool }
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(list.Tools, names, func(tool protocol.Tool, name string) bool { return tool.Name == name }) {
		t.Fatalf("public tools/list returned %s, want tool names %v", data, names)
	}
	for i := range 3 {
		t.Run(fmt.Sprintf("replay-%d", i), func(t *testing.T) {
			t.Parallel()
			replay := strings.Replace(request, `"id":1`, fmt.Sprintf(`"id":%d`, i+2), 1)
			got := mcpOperationWire(t, t.Context(), router, strings.NewReader(replay), version)
			if !bytes.Equal(got["result"], data) {
				t.Fatalf("catalog bytes changed across requests: got %s, want %s", got["result"], data)
			}
		})
	}
}

func TestNegativeCatalogExactRoot(t *testing.T) {
	full := catalogProfileCase{grants: []capability.ID{capability.FilesRead, capability.FilesWrite}, ceiling: capability.RiskHigh, measured: true}
	versions := revision.NewPolicy(append(revision.ProductionPolicy().Supported(), mcpCandidatePolicy().Supported()...)...)
	cases := mcpToolCases()
	routes := declaredAuthorizationWireRoutes(t, versions)
	for _, route := range routes {
		if route.Operation.Name != fsapp.CopyOperation {
			continue
		}
		t.Run(string(route.Protocol)+"/"+string(route.Operation.Variant), func(t *testing.T) {
			version := string(route.Protocol)
			fixtures := cases[route.Tool].operations
			index := slices.IndexFunc(fixtures, func(f mcpOperationCase) bool { return f.key == route.Operation })
			if index < 0 {
				t.Fatal("copy declaration has no executable fixture")
			}
			wire := fixtures[index]
			root := newCatalogOperationRoot(t, wire)
			var probe catalogAcquisitionProbe
			readable := catalogTestRegistry(t, root, full, version, "['files.read']", &probe)
			assertCatalogDiscovery(t, readable, full, version, routes)
			args := json.RawMessage(wire.success.arguments)
			denied := observeCatalogAuthorization(t, readable, root, route, wire, args, mcptest.AuthorizationDeniedBeforeDispatch, "access_denied", &probe)
			if denied.Denial != "access_denied" || len(denied.Operations) != 0 || len(denied.Results) != 0 || denied.Disclosed || denied.PoststateChanged {
				t.Fatalf("visible copy escaped its exact root's target policy: %+v", denied)
			}
			permitted := catalogTestRegistry(t, root, full, version, catalogRootRights, &probe)
			allowed := observeCatalogAuthorization(t, permitted, root, route, wire, args, mcptest.AuthorizationAllowed, wire.variant, &probe)
			if !slices.Equal(allowed.Operations, []execution.OperationKey{route.Operation}) ||
				!slices.Equal(allowed.Results, []string{wire.variant}) {
				t.Fatalf("copy control on the same named root did not acquire and copy its source: %+v", allowed)
			}
		})
	}
}
