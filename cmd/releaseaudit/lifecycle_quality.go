package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

type releaseWorkflowProof struct {
	Path         string                             `json:"path"`
	Run          int64                              `json:"run"`
	Attempt      int64                              `json:"attempt"`
	Head         string                             `json:"head"`
	TestedCommit string                             `json:"testedCommit"`
	Tree         string                             `json:"tree"`
	Result       string                             `json:"result"`
	Artifacts    map[string]releaseWorkflowArtifact `json:"artifacts"`
}

type releaseWorkflowArtifact struct {
	ID     int64  `json:"id"`
	SHA256 string `json:"sha256"`
}

type releaseIntegrationDecision struct {
	Schema      string                 `json:"schema"`
	Subject     releaseSubject         `json:"subject"`
	Reviewer    string                 `json:"reviewer"`
	Independent bool                   `json:"independent"`
	Result      string                 `json:"result"`
	Runs        []releaseWorkflowProof `json:"runs"`
}

type releaseQualificationOriginal struct {
	Schema             string         `json:"schema"`
	Subject            releaseSubject `json:"subject"`
	Owner              string         `json:"owner"`
	Result             string         `json:"result"`
	Target             string         `json:"target,omitempty"`
	ArchiveSHA256      string         `json:"archiveSha256,omitempty"`
	Run                int64          `json:"run,omitempty"`
	Attempt            int64          `json:"attempt,omitempty"`
	ArtifactID         int64          `json:"artifactId,omitempty"`
	VerificationSHA256 string         `json:"verificationSha256,omitempty"`
}

const releaseCIWorkflow = ".github/workflows/ci.yml"
const releaseMetadataWorkflow = ".github/workflows/metadata-regression.yml"

var requiredReleaseWorkflows, requiredReleaseArtifacts = nativeReleaseRequirements()

func nativeReleaseRequirements() (map[string][]string, map[string][]string) {
	jobs := map[string][]string{
		releaseCIWorkflow: {"Project quality (exact PR head)", "Select native platforms",
			"Require complete native execution evidence", "Test (windows)", "Test (linux)", "Lint"},
		releaseMetadataWorkflow: {"Select native metadata hosts"},
	}
	artifacts := make(map[string][]string)
	for _, target := range candidateTargets {
		goarch := target.Architecture
		if goarch == "x64" {
			goarch = "amd64"
		}
		lane := target.Platform + "-" + goarch
		jobs[releaseCIWorkflow] = append(jobs[releaseCIWorkflow], "Regression ("+lane+")", "Native directory ("+lane+")")
		artifacts[releaseCIWorkflow] = append(artifacts[releaseCIWorkflow], "go-coverage-"+lane, "mcp-conformance-"+lane,
			"native-directory-"+lane, "native-ci-regression-"+lane, "native-ci-native-directory-"+lane)
		metadataOS := "Windows"
		if target.Platform == "linux" {
			metadataOS = "Linux"
			jobs[releaseCIWorkflow] = append(jobs[releaseCIWorkflow], "Linux race ("+goarch+")")
			artifacts[releaseCIWorkflow] = append(artifacts[releaseCIWorkflow], "native-ci-race-"+lane)
		}
		jobs[releaseMetadataWorkflow] = append(jobs[releaseMetadataWorkflow], metadataOS+" metadata ("+target.Architecture+")")
		artifacts[releaseMetadataWorkflow] = append(artifacts[releaseMetadataWorkflow], "metadata-"+target.Platform+"-"+target.Architecture)
	}
	return jobs, artifacts
}

func releaseWorkflowArtifactName(prefix string, proof releaseWorkflowProof) string {
	if strings.HasPrefix(prefix, "native-ci-") {
		return fmt.Sprintf("%s-%d", prefix, proof.Attempt)
	}
	return fmt.Sprintf("%s-%d-%d", prefix, proof.Run, proof.Attempt)
}

func releaseIntegration(raw []byte, subject releaseSubject) (releaseIntegrationDecision, error) {
	var decision releaseIntegrationDecision
	if strictPublicationBytes(raw, &decision) != nil ||
		decision.Schema != "flashgate-release-integration-review/v1" || decision.Subject != subject ||
		decision.Result != "PASS" || !decision.Independent || !publicationApprovalPattern.MatchString(decision.Reviewer) ||
		len(decision.Runs) != len(requiredReleaseWorkflows) {
		return decision, errors.New("G3: missing exact independent integration decision")
	}
	seen := make(map[string]bool)
	for _, proof := range decision.Runs {
		if requiredReleaseWorkflows[proof.Path] == nil || seen[proof.Path] ||
			proof.Run < 1 || proof.Attempt < 1 || !commitPattern.MatchString(proof.Head) || !commitPattern.MatchString(proof.TestedCommit) ||
			proof.Tree != subject.SourceTree || proof.Result != "PASS" {
			return decision, errors.New("G3: missing, failed or foreign hosted qualification")
		}
		expected := requiredReleaseArtifacts[proof.Path]
		if len(proof.Artifacts) != len(expected) {
			return decision, errors.New("G3: missing original qualification artifacts")
		}
		artifactIDs := make(map[int64]bool)
		for _, prefix := range expected {
			name := releaseWorkflowArtifactName(prefix, proof)
			artifact := proof.Artifacts[name]
			if artifact.ID < 1 || !hashPattern.MatchString(artifact.SHA256) || artifactIDs[artifact.ID] {
				return decision, errors.New("G3: invalid or foreign qualification artifact anchor")
			}
			artifactIDs[artifact.ID] = true
		}
		seen[proof.Path] = true
	}
	return decision, nil
}

