package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

type releaseSubject struct {
	Version             string `json:"version"`
	Channel             string `json:"channel"`
	SourceCommit        string `json:"sourceCommit"`
	SourceTree          string `json:"sourceTree"`
	ManifestSHA256      string `json:"manifestSha256"`
	IndexSHA256         string `json:"indexSha256"`
	CandidateRunID      int64  `json:"candidateRunId"`
	CandidateRunAttempt int64  `json:"candidateRunAttempt"`
	EvidenceArtifactID  int64  `json:"evidenceArtifactId"`
}

type releasePlatformDecision struct {
	Target                  string `json:"target"`
	Maturity                string `json:"maturity"`
	ArchiveSHA256           string `json:"archiveSha256"`
	NativeQualificationHash string `json:"nativeQualificationSha256,omitempty"`
}

// Independently reviewed original evidence. The review digest is anchored by
// the external publication approval through the complete lifecycle document.
type releaseDecision struct {
	Schema                  string                    `json:"schema"`
	Subject                 releaseSubject            `json:"subject"`
	Reviewer                string                    `json:"reviewer"`
	Result                  string                    `json:"result"`
	DocumentationReportHash string                    `json:"documentationReportSha256"`
	SecurityEvidenceHash    string                    `json:"securityEvidenceSha256"`
	DocumentationScopes     []string                  `json:"documentationScopes"`
	IntegrationReviewHash   string                    `json:"integrationReviewSha256"`
	Version10AcceptanceHash string                    `json:"version10AcceptanceSha256,omitempty"`
	Platforms               []releasePlatformDecision `json:"platforms"`
}

var releaseDocumentationScopes = []string{
	"archive-checksums-downloads", "configuration-cli", "install-extract",
	"mcp-transport-profiles", "migration-breaking-changes", "platform-maturity",
	"release-versus-development", "tool-contracts",
}

type lifecycleEvidence struct {
	Schema        string            `json:"schema"`
	Subject       releaseSubject    `json:"subject"`
	Audit         []byte            `json:"audit,omitempty"`
	AuditHash     string            `json:"auditSha256,omitempty"`
	Review        []byte            `json:"review"`
	ReviewHash    string            `json:"reviewSha256"`
	Documentation []byte            `json:"documentation"`
	Security      []byte            `json:"security"`
	Integration   []byte            `json:"integrationReview"`
	Native        map[string][]byte `json:"nativeQualifications"`
	Version10     []byte            `json:"version10Acceptance,omitempty"`
}

type releaseSecurityDecision struct {
	Schema             string         `json:"schema"`
	Subject            releaseSubject `json:"subject"`
	Owner              string         `json:"owner"`
	Result             string         `json:"result"`
	PrivateReporting   string         `json:"privateReporting"`
	SupportedVersions  string         `json:"supportedVersions"`
	Disclosure         string         `json:"disclosure"`
	ApplicableEvidence string         `json:"applicableEvidence"`
}

type releaseDocumentationResult struct {
	SchemaVersion int    `json:"schemaVersion"`
	Status        string `json:"status"`
	DocumentCount int    `json:"documentCount"`
	Release       struct {
		Version      string            `json:"version"`
		Channel      string            `json:"channel"`
		SourceCommit string            `json:"sourceCommit"`
		SourceTree   string            `json:"sourceTree"`
		Documents    map[string]string `json:"documents"`
	} `json:"release"`
	Findings []json.RawMessage `json:"findings"`
}

func publicationChannel(a publicationAuthorization) string {
	if a.regularLatest() || a.reclassification() {
		return releaseRegular
	}
	return releasePrerelease
}

func (a publicationAuthorization) releaseSubject(tree string) releaseSubject {
	artifactID := a.EvidenceArtifactID
	if a.EvidenceOrigin == "BOUND_LOCAL_COPY" {
		artifactID = a.OriginalArtifactID
	}
	return releaseSubject{
		Version: a.Version, Channel: publicationChannel(a),
		SourceCommit: a.SourceCommit, SourceTree: tree,
		ManifestSHA256: a.ManifestSHA256, IndexSHA256: a.IndexSHA256,
		CandidateRunID: a.CandidateRunID, CandidateRunAttempt: a.CandidateRunAttempt,
		EvidenceArtifactID: artifactID,
	}
}

