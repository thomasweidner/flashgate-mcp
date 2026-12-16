package audit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func recorderLimits() Limits {
	return Limits{EventBytes: 1024, QueueEvents: 8, QueueBytes: 8 << 10,
		BatchEvents: 4, BatchBytes: 4 << 10, FlushInterval: 5 * time.Millisecond,
		Shutdown: time.Second, IntentTimeout: 200 * time.Millisecond}
}

func TestProjectionAndNamespace(t *testing.T) {
	request := Reference{"runtimeA", 23}
	original := Reference{"runtimeB", 19}
	o := Observation{
		Request: request, Original: &original, Parent: eventID("runtimeB", 9),
		Phase: Outcome, Reason: Completed, Caller: "caller-identity", Effective: "backend-identity",
		Backend: "native", Operation: "unknown.synthetic", Variant: "default",
		Operands: []Operand{
			{Kind: "file", Role: "source", ID: "rootA", Relative: "quarterly/plan.txt"},
			{Kind: "file", Role: "target", ID: "rootB", Relative: "malicious\u2028name\r\n"},
		},
		Counters: Counters{ReadBytes: new(uint64(40))},
	}
	e, err := project(o, eventID("runtimeA", 1), time.Now(), []byte("instance-specific-key"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := encode(e, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if e.Caller == "" || e.Effective == "" || e.Caller == e.Effective ||
		bytes.Contains(b, []byte("caller-identity")) || bytes.Contains(b, []byte("backend-identity")) ||
		bytes.Contains(b, []byte("malicious")) || bytes.Count(b, []byte{'\n'}) != 1 ||
		e.Operands[0].Relative != "quarterly/plan.txt" || e.Operands[1].Relative != "" ||
		e.Parent != eventID("runtimeB", 9) || e.Counters.ReadBytes == nil || *e.Counters.ReadBytes != 40 {
		t.Fatalf("unsafe or incomplete projection: %+v", e)
	}
	for _, v := range []string{"../file", "/host/path", "C:/path", "path\\leaf", "password=unsafe"} {
		if relative(v) != "" {
			t.Fatalf("accepted unsafe path %q", v)
		}
	}
	o.Parent = eventID("runtimeA", 1)
	if _, err := project(o, o.Parent, time.Now(), []byte("key")); !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("self-parent: %v", err)
	}
}

func TestAuditProjectionOmitsSensitiveOperandComponentsAndExtensions(t *testing.T) {
	request := Reference{Runtime: "fixture", Request: 1}
	for _, test := range []struct{ name, relative, want string }{
		{"sensitive directory component", "fixture/SeCrEtS/synthetic.txt", ""},
		{"private material extension", "fixture/archive.PEM", ""},
		{"ordinary path", "fixture/report.txt", "fixture/report.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			const role, root = "source", "fixture-root"
			observation := Observation{Request: request, Phase: Intent, Reason: Allowed,
				Operands: []Operand{{Kind: "file", Role: role, ID: root, Relative: test.relative}}}
			projected, err := project(observation, eventID("fixture", 1), time.Now(), nil)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := encode(projected, 1024)
			if err != nil {
				t.Fatal(err)
			}
			var retained event
			if err := json.Unmarshal(encoded, &retained); err != nil || retained.Request == nil || *retained.Request != request ||
				len(retained.Operands) != 1 || retained.Operands[0].ID != root || retained.Operands[0].Role != role ||
				retained.Operands[0].Relative != test.want {
				t.Fatalf("unsafe or uncorrelated operand projection: %v", err)
			}
			if test.want == "" && bytes.Contains(encoded, []byte(test.relative)) {
				t.Fatal("serialized audit event disclosed a private path")
			}
		})
	}
}

func TestProjectionAdmitsOnlyClosedIOOutcomeFields(t *testing.T) {
	t.Parallel()

	const eventName EventID = "runtimeA:1"
	at := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		io   IOOutcome
	}{
		{"unknown effect", IOOutcome{Effect: "ambiguous"}},
		{"unknown cause", IOOutcome{Effect: "PARTIAL", Cause: "host error"}},
		{"release before completion", IOOutcome{Effect: "PARTIAL", ReleaseReason: Cancelled}},
		{"unknown release reason", IOOutcome{Effect: IOComplete, ReleaseReason: "host reason"}},
		{"unknown create status", IOOutcome{Effect: IOComplete, Created: "host status"}},
		{"unknown truncate status", IOOutcome{Effect: IOComplete, Truncated: "host status"}},
		{"unknown source close status", IOOutcome{Effect: IOComplete, SourceClose: "host status"}},
		{"unknown destination close status", IOOutcome{Effect: IOComplete, DestinationClose: "host status"}},
	}
	observation := Observation{Request: Reference{"runtimeA", 10}, Phase: Outcome, Reason: Completed}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			invalid := observation
			invalid.Counters.IO = &tt.io
			if got, err := project(invalid, eventName, at, nil); !errors.Is(err, ErrInvalidEvent) || got.ID != "" {
				t.Fatalf("invalid I/O outcome produced event %q, error %v", got.ID, err)
			}
		})
	}
	valid := observation
	valid.Counters.IO = &IOOutcome{Effect: IOComplete, ReleaseReason: Cancelled, Created: "applied", DestinationClose: "applied"}
	got, err := project(valid, eventName, at, nil)
	if err != nil || got.Counters == nil || got.Counters.IO == nil || *got.Counters.IO != *valid.Counters.IO {
		t.Fatalf("completed effect and refused release were not retained: %+v, %v", got.Counters, err)
	}
	valid.Phase = Intent
	if got, err := project(valid, eventName, at, nil); !errors.Is(err, ErrInvalidEvent) || got.ID != "" {
		t.Fatalf("intent accepted I/O completion: %q, %v", got.ID, err)
	}
}

func TestQueuePriorityAndSize(t *testing.T) {
	recorder := &Recorder{limits: Limits{QueueBytes: 8, QueueEvents: 4}}
	entry := func(p Priority, letter byte, size int) record {
		return record{priority: p, data: bytes.Repeat([]byte{letter}, size)}
	}
	add := func(rec record) {
		t.Helper()
		if !recorder.enqueue(rec) {
			t.Fatal("unexpected queue rejection")
		}
	}
	add(entry(Critical, 'a', 2))
	add(entry(Low, 'b', 2))
	add(entry(Low, 'c', 2))
	add(entry(High, 'd', 2))
	add(entry(Normal, 'e', 4))
	if recorder.lost[Low][pressure] != 2 || recorder.bytes != 8 ||
		recorder.enqueue(entry(Low, 'f', 1)) {
		t.Fatal("priority/byte invariant violated")
	}
	recorder = &Recorder{limits: Limits{QueueBytes: 8, QueueEvents: 2}}
	add(entry(Critical, 'a', 4))
	add(entry(Critical, 'b', 4))
	add(entry(Critical, 'c', 4))
	if recorder.queue[0].data[0] != 'b' || recorder.lost[Critical][pressure] != 1 {
		t.Fatal("P0 must displace the least recent equivalent")
	}
	recorder.queue[0].intent = context.Background()
	add(entry(Critical, 'd', 4))
	if recorder.queue[0].data[0] != 'b' || recorder.queue[1].data[0] != 'd' {
		t.Fatal("durable intent was not protected")
	}
}

func TestDurableIntentDisplacesOrdinaryCriticalRecordButCannotBeDisplaced(t *testing.T) {
	t.Parallel()
	recorder := &Recorder{limits: Limits{QueueBytes: 8, QueueEvents: 1}}
	if !recorder.enqueue(record{priority: Critical, data: []byte("previous")}) {
		t.Fatal("an empty queue refused an ordinary record")
	}
	intent := record{priority: Normal, data: []byte("intent"), intent: t.Context(), ack: make(chan error, 1)}
	if !recorder.enqueue(intent) {
		t.Fatal("an ordinary record prevented admission of a durable intent")
	}
	if recorder.enqueue(record{priority: Critical, data: []byte("later")}) {
		t.Fatal("an ordinary record displaced a durable intent")
	}
	if len(recorder.queue) != 1 || string(recorder.queue[0].data) != "intent" ||
		recorder.queue[0].ack != intent.ack || recorder.bytes != len(intent.data) ||
		recorder.Health().Lost[Critical][pressure] != 1 {
		t.Fatal("durable admission lost the queued intent or miscounted the evicted record")
	}
}

func TestRecorderKeepsQueuedRecordsBeyondEachBatchLimit(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		events int
		bytes  int
	}{
		{"event limit", 1, 8},
		{"byte limit", 2, 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := &Recorder{limits: Limits{
				QueueEvents: 2, QueueBytes: 8, BatchEvents: test.events, BatchBytes: test.bytes,
			}}
			for _, data := range []string{"0123", "4567"} {
				if !recorder.enqueue(record{priority: Normal, data: []byte(data)}) {
					t.Fatalf("queue rejected %q", data)
				}
			}
			first := recorder.take(nil)
			if len(first) != 1 || string(first[0].data) != "0123" ||
				len(recorder.queue) != 1 || recorder.bytes != 4 {
				t.Fatalf("first batch size = %d, queued records = %d, queued bytes = %d", len(first), len(recorder.queue), recorder.bytes)
			}
			second := recorder.take(first[:0])
			if len(second) != 1 || string(second[0].data) != "4567" ||
				len(recorder.queue) != 0 || recorder.bytes != 0 || recorder.Health().Lost != (LossCounts{}) {
				t.Fatal("the next batch did not deliver the retained record without loss")
			}
		})
	}
}

type captureSink struct {
	mu          sync.Mutex
	records     [][]byte
	durable     int
	unavailable bool
}

func (s *captureSink) Append(_ context.Context, records [][]byte, durable bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unavailable {
		return ErrUnavailable
	}
	if durable {
		s.durable++
	}
	s.records = append(s.records, records...)
	return nil
}
func (s *captureSink) Maintain(context.Context) error { return nil }
func (s *captureSink) Close() error                   { return nil }

func TestRecorderDurableIntentAndDegradedOperation(t *testing.T) {
	sink := &captureSink{}
	recorder, err := NewRecorder(recorderLimits(), "runtimeA", [32]byte{42}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	o := Observation{Request: Reference{"runtimeA", 1}, Phase: Decision, Reason: Allowed,
		Operation: "synthetic", Variant: "default"}
	parent := recorder.Record(o)
	o.Phase, o.Parent = Intent, parent
	required, err := recorder.Require(ctx, o)
	if err != nil || required == "" || required == parent {
		t.Fatalf("intent %q: %v", required, err)
	}
	sink.mu.Lock()
	if sink.durable != 1 {
		t.Fatal("intent acknowledged before sync")
	}
	sink.unavailable = true
	sink.mu.Unlock()
	o.Request.Request++
	o.Parent = ""
	if _, err := recorder.Require(ctx, o); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("sink failure: %v", err)
	}
	o.Phase, o.Reason = Outcome, Completed
	if id := recorder.Record(o); id == "" {
		t.Fatal("ordinary runtime observation could not enter queue")
	}
	if err := recorder.Close(ctx); err != nil && !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if h := recorder.Health(); h.Available || h.Lost[Low][writeFailure] < 2 {
		t.Fatalf("expected audited write loss: %+v", h)
	}
}

