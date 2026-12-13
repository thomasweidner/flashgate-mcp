package main

import (
	"slices"
	"strings"
)

const (
	skillFoundation = "**BL-350 foundation.**"
	skillAcceptance = "**BL-350 acceptance.**"
	skillExemption  = "**BL-350 not applicable.**"
	skillBinding    = "implementation-contract.md#bl-350-agent-skill-and-offline-management"
)

func checkSkillAcceptance(backlog string) []finding {
	var findings []finding
	add := func(line int, detail string) {
		findings = append(findings, finding{Path: "BACKLOG.md", Line: line, Rule: "SKILL_ACCEPTANCE", Detail: detail})
	}
	foundations := 0
	notes := make(map[string]string)
	for lineNumber, line := range policyLines(backlog) {
		fields := strings.SplitN(line, "|", 5)
		if len(fields) != 5 || fields[0] != "" {
			continue
		}
		id := strings.TrimSpace(fields[1])
		if !adapterOwnerID.MatchString(id) {
			continue
		}
		status := strings.Trim(strings.TrimSpace(fields[2]), "*")
		body := fields[4]
		count := strings.Count(body, "**BL-350 ")
		if id == "BL-350" {
			foundations++
			if count != 1 || !strings.Contains(body, skillFoundation) || !strings.Contains(body, skillBinding) {
				add(lineNumber+1, "Bind the unique BL-350 foundation to its implementation contract.")
			}
			continue
		}
		// At the BL-350 cutover (BACKLOG blob 26984a21dac697d93316e3434ff91633de8c6862),
		// all previously completed owners match the BL-216 historical set plus BL-216.
		// Closing a later owner cannot add an exemption.
		_, historical := slices.BinarySearch(instructionHistoricalOwners, id)
		if (historical || id == "BL-216") && status == "Completed" && count == 0 {
			continue
		}
		if count != 1 {
			add(lineNumber+1, "Expected one BL-350 disposition for "+id+".")
			continue
		}
		_, detail, applicable := strings.Cut(body, skillAcceptance)
		if !applicable {
			_, detail, _ = strings.Cut(body, skillExemption)
		}
		detail, _, _ = strings.Cut(detail, " **")
		detail = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(detail), "|"))
		if prior, exists := notes[detail]; exists {
			add(lineNumber+1, "BL-350 disposition duplicates "+prior+" for "+id+".")
		}
		notes[detail] = id
		if applicable {
			if !validAcceptanceCases(detail, "Update ", 4) && !validProtocolConsumer(detail) {
				add(lineNumber+1, "Name affected skill guidance, a concrete positive and negative case, and an executable gate for "+id+".")
			}
			continue
		}
		reason, ok := strings.CutPrefix(detail, "Reason: ")
		if !ok || len(strings.Fields(reason)) < 6 || id == "BL-306" || id == "BL-315" {
			add(lineNumber+1, "Document actual BL-350 inapplicability or add the required skill closure acceptance for "+id+".")
		}
	}
	if foundations != 1 {
		add(0, "Expected exactly one BL-350 foundation row.")
	}
	return findings
}
