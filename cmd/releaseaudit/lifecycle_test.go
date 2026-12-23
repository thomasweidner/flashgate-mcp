package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func releaseEvidenceFixture(t *testing.T, a publicationAuthorization, tree string, assets []publicationAsset) (lifecycleEvidence, releaseDecision, map[string]string) {
	t.Helper()
	encode := func(value any) []byte {
		data, err := supplyJSON(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	subject := a.releaseSubject(tree)
	documents := make(map[string]string)
	for _, name := range publicReleaseDocuments {
		documents[name] = supplyDigest([]byte(name))
	}
	documentation := encode(map[string]any{
		"schemaVersion": 1, "status": "PASS", "documentCount": 4,
		"release": map[string]any{
			"version": subject.Version, "channel": subject.Channel,
			"sourceCommit": subject.SourceCommit, "sourceTree": tree, "documents": documents,
		},
		"findings": []string{},
	})
	security := encode(releaseSecurityDecision{
		Schema: "flashgate-release-security/v1", Subject: subject, Owner: "release-owner",
		Result: "PASS", PrivateReporting: "VERIFIED", SupportedVersions: "VERIFIED",
		Disclosure: "VERIFIED", ApplicableEvidence: "VERIFIED",
	})
	runs := []releaseWorkflowProof{
		{Path: ".github/workflows/ci.yml", Run: 11, Attempt: 1, Head: subject.SourceCommit, TestedCommit: subject.SourceCommit, Tree: tree, Result: "PASS"},
		{Path: ".github/workflows/metadata-regression.yml", Run: 12, Attempt: 2, Head: subject.SourceCommit, TestedCommit: subject.SourceCommit, Tree: tree, Result: "PASS"},
	}
	for i := range runs {
		proof := &runs[i]
		proof.Artifacts = make(map[string]releaseWorkflowArtifact)
		for j, name := range requiredReleaseArtifacts[proof.Path] {
			proof.Artifacts[fmt.Sprintf("%s-%d-%d", name, proof.Run, proof.Attempt)] = releaseWorkflowArtifact{ID: int64(j + 100), SHA256: strings.Repeat("a", 64)}
		}
	}
	integration := encode(releaseIntegrationDecision{
		Schema: "flashgate-release-integration-review/v1", Subject: subject, Reviewer: "integration-reviewer", Result: "PASS", Independent: true,
		Runs: runs,
	})
	review := releaseDecision{
		Schema: "flashgate-release-review/v1", Subject: subject, Reviewer: "independent-reviewer", Result: "PASS",
		DocumentationReportHash: supplyDigest(documentation), SecurityEvidenceHash: supplyDigest(security),
		DocumentationScopes: releaseDocumentationScopes, IntegrationReviewHash: supplyDigest(integration),
	}
	claims := make(map[string]string)
	native := make(map[string][]byte)
	for _, platform := range candidateTargets {
		target := platform.Platform + "/" + platform.Architecture
		name, _, _, _, _ := candidateNames(a.Version, platform)
		decision := releasePlatformDecision{Target: target, Maturity: "Preview"}
		if platform.Architecture == "x64" {
			decision.Maturity = "Stable"
		}
		claims[target] = decision.Maturity
		for _, asset := range assets {
			if asset.Name == name {
				decision.ArchiveSHA256 = asset.SHA256
			}
		}
		if decision.Maturity == "Stable" {
			native[target] = encode(releaseQualificationOriginal{
				Schema: "flashgate-native-release-qualification/v1", Subject: subject, Owner: "native-owner", Result: "PASS",
				Target: target, ArchiveSHA256: decision.ArchiveSHA256, Run: subject.CandidateRunID,
				Attempt: subject.CandidateRunAttempt, ArtifactID: subject.EvidenceArtifactID,
				VerificationSHA256: strings.Repeat("a", 64),
			})
			decision.NativeQualificationHash = supplyDigest(native[target])
		}
		review.Platforms = append(review.Platforms, decision)
	}
	evidence := lifecycleEvidence{
		Schema: "flashgate-release-lifecycle/v1", Subject: subject,
		Documentation: documentation, Security: security, Integration: integration, Native: native,
	}
	if required, err := releaseAuditRequired(a.Version, subject.Channel); err != nil {
		t.Fatal(err)
	} else if required {
		evidence.Audit = encode(releaseAuditDecision{
			Schema: "flashgate-pre-release-audit/v1", Version: a.Version, Channel: subject.Channel,
			SourceTree: tree, DecisionUTC: "2027-01-01T10:00:00Z", Reviewer: "independent-auditor", Result: "PASS",
			Coverage: releaseAuditCoverage, Findings: []releaseAuditFinding{},
		})
		evidence.AuditHash = supplyDigest(evidence.Audit)
	}
	return evidence, review, claims
}

func TestLifecycleEvidenceBinding(t *testing.T) {
	_, plan := publicationFixture(t)
	a := plan.Authorization
	a.Schema = publicationAuthorizationV3
	a.Action = publishRegularLatestAction
	a.ExpectedLatestID = []byte("0")
	tree := strings.Repeat("c", 40)
	freeze := time.Date(2027, time.January, 2, 0, 0, 0, 0, time.UTC)

	for _, tt := range []struct {
		name string
		edit func(*lifecycleEvidence, *releaseDecision, map[string]string)
	}{
		{"exact", nil},
		{"foreign candidate attempt", func(e *lifecycleEvidence, _ *releaseDecision, _ map[string]string) { e.Subject.CandidateRunAttempt++ }},
		{"missing audit", func(e *lifecycleEvidence, _ *releaseDecision, _ map[string]string) { e.Audit = nil }},
		{"foreign review", func(_ *lifecycleEvidence, r *releaseDecision, _ map[string]string) {
			r.Subject.Channel = releasePrerelease
		}},
		{"missing security", func(e *lifecycleEvidence, _ *releaseDecision, _ map[string]string) { e.Security = nil }},
		{"missing integration qualification", func(e *lifecycleEvidence, _ *releaseDecision, _ map[string]string) { e.Integration = nil }},
		{"missing original Stable qualification", func(e *lifecycleEvidence, _ *releaseDecision, _ map[string]string) { delete(e.Native, "windows/x64") }},
		{"wrong archive", func(_ *lifecycleEvidence, r *releaseDecision, _ map[string]string) {
			r.Platforms[0].ArchiveSHA256 = strings.Repeat("f", 64)
		}},
		{"incomplete platform evidence", func(_ *lifecycleEvidence, r *releaseDecision, _ map[string]string) { r.Platforms = r.Platforms[:3] }},
		{"Stable without native evidence", func(_ *lifecycleEvidence, r *releaseDecision, _ map[string]string) {
			r.Platforms[0].NativeQualificationHash = ""
		}},
		{"platform claim disagrees", func(_ *lifecycleEvidence, _ *releaseDecision, c map[string]string) { c["windows/arm64"] = "Stable" }},
		{"MCP coverage missing", func(_ *lifecycleEvidence, r *releaseDecision, _ map[string]string) {
			r.DocumentationScopes = r.DocumentationScopes[4:]
		}},
		{"foreign Version 1.0 acceptance", func(_ *lifecycleEvidence, r *releaseDecision, _ map[string]string) {
			r.Version10AcceptanceHash = strings.Repeat("a", 64)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			evidence, review, claims := releaseEvidenceFixture(t, a, tree, plan.Assets)
			if tt.edit != nil {
				tt.edit(&evidence, &review, claims)
			}
			var err error
			evidence.Review, err = supplyJSON(review)
			if err != nil {
				t.Fatal(err)
			}
			evidence.ReviewHash = supplyDigest(evidence.Review)
			data, err := supplyJSON(evidence)
			if err != nil {
				t.Fatal(err)
			}
			a.LifecycleSHA256 = supplyDigest(data)
			err = verifyLifecycleEvidence(data, a, tree, freeze, plan.Assets, claims)
			if (err != nil) != (tt.edit != nil) {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}

type releaseDocsMock struct {
	tagged map[string][]byte
	main   map[string][]byte
}

func (m releaseDocsMock) ReadPublicDocument(_ context.Context, _ publicationPlan, name string, main bool) (io.ReadCloser, error) {
	docs := m.tagged
	if main {
		docs = m.main
	}
	content, ok := docs[name]
	if !ok {
		return nil, errors.New("document absent")
	}
	return io.NopCloser(bytes.NewReader(content)), nil
}

func TestLifecycleRealReadbackAndReconcile(t *testing.T) {
	dir, plan := publicationFixture(t)
	plan.Authorization.Schema = publicationAuthorizationV3
	plan.Authorization.LifecycleSHA256 = strings.Repeat("a", 64)
	provider := newPublicationMock(plan)
	journal := filepath.Join(t.TempDir(), "attempt.jsonl")
	planBytes, err := supplyJSON(plan)
	if err != nil {
		t.Fatal(err)
	}
	reader := releaseDocsMock{tagged: make(map[string][]byte), main: map[string][]byte{
		"README.md": []byte("# New development guidance\n\n## Download and verify\n[Latest](https://github.com/" + publicationRepository + "/releases/latest) with SHA256SUMS\n[Windows](docs/client-setup.md#windows-verification-and-extraction)\n[Linux](docs/client-setup.md#linux-verification-and-extraction)\n"),
	}}
	currentGuide, err := os.ReadFile("../../docs/client-setup.md")
	if err != nil {
		t.Fatal(err)
	}
	reader.main["docs/client-setup.md"] = currentGuide
	projection := make(map[string]string)
	for _, name := range publicReleaseDocuments {
		reader.tagged[name] = []byte(name)
		projection[name] = supplyDigest(reader.tagged[name])
	}
	delete(reader.tagged, "docs/migration.md")
	publicDocs := func(ctx context.Context, plan publicationPlan) error {
		return verifyPublicReleaseDocumentation(ctx, reader, plan, projection)
	}
	err = executePublicationAttempt(context.Background(), provider, plan, dir, journal, 0,
		plan.AuthorizationSHA256, func([]publicationAsset) error { return nil }, publicDocs)
	if err == nil || provider.publishes != 1 || provider.state.Release.Draft {
		t.Fatalf("Expected successful publish followed by missing migration evidence: %v", err)
	}
	raw, err := os.ReadFile(journal)
	if err != nil || !bytes.Contains(raw, []byte(`"Phase":"PUBLISHED"`)) || bytes.Contains(raw, []byte(`"Phase":"COMPLETED"`)) {
		t.Fatalf("Unexpected journal state: %v", err)
	}
	attemptReadback := func(hash string) (releaseCompletion, error) {
		return reconcilePublishedRelease(context.Background(), provider, plan, plan.AuthorizationSHA256,
			supplyDigest(planBytes), hash, raw, publicDocs)
	}
	if _, err := attemptReadback(supplyDigest(raw)); err == nil {
		t.Fatal("Missing migration page completed the release")
	}
	reader.tagged["docs/migration.md"] = []byte("docs/migration.md")
	reader.tagged["CHANGELOG.md"] = []byte("a different release note")
	if _, err := attemptReadback(supplyDigest(raw)); err == nil {
		t.Fatal("Changed changelog completed the release")
	}
	reader.tagged["CHANGELOG.md"] = []byte("CHANGELOG.md")
	reader.main["docs/client-setup.md"] = []byte("# Empty guide\n### Windows verification and extraction\n### Linux verification and extraction\n")
	if _, err := attemptReadback(supplyDigest(raw)); err == nil || !strings.Contains(err.Error(), "main installation guide") {
		t.Fatalf("Empty public guide accepted or failed for another reason: %v", err)
	}
	reader.main["docs/client-setup.md"] = currentGuide
	if _, err := attemptReadback(strings.Repeat("0", 64)); err == nil {
		t.Fatal("Foreign original journal completed the release")
	}
	writes := provider.writes
	first := &provider.state.Release.Assets[0]
	first.ID++
	if _, err := attemptReadback(supplyDigest(raw)); err == nil {
		t.Fatal("Replaced provider asset completed the release")
	}
	first.ID--
	completion, err := attemptReadback(supplyDigest(raw))
	if err != nil || completion.Status != "COMPLETED" || provider.writes != writes {
		t.Fatalf("Read-only completion failed: %+v, %v", completion, err)
	}
	plan.Authorization.Action = publishRegularLatestAction
	reader.main["README.md"] = append([]byte("> **Current public release v0.1.0**\n"), reader.main["README.md"]...)
	if err := verifyPublicReleaseDocumentation(context.Background(), reader, plan, projection); err == nil {
		t.Fatal("Stale public navigation passed")
	}
}

func TestLifecyclePublicPatchGuideParity(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	guide, err := os.ReadFile("../../docs/client-setup.md")
	if err != nil {
		t.Fatal(err)
	}
	pinnedGuide := strings.Replace(string(guide), "$archive = Read-Host 'Exact downloaded Windows archive filename'",
		"$archive = 'flashgate-mcp_0.5.1_windows_x64.zip'", 1)
	pinnedGuide = strings.Replace(pinnedGuide, "IFS= read -r archive || fail 'Archive filename required.'",
		"archive='flashgate-mcp_0.5.1_linux_x64.tar.gz'", 1)
	// Both original 0.5.0 blocks, copied from the pre-change client setup.
	staleGuide, err := os.ReadFile("testdata/public-quickstart-0.5.0.txt")
	if err != nil {
		t.Fatal(err)
	}
	reader := releaseDocsMock{tagged: make(map[string][]byte), main: make(map[string][]byte)}
	projection := make(map[string]string)
	for _, name := range publicReleaseDocuments {
		reader.tagged[name] = []byte(name)
		projection[name] = supplyDigest(reader.tagged[name])
	}
	reader.tagged["README.md"] = readme
	projection["README.md"] = supplyDigest(readme)
	reader.tagged["docs/client-setup.md"] = guide
	projection["docs/client-setup.md"] = supplyDigest(guide)
	plan := publicationPlan{Authorization: publicationAuthorization{Version: "0.5.1", Action: publishRegularLatestAction}}
	authority := "https://github.com/" + publicationRepository + "/releases/download/v0.5.1/"
	direct := "## Download and verify\n"
	for _, name := range []string{"flashgate-mcp_0.5.1_windows_x64.zip", "flashgate-mcp_0.5.1_windows_arm64.zip",
		"flashgate-mcp_0.5.1_linux_x64.tar.gz", "flashgate-mcp_0.5.1_linux_arm64.tar.gz", "SHA256SUMS"} {
		direct += "[" + name + "](" + authority + name + ")\n"
	}
	_, tail, _ := strings.Cut(string(readme), "## Download and verify\n")
	_, history, _ := strings.Cut(tail, "\n## ")
	direct += "\n## " + history
	for _, tc := range []struct {
		name, readme, guide string
		pass                bool
	}{
		{"original 0.5.0 quickstarts", string(readme), string(staleGuide), false},
		{"empty anchors", string(readme), "### Windows verification and extraction\n### Linux verification and extraction\n", false},
		{"checksum on a different file", string(readme), strings.Replace(string(guide), "Get-FileHash -LiteralPath $zip", "Get-FileHash -LiteralPath $other", 1), false},
		{"version-neutral development guide", string(readme), string(guide) + "\n## Unreleased development notes\nMore examples.\n", true},
		{"matching direct links and explicit guide", direct, pinnedGuide, true},
		{"stale direct links", strings.ReplaceAll(direct, "0.5.1", "0.5.0"), pinnedGuide, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader.main["README.md"] = []byte(tc.readme)
			reader.main["docs/client-setup.md"] = []byte(tc.guide)
			err := verifyPublicReleaseDocumentation(context.Background(), reader, plan, projection)
			if (err == nil) != tc.pass {
				t.Fatalf("Unexpected public readback decision: %v", err)
			}
		})
	}
}

func TestLifecyclePublicationTerminalStates(t *testing.T) {
	dir, plan := publicationFixture(t)
	plan.Authorization.Schema = publicationAuthorizationV3
	plan.Authorization.LifecycleSHA256 = strings.Repeat("a", 64)
	for _, tt := range []struct {
		name            string
		gateErr, docErr error
		finalPhase      string
		publishedAt     string
		timeErr         bool
	}{
		{name: "complete before planned date", finalPhase: "COMPLETED", publishedAt: "2026-10-19T00:00:00Z"},
		{name: "complete after planned date", finalPhase: "COMPLETED", publishedAt: "2026-10-21T00:00:00Z"},
		{name: "public documentation drift", docErr: errors.New("wrong public documentation"), finalPhase: "PUBLISHED"},
		{name: "invalid provider time", finalPhase: "PUBLISHED", publishedAt: "invalid", timeErr: true},
		{name: "missing prewrite gate", gateErr: errors.New("wrong evidence")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mock := newPublicationMock(plan)
			mock.publishedAt = tt.publishedAt
			journal := filepath.Join(t.TempDir(), "attempt.jsonl")
			gates := func(_ []publicationAsset) error {
				if mock.writes > 0 {
					t.Fatal("provider mutation before the lifecycle recheck")
				}
				return tt.gateErr
			}
			documents := func(context.Context, publicationPlan) error { return tt.docErr }
			err := executePublicationAttempt(context.Background(), mock, plan, dir, journal, 0, plan.AuthorizationSHA256, gates, documents)
			if (err != nil) != (tt.gateErr != nil || tt.docErr != nil || tt.timeErr) {
				t.Fatalf("unexpected result: %v", err)
			}
			if tt.finalPhase == "" {
				if mock.writes != 0 {
					t.Fatal("missing gate reached a provider mutation")
				}
				return
			}
			data, err := os.ReadFile(journal)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if !strings.Contains(lines[len(lines)-1], `"Phase":"`+tt.finalPhase+`"`) ||
				mock.publishes != 1 || mock.state.Release.Draft {
				t.Fatalf("terminal state mismatch: %s", lines[len(lines)-1])
			}
		})
	}
}

func TestReleaseReadmeUpdate(t *testing.T) {
	before := []byte("# Project\n\nFlashGate v0.6.0 is planned.\n")
	for _, tt := range []struct {
		after string
		pass  bool
	}{
		{"# Project\n\nFlashGate v0.6.0 is planned.\n", false},
		{"# Project\n\n**FlashGate v0.6.0 is planned!**\n", false},
		{"# Project\n\nFlashGate v0.6.0 is planned.\n\nAnother paragraph.\n", false},
		{"# Project\n\nFlashGate v0.6.0 supports the newly qualified platform.\n", true},
	} {
		if got := releaseReadmeUpdated(before, []byte(tt.after), "0.6.0"); got != tt.pass {
			t.Errorf("releaseReadmeUpdated(%q) = %t", tt.after, got)
		}
	}
}

func TestLifecycleNewAttemptRejectsLegacyAuthorization(t *testing.T) {
	plan := publicationUnitPlan(t)
	auth, err := supplyJSON(plan.Authorization)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "authorization.json")
	if err := os.WriteFile(path, auth, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--dir", dir, "--authorization", path, "--authorization-sha256", supplyDigest(auth)}
	for _, mode := range []string{"pretag", "preflight", "download", "publish", "reclassification"} {
		if err := runPublication(args, mode); err == nil || !strings.Contains(err.Error(), "G4: new attempts") {
			t.Errorf("%s accepted legacy authorization: %v", mode, err)
		}
	}
}

func TestLifecyclePreTagRejectsForeignCandidateOrigin(t *testing.T) {
	dir, plan := publicationFixture(t)
	a := plan.Authorization
	a.Schema = publicationAuthorizationV3
	a.LifecycleSHA256 = strings.Repeat("a", 64)
	auth, err := supplyJSON(a)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "authorization.json")
	if err := os.WriteFile(path, auth, 0600); err != nil {
		t.Fatal(err)
	}
	reader := newPublicReleaseReader()
	reader.client.Transport = publicationTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/repos/"+publicationRepository+"/actions/runs/123/attempts/2" {
			t.Fatalf("Unexpected pre-tag request: %s %s", req.Method, req.URL.Path)
		}
		body := `{"id":123,"run_attempt":2,"head_sha":"foreign","path":".github/workflows/current-version-candidate.yml","status":"completed","conclusion":"success","repository":{"full_name":"` + publicationRepository + `"}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	args := []string{"--root", dir, "--dir", dir, "--authorization", path,
		"--authorization-sha256", supplyDigest(auth), "--lifecycle-evidence", filepath.Join(dir, "lifecycle.json")}
	if err := runPublicationWithPublicReader(args, "pretag", reader); err == nil || !strings.Contains(err.Error(), "G3: candidate origin: candidate run identity/status mismatch") {
		t.Fatalf("Expected pre-tag candidate origin denial, got %v", err)
	}
}

func TestLifecycleReclassificationIsReadOnly(t *testing.T) {
	plan := publicationUnitPlan(t)
	plan.Authorization.Schema = publicationAuthorizationV3
	plan.Authorization.Action = reclassifyRegularAction
	plan.Authorization.LifecycleSHA256 = strings.Repeat("a", 64)
	plan.Authorization.ExpectedLatestID = []byte("0")
	plan.Authorization.PreState = "EXACT_PUBLIC_PRERELEASE"
	plan.Authorization.ExistingReleaseID = 12
	if err := validatePublicationAuthorization(plan.Authorization); err != nil {
		t.Fatal(err)
	}
	if publicationChannel(plan.Authorization) != releaseRegular {
		t.Fatal("reclassification lost its regular-channel obligations")
	}
	mock := newPublicationMock(plan)
	if err := executePublication(context.Background(), mock, plan, t.TempDir(), filepath.Join(t.TempDir(), "attempt.jsonl")); err == nil ||
		!strings.Contains(err.Error(), "cannot perform a metadata reclassification") || mock.writes != 0 {
		t.Fatalf("reclassification entered the publisher: %v", err)
	}
	plan.Authorization.Version = "0.3.0-rc.1"
	if err := validatePublicationAuthorization(plan.Authorization); err == nil {
		t.Fatal("suffixed prerelease accepted for metadata reclassification")
	}
}

func TestLifecycleVersion10Acceptance(t *testing.T) {
	_, plan := publicationFixture(t)
	a := plan.Authorization
	for i := range plan.Assets {
		plan.Assets[i].Name = strings.ReplaceAll(plan.Assets[i].Name, a.Version, "1.0.0")
	}
	a.Version = "1.0.0"
	a.Schema = publicationAuthorizationV3
	a.Action = publishRegularLatestAction
	a.ExpectedLatestID = []byte("0")
	tree := strings.Repeat("c", 40)
	freeze := time.Date(2027, time.January, 2, 0, 0, 0, 0, time.UTC)
	evidence, review, claims := releaseEvidenceFixture(t, a, tree, plan.Assets)
	for _, present := range []bool{false, true} {
		if present {
			var err error
			evidence.Version10, err = supplyJSON(releaseQualificationOriginal{
				Schema: "flashgate-version-10-acceptance/v1", Subject: evidence.Subject, Owner: "milestone-owner", Result: "PASS",
			})
			if err != nil {
				t.Fatal(err)
			}
			review.Version10AcceptanceHash = supplyDigest(evidence.Version10)
		}
		var err error
		evidence.Review, err = supplyJSON(review)
		if err != nil {
			t.Fatal(err)
		}
		evidence.ReviewHash = supplyDigest(evidence.Review)
		data, err := supplyJSON(evidence)
		if err != nil {
			t.Fatal(err)
		}
		a.LifecycleSHA256 = supplyDigest(data)
		if err := verifyLifecycleEvidence(data, a, tree, freeze, plan.Assets, claims); (err == nil) != present {
			t.Fatalf("Version 1.0 acceptance present = %t: %v", present, err)
		}
	}
}