type closeFailureSink struct {
	captureSink
	failure error
}

func (s *closeFailureSink) Close() error { return s.failure }

func TestRecorderPublishesCleanupFailure(t *testing.T) {
	failure := errors.New("fixture close failure")
	for _, start := range []bool{false, true} {
		sink := &closeFailureSink{failure: failure}
		recorder, err := NewRecorder(recorderLimits(), "shutdown-fixture", [32]byte{1}, sink, nil)
		if err != nil {
			t.Fatal(err)
		}
		if start {
			recorder.Start()
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		if err := recorder.Close(ctx); !errors.Is(err, failure) {
			t.Errorf("started=%t cleanup returned %v", start, err)
		}
		cancel()
	}
}

type shutdownAppendSink struct {
	captureSink
	appendRecord func(context.Context, [][]byte) error
}

func (s *shutdownAppendSink) Append(ctx context.Context, records [][]byte, _ bool) error {
	return s.appendRecord(ctx, records)
}

func TestRecorderPublishesInFlightAppendFailureDuringClose(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"failed append", ErrUnavailable},
		{"successful append", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entered := make(chan struct{})
			var stop <-chan struct{}
			sink := &shutdownAppendSink{appendRecord: func(ctx context.Context, _ [][]byte) error {
				close(entered)
				select {
				case <-stop:
					return tc.err
				case <-ctx.Done():
					return ctx.Err()
				}
			}}
			limits := recorderLimits()
			limits.Shutdown = 3 * time.Second
			recorder, err := NewRecorder(limits, "shutdown-fixture", [32]byte{1}, sink, nil)
			if err != nil {
				t.Fatal(err)
			}
			stop = recorder.stop
			recorder.Start()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			defer func() { _ = recorder.Close(ctx) }()
			if recorder.Record(Observation{Request: Reference{"test", 1}, Phase: Decision,
				Reason: Allowed, Operation: "synthetic", Variant: "default"}) == "" {
				t.Fatal("fixture observation was not recorded")
			}
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("append did not start before shutdown")
			}
			if err := recorder.Close(ctx); !errors.Is(err, tc.err) {
				t.Fatalf("Close returned %v, want %v", err, tc.err)
			}
		})
	}
}

func TestRecorderPublishesLossNoticeFailureDuringClose(t *testing.T) {
	batchStarted := make(chan struct{})
	var stop <-chan struct{}
	var lossAttempts int
	sink := &shutdownAppendSink{appendRecord: func(ctx context.Context, records [][]byte) error {
		var entry event
		if len(records) != 1 || json.Unmarshal(records[0], &entry) != nil {
			return ErrLimits
		}
		switch entry.Phase {
		case Decision:
			close(batchStarted)
			select {
			case <-stop:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		case Loss:
			lossAttempts++
			return ErrUnavailable
		default:
			return ErrLimits
		}
	}}
	limits := recorderLimits()
	limits.Shutdown = 3 * time.Second
	recorder, err := NewRecorder(limits, "shutdown-fixture", [32]byte{1}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	stop = recorder.stop
	recorder.Start()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	defer func() { _ = recorder.Close(ctx) }()
	if recorder.Record(Observation{Request: Reference{"test", 1}, Phase: Decision,
		Reason: Allowed, Operation: "synthetic", Variant: "default"}) == "" {
		t.Fatal("fixture observation was not recorded")
	}
	select {
	case <-batchStarted:
	case <-ctx.Done():
		t.Fatal("batch did not start before shutdown")
	}
	if recorder.Record(Observation{}) != "" {
		t.Fatal("invalid fixture observation did not register a projection loss")
	}
	if err := recorder.Close(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Close returned %v after the loss notice was rejected", err)
	}
	if lossAttempts != 1 {
		t.Fatalf("loss notice attempts = %d, want 1", lossAttempts)
	}
}

func TestRecorderFailClosedProjectionAndRecoveryNotice(t *testing.T) {
	sink := &captureSink{}
	var inactive *Recorder
	if inactive.Record(Observation{}) != "" || inactive.Close(t.Context()) != nil {
		t.Fatal("inactive audit refused optional recording")
	}
	if _, err := inactive.Require(t.Context(), Observation{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("inactive recorder confirmed intent: %v", err)
	}
	if _, err := NewRecorder(Limits{}, "scope", [32]byte{2}, sink, nil); !errors.Is(err, ErrLimits) {
		t.Fatalf("unbounded recorder accepted: %v", err)
	}
	bounds := recorderLimits()
	bounds.IntentTimeout = 5 * time.Millisecond
	r, err := NewRecorder(bounds, "scope", [32]byte{2}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	required := Observation{
		Request: Reference{"scope", 5}, Phase: Intent, Reason: Allowed, Risk: 3,
		Requirements: []string{"path.read"},
	}
	for _, bad := range []Observation{
		{Phase: "spoofed", Reason: Allowed},
		{Request: required.Request, Phase: Decision, Reason: "spoofed"},
		{Request: required.Request, Phase: Outcome, Reason: Completed, Parent: "bad-parent"},
		{Request: required.Request, Phase: Outcome, Reason: Completed, Requirements: []string{"bad requirement"}},
		{Request: required.Request, Phase: Outcome, Reason: Completed, Operands: []Operand{{ID: "bad id"}}},
	} {
		if r.Record(bad) != "" {
			t.Fatal("mandatory audit projection failed open")
		}
	}
	big := required
	big.Operands = []Operand{
		{Kind: "file", Role: "source", ID: "first", Relative: strings.Repeat("a", 600)},
		{Kind: "file", Role: "target", ID: "second", Relative: strings.Repeat("b", 600)},
	}
	if _, err := r.Require(t.Context(), big); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("oversized durable intent was admitted: %v", err)
	}
	if _, err := r.Require(t.Context(), required); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("intent acknowledged without writer: %v", err)
	}
	if batch := r.take(nil); len(batch) != 0 {
		t.Fatal("expired intent reached the writer")
	}
	r.Start()
	r.Record(Observation{Request: Reference{"scope", 6}, Phase: Outcome, Reason: Completed})
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.Record(required) != "" {
		t.Fatal("closed recorder accepted a new event")
	}
	if r.Health().Lost[High][intentTimeout] != 1 || r.Health().Lost[High][shutdown] != 1 {
		t.Fatalf("expected bounded loss causes: %+v", r.Health())
	}
	summary := false
	sink.mu.Lock()
	defer sink.mu.Unlock()
	for _, line := range sink.records {
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatal(err)
		}
		if e.Phase == Loss && e.Losses != nil && e.Losses[High][intentTimeout] == 1 {
			summary = true
		}
	}
	if !summary {
		t.Fatal("available sink did not report observed loss")
	}
}

type stalledSink struct {
	started chan struct{}
	release chan struct{}
}

func (s *stalledSink) Append(context.Context, [][]byte, bool) error {
	close(s.started)
	<-s.release
	return nil
}
func (*stalledSink) Maintain(context.Context) error { return nil }
func (*stalledSink) Close() error                   { return nil }

func TestRecorderRejectsCanceledInFlightIntent(t *testing.T) {
	sink := &stalledSink{started: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-sink.release:
		default:
			close(sink.release)
		}
	}()
	limits := recorderLimits()
	limits.IntentTimeout = 5 * time.Second
	r, err := NewRecorder(limits, "running", [32]byte{1}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Start()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := r.Require(ctx, Observation{Request: Reference{"running", 1}, Phase: Intent, Reason: Allowed})
		result <- err
	}()
	select {
	case <-sink.started:
	case <-time.After(limits.IntentTimeout):
		t.Fatal("required intent did not reach the sink")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("canceled intent returned %v", err)
		}
	case <-time.After(limits.IntentTimeout):
		t.Fatal("required intent waited for the stalled sink after cancellation")
	}
	// A late successful append must leave the completed refusal in force.
	close(sink.release)
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !r.Health().Available {
		t.Fatal("the late append should leave the store available")
	}
}

func TestRecorderBoundsShutdownWaitDuringNativeIO(t *testing.T) {
	sink := &stalledSink{started: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-sink.release:
		default:
			close(sink.release)
		}
	}()
	limits := recorderLimits()
	limits.BatchEvents = 1
	r, err := NewRecorder(limits, "running", [32]byte{1}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Start()
	r.Record(Observation{Request: Reference{"running", 1}, Phase: Outcome, Reason: Completed})
	select {
	case <-sink.started:
	case <-time.After(5 * time.Second):
		t.Fatal("writer did not reach the stalled sink")
	}
	wait, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if err := r.Close(wait); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("uninterruptible sink overrode host deadline: %v", err)
	}
	close(sink.release)
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestFailedLossNoticeRetainsCountersForRecovery(t *testing.T) {
	sink := &captureSink{unavailable: true}
	r, err := NewRecorder(recorderLimits(), "recovery", [32]byte{1}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(t.Context()) }()
	r.addLoss(Critical, pressure)
	r.setHealth(true, false)
	if err := r.writeLoss(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("failed notice returned %v", err)
	}
	if r.Health().Available || r.pending[Critical][pressure] != 1 {
		t.Fatal("failed notice cleared the pending loss record")
	}
	sink.unavailable = false
	if err := r.writeLoss(t.Context()); err != nil {
		t.Fatalf("recovered notice returned %v", err)
	}
	if r.pending[Critical][pressure] != 0 || r.Health().Lost[Critical][pressure] != 1 {
		t.Fatal("reported loss lost its cumulative health count")
	}
}

