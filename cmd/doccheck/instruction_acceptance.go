package main

import (
	"regexp"
	"slices"
	"strings"
)

const instructionFoundationAnchor = "implementation-contract.md#bl-216-server-instructions"

var instructionDisposition = regexp.MustCompile(`\*\*BL-216 ([A-Z_]+)\.\*\*`)

// Owners already Completed at the BL-216 cutover (the BACKLOG.md blob at
// ad65826c8cb4e14b3fb602c88659f75294b287ef). Later closure never adds an exemption.
var instructionHistoricalOwners = strings.Fields(`
BL-001 BL-002 BL-003 BL-004 BL-005 BL-006 BL-007 BL-008 BL-009 BL-010 BL-011 BL-012
BL-013 BL-014 BL-015 BL-016 BL-017 BL-018 BL-019 BL-020 BL-021 BL-022 BL-023 BL-024
BL-025 BL-026 BL-027 BL-028 BL-029 BL-030 BL-031 BL-032 BL-033 BL-034 BL-035 BL-100
BL-101 BL-102 BL-103 BL-104 BL-105 BL-106 BL-107 BL-108 BL-109 BL-110 BL-111 BL-159
BL-160 BL-161 BL-166 BL-171 BL-173 BL-174 BL-175 BL-189 BL-190 BL-191 BL-192 BL-193
BL-194 BL-195 BL-196 BL-197 BL-198 BL-199 BL-200 BL-201 BL-202 BL-203 BL-204 BL-205
BL-206 BL-207 BL-208 BL-212 BL-213 BL-214 BL-215 BL-220 BL-233 BL-236 BL-239 BL-245
BL-246 BL-247 BL-248 BL-251 BL-255 BL-257 BL-260 BL-262 BL-264 BL-265 BL-266 BL-267
BL-268 BL-269 BL-270 BL-271 BL-272 BL-273 BL-274 BL-275 BL-276 BL-277 BL-278 BL-279
BL-280 BL-281 BL-282 BL-283 BL-284 BL-285 BL-286 BL-287 BL-288 BL-289 BL-290 BL-291
BL-292 BL-293 BL-294 BL-295 BL-296 BL-297 BL-298 BL-299 BL-300 BL-301 BL-302 BL-303
BL-304 BL-316 BL-317 BL-323 BL-324 BL-330 BL-331 BL-332 BL-333 BL-334 BL-335 BL-336
BL-337 BL-338 BL-339 BL-340 BL-342 BL-343 BL-344 BL-352 BL-363 BL-364 BL-365 BL-366
BL-371 BL-372 BL-374 BL-375 BL-377 BL-378 BL-380 BL-382 BL-386 BL-387
`)

func checkInstructionAcceptance(backlog, implementation, traceability string) []finding {
	var findings []finding
	add := func(path string, line int, detail string) {
		findings = append(findings, finding{Path: path, Line: line, Rule: "INSTRUCTION_ACCEPTANCE", Detail: detail})
	}
	if strings.Count(implementation, "### BL-216 server instructions\n") != 1 {
		add(workflowImplementation, 0, "Expected one BL-216 instruction foundation contract.")
	}
	if strings.Count(traceability, instructionFoundationAnchor) != 1 {
		add(workflowTraceability, 0, "Expected one traceability link to the BL-216 instruction foundation.")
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
		count := strings.Count(body, "**BL-216 ")
		if id == "BL-216" {
			foundations++
			if count != 1 || !strings.Contains(body, "**BL-216 FOUNDATION.**") || !strings.Contains(body, instructionFoundationAnchor) {
				add("BACKLOG.md", lineNumber+1, "The BL-216 owner must bind its sole foundation to the implementation contract.")
			}
			continue
		}
		if _, historical := slices.BinarySearch(instructionHistoricalOwners, id); historical && status == "Completed" && count == 0 {
			continue
		}
		match := instructionDisposition.FindStringSubmatch(body)
		if count != 1 || match == nil {
			add("BACKLOG.md", lineNumber+1, "Expected one BL-216 disposition for "+id+".")
			continue
		}
		_, detail, _ := strings.Cut(body, match[0])
		detail, _, _ = strings.Cut(detail, " **")
		detail = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(detail), "|"))
		if prior, exists := notes[detail]; exists {
			add("BACKLOG.md", lineNumber+1, "BL-216 disposition duplicates "+prior+" for "+id+".")
		}
		notes[detail] = id
		switch match[1] {
		case "DIRECT_CONSUMER", "INDIRECT_CONSUMER", "VALIDATION_CONSUMER":
			if !validProtocolConsumer(detail) {
				add("BACKLOG.md", lineNumber+1, "Name concrete reuse, positive and negative cases, and an executable instruction gate for "+id+".")
			}
		case "NOT_APPLICABLE":
			reason, ok := strings.CutPrefix(detail, "Reason: ")
			if !ok || len(strings.Fields(reason)) < 6 || strings.Contains(detail, "Positive:") ||
				strings.Contains(detail, "Negative:") || strings.Contains(detail, "Gate:") {
				add("BACKLOG.md", lineNumber+1, "Document the specific instruction inapplicability of "+id+".")
			}
		default:
			add("BACKLOG.md", lineNumber+1, "Invalid BL-216 disposition for "+id+".")
		}
	}
	if foundations != 1 {
		add("BACKLOG.md", 0, "Expected exactly one BL-216 foundation row.")
	}
	return findings
}
