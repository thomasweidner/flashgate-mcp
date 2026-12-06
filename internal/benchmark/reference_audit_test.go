package benchmark

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
)

func TestV2AuditQualifiesObservedOperation(t *testing.T) {
	expected := referenceAudit("filesystem.read", "small.txt")
	requests := []boundRequest{{}, {audit: expected}}
	value := semanticResult{PayloadBytes: 26}
	valid := fixtureAuditEvents("test-runtime", 2, 1, expected, value)
	observed := func() []semanticObservation {
		return []semanticObservation{{}, {Value: value}}
	}
	sample := observed()
	if err := qualifyAudit(valid, requests, sample); err != nil || len(sample[1].Value.Audit) != 3 {
		t.Fatalf("complete native evidence did not qualify: %v", err)
	}
	for name, damage := range map[string]func([]referenceAuditEvent) []referenceAuditEvent{
		"missing intent": func(events []referenceAuditEvent) []referenceAuditEvent {
			return append(events[:1], events[2:]...)
		},
		"misbound intent": func(events []referenceAuditEvent) []referenceAuditEvent {
			events[1].Backend = "different"
			return events
		},
		"native short read": func(events []referenceAuditEvent) []referenceAuditEvent {
			events[2].Counters = &audit.Counters{RequestedBytes: 10485760, ReadBytes: new(uint64(25))}
			return events
		},
		"same event id": func(events []referenceAuditEvent) []referenceAuditEvent {
			events[2].ID = events[1].ID
			return events
		},
		"wrong request across entire lifecycle": func(events []referenceAuditEvent) []referenceAuditEvent {
			for i := range events {
				events[i].Request.Request++
			}
			return events
		},
		"foreign caller": func(events []referenceAuditEvent) []referenceAuditEvent {
			events[1].Caller = "other"
			return events
		},
		"foreign effective identity": func(events []referenceAuditEvent) []referenceAuditEvent {
			events[2].Effective = "other"
			return events
		},
		"unexpected intent reason": func(events []referenceAuditEvent) []referenceAuditEvent {
			events[1].Reason = audit.Denied
			return events
		},
		"unbound parent": func(events []referenceAuditEvent) []referenceAuditEvent {
			events[0].Parent = "foreign:3"
			return events
		},
		"unexpected audit loss": func(events []referenceAuditEvent) []referenceAuditEvent {
			return append(events, referenceAuditEvent{Phase: audit.Loss})
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := qualifyAudit(damage(slices.Clone(valid)), requests, observed()); err == nil {
				t.Fatal("incomplete or incorrect native evidence qualified")
			}
		})
	}
}

func fixtureAuditEvents(runtime string, position, sequence int, expected auditExpectation, value semanticResult) []referenceAuditEvent {
	correlation := audit.Reference{Runtime: runtime, Request: uint64(position)}
	base := referenceAuditEvent{Version: 1, Request: correlation, Profile: "read", Caller: "opaque-principal",
		Origin: "inherited-stdio", Policy: "opaque-policy", Operation: expected.Operation, Variant: expected.Variant,
		Risk: 1, Requirements: []string{"files.read"}}
	root := audit.Operand{Kind: "filesystem", Role: "single", ID: expected.Root}
	decision := base
	decision.ID, decision.Phase, decision.Reason = audit.EventID(fmt.Sprintf("%s:%d", runtime, sequence)), audit.Decision, audit.Allowed
	decision.Operands = []audit.Operand{root}
	intent := base
	intent.ID, intent.Parent = audit.EventID(fmt.Sprintf("%s:%d", runtime, sequence+1)), decision.ID
	intent.Phase, intent.Reason, intent.Backend, intent.Effective = audit.Intent, audit.Allowed, expected.Backend, base.Caller
	root.Relative = expected.Operand
	intent.Operands = []audit.Operand{root}
	outcome := intent
	outcome.ID, outcome.Parent = audit.EventID(fmt.Sprintf("%s:%d", runtime, sequence+2)), intent.ID
	outcome.Phase, outcome.Reason = audit.Outcome, audit.Completed
	if expected.Operation == "filesystem.read" {
		outcome.Counters = &audit.Counters{RequestedBytes: 10485760, ReadBytes: &value.PayloadBytes}
	} else if value.Entries != 0 {
		outcome.Counters = &audit.Counters{Entries: value.Entries}
	}
	return []referenceAuditEvent{decision, intent, outcome}
}

func TestV2CorpusReadbackRejectsNativeEffectWithSameFileLength(t *testing.T) {
	files := referenceFiles(referenceCorpus{CorpusVersionV2, smallFileContent, 65536, 500, 10})
	fixture, err := createCorpus(files)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.remove() })
	if _, err := fixture.verifyReadOnly(files); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture.root, "small.txt"), []byte("OtherGate benchmark text.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.verifyReadOnly(files); err == nil {
		t.Fatal("fixture accepted an unexpected native effect with the same byte count")
	}
}