func TestProtectedIntentRefusalAndShutdownAccounting(t *testing.T) {
	limits := recorderLimits()
	limits.QueueEvents, limits.BatchEvents = 1, 1
	r, err := NewRecorder(limits, "queue", [32]byte{1}, &captureSink{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(t.Context()) }()
	ack := make(chan error, 1)
	intent := Observation{Request: Reference{"queue", 1}, Phase: Intent, Reason: Allowed}
	if id := r.record(intent, t.Context(), ack); id == "" {
		t.Fatal("protected fixture intent rejected")
	}
	if id := r.Record(Observation{Request: Reference{"queue", 2}, Phase: Outcome, Reason: Completed}); id != "" {
		t.Fatal("new record displaced the protected intent")
	}
	r.discard()
	if err := <-ack; !errors.Is(err, ErrUnavailable) {
		t.Fatalf("undelivered intent got an invalid shutdown result: %v", err)
	}
	health := r.Health()
	if health.Lost[Low][pressure] != 1 || health.Lost[Low][shutdown] != 1 {
		t.Fatalf("lost pressure or shutdown accounting: %+v", health)
	}
}

func TestFileStoreRotationAndSharedLimit(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4096, Retention: 24 * time.Hour}
	left, err := NewFileStore(root, "server", limits)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewFileStore(root, "server", limits)
	if err != nil {
		t.Fatal(err)
	}
	defer left.Close()
	defer right.Close()
	// This case exercises rotation and shared limits. Let the test runner
	// bound the complete native I/O sequence.
	ctx := t.Context()
	if err := left.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	for writer, store := range []*FileStore{left, right} {
		go func() {
			for i := range 100 {
				value := []byte("{\"writer\":" + strconv.Itoa(writer) + ",\"sequence\":" + strconv.Itoa(i) +
					",\"data\":\"" + string(bytes.Repeat([]byte{'a'}, 384)) + "\"}\n")
				if err := store.Append(ctx, [][]byte{value}, false); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	var total int64
	segments := 0
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if filepath.Ext(path) != ".jsonl" {
			return nil
		}
		segments++
		if info.Size() > limits.SegmentBytes {
			t.Errorf("segment exceeds bound: %d", info.Size())
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			if !json.Valid(scanner.Bytes()) {
				t.Error("corrupted JSONL record")
			}
		}
		return scanner.Err()
	}); err != nil {
		t.Fatal(err)
	}
	if total > limits.Bytes || segments < 2 {
		t.Fatalf("unexpected retained files: bytes=%d, segments=%d", total, segments)
	}
	mismatch, err := NewFileStore(root, "other-server", limits)
	if err != nil {
		t.Fatal(err)
	}
	defer mismatch.Close()
	if err := mismatch.Maintain(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("wrong store binding: %v", err)
	}
}

func TestFileStoreRejectsInvalidRecordSizesAndContinues(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4096, Retention: 24 * time.Hour}
	store, err := NewFileStore(root, "fixture", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	for _, record := range [][]byte{nil, bytes.Repeat([]byte{'x'}, int(limits.SegmentBytes))} {
		if err := store.Append(t.Context(), [][]byte{record}, true); !errors.Is(err, ErrLimits) {
			t.Fatalf("append with %d bytes = %v, want %v", len(record), err, ErrLimits)
		}
		if len(store.entries) != 0 {
			t.Fatal("rejected record created an audit segment")
		}
	}

	valid := []byte("{\"fixture\":true}\n")
	if err := store.Append(t.Context(), [][]byte{valid}, true); err != nil {
		t.Fatal(err)
	}
	if len(store.entries) != 1 {
		t.Fatalf("retained %d segments, want 1", len(store.entries))
	}
	data, err := os.ReadFile(filepath.Join(root, store.entries[0].name))
	if want := append(bytes.Clone(store.header), valid...); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("durable segment has %d bytes, want %d (%v)", len(data), len(want), err)
	}
}

func TestDurableBatchCannotPruneItsOwnUnconfirmedRecords(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 24 * time.Hour}
	store, err := NewFileStore(path, "durable-batch", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	clock := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return clock }

	batch := make([]record, 3)
	for i := range batch {
		prefix := `{"record":` + strconv.Itoa(i+1) + `,"data":"`
		suffix := "\"}\n"
		padding := int(limits.SegmentBytes) - len(store.header) - len(prefix) - len(suffix)
		batch[i] = record{data: []byte(prefix + strings.Repeat("x", padding) + suffix)}
	}
	confirmations := 0
	confirm := func() { confirmations++ }
	if err := store.appendRecords(t.Context(), batch, true, confirm); !errors.Is(err, ErrUnavailable) || confirmations != 0 {
		t.Fatalf("oversized durable batch = %v, confirmations = %d", err, confirmations)
	}
	if len(store.entries) != 2 {
		t.Fatalf("failed durable batch left %d segments, want 2", len(store.entries))
	}
	first := filepath.Join(path, store.entries[0].name)
	checkSegment := func(entry segment, row record) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(path, entry.name))
		if err != nil || !bytes.Equal(data, append(bytes.Clone(store.header), row.data...)) {
			t.Fatalf("segment %s differs from the original record: %v", entry.name, err)
		}
	}
	checkSegment(store.entries[0], batch[0])
	checkSegment(store.entries[1], batch[1])

	if err := store.appendRecords(t.Context(), batch[2:], true, confirm); err != nil || confirmations != 1 {
		t.Fatalf("next bounded append = %v, confirmations = %d", err, confirmations)
	}
	if _, err := os.Lstat(first); !errors.Is(err, os.ErrNotExist) || len(store.entries) != 2 {
		t.Fatalf("after bounded append: first segment = %v, segments = %d", err, len(store.entries))
	}
	checkSegment(store.entries[0], batch[1])
	checkSegment(store.entries[1], batch[2])
}

func TestFileStoreRebindsWhenAppendSizeCannotBeConfirmed(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 24 * time.Hour}
	writer, err := NewFileStore(path, "append-readback", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	clock := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	writer.now = func() time.Time { return clock }
	first := []byte("{\"record\":1}\n")
	unconfirmed := []byte("{\"record\":2}\n")
	last := []byte("{\"record\":3}\n")
	if err := writer.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	segment := filepath.Join(path, writer.name)
	err = writer.withLock(t.Context(), func() error {
		size, err := writer.selectSegment(recordDay(record{}, clock))
		if err != nil {
			return err
		}
		if _, err := writer.active.WriteAt(unconfirmed, size); err != nil {
			return err
		}
		if err := writer.active.Close(); err != nil {
			return err
		}
		return writer.finishAppend(nil, true)
	})
	wantError := os.ErrClosed
	if runtime.GOOS == "windows" {
		const invalidHandle syscall.Errno = 6
		wantError = invalidHandle
	}
	if !errors.Is(err, wantError) || writer.active != nil {
		t.Fatalf("append without confirmed size = %v, active = %t", err, writer.active != nil)
	}
	marker := make([]byte, 1)
	if _, err := writer.lock.ReadAt(marker, int64(len(writer.binding))); err != nil || marker[0] != 'D' {
		t.Fatalf("failed readback did not mark the inventory dirty: %q, %v", marker, err)
	}
	peer, err := NewFileStore(path, "append-readback", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	peer.now = func() time.Time { return clock }
	if err := peer.Append(t.Context(), [][]byte{last}, true); err != nil {
		t.Fatalf("peer could not rebind the dirty store: %v", err)
	}
	want := bytes.Join([][]byte{writer.header, first, unconfirmed, last}, nil)
	if data, err := os.ReadFile(segment); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("peer changed the retained prefix or lost a complete observed record: %v", err)
	}
	if _, err := peer.lock.ReadAt(marker, int64(len(peer.binding))); err != nil || marker[0] != 'C' {
		t.Fatalf("peer did not confirm the reconstructed inventory: %q, %v", marker, err)
	}
}

func TestFileStoreCancellationBeforeAppendWithholdsConfirmation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4096, Retention: 24 * time.Hour}
	store, err := NewFileStore(root, "cancellation", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store.now = func() time.Time {
		cancel()
		return time.Now()
	}
	confirmed := false
	confirm := func() { confirmed = true }
	records := []record{{data: []byte("{\"fixture\":true}\n")}}
	if err := store.appendRecords(ctx, records, true, confirm); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled append = %v", err)
	}
	if confirmed || len(store.entries) != 0 {
		t.Fatal("canceled append left evidence of a committed record")
	}

	store.now = time.Now
	if err := store.appendRecords(t.Context(), records, true, confirm); err != nil || !confirmed || len(store.entries) != 1 {
		t.Fatalf("recovered append = %v, confirmed = %t, retained segments = %d", err, confirmed, len(store.entries))
	}
}

func TestFileStoreRejectsUnrepresentableRetentionClock(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4096, Retention: 24 * time.Hour}
	store, err := NewFileStore(root, "clock", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	store.now = func() time.Time { return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }
	if err := store.Maintain(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("invalid retention clock during maintenance = %v", err)
	}
	line := [][]byte{[]byte("{\"fixture\":true}\n")}
	if err := store.Append(t.Context(), line, true); !errors.Is(err, ErrUnavailable) || len(store.entries) != 0 {
		t.Fatalf("invalid retention clock admitted a record: %v, retained segments = %d", err, len(store.entries))
	}
	store.now = time.Now
	if err := store.Append(t.Context(), line, true); err != nil || len(store.entries) != 1 {
		t.Fatalf("restored clock could not record durable evidence: %v, retained segments = %d", err, len(store.entries))
	}
}

func TestFileStoreDoesNotReplaceDamagedSegmentHeader(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 24 * time.Hour}
	store, err := NewFileStore(root, "segment-header", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return clock }
	if err := store.Append(t.Context(), [][]byte{[]byte("{\"record\":true}\n")}, true); err != nil {
		t.Fatal(err)
	}
	segment := filepath.Join(root, store.name)
	fragment := bytes.Clone(store.header[:len(store.header)-1])
	// A loss of the segment header leaves the existing file unproved.
	if err := store.active.Truncate(int64(len(fragment))); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(t.Context(), [][]byte{[]byte("{\"new\":true}\n")}, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("append to segment with an incomplete header = %v", err)
	}
	data, err := os.ReadFile(segment)
	if err != nil || !bytes.Equal(data, fragment) {
		t.Fatalf("append changed the damaged segment: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(segment)); err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(segment) {
		t.Fatalf("append replaced the damaged segment: %v, %v", entries, err)
	}
}

