package main

import (
	"strings"
	"testing"
)

func TestSkillAcceptance(t *testing.T) {
	foundation := "| BL-350 | Planned | Skill | " + skillFoundation + " " + skillBinding + " |\n"
	historical := "| BL-216 | Completed | Instructions | Already completed at cutover. |\n"
	good := "| BL-410 | Planned | Pages | " + skillAcceptance +
		" Update the filesystem reference. Positive: Resume a bounded page. Negative: Deny an expired cursor. Gate: Native cursor expiry tests. |\n"
	internal := "| BL-411 | Planned | Internal storage | " + skillExemption +
		" Reason: Internal storage representation does not affect public behavior. |\n"
	for _, tt := range []struct {
		name, rows, want string
	}{
		{"valid", historical + good + internal, ""},
		{"missing", "| BL-410 | Planned | Pages | No acceptance. |\n", "Expected one BL-350 disposition"},
		{"later completion", "| BL-410 | Completed | Pages | No acceptance. |\n", "Expected one BL-350 disposition"},
		{"duplicate", good + strings.Replace(good, "BL-410", "BL-411", 1), "duplicates BL-410"},
		{"missing gate", strings.Replace(good, " Gate: Native cursor expiry tests.", "", 1), "executable gate"},
		{"closure exemption", strings.Replace(internal, "BL-411", "BL-315", 1), "required skill closure acceptance"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := checkSkillAcceptance(foundation + tt.rows)
			if tt.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected findings: %+v", got)
				}
			} else if len(got) != 1 || !strings.Contains(got[0].Detail, tt.want) {
				t.Fatalf("findings: %+v, want %q", got, tt.want)
			}
		})
	}
}
