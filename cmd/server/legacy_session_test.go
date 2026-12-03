package main

import (
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

func legacySession(input io.Reader) io.Reader {
	return mcptest.LegacySession(input)
}

func afterLegacyHandshake(stdout []byte) ([]byte, error) {
	return mcptest.AfterLegacyHandshake(stdout)
}

func mcpOperationStdout(ctx context.Context, r *router.Router, input io.Reader, version string) ([]byte, error) {
	if version == revision.Stateless {
		return mcpReaderStdout(ctx, r, input)
	}
	data, err := mcpReaderStdout(ctx, r, legacySession(input))
	if err != nil {
		return nil, err
	}
	return afterLegacyHandshake(data)
}

func mcpOperationWire(t *testing.T, ctx context.Context, r *router.Router, input io.Reader, version string) map[string]json.RawMessage {
	t.Helper()
	stdout, err := mcpOperationStdout(ctx, r, input, version)
	if err != nil {
		t.Fatal(err)
	}
	return mcpResponses(t, stdout, 1)[0]
}