func TestFileStoreRetainsConfirmedRecordsWhenDailySequenceIsExhausted(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	const binding = "sequence-limit"
	limits := StoreLimits{Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour}
	store, err := NewFileStore(root, binding, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	store.now = now
	first := []byte("{\"record\":\"" + strings.Repeat("a", 3<<10) + "\"}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(root, store.name)
	last := filepath.Join(filepath.Dir(original), "audit-999999.jsonl")
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	// Reopen a day whose final valid segment has already been allocated.
	if err := os.Rename(original, last); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewFileStore(root, binding, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	reopened.now = now
	next := []byte("{\"record\":\"" + strings.Repeat("b", 3<<10) + "\"}\n")
	if err := reopened.Append(t.Context(), [][]byte{next}, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("append with exhausted sequence = %v", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(last)); err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(last) {
		t.Fatalf("exhausted sequence changed the day inventory: %v, %v", entries, err)
	}

	clock = clock.Add(24 * time.Hour)
	if err := reopened.Append(t.Context(), [][]byte{next}, true); err != nil {
		t.Fatalf("append on the next day: %v", err)
	}
	current := filepath.Join(root, filepath.FromSlash(clock.Format("2006/01/02")), "audit-000001.jsonl")
	for path, line := range map[string][]byte{last: first, current: next} {
		data, err := os.ReadFile(path)
		if want := append(bytes.Clone(reopened.header), line...); err != nil || !bytes.Equal(data, want) {
			t.Fatalf("unexpected retained segment contents at %s: %v", path, err)
		}
	}
}

func TestFileStoreRecoversAfterBlockedDayPartition(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "blocked-partition", StoreLimits{
		Bytes: 12 << 10, SegmentBytes: 4096, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return clock }
	first := []byte("{\"retained\":true}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(root, store.name)
	clock = clock.Add(24 * time.Hour)
	nextDay := filepath.Join(root, filepath.FromSlash(clock.Format("2006/01/02")))
	obstruction := []byte("partition is unavailable")
	if err := os.WriteFile(nextDay, obstruction, 0600); err != nil {
		t.Fatal(err)
	}
	next := []byte("{\"new\":true}\n")
	if err := store.Append(t.Context(), [][]byte{next}, true); err == nil {
		t.Fatal("append unexpectedly accepted an unusable day partition")
	}
	got, err := os.ReadFile(nextDay)
	if err != nil || !bytes.Equal(got, obstruction) {
		t.Fatalf("refused append changed the obstructing file: %v", err)
	}
	if err := os.Remove(nextDay); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(t.Context(), [][]byte{next}, true); err != nil {
		t.Fatalf("append after recovering the day partition: %v", err)
	}
	current := filepath.Join(root, store.name)
	if filepath.Dir(current) != nextDay {
		t.Fatalf("recovered append did not use the current partition: %s", current)
	}
	for path, line := range map[string][]byte{previous: first, current: next} {
		got, err := os.ReadFile(path)
		if want := append(bytes.Clone(store.header), line...); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("unexpected contents in %s: %v", path, err)
		}
	}
}

func TestFileStoreWaitsForUsableLeaseAndPreservesCoordinator(t *testing.T) {
	parent := t.TempDir()
	if err := makeOwnedStoreFixture(parent); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(parent, "audit")
	lease := filepath.Join(root, leaseName)
	if err := os.Mkdir(lease, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := NewFileStore(root, "lease-recovery", StoreLimits{
		Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	line := []byte("{\"retained\":true}\n")
	if err := store.Append(t.Context(), [][]byte{line}, true); err == nil {
		t.Fatal("append unexpectedly accepted a directory as the coordination lease")
	}
	coordinator := filepath.Join(root, lockName)
	before, err := os.Stat(coordinator)
	if err != nil || before.Size() != 0 {
		t.Fatalf("refused append changed the coordinator: %v", err)
	}
	if err := os.Remove(lease); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(t.Context(), [][]byte{line}, true); err != nil {
		t.Fatalf("append after recovering the lease: %v", err)
	}
	after, err := os.Stat(coordinator)
	if err != nil || !os.SameFile(before, after) || after.Size() == 0 {
		t.Fatalf("recovered append did not use the initial coordinator: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, store.name))
	if err != nil || !bytes.Equal(data, append(bytes.Clone(store.header), line...)) {
		t.Fatalf("recovered append did not store the record: %v", err)
	}
}

func TestFileStoreRejectsExpiredRecordWithoutPruning(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	retention := 48 * time.Hour
	store, err := NewFileStore(root, "expired-record", StoreLimits{
		Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: retention,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	clock := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return clock }
	original := []byte("{\"retained\":true}\n")
	if err := store.Append(t.Context(), [][]byte{original}, true); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(root, store.name)
	expired := record{data: []byte("{\"expired\":true}\n"), at: clock.Add(-retention)}
	confirmed := false
	err = store.appendRecords(t.Context(), []record{expired}, true, func() { confirmed = true })
	if !errors.Is(err, ErrUnavailable) || confirmed {
		t.Fatalf("append at retention boundary = %v, confirmed = %t", err, confirmed)
	}
	clock = clock.Add(retention - time.Minute)
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(active)
	if err != nil || !bytes.Equal(data, append(bytes.Clone(store.header), original...)) {
		t.Fatalf("record changed before retention cutoff: %v", err)
	}
	clock = clock.Add(time.Minute)
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(active); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired segment still present: %v", err)
	}
}

func TestFileStoreRefusesEmptyCoordinatorOverExistingHistory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	const binding = "missing-coordinator-state"
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour}
	store, err := NewFileStore(root, binding, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	line := []byte("{\"retained\":true}\n")
	if err := store.Append(t.Context(), [][]byte{line}, true); err != nil {
		t.Fatal(err)
	}
	segment := filepath.Join(root, store.name)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	coordinator := filepath.Join(root, lockName)
	if err := os.Truncate(coordinator, 0); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewFileStore(root, binding, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	confirmed := false
	err = reopened.appendRecords(t.Context(), []record{{data: []byte("{\"new\":true}\n")}}, true, func() { confirmed = true })
	if !errors.Is(err, ErrUnavailable) || confirmed {
		t.Fatalf("append without coordination state = %v, confirmed = %t", err, confirmed)
	}
	info, err := os.Stat(coordinator)
	if err != nil || info.Size() != 0 {
		t.Fatalf("store initialized an empty coordinator over earlier history: %v", err)
	}
	data, err := os.ReadFile(segment)
	if err != nil || !bytes.Equal(data, append(bytes.Clone(reopened.header), line...)) {
		t.Fatalf("refused append changed the previously retained record: %v", err)
	}
}

func TestFileStoreMaintenanceRequiresItsLastRetainedSegment(t *testing.T) {
	for _, replacement := range []bool{false, true} {
		name := "missing"
		if replacement {
			name = "replaced"
		}
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent, "audit")
			retention := 48 * time.Hour
			store, err := NewFileStore(root, "maintenance", StoreLimits{
				Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: retention,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			clock := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return clock }
			first, last := []byte("{\"older\":true}\n"), []byte("{\"latest\":true}\n")
			if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
				t.Fatal(err)
			}
			oldPath := filepath.Join(root, store.name)
			clock = clock.Add(24 * time.Hour)
			if err := store.Append(t.Context(), [][]byte{last}, true); err != nil {
				t.Fatal(err)
			}
			lastName := store.name
			lastPath := filepath.Join(root, lastName)
			saved := filepath.Join(parent, "saved.jsonl")
			store.closeActive()
			if err := os.Rename(lastPath, saved); err != nil {
				t.Fatal(err)
			}
			before := append(bytes.Clone(store.header), last...)
			if replacement {
				file, err := createStoreFile(store.root, lastName)
				if err != nil {
					t.Fatal(err)
				}
				_, writeErr := file.Write(before)
				if err := errors.Join(writeErr, file.Close()); err != nil {
					t.Fatal(err)
				}
			}
			clock = clock.Add(24 * time.Hour)
			wantError := os.ErrNotExist
			if replacement {
				wantError = ErrUnavailable
			}
			if err := store.Maintain(t.Context()); !errors.Is(err, wantError) {
				t.Fatalf("maintenance with %s segment = %v, want %v", name, err, wantError)
			}
			data, err := os.ReadFile(oldPath)
			if err != nil || !bytes.Equal(data, append(bytes.Clone(store.header), first...)) {
				t.Fatalf("refused maintenance changed the older segment: %v", err)
			}
			if replacement {
				data, err := os.ReadFile(lastPath)
				if err != nil || !bytes.Equal(data, before) {
					t.Fatalf("refused maintenance changed the replacement: %v", err)
				}
				if err := os.Remove(lastPath); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Rename(saved, lastPath); err != nil {
				t.Fatal(err)
			}
			if err := store.Maintain(t.Context()); err != nil {
				t.Fatalf("maintenance could not resume after restoring the segment: %v", err)
			}
			if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expired segment still present: %v", err)
			}
			data, err = os.ReadFile(lastPath)
			if err != nil || !bytes.Equal(data, before) {
				t.Fatalf("maintenance changed the restored segment: %v", err)
			}
		})
	}
}

func TestFileStoreRefusesLossOfObservedRetentionClock(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "retention-clock", StoreLimits{
		Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return clock }
	original := []byte("{\"retained\":true}\n")
	if err := store.Append(t.Context(), [][]byte{original}, true); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, store.name)
	offset := int64(len(store.binding) + epochSize)
	if err := store.lock.Truncate(offset); err != nil {
		t.Fatal(err)
	}
	next := []byte("{\"next\":true}\n")
	if err := store.Append(t.Context(), [][]byte{next}, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("append without the observed retention clock = %v", err)
	}
	before := append(bytes.Clone(store.header), original...)
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, before) {
		t.Fatalf("refused append changed retained audit data: %v", err)
	}
	if _, err := store.lock.WriteAt([]byte(clock.Format(clockFormat)), offset); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(t.Context(), [][]byte{next}, true); err != nil {
		t.Fatalf("append after recovering the persisted clock: %v", err)
	}
	data, err = os.ReadFile(path)
	if err != nil || !bytes.Equal(data, append(before, next...)) {
		t.Fatalf("recovered append did not preserve the record sequence: %v", err)
	}
}

func TestFileStoreRetainsLatestObservationWithinThePersistedMinute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(path, "observation-precision", StoreLimits{
		Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	minute := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	latest := minute.Add(51 * time.Second)
	clock := latest
	store.now = func() time.Time { return clock }
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	coordinator := filepath.Join(path, lockName)
	before, err := os.ReadFile(coordinator)
	if err != nil {
		t.Fatal(err)
	}
	clock = minute.Add(10 * time.Second)
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !store.seen.Equal(latest) || !store.clock.Equal(minute) {
		t.Fatalf("retention high water = %v and persisted minute = %v", store.seen, store.clock)
	}
	if after, err := os.ReadFile(coordinator); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("within-minute clock rollback changed the coordinator: %v", err)
	}
}

type lockWaitContext struct {
	context.Context
	once   sync.Once
	onWait func()
}

func (c *lockWaitContext) Done() <-chan struct{} {
	c.once.Do(c.onWait)
	return c.Context.Done()
}

func TestFileStoreWaitsForContestedCoordinatorAndResumes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour}
	first, err := NewFileStore(root, "lock-handoff", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	second, err := NewFileStore(root, "lock-handoff", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	record := []byte("{\"retained\":true}\n")
	if err := first.Append(t.Context(), [][]byte{record}, true); err != nil {
		t.Fatal(err)
	}
	if ok, err := lockFile(first.lock, true); err != nil || !ok {
		t.Fatalf("could not hold the initial coordinator lock: %v", err)
	}
	held := true
	defer func() {
		if held {
			unlockFile(first.lock)
		}
	}()
	deadline, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ctx := &lockWaitContext{Context: deadline, onWait: func() {
		unlockFile(first.lock)
		held = false
	}}
	invoked := false
	if err := second.withLock(ctx, func() error {
		invoked = true
		if held {
			t.Fatal("the second store entered before the first released the lock")
		}
		got, err := os.ReadFile(filepath.Join(root, first.name))
		if err != nil || !bytes.Equal(got, append(bytes.Clone(first.header), record...)) {
			t.Fatalf("coordinator handoff changed the prior audit record: %v", err)
		}
		return nil
	}); err != nil || !invoked {
		t.Fatalf("store did not resume after contention: %v", err)
	}
}

func TestNativeAuditWriteLossKeepsDurableReleaseCorrelation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 16 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour}
	holder, err := NewFileStore(root, "write-loss", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	if err := holder.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	store, err := NewFileStore(root, "write-loss", limits)
	if err != nil {
		t.Fatal(err)
	}
	recorder, err := NewRecorder(recorderLimits(), "fixture", [32]byte{42}, store, nil)
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	recorder.setHealth(true, true)

	observation := Observation{Request: Reference{"fixture", 7}, Phase: Decision, Reason: Allowed,
		Caller: "fixture-user", Operation: "filesystem.write", Variant: "default"}
	decision := recorder.Record(observation)
	if decision == "" {
		t.Fatal("decision was not queued")
	}
	if acquired, err := lockFile(holder.lock, true); err != nil || !acquired {
		t.Fatalf("hold native coordinator: %v", err)
	}
	contended := false
	func() {
		defer unlockFile(holder.lock)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		wait := &lockWaitContext{Context: ctx, onWait: func() {
			contended = true
			cancel()
		}}
		if err := recorder.write(wait, recorder.take(nil), nil); err == nil {
			t.Fatal("contended write reported success")
		}
	}()
	lossPriority := priority(observation)
	if health := recorder.Health(); !contended || health.Available || health.Lost[lossPriority][writeFailure] != 1 {
		t.Fatalf("native contention = %t, health after the Decision write = %+v", contended, health)
	}

	observation.Phase, observation.Parent = Intent, decision
	ack := make(chan error, 1)
	intent := recorder.record(observation, t.Context(), ack)
	if err := recorder.write(t.Context(), recorder.take(nil), nil); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ack:
		if err != nil || intent == "" {
			t.Fatalf("durable Intent after recovery = %q, %v", intent, err)
		}
	default:
		t.Fatal("durable Intent was left unconfirmed")
	}
	observation.Phase, observation.Reason, observation.Parent = Outcome, Cancelled, intent
	outcome := recorder.Record(observation)
	if err := recorder.write(t.Context(), recorder.take(nil), nil); err != nil {
		t.Fatal(err)
	}
	if health := recorder.Health(); outcome == "" || !health.Available || health.Lost[lossPriority][writeFailure] != 1 {
		t.Fatalf("health after recovery = %+v", health)
	}

	data, err := os.ReadFile(filepath.Join(root, store.name))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, store.header) {
		t.Fatal("native segment header changed")
	}
	var persisted []event
	for line := range bytes.SplitSeq(bytes.TrimSpace(data[len(store.header):]), []byte("\n")) {
		var got event
		if err := json.Unmarshal(line, &got); err != nil {
			t.Fatal(err)
		}
		persisted = append(persisted, got)
	}
	if len(persisted) != 3 {
		t.Fatalf("native segment contains %d events, want Intent, Loss and Outcome", len(persisted))
	}
	first, loss, last := persisted[0], persisted[1], persisted[2]
	if first.Phase != Intent || first.ID != intent || first.Parent != decision || first.Request == nil || *first.Request != observation.Request ||
		loss.Phase != Loss || loss.Losses == nil || (*loss.Losses)[lossPriority][writeFailure] != 1 ||
		last.Phase != Outcome || last.ID != outcome || last.Parent != intent || last.Reason != Cancelled ||
		last.Request == nil || *last.Request != observation.Request || first.Caller == "" || last.Caller != first.Caller {
		t.Fatal("native write loss broke the durable audit release chain")
	}
}

func TestFileStoreRetainsEarlierRecordsWhenPolicyChangeCannotBeAdmitted(t *testing.T) {
	for _, invalidClock := range []bool{false, true} {
		name := "foreign_entry"
		if invalidClock {
			name = "unrepresentable_clock"
		}
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "audit")
			const binding = "policy-readmission"
			beforeLimits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour}
			original, err := NewFileStore(root, binding, beforeLimits)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = original.Close() })
			clock := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
			original.now = func() time.Time { return clock }
			record := []byte("{\"retained\":true}\n")
			if err := original.Append(t.Context(), [][]byte{record}, true); err != nil {
				t.Fatal(err)
			}
			segment := filepath.Join(root, original.name)
			if err := original.Close(); err != nil {
				t.Fatal(err)
			}
			coordinator := filepath.Join(root, lockName)
			before, err := os.ReadFile(coordinator)
			if err != nil {
				t.Fatal(err)
			}
			nextLimits := beforeLimits
			nextLimits.Bytes += 4 << 10
			next, err := NewFileStore(root, binding, nextLimits)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = next.Close() })
			next.now = func() time.Time { return clock }
			obstruction := filepath.Join(root, "foreign.txt")
			if invalidClock {
				next.now = func() time.Time { return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }
			} else if err := os.WriteFile(obstruction, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := next.Maintain(t.Context()); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("unsafe policy change = %v", err)
			}
			if got, err := os.ReadFile(coordinator); err != nil || !bytes.Equal(got, before) {
				t.Fatalf("refused policy change rewrote the coordinator: %v", err)
			}
			if invalidClock {
				next.now = func() time.Time { return clock }
			} else {
				if got, err := os.ReadFile(obstruction); err != nil || string(got) != "keep" {
					t.Fatalf("refused policy change altered a foreign file: %q, %v", got, err)
				}
				if err := os.Remove(obstruction); err != nil {
					t.Fatal(err)
				}
			}
			if err := next.Maintain(t.Context()); err != nil {
				t.Fatalf("restored store could not adopt the bound policy: %v", err)
			}
			if got, err := os.ReadFile(coordinator); err != nil || !bytes.HasPrefix(got, next.binding) {
				t.Fatalf("the restored store did not persist the new policy: %v", err)
			}
			if got, err := os.ReadFile(segment); err != nil || !bytes.Equal(got, append(bytes.Clone(original.header), record...)) {
				t.Fatalf("policy change did not preserve the previous record: %v", err)
			}
		})
	}
}

