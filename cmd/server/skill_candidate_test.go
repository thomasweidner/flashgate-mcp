//go:build windows || linux

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/agentskill"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

const candidateSkillBinary = "FLASHGATE_SKILL_CANDIDATE_BINARY"

// TestBL350InstalledBinary qualifies an externally built native candidate.
// The ordinary unit suite neither builds a binary nor installs into a profile.
func TestBL350InstalledBinary(t *testing.T) {
	binary := os.Getenv(candidateSkillBinary)
	if binary == "" {
		t.Skip("requires an isolated native FlashGate candidate binary")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("candidate binary path must be absolute")
	}
	initial := skillBinaryDigest(t, binary)
	t.Logf("candidate SHA-256 %x", initial)
	t.Cleanup(func() {
		if skillBinaryDigest(t, binary) != initial {
			t.Error("candidate binary changed")
		}
	})
	project := skillCLIProject(t)
	status := func(action, want string) agentskill.Result {
		t.Helper()
		out := runSkillCandidate(t, binary, project, nil, "skill", action, "--client", "codex", "--project", project)
		var result agentskill.Result
		if err := json.Unmarshal(out, &result); err != nil || result.State != want ||
			result.Target != filepath.Join(project, ".agents", "skills", "flashgate") {
			t.Fatalf("skill %s: %s (%v)", action, out, err)
		}
		return result
	}
	if absent := status("status", "absent"); fileExists(filepath.Dir(absent.Target)) {
		t.Fatal("status created a skills directory")
	}
	if help := runSkillCandidate(t, binary, project, nil, "skill", "--help"); !bytes.Contains(help, []byte("skill update")) {
		t.Fatal("native skill help is missing the update route")
	}
	checkCandidateRefusal(t, binary, project, 5, "skill", "update", "--client", "codex", "--project", project)
	checkCandidateRefusal(t, binary, project, 2, "skill", "install", "--client", "invalid", "--project", project)
	checkCandidateRefusal(t, binary, project, 2, "skill", "install", "--client", "codex", "--project", "relative")
	for _, mode := range []string{"proxy", "auto", "service"} {
		checkCandidateRefusal(t, binary, project, 3, "--mode", mode)
	}
	checkCandidateRefusal(t, binary, project, 3, "service", "status", "--json")
	checkCandidateRefusal(t, binary, project, 6, "--mode", "stdio", "--config", filepath.Join(project, "absent.toml"))
	if fileExists(filepath.Join(project, ".agents")) {
		t.Fatal("early refusals changed the project scope")
	}
	profiles := installedSkillReadProfiles(t)
	assertInstalledStdioParity(t, binary, project, profiles[0].config)
	baseline := checkInstalledReadExample(t, binary, project, profiles,
		`{"root_id":"work","path":"notes.txt","max_bytes":64}`, false)
	installed := status("install", "installed")
	if got := status("install", "current"); got.InstalledSHA256 != installed.InstalledSHA256 {
		t.Fatal("reused installation digest changed")
	}
	if got := status("update", "current"); got.InstalledSHA256 != installed.InstalledSHA256 {
		t.Fatal("current update changed the installation digest")
	}
	readReference, err := os.ReadFile(filepath.Join(installed.Target, "references", "filesystem.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, fenced, found := strings.Cut(string(readReference), "```json\n")
	example, _, ended := strings.Cut(fenced, "\n```")
	if !found || !ended || !json.Valid([]byte(example)) {
		t.Fatal("no bounded JSON example in the installed skill")
	}
	archive := runSkillCandidate(t, binary, "", nil, "skill", "export")
	var expectedArchive bytes.Buffer
	if err := agentskill.Export(&expectedArchive); err != nil || !bytes.Equal(archive, expectedArchive.Bytes()) {
		t.Fatalf("native export differs from the deterministic binary archive: %v", err)
	}
	zipped, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	copyOfReference, err := fs.ReadFile(zipped, "flashgate/references/filesystem.md")
	if err != nil || !bytes.Equal(copyOfReference, readReference) {
		t.Fatalf("export and installed example differ: %v", err)
	}
	guided := checkInstalledReadExample(t, binary, project, profiles, example, true)
	for i, profile := range profiles {
		if !bytes.Equal(baseline[i], guided[i]) {
			t.Errorf("the %s catalog changed after local skill installation", profile.name)
		}
	}
	t.Run("explicit-diagnostics", func(t *testing.T) { checkInstalledDiagnostics(t, binary, installed.Target) })
	t.Run("lost-receipt", func(t *testing.T) { checkInstalledLostReceipt(t, binary) })
	if removed := status("uninstall", "removed"); fileExists(removed.Target) ||
		!fileExists(filepath.Join(removed.RecoveryPath, "SKILL.md")) {
		t.Fatal("uninstall failed to remove the active installation or retain recovery")
	}
	status("status", "absent")
}

func skillBinaryDigest(t *testing.T, path string) [32]byte {
	t.Helper()
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("candidate binary must be a regular file: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(data)
}

func runSkillCandidate(t *testing.T, binary, cwd string, input io.Reader, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, args...)
	command.Dir = cwd
	command.Stdin = input
	var diagnostics bytes.Buffer
	command.Stderr = &diagnostics
	out, err := command.Output()
	if err != nil || diagnostics.Len() != 0 {
		t.Fatalf("candidate %v: %v, diagnostics %q", args, err, diagnostics.String())
	}
	return out
}

func checkCandidateRefusal(t *testing.T, binary, cwd string, expected int, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, args...)
	command.Dir = cwd
	var diagnostics bytes.Buffer
	command.Stderr = &diagnostics
	output, err := command.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != expected || len(output) != 0 ||
		diagnostics.Len() == 0 || bytes.Contains(diagnostics.Bytes(), []byte(cwd)) {
		t.Fatalf("candidate refusal %v: exit=%v, stdout=%q, stderr=%q", args, err, output, &diagnostics)
	}
}

func assertInstalledStdioParity(t *testing.T, binary, project, config string) {
	t.Helper()
	const request = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
	var first []byte
	for _, args := range [][]string{{"--config", config}, {"--mode", "stdio", "--config", config}} {
		output := runSkillCandidate(t, binary, project, legacySession(strings.NewReader(request)), args...)
		frames, err := afterLegacyHandshake(output)
		if err != nil || mcpResponses(t, frames, 1)[0]["result"] == nil {
			t.Fatalf("STDIO launch %v failed: %v", args, err)
		}
		if first == nil {
			first = output
		} else if !bytes.Equal(first, output) {
			t.Fatal("explicit STDIO changed the response stream")
		}
	}
}

func installedSkillSession(t *testing.T, binary, cwd, config string, requests ...string) (map[string]json.RawMessage, []map[string]json.RawMessage) {
	t.Helper()
	input := strings.NewReader(strings.Join(requests, "\n") + "\n")
	output := runSkillCandidate(t, binary, cwd, legacySession(input), "--config", config)
	responses, err := afterLegacyHandshake(output)
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := bytes.Cut(output, []byte{'\n'})
	var init map[string]json.RawMessage
	if err := json.Unmarshal(mcpResponses(t, first, 1)[0]["result"], &init); err != nil {
		t.Fatal(err)
	}
	actual := mcpResponses(t, responses, len(requests))
	return init, actual
}

type skillReadProfile struct {
	name, config string
	admitted     bool
}

const skillExampleNote = "Small FlashGate example."

func installedSkillReadProfiles(t *testing.T) []skillReadProfile {
	t.Helper()
	root := t.TempDir()
	testconfig.Write(t, filepath.Join(root, "notes.txt"), []byte(skillExampleNote))
	const auditOff = "[audit]\nenabled = false\n"
	return []skillReadProfile{
		{"read-only", writeConfig(t, configDocument(t, root, auditOff)), true},
		{"restricted", writeConfig(t, configDocument(t, root, "[profiles]\nexcluded_tools = ['read_file']\n"+auditOff)), false},
	}
}

func checkInstalledReadExample(t *testing.T, binary, project string, profiles []skillReadProfile, arguments string, guided bool) []json.RawMessage {
	t.Helper()
	caseName := "without-skill-or-client-guidance"
	if guided {
		caseName = "installed-reference-and-instructions"
	}
	catalogs := make([]json.RawMessage, len(profiles))
	for i, profile := range profiles {
		t.Run(caseName+"/"+profile.name, func(t *testing.T) {
			init, frames := installedSkillSession(t, binary, project, profile.config,
				`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
				selectionCall(2, "read_file", arguments),
				selectionCall(3, "read_file", `{"root_id":"unavailable","path":"notes.txt","max_bytes":64}`),
				selectionCall(4, "read_file", `{"root_id":"work","path":"notes.txt","max_bytes":3}`))
			if guided {
				var instructions string
				if err := json.Unmarshal(init["instructions"], &instructions); err != nil || instructions == "" {
					t.Fatalf("production BL-216 instructions: %v", err)
				}
			}
			if bytes.Contains(init["capabilities"], []byte(`"resources"`)) || bytes.Contains(init["capabilities"], []byte(`"tasks"`)) {
				t.Fatal("unexpected optimization advertised")
			}
			catalogs[i] = frames[0]["result"]
			var catalog wireCatalogFixture
			if err := json.Unmarshal(catalogs[i], &catalog); err != nil {
				t.Fatal(err)
			}
			var names []string
			var admitted bool
			for _, tool := range catalog.Tools {
				names = append(names, tool.Name)
				if tool.Name == "write_file" {
					t.Fatal("read-only catalog admitted a write")
				}
				if tool.Name == "read_file" {
					admitted = true
				}
			}
			note := []byte(skillExampleNote)
			if admitted != profile.admitted || bytes.Contains(frames[1]["result"], note) != admitted ||
				bytes.Contains(frames[2]["result"], note) || bytes.Contains(frames[3]["result"], note) {
				t.Fatal("example failed to follow the live catalog, root or byte limit")
			}
			if admitted {
				installedSkillRefusal(t, frames[2]["result"], "")
				installedSkillRefusal(t, frames[3]["result"], "limit_exceeded")
			}
			t.Logf("production %s, server %s, tools %v", protocol.ProtocolVersion, init["serverInfo"], names)
		})
	}
	return catalogs
}

func installedSkillRefusal(t *testing.T, data json.RawMessage, category string) {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatalf("expected a tool refusal: %s (%v)", data, err)
	}
	result, err := mcptest.DecodeCallToolResult(mcpResultEnvelope(t, envelope))
	if err != nil || !result.IsError || envelope["structuredContent"] != nil {
		t.Fatalf("refusal disclosed success data: %s (%v)", data, err)
	}
	if category != "" {
		payload, ok := result.TextContent.(map[string]any)
		if !ok || payload["category"] != category {
			t.Fatalf("unexpected refusal category: %s", data)
		}
	}
}

func checkInstalledDiagnostics(t *testing.T, binary, target string) {
	data, err := os.ReadFile(filepath.Join(target, "references", "platform-storage.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range []string{"flashgate-mcp check", "flashgate-mcp check --active files --root <id>"} {
		if !bytes.Contains(data, []byte("`"+example+"`")) {
			t.Fatalf("installed diagnostic example is absent: %s", example)
		}
	}
	cfg, root, _ := checkFixture(t, true, "[audit]\nenabled = false\n")
	for _, active := range []bool{false, true} {
		args := []string{"check", "--json", "--config", cfg}
		if active {
			args = append(args, "--active", "files", "--root", "work")
		}
		var result checkReport
		if err := json.Unmarshal(runSkillCandidate(t, binary, "", nil, args...), &result); err != nil ||
			(result.ActiveFiles != nil) != active {
			t.Fatalf("unexpected diagnostic mode: %+v, %v", result, err)
		}
		if active {
			probe := result.ActiveFiles
			if probe.Selected != 1 || probe.Passed != 1 || probe.CleanupFailures != 0 || probe.UnknownPoststate != 0 ||
				probe.ResidualObjects != 0 || probe.UncertainEffects != 0 || len(probe.Results) != 1 ||
				!probe.Results[0].WriteFinalized || !probe.Results[0].Verified {
				t.Fatalf("explicit probe lacked finalization or cleanup evidence: %+v", probe)
			}
		}
		checkEmpty(t, root)
		t.Logf("diagnostic active=%t, build=%s, revisions=%v, file probe=%s", active, result.Build.Version, result.Revisions, result.FilesProbe)
	}
}

func checkInstalledLostReceipt(t *testing.T, binary string) {
	cfg, root, _ := checkFixture(t, true, "[audit]\nenabled = false\n")
	const payload = "candidate fixture effect"
	_, written := installedSkillSession(t, binary, "", cfg, selectionCall(1, "write_file",
		fmt.Sprintf(`{"root_id":"work","path":"effect.txt","content":%q}`, payload)))
	if written[0]["error"] != nil || written[0]["result"] == nil || bytes.Contains(written[0]["result"], []byte(`"isError":true`)) {
		t.Fatalf("fixture did not establish the requested write: %v", written)
	}
	// Simulate a consumer losing this write receipt. A new read establishes
	// the effect independently, without a second write request.
	_, observed := installedSkillSession(t, binary, "", cfg, selectionCall(2, "read_file",
		`{"root_id":"work","path":"effect.txt","max_bytes":64}`))
	data, err := os.ReadFile(filepath.Join(root, "effect.txt"))
	if err != nil || string(data) != payload || !bytes.Contains(observed[0]["result"], data) {
		t.Fatalf("read did not reconcile the simulated lost receipt: %v", err)
	}
	t.Log("simulated lost receipt reconciled using an admitted read, one write dispatched")
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
