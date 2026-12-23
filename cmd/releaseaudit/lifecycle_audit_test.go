package main

import (
	"strings"
	"testing"
	"time"
)

func TestReleaseAuditApplicability(t *testing.T) {
	tests := []struct {
		version, channel  string
		required, invalid bool
	}{
		{"0.6.0", releaseRegular, true, false},
		{"0.6.1", releaseRegular, false, false},
		{"0.6.0", releasePrerelease, false, false},
		{"0.6.0-rc.1", releasePrerelease, false, false},
		{"0.6.1-rc.1", releasePrerelease, false, false},
		{"0.6.0-rc.1", releaseRegular, false, true},
		{"0.6.0+build-1", releaseRegular, true, false},
		{"0.6.0", "skip", false, true},
		{"0.6.0\n", releaseRegular, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.version+"/"+tt.channel, func(t *testing.T) {
			got, err := releaseAuditRequired(tt.version, tt.channel)
			if got != tt.required || (err != nil) != tt.invalid {
				t.Fatalf("releaseAuditRequired = %t, %v", got, err)
			}
		})
	}
}

func TestVerifyReleaseAudit(t *testing.T) {
	tree := strings.Repeat("a", 40)
	freeze := time.Date(2027, time.January, 2, 0, 0, 0, 0, time.UTC)
	original := releaseAuditDecision{
		Schema: "flashgate-pre-release-audit/v1", Version: "0.6.0",
		Channel: releaseRegular, SourceTree: tree, DecisionUTC: "2027-01-01T10:00:00Z",
		Reviewer: "independent-reviewer", Result: "PASS", Coverage: releaseAuditCoverage,
		Findings: []releaseAuditFinding{{ID: "F-1", Disposition: "RESOLVED", Owner: "release"}},
	}
	tests := []struct {
		name string
		edit func(*releaseAuditDecision)
	}{
		{"exact", nil},
		{"foreign tree", func(d *releaseAuditDecision) { d.SourceTree = strings.Repeat("b", 40) }},
		{"wrong channel", func(d *releaseAuditDecision) { d.Channel = releasePrerelease }},
		{"RC evidence", func(d *releaseAuditDecision) { d.Version = "0.6.0-rc.1" }},
		{"after freeze", func(d *releaseAuditDecision) { d.DecisionUTC = "2027-01-02T00:00:01Z" }},
		{"missing scope", func(d *releaseAuditDecision) { d.Coverage = d.Coverage[1:] }},
		{"unresolved finding", func(d *releaseAuditDecision) { d.Findings[0].Disposition = "OPEN" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decision := original
			decision.Findings = append([]releaseAuditFinding(nil), original.Findings...)
			if tt.edit != nil {
				tt.edit(&decision)
			}
			data, err := supplyJSON(decision)
			if err != nil {
				t.Fatal(err)
			}
			err = verifyReleaseAudit(data, supplyDigest(data), "0.6.0", releaseRegular, tree, freeze)
			if (err != nil) != (tt.edit != nil) {
				t.Fatalf("unexpected result: %v", err)
			}
			if err := verifyReleaseAudit(data, strings.Repeat("0", 64), "0.6.0", releaseRegular, tree, freeze); err == nil {
				t.Fatal("foreign audit anchor accepted")
			}
		})
	}
	for _, value := range []string{"0.6.0", "0.6.0-rc.1", "0.6.1-rc.1"} {
		if err := verifyReleaseAudit(nil, "", value, releasePrerelease, tree, freeze); err != nil {
			t.Errorf("prerelease %s unexpectedly requires an audit: %v", value, err)
		}
	}
	if err := verifyReleaseAudit(nil, "", "0.6.0", releaseRegular, tree, freeze); err == nil {
		t.Fatal("missing audit accepted for channel reclassification")
	}
	if err := verifyReleaseAudit(nil, "", "0.6.1", releaseRegular, tree, freeze); err != nil {
		t.Fatalf("patch unexpectedly requires an audit: %v", err)
	}
}