func TestFileStoreKeepsAnOversizedPriorSegmentClosedAfterPolicyChange(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "audit")
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	limits := StoreLimits{Bytes: 64 << 10, SegmentBytes: 16 << 10, Retention: 24 * time.Hour}
	original, err := NewFileStore(root, "changed-segment-limit", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = original.Close() })
	original.now = func() time.Time { return clock }
	large := []byte("{\"record\":\"" + strings.Repeat("x", 5<<10) + "\"}\n")
	if err := original.Append(t.Context(), [][]byte{large}, true); err != nil {
		t.Fatal(err)
	}
	oldSegment := filepath.Join(root, original.name)
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}

	limits.SegmentBytes = 4 << 10
	current, err := NewFileStore(root, "changed-segment-limit", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = current.Close() })
	current.now = func() time.Time { return clock }
	line := []byte("{\"record\":\"after policy change\"}\n")
	if err := current.Append(t.Context(), [][]byte{line}, true); err != nil {
		t.Fatal(err)
	}
	newSegment := filepath.Join(root, current.name)
	if newSegment == oldSegment || filepath.Dir(newSegment) != filepath.Dir(oldSegment) ||
		filepath.Base(newSegment) != "audit-000002.jsonl" {
		t.Fatalf("smaller policy selected segment %q after %q", newSegment, oldSegment)
	}
	for _, segment := range []struct {
		path, record string
	}{
		{oldSegment, string(large)},
		{newSegment, string(line)},
	} {
		content, err := os.ReadFile(segment.path)
		if err != nil || string(content) != string(current.header)+segment.record {
			t.Errorf("confirmed record changed in %q: %v", filepath.Base(segment.path), err)
		}
	}
}

