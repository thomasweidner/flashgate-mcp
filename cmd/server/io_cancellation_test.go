package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

func TestFilesystemCancellationWireBeforeAuthorization(t *testing.T) {
	for _, version := range []string{protocol.ProtocolVersion, revision.Stateless} {
		t.Run(version, func(t *testing.T) { testFilesystemCancellationBeforeAuthorization(t, version) })
	}
}

func testFilesystemCancellationBeforeAuthorization(t *testing.T, version string) {
	t.Helper()
	registry, _, root := mcpEffectiveRegistry(t, false, 1024, fs.DefaultLimits(), version)
	call := tools.NewCallHandler(registry)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, finish := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer finish()
	for _, tt := range []struct {
		ctx      context.Context
		category string
	}{
		{canceled, "cancelled"},
		{expired, "timed_out"},
	} {
		t.Run(tt.category, func(t *testing.T) {
			// A canceled ingress cannot act as an oracle for catalog membership.
			for _, name := range []string{"write_file", "absent_tool"} {
				params, err := json.Marshal(map[string]any{
					"name": name, "arguments": map[string]string{"root_id": "work", "path": "target.txt", "content": "fixture"},
				})
				if err != nil {
					t.Fatal(err)
				}
				ctx := handlers.Context{Context: tt.ctx, ProtocolVersion: version}
				result, rpcErr := call.Handle(ctx, params)
				if rpcErr != nil {
					t.Fatalf("unexpected JSON-RPC error: %v", rpcErr)
				}
				wire, err := json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				got, err := mcptest.DecodeCallToolResult(wire)
				if err != nil || !got.IsError {
					t.Fatalf("expected a safe request failure: %s (%v)", wire, err)
				}
				receipt := got.TextContent.(map[string]any)
				if receipt["category"] != tt.category || len(receipt) != 2 {
					t.Fatalf("preauthorization error invented an effect or lost its cause: %v", receipt)
				}
			}
			if _, err := os.Stat(filepath.Join(root, "target.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("canceled request touched the destination", err)
			}
		})
	}
}
