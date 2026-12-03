package main

import (
	"strings"
	"testing"
)

func TestProtocolAcceptanceTracksCanonicalTaskStatuses(t *testing.T) {
	const consumer = "**BL-377 DIRECT_CONSUMER.** Reuse strict JSON at sample ingress. Positive: accept a valid sample. Negative: reject nested duplicate fields. Gate: native sample wire tests."
	const exempt = "**BL-377 NOT_APPLICABLE.** Reason: The conduct policy governs community behavior without parsing runtime data."
	const task1 = "| BL-001 | Completed | Prior | Historical closure. |"
	const task2 = "| BL-002 | **Planned** | Sample | " + consumer + " |"
	const task3 = "| BL-003 | **Blocked** | Conduct | " + exempt + " |"
	const header = taskHeader + "\n|---|---|---|---|\n"
	const highest = "\n\nThe highest assigned backlog identifier is `BL-003`.\n"
	baseline := header + strings.Join([]string{task1, task2, task3}, "\n") + highest
	if got := checkProtocolAcceptance(baseline); len(got) != 0 {
		t.Fatal(got)
	}
	mutations := map[string]string{
		"missing":            strings.Replace(baseline, consumer, "No acceptance.", 1),
		"same twice":         strings.Replace(baseline, consumer, consumer+" "+consumer, 1),
		"contradictory":      strings.Replace(baseline, consumer, consumer+" "+exempt, 1),
		"unknown kind":       strings.Replace(baseline, "DIRECT_CONSUMER", "SKIP", 1),
		"empty reason":       strings.Replace(baseline, exempt, "**BL-377 NOT_APPLICABLE.** Reason: None.", 1),
		"missing negative":   strings.Replace(baseline, " Negative: reject nested duplicate fields.", "", 1),
		"missing gate":       strings.Replace(baseline, " Gate: native sample wire tests.", "", 1),
		"invalid status":     strings.Replace(baseline, "Blocked", "Maybe", 1),
		"duplicate ID":       strings.Replace(baseline, task3, task3+"\n"+task3, 1),
		"missing ID":         strings.Replace(baseline, task1+"\n", "", 1),
		"uncanonical header": strings.Replace(baseline, taskHeader, "| ID | Status | Task | Acceptance |", 1),
		"duplicated reason":  strings.Replace(baseline, consumer, exempt, 1),
	}
	for name, changed := range mutations {
		t.Run(name, func(t *testing.T) {
			if got := checkProtocolAcceptance(changed); len(got) == 0 {
				t.Fatal("invalid task catalog admitted")
			}
		})
	}
}

func TestProtocolAcceptanceAcrossStatusTransitions(t *testing.T) {
	const consumer = "**BL-377 DIRECT_CONSUMER.** Reuse strict JSON at sample ingress. Positive: accept a valid sample. Negative: reject nested duplicate fields. Gate: native sample wire tests."
	const start = taskHeader + "\n|---|---|---|---|\n| BL-001 | "
	const finish = " |\n\nThe highest assigned backlog identifier is `BL-001`.\n"
	for _, status := range []struct {
		cell   string
		active bool
	}{
		{"**Planned**", true}, {"**In Progress**", true}, {"**Blocked**", true},
		{"Completed", false}, {"Rejected", false}, {"Superseded", false},
	} {
		t.Run(status.cell, func(t *testing.T) {
			row := start + status.cell + " | Fixture | "
			if got := checkProtocolAcceptance(row + consumer + finish); len(got) != 0 {
				t.Fatalf("valid disposition lost across transition: %v", got)
			}
			if got := checkProtocolAcceptance(row + "Historical decision." + finish); (len(got) != 0) != status.active {
				t.Fatalf("wrong requirement for a missing disposition: %v", got)
			}
			if got := checkProtocolAcceptance(row + strings.Replace(consumer, " Gate: native sample wire tests.", "", 1) + finish); len(got) == 0 {
				t.Fatal("malformed retained disposition accepted")
			}
			if got := checkProtocolAcceptance(row + consumer + " " + consumer + finish); len(got) == 0 {
				t.Fatal("duplicated retained disposition accepted")
			}
		})
	}
	if got := checkProtocolAcceptance(start + "Cancelled | Fixture | " + consumer + finish); len(got) == 0 {
		t.Fatal("noncanonical lifecycle status accepted")
	}
}