func TestNativeStoreCreationPreservesExistingSegmentAndRejectsMissingParent(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "create-admission", StoreLimits{
		Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 24 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	record := []byte("{\"confirmed\":true}\n")
	if err := store.Append(t.Context(), [][]byte{record}, true); err != nil {
		t.Fatal(err)
	}
	current := store.name
	missing := filepath.Join("2027", "01", "01", "audit-000001.jsonl")
	err = store.withLock(t.Context(), func() error {
		for _, check := range []struct {
			name string
			want error
		}{{current, os.ErrExist}, {missing, os.ErrNotExist}} {
			file, err := createStoreFile(store.root, check.name)
			if file != nil {
				_ = file.Close()
				t.Error("native creation unexpectedly returned a handle")
			}
			if !errors.Is(err, check.want) {
				t.Errorf("native creation of %q = %v, want %v", check.name, err, check.want)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "2027")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused creation made a new partition: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, current))
	if err != nil || !bytes.Equal(got, append(bytes.Clone(store.header), record...)) {
		t.Fatalf("refused creation changed the confirmed segment: %v", err)
	}
}

func TestFileStoreRejectsAnUnprovedSegmentDuringColdRebind(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	root := filepath.Join(parent, "audit")
	limits := StoreLimits{Bytes: 16 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour}
	newStore := func() *FileStore {
		store, err := NewFileStore(root, "cold-rebind", limits)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		store.now = func() time.Time { return time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC) }
		return store
	}
	original := newStore()
	line := []byte("{\"record\":1}\n")
	if err := original.Append(t.Context(), [][]byte{line}, true); err != nil {
		t.Fatal(err)
	}
	originalName := original.name
	unprovedName := filepath.Join(filepath.Dir(originalName), "audit-000002.jsonl")
	unproved := []byte("{\"v\":1,\"phase\":\"segment\",\"store\":\"different-fixture\"}\n")
	if err := original.withLock(t.Context(), func() error {
		file, err := createStoreFile(original.root, unprovedName)
		if err != nil {
			return err
		}
		_, writeErr := file.Write(unproved)
		return errors.Join(writeErr, file.Close())
	}); err != nil {
		t.Fatal(err)
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := newStore()
	next := []byte("{\"record\":2}\n")
	if err := reopened.Append(t.Context(), [][]byte{next}, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("cold rebind accepted an unproved segment: %v", err)
	}
	originalPath, unprovedPath := filepath.Join(root, originalName), filepath.Join(root, unprovedName)
	want := append(bytes.Clone(original.header), line...)
	for _, file := range []struct {
		path string
		data []byte
	}{{originalPath, want}, {unprovedPath, unproved}} {
		data, err := os.ReadFile(file.path)
		if err != nil || !bytes.Equal(data, file.data) {
			t.Errorf("refused rebind changed %q: %v", filepath.Base(file.path), err)
		}
	}
	if err := os.Rename(unprovedPath, filepath.Join(parent, "retained-fixture.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Append(t.Context(), [][]byte{next}, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(originalPath)
	if err != nil || !bytes.Equal(data, append(want, next...)) {
		t.Fatalf("recovered store did not preserve the full confirmed sequence: %v", err)
	}
}

func TestNativeAuditNamespaceRootCannotBeARecordSegment(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(path, "root-segment", StoreLimits{
		Bytes: 16 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	initial, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.withLock(t.Context(), func() error {
		file, err := createStoreFile(store.root, ".")
		if file != nil {
			_ = file.Close()
			t.Error("the native namespace handle was returned as a segment")
		}
		if err == nil {
			t.Error("the native namespace was admitted as a segment")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if actual, err := os.Stat(path); err != nil || !os.SameFile(initial, actual) || !actual.IsDir() {
		t.Fatalf("refused segment creation changed the bound store root: %v", err)
	}
	line := []byte("{\"confirmed\":true}\n")
	if err := store.Append(t.Context(), [][]byte{line}, true); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(path, store.name))
	if err != nil || !bytes.Equal(got, append(bytes.Clone(store.header), line...)) {
		t.Fatalf("store could not append after refusing the root operand: %v", err)
	}
}

func TestFileStoreRetentionBoundsFutureObservation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	const retention = 24 * time.Hour
	store, err := NewFileStore(root, "future-observation", StoreLimits{
		Bytes: 12 << 10, SegmentBytes: 4096, Retention: retention,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	day := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	clock := day.Add(time.Hour)
	store.now = func() time.Time { return clock }
	line := []byte("{\"fixture\":true}\n")
	future := record{data: line, at: day.Add(3 * retention)}
	if err := store.appendRecords(t.Context(), []record{future}, true, nil); err != nil {
		t.Fatal(err)
	}
	if len(store.entries) != 1 || !store.entries[0].day.Equal(day) {
		t.Fatalf("future observation was recorded outside the current partition: %+v", store.entries)
	}
	segment := filepath.Join(root, store.entries[0].name)

	clock = day.Add(retention - time.Second)
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(segment)
	if want := append(bytes.Clone(store.header), line...); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("confirmed record changed before its retention deadline: %v", err)
	}
	clock = clock.Add(time.Second)
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(segment); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("future observation extended record retention: %v", err)
	}
}

func TestFileStoreRefusesDamagedCoordinatorWithoutChangingAuditRecords(t *testing.T) {
	tests := []struct {
		name  string
		alter func(*FileStore) error
	}{
		{"incomplete binding", func(s *FileStore) error {
			return s.lock.Truncate(int64(len(s.binding) - 1))
		}},
		{"incomplete marker", func(s *FileStore) error {
			return s.lock.Truncate(int64(len(s.binding) + epochSize - 1))
		}},
		{"invalid retention timestamp", func(s *FileStore) error {
			_, err := s.lock.WriteAt([]byte("999999999999"), int64(len(s.binding)+epochSize))
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "audit")
			limits := StoreLimits{Bytes: 12 << 10, SegmentBytes: 4096, Retention: 24 * time.Hour}
			store, err := NewFileStore(root, "fixture", limits)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			if err := store.Append(t.Context(), [][]byte{[]byte("{\"retained\":true}\n")}, true); err != nil {
				t.Fatal(err)
			}
			segment := filepath.Join(root, store.name)
			before, err := os.ReadFile(segment)
			if err != nil {
				t.Fatal(err)
			}
			if err := test.alter(store); err != nil {
				t.Fatal(err)
			}
			if err := store.Append(t.Context(), [][]byte{[]byte("{\"unexpected\":true}\n")}, true); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("append with damaged coordination metadata = %v", err)
			}
			after, err := os.ReadFile(segment)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("refused append changed retained audit data: %v", err)
			}
		})
	}
}

func TestAuditRotationRefusesAnOccupiedSegmentSlot(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "occupied-slot", StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	first := []byte("{\"record\":\"" + strings.Repeat("a", 3<<10) + "\"}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	prior := filepath.Join(root, store.name)
	next := filepath.Join(filepath.Dir(prior), "audit-000002.jsonl")
	foreign := []byte("occupied segment slot\n")
	if err := os.WriteFile(next, foreign, 0o600); err != nil {
		t.Fatal(err)
	}
	nextLine := []byte("{\"record\":\"" + strings.Repeat("b", 3<<10) + "\"}\n")
	confirmed := false
	err = store.appendRecords(t.Context(), []record{{data: nextLine}}, true, func() { confirmed = true })
	if err == nil || confirmed {
		t.Fatalf("rotation to an occupied slot: err = %v, confirmed = %t", err, confirmed)
	}
	for _, file := range []struct {
		path string
		want []byte
	}{{prior, append(bytes.Clone(store.header), first...)}, {next, foreign}} {
		data, err := os.ReadFile(file.path)
		if err != nil || !bytes.Equal(data, file.want) {
			t.Fatalf("failed rotation changed %s: %v", filepath.Base(file.path), err)
		}
	}
	if err := os.Rename(next, filepath.Join(filepath.Dir(root), "retained-slot")); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(t.Context(), [][]byte{nextLine}, true); err != nil {
		t.Fatalf("rotation after clearing the occupied slot: %v", err)
	}
	if got, err := os.ReadFile(next); err != nil || !bytes.Equal(got, append(bytes.Clone(store.header), nextLine...)) {
		t.Fatalf("recovered rotation did not durably record the new entry: %v", err)
	}
}

func TestAuditStoreRejectsNonFileCoordinationNodes(t *testing.T) {
	t.Parallel()
	for _, node := range []string{lockName, leaseName} {
		t.Run(node, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "audit")
			if runtime.GOOS == "windows" {
				// Bind a private native store ACL before substituting a
				// coordination node. Inherited temp permissions are refused earlier.
				parent, err := os.OpenRoot(filepath.Dir(root))
				if err != nil {
					t.Fatal(err)
				}
				mkdirErr := makeStoreDirectory(parent, filepath.Base(root))
				if err := errors.Join(mkdirErr, parent.Close()); err != nil {
					t.Fatal(err)
				}
			}
			blocked := filepath.Join(root, node)
			if err := os.MkdirAll(blocked, 0o700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(blocked, "keep.txt")
			if err := os.WriteFile(marker, []byte("retain"), 0o600); err != nil {
				t.Fatal(err)
			}
			store, err := NewFileStore(root, "non-file-node", StoreLimits{
				Bytes: 12 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			line := []byte("{\"record\":true}\n")
			if err := store.Append(t.Context(), [][]byte{line}, true); err == nil {
				t.Fatal("append accepted a directory as a coordinator file")
			}
			if store.root != nil || store.lock != nil || store.lease != nil || store.active != nil {
				t.Fatal("refused binding published partially opened handles")
			}
			data, err := os.ReadFile(marker)
			if err != nil || string(data) != "retain" {
				t.Fatalf("failed binding changed the obstruction: %v", err)
			}
			if err := os.Rename(blocked, filepath.Join(filepath.Dir(root), "retained-node")); err != nil {
				t.Fatalf("failed binding left a live handle on the obstruction: %v", err)
			}
			if err := store.Append(t.Context(), [][]byte{line}, true); err != nil {
				t.Fatalf("append after installing valid coordination nodes: %v", err)
			}
		})
	}
}

func TestAuditRetentionRefusesAReplacementForAnOlderSegment(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	root := filepath.Join(parent, "audit")
	store, err := NewFileStore(root, "older-replacement", StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	oldLine := []byte("{\"record\":1}\n")
	if err := store.Append(t.Context(), [][]byte{oldLine}, true); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(root, store.name)
	now = now.Add(24 * time.Hour)
	newLine := []byte("{\"record\":2}\n")
	if err := store.Append(t.Context(), [][]byte{newLine}, true); err != nil {
		t.Fatal(err)
	}
	newest := filepath.Join(root, store.name)
	saved := filepath.Join(parent, "original-segment")
	if err := os.Rename(old, saved); err != nil {
		t.Fatal(err)
	}
	oldBytes := append(bytes.Clone(store.header), oldLine...)
	replacement := append(bytes.Clone(store.header), []byte("{\"record\":9}\n")...)
	if err := os.WriteFile(old, replacement, 0o600); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	if err := store.Maintain(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("maintenance after replacement of a non-final segment = %v", err)
	}
	for _, file := range []struct {
		path string
		want []byte
	}{{old, replacement}, {saved, oldBytes}, {newest, append(bytes.Clone(store.header), newLine...)}} {
		data, err := os.ReadFile(file.path)
		if err != nil || !bytes.Equal(data, file.want) {
			t.Fatalf("maintenance after a stale identity changed %s: %v", filepath.Base(file.path), err)
		}
	}
}

func TestAuditStoreCannotClaimAnotherServerBinding(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour}
	bound, err := NewFileStore(root, "first", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bound.Close() })
	line := []byte("{\"record\":1}\n")
	if err := bound.Append(t.Context(), [][]byte{line}, true); err != nil {
		t.Fatal(err)
	}
	segment := filepath.Join(root, bound.name)
	lock := filepath.Join(root, lockName)
	original, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	if err := bound.Close(); err != nil {
		t.Fatal(err)
	}

	foreign, err := NewFileStore(root, "other", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = foreign.Close() })
	if err := foreign.Append(t.Context(), [][]byte{[]byte("{\"record\":2}\n")}, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("append using a different server binding = %v", err)
	}
	if foreign.leased || foreign.active != nil {
		t.Fatal("foreign binding acquired a live store lease")
	}
	if data, err := os.ReadFile(lock); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("foreign binding changed the coordinator: %v", err)
	}
	if data, err := os.ReadFile(segment); err != nil || !bytes.Equal(data, append(bytes.Clone(bound.header), line...)) {
		t.Fatalf("foreign binding changed the retained segment: %v", err)
	}
	if err := bound.Maintain(t.Context()); err != nil {
		t.Fatalf("original server binding could not resume maintenance: %v", err)
	}
}

func TestLinuxAuditRetentionResumesAfterNativeRemovalRefusal(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("requires an ordinary Linux account")
	}
	expectNativeRetentionRemovalRefusal(t, os.ErrPermission, func(t *testing.T, segment string) func() {
		t.Helper()
		partition := filepath.Dir(segment)
		if err := os.Chmod(partition, 0o500); err != nil {
			t.Fatal(err)
		}
		release := func() {
			if err := os.Chmod(partition, 0o700); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Error(err)
			}
		}
		t.Cleanup(release)
		return release
	})
}

func expectNativeRetentionRemovalRefusal(t *testing.T, wantError error, blockRemoval func(*testing.T, string) func()) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "audit")
	const owner = "blocked-removal"
	limits := StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	}
	store, err := NewFileStore(root, owner, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	first := []byte("{\"record\":1}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	expired := filepath.Join(root, store.name)
	now = now.Add(24 * time.Hour)
	next := []byte("{\"record\":2}\n")
	if err := store.Append(t.Context(), [][]byte{next}, true); err != nil {
		t.Fatal(err)
	}
	retained := filepath.Join(root, store.name)
	release := blockRemoval(t, expired)
	now = now.Add(24 * time.Hour)
	if err := store.Maintain(t.Context()); !errors.Is(err, wantError) {
		t.Fatalf("maintenance with an expired segment protected from removal = %v", err)
	}
	if got, err := os.ReadFile(expired); err != nil || !bytes.Equal(got, append(bytes.Clone(store.header), first...)) {
		t.Fatalf("the refused removal changed the expired segment: %v", err)
	}
	coordinator := filepath.Join(root, lockName)
	boundPolicy, err := os.ReadFile(coordinator)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	limits.Bytes *= 2
	successor, err := NewFileStore(root, owner, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = successor.Close() })
	successor.now = func() time.Time { return now }
	if err := successor.Maintain(t.Context()); !errors.Is(err, wantError) {
		t.Fatalf("policy change with an expired segment protected from removal = %v", err)
	}
	if got, err := os.ReadFile(coordinator); err != nil || !bytes.Equal(got, boundPolicy) {
		t.Fatalf("refused retention published the changed policy or modified the coordinator: %v", err)
	}
	if got, err := os.ReadFile(expired); err != nil || !bytes.Equal(got, append(bytes.Clone(store.header), first...)) {
		t.Fatalf("refused policy change modified the expired segment: %v", err)
	}
	if err := successor.Close(); err != nil {
		t.Fatal(err)
	}

	release()
	if err := store.Maintain(t.Context()); err != nil {
		t.Fatalf("maintenance after the native refusal ended: %v", err)
	}
	if _, err := os.Stat(expired); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unblocked expired segment was not removed: %v", err)
	}
	if got, err := os.ReadFile(retained); err != nil || !bytes.Equal(got, append(bytes.Clone(store.header), next...)) {
		t.Fatalf("recovered retention changed the current segment: %v", err)
	}
}

