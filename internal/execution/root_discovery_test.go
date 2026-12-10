package execution

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

type rootProbeBackend struct{}

type rootProbeSnapshot struct {
	rights map[config.RootID]capability.Set
	limits resource.Limits
}

func TestDispatcherRejectsUnsupportedRootPublicationClaims(t *testing.T) {
	profile := profileFixture(t, "base_profile_id='read'\n")
	_, session, _ := sessionFixture(t, nil)
	policy, _ := fixturePolicy(t, session, profile)
	declaration := fixtureDeclaration(t, profile, capability.RiskRead, capability.FilesRead)
	read, err := profile.Catalog().NewRequirement(capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	backend := Registration[probe, string]{
		ID: CurrentProcess, Identity: Identity{Account: "fixture", Binding: "root-claims"},
		Backend: catalogDomainBackend[probe]{}, Operations: []OperationKey{declaration.Key},
	}
	for _, test := range []struct {
		name string
		kind ResourceKind
		use  RootUse
		want bool
	}{
		{"no operands", "", RootUse{Discoverable: true}, false},
		{"unknown disclosure", Filesystem, RootUse{Discoverable: true, Fields: 1 << 15}, false},
		{"working directory", WorkingDirectory, RootUse{Discoverable: true}, false},
		{"unbacked write claim", Filesystem, RootUse{Discoverable: true, Write: true}, false},
		{"conflicting exclusion", Filesystem, RootUse{Discoverable: true, Excluded: true}, false},
		{"explicit exclusion", WorkingDirectory, RootUse{Excluded: true}, true},
		{"declared read access", Filesystem, RootUse{Discoverable: true, Read: true, Fields: config.RootMaxScanSize}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			claim := declaration
			claim.RootUse = test.use
			if test.kind != "" {
				claim.Operands = []OperandRequirement{{Kind: test.kind, Role: Single, Requirement: read}}
			}
			routes := fixtureRoutes(claim)
			routes.RootResource = &rootProbeSnapshot{}
			dispatcher, err := NewDispatcher(policy, CurrentProcess, routes, backend)
			if !test.want {
				if dispatcher != nil || !errors.Is(err, ErrMismatch) {
					t.Fatalf("unsupported root claim escaped declaration binding: %v", err)
				}
				return
			}
			if err != nil || dispatcher == nil || !dispatcher.CatalogRoute().Eligible(claim.Key) {
				t.Fatalf("declared operation was not eligible: %v", err)
			}
		})
	}
}

func (s *rootProbeSnapshot) AccessForRoot(root config.RootID) (capability.Set, resource.Limits, error) {
	set, ok := s.rights[root]
	if !ok {
		return capability.Set{}, resource.Limits{}, ErrRootNotVisible
	}
	return set, s.limits, nil
}

func (rootProbeBackend) Execute(ctx context.Context, call Invocation[config.RootID]) (Completion[EffectiveRootUse], error) {
	binding := call.Binding()
	use, err := binding.RootUse(ctx, call.Command())
	return Complete(binding, use), err
}