// Reuse existing Git, candidate and distribution verification at each caller.
func verifyLifecycleSource(root string, a publicationAuthorization, tagged bool) (time.Time, string, error) {
	git := func(args ...string) ([]byte, error) { return publicationGit(root, args...) }
	tree, treeErr := git("rev-parse", "HEAD^{tree}")
	head, headErr := git("rev-parse", "HEAD")
	origin, originErr := git("remote", "get-url", "origin")
	date, dateErr := git("show", "-s", "--format=%cI", "HEAD")
	frozenAt, err := time.Parse(time.RFC3339, strings.TrimSpace(string(date)))
	treeID := strings.TrimSpace(string(tree))
	if treeErr != nil || headErr != nil || dateErr != nil || err != nil || originErr != nil ||
		strings.TrimSuffix(strings.TrimSpace(string(origin)), ".git") != projectURI ||
		strings.TrimSpace(string(head)) != a.SourceCommit || !commitPattern.MatchString(treeID) {
		return time.Time{}, "", errors.New("G2: exact freeze commit, tree and time are required")
	}
	changelog, err := git("show", "HEAD:CHANGELOG.md")
	if err != nil || supplyDigest(changelog) != a.ChangelogSHA256 {
		return time.Time{}, "", errors.New("G2: exact freeze CHANGELOG is required")
	}
	if _, err := publicationNotes([]byte(a.Version), changelog, a); err != nil {
		return time.Time{}, "", err
	}
	if err := auditFreeze(git, a.Version, string(changelog), tagged); err != nil {
		return time.Time{}, "", fmt.Errorf("G2: %w", err)
	}
	if required, err := releaseAuditRequired(a.Version, publicationChannel(a)); err != nil || required {
		if err != nil {
			return time.Time{}, "", err
		}
		before, beforeErr := git("show", "HEAD^1:README.md")
		after, afterErr := git("show", "HEAD:README.md")
		if beforeErr != nil || afterErr != nil || !releaseReadmeUpdated(before, after, a.Version) {
			return time.Time{}, "", errors.New("G2: a zero-patch regular release requires a substantive release README update")
		}
	}
	return frozenAt, treeID, nil
}

func releaseReadmeUpdated(before, after []byte, value string) bool {
	releaseLines := func(data []byte) string {
		var lines strings.Builder
		for _, line := range bytes.Split(data, []byte("\n")) {
			if bytes.Contains(line, []byte(value)) {
				lines.WriteString(strings.Map(func(r rune) rune {
					if unicode.IsLetter(r) || unicode.IsNumber(r) {
						return unicode.ToLower(r)
					}
					return -1
				}, string(line)))
			}
		}
		return lines.String()
	}
	newLines := releaseLines(after)
	return newLines != "" && newLines != releaseLines(before)
}

func lifecyclePlatformClaims(policy string) (map[string]string, error) {
	claims := make(map[string]string)
	for _, line := range strings.Split(policy, "\n") {
		parts := strings.Split(strings.TrimSpace(line), "|")
		if len(parts) != 6 {
			continue
		}
		displayTarget := strings.Trim(strings.TrimSpace(parts[1]), "`")
		for _, target := range candidateTargets {
			architecture := target.Architecture
			if architecture == "x64" {
				architecture = "amd64"
			}
			if displayTarget != target.Platform+"/"+architecture {
				continue
			}
			name := target.Platform + "/" + target.Architecture
			claim := strings.TrimSpace(parts[4])
			if claims[name] != "" || (claim != "Stable" && claim != "Preview") {
				return nil, errors.New("G2: duplicate or invalid platform maturity in the frozen ADR")
			}
			claims[name] = claim
		}
	}
	if len(claims) != len(candidateTargets) {
		return nil, errors.New("G2: incomplete platform maturity in the frozen ADR")
	}
	return claims, nil
}

