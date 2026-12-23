package main

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	releaseRegular    = "regular"
	releasePrerelease = "prerelease"
)

// Keep the classification tied to the canonical VERSION and approved channel.
// In particular, an unsuffixed GitHub prerelease is an explicit channel choice.
func releaseAuditRequired(value, channel string) (bool, error) {
	canonical, err := parseRepositoryVersion([]byte(value))
	if err != nil || canonical != value {
		return false, errors.New("release audit requires a canonical version")
	}
	core, _, _ := strings.Cut(value, "+")
	core, _, prerelease := strings.Cut(core, "-")
	switch channel {
	case releasePrerelease:
		return false, nil
	case releaseRegular:
		if prerelease {
			return false, errors.New("SemVer prerelease requires the prerelease channel")
		}
		return strings.HasSuffix(core, ".0"), nil
	default:
		return false, errors.New("release channel must be regular or prerelease")
	}
}

var releaseAuditCoverage = []string{
	"architecture", "backlog", "ci", "documentation", "efficiency",
	"implementation", "security", "tests",
}

type releaseAuditFinding struct {
	ID          string `json:"id"`
	Disposition string `json:"disposition"`
	Owner       string `json:"owner"`
}

type releaseAuditDecision struct {
	Schema      string                `json:"schema"`
	Version     string                `json:"version"`
	Channel     string                `json:"channel"`
	SourceTree  string                `json:"sourceTree"`
	DecisionUTC string                `json:"decisionUtc"`
	Reviewer    string                `json:"reviewer"`
	Result      string                `json:"result"`
	Coverage    []string              `json:"coverage"`
	Findings    []releaseAuditFinding `json:"findings"`
}

// The externally anchored bytes carry the independent human decision. This
// verifier checks that decision's scope and integrity; it does not issue it.
func verifyReleaseAudit(data []byte, anchor, value, channel, tree string, frozenAt time.Time) error {
	required, err := releaseAuditRequired(value, channel)
	if err != nil || !required {
		return err
	}
	if !hashPattern.MatchString(anchor) || supplyDigest(data) != anchor {
		return errors.New("G1: missing or mismatched original audit decision")
	}
	var decision releaseAuditDecision
	if err := strictPublicationBytes(data, &decision); err != nil {
		return fmt.Errorf("G1: invalid original audit decision: %w", err)
	}
	coverage := slices.Clone(decision.Coverage)
	slices.Sort(coverage)
	if decision.Schema != "flashgate-pre-release-audit/v1" ||
		decision.Version != value || decision.Channel != channel ||
		!commitPattern.MatchString(tree) || decision.SourceTree != tree ||
		!publicationApprovalPattern.MatchString(decision.Reviewer) ||
		decision.Result != "PASS" || !slices.Equal(coverage, releaseAuditCoverage) ||
		decision.Findings == nil {
		return errors.New("G1: audit decision does not pass for the exact release subject")
	}
	decidedAt, err := time.Parse(time.RFC3339, decision.DecisionUTC)
	if err != nil || !strings.HasSuffix(decision.DecisionUTC, "Z") ||
		frozenAt.IsZero() || !decidedAt.Before(frozenAt) {
		return errors.New("G1: audit decision must precede the freeze")
	}
	findings := make(map[string]bool)
	for _, finding := range decision.Findings {
		if !publicationApprovalPattern.MatchString(finding.ID) || findings[finding.ID] ||
			!publicationApprovalPattern.MatchString(finding.Owner) ||
			(finding.Disposition != "RESOLVED" && finding.Disposition != "OUTSIDE_RELEASE_SCOPE") {
			return errors.New("G1: unresolved, unowned or duplicate audit finding")
		}
		findings[finding.ID] = true
	}
	return nil
}

func runReleaseAudit(arguments []string) error {
	flags := flag.NewFlagSet("release-audit", flag.ContinueOnError)
	value := flags.String("version", "", "prospective canonical VERSION")
	channel := flags.String("channel", "", "intended regular or prerelease channel")
	tree := flags.String("tree", "", "exact prospective Git tree")
	decision := flags.String("decision", "", "original independent audit decision")
	anchor := flags.String("decision-sha256", "", "independently trusted decision SHA-256")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 || !commitPattern.MatchString(*tree) {
		return errors.New("release-audit requires the exact prospective tree and no positional arguments")
	}
	required, err := releaseAuditRequired(*value, *channel)
	if err != nil {
		return err
	}
	if !required {
		fmt.Println("PREPARATION: G1 NOT_APPLICABLE")
		return nil
	}
	data, err := publicationReadFile(*decision)
	if err != nil {
		return fmt.Errorf("G1: cannot read original audit decision: %w", err)
	}
	if err := verifyReleaseAudit(data, *anchor, *value, *channel, *tree, time.Now()); err != nil {
		return err
	}
	fmt.Println("PREPARATION: G1 VERIFIED")
	return nil
}