func TestAuditRotationRefusesToCreateASegmentWithoutCoordinatorWriteAccess(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "rotation-coordinator", StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	first := []byte("{\"record\":1}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(root, store.name)
	lockPath := filepath.Join(root, lockName)
	before, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}

	future := now.Add(24 * time.Hour)
	next := []byte("{\"record\":2}\n")
	err = store.withLock(t.Context(), func() error {
		readOnly, err := os.Open(lockPath)
		if err != nil {
			t.Fatal(err)
		}
		// Keep the real writer lock while modeling a refused metadata write.
		writer := store.lock
		store.lock = readOnly
		defer func() {
			store.lock = writer
			_ = readOnly.Close()
		}()
		return store.rotate(future, future, int64(len(next)), nil)
	})
	if !errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.EBADF) {
		t.Fatalf("rotation with a read-only coordinator handle = %v", err)
	}
	if data, err := os.ReadFile(lockPath); err != nil || !bytes.Equal(data, before) {
		t.Fatalf("refused rotation changed the coordinator: %v", err)
	}
	partition := filepath.Join(root, filepath.FromSlash(future.Format("2006/01/02")))
	if _, err := os.Lstat(partition); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rotation created a partition without a dirty coordinator marker: %v", err)
	}
	if data, err := os.ReadFile(previous); err != nil || !bytes.Equal(data, append(bytes.Clone(store.header), first...)) {
		t.Fatalf("refused rotation modified the confirmed record: %v", err)
	}
	now = future
	if err := store.Append(t.Context(), [][]byte{next}, true); err != nil || filepath.Dir(filepath.Join(root, store.name)) != partition {
		t.Fatalf("writable coordinator could not resume rotation: %v", err)
	}
}

type appendObservationContext struct {
	context.Context
	observe func()
}

func TestAuditFirstAppendRequiresAWritableCoordinatorBeforePublishingBinding(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "initial-coordinator-write-proof", StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.open(); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(root, lockName)
	readOnly, err := os.Open(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	writer := store.lock
	acquired, err := lockFile(writer, true)
	if err != nil || !acquired {
		t.Fatalf("fixture cannot establish the native writer lease: %v", err)
	}
	err = func() error {
		defer unlockFile(writer)
		store.lock = readOnly
		defer func() { store.lock = writer }()
		return store.refresh()
	}()
	if !errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.EBADF) {
		t.Fatalf("read-only initial coordinator returned %v", err)
	}
	if data, err := os.ReadFile(lockPath); err != nil || len(data) != 0 || store.leased || store.active != nil {
		t.Fatalf("failed initialization published binding or segment state: bytes %d, lease %t, error %v",
			len(data), store.leased, err)
	}
	line := []byte("{\"record\":1}\n")
	if err := store.Append(t.Context(), [][]byte{line}, true); err != nil {
		t.Fatalf("append after recovering the writable initial coordinator: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, store.name)); err != nil ||
		!bytes.Equal(got, append(bytes.Clone(store.header), line...)) {
		t.Fatalf("first recovered append did not produce exactly one record: %v", err)
	}
}

func (c appendObservationContext) Err() error {
	c.observe()
	return c.Context.Err()
}

func TestAuditAppendReleasesTheNativeCoordinatorWhenCancelledAtAdmission(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "cancel-at-admission", StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	first, next := []byte("{\"record\":1}\n"), []byte("{\"record\":2}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	peer, err := os.OpenFile(filepath.Join(root, lockName), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	observedLock := false
	probe := appendObservationContext{Context: ctx, observe: func() {
		acquired, err := lockFile(peer, true)
		if err != nil {
			t.Fatal(err)
		}
		if acquired {
			unlockFile(peer)
			return
		}
		observedLock = true
		cancel()
	}}
	confirmed := false
	err = store.appendRecords(probe, []record{{data: next}}, true, func() { confirmed = true })
	if !errors.Is(err, context.Canceled) || !observedLock || confirmed {
		t.Fatalf("append after the coordinator was held: observed %t, confirmed %t, error %v", observedLock, confirmed, err)
	}
	segment := filepath.Join(root, store.name)
	want := append(bytes.Clone(store.header), first...)
	if got, err := os.ReadFile(segment); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("cancelled admission changed the confirmed segment: %v", err)
	}
	acquired, err := lockFile(peer, true)
	if err != nil || !acquired {
		t.Fatalf("cancelled admission retained the coordinator lock: %v", err)
	}
	unlockFile(peer)
	if err := store.Append(t.Context(), [][]byte{next}, true); err != nil {
		t.Fatalf("append after the coordinator was released: %v", err)
	}
	if got, err := os.ReadFile(segment); err != nil || !bytes.Equal(got, append(want, next...)) {
		t.Fatalf("retry failed to append exactly one record: %v", err)
	}
}

func TestAuditAppendCancelsAfterVerifiedSegmentOpenBeforeNativeWrite(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "cancel-before-native-write", StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	first, next := []byte("{\"record\":1}\n"), []byte("{\"record\":2}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	segment := filepath.Join(root, store.name)
	store.closeActive()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reopened := false
	probe := appendObservationContext{Context: ctx, observe: func() {
		if store.active != nil && filepath.Join(root, store.name) == segment {
			reopened = true
			cancel()
		}
	}}
	confirmed := false
	err = store.appendRecords(probe, []record{{data: next}}, true, func() { confirmed = true })
	if !reopened || confirmed || !errors.Is(err, context.Canceled) {
		t.Fatalf("append cancelled at the opened segment: reopened %t, confirmed %t, error %v", reopened, confirmed, err)
	}
	want := append(bytes.Clone(store.header), first...)
	if got, err := os.ReadFile(segment); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("cancelled append changed the verified segment: %v", err)
	}
	if err := store.Append(t.Context(), [][]byte{next}, true); err != nil {
		t.Fatalf("the next authorized append did not resume: %v", err)
	}
	if got, err := os.ReadFile(segment); err != nil || !bytes.Equal(got, append(want, next...)) {
		t.Fatalf("the resumed append did not add exactly one record: %v", err)
	}
}

func TestAuditPolicyTransitionWithholdsNewBindingWhenItsClockIsUnrepresentable(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	const binding = "policy-clock-transition"
	initial := StoreLimits{Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour}
	original, err := NewFileStore(root, binding, initial)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = original.Close() })
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	original.now = func() time.Time { return clock }
	first, next := []byte("{\"record\":1}\n"), []byte("{\"record\":2}\n")
	if err := original.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	lockPath, segment := filepath.Join(root, lockName), filepath.Join(root, original.name)
	marker, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	revised := initial
	revised.Bytes *= 2
	store, err := NewFileStore(root, binding, revised)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	store.now = func() time.Time { return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }
	confirmed := false
	err = store.appendRecords(t.Context(), []record{{data: next}}, true, func() { confirmed = true })
	if confirmed || !errors.Is(err, ErrUnavailable) || store.leased {
		t.Fatalf("unrepresentable retention clock published transition state: confirmed %t, lease %t, error %v",
			confirmed, store.leased, err)
	}
	if got, err := os.ReadFile(lockPath); err != nil || !bytes.Equal(got, marker) {
		t.Fatalf("failed transition changed the confirmed coordinator: %v", err)
	}
	want := append(bytes.Clone(original.header), first...)
	if got, err := os.ReadFile(segment); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("failed transition changed the retained record: %v", err)
	}
	if err := original.Append(t.Context(), [][]byte{next}, true); err != nil {
		t.Fatalf("failed transition prevented the original policy from appending: %v", err)
	}
	if got, err := os.ReadFile(segment); err != nil || !bytes.Equal(got, append(want, next...)) {
		t.Fatalf("original policy did not commit exactly one subsequent record: %v", err)
	}
}

func TestLinuxAuditAppendRefusesAReplacementStoreRoot(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("requires a native root handle that allows directory relocation")
	}
	parent := t.TempDir()
	root, retained := filepath.Join(parent, "audit"), filepath.Join(parent, "retained")
	store, err := NewFileStore(root, "root-relocation", StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	first, next := []byte("{\"record\":1}\n"), []byte("{\"record\":2}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, retained); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(t.Context(), [][]byte{next}, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("append accepted a replacement store directory: %v", err)
	}
	want := append(bytes.Clone(store.header), first...)
	if got, err := os.ReadFile(filepath.Join(retained, store.name)); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("append through a moved handle changed the retained segment: %v", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("append initialized the replacement directory: entries %v, error %v", entries, err)
	}
}

func TestAuditAppendWithholdsConfirmationWhenCancelledAfterNativeWrite(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "cancel-before-confirmation", StoreLimits{
		Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	store.now = func() time.Time { return time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC) }
	first, next := []byte("{\"record\":1}\n"), []byte("{\"record\":2}\n")
	if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
		t.Fatal(err)
	}
	want := append(bytes.Clone(store.header), first...)
	want = append(want, next...)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	observed := false
	probe := appendObservationContext{Context: ctx, observe: func() {
		if store.active == nil {
			return
		}
		if info, err := store.active.Stat(); err == nil && info.Size() == int64(len(want)) {
			observed = true
			cancel()
		}
	}}
	confirmed := false
	err = store.appendRecords(probe, []record{{data: next}}, true, func() { confirmed = true })
	if !errors.Is(err, context.Canceled) || !observed || confirmed {
		t.Fatalf("append after native write: observed %t, confirmed %t, error %v", observed, confirmed, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, store.name)); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("cancellation lost or rewrote appended bytes: %v", err)
	}
}

