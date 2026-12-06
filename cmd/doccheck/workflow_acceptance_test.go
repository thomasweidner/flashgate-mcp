package main

import (
	"strings"
	"testing"
)

func TestWorkflowAcceptanceFindsNewIncompleteOwners(t *testing.T) {
	const implementation = "### BL-317 workflow semantics\n"
	const trace = "[Foundation](implementation-contract.md#bl-317-workflow-semantics)\n"
	const foundation = "| BL-317 | Planned | Workflow semantics | **BL-317 FOUNDATION.** [Contract](implementation-contract.md#bl-317-workflow-semantics). |\n"
	const owner = "| BL-500 | Planned | Listing | **BL-317 DIRECT_CONSUMER.** Reuse ordered entry identity checks. Positive: accept the fixture listing. Negative: reject an equal-count substitution. Gate: native listing semantic test. |\n"
	const exempt = "| BL-501 | Planned | Text policy | **BL-317 NOT_APPLICABLE.** Reason: This contribution policy changes no observable runtime contract. |\n"
	const closed = "| BL-386 | Completed | Earlier fixture | Historical evidence. |\n"
	backlog := foundation + owner + exempt + closed
	if issues := checkWorkflowAcceptance(backlog, implementation, trace); len(issues) != 0 {
		t.Fatalf("valid bindings: %v", issues)
	}
	if issues := checkWorkflowAcceptance(foundation+strings.Replace(owner, "Planned", "Completed", 1)+exempt+closed, implementation, trace); len(issues) != 0 {
		t.Fatalf("subsequent completion with retained disposition: %v", issues)
	}
	for name, broken := range map[string]string{
		"missing new owner":        backlog + "| BL-513 | Planned | New native operation | acceptance |\n",
		"completed owner stripped": foundation + exempt + closed + "| BL-500 | Completed | Listing | Published. |\n",
		"new id already closed":    backlog + "| BL-387 | Completed | New operation | Published. |\n",
		"old id completed later":   backlog + "| BL-315 | Completed | Follow-up | Published. |\n",
		"nonhistorical rejected":   backlog + "| BL-513 | Rejected | New operation | Decision. |\n",
		"nonhistorical superseded": backlog + "| BL-513 | Superseded | New operation | Decision. |\n",
		"duplicate marker":         strings.Replace(backlog, "Gate: native", "**BL-317 NOT_APPLICABLE.** Gate: native", 1),
		"missing gate":             strings.Replace(backlog, " Gate: native listing semantic test.", "", 1),
		"copied detail":            backlog + strings.Replace(owner, "BL-500", "BL-513", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if len(checkWorkflowAcceptance(broken, implementation, trace)) == 0 {
				t.Fatal("incomplete workflow acceptance escaped doccheck")
			}
		})
	}
	if len(checkWorkflowAcceptance(backlog, implementation, "")) == 0 {
		t.Fatal("missing architecture trace escaped doccheck")
	}
}
