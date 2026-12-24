package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestReleaseWorkflowOriginalReadback(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		data, err := publicationGit(root, append([]string{"-c", "user.name=Release Test", "-c", "user.email=release@example.invalid"}, args...)...)
		if err != nil {
			t.Fatalf("Git %v: %v", args, err)
		}
		return strings.TrimSpace(string(data))
	}
	git("init", "--quiet")
	if runtime.GOOS == "windows" {
		t.Cleanup(func() {
			// Git marks loose objects read-only on Windows.
			if err := filepath.WalkDir(filepath.Join(root, ".git", "objects"), func(name string, entry fs.DirEntry, err error) error {
				if err != nil || !entry.Type().IsRegular() {
					return err
				}
				return os.Chmod(name, 0600)
			}); err != nil {
				t.Error(err)
			}
		})
	}
	tree := func(content string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", "source.txt")
		return git("write-tree")
	}
	firstTree := tree("first base")
	secondTree := tree("advanced base")
	firstBase := git("commit-tree", firstTree, "-m", "Original base")
	secondBase := git("commit-tree", secondTree, "-p", firstBase, "-m", "Advanced base")
	prHead := git("commit-tree", firstTree, "-p", firstBase, "-m", "PR head")
	firstMerge := git("commit-tree", firstTree, "-p", firstBase, "-p", prHead, "-m", "Actual PR merge")
	frozen := git("commit-tree", secondTree, "-p", secondBase, "-p", prHead, "-m", "Frozen merge")
	proof := releaseWorkflowProof{
		Path: ".github/workflows/ci.yml", Run: 44, Attempt: 2,
		Head: frozen, TestedCommit: frozen, Tree: secondTree,
		Artifacts: map[string]releaseWorkflowArtifact{},
	}
	for i, prefix := range requiredReleaseArtifacts[proof.Path] {
		proof.Artifacts[releaseWorkflowArtifactName(prefix, proof)] = releaseWorkflowArtifact{int64(i + 100), strings.Repeat("b", 64)}
	}
	for _, mode := range []string{"exact", "PR with unbound tested merge", "foreign source", "foreign attempt", "failed job", "missing ARM64", "missing aggregate", "foreign artifact"} {
		t.Run(mode, func(t *testing.T) {
			proof := proof
			event := "push"
			if mode == "PR with unbound tested merge" {
				event = "pull_request"
				// The claimed tested commit resolves to the frozen tree. The PR
				// attempt can only prove the source head of its checkout.
				proof.Head = prHead
			}
			provider := newPublicReleaseReader()
			provider.client.Transport = publicationTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet {
					t.Fatal("quality verification attempted a write")
				}
				var value any
				switch {
				case strings.HasSuffix(req.URL.Path, "/attempts/2"):
					head, attempt := proof.Head, proof.Attempt
					if mode == "foreign source" {
						head = strings.Repeat("c", 40)
					}
					if mode == "foreign attempt" {
						attempt++
					}
					value = map[string]any{"id": proof.Run, "run_attempt": attempt, "head_sha": head, "path": proof.Path,
						"status": "completed", "conclusion": "success", "event": event,
						"repository": map[string]string{"full_name": publicationRepository}}
					if event == "pull_request" {
						value.(map[string]any)["pull_requests"] = []map[string]any{{
							"head": map[string]string{"sha": prHead}, "base": map[string]string{"sha": firstBase},
							// Even a reported merge candidate is not the run checkout.
							"merge_commit_sha": firstMerge,
						}}
					}
				case strings.HasSuffix(req.URL.Path, "/jobs"):
					if event == "pull_request" {
						t.Fatal("Jobs cannot establish the missing PR checkout identity")
					}
					var jobs []map[string]string
					for _, name := range requiredReleaseWorkflows[proof.Path] {
						conclusion := "success"
						if mode == "missing ARM64" && name == "Regression (windows-arm64)" ||
							mode == "missing aggregate" && name == "Require complete native execution evidence" {
							continue
						}
						if mode == "failed job" && name == "Linux race (arm64)" {
							conclusion = "failure"
						}
						jobs = append(jobs, map[string]string{"name": name, "status": "completed", "conclusion": conclusion})
					}
					value = map[string]any{"total_count": len(jobs), "jobs": jobs}
				case strings.Contains(req.URL.Path, "/actions/artifacts/"):
					id, _ := strconv.ParseInt(path.Base(req.URL.Path), 10, 64)
					for name, artifact := range proof.Artifacts {
						if artifact.ID == id {
							digest := artifact.SHA256
							if mode == "foreign artifact" {
								digest = strings.Repeat("d", 64)
							}
							value = map[string]any{"id": id, "name": name, "digest": "sha256:" + digest,
								"workflow_run": map[string]any{"id": proof.Run, "head_sha": proof.Head}}
						}
					}
				}
				if value == nil {
					return nil, fmt.Errorf("unknown provider request %s", req.URL.Path)
				}
				body, err := json.Marshal(value)
				if err != nil {
					return nil, err
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
			})
			if err := verifyReleaseWorkflow(context.Background(), provider, root, proof); (err == nil) != (mode == "exact") {
				t.Fatalf("Unexpected hosted proof decision: %v", err)
			}
		})
	}
}

func TestReleaseQualificationMatchesNativeProtocolTargets(t *testing.T) {
	data, err := os.ReadFile("../../docs/mcp-protocol-matrix.json")
	if err != nil {
		t.Fatal(err)
	}
	var matrix struct {
		Revisions []struct {
			Targets []struct {
				OS   string `json:"os"`
				Arch string `json:"arch"`
			} `json:"targets"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(data, &matrix); err != nil || len(matrix.Revisions) == 0 {
		t.Fatalf("protocol matrix unavailable: %v", err)
	}
	for _, revision := range matrix.Revisions {
		if len(revision.Targets) != len(candidateTargets) {
			t.Fatal("release and protocol target sets differ")
		}
		for _, target := range revision.Targets {
			lane := target.OS + "-" + target.Arch
			for _, prefix := range []string{"go-coverage-", "mcp-conformance-", "native-directory-", "native-ci-regression-", "native-ci-native-directory-"} {
				if !slices.Contains(requiredReleaseArtifacts[releaseCIWorkflow], prefix+lane) {
					t.Fatalf("release qualification omits %s%s", prefix, lane)
				}
			}
			if target.OS == "linux" && !slices.Contains(requiredReleaseArtifacts[releaseCIWorkflow], "native-ci-race-"+lane) {
				t.Fatalf("release qualification omits Linux race evidence for %s", lane)
			}
		}
	}
	proof := releaseWorkflowProof{Run: 44, Attempt: 2}
	if releaseWorkflowArtifactName("native-ci-race-linux-arm64", proof) != "native-ci-race-linux-arm64-2" ||
		releaseWorkflowArtifactName("go-coverage-linux-arm64", proof) != "go-coverage-linux-arm64-44-2" {
		t.Fatal("release qualification artifact names differ from the hosted workflows")
	}
}
