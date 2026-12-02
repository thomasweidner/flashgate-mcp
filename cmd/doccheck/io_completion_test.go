package main

import (
	"strings"
	"testing"
)

func TestIOCompletionAcceptance(t *testing.T) {
	const trace = "**BL-378 direct I/O owners** BL-050\n**BL-378 indirect owners** BL-089\n**BL-378 validation owners** BL-036\n"
	const backlog = "| BL-050 | Planned | Edit | **BL-378 acceptance.** Use observed write bytes. Test success and a close failure. |\n" +
		"| BL-089 | Planned | Meter | **BL-378 acceptance.** Use observed counts. Verify zero and unavailable counts. |\n" +
		"| BL-036 | Planned | Validate | **BL-378 acceptance.** Exercise copy and write. Test complete and failed transfer. |\n"
	if got := checkIOCompletionAcceptance(trace, backlog); len(got) != 0 {
		t.Fatal(got)
	}
	for _, mutated := range []string{
		strings.Replace(backlog, "**BL-378 acceptance.**", "", 1),
		strings.Replace(backlog, "Use observed write bytes", "Use observed write bytes where available", 1),
		strings.Replace(backlog, " Test success and a close failure.", "", 1),
		backlog + "| BL-053 | Planned | Conditional | **BL-378 acceptance.** Use write. Check failures. |\n",
	} {
		if got := checkIOCompletionAcceptance(trace, mutated); len(got) == 0 {
			t.Fatalf("fragment admitted: %q", mutated)
		}
	}
}
