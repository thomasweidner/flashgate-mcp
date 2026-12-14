package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const taskHeader = "| ID | Status | Task | Scope and acceptance notes |"

var protocolDisposition = regexp.MustCompile(`\*\*BL-377 ([A-Z_]+)\.\*\*`)
var highestBacklogID = regexp.MustCompile(`^The highest assigned backlog identifier is ` + "`" + `BL-([0-9]+)` + "`" + `\.$`)

func checkProtocolAcceptance(backlog string) []finding {
	var findings []finding
	add := func(line int, detail string) {
		findings = append(findings, finding{Path: "BACKLOG.md", Line: line, Rule: "MCP_PROTOCOL_ACCEPTANCE", Detail: detail})
	}
	seen := map[int]bool{}
	notes := map[string]string{}
	inTasks := false
	highest, highestDeclarations := 0, 0
	for i, line := range policyLines(backlog) {
		if bound := highestBacklogID.FindStringSubmatch(line); bound != nil {
			highest, _ = strconv.Atoi(bound[1])
			highestDeclarations++
		}
		if line == taskHeader {
			inTasks = true
			continue
		}
		if !strings.HasPrefix(line, "|") {
			inTasks = false
			continue
		}
		fields := strings.SplitN(line, "|", 5)
		if len(fields) != 5 {
			continue
		}
		id := strings.TrimSpace(fields[1])
		if !adapterOwnerID.MatchString(id) {
			continue
		}
		num, _ := strconv.Atoi(strings.TrimPrefix(id, "BL-"))
		if !inTasks || num <= 0 || seen[num] {
			add(i+1, "Task row is outside the canonical schema or duplicates an ID: "+id)
		}
		seen[num] = true
		status := strings.Trim(strings.TrimSpace(fields[2]), "*")
		switch status {
		case "Planned", "In Progress", "Blocked":
		case "Completed", "Rejected", "Superseded":
			if !strings.Contains(fields[4], "**BL-377 ") {
				continue
			}
		default:
			add(i+1, "Unrecognized canonical task status for "+id)
			continue
		}

		body := fields[4]
		kind := protocolDisposition.FindStringSubmatch(body)
		if kind == nil || strings.Count(body, "**BL-377 ") != 1 {
			add(i+1, "Expected exactly one BL-377 disposition for "+id)
			continue
		}
		_, detail, _ := strings.Cut(body, kind[0])
		detail, _, _ = strings.Cut(detail, " **")
		detail = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(detail), "|"))
		if prior, exists := notes[detail]; exists {
			add(i+1, "BL-377 disposition duplicates "+prior+" for "+id)
		}
		notes[detail] = id
		switch kind[1] {
		case "NOT_APPLICABLE":
			reason, ok := strings.CutPrefix(detail, "Reason: ")
			if !ok || len(strings.Fields(reason)) < 6 || strings.Contains(detail, "Positive:") ||
				strings.Contains(detail, "Negative:") || strings.Contains(detail, "Gate:") {
				add(i+1, "Expected a specific inapplicability reason for "+id)
			}
		case "DIRECT_CONSUMER", "INDIRECT_CONSUMER", "VALIDATION_CONSUMER":
			if !validProtocolConsumer(detail) {
				add(i+1, "Expected a reuse binding, positive and negative acceptance, and the validating gate for "+id)
			}
		default:
			add(i+1, "Unrecognized BL-377 disposition for "+id)
		}
	}
	if highestDeclarations != 1 || highest < 1 || len(seen) != highest {
		add(0, "Highest assigned BL identifier does not match the canonical task inventory.")
	}
	for _, id := range slices.Sorted(maps.Keys(seen)) {
		if id <= 0 || id > highest {
			add(0, fmt.Sprintf("Canonical task number is outside the assigned series: %d", id))
		}
	}
	return findings
}

func validProtocolConsumer(detail string) bool {
	return validAcceptanceCases(detail, "Reuse ", 5)
}

func validAcceptanceCases(detail, requiredPrefix string, minimumScopeWords int) bool {
	reuse, cases, hasPositive := strings.Cut(detail, " Positive: ")
	positive, cases, hasNegative := strings.Cut(cases, " Negative: ")
	negative, gate, hasGate := strings.Cut(cases, " Gate: ")
	return strings.HasPrefix(reuse, requiredPrefix) && len(strings.Fields(reuse)) >= minimumScopeWords &&
		hasPositive && len(strings.Fields(positive)) >= 3 &&
		hasNegative && len(strings.Fields(negative)) >= 3 &&
		hasGate && len(strings.Fields(gate)) >= 3
}