func TestRootDiscoveryRequiresCompleteSupportedOperation(t *testing.T) {
	const useRight capability.ID = "example.scan"
	const inspectRight capability.ID = "example.inspect"
	catalog, err := capability.NewCatalog(append(capability.BaseDefinitions(),
		capability.Definition{ID: useRight, Description: "Scan synthetic rooted data.", MinimumRisk: capability.RiskMutation},
		capability.Definition{ID: inspectRight, Description: "Inspect synthetic rooted metadata.", MinimumRisk: capability.RiskMutation},
	)...)
	if err != nil {
		t.Fatal(err)
	}
	makeSet := func(ids ...capability.ID) capability.Set {
		t.Helper()
		set, err := catalog.NewSet(ids...)
		if err != nil {
			t.Fatal(err)
		}
		return set
	}
	requirement := func(id capability.ID) capability.Requirement {
		t.Helper()
		result, err := catalog.NewRequirement(id)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	operation, err := catalog.NewOperation(capability.RiskRead, useRight)
	if err != nil {
		t.Fatal(err)
	}
	keys := []OperationKey{{Name: "fixture.scanning", Variant: "forward"}, {Name: "fixture.scanning", Variant: "reverse"}}
	first := Declaration{Key: keys[0], Operation: operation, RootUse: RootUse{Discoverable: true, Read: true, Fields: config.RootMaxScanSize},
		Operands: []OperandRequirement{
			{Kind: Filesystem, Role: Source, Requirement: requirement(useRight)},
			{Kind: Filesystem, Role: Target, Requirement: requirement(capability.FilesRead)},
		}}
	second := Declaration{Key: keys[1], Operation: operation, RootUse: RootUse{Discoverable: true, Write: true},
		Operands: []OperandRequirement{
			{Kind: Filesystem, Role: Source, Requirement: requirement(capability.FilesRead)},
			{Kind: Filesystem, Role: Target, Requirement: requirement(capability.FilesWrite)},
		}}
	rootRights := map[config.RootID]capability.Set{
		"shared": makeSet(useRight, capability.FilesRead), "scan_only": makeSet(useRight),
		"read_only": makeSet(capability.FilesRead), "write_only": makeSet(capability.FilesWrite), "inspect_only": makeSet(inspectRight),
	}
	inspectOperation, err := catalog.NewOperation(capability.RiskRead, inspectRight)
	if err != nil {
		t.Fatal(err)
	}
	inspect := Declaration{Key: OperationKey{Name: "fixture.inspect", Variant: DefaultVariant}, Operation: inspectOperation,
		Operands: []OperandRequirement{{Kind: Filesystem, Role: Single, Requirement: requirement(inspectRight)}},
		RootUse:  RootUse{Discoverable: true},
	}
	limit := resource.Limits{File: 1024, Write: 1024, Scan: 2048, Result: 4096, Temp: 8192}
	snapshot := &rootProbeSnapshot{rights: rootRights, limits: limit}
	sourceRoutes := Routes[probe]{
		Declarations: []Declaration{first, second}, Key: func(probe) OperationKey { return first.Key },
		Resolve:      func(context.Context, probe) ([]Resource, error) { return nil, ErrMismatch },
		RootResource: snapshot,
	}
	discover := OperationKey{Name: "roots.fixture", Variant: DefaultVariant}
	identity := Identity{Account: "fixture", Binding: "root-discovery"}
	for _, row := range []struct {
		name    string
		ceiling capability.Risk
		support []OperationKey
		want    bool
	}{
		{"supported", capability.RiskMutation, keys, true},
		{"risk ceiling", capability.RiskRead, keys, false},
		{"unsupported", capability.RiskHigh, nil, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, session, _ := sessionFixture(t, nil)
			profile, err := config.BindEffectiveProfile("custom", catalog, row.ceiling, useRight, capability.FilesRead, capability.FilesWrite, inspectRight)
			if err != nil {
				t.Fatal(err)
			}
			policy, request := fixturePolicy(t, session, profile)
			sourceBackend := Registration[probe, string]{
				ID: UserWorker, Identity: identity, Backend: catalogDomainBackend[probe]{}, Operations: row.support,
			}
			source, err := NewDispatcher(policy, UserWorker, sourceRoutes, sourceBackend)
			if err != nil {
				t.Fatal(err)
			}
			bindDiscovery := func(sources ...CatalogRoute) *Dispatcher[config.RootID, EffectiveRootUse] {
				derivation, err := BindRootDerivation(snapshot, sources...)
				if err != nil {
					t.Fatal(err)
				}
				routes := Routes[config.RootID]{
					Declarations: []Declaration{{Key: discover, RootDiscovery: true}}, RootDerivation: derivation,
					Key:     func(config.RootID) OperationKey { return discover },
					Resolve: func(context.Context, config.RootID) ([]Resource, error) { return nil, nil },
				}
				dispatcher, err := NewDispatcher(policy, CurrentProcess, routes, Registration[config.RootID, EffectiveRootUse]{
					ID: CurrentProcess, Identity: identity, Backend: rootProbeBackend{}, Operations: []OperationKey{discover},
				})
				if err != nil {
					t.Fatal(err)
				}
				return dispatcher
			}
			dispatcher := bindDiscovery(source.CatalogRoute())
			route := dispatcher.CatalogRoute()
			if _, err := BindRootDerivation(snapshot, route); !errors.Is(err, ErrMismatch) || route.Eligible(discover) != row.want {
				t.Fatalf("unexpected derived eligibility or self binding: %v", err)
			}
			if _, err := BindCatalogRoutes(map[CatalogRouteID]CatalogRoute{"roots": route}); !errors.Is(err, ErrMismatch) {
				t.Fatalf("derived route admitted absent execution source: %v", err)
			}
			bound := source.CatalogRoute()
			substitution := &rootProbeSnapshot{rights: rootRights, limits: limit}
			if _, err := BindRootDerivation(substitution, bound); !errors.Is(err, ErrMismatch) {
				t.Fatalf("different registry instance accepted with equal resources: %v", err)
			}
			valueRoutes := sourceRoutes
			valueRoutes.RootResource = struct {
				RootResource
				values any
			}{RootResource: snapshot, values: rootRights}
			valueSource, err := NewDispatcher(policy, UserWorker, valueRoutes, sourceBackend)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := BindRootDerivation(valueRoutes.RootResource, valueSource.CatalogRoute()); !errors.Is(err, ErrMismatch) {
				t.Fatalf("registry without pointer identity accepted: %v", err)
			}
			composition := func(routes map[CatalogRouteID]CatalogRoute) CatalogComposition {
				bound, err := BindCatalogRoutes(routes)
				if err != nil {
					t.Fatal(err)
				}
				scope, err := bound.Context(request)
				if err != nil {
					t.Fatal(err)
				}
				return scope.Composition()
			}
			view := composition(map[CatalogRouteID]CatalogRoute{"files": bound, "roots": route})
			active := make(map[CatalogRoute]map[OperationKey]bool)
			if row.want {
				active[route] = map[OperationKey]bool{discover: true}
				active[bound] = map[OperationKey]bool{keys[0]: true, keys[1]: true}
			}
			if view.RootSourcesCovered(nil) == row.want || !view.RootSourcesCovered(active) ||
				(row.want && view.RootSourcesCovered(map[CatalogRoute]map[OperationKey]bool{route: {discover: true}})) {
				t.Fatal("transport coverage did not bind the exact active source operations")
			}
			got, err := dispatcher.Dispatch(t.Context(), request, "shared", nil)
			if !row.want {
				if !errors.Is(err, ErrDenied) || got.Read || got.Write {
					t.Fatalf("inadmissible source: %+v %v", got, err)
				}
				return
			}
			if err != nil || !got.Read || got.Write || got.Fields != config.RootMaxScanSize ||
				got.ResultBytes != limit.Result || !slices.Equal(got.Capabilities, []capability.ID{useRight, capability.FilesRead}) {
				t.Fatalf("unexpected root use: %+v %v", got, err)
			}
			for _, id := range []config.RootID{"scan_only", "read_only", "write_only", "absent"} {
				if _, err := dispatcher.Dispatch(t.Context(), request, id, nil); !errors.Is(err, ErrRootNotVisible) {
					t.Fatalf("partial or absent binding escaped projection: %v", err)
				}
			}
			bindInspection := func(declaration Declaration) *Dispatcher[config.RootID, string] {
				routes := Routes[config.RootID]{RootResource: snapshot, Declarations: []Declaration{declaration},
					Key: func(config.RootID) OperationKey { return declaration.Key },
					Resolve: func(_ context.Context, id config.RootID) ([]Resource, error) {
						access, limits, err := snapshot.AccessForRoot(id)
						return []Resource{{Kind: Filesystem, Role: Single, ID: string(id), Access: access, Limits: limits}}, err
					},
				}
				worker, err := NewDispatcher(policy, ServiceAccount, routes, Registration[config.RootID, string]{
					ID: ServiceAccount, Identity: identity, Backend: catalogDomainBackend[config.RootID]{}, Operations: routes.OperationKeys(),
				})
				if err != nil {
					t.Fatal(err)
				}
				return worker
			}
			worker := bindInspection(inspect)
			inspection := worker.CatalogRoute()
			active[inspection] = map[OperationKey]bool{inspect.Key: true}
			allRoutes := map[CatalogRouteID]CatalogRoute{"files": bound, "inspection": inspection, "roots": route}
			if composition(allRoutes).RootSourcesCovered(active) {
				t.Fatal("an independently active, omitted root source passed activation")
			}
			allDerived := bindDiscovery(bound, inspection)
			delete(active, route)
			active[allDerived.CatalogRoute()] = map[OperationKey]bool{discover: true}
			allRoutes["roots"] = allDerived.CatalogRoute()
			if !composition(allRoutes).RootSourcesCovered(active) {
				t.Fatal("independent rooted operation did not close the active composition")
			}
			if _, err := worker.Dispatch(t.Context(), request, "inspect_only", nil); err != nil {
				t.Fatalf("the independently bound backend did not admit its own root: %v", err)
			}
			inspectionUse, err := allDerived.Dispatch(t.Context(), request, "inspect_only", nil)
			if err != nil || inspectionUse.Read || inspectionUse.Write || inspectionUse.ResultBytes != limit.Result ||
				!slices.Equal(inspectionUse.Capabilities, []capability.ID{inspectRight}) {
				t.Fatalf("wrong non-file-access projection: %+v %v", inspectionUse, err)
			}
			delete(active, allDerived.CatalogRoute())
			delete(active, inspection)
			active[route] = map[OperationKey]bool{discover: true}
			allRoutes["roots"] = route
			for _, disposition := range []RootUse{{}, {Excluded: true}} {
				declaration := inspect
				declaration.RootUse = disposition
				side := bindInspection(declaration).CatalogRoute()
				allRoutes["inspection"] = side
				active[side] = map[OperationKey]bool{inspect.Key: true}
				if composition(allRoutes).RootSourcesCovered(active) != disposition.Excluded {
					t.Fatalf("incorrect activation for explicit exclusion %+v", disposition)
				}
				delete(active, side)
			}
			other, err := request.session.PublishAuthority()
			if err != nil || other.revision == request.session.revision {
				t.Fatalf("session publication failed: %v", err)
			}
			if _, err := dispatcher.Dispatch(t.Context(), request, "shared", nil); !errors.Is(err, ErrMismatch) {
				t.Fatalf("stale authorization produced metadata: %v", err)
			}
			missing := sourceRoutes
			missing.Declarations = []Declaration{first, second}
			missing.Declarations[0].RootUse = RootUse{}
			missingSource, err := NewDispatcher(policy, UserWorker, missing, sourceBackend)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := BindRootDerivation(snapshot, missingSource.CatalogRoute()); !errors.Is(err, ErrMismatch) {
				t.Fatalf("missing rooted declaration was accepted: %v", err)
			}
		})
	}
}
