package mcptest

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestWorkflowWithOwnerDefinedResult(t *testing.T) {
	type outcome struct {
		orderedIDs []string
		effect     bool
	}

	id := OperationIdentity{
		Method: "example/result", Variant: "bounded", Operand: "synthetic",
		Revision: "2025-11-25", Profile: "read", Transport: "stdio",
		Route: "direct", Backend: "fixture",
	}
	digest := strings.Repeat("a", 64)
	wantedIDs := []string{"fixture-2", "fixture-1"}
	expected := OperationExpectation[outcome]{
		Identity: id, RequestSHA256: digest,
		CheckResult: func(got outcome) error {
			if got.effect || !slices.Equal(got.orderedIDs, wantedIDs) {
				return errors.New("expected the ordered identities without a native effect")
			}
			return nil
		},
	}
	observation := OperationObservation[outcome]{Position: 1, Identity: id, RequestSHA256: digest,
		Value: outcome{orderedIDs: []string{"fixture-2", "fixture-1"}},
	}
	if err := CheckWorkflow([]OperationExpectation[outcome]{expected}, []OperationObservation[outcome]{observation}); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name   string
		change func(*OperationExpectation[outcome], *OperationObservation[outcome])
	}{
		{"wrong backend", func(_ *OperationExpectation[outcome], got *OperationObservation[outcome]) {
			got.Identity.Backend = "different"
		}},
		{"wrong ordered position", func(_ *OperationExpectation[outcome], got *OperationObservation[outcome]) {
			got.Position = 2
		}},
		{"wrong request", func(_ *OperationExpectation[outcome], got *OperationObservation[outcome]) {
			got.RequestSHA256 = strings.Repeat("b", 64)
		}},
		{"same count, wrong order", func(_ *OperationExpectation[outcome], got *OperationObservation[outcome]) {
			got.Value.orderedIDs = []string{"fixture-1", "fixture-2"}
		}},
		{"same count, duplicated ID", func(_ *OperationExpectation[outcome], got *OperationObservation[outcome]) {
			got.Value.orderedIDs = []string{"fixture-2", "fixture-2"}
		}},
		{"unexpected native effect", func(_ *OperationExpectation[outcome], got *OperationObservation[outcome]) {
			got.Value.effect = true
		}},
		{"unbound result check", func(want *OperationExpectation[outcome], _ *OperationObservation[outcome]) {
			want.CheckResult = nil
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want, got := expected, observation
			tt.change(&want, &got)
			if err := CheckWorkflow([]OperationExpectation[outcome]{want}, []OperationObservation[outcome]{got}); err == nil {
				t.Fatal("incomplete or incorrect evidence qualified")
			}
		})
	}
	for _, got := range [][]OperationObservation[outcome]{nil, {observation, observation}} {
		if err := CheckWorkflow([]OperationExpectation[outcome]{expected}, got); err == nil {
			t.Fatal("accepted an incorrect observation count")
		}
	}
}