func TestAuditTailRepairRequiresAReadableSnapshotAndWritableHandle(t *testing.T) {
	t.Parallel()
	for _, readOnly := range []bool{false, true} {
		name := "snapshot shortened before native readback"
		if readOnly {
			name = "native handle cannot truncate a partial tail"
		}
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "audit")
			store, err := NewFileStore(root, "tail-repair-proof", StoreLimits{
				Bytes: 32 << 10, SegmentBytes: 4 << 10, Retention: 48 * time.Hour,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			store.now = func() time.Time { return time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC) }
			first, next := []byte("{\"record\":1}\n"), []byte("{\"record\":2}\n")
			if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, store.name)
			prefix := append(bytes.Clone(store.header), first...)
			partial := append(bytes.Clone(prefix), []byte("{\"partial\":")...)
			want := prefix
			err = store.withLock(t.Context(), func() error {
				active := store.active
				if _, err := active.WriteAt(partial[len(prefix):], int64(len(prefix))); err != nil {
					t.Fatal(err)
				}
				if readOnly {
					file, err := os.Open(path)
					if err != nil {
						t.Fatal(err)
					}
					store.active = file
					defer func() {
						store.active = active
						_ = file.Close()
					}()
					want = partial
				} else if err := active.Truncate(int64(len(prefix))); err != nil {
					t.Fatal(err)
				}
				_, err := store.recoverTail(int64(len(partial)))
				return err
			})
			if readOnly {
				var pathErr *os.PathError
				if !errors.As(err, &pathErr) || pathErr.Op != "truncate" {
					t.Fatalf("tail repair did not reach a refused native truncate: %v", err)
				}
			} else if !errors.Is(err, io.EOF) {
				t.Fatalf("tail repair accepted a stale captured length: %v", err)
			}
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) {
				t.Fatalf("refused repair changed the native bytes: %v", err)
			}
			if err := store.Append(t.Context(), [][]byte{next}, true); err != nil {
				t.Fatalf("rebound tail could not accept an append: %v", err)
			}
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, append(prefix, next...)) {
				t.Fatalf("recovered tail lost the confirmed prefix or the new record: %v", err)
			}
		})
	}
}

func TestAuditStoreRefusesRegularFileInDirectoryChain(t *testing.T) {
	t.Parallel()
	for _, level := range []string{"parent", "store"} {
		t.Run(level, func(t *testing.T) {
			base := t.TempDir()
			parent := filepath.Join(base, "parent")
			root := filepath.Join(parent, "audit")
			obstacle := parent
			if level == "store" {
				if err := os.Mkdir(parent, 0o700); err != nil {
					t.Fatal(err)
				}
				obstacle = root
			}
			const contents = "ordinary file"
			if err := os.WriteFile(obstacle, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			identity, err := os.Stat(obstacle)
			if err != nil {
				t.Fatal(err)
			}
			store, err := NewFileStore(root, "directory-chain", StoreLimits{32 << 10, 4 << 10, 48 * time.Hour})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			line := []byte("{\"record\":true}\n")
			confirmed := 0
			appendRecord := func() error {
				return store.appendRecords(t.Context(), []record{{data: line}}, true, func() { confirmed++ })
			}
			if err := appendRecord(); err == nil || confirmed != 0 || store.root != nil {
				t.Fatalf("blocked store acquired durable state: %v, confirmations = %d", err, confirmed)
			}
			if current, err := os.Stat(obstacle); err != nil || !os.SameFile(identity, current) {
				t.Fatalf("failed append replaced the obstructing file: %v", err)
			}
			if got, err := os.ReadFile(obstacle); err != nil || string(got) != contents {
				t.Fatalf("failed append changed the obstructing file: %v", err)
			}
			if err := os.Rename(obstacle, filepath.Join(base, "retained.txt")); err != nil {
				t.Fatal(err)
			}
			if level == "parent" {
				if err := os.Mkdir(parent, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := appendRecord(); err != nil || confirmed != 1 {
				t.Fatalf("append after restoring the directory chain = %v, confirmations = %d", err, confirmed)
			}
			if got, err := os.ReadFile(filepath.Join(root, store.name)); err != nil || !bytes.Equal(got, append(bytes.Clone(store.header), line...)) {
				t.Fatalf("recovered store did not preserve the confirmed record: %v", err)
			}
		})
	}
}

func TestAuditRetentionKeepsObservedMinuteWhenCoordinatorWriteFails(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(root, "retention-clock", StoreLimits{32 << 10, 4 << 10, 48 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 11, 25, 0, 0, 10, 0, time.UTC)
	store.now = func() time.Time { return now }
	line := []byte("{\"record\":true}\n")
	if err := store.Append(t.Context(), [][]byte{line}, true); err != nil {
		t.Fatal(err)
	}
	segmentPath := filepath.Join(root, store.name)
	coordinator := filepath.Join(root, lockName)
	before, err := os.ReadFile(coordinator)
	if err != nil {
		t.Fatal(err)
	}
	priorClock, priorSeen := store.clock, store.seen
	now = now.Add(2 * time.Minute)
	var observed time.Time
	err = store.withLock(t.Context(), func() error {
		readOnly, err := os.Open(coordinator)
		if err != nil {
			return err
		}
		writer := store.lock
		store.lock = readOnly
		defer func() {
			store.lock = writer
			_ = readOnly.Close()
		}()
		observed, err = store.retentionTime()
		return err
	})
	if (!errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.EBADF)) ||
		!observed.IsZero() || store.clock != priorClock || store.seen != priorSeen {
		t.Fatalf("unsaved retention observation advanced the clock: %v, %v, %v, %v", err, observed, store.clock, store.seen)
	}
	if got, err := os.ReadFile(coordinator); err != nil || !bytes.Equal(got, before) {
		t.Fatalf("refused observation changed the native coordinator: %v", err)
	}
	if err := store.Maintain(t.Context()); err != nil || store.clock != now.Truncate(time.Minute) || store.seen != now {
		t.Fatalf("writable coordinator could not persist the later observation: %v", err)
	}
	if got, err := os.ReadFile(segmentPath); err != nil || !bytes.Equal(got, append(bytes.Clone(store.header), line...)) {
		t.Fatalf("retention changed an unexpired confirmed segment: %v", err)
	}
}

func TestLinuxStoreCreationRefusesAnUnwritableParent(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("requires an ordinary Linux account")
	}
	parent := t.TempDir()
	root := filepath.Join(parent, "audit")
	marker := filepath.Join(parent, "ordinary.txt")
	if err := os.WriteFile(marker, []byte("retained"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(parent, 0o700); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	store, err := NewFileStore(root, "unwritable-parent", StoreLimits{12 << 10, 4 << 10, 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	line := []byte("{\"value\":1}\n")
	confirmations := 0
	appendLine := func() error {
		return store.appendRecords(t.Context(), []record{{data: line}}, true, func() { confirmations++ })
	}
	if err := appendLine(); !errors.Is(err, os.ErrPermission) || confirmations != 0 {
		t.Fatalf("append with a nonwritable parent: %v, confirmations = %d", err, confirmations)
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("audit root was created with an unwritable parent: %v", err)
	}
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := appendLine(); err != nil || confirmations != 1 {
		t.Fatalf("append after restoring the parent mode: %v, confirmations = %d", err, confirmations)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "retained" {
		t.Fatalf("native audit recovery changed an unrelated file: %v", err)
	}
}

func TestAuditAppendRequiresTheLastRetainedSegmentIdentity(t *testing.T) {
	for _, replacement := range []bool{false, true} {
		name := "missing last segment"
		if replacement {
			name = "owned replacement segment"
		}
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent, "audit")
			store, err := NewFileStore(root, "last-segment", StoreLimits{32 << 10, 4 << 10, 48 * time.Hour})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return clock }
			first, next := []byte("{\"record\":1}\n"), []byte("{\"record\":2}\n")
			if err := store.Append(t.Context(), [][]byte{first}, true); err != nil {
				t.Fatal(err)
			}
			segment := store.name
			selected := filepath.Join(root, segment)
			retained := filepath.Join(parent, "retained.jsonl")
			store.closeActive()
			if err := os.Rename(selected, retained); err != nil {
				t.Fatal(err)
			}
			foreign := append(bytes.Clone(store.header), []byte("{\"record\":3}\n")...)
			if replacement {
				file, err := createStoreFile(store.root, segment)
				if err != nil {
					t.Fatal(err)
				}
				_, writeErr := file.Write(foreign)
				if err := errors.Join(writeErr, file.Close()); err != nil {
					t.Fatal(err)
				}
			}
			confirmations := 0
			appendNext := func() error {
				return store.appendRecords(t.Context(), []record{{data: next}}, true, func() { confirmations++ })
			}
			want := os.ErrNotExist
			if replacement {
				want = ErrUnavailable
			}
			if err := appendNext(); !errors.Is(err, want) || confirmations != 0 {
				t.Fatalf("append on an unproved last segment: %v, confirmations = %d", err, confirmations)
			}
			original := append(bytes.Clone(store.header), first...)
			if data, err := os.ReadFile(retained); err != nil || !bytes.Equal(data, original) {
				t.Fatalf("refusal changed the confirmed original: %v", err)
			}
			if replacement {
				if data, err := os.ReadFile(selected); err != nil || !bytes.Equal(data, foreign) {
					t.Fatalf("refusal changed the replacement: %v", err)
				}
				if err := os.Remove(selected); err != nil {
					t.Fatal(err)
				}
			} else if _, err := os.Lstat(selected); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("refusal recreated the missing segment: %v", err)
			}
			if err := os.Rename(retained, selected); err != nil {
				t.Fatal(err)
			}
			if err := appendNext(); err != nil || confirmations != 1 {
				t.Fatalf("append after restoring the native segment identity: %v, confirmations = %d", err, confirmations)
			}
			if data, err := os.ReadFile(selected); err != nil || !bytes.Equal(data, append(original, next...)) {
				t.Fatalf("resumed append changed the retained record or lost the next record: %v", err)
			}
		})
	}
}

func TestAuditAppendWaitsForTheSharedPolicyLease(t *testing.T) {
	root := filepath.Join(t.TempDir(), "audit")
	limits := StoreLimits{32 << 10, 4 << 10, 48 * time.Hour}
	first, err := NewFileStore(root, "lease-owner", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	first.now = func() time.Time { return clock }
	oldLine, newLine := []byte("{\"record\":1}\n"), []byte("{\"record\":2}\n")
	if err := first.Append(t.Context(), [][]byte{oldLine}, true); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(root, first.name)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	lease, err := os.OpenFile(filepath.Join(root, leaseName), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	if held, err := lockFile(lease, true); !held || err != nil {
		t.Fatalf("fixture could not acquire the exclusive policy lease: %v", err)
	}
	peer, err := NewFileStore(root, "lease-owner", limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	peer.now = func() time.Time { return clock }
	confirmations := 0
	appendLine := func() error {
		return peer.appendRecords(t.Context(), []record{{data: newLine}}, true, func() { confirmations++ })
	}
	if err := appendLine(); !errors.Is(err, ErrUnavailable) || confirmations != 0 || peer.leased {
		t.Fatalf("append crossed an exclusive lease: %v, confirmations = %d", err, confirmations)
	}
	original := append(bytes.Clone(first.header), oldLine...)
	if data, err := os.ReadFile(selected); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("refused append changed the original segment: %v", err)
	}
	unlockFile(lease)
	if err := appendLine(); err != nil || confirmations != 1 || !peer.leased {
		t.Fatalf("append after shared lease admission: %v, confirmations = %d", err, confirmations)
	}
	if data, err := os.ReadFile(selected); err != nil || !bytes.Equal(data, append(original, newLine...)) {
		t.Fatalf("resumed writer lost or duplicated a record: %v", err)
	}
}
