package execution

import (
	"errors"
	"testing"
)

func TestExecutionStrategy(t *testing.T) {
	tests := []struct {
		name        string
		strategy    Strategy
		safe        bool
		tasks       bool
		preferAsync bool
		mode        executionMode
		err         error
	}{
		{"default stays synchronous", 0, true, true, true, executeSynchronously, nil},
		{"unsafe synchronous", SyncOnly, false, true, true, 0, ErrUnsupported},
		{"optional without extension", AsyncOptional, true, false, true, executeSynchronously, nil},
		{"short optional operation", AsyncOptional, true, true, false, executeSynchronously, nil},
		{"long optional operation", AsyncOptional, true, true, true, executeAsynchronously, nil},
		{"optional without safe synchronous path", AsyncOptional, false, true, false, executeAsynchronously, nil},
		{"optional without either path", AsyncOptional, false, false, false, 0, ErrUnsupported},
		{"required without extension", AsyncRequired, true, false, false, 0, ErrUnsupported},
		{"required with extension", AsyncRequired, true, true, false, executeAsynchronously, nil},
		{"invalid declaration", 255, true, true, true, 0, ErrMismatch},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mode, err := test.strategy.selectExecution(test.safe, test.tasks, test.preferAsync)
			if mode != test.mode || !errors.Is(err, test.err) {
				t.Fatalf("selection = %d, %v; want %d, %v", mode, err, test.mode, test.err)
			}
		})
	}
}