func verifyLifecycleEvidence(data []byte, a publicationAuthorization, tree string, frozenAt time.Time, assets []publicationAsset, claims map[string]string) error {
	if !hashPattern.MatchString(a.LifecycleSHA256) || supplyDigest(data) != a.LifecycleSHA256 {
		return errors.New("G4: lifecycle evidence digest differs from the original publication approval")
	}
	var evidence lifecycleEvidence
	if err := strictPublicationBytes(data, &evidence); err != nil {
		return fmt.Errorf("G4: invalid lifecycle evidence: %w", err)
	}
	subject := a.releaseSubject(tree)
	if evidence.Schema != "flashgate-release-lifecycle/v1" || evidence.Subject != subject {
		return errors.New("G4: lifecycle subject differs from the exact publication subject")
	}
	if err := verifyReleaseAudit(evidence.Audit, evidence.AuditHash, a.Version, subject.Channel, tree, frozenAt); err != nil {
		return err
	}
	var review releaseDecision
	if !hashPattern.MatchString(evidence.ReviewHash) || supplyDigest(evidence.Review) != evidence.ReviewHash ||
		strictPublicationBytes(evidence.Review, &review) != nil ||
		review.Schema != "flashgate-release-review/v1" || review.Subject != subject ||
		review.Result != "PASS" || !publicationApprovalPattern.MatchString(review.Reviewer) ||
		supplyDigest(evidence.Documentation) != review.DocumentationReportHash ||
		supplyDigest(evidence.Security) != review.SecurityEvidenceHash {
		return errors.New("G3: missing or foreign independent release, documentation or security decision")
	}
	scopes := slices.Clone(review.DocumentationScopes)
	slices.Sort(scopes)
	if !slices.Equal(scopes, releaseDocumentationScopes) {
		return errors.New("G2: independent documentation parity review has incomplete coverage")
	}
	if supplyDigest(evidence.Integration) != review.IntegrationReviewHash {
		return errors.New("G3: original independent integration review digest mismatch")
	}
	if _, err := releaseIntegration(evidence.Integration, subject); err != nil {
		return err
	}
	coreVersion, _, _ := strings.Cut(a.Version, "+")
	if subject.Channel == releaseRegular && coreVersion == "1.0.0" {
		if !verifyQualificationOriginal(evidence.Version10, review.Version10AcceptanceHash,
			releaseQualificationOriginal{Schema: "flashgate-version-10-acceptance/v1", Subject: subject}) {
			return errors.New("G3: the regular Version 1.0 release requires the original BL-263 acceptance")
		}
	} else if review.Version10AcceptanceHash != "" || len(evidence.Version10) != 0 {
		return errors.New("G3: Version 1.0 acceptance is bound to the regular Version 1.0 release")
	}
	var documentation releaseDocumentationResult
	if rejectDuplicateJSONKeys(evidence.Documentation) != nil ||
		json.Unmarshal(evidence.Documentation, &documentation) != nil ||
		documentation.SchemaVersion != 1 || documentation.Status != "PASS" || documentation.DocumentCount < 1 ||
		documentation.Findings == nil || len(documentation.Findings) != 0 ||
		documentation.Release.Version != a.Version || documentation.Release.Channel != subject.Channel ||
		documentation.Release.SourceCommit != a.SourceCommit || documentation.Release.SourceTree != tree {
		return errors.New("G2: documentation report does not pass for the exact release subject")
	}
	if err := validateReleaseDocuments(documentation.Release.Documents); err != nil {
		return err
	}
	var security releaseSecurityDecision
	if strictPublicationBytes(evidence.Security, &security) != nil ||
		security.Schema != "flashgate-release-security/v1" || security.Subject != subject ||
		!publicationApprovalPattern.MatchString(security.Owner) || security.Result != "PASS" ||
		security.ApplicableEvidence != "VERIFIED" ||
		(subject.Channel == releaseRegular && (security.PrivateReporting != "VERIFIED" ||
			security.SupportedVersions != "VERIFIED" || security.Disclosure != "VERIFIED")) {
		return errors.New("G3: security obligations have no matching positive owner decision")
	}
	if len(review.Platforms) != len(candidateTargets) {
		return errors.New("G3: review must disposition all four target platforms")
	}
	stableCount := 0
	for i, target := range candidateTargets {
		decision := review.Platforms[i]
		archive, _, _, _, _ := candidateNames(a.Version, target)
		matchingArchive := false
		for _, asset := range assets {
			if asset.Name == archive && asset.SHA256 == decision.ArchiveSHA256 {
				matchingArchive = true
			}
		}
		if decision.Target != target.Platform+"/"+target.Architecture || !matchingArchive ||
			claims[decision.Target] != decision.Maturity {
			return errors.New("G3: platform disposition differs from the reviewed archive")
		}
		switch decision.Maturity {
		case "Stable":
			stableCount++
			original := releaseQualificationOriginal{
				Schema: "flashgate-native-release-qualification/v1", Subject: subject,
				Target: decision.Target, ArchiveSHA256: decision.ArchiveSHA256,
				Run: subject.CandidateRunID, Attempt: subject.CandidateRunAttempt, ArtifactID: subject.EvidenceArtifactID,
			}
			if !verifyQualificationOriginal(evidence.Native[decision.Target], decision.NativeQualificationHash, original) {
				return errors.New("G3: Stable requires exact native qualification evidence")
			}
		case "Preview":
			if decision.NativeQualificationHash != "" || len(evidence.Native[decision.Target]) != 0 {
				return errors.New("G3: Preview does not carry a Stable qualification")
			}
		default:
			return errors.New("G3: unrecognized platform maturity")
		}
	}
	if len(evidence.Native) != stableCount {
		return errors.New("G3: foreign or missing native archive qualifications")
	}
	return nil
}
