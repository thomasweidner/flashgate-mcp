package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

func TestIOEffectErrorWireBound(t *testing.T) {
	tests := []struct {
		effect      fs.IOEffect
		failure     error
		category    string
		unavailable bool
	}{
		{fs.IONoEffect, fs.IOSourceChanged, "source_changed", false},
		{fs.IOPartial, fs.IOIncomplete, "incomplete_transfer", false},
		{fs.IOPartial, fs.IOWriteFailed, "write_failed", false},
		{fs.IOUncertain, fs.IOSourceChanged, "source_changed", false},
		{fs.IOUncertain, fs.IOReadFailed, "read_failed", false},
		{fs.IOUncertain, fs.IOOpenFailed, "open_failed", false},
		{fs.IOUncertain, fs.IOTruncateFailed, "truncate_failed", false},
		{fs.IOUncertain, fs.IOFinalizeFailed, "finalization_failed", false},
		{fs.IONoEffect, context.Canceled, "cancelled", false},
		{fs.IOPartial, context.DeadlineExceeded, "timed_out", false},
		{fs.IOUncertain, errors.New("private-cause-at-host-path"), "effect_uncertain", false},
		{fs.IOComplete, context.Canceled, "result_unavailable", true},
	}
	for _, tt := range tests {
		t.Run(tt.category+"/"+string(tt.effect), func(t *testing.T) {
			err := mapFilesystemError(fs.NewIOFailure(tt.effect, tt.unavailable, tt.failure))
			var projected *toolExecutionError
			if !errors.As(err, &projected) || string(projected.category) != tt.category || projected.effect != tt.effect {
				t.Fatalf("unexpected wire projection: %+v", projected)
			}
			wire, err := protocol.NewCallToolEffectErrorResultContext(t.Context(), string(projected.category), projected.message, string(projected.effect))
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(wire)
			if err != nil || len(data) > ioFailureBytes || !wire.IsError || len(wire.Content) != 1 ||
				len(wire.StructuredContent) != 0 || strings.Contains(string(data), "private-cause") {
				t.Fatalf("invalid wire result: %s (%v)", data, err)
			}
			var receipt map[string]string
			if err := json.Unmarshal([]byte(wire.Content[0].(protocol.TextContent).Text), &receipt); err != nil ||
				len(receipt) != 3 || receipt["effect"] != string(tt.effect) || receipt["category"] != tt.category || receipt["message"] == "" {
				t.Fatalf("invalid error receipt: %v (%v)", receipt, err)
			}
		})
	}
}

func TestIOFailureWireAdmissionPrecedesMutation(t *testing.T) {
	var admitted bool
	admit := func() error { admitted = true; return nil }
	tight := resource.WithResultLimit(t.Context(), int64(ioFailureBytes-1))
	if err := admitIOResult(tight, admit)(); !errors.Is(err, fs.ErrLimitExceeded) || admitted {
		t.Fatalf("effect admitted without complete wire allowance: %v", err)
	}
	exact := resource.WithResultLimit(t.Context(), int64(ioFailureBytes))
	if err := admitIOResult(exact, admit)(); err != nil || !admitted {
		t.Fatalf("exact wire allowance rejected: %v", err)
	}
}

func TestUnobservedFilesystemCancellationKeepsCause(t *testing.T) {
	for _, tt := range []struct {
		err      error
		category filesystemErrorCategory
	}{
		{context.Canceled, "cancelled"},
		{context.DeadlineExceeded, "timed_out"},
	} {
		var projected *toolExecutionError
		if !errors.As(mapFilesystemError(tt.err), &projected) || projected.category != tt.category || projected.effect != "" {
			t.Fatalf("unexpected projection for %v: %+v", tt.err, projected)
		}
	}
	unexpected := errors.New("internal diagnostic")
	if mapped := mapFilesystemError(unexpected); mapped != unexpected {
		t.Fatal("an internal failure was classified as a tool error")
	}
}
