package main

import (
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

func TestNativeDirectoryEvidenceRequiresBothRevisions(t *testing.T) {
	first := nativeDirectoryTest + "/" + protocol.ProtocolVersion
	second := nativeDirectoryTest + "/" + revision.Stateless
	event := func(action, test string) string { return fixtureEvent(serverPackage, action, test) }
	start := event("start", "")
	end := event("pass", "")
	stream := start + event("run", nativeDirectoryTest) +
		event("run", first) + event("pass", first) +
		event("run", second) + event("pass", second) +
		event("pass", nativeDirectoryTest) + end
	if err := nativeDirectoryResults([]byte(stream)); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		start + end,
		strings.ReplaceAll(stream, event("run", second)+event("pass", second), ""),
		strings.ReplaceAll(stream, event("pass", second), event("skip", second)),
		strings.ReplaceAll(stream, second, nativeDirectoryTest+"/unexpected-revision"),
	} {
		if err := nativeDirectoryResults([]byte(invalid)); err == nil {
			t.Fatal("invalid large native evidence was accepted")
		}
	}
}
