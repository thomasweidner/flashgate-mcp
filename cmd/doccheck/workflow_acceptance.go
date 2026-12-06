package main

import (
	"regexp"
	"slices"
	"strings"
)

const workflowTraceability = "docs/planning/architecture-traceability.md"
const workflowImplementation = "docs/planning/implementation-contract.md"
const workflowFoundationAnchor = "#bl-317-workflow-semantics"

var workflowDisposition = regexp.MustCompile(`\*\*BL-317 ([A-Z_]+)\.\*\*`)

// Freeze the IDs already Completed in the pre-BL-317 backlog blob
// 2cbd1bdd07d0b70bfa2820bd0c210d5e1a84d3ad. Later status changes never add exemptions.
var workflowHistoricalOwners = strings.Fields(`
BL-001 BL-002 BL-003 BL-004 BL-005 BL-006 BL-007 BL-008 BL-009 BL-010 BL-011 BL-012 BL-013 BL-014 BL-015 BL-016 BL-017 BL-018 BL-019 BL-020
BL-021 BL-022 BL-023 BL-024 BL-025 BL-026 BL-027 BL-028 BL-029 BL-030 BL-031 BL-032 BL-033 BL-034 BL-035
BL-100 BL-101 BL-102 BL-103 BL-104 BL-105 BL-106 BL-107 BL-108 BL-109 BL-110 BL-111 BL-159 BL-160 BL-161 BL-166 BL-171 BL-173 BL-174 BL-175
BL-189 BL-190 BL-191 BL-192 BL-193 BL-194 BL-195 BL-196 BL-197 BL-198 BL-199 BL-200 BL-201 BL-202 BL-203 BL-204 BL-205 BL-206 BL-207 BL-208
BL-212 BL-213 BL-214 BL-215 BL-220 BL-233 BL-236 BL-239 BL-245 BL-246 BL-247 BL-248 BL-251 BL-255 BL-257 BL-260 BL-262 BL-264 BL-265 BL-266
BL-267 BL-268 BL-269 BL-270 BL-271 BL-272 BL-273 BL-274 BL-275 BL-276 BL-277 BL-278 BL-279 BL-280 BL-281 BL-282 BL-283 BL-284 BL-285 BL-286
BL-287 BL-288 BL-289 BL-290 BL-291 BL-292 BL-293 BL-294 BL-295 BL-296 BL-297 BL-298 BL-299 BL-300 BL-301 BL-302 BL-303 BL-304
BL-316 BL-324 BL-330 BL-331 BL-332 BL-333 BL-334 BL-335 BL-336 BL-337 BL-338 BL-339 BL-340 BL-342 BL-343 BL-344 BL-352 BL-363 BL-364 BL-365
BL-366 BL-371 BL-372 BL-374 BL-375 BL-377 BL-378 BL-386`)

func checkWorkflowAcceptance(backlog, implementation, traceability string) []finding {
	var findings []finding
	add := func(path string, line int, detail string) {
		findings = append(findings, finding{Path: path, Line: line, Rule: "WORKFLOW_SEMANTIC_ACCEPTANCE", Detail: detail})
	}
	if strings.Count(implementation, "### BL-317 workflow semantics\n") != 1 {
		add(workflowImplementation, 0, "Expected one implementation contract heading for the BL-317 foundation.")
	}
	if strings.Count(traceability, "implementation-contract.md"+workflowFoundationAnchor) != 1 {
		add(workflowTraceability, 0, "Expected one BL-317 foundation link from architecture traceability.")
	}

	foundationCount := 0
	notes := make(map[string]string)
	for lineNumber, line := range policyLines(backlog) {
		fields := strings.SplitN(line, "|", 5)
		if !strings.HasPrefix(line, "|") || len(fields) != 5 {
			continue
		}
		id := strings.TrimSpace(fields[1])
		if !adapterOwnerID.MatchString(id) {
			continue
		}
		status := strings.Trim(strings.TrimSpace(fields[2]), "*")
		body := fields[4]
		if id == "BL-317" {
			foundationCount++
			if strings.Count(body, "**BL-317 FOUNDATION.**") != 1 || strings.Count(body, "**BL-317 ") != 1 ||
				!strings.Contains(body, "implementation-contract.md"+workflowFoundationAnchor) {
				add("BACKLOG.md", lineNumber+1, "The BL-317 owner must bind its sole foundation disposition to the implementation contract.")
			}
			continue
		}
		if _, historical := slices.BinarySearch(workflowHistoricalOwners, id); historical &&
			status == "Completed" && !strings.Contains(body, "**BL-317 ") {
			continue
		}
		match := workflowDisposition.FindStringSubmatch(body)
		if match == nil || strings.Count(body, "**BL-317 ") != 1 {
			add("BACKLOG.md", lineNumber+1, "Expected exactly one BL-317 disposition for "+id+".")
			continue
		}
		_, detail, _ := strings.Cut(body, match[0])
		detail, _, _ = strings.Cut(detail, " **")
		detail = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(detail), "|"))
		if prior, exists := notes[detail]; exists {
			add("BACKLOG.md", lineNumber+1, "BL-317 disposition duplicates "+prior+" for "+id+".")
		}
		notes[detail] = id
		switch match[1] {
		case "DIRECT_CONSUMER", "INDIRECT_CONSUMER", "VALIDATION_CONSUMER":
			if !validProtocolConsumer(detail) {
				add("BACKLOG.md", lineNumber+1, "Expected independent reuse, positive and negative cases, and an executable gate for "+id+".")
			}
		case "NOT_APPLICABLE":
			reason, ok := strings.CutPrefix(detail, "Reason: ")
			if !ok || len(strings.Fields(reason)) < 6 || strings.Contains(detail, "Positive:") ||
				strings.Contains(detail, "Negative:") || strings.Contains(detail, "Gate:") {
				add("BACKLOG.md", lineNumber+1, "Expected a specific BL-317 inapplicability reason for "+id+".")
			}
		default:
			add("BACKLOG.md", lineNumber+1, "Unknown BL-317 disposition for "+id+".")
		}
	}
	if foundationCount != 1 {
		add("BACKLOG.md", 0, "Expected exactly one BL-317 foundation row.")
	}
	return findings
}
