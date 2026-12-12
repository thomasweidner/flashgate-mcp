package main

import (
	"strings"
	"testing"
)

func TestInstructionAcceptance(t *testing.T) {
	const implementation = "### BL-216 server instructions\n"
	const foundation = "| BL-216 | Completed | Instructions | **BL-216 FOUNDATION.** " + instructionFoundationAnchor + " |\n"
	const historical = "| BL-382 | Completed | Tool selection | Historical acceptance |\n"
	const consumer = "**BL-216 DIRECT_CONSUMER.** Reuse the effective catalog for paginated directory advice. Positive: Describe the admitted cursor. Negative: Omit unsupported continuation advice. Gate: Run the directory entry fixture. "
	row := "| BL-400 | Completed | Directory listing | " + consumer + "|\n"
	if got := checkInstructionAcceptance(foundation+historical+row, implementation, instructionFoundationAnchor); len(got) != 0 {
		t.Fatalf("valid bindings: %v", got)
	}
	cases := map[string]string{
		"missing after completion": strings.Replace(row, consumer, "", 1),
		"duplicate marker":         strings.Replace(row, consumer, consumer+consumer, 1),
		"duplicate acceptance":     row + strings.Replace(row, "BL-400", "BL-401", 1),
		"wrong foundation":         strings.Replace(row, "DIRECT_CONSUMER", "FOUNDATION", 1),
		"generic":                  strings.Replace(row, consumer, "**BL-216 DIRECT_CONSUMER.** Covered.", 1),
	}
	for name, broken := range cases {
		t.Run(name, func(t *testing.T) {
			if findings := checkInstructionAcceptance(foundation+historical+broken, implementation, instructionFoundationAnchor); len(findings) == 0 {
				t.Fatal("invalid binding accepted")
			}
		})
	}
}