func verifyQualificationOriginal(raw []byte, anchor string, expected releaseQualificationOriginal) bool {
	var original releaseQualificationOriginal
	if len(raw) == 0 || supplyDigest(raw) != anchor || strictPublicationBytes(raw, &original) != nil ||
		!publicationApprovalPattern.MatchString(original.Owner) {
		return false
	}
	expected.Owner = original.Owner
	expected.Result = "PASS"
	if expected.Target != "" {
		if !hashPattern.MatchString(original.VerificationSHA256) {
			return false
		}
		expected.VerificationSHA256 = original.VerificationSHA256
	}
	return original == expected
}

func verifyNativeArchiveOriginals(dir string, a publicationAuthorization, originals map[string][]byte) error {
	root, err := supplyOpen(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	manifest, err := readPublicationCandidate(root, a.ManifestSHA256)
	if err != nil {
		return err
	}
	for _, record := range manifest.Records {
		raw := originals[record.Platform+"/"+record.Architecture]
		if raw == nil {
			continue
		}
		var proof releaseQualificationOriginal
		if strictPublicationBytes(raw, &proof) != nil || proof.VerificationSHA256 != record.VerificationSHA256 {
			return errors.New("G3: Stable decision does not bind the actual archived verifier report")
		}
		report, err := supplyRead(root, "candidate/"+record.VerificationEvidence)
		if err != nil || supplyDigest(report) != proof.VerificationSHA256 ||
			validateVerificationEvidence(report, record) != nil {
			return errors.New("G3: the original Stable archive verification is missing or foreign")
		}
	}
	return nil
}

func verifyReleaseWorkflow(ctx context.Context, g *githubPublication, root string, proof releaseWorkflowProof) error {
	fail := func() error { return fmt.Errorf("G3: hosted qualification unavailable or foreign for %s", proof.Path) }
	observedTree, err := publicationGit(root, "rev-parse", proof.TestedCommit+"^{tree}")
	if err != nil || strings.TrimSpace(string(observedTree)) != proof.Tree {
		return fail()
	}
	var run struct {
		ID         int64  `json:"id"`
		Attempt    int64  `json:"run_attempt"`
		Head       string `json:"head_sha"`
		Path       string `json:"path"`
		Event      string `json:"event"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	endpoint := fmt.Sprintf("/actions/runs/%d/attempts/%d", proof.Run, proof.Attempt)
	_, err = g.readJSON(ctx, endpoint, &run, false)
	name, _, _ := strings.Cut(run.Path, "@")
	if err != nil || run.ID != proof.Run || run.Attempt != proof.Attempt || run.Head != proof.Head ||
		name != proof.Path || run.Status != "completed" || run.Conclusion != "success" ||
		run.Repository.FullName != publicationRepository {
		return fail()
	}
	// The attempt metadata identifies the PR head, not its synthetic checkout.
	// Reuse a run whose event SHA identifies the checkout in every required job.
	if run.Event == "pull_request" {
		return fmt.Errorf("G3: %s PR attempt does not bind its tested merge commit; use existing exact push qualification", proof.Path)
	}
	if proof.TestedCommit != run.Head ||
		(run.Event != "push" && (run.Event != "workflow_dispatch" || proof.Path != releaseMetadataWorkflow)) {
		return fail()
	}
	var jobs struct {
		Total int `json:"total_count"`
		Jobs  []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"jobs"`
	}
	if _, err := g.readJSON(ctx, endpoint+"/jobs?per_page=100", &jobs, false); err != nil || jobs.Total != len(jobs.Jobs) {
		return fail()
	}
	for _, required := range requiredReleaseWorkflows[proof.Path] {
		count := 0
		for _, job := range jobs.Jobs {
			if job.Name == required {
				if job.Status != "completed" || job.Conclusion != "success" {
					return fail()
				}
				count++
			}
		}
		if count != 1 {
			return fail()
		}
	}
	for name, anchor := range proof.Artifacts {
		var metadata struct {
			ID     int64  `json:"id"`
			Name   string `json:"name"`
			Digest string `json:"digest"`
			Run    struct {
				ID   int64  `json:"id"`
				Head string `json:"head_sha"`
			} `json:"workflow_run"`
		}
		_, err := g.readJSON(ctx, fmt.Sprintf("/actions/artifacts/%d", anchor.ID), &metadata, false)
		if err != nil || metadata.ID != anchor.ID || metadata.Name != name ||
			metadata.Digest != "sha256:"+anchor.SHA256 || metadata.Run.ID != proof.Run || metadata.Run.Head != proof.Head {
			return fail()
		}
	}
	return nil
}
