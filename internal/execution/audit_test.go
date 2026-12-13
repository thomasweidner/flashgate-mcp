package execution

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

type auditProbeSink struct {
	records [][]byte
	durable int
}

func TestRetainedAuditPreservesTheOutcomeOfAnAdmittedUnconfirmedEffect(t *testing.T) {
	t.Parallel()
	f := newStateFixture(t, "job", PrincipalOwned)
	profile := f.profile(t, "reader", capability.RiskRead, capability.FilesRead)
	sink := new(auditProbeSink)
	recorder, err := audit.NewRecorder(audit.Limits{
		EventBytes: 4096, QueueEvents: 64, QueueBytes: 64 << 10, BatchEvents: 8, BatchBytes: 32 << 10,
		FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
	}, "unconfirmed-fixture", [32]byte{24}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	declaration := fixtureDeclaration(t, profile, capability.RiskRead, capability.FilesRead)
	if bound, err := BindAuditing(recorder, []string{"fixture.absent"}, []Declaration{declaration}); bound != nil ||
		!errors.Is(err, ErrMismatch) {
		t.Fatalf("audit selected an undeclared operation: %v", err)
	}
	d, session := f.compose(t, stateSession(t, f.runtime, "test-account"), profile, simulatedStateIdentity, UserWorker, recorder, nil)
	state, origin := createState(t, d, session, nil)
	reference := f.contract.NewReference()
	stored := &stateObject{state: state, active: true, subject: "fixture-subject", native: "object-start"}
	effects := 0
	command := stateCommand{key: stateKey("read"), run: func(context.Context) error {
		effects++
		return errors.New("private fixture provider detail")
	}}
	withoutRelease := stateRequest(t, d, session, command.key)
	err = d.DispatchRetained(t.Context(), withoutRelease, command, reference, stored.lookup(reference, command), nil)
	if !errors.Is(err, ErrStateAccessDenied) || effects != 0 {
		t.Fatalf("missing release agreement reached the retained effect: %v", err)
	}
	request := stateRequest(t, d, session, command.key)
	err = d.DispatchRetained(t.Context(), request, command, reference, stored.lookup(reference, command), rejectRelease(t))
	assertRetainedOutcome(t, err, RetainedEffectUncertain, nil)
	if effects != 1 {
		t.Fatalf("expected one admitted but unconfirmed effect, got %d", effects)
	}
	if err := recorder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, line := range sink.records {
		var event struct {
			Current  audit.Reference  `json:"correlation"`
			Original *audit.Reference `json:"original"`
			Phase    audit.Phase      `json:"phase"`
			Reason   audit.Reason     `json:"reason"`
		}
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatal(err)
		}
		if event.Current.Request != request.Correlation() {
			continue
		}
		if event.Original == nil || event.Original.Request != origin.Correlation() ||
			strings.Contains(string(line), "private fixture provider detail") || event.Phase == audit.Release {
			t.Fatalf("unconfirmed effect released data or lost its origin: %s", line)
		}
		if event.Phase == audit.Outcome {
			if event.Reason != audit.Uncertain {
				t.Fatalf("unconfirmed effect audit outcome = %q", event.Reason)
			}
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one uncertain retained outcome, got %d", count)
	}
}

func TestAuditUsesNormalizedDecisionAndOutcomeReasons(t *testing.T) {
	for _, tc := range []struct {
		err      error
		decision bool
		want     audit.Reason
	}{
		{nil, true, audit.Allowed},
		{nil, false, audit.Completed},
		{context.Canceled, false, audit.Cancelled},
		{context.DeadlineExceeded, false, audit.TimedOut},
		{audit.ErrUnavailable, false, audit.Unavailable},
		{ErrInvalidStateReference, true, audit.Invalid},
		{errStateUnauthorized, true, audit.Denied},
		{errStateInvalid, true, audit.Mismatch},
		{policyDenial{risk: true}, true, audit.RiskDenied},
		{policyDenial{}, true, audit.GrantDenied},
		{ErrDenied, true, audit.RootDenied},
		{os.ErrPermission, false, audit.NativeDenied},
		{security.ErrConfigurationAccess, false, audit.NativeDenied},
		{ErrMismatch, false, audit.Mismatch},
		{ErrUnsupported, false, audit.Unsupported},
		{errors.New("raw backend failure"), false, audit.Failed},
	} {
		if actual := auditReason(tc.err, tc.decision); actual != tc.want {
			t.Fatalf("audit reason = %q, want %q", actual, tc.want)
		}
	}
	for risk, selection := range map[capability.Risk]string{
		capability.RiskRead: "risk:read", capability.RiskMutation: "risk:mutation",
		capability.RiskHigh: "risk:high", 0: "",
	} {
		if got := riskSelection(risk); got != selection {
			t.Fatalf("selector = %q, want %q", got, selection)
		}
	}
	if _, err := BindAuditing(nil, []string{"fixture"}, nil); !errors.Is(err, ErrMismatch) {
		t.Fatalf("required selection accepted with auditing disabled: %v", err)
	}
}

func (s *auditProbeSink) Append(_ context.Context, records [][]byte, durable bool) error {
	for _, data := range records {
		s.records = append(s.records, append([]byte(nil), data...))
	}
	if durable {
		s.durable++
	}
	return nil
}
func (*auditProbeSink) Maintain(context.Context) error { return nil }
func (*auditProbeSink) Close() error                   { return nil }

func newCatalogFixtureRecorder(t *testing.T, namespace string) (*audit.Recorder, func(*testing.T) [][]byte) {
	t.Helper()
	sink := &auditProbeSink{}
	recorder, err := audit.NewRecorder(audit.Limits{
		EventBytes: 4096, QueueEvents: 64, QueueBytes: 256 << 10, BatchEvents: 16, BatchBytes: 64 << 10,
		FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
	}, namespace, [32]byte{17}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	return recorder, func(t *testing.T) [][]byte {
		t.Helper()
		if err := recorder.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		return sink.records
	}
}

func TestAuthorizationDecisionAuditRecords(t *testing.T) {
	for _, tc := range []struct {
		name, profile string
		operandWrite  bool
		reason        audit.Reason
	}{
		{"allowed", "base_profile_id='write'\n", true, audit.Allowed},
		{"missing grant", "base_profile_id='read'\nmax_risk='high'\n", true, audit.GrantDenied},
		{"risk ceiling", "base_profile_id='write'\nmax_risk='read'\n", true, audit.RiskDenied},
		{"operand denied", "base_profile_id='write'\n", false, audit.RootDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const path = "restricted-fixture.txt"
			const value = "protected-decision-fixture-value"
			_, session, _ := sessionFixture(t, nil)
			profile := profileFixture(t, tc.profile)
			access := []capability.ID{capability.FilesRead}
			if tc.operandWrite {
				access = append(access, capability.FilesWrite)
			}
			set, err := profile.Catalog().NewSet(access...)
			if err != nil {
				t.Fatal(err)
			}
			declaration := fixtureDeclaration(t, profile, capability.RiskMutation, capability.FilesWrite)
			declaration.Operands = []OperandRequirement{{
				Kind: Filesystem, Role: Target, Requirement: declaration.Operation.Requirement(),
			}}
			routes := fixtureRoutes(declaration, Resource{
				Kind: Filesystem, Role: Target, ID: "fixture-root", Relative: path, Access: set,
			})
			sink := &auditProbeSink{}
			recorder, err := audit.NewRecorder(audit.Limits{
				EventBytes: 4096, QueueEvents: 16, QueueBytes: 64 << 10, BatchEvents: 8, BatchBytes: 32 << 10,
				FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
			}, "decision-fixture", [32]byte{17}, sink, nil)
			if err != nil {
				t.Fatal(err)
			}
			recorder.Start()
			t.Cleanup(func() { _ = recorder.Close(context.Background()) })
			routes.Audit, err = BindAuditing(recorder, nil, routes.Declarations)
			if err != nil {
				t.Fatal(err)
			}
			var calls, fallbacks int
			policy, request := fixturePolicy(t, session, profile)
			d, err := NewDispatcher(policy, ServiceAccount, routes, Registration[probe, string]{
				ID: ServiceAccount, Identity: Identity{Account: "service-fixture", Binding: "service-worker"},
				Backend: probeBackend(func(ctx context.Context, call Invocation[probe]) (Completion[string], error) {
					calls++
					if err := call.AdmitEffect(ctx); err != nil {
						return Completion[string]{}, err
					}
					return Complete(call.Binding(), value), nil
				}),
				Operations: routes.OperationKeys(),
			}, Registration[probe, string]{
				ID: UserWorker, Identity: Identity{Account: "alternate-fixture", Binding: "alternate-worker"},
				Backend: probeBackend(func(context.Context, Invocation[probe]) (Completion[string], error) {
					fallbacks++
					return Completion[string]{}, ErrMismatch
				}),
				Operations: routes.OperationKeys(),
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := d.Dispatch(t.Context(), request, probe{}, nil)
			if closeErr := recorder.Close(t.Context()); closeErr != nil {
				t.Fatal(closeErr)
			}
			wantRecords := 1
			if tc.reason == audit.Allowed {
				wantRecords = 3
				if err != nil || got != value || calls != 1 {
					t.Fatalf("allowed action returned %q, %v with %d backend calls", got, err, calls)
				}
			} else if !errors.Is(err, ErrDenied) || got != "" || calls != 0 {
				t.Fatalf("denied action returned %q, %v with %d backend calls", got, err, calls)
			}
			if fallbacks != 0 || len(sink.records) != wantRecords {
				t.Fatalf("observed %d fallback calls and %d records, want zero and %d", fallbacks, len(sink.records), wantRecords)
			}
			var decision struct {
				Phase             audit.Phase
				Reason            audit.Reason
				Caller, Effective string
				Operation         string
				Request           audit.Reference `json:"correlation"`
			}
			if err := json.Unmarshal(sink.records[0], &decision); err != nil || decision.Phase != audit.Decision ||
				decision.Reason != tc.reason || decision.Caller == "" || decision.Effective != "" ||
				decision.Operation != string(declaration.Key.Name) ||
				decision.Request.Request != request.Correlation() || decision.Request.Runtime != request.session.runtime.generation {
				t.Fatalf("wrong decision: %+v (%v)", decision, err)
			}
			if strings.Contains(string(sink.records[0]), path) || strings.Contains(string(sink.records[0]), value) {
				t.Fatal("decision disclosed protected fixture data")
			}
		})
	}
}

func TestPanickingBackendRecordsUncertainOutcome(t *testing.T) {
	for _, admit := range []bool{false, true} {
		name := "before admission"
		if admit {
			name = "after admission"
		}
		t.Run(name, func(t *testing.T) {
			_, session, _ := sessionFixture(t, nil)
			profile := profileFixture(t, "base_profile_id='inspector'\n[profiles.inspector]\nallowed_capabilities=['system.read']\n")
			decl := fixtureDeclaration(t, profile, capability.RiskRead, capability.SystemRead)
			decl.DurableIntent = true
			routes := fixtureRoutes(decl)
			sink := &auditProbeSink{}
			recorder, err := audit.NewRecorder(audit.Limits{
				EventBytes: 4096, QueueEvents: 16, QueueBytes: 64 << 10, BatchEvents: 8, BatchBytes: 32 << 10,
				FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
			}, "panic-fixture", [32]byte{17}, sink, nil)
			if err != nil {
				t.Fatal(err)
			}
			recorder.Start()
			t.Cleanup(func() { _ = recorder.Close(context.Background()) })
			routes.Audit, err = BindAuditing(recorder, nil, routes.Declarations)
			if err != nil {
				t.Fatal(err)
			}
			const panicValue = "fixture-panic-payload"
			var calls int
			backend := probeBackend(func(ctx context.Context, call Invocation[probe]) (Completion[string], error) {
				calls++
				if admit {
					if err := call.AdmitEffect(ctx); err != nil {
						return Completion[string]{}, err
					}
				}
				panic(panicValue)
			})
			policy, request := fixturePolicy(t, session, profile)
			dispatcher, err := NewDispatcher(policy, ServiceAccount, routes, Registration[probe, string]{
				ID: ServiceAccount, Identity: Identity{Account: "simulated-native-account", Binding: "native-worker"},
				Backend: backend, Operations: routes.OperationKeys(),
			})
			if err != nil {
				t.Fatal(err)
			}
			func() {
				defer func() {
					if caught := recover(); caught != panicValue {
						t.Errorf("expected original panic, got %v", caught)
					}
				}()
				_, _ = dispatcher.Dispatch(t.Context(), request, probe{}, nil)
			}()
			if err := recorder.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			intentCount := 0
			if admit {
				intentCount = 1
			}
			if calls != 1 || len(sink.records) != 2+intentCount {
				t.Fatalf("unexpected calls or records: %d / %d", calls, len(sink.records))
			}
			outcome := sink.records[len(sink.records)-1]
			var event struct{ Phase, Reason string }
			if err := json.Unmarshal(outcome, &event); err != nil || event.Phase != "outcome" ||
				event.Reason != "uncertain" || strings.Contains(string(outcome), panicValue) {
				t.Fatalf("incorrect panic outcome: %s (%v)", outcome, err)
			}
		})
	}
}

func TestAuditKeepsObservedBytesWhenCompletionIsRejected(t *testing.T) {
	_, session, _ := sessionFixture(t, nil)
	profile := profileFixture(t, "base_profile_id='inspector'\n[profiles.inspector]\nallowed_capabilities=['system.read']\n")
	routes := fixtureRoutes(fixtureDeclaration(t, profile, capability.RiskRead, capability.SystemRead))
	sink := &auditProbeSink{}
	recorder, err := audit.NewRecorder(audit.Limits{
		EventBytes: 4096, QueueEvents: 16, QueueBytes: 64 << 10, BatchEvents: 8, BatchBytes: 32 << 10,
		FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
	}, "rejected-result", [32]byte{17}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	routes.Audit, err = BindAuditing(recorder, nil, routes.Declarations)
	if err != nil {
		t.Fatal(err)
	}
	policy, request := fixturePolicy(t, session, profile)
	dispatcher, err := NewDispatcher(policy, ServiceAccount, routes, Registration[probe, string]{
		ID: ServiceAccount, Identity: Identity{Account: "simulated-native-account", Binding: "native-worker"},
		Backend: probeBackend(func(_ context.Context, call Invocation[probe]) (Completion[string], error) {
			return Complete(call.Binding(), "read"), nil
		}),
		Operations: routes.OperationKeys(),
		Counters: func(_ probe, value string) audit.Counters {
			return audit.Counters{ReadBytes: new(uint64(len(value)))}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	got, err := dispatcher.Dispatch(ObserveOperations(ctx, func(OperationKey) { cancel() }), request, probe{}, nil)
	if got != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("rejected completion: %q (%v)", got, err)
	}
	if err := recorder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	var outcome struct {
		Reason   string
		Counters audit.Counters
	}
	if len(sink.records) != 2 {
		t.Fatalf("unexpected record count: %d", len(sink.records))
	}
	if err := json.Unmarshal(sink.records[1], &outcome); err != nil || outcome.Reason != "cancelled" ||
		outcome.Counters.ReadBytes == nil || *outcome.Counters.ReadBytes != 4 || outcome.Counters.WrittenBytes != nil {
		t.Fatalf("wrong rejected outcome: %s (%v)", sink.records[1], err)
	}
}

func TestAuditWithholdsObservationsFromAnUnboundTrackedCompletion(t *testing.T) {
	_, session, _ := sessionFixture(t, nil)
	profile := profileFixture(t, "base_profile_id='read'\n")
	declaration := fixtureDeclaration(t, profile, capability.RiskRead, capability.FilesRead)
	routes := fixtureRoutes(declaration)
	sink := &auditProbeSink{}
	recorder, err := audit.NewRecorder(audit.Limits{
		EventBytes: 4096, QueueEvents: 16, QueueBytes: 64 << 10, BatchEvents: 8, BatchBytes: 32 << 10,
		FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
	}, "unbound-result", [32]byte{17}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	routes.Audit, err = BindAuditing(recorder, nil, routes.Declarations)
	if err != nil {
		t.Fatal(err)
	}
	policy, request := fixturePolicy(t, session, profile)
	const private = "unbound-private-data"
	dispatcher, err := NewDispatcher(policy, CurrentProcess, routes, Registration[probe, string]{
		ID: CurrentProcess, Identity: Identity{Account: "fixture", Binding: "tracked-completion"},
		Backend: probeBackend(func(ctx context.Context, call Invocation[probe]) (Completion[string], error) {
			if err := call.AdmitEffect(ctx); err != nil {
				return Completion[string]{}, err
			}
			return Complete(nil, private), nil
		}),
		Operations: routes.OperationKeys(), TrackCompletion: func(probe) bool { return true },
		Counters: func(_ probe, observed string) audit.Counters {
			if observed != "" {
				return audit.Counters{ReadBytes: new(uint64(len(observed)))}
			}
			return audit.Counters{}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := dispatcher.Dispatch(t.Context(), request, probe{}, nil)
	var failure *CompletionFailure[string]
	if got != "" || !errors.Is(err, ErrMismatch) || !errors.As(err, &failure) || failure.Error() != ErrMismatch.Error() {
		t.Fatalf("unbound completion released data or an unexpected error: %v", err)
	}
	if observed, bound := failure.Observation(); observed != "" || bound {
		t.Fatal("an unbound result acquired effect observations")
	}
	if err := recorder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	type event struct {
		ID, Parent  audit.EventID
		Phase       audit.Phase
		Reason      audit.Reason
		Correlation audit.Reference
		Counters    audit.Counters
	}
	if len(sink.records) != 3 {
		t.Fatalf("unexpected decision, intent and outcome record count: %d", len(sink.records))
	}
	events := make(map[audit.Phase]event, 3)
	wantRequest := audit.Reference{Runtime: dispatcher.binding.policy.runtime.generation, Request: request.Correlation()}
	for _, record := range sink.records {
		var observed event
		if err := json.Unmarshal(record, &observed); err != nil || observed.ID == "" || observed.Correlation != wantRequest ||
			strings.Contains(string(record), private) {
			t.Fatalf("an event lost its correlation or leaked a private observation: %v", err)
		}
		events[observed.Phase] = observed
	}
	decision, intent, outcome := events[audit.Decision], events[audit.Intent], events[audit.Outcome]
	if decision.ID == "" || intent.ID == "" || outcome.ID == "" || intent.Parent != decision.ID || outcome.Parent != intent.ID ||
		outcome.Reason != audit.Uncertain || outcome.Counters.ReadBytes != nil {
		t.Fatalf("unbound completion had an unsafe audit outcome: %q, %q, %q", decision.Phase, intent.Phase, outcome.Reason)
	}
}

func TestDeclaredSyntheticAuditAndLaterAuthorization(t *testing.T) {
	_, session, _ := sessionFixture(t, nil)
	allowed := profileFixture(t, "base_profile_id='inspector'\n[profiles.inspector]\nallowed_capabilities=['system.read']\n")
	denied := profileFixture(t, "")
	decl := fixtureDeclaration(t, allowed, capability.RiskRead, capability.SystemRead)
	decl.Key.Name = "future_job.resume"
	decl.DurableIntent = true
	sink := &auditProbeSink{}
	recorder, err := audit.NewRecorder(audit.Limits{
		EventBytes: 4096, QueueEvents: 16, QueueBytes: 64 << 10, BatchEvents: 8, BatchBytes: 32 << 10,
		FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
	}, "trusted-generation", [32]byte{17}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	routes := fixtureRoutes(decl)
	var backendCalls int
	backend := probeBackend(func(ctx context.Context, call Invocation[probe]) (Completion[string], error) {
		backendCalls++
		if err := call.AdmitEffect(ctx); err != nil {
			return Completion[string]{}, err
		}
		if err := call.AdmitEffect(ctx); err != nil {
			return Completion[string]{}, err
		}
		return Complete(call.Binding(), "actual result"), nil
	})
	registration := Registration[probe, string]{
		ID: ServiceAccount, Identity: Identity{Account: "simulated-native-account", Binding: "native-worker"},
		Backend: backend, Operations: routes.OperationKeys(),
	}
	policy, request := fixturePolicy(t, session, allowed)
	if _, err := NewDispatcher(policy, ServiceAccount, routes, registration); !errors.Is(err, ErrMismatch) {
		t.Fatalf("mandatory intent accepted without auditing: %v", err)
	}
	routes.Audit, err = BindAuditing(recorder, nil, routes.Declarations)
	if err != nil {
		t.Fatal(err)
	}
	dispatcher, err := NewDispatcher(policy, ServiceAccount, routes, registration)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := dispatcher.Dispatch(t.Context(), request, probe{}, nil); err != nil || got != "actual result" {
		t.Fatalf("synthetic operation = %q, %v", got, err)
	}
	laterPolicy, laterRequest := fixturePolicy(t, session, denied)
	laterDeclaration := fixtureDeclaration(t, denied, capability.RiskRead, capability.SystemRead)
	laterDeclaration.Key, laterDeclaration.DurableIntent = decl.Key, true
	laterRoutes := fixtureRoutes(laterDeclaration)
	laterRoutes.Audit = routes.Audit
	later, err := NewDispatcher(laterPolicy, ServiceAccount, laterRoutes, registration)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := later.Dispatch(t.Context(), laterRequest, probe{}, nil); !errors.Is(err, ErrDenied) {
		t.Fatalf("later operation inherited authority: %v", err)
	}
	if err := recorder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if backendCalls != 1 || sink.durable != 1 || len(sink.records) != 4 {
		t.Fatalf("duplicate or missing events, calls=%d durable=%d records=%d", backendCalls, sink.durable, len(sink.records))
	}
	var events [4]struct {
		ID, Parent, Caller, Effective, Phase, Reason string
		Correlation                                  audit.Reference
	}
	for index, data := range sink.records {
		if err := json.Unmarshal(data, &events[index]); err != nil {
			t.Fatal(err)
		}
	}
	decision, intent, outcome, rejection := events[0], events[1], events[2], events[3]
	if decision.Phase != "decision" || intent.Phase != "intent" || outcome.Phase != "outcome" ||
		intent.Parent != decision.ID || outcome.Parent != intent.ID ||
		intent.Caller == "" || intent.Effective == "" || intent.Effective == intent.Caller ||
		rejection.Phase != "decision" || rejection.Reason != "grant_denied" || rejection.Effective != "" ||
		rejection.Correlation.Request == decision.Correlation.Request {
		t.Fatalf("unsafe synthetic evidence: %+v", events)
	}
}
