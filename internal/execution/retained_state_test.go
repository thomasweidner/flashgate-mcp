package execution

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/operation"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

type stateCommand struct {
	key          OperationKey
	resources    []Resource
	run          func(context.Context) error
	resolveErr   error
	beforeEffect error
}

type stateBackend func(context.Context, Invocation[stateCommand]) (Completion[string], error)

func (f stateBackend) Execute(ctx context.Context, call Invocation[stateCommand]) (Completion[string], error) {
	return f(ctx, call)
}

func stateKey(name string) OperationKey {
	return OperationKey{Name: OperationID("fixture." + name), Variant: DefaultVariant}
}

func TestBL382RetainedOriginRestrictionRevokesPublishedAuthority(t *testing.T) {
	fixture := newStateFixture(t, "job", PrincipalOwned)
	profile := fixture.profile(t, "operator", capability.RiskRead, capability.FilesRead, capability.SystemRead)
	var effects atomic.Int64
	initial, session := fixture.compose(t, stateSession(t, fixture.runtime, "alice"), profile,
		simulatedStateIdentity, ServiceAccount, nil, &effects)
	state, _ := createState(t, initial, session, nil)
	ref := fixture.contract.NewReference()
	obj := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	deliver := stateCommand{key: stateKey("deliver")}
	oldRequest := stateRequest(t, initial, session, deliver.key)

	selection, err := operation.Compile([]operation.Tool{{
		Name: "fixture_create", Operation: fixture.contract.origin.Name,
		Variants: []operation.Variant{{ID: DefaultVariant}},
	}}, []string{"fixture_create"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	restricted, authenticated := fixture.compose(t, stateSession(t, fixture.runtime, "alice"), profile.WithSelection(selection),
		simulatedStateIdentity, ServiceAccount, nil, &effects)
	narrowed, err := session.RefreshConnection(authenticated)
	if err != nil {
		t.Fatal(err)
	}
	request, err := narrowed.Request(MCP20251125, 4096)
	if err != nil {
		t.Fatal(err)
	}
	before := effects.Load()
	for _, row := range []struct {
		dispatch *Dispatcher[stateCommand, string]
		request  Request
	}{{initial, oldRequest}, {restricted, request}} {
		if err := row.dispatch.DispatchRetained(t.Context(), row.request, deliver, ref, obj.lookup(ref, deliver), rejectRelease(t)); err != ErrStateAccessDenied {
			t.Fatalf("excluded origin admitted retained release: %v", err)
		}
	}
	if effects.Load() != before || obj.lookups.Load() != 0 {
		t.Fatal("revoked action reached lookup or a native effect")
	}
}

func TestBL382RetainedSelectionAuditAndCompatibleReuse(t *testing.T) {
	for _, row := range []struct {
		name, exclusion string
		removeGrant     bool
		allow           bool
	}{
		{"unrelated selection", "fixture_inspect", false, true},
		{"action alias", "fixture_deliver_alias", false, false},
		{"origin selection", "fixture_create", false, false},
		{"unrelated selection with missing grant", "fixture_inspect", true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newStateFixture(t, "job", PrincipalOwned)
			full := f.profile(t, "operator", capability.RiskRead, capability.FilesRead, capability.SystemRead)
			sink := new(auditProbeSink)
			recorder, err := audit.NewRecorder(audit.Limits{
				EventBytes: 4096, QueueEvents: 64, QueueBytes: 64 << 10, BatchEvents: 8, BatchBytes: 32 << 10,
				FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
			}, "retained-selection", [32]byte{38}, sink, nil)
			if err != nil {
				t.Fatal(err)
			}
			recorder.Start()
			t.Cleanup(func() { _ = recorder.Close(context.Background()) })
			var effects atomic.Int64
			initial, session := f.compose(t, stateSession(t, f.runtime, "alice"), full,
				simulatedStateIdentity, ServiceAccount, recorder, &effects)
			state, origin := createState(t, initial, session, nil)
			ref := f.contract.NewReference()
			object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
			command := stateCommand{key: stateKey("deliver")}
			old, staleView := stateRequestView(t, initial, session, command.key)
			if !staleView.Eligible(command.key) {
				t.Fatal("original catalog did not admit its retained action")
			}
			declarations := []operation.Tool{
				{Name: "fixture_inspect", Operation: stateKey("inspect").Name, Variants: []operation.Variant{{ID: DefaultVariant}}},
				{Name: "fixture_create", Operation: f.contract.origin.Name, Variants: []operation.Variant{{ID: DefaultVariant}}},
				{Name: "fixture_deliver", Operation: command.key.Name, Variants: []operation.Variant{{ID: DefaultVariant}}},
				{Name: "fixture_deliver_alias", Operation: command.key.Name, Variants: []operation.Variant{{ID: DefaultVariant}}},
			}
			selection, err := operation.Compile(declarations, []string{row.exclusion}, nil)
			if err != nil {
				t.Fatal(err)
			}
			profile := full
			if row.removeGrant {
				profile = f.profile(t, "operator", capability.RiskRead, capability.SystemRead)
			}
			current, authenticated := f.compose(t, stateSession(t, f.runtime, "alice"), profile.WithSelection(selection),
				simulatedStateIdentity, ServiceAccount, recorder, &effects)
			updated, err := session.RefreshConnection(authenticated)
			if err != nil {
				t.Fatal(err)
			}
			before := effects.Load()
			if err := initial.DispatchRetained(t.Context(), old, command, ref, object.lookup(ref, command), rejectRelease(t)); err != ErrStateAccessDenied || object.lookups.Load() != 0 || effects.Load() != before {
				t.Fatalf("stale selection view reached the retained object: %v", err)
			}
			request, view := stateRequestView(t, current, updated, command.key)
			if view.Eligible(command.key) != row.allow {
				t.Fatal("current catalog disagrees with retained admission")
			}
			var released string
			err = current.DispatchRetained(t.Context(), request, command, ref, object.lookup(ref, command), func(value string) error {
				if released != "" {
					t.Fatal("repeated retained release")
				}
				released = value
				return nil
			})
			if row.allow {
				if err != nil || released != "protected fixture result" || object.lookups.Load() != 1 || effects.Load() != before+1 {
					t.Fatalf("compatible retained effect and result were not released exactly once: %v", err)
				}
			} else if err != ErrStateAccessDenied || released != "" || object.lookups.Load() != 0 || effects.Load() != before {
				t.Fatalf("denied retained action reached lookup, effect or release: %v", err)
			}
			if !object.mu.TryLock() {
				t.Fatal("retained policy left the object lease locked against owner cleanup")
			}
			if object.state != state || !object.active {
				object.mu.Unlock()
				t.Fatal("selection changed the owner's retained object")
			}
			object.mu.Unlock()
			if err := recorder.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			var phases []audit.Phase
			for _, data := range sink.records {
				for _, private := range []string{ref, "protected fixture result", "fixture-subject", "object-start"} {
					if strings.Contains(string(data), private) {
						t.Fatal("retained audit leaked a protected fixture value")
					}
				}
				var event struct {
					Current   audit.Reference  `json:"correlation"`
					Original  *audit.Reference `json:"original"`
					Phase     audit.Phase      `json:"phase"`
					Reason    audit.Reason     `json:"reason"`
					Operation string           `json:"operation"`
				}
				if err := json.Unmarshal(data, &event); err != nil {
					t.Fatal(err)
				}
				if event.Current.Request != request.Correlation() {
					continue
				}
				phases = append(phases, event.Phase)
				if event.Operation != string(command.key.Name) || event.Current.Runtime != f.runtime.generation {
					t.Fatalf("incorrect actual action audit binding: %s", data)
				}
				if row.allow {
					if event.Original == nil || event.Original.Request != origin.Correlation() || event.Original.Runtime != f.runtime.generation {
						t.Fatalf("retained release lost original audit correlation: %s", data)
					}
				} else if event.Original != nil || event.Reason != audit.GrantDenied {
					t.Fatalf("selection or grant denial exposed state or the wrong decision: %s", data)
				}
			}
			want := []audit.Phase{audit.Decision}
			if row.allow {
				want = append(want, audit.Intent, audit.Release, audit.Outcome)
			}
			if !slices.Equal(phases, want) {
				t.Fatalf("audit phases %v, want %v", phases, want)
			}
		})
	}
}

var simulatedStateIdentity = Identity{Account: "fixture-account", Binding: "simulated-worker-instance"}

type stateFixture struct {
	contract *StateContract
	actions  map[string]*StateAction
	catalog  capability.Catalog
	runtime  *Runtime
}

func newStateFixture(t testing.TB, kind string, owner StateOwnership, operands ...int) stateFixture {
	t.Helper()
	names := []string{"status", "wait", "read", "resume", "cancel", "stop", "retry", "deliver"}
	var specs []StateActionSpec
	for _, name := range names {
		var projection []int
		switch name {
		case "read", "resume", "retry", "deliver":
			projection = operands
		}
		specs = append(specs, StateActionSpec{Key: stateKey(name), Operands: projection})
		if name == "resume" {
			specs[len(specs)-1].Revisions = []Protocol{MCP20251125, MCP20260728}
		}
	}
	contract, err := NewStateContract(kind, "domain-retention-v1", stateKey("create"), owner, specs...)
	if err != nil {
		t.Fatal(err)
	}
	actions := make(map[string]*StateAction)
	for _, name := range names {
		actions[name] = contract.Action(stateKey(name))
	}
	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := NewRuntime("state-origin")
	if err != nil {
		t.Fatal(err)
	}
	return stateFixture{contract, actions, catalog, runtime}
}

func (f stateFixture) profile(t testing.TB, name string, ceiling capability.Risk, rights ...capability.ID) config.EffectiveProfile {
	t.Helper()
	profile, err := config.BindEffectiveProfile(config.ProfileID(name), f.catalog, ceiling, rights...)
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func (f stateFixture) compose(t testing.TB, session Session, profile config.EffectiveProfile, native Identity,
	backendID BackendID, withAudit *audit.Recorder, effects *atomic.Int64) (*Dispatcher[stateCommand, string], Session) {
	t.Helper()
	declare := func(key OperationKey, right capability.ID, projection []int) Declaration {
		operation, err := profile.Catalog().NewOperation(capability.RiskRead, right)
		if err != nil {
			t.Fatal(err)
		}
		d := Declaration{Key: key, Operation: operation}
		for _, position := range projection {
			role, operandRight := Source, capability.FilesRead
			if position == 1 {
				role, operandRight = Target, capability.FilesWrite
			}
			requirement, err := profile.Catalog().NewRequirement(operandRight)
			if err != nil {
				t.Fatal(err)
			}
			d.Operands = append(d.Operands, OperandRequirement{Filesystem, role, requirement})
		}
		return d
	}
	origin := declare(f.contract.origin, capability.FilesRead, f.actions["read"].operands)
	origin.Creates = f.contract
	declarations := []Declaration{origin, declare(stateKey("inspect"), capability.FilesRead, nil)}
	for _, data := range []struct {
		name  string
		right capability.ID
	}{
		{"status", capability.SystemRead}, {"wait", capability.ProcessesRead}, {"read", capability.FilesRead},
		{"resume", capability.SearchRun}, {"cancel", capability.ProcessesManage}, {"stop", capability.ProcessesControl},
		{"retry", capability.CommandsRun}, {"deliver", capability.FilesRead},
	} {
		route := f.actions[data.name]
		decl := declare(route.key, data.right, route.operands)
		decl.Uses = route
		declarations = append(declarations, decl)
	}
	auditing, err := BindAuditing(withAudit, nil, declarations)
	if err != nil {
		t.Fatal(err)
	}
	routes := Routes[stateCommand]{
		Audit: auditing, Declarations: declarations,
		Key:     func(c stateCommand) OperationKey { return c.key },
		Resolve: func(_ context.Context, c stateCommand) ([]Resource, error) { return c.resources, nil },
		ResolveState: func(_ context.Context, c stateCommand, _ StateScope) ([]Resource, error) {
			return c.resources, c.resolveErr
		},
	}
	backend := stateBackend(func(ctx context.Context, call Invocation[stateCommand]) (Completion[string], error) {
		command := call.Command()
		if command.beforeEffect != nil {
			return Completion[string]{}, command.beforeEffect
		}
		if err := call.AdmitEffect(ctx); err != nil {
			return Completion[string]{}, err
		}
		if effects != nil {
			effects.Add(1)
		}
		if command.run != nil {
			if err := command.run(ctx); err != nil {
				return Completion[string]{}, err
			}
		}
		return Complete(call.Binding(), "protected fixture result"), nil
	})
	policy, err := NewPolicyBinding(session.runtime, profile)
	if err != nil {
		t.Fatal(err)
	}
	session, err = session.WithPolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	dispatcher, err := NewDispatcher(policy, backendID, routes, Registration[stateCommand, string]{
		ID: backendID, Identity: native, Backend: backend, Operations: routes.OperationKeys(),
		Representation: "synthetic-state",
	})
	if err != nil {
		t.Fatal(err)
	}
	return dispatcher, session
}

func stateSession(t testing.TB, runtime *Runtime, id PrincipalID, groups ...GroupID) Session {
	t.Helper()
	s, err := newSession(runtime, id, InheritedSTDIO, groups)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func stateRequest(t testing.TB, d *Dispatcher[stateCommand, string], s Session, key OperationKey) Request {
	t.Helper()
	request, _ := stateRequestView(t, d, s, key)
	return request
}

func stateRequestView(t testing.TB, d *Dispatcher[stateCommand, string], s Session, key OperationKey) (Request, CatalogContext) {
	t.Helper()
	request, err := s.Request(MCP20251125, 4096)
	if err != nil {
		t.Fatal(err)
	}
	view, err := d.CatalogContext(request)
	if err != nil {
		t.Fatal(err)
	}
	// Unnamed routes still use the same centralized declaration and support
	// gate. For eligible tool routes, exercise the real catalog invocation.
	if !view.Eligible(key) {
		return request, view
	}
	invocation, err := view.BindInvocation("", []OperationKey{key})
	if err != nil {
		t.Fatal(err)
	}
	return invocation.Request(), view
}

func createState(t testing.TB, d *Dispatcher[stateCommand, string], s Session, operands []Resource) (*RetainedState, Request) {
	t.Helper()
	key := stateKey("create")
	request := stateRequest(t, d, s, key)
	_, state, err := d.DispatchRetaining(t.Context(), request, stateCommand{key: key, resources: operands}, nil,
		func(string) StateSubject {
			return StateSubject{ID: "fixture-subject", ExecutionDeadline: time.Unix(100, 0)}
		})
	if err != nil || state == nil {
		t.Fatalf("retaining dispatch = %v, %v", state, err)
	}
	return state, request
}

type stateObject struct {
	mu      sync.Mutex
	state   *RetainedState
	subject string
	native  string
	active  bool
	expires time.Time
	now     time.Time
	lookups atomic.Int64
}

func (o *stateObject) lookup(reference string, command stateCommand) func(context.Context, string) (StateLease[stateCommand], bool) {
	return func(_ context.Context, ref string) (StateLease[stateCommand], bool) {
		o.lookups.Add(1)
		o.mu.Lock()
		if ref != reference || o.state == nil {
			o.mu.Unlock()
			return StateLease[stateCommand]{}, false
		}
		return StateLease[stateCommand]{
			State: o.state, Command: command, Unlock: o.mu.Unlock,
			Validate: func(_ context.Context, scope StateScope) error {
				if scope.Subject() != o.subject || o.native != "object-start" ||
					(!o.active && !o.now.Before(o.expires)) {
					return errors.New("private subject proof, path, progress and hash")
				}
				return nil
			},
		}, true
	}
}

func stateOperands(t testing.TB, c capability.Catalog) []Resource {
	t.Helper()
	access, err := c.NewSet(capability.FilesRead, capability.FilesWrite)
	if err != nil {
		t.Fatal(err)
	}
	limits := resource.Limits{File: 10, Write: 10, Scan: 10, Result: 10, Temp: 10}
	operands := []Resource{
		{Kind: Filesystem, Role: Source, ID: "source", Relative: "one", Access: access, Limits: limits},
		{Kind: Filesystem, Role: Target, ID: "target", Relative: "two", Access: access, Limits: limits},
	}
	for i := range operands {
		operands[i], err = BindRetainedResource(operands[i], "trusted-"+operands[i].ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	return operands
}

func TestRetainedConsumerContracts(t *testing.T) {
	for _, spec := range []struct {
		kind      string
		action    string
		owner     StateOwnership
		resources []int
	}{
		{"job", "status", PrincipalOwned, nil},
		{"process", "wait", PrincipalOwned, nil},
		{"cursor", "resume", PrincipalOwned, []int{0}},
		{"cache", "read", PrincipalOwned, []int{0}},
		{"result", "read", PrincipalOwned, []int{0, 1}},
		{"subscription", "deliver", ConnectionOwned, []int{0, 1}},
	} {
		t.Run(spec.kind, func(t *testing.T) {
			f := newStateFixture(t, spec.kind, spec.owner, spec.resources...)
			profile := f.profile(t, "current", capability.RiskHigh, capability.FilesRead, capability.FilesWrite,
				capability.SearchRun, capability.SystemRead, capability.ProcessesRead)
			d, assigned := f.compose(t, stateSession(t, f.runtime, "alice", "origin"), profile, simulatedStateIdentity, UserWorker, nil, nil)
			var operands []Resource
			for _, i := range spec.resources {
				operands = append(operands, stateOperands(t, f.catalog)[i])
			}
			state, original := createState(t, d, assigned, operands)
			if state.scope.profile.ID() != "current" || state.scope.original.Request != original.Correlation() ||
				state.scope.route != d.binding.id || state.scope.Lifetime() != "domain-retention-v1" ||
				state.scope.OriginatingResultBytes() != 4096 || state.scope.ExecutionDeadline() != time.Unix(100, 0) ||
				!slices.Equal(state.scope.caller.Groups(), []GroupID{"origin"}) {
				t.Fatal("missing originating evidence")
			}
			key, operation := state.scope.OriginatingOperation()
			if key != f.contract.origin || !profile.Policy().Allows(operation) {
				t.Fatal("originating operation was not preserved")
			}
			if len(operands) > 0 {
				copyOfScope := state.scope.Resources()
				if copyOfScope[0].ScopeID() != "trusted-"+operands[0].ID || copyOfScope[0].Proof != nil {
					t.Fatal("retained scope did not preserve its identity independently of the live proof")
				}
				copyOfScope[0].Relative = "forged"
				if state.scope.Resources()[0].Relative == "forged" {
					t.Fatal("mutable originating operand")
				}
			}
			reference := f.contract.NewReference()
			object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start", now: time.Unix(200, 0)}
			key = stateKey(spec.action)
			current := stateRequest(t, d, assigned, key)
			if current.Correlation() == original.Correlation() {
				t.Fatal("correlation reused")
			}
			command := stateCommand{key: key, resources: operands}
			releases := 0
			release := func(value string) error {
				if value != "protected fixture result" {
					t.Fatalf("unexpected result %q", value)
				}
				releases++
				return nil
			}
			if err := d.DispatchRetained(t.Context(), current, command, reference, object.lookup(reference, command), release); err != nil {
				t.Fatal(err)
			}
			if releases != 1 {
				t.Fatal("expected one bounded release")
			}
			if _, err := d.Dispatch(t.Context(), current, command, nil); !errors.Is(err, ErrDenied) {
				t.Fatalf("later action bypassed state admission: %v", err)
			}
			// Same-host reconnect preserves only principal-owned state.
			assigned.CloseConnection()
			d, assigned = f.compose(t, stateSession(t, f.runtime, "alice", "new"), profile, simulatedStateIdentity, UserWorker, nil, nil)
			assigned, publishErr := assigned.PublishAuthority()
			if publishErr != nil {
				t.Fatal(publishErr)
			}
			err := d.DispatchRetained(t.Context(), stateRequest(t, d, assigned, key), command, reference, object.lookup(reference, command), release)
			if spec.owner == PrincipalOwned && err != nil || spec.owner == ConnectionOwned && !errors.Is(err, ErrStateNotFound) {
				t.Fatalf("wrong reconnect result for ownership %v: %v", spec.owner, err)
			}
			if spec.owner == PrincipalOwned {
				object.active, object.expires = false, time.Unix(250, 0)
				if err := d.DispatchRetained(t.Context(), stateRequest(t, d, assigned, key), command, reference, object.lookup(reference, command), release); err != nil {
					t.Fatalf("terminal retention ended at execution deadline: %v", err)
				}
				object.now = object.expires
				if err := d.DispatchRetained(t.Context(), stateRequest(t, d, assigned, key), command, reference, object.lookup(reference, command), release); !errors.Is(err, ErrStateNotFound) {
					t.Fatalf("expired state returned %v", err)
				}
			}
		})
	}
}

func TestRetainedCurrentAuthorizationAndOpaqueFailure(t *testing.T) {
	testRetainedCurrentAuthorizationAndOpaqueFailure(t, "")
}

func TestRetainedAnnotationIndependentAuthorization(t *testing.T) {
	testRetainedCurrentAuthorizationAndOpaqueFailure(t, syntheticDiscoveryMetadata)
}

func testRetainedCurrentAuthorizationAndOpaqueFailure(t *testing.T, previousDiscovery string) {
	t.Helper()
	f := newStateFixture(t, "result", PrincipalOwned, 0, 1)
	origin := f.profile(t, "original", capability.RiskHigh, capability.FilesRead, capability.FilesWrite)
	d, assigned := f.compose(t, stateSession(t, f.runtime, "alice", "unused", "first"), origin, simulatedStateIdentity, ServiceAccount, nil, nil)
	_, previous := stateRequestView(t, d, assigned, stateKey("read"))
	if !previous.Eligible(stateKey("read")) {
		t.Fatal("initial catalog cannot admit the retained read")
	}
	operands := stateOperands(t, f.catalog)
	state, _ := createState(t, d, assigned, operands)
	reference := f.contract.NewReference()
	object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	// This cache belongs to the synthetic consumer. Only the server-issued
	// attestation participates in retained authorization.
	cachedDiscovery := map[string]string{reference: previousDiscovery}
	ctx := contextWithDiscoveryMetadata(t.Context(), cachedDiscovery[reference])
	runtime := f.runtime
	for _, tc := range []struct {
		name   string
		groups []GroupID
		rights []capability.ID
		action string
		want   error
	}{
		{"added group and grant", []GroupID{"unused", "first", "added"}, []capability.ID{capability.FilesRead, capability.FilesWrite, capability.SystemRead}, "read", nil},
		{"alternate grant source after removal", []GroupID{"added"}, []capability.ID{capability.FilesRead, capability.FilesWrite}, "read", nil},
		{"restrictive group removes read", []GroupID{"restrictive"}, []capability.ID{capability.ProcessesManage}, "read", ErrStateAccessDenied},
		{"cancel despite read revocation", []GroupID{"restrictive"}, []capability.ID{capability.ProcessesManage}, "cancel", nil},
		{"cannot stop with cancel right", []GroupID{"restrictive"}, []capability.ID{capability.ProcessesManage}, "stop", ErrStateAccessDenied},
		{"restored read", []GroupID{"restored"}, []capability.ID{capability.FilesRead, capability.FilesWrite}, "read", nil},
		{"wait is independent", nil, []capability.ID{capability.ProcessesRead}, "wait", nil},
		{"retry is independent", nil, []capability.ID{capability.FilesRead, capability.FilesWrite, capability.CommandsRun}, "retry", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			runtime, err = runtime.ReplacePolicyGeneration()
			if err != nil {
				t.Fatal(err)
			}
			var effects atomic.Int64
			d, s := f.compose(t, stateSession(t, runtime, "alice", tc.groups...), f.profile(t, "newprofile", capability.RiskHigh, tc.rights...),
				simulatedStateIdentity, ServiceAccount, nil, &effects)
			command := stateCommand{key: stateKey(tc.action)}
			if tc.action == "read" || tc.action == "retry" {
				command.resources = operands
			}
			lookups := object.lookups.Load()
			released := false
			request, view := stateRequestView(t, d, s, command.key)
			if view.Eligible(command.key) != (tc.want == nil) {
				t.Fatalf("current catalog has wrong eligibility for %s", tc.action)
			}
			err = d.DispatchRetained(ctx, request, command, reference, object.lookup(reference, command), func(value string) error {
				if value != "protected fixture result" {
					t.Fatalf("retained action released unexpected data: %q", value)
				}
				released = true
				return nil
			})
			if !errors.Is(err, tc.want) || (tc.want == nil) != released || (tc.want == nil) != (effects.Load() == 1) {
				t.Fatalf("use = %v, released=%v, effects=%d", err, released, effects.Load())
			}
			if tc.want != nil && object.lookups.Load() != lookups {
				t.Fatal("denied action performed protected lookup")
			}
			if !previous.Eligible(stateKey("read")) {
				t.Fatal("a later policy mutated the previously observed catalog")
			}
		})
	}
	read := stateCommand{key: stateKey("read"), resources: operands}
	request := stateRequest(t, d, assigned, read.key)
	if err := d.DispatchRetained(ctx, request, read, reference, object.lookup(reference, read), rejectRelease(t)); !errors.Is(err, ErrStateAccessDenied) {
		t.Fatalf("old policy request = %v", err)
	}
	current := f.profile(t, "current", capability.RiskHigh, capability.FilesRead, capability.FilesWrite)
	d, assigned = f.compose(t, stateSession(t, runtime, "alice"), current, simulatedStateIdentity, ServiceAccount, nil, nil)
	assigned, err := assigned.PublishAuthority()
	if err != nil {
		t.Fatal(err)
	}
	request = stateRequest(t, d, assigned, read.key)
	for _, tc := range []struct {
		name, ref string
		command   stateCommand
		want      error
	}{
		{"malformed", "result_bad", read, ErrInvalidStateReference},
		{"unknown", f.contract.NewReference(), read, ErrStateNotFound},
		{"role substitution", reference, stateCommand{key: read.key, resources: []Resource{operands[1], operands[0]}}, ErrStateNotFound},
		{"scope expansion", reference, stateCommand{key: read.key, resources: replacedOperand(operands, func(r *Resource) { r.Relative = "new" })}, ErrStateNotFound},
		{"borrowed resource authority", reference, stateCommand{key: read.key, resources: replacedOperand(operands, func(r *Resource) {
			r.Proof = retainedResourceProof{scopeID: "different"}
		})}, ErrStateNotFound},
		{"operand grant denied", reference, stateCommand{key: read.key, resources: replacedOperand(operands, func(r *Resource) { r.Access = capability.Set{} })}, ErrStateNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := d.DispatchRetained(ctx, request, read, tc.ref, object.lookup(reference, tc.command), rejectRelease(t)); err != tc.want {
				t.Fatalf("inconsistent denial: %v", err)
			}
		})
	}
	for _, tc := range []struct {
		name    string
		session Session
		backend BackendID
		native  Identity
	}{
		{"foreign principal", stateSession(t, runtime, "bob"), ServiceAccount, simulatedStateIdentity},
		{"different backend", stateSession(t, runtime, "alice"), UserWorker, simulatedStateIdentity},
		{"recycled worker", stateSession(t, runtime, "alice"), ServiceAccount, Identity{simulatedStateIdentity.Account, "new-worker"}},
		{"same generation label different host", stateSession(t, f.runtime, "alice"), ServiceAccount, simulatedStateIdentity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.session
			if tc.name == "same generation label different host" {
				host, err := NewRuntime(f.runtime.generation)
				if err != nil {
					t.Fatal(err)
				}
				s = stateSession(t, host, "alice")
			}
			d, s := f.compose(t, s, current, tc.native, tc.backend, nil, nil)
			if err := d.DispatchRetained(ctx, stateRequest(t, d, s, read.key), read, reference, object.lookup(reference, read), rejectRelease(t)); err != ErrStateNotFound {
				t.Fatalf("incompatible state = %v", err)
			}
		})
	}
	object.native = "reused-pid-or-replaced-cwd"
	if err := d.DispatchRetained(ctx, request, read, reference, object.lookup(reference, read), rejectRelease(t)); err != ErrStateNotFound {
		t.Fatalf("replaced object = %v", err)
	}
	object.state = &RetainedState{}
	if err := d.DispatchRetained(ctx, request, read, reference, object.lookup(reference, read), rejectRelease(t)); err != ErrStateNotFound {
		t.Fatalf("forged binding = %v", err)
	}
	if _, got, err := d.DispatchRetaining(t.Context(), Request{}, stateCommand{key: stateKey("create")}, nil,
		func(string) StateSubject { return StateSubject{ID: "fake"} }); err == nil || got != nil {
		t.Fatal("untrusted invocation created a state binding")
	}
}

func replacedOperand(original []Resource, change func(*Resource)) []Resource {
	copyOf := slices.Clone(original)
	change(&copyOf[0])
	return copyOf
}

func rejectRelease(t *testing.T) func(string) error {
	t.Helper()
	return func(string) error {
		t.Error("denied action released protected data")
		return nil
	}
}

func TestRetainedPolicyPublicationCancellationAndAudit(t *testing.T) {
	f := newStateFixture(t, "event", PrincipalOwned)
	profile := f.profile(t, "reader", capability.RiskRead, capability.FilesRead)
	sink := new(auditProbeSink)
	recorder, err := audit.NewRecorder(audit.Limits{
		EventBytes: 4096, QueueEvents: 64, QueueBytes: 64 << 10, BatchEvents: 8, BatchBytes: 32 << 10,
		FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
	}, "retained-fixture", [32]byte{24}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	d, s := f.compose(t, stateSession(t, f.runtime, "alice"), profile, simulatedStateIdentity, UserWorker, recorder, nil)
	state, origin := createState(t, d, s, nil)
	ref := f.contract.NewReference()
	object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	command := stateCommand{key: stateKey("deliver")}
	request := stateRequest(t, d, s, command.key)
	if err := d.DispatchRetained(t.Context(), request, command, ref, object.lookup(ref, command), func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	command.run = func(context.Context) error { cancel(); return nil }
	interrupted := stateRequest(t, d, s, command.key)
	assertRetainedOutcome(t, d.DispatchRetained(ctx, interrupted, command, ref, object.lookup(ref, command), rejectRelease(t)),
		RetainedActionCompleted, context.Canceled)
	command.run = nil
	inLookup, proceed, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	delayed := func(ctx context.Context, ref string) (StateLease[stateCommand], bool) {
		close(inLookup)
		<-proceed
		return object.lookup(ref, command)(ctx, ref)
	}
	pending := stateRequest(t, d, s, command.key)
	go func() {
		done <- d.DispatchRetained(t.Context(), pending, command, ref, delayed, func(string) error { return nil })
	}()
	<-inLookup
	published := make(chan error, 1)
	go func() { _, err := f.runtime.ReplacePolicyGeneration(); published <- err }()
	waitForAuthorityWriter(t, &f.runtime.lease.gate)
	queued := stateRequest(t, d, s, command.key)
	if err := d.DispatchRetained(t.Context(), queued, command, ref, object.lookup(ref, command), rejectRelease(t)); err != ErrStateAccessDenied {
		t.Fatalf("queued request executed during publication: %v", err)
	}
	close(proceed)
	if err := awaitRetainedTest(t, done); err != nil {
		t.Fatalf("earlier admitted presentation = %v", err)
	}
	if err := awaitRetainedTest(t, published); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	var phases []audit.Phase
	var releaseCancelled, actionCompleted bool
	for _, data := range sink.records {
		var event struct {
			Current  audit.Reference  `json:"correlation"`
			Original *audit.Reference `json:"original"`
			Phase    audit.Phase      `json:"phase"`
			Reason   audit.Reason     `json:"reason"`
		}
		if err := json.Unmarshal(data, &event); err != nil {
			t.Fatal(err)
		}
		if event.Current.Request == request.Correlation() {
			if event.Original == nil || event.Original.Request != origin.Correlation() || event.Original.Runtime != f.runtime.generation {
				t.Fatalf("lost originating correlation: %s", data)
			}
			phases = append(phases, event.Phase)
		}
		if event.Current.Request == interrupted.Correlation() {
			releaseCancelled = releaseCancelled || event.Phase == audit.Release && event.Reason == audit.Cancelled
			actionCompleted = actionCompleted || event.Phase == audit.Outcome && event.Reason == audit.Completed
		}
	}
	if !releaseCancelled || !actionCompleted {
		t.Fatal("audit lost the distinction between completed action and cancelled release")
	}
	if !slices.Equal(phases, []audit.Phase{audit.Decision, audit.Intent, audit.Release, audit.Outcome}) {
		t.Fatalf("incorrect event phases: %v", phases)
	}
}

func TestRetainedLookupAndLifecycleRaces(t *testing.T) {
	for _, change := range []string{"disconnect", "host ends", "expiry", "delete", "replace"} {
		t.Run(change, func(t *testing.T) {
			f := newStateFixture(t, "cursor", ConnectionOwned)
			profile := f.profile(t, "reader", capability.RiskRead, capability.FilesRead)
			var effects atomic.Int64
			d, session := f.compose(t, stateSession(t, f.runtime, "alice"), profile, simulatedStateIdentity, CurrentProcess, nil, &effects)
			state, _ := createState(t, d, session, nil)
			ref := f.contract.NewReference()
			object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start", now: time.Unix(200, 0)}
			command := stateCommand{key: stateKey("read")}
			enter, proceed, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
			lookup := func(ctx context.Context, ref string) (StateLease[stateCommand], bool) {
				close(enter)
				<-proceed
				return object.lookup(ref, command)(ctx, ref)
			}
			request := stateRequest(t, d, session, command.key)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go func() { done <- d.DispatchRetained(ctx, request, command, ref, lookup, rejectRelease(t)) }()
			<-enter
			closed := make(chan error, 1)
			switch change {
			case "disconnect":
				go func() { session.CloseConnection(); closed <- nil }()
				waitForAuthorityWriter(t, &session.connection.gate)
				cancel()
			case "host ends":
				go func() { f.runtime.EndRetainedAdmission(); closed <- nil }()
				waitForAuthorityWriter(t, &f.runtime.host.gate)
				cancel()
			case "expiry":
				object.active, object.expires = false, object.now
			case "delete":
				object.state = nil
			case "replace":
				object.subject = "replacement"
			}
			close(proceed)
			if err := awaitRetainedTest(t, done); err != ErrStateNotFound || effects.Load() != 1 {
				t.Fatalf("race crossed use boundary: %v, effects: %d", err, effects.Load())
			}
			if change == "disconnect" || change == "host ends" {
				if err := awaitRetainedTest(t, closed); err != nil {
					t.Fatal(err)
				}
				if err := d.DispatchRetained(t.Context(), request, command, ref, object.lookup(ref, command), rejectRelease(t)); err != ErrStateAccessDenied {
					t.Fatalf("closed authority accepted a new request: %v", err)
				}
			}
		})
	}
}

func TestRetainedCacheKeyAndCurrentRisk(t *testing.T) {
	f := newStateFixture(t, "cache", PrincipalOwned)
	initial := f.profile(t, "initial", capability.RiskHigh, capability.FilesRead, capability.ProcessesControl)
	d, s := f.compose(t, stateSession(t, f.runtime, "alice"), initial, simulatedStateIdentity, ServiceAccount, nil, nil)
	state, _ := createState(t, d, s, nil)
	ref := f.contract.NewReference()
	object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	next, err := f.runtime.ReplacePolicyGeneration()
	if err != nil {
		t.Fatal(err)
	}
	current := f.profile(t, "current", capability.RiskRead, capability.FilesRead, capability.ProcessesControl, capability.SystemRead)
	d, s = f.compose(t, stateSession(t, next, "alice", "added"), current, simulatedStateIdentity, ServiceAccount, nil, nil)
	command := stateCommand{key: stateKey("stop")}
	request := stateRequest(t, d, s, command.key)
	key, err := f.contract.LookupKey(request, state.scope.Subject())
	if err != nil || key != state.PrivateKey() {
		t.Fatalf("compatible owner lost its private cache identity: %v", err)
	}
	if err := d.DispatchRetained(t.Context(), request, command, ref, object.lookup(ref, command), rejectRelease(t)); err != ErrStateAccessDenied ||
		object.lookups.Load() != 0 {
		t.Fatalf("private key bypassed current risk gate: %v", err)
	}
	foreignDispatcher, foreign := f.compose(t, stateSession(t, next, "bob"), current, simulatedStateIdentity, ServiceAccount, nil, nil)
	foreignKey, err := f.contract.LookupKey(stateRequest(t, foreignDispatcher, foreign, stateKey("read")), state.scope.Subject())
	if err != nil || foreignKey == key {
		t.Fatalf("foreign private key was interchangeable: %v", err)
	}
	command.key = stateKey("read")
	request = stateRequest(t, d, s, command.key)
	object.native = "stale-cache-evidence"
	if err := d.DispatchRetained(t.Context(), request, command, ref, object.lookup(ref, command), rejectRelease(t)); err != ErrStateNotFound {
		t.Fatalf("cache hit substituted for current proof: %v", err)
	}
	object.native = "object-start"
	if err := d.DispatchRetained(t.Context(), request, command, ref, object.lookup(ref, command), func(string) error { return nil }); err != nil {
		t.Fatalf("recomputed cache entry denied: %v", err)
	}
	incompatible := newStateFixture(t, "cache", PrincipalOwned)
	replacement, replaced := incompatible.compose(t, stateSession(t, next, "alice", "added"), current, simulatedStateIdentity, ServiceAccount, nil, nil)
	if err := replacement.DispatchRetained(t.Context(), stateRequest(t, replacement, replaced, command.key), command, ref,
		object.lookup(ref, command), rejectRelease(t)); err != ErrStateNotFound {
		t.Fatalf("incompatible operation contract reused earlier state: %v", err)
	}
}

func TestRetainedConnectionRefreshAndRevisionCompatibility(t *testing.T) {
	f := newStateFixture(t, "cursor", ConnectionOwned)
	profile := f.profile(t, "initial", capability.RiskRead, capability.FilesRead, capability.SearchRun)
	first, old := f.compose(t, stateSession(t, f.runtime, "alice", "original"), profile, simulatedStateIdentity, ServiceAccount, nil, nil)
	state, _ := createState(t, first, old, nil)
	next, err := f.runtime.ReplacePolicyGeneration()
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []*Runtime{nil, f.runtime} {
		if _, err := invalid.ReplacePolicyGeneration(); err != ErrMismatch {
			t.Fatalf("invalid authority published a generation: %v", err)
		}
	}
	if _, err := old.RefreshConnection(stateSession(t, next, "bob")); err != ErrMismatch {
		t.Fatal("a foreign principal entered the original connection lease")
	}
	current, fresh := f.compose(t, stateSession(t, next, "alice", "refreshed"), profile, simulatedStateIdentity, ServiceAccount, nil, nil)
	session, err := old.RefreshConnection(fresh)
	if err != nil || !slices.Equal(session.caller.Groups(), []GroupID{"refreshed"}) {
		t.Fatalf("trusted same-connection refresh = %v", err)
	}
	ref := f.contract.NewReference()
	object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	request, err := session.Request(MCP20260728, 2048)
	if err != nil {
		t.Fatal(err)
	}
	key, err := f.contract.LookupKey(request, "fixture-subject")
	if err != nil || key != state.PrivateKey() {
		t.Fatal("same-connection private scope did not survive the refresh")
	}
	if _, err := f.contract.LookupKey(Request{}, "fixture-subject"); err != ErrStateAccessDenied {
		t.Fatal("untrusted identity created a private lookup key")
	}
	command := stateCommand{key: stateKey("read")}
	if err := current.DispatchRetained(t.Context(), request, command, ref, object.lookup(ref, command), rejectRelease(t)); err != ErrStateNotFound {
		t.Fatalf("undeclared revision compatibility = %v", err)
	}
	command.key = stateKey("resume")
	if err := current.DispatchRetained(t.Context(), request, command, ref, object.lookup(ref, command), func(string) error { return nil }); err != nil {
		t.Fatalf("declared revision compatibility = %v", err)
	}
	old.CloseConnection()
	if _, err := old.RefreshConnection(stateSession(t, next, "alice")); err != ErrMismatch {
		t.Fatal("ended connection lease was reactivated")
	}
}

func TestRetainedContractRejectsInvalidDeclarations(t *testing.T) {
	valid := StateActionSpec{Key: stateKey("read")}
	for _, test := range []struct {
		kind  string
		specs []StateActionSpec
	}{
		{"", []StateActionSpec{valid}},
		{"non-opaque", []StateActionSpec{valid}},
		{"cursor", []StateActionSpec{valid, valid}},
		{"cursor", []StateActionSpec{{Key: stateKey("create")}}},
		{"cursor", []StateActionSpec{{Key: OperationKey{}}}},
		{"cursor", []StateActionSpec{{Key: valid.Key, Operands: []int{1, 0}}}},
		{"cursor", []StateActionSpec{{Key: valid.Key, Revisions: []Protocol{"unknown"}}}},
	} {
		if contract, err := NewStateContract(test.kind, "bounded", stateKey("create"), PrincipalOwned, test.specs...); contract != nil || err != ErrMismatch {
			t.Fatalf("invalid declaration was accepted: %+v, %v", test, err)
		}
	}
	if (*StateContract)(nil).Action(valid.Key) != nil {
		t.Fatal("missing contract yielded a later action")
	}

	f := newStateFixture(t, "cursor", PrincipalOwned)
	operation, err := f.catalog.NewOperation(capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindDeclarations(f.catalog, Declaration{Key: stateKey("inspect"), Operation: operation, Creates: f.contract}); err != ErrMismatch {
		t.Fatal("an unrelated route was allowed to create retained state")
	}
	profile := f.profile(t, "reader", capability.RiskRead, capability.FilesRead)
	policy, err := NewPolicyBinding(f.runtime, profile)
	if err != nil {
		t.Fatal(err)
	}
	routes := fixtureRoutes(Declaration{Key: valid.Key, Operation: operation, Uses: f.actions["read"]})
	if _, err := newAuthorizer(policy, routes); err != ErrMismatch {
		t.Fatal("a retained route without a scoped resolver was accepted")
	}
}

type fixtureNativeProof func() error

func (p fixtureNativeProof) Revalidate() error { return p() }

func TestRetainedNativeRootReplacement(t *testing.T) {
	f := newStateFixture(t, "result", PrincipalOwned, 0, 1)
	profile := f.profile(t, "reader", capability.RiskMutation, capability.FilesRead, capability.FilesWrite)
	var effects atomic.Int64
	d, session := f.compose(t, stateSession(t, f.runtime, "alice"), profile, simulatedStateIdentity, CurrentProcess, nil, &effects)
	base := t.TempDir()
	operands := stateOperands(t, f.catalog)
	paths := make([]string, len(operands))
	proofs := make([]Proof, len(operands))
	for index := range operands {
		operand := &operands[index]
		root := filepath.Join(base, operand.ID)
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
		expected, err := security.PathIdentity(root)
		if err != nil {
			t.Fatal(err)
		}
		proofs[index] = fixtureNativeProof(func() error {
			current, err := security.PathIdentity(root)
			if err != nil || !os.SameFile(expected, current) {
				return ErrMismatch
			}
			return nil
		})
		paths[index] = filepath.Join(root, operand.Relative)
		operand.Proof = proofs[index]
		*operand, err = BindRetainedResource(*operand, "trusted-"+operand.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	const payload = "fixture"
	if err := os.WriteFile(paths[0], []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	state, _ := createState(t, d, session, operands)
	ref := f.contract.NewReference()
	object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	command := stateCommand{key: stateKey("read"), resources: operands, run: func(context.Context) error {
		value, err := os.ReadFile(paths[0])
		if err != nil {
			return err
		}
		return os.WriteFile(paths[1], value, 0o600)
	}}
	lookup := func(ctx context.Context, ref string) (StateLease[stateCommand], bool) {
		lease, found := object.lookup(ref, command)(ctx, ref)
		if found {
			check := lease.Validate
			lease.Validate = func(ctx context.Context, scope StateScope) error {
				if err := check(ctx, scope); err != nil {
					return err
				}
				for _, proof := range proofs {
					if err := proof.Revalidate(); err != nil {
						return err
					}
				}
				return nil
			}
		}
		return lease, found
	}
	apply := func(release func(string) error) error {
		return d.DispatchRetained(t.Context(), stateRequest(t, d, session, command.key), command, ref, lookup, release)
	}
	checkAllowed := func(t *testing.T) {
		t.Helper()
		var released bool
		if err := apply(func(result string) error {
			released = result == "protected fixture result"
			return nil
		}); err != nil || !released {
			t.Fatalf("valid retained native scope was denied: %v", err)
		}
		if value, err := os.ReadFile(paths[1]); err != nil || string(value) != payload {
			t.Fatalf("valid retained scope reached the wrong file: %v", err)
		}
	}
	t.Run("admitted-roots", checkAllowed)
	for index, path := range paths {
		operand := operands[index]
		t.Run(string(operand.Role)+"-root-replaced", func(t *testing.T) {
			root := filepath.Dir(path)
			if filepath.Base(root) != operand.ID {
				t.Fatal("physical replacement must retain the logical operand ID")
			}
			held := root + "-held"
			if err := os.Rename(root, held); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Remove(root); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(held, root); err != nil {
					t.Fatal(err)
				}
			})
			if err := operand.Proof.Revalidate(); err != ErrMismatch {
				t.Fatalf("replacement kept the original native identity proof: %v", err)
			}
			before := effects.Load()
			if err := apply(rejectRelease(t)); err != ErrStateNotFound || effects.Load() != before {
				t.Fatalf("retained action used a replaced physical root: %v", err)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("retained denial changed the replacement root: %v", err)
			}
		})
	}
	t.Run("restored-roots", checkAllowed)
}

func TestRetainedNativeProofAndSubstitutionBoundaries(t *testing.T) {
	f := newStateFixture(t, "result", PrincipalOwned, 0)
	profile := f.profile(t, "reader", capability.RiskRead, capability.FilesRead)
	var effects atomic.Int64
	d, s := f.compose(t, stateSession(t, f.runtime, "alice"), profile, simulatedStateIdentity, CurrentProcess, nil, &effects)
	operand := stateOperands(t, f.catalog)[0]
	if err := operand.Proof.Revalidate(); err != nil {
		t.Fatal(err)
	}
	if _, err := BindRetainedResource(operand, "borrowed"); err != ErrMismatch {
		t.Fatal("an admitted resource scope was retargeted")
	}
	if _, err := BindRetainedResource(Resource{Kind: WorkingDirectory}, "cwd"); err != ErrMismatch {
		t.Fatal("missing native CWD proof was concealed")
	}
	proofFailure := errors.New("private path to moved native object")
	bound, err := BindRetainedResource(Resource{Kind: WorkingDirectory, Proof: fixtureNativeProof(func() error {
		return proofFailure
	})}, "cwd")
	if err != nil || bound.Proof.Revalidate() != proofFailure {
		t.Fatal("retained operand suppressed its native CWD proof")
	}
	origin := stateKey("create")
	originRequest := stateRequest(t, d, s, origin)
	originCommand := stateCommand{key: origin, resources: []Resource{operand}}
	subject := func(string) StateSubject { return StateSubject{ID: "fixture-subject"} }
	if value, err := d.Dispatch(t.Context(), originRequest, originCommand, nil); err != ErrDenied || value != "" {
		t.Fatal("retained creation ran through stateless dispatch")
	}
	ordinaryKey := stateKey("inspect")
	if _, state, err := d.DispatchRetaining(t.Context(), stateRequest(t, d, s, ordinaryKey), stateCommand{key: ordinaryKey}, nil, subject); err != ErrMismatch || state != nil {
		t.Fatal("an ordinary dispatch could mint a retained binding")
	}
	unscoped := operand
	unscoped.Proof = nil
	if _, state, err := d.DispatchRetaining(t.Context(), originRequest, stateCommand{key: origin, resources: []Resource{unscoped}}, nil, subject); err != ErrMismatch || state != nil || effects.Load() != 0 {
		t.Fatal("unproved creation produced effects or a retained binding")
	}
	if value, state, err := d.DispatchRetaining(t.Context(), originRequest, originCommand, nil, func(string) StateSubject { return StateSubject{} }); err != ErrMismatch || state != nil || value != "" {
		t.Fatal("invalid completion subject escaped")
	}
	state, _ := createState(t, d, s, []Resource{operand})
	ref := f.contract.NewReference()
	o := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	read := stateCommand{key: stateKey("read"), resources: []Resource{operand}}
	request := stateRequest(t, d, s, read.key)
	for _, attempt := range []stateCommand{
		{key: stateKey("status"), resources: read.resources},
		{key: read.key, resolveErr: proofFailure},
		{key: read.key, resources: []Resource{unscoped}},
	} {
		before := effects.Load()
		if err := d.DispatchRetained(t.Context(), request, read, ref, o.lookup(ref, attempt), rejectRelease(t)); err != ErrStateNotFound || effects.Load() != before {
			t.Fatal("substituted current command, resolver or proof reached an effect")
		}
	}
	if err := d.DispatchRetained(t.Context(), request, read, "result_"+strings.Repeat("!", 26), o.lookup(ref, read), rejectRelease(t)); err != ErrInvalidStateReference {
		t.Fatalf("invalid token alphabet = %v", err)
	}
	assertRetainedOutcome(t, d.DispatchRetained(t.Context(), request, read, ref, o.lookup(ref, read),
		func(string) error { return proofFailure }), RetainedActionCompleted, nil)
}

func assertRetainedOutcome(t *testing.T, err error, want RetainedActionOutcome, cause error) {
	t.Helper()
	var action *RetainedActionError
	if !errors.As(err, &action) || action.Outcome() != want || action.Unwrap() != cause ||
		strings.Contains(err.Error(), "private") || errors.Is(err, ErrStateNotFound) {
		t.Fatalf("admitted outcome = %v, want %v with cause %v", err, want, cause)
	}
}

func awaitRetainedTest(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("retained callback or publication did not finish")
		return nil
	}
}

// While the calling test holds an admitted read lease, a waiting writer
// prevents a second reader from entering.
func waitForAuthorityWriter(t *testing.T, gate *sync.RWMutex) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for gate.TryRLock() {
		gate.RUnlock()
		if time.Now().After(deadline) {
			t.Fatal("authority writer did not reach the gate")
		}
		goruntime.Gosched()
	}
}

func TestRetainedSameGenerationRevocationAndRestoration(t *testing.T) {
	f := newStateFixture(t, "job", PrincipalOwned)
	full := f.profile(t, "operator", capability.RiskRead, capability.FilesRead, capability.SystemRead)
	narrow := f.profile(t, "observer", capability.RiskRead, capability.SystemRead)
	var effects atomic.Int64
	d, first := f.compose(t, stateSession(t, f.runtime, "alice", "readers"), full, simulatedStateIdentity, ServiceAccount, nil, &effects)
	peerD, peer := f.compose(t, stateSession(t, f.runtime, "alice", "readers"), full, simulatedStateIdentity, ServiceAccount, nil, &effects)
	otherD, other := f.compose(t, stateSession(t, f.runtime, "bob"), full, simulatedStateIdentity, ServiceAccount, nil, nil)
	state, _ := createState(t, d, first, nil)
	otherState, _ := createState(t, otherD, other, nil)
	ref := f.contract.NewReference()
	obj := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	otherObj := &stateObject{state: otherState, active: true, subject: "fixture-subject", native: "object-start"}
	deliver := stateCommand{key: stateKey("deliver")}
	release := func(string) error { return nil }
	oldRequest := stateRequest(t, d, first, deliver.key)
	peerRequest := stateRequest(t, peerD, peer, deliver.key)
	entered, proceed := make(chan struct{}), make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- d.DispatchRetained(t.Context(), oldRequest, deliver, ref, obj.lookup(ref, deliver), func(string) error {
			close(entered)
			<-proceed
			return nil
		})
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("release did not reach the authority boundary")
	}
	narrowD, authenticated := f.compose(t, stateSession(t, f.runtime, "alice"), narrow, simulatedStateIdentity, ServiceAccount, nil, &effects)
	type changedSession struct {
		session Session
		err     error
	}
	publication := make(chan changedSession, 1)
	go func() {
		s, err := first.RefreshConnection(authenticated)
		publication <- changedSession{s, err}
	}()
	waitForAuthorityWriter(t, &first.revision.authority.gate)
	before := effects.Load()
	lookups := obj.lookups.Load()
	if err := peerD.DispatchRetained(t.Context(), peerRequest, deliver, ref, obj.lookup(ref, deliver), rejectRelease(t)); err != ErrStateAccessDenied ||
		effects.Load() != before || obj.lookups.Load() != lookups {
		t.Fatalf("queued peer retained stale rights while publication waited: %v", err)
	}
	if err := otherD.DispatchRetained(t.Context(), stateRequest(t, otherD, other, deliver.key), deliver, ref, otherObj.lookup(ref, deliver), release); err != nil {
		t.Fatalf("another principal was blocked by publication: %v", err)
	}
	close(proceed)
	if err := awaitRetainedTest(t, firstDone); err != nil {
		t.Fatal(err)
	}
	var narrowed Session
	select {
	case result := <-publication:
		if result.err != nil {
			t.Fatal(result.err)
		}
		narrowed = result.session
	case <-time.After(5 * time.Second):
		t.Fatal("publication remained blocked after release")
	}
	if narrowed.runtime != first.runtime || narrowed.connection != first.connection {
		t.Fatal("same-generation publication replaced the host or connection")
	}
	for _, call := range []struct {
		d *Dispatcher[stateCommand, string]
		r Request
	}{{d, oldRequest}, {peerD, peerRequest}, {narrowD, stateRequest(t, narrowD, narrowed, deliver.key)}} {
		if err := call.d.DispatchRetained(t.Context(), call.r, deliver, ref, obj.lookup(ref, deliver), rejectRelease(t)); err != ErrStateAccessDenied {
			t.Fatalf("revoked authority remained usable: %v", err)
		}
	}
	if _, err := peer.PublishAuthority(); err != ErrMismatch {
		t.Fatal("superseded ingress could republish old grants")
	}
	staleD, stale := f.compose(t, stateSession(t, f.runtime, "alice", "readers"), full, simulatedStateIdentity, ServiceAccount, nil, &effects)
	if err := staleD.DispatchRetained(t.Context(), stateRequest(t, staleD, stale, deliver.key), deliver, ref,
		obj.lookup(ref, deliver), rejectRelease(t)); err != ErrStateAccessDenied || obj.lookups.Load() != lookups {
		t.Fatalf("unpublished old profile entered retained lookup: %v", err)
	}
	status := stateCommand{key: stateKey("status")}
	if err := narrowD.DispatchRetained(t.Context(), stateRequest(t, narrowD, narrowed, status.key), status, ref,
		obj.lookup(ref, status), release); err != nil {
		t.Fatalf("independently allowed status lost valid state: %v", err)
	}
	restoredD, restoredAuth := f.compose(t, stateSession(t, f.runtime, "alice", "readers"), full, simulatedStateIdentity, ServiceAccount, nil, &effects)
	restored, err := narrowed.RefreshConnection(restoredAuth)
	if err != nil {
		t.Fatal(err)
	}
	if err := restoredD.DispatchRetained(t.Context(), stateRequest(t, restoredD, restored, deliver.key), deliver, ref,
		obj.lookup(ref, deliver), release); err != nil {
		t.Fatalf("newly authenticated restored grant could not use unchanged state: %v", err)
	}
	if err := d.DispatchRetained(t.Context(), oldRequest, deliver, ref, obj.lookup(ref, deliver), rejectRelease(t)); err != ErrStateAccessDenied {
		t.Fatalf("restoring a grant resurrected an old request: %v", err)
	}
}

func TestRetainedCreationRedemptionAndPublicationShareGuardOrder(t *testing.T) {
	f := newStateFixture(t, "job", PrincipalOwned)
	profile := f.profile(t, "reader", capability.RiskRead, capability.FilesRead)
	d, s := f.compose(t, stateSession(t, f.runtime, "alice"), profile, simulatedStateIdentity, CurrentProcess, nil, nil)
	state, _ := createState(t, d, s, nil)
	ref := f.contract.NewReference()
	object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	object.mu.Lock()
	guardHeld := true
	defer func() {
		if guardHeld {
			object.mu.Unlock()
		}
	}()
	entered, created := make(chan struct{}), make(chan error, 1)
	command := stateCommand{key: stateKey("create"), run: func(context.Context) error {
		close(entered)
		object.mu.Lock()
		active := object.active
		object.mu.Unlock()
		if !active {
			return errStateInvalid
		}
		return nil
	}}
	origin := stateRequest(t, d, s, command.key)
	go func() {
		_, _, err := d.DispatchRetaining(t.Context(), origin, command, nil, func(string) StateSubject {
			return StateSubject{ID: "second-object"}
		})
		created <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("creation did not reach the shared domain guard")
	}
	published := make(chan error, 1)
	go func() { _, err := f.runtime.ReplacePolicyGeneration(); published <- err }()
	waitForAuthorityWriter(t, &f.runtime.lease.gate)
	read := stateCommand{key: stateKey("read")}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	redeemed := make(chan error, 1)
	request := stateRequest(t, d, s, read.key)
	go func() {
		redeemed <- d.DispatchRetained(ctx, request, read, ref, object.lookup(ref, read), rejectRelease(t))
	}()
	if err := awaitRetainedTest(t, redeemed); err != ErrStateAccessDenied || object.lookups.Load() != 0 {
		t.Fatalf("redemption entered the domain behind a waiting authority writer: %v", err)
	}
	object.mu.Unlock()
	guardHeld = false
	if err := awaitRetainedTest(t, created); err != nil {
		t.Fatalf("admitted creation failed: %v", err)
	}
	if err := awaitRetainedTest(t, published); err != nil {
		t.Fatal(err)
	}
}

func TestRetainedAdmittedFailuresReportEffectProgress(t *testing.T) {
	f := newStateFixture(t, "job", PrincipalOwned)
	profile := f.profile(t, "reader", capability.RiskRead, capability.FilesRead)
	var effects atomic.Int64
	d, s := f.compose(t, stateSession(t, f.runtime, "alice"), profile, simulatedStateIdentity, ServiceAccount, nil, &effects)
	state, _ := createState(t, d, s, nil)
	obj := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	ref := f.contract.NewReference()
	private := errors.New("private backend detail")
	for _, scenario := range []struct {
		name    string
		before  error
		during  error
		outcome RetainedActionOutcome
		cause   error
		effects int64
	}{
		{"ordinary before effect", private, nil, RetainedBeforeEffect, nil, 0},
		{"cancel before effect", context.Canceled, nil, RetainedBeforeEffect, context.Canceled, 0},
		{"timeout before effect", context.DeadlineExceeded, nil, RetainedBeforeEffect, context.DeadlineExceeded, 0},
		{"ordinary after effect", nil, private, RetainedEffectUncertain, nil, 1},
		{"timeout after effect", nil, context.DeadlineExceeded, RetainedEffectUncertain, context.DeadlineExceeded, 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			command := stateCommand{key: stateKey("read"), beforeEffect: scenario.before,
				run: func(context.Context) error { return scenario.during }}
			before := effects.Load()
			err := d.DispatchRetained(t.Context(), stateRequest(t, d, s, command.key), command, ref, obj.lookup(ref, command), rejectRelease(t))
			assertRetainedOutcome(t, err, scenario.outcome, scenario.cause)
			if effects.Load()-before != scenario.effects {
				t.Fatal("reported outcome differs from admitted effect")
			}
		})
	}
	command := stateCommand{key: stateKey("read")}
	before := effects.Load()
	err := d.DispatchRetained(t.Context(), stateRequest(t, d, s, command.key), command, ref, obj.lookup(ref, command),
		func(string) error { return private })
	assertRetainedOutcome(t, err, RetainedActionCompleted, nil)
	if effects.Load()-before != 1 {
		t.Fatal("completed effect was reported as prevented")
	}
}

func BenchmarkRetainedState(b *testing.B) {
	f := newStateFixture(b, "job", PrincipalOwned)
	profile := f.profile(b, "reader", capability.RiskRead, capability.FilesRead)
	d, s := f.compose(b, stateSession(b, f.runtime, "alice"), profile, simulatedStateIdentity, CurrentProcess, nil, nil)
	state, create := createState(b, d, s, nil)
	inspect := stateRequest(b, d, s, stateKey("inspect"))
	read := stateCommand{key: stateKey("read")}
	ref := f.contract.NewReference()
	object := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	lookup := object.lookup(ref, read)
	release := func(string) error { return nil }
	request := stateRequest(b, d, s, read.key)
	foreign, foreignSession := f.compose(b, stateSession(b, f.runtime, "bob"), profile, simulatedStateIdentity, CurrentProcess, nil, nil)
	foreignRequest := stateRequest(b, foreign, foreignSession, read.key)
	b.Run("stateless dispatch", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, err := d.Dispatch(b.Context(), inspect, stateCommand{key: stateKey("inspect")}, nil)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("creation", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _, err := d.DispatchRetaining(b.Context(), create, stateCommand{key: stateKey("create")}, nil,
				func(string) StateSubject { return StateSubject{ID: "fixture-subject"} })
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("compatible reauthorization", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := d.DispatchRetained(b.Context(), request, read, ref, lookup, release); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("foreign denial", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := foreign.DispatchRetained(b.Context(), foreignRequest, read, ref, lookup, release); err != ErrStateNotFound {
				b.Fatal(err)
			}
		}
	})
	b.Run("concurrent checks", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				if err := d.DispatchRetained(b.Context(), request, read, ref, lookup, release); err != nil {
					b.Error(err)
				}
				if err := foreign.DispatchRetained(b.Context(), foreignRequest, read, ref, lookup, release); err != ErrStateNotFound {
					b.Error(err)
				}
			}
		})
	})
}
