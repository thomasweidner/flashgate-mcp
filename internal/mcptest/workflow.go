package mcptest

import (
	"encoding/hex"
	"errors"
	"fmt"
)

// OperationIdentity binds a check to the operation, operand and execution scope.
// The owner decides which variant and operand labels its fixture needs.
type OperationIdentity struct {
	Method    string `json:"method"`
	Tool      string `json:"tool,omitempty"`
	Variant   string `json:"variant,omitempty"`
	Operand   string `json:"operand,omitempty"`
	Revision  string `json:"revision"`
	Profile   string `json:"profile"`
	Transport string `json:"transport"`
	Route     string `json:"route"`
	Backend   string `json:"backend"`
}

// OperationObservation holds a result projection derived by the owner from the
// observed response and any applicable native, audit or lifecycle evidence.
type OperationObservation[T any] struct {
	Position      int               `json:"position"`
	Identity      OperationIdentity `json:"identity"`
	RequestSHA256 string            `json:"request_sha256"`
	Value         T                 `json:"value"`
}

// OperationExpectation supplies independent request identity and a typed result
// check. It can use fixture bytes, expected state transitions or native effects
// and does not receive the request's reported metrics as an oracle.
type OperationExpectation[T any] struct {
	Identity      OperationIdentity
	RequestSHA256 string
	CheckResult   func(T) error
}

// CheckOperation binds one observation to its expected ordered request before
// applying the operation owner's result check.
func CheckOperation[T any](position int, want OperationExpectation[T], got OperationObservation[T]) error {
	if position < 1 || got.Position != position {
		return fmt.Errorf("operation position %d, want %d", got.Position, position)
	}
	id := want.Identity
	if id.Method == "" || id.Revision == "" || id.Profile == "" || id.Transport == "" || id.Route == "" || id.Backend == "" ||
		(id.Method == "tools/call" && id.Tool == "") {
		return errors.New("operation expectation lacks an execution identity")
	}
	if got.Identity != id {
		return errors.New("observed operation or execution scope differs from expectation")
	}
	if len(want.RequestSHA256) != 64 || got.RequestSHA256 != want.RequestSHA256 {
		return errors.New("observed request differs from the independently bound request")
	}
	if _, err := hex.DecodeString(want.RequestSHA256); err != nil {
		return errors.New("operation expectation has an invalid request digest")
	}
	if want.CheckResult == nil {
		return errors.New("operation expectation lacks a result check")
	}
	return want.CheckResult(got.Value)
}

// CheckWorkflow requires an observation at each expected position. Missing,
// repeated or additional operations cannot qualify as a complete workflow.
func CheckWorkflow[T any](want []OperationExpectation[T], got []OperationObservation[T]) error {
	if len(want) == 0 || len(got) != len(want) {
		return fmt.Errorf("workflow has %d observations for %d expected operations", len(got), len(want))
	}
	for i, expected := range want {
		if err := CheckOperation(i+1, expected, got[i]); err != nil {
			return fmt.Errorf("workflow operation %d: %w", i+1, err)
		}
	}
	return nil
}
