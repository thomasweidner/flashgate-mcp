package mcptest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

const legacyHandshake = `{"jsonrpc":"2.0","id":-1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}}` + "\n" +
	`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"

// LegacySession supplies the real protocol handshake before fixture traffic.
func LegacySession(input io.Reader) io.Reader {
	return io.MultiReader(strings.NewReader(legacyHandshake), input)
}

// AfterLegacyHandshake verifies negotiation before returning action responses.
func AfterLegacyHandshake(stdout []byte) ([]byte, error) {
	first, tail, found := bytes.Cut(stdout, []byte{'\n'})
	var received struct {
		ID     int
		Result struct{ ProtocolVersion string }
	}
	if !found || json.Unmarshal(first, &received) != nil || received.ID != -1 ||
		received.Result.ProtocolVersion != protocol.ProtocolVersion {
		return nil, errors.New("fixture legacy handshake did not succeed")
	}
	return tail, nil
}
