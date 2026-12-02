package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

const (
	ioTraceability = "docs/planning/architecture-traceability.md"
	ioAcceptance   = "**BL-378 acceptance.**"
)

var ioEvidenceAction = regexp.MustCompile(`\b(Check|Exercise|Fault-test|Prove|Reject|Require|Run|Test|Validate|Verify)\b`)
var ioOptionalReuse = regexp.MustCompile(`\b(where available|if available|when present|where possible|should reuse|may reuse)\b`)

func checkIOCompletionAcceptance(traceability, backlog string) []finding {
	var findings []finding
	add := func(path string, line int, detail string) {
		findings = append(findings, finding{Path: path, Line: line, Rule: "IO_COMPLETION_ACCEPTANCE", Detail: detail})
	}
	groups := map[string]int{"direct I/O": 0, "indirect": 0, "validation": 0}
	owners := map[string]bool{}
	for i, line := range policyLines(traceability) {
		if !strings.HasPrefix(line, "**BL-378 ") {
			continue
		}
		group, list, declared := strings.Cut(strings.TrimPrefix(line, "**BL-378 "), " owners** ")
		if !declared {
			continue
		}
		if _, ok := groups[group]; !ok {
			add(ioTraceability, i+1, "Unknown BL-378 consumer group.")
			continue
		}
		groups[group]++
		for _, span := range strings.Split(list, ",") {
			first, last, valid := adapterOwnerBounds(span)
			if !valid {
				add(ioTraceability, i+1, "Invalid BL-378 consumer ID or range.")
				continue
			}
			for n := first; n <= last; n++ {
				id := fmt.Sprintf("BL-%03d", n)
				if owners[id] {
					add(ioTraceability, i+1, "Duplicate BL-378 consumer: "+id)
				}
				owners[id] = true
			}
		}
	}
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		if groups[group] != 1 {
			add(ioTraceability, 0, "Expected exactly one BL-378 "+group+" owner group.")
		}
	}
	rows := map[string]int{}
	for i, line := range policyLines(backlog) {
		fields := strings.SplitN(line, "|", 5)
		if len(fields) != 5 || fields[0] != "" {
			continue
		}
		id := strings.TrimSpace(fields[1])
		body := fields[4]
		if !owners[id] {
			if strings.Contains(body, ioAcceptance) {
				add("BACKLOG.md", i+1, "BL-378 acceptance has no traceability owner: "+id)
			}
			continue
		}
		rows[id]++
		_, acceptance, found := strings.Cut(body, ioAcceptance)
		acceptance, _, _ = strings.Cut(acceptance, " **")
		acceptance = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(acceptance), "|"))
		if !found || strings.Count(body, ioAcceptance) != 1 || strings.Count(acceptance, ".") < 2 ||
			!ioEvidenceAction.MatchString(acceptance) || ioOptionalReuse.MatchString(strings.ToLower(acceptance)) {
			add("BACKLOG.md", i+1, "Expected explicit BL-378 reuse and executable acceptance for "+id+".")
		}
	}
	for _, id := range slices.Sorted(maps.Keys(owners)) {
		if rows[id] != 1 {
			add("BACKLOG.md", 0, "Expected one canonical BL-378 consumer row for "+id+".")
		}
	}
	return findings
}
