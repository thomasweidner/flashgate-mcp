package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/agentskill"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

func TestSkillCLIDispatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := failIfServerRuns(t)
	code, err := runCLIWithDiagnostics(context.Background(), []string{"skill", "--help"}, &stdout, &stderr, server)
	if code != 0 || err != nil || !strings.Contains(stdout.String(), "flashgate-mcp skill install") {
		t.Fatalf("unexpected skill help: code %d, error %v, output %q", code, err, stdout.String())
	}
	stdout.Reset()
	code, err = runCLIWithDiagnostics(context.Background(), []string{"skill", "export"}, &stdout, &stderr, server)
	if code != 0 || err != nil || stderr.Len() != 0 {
		t.Fatalf("unexpected export: code %d, error %v, stderr %q", code, err, stderr.String())
	}
	archive, err := zip.NewReader(bytes.NewReader(stdout.Bytes()), int64(stdout.Len()))
	if err != nil {
		t.Fatal(err)
	}
	entry, err := archive.Open("flashgate/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	_ = entry.Close()
	stdout.Reset()
	code, err = runCLIWithDiagnostics(context.Background(),
		[]string{"skill", "install", "--client", "codex", "--client", "cursor"}, &stdout, &stderr, server)
	if code != 2 || !errors.Is(err, errInvalidCLIArguments) || stdout.Len() != 0 {
		t.Fatalf("duplicate choice not rejected: code %d, error %v", code, err)
	}
}

func TestSkillCLIErrors(t *testing.T) {
	var out, diagnostics bytes.Buffer
	for _, args := range [][]string{
		{},
		{"wrong", "--client", "codex"},
		{"install", "--client", ""},
		{"status", "--project", t.TempDir()},
	} {
		if code, err := runSkillCLI(args, &out, &diagnostics); code != 2 || !errors.Is(err, errInvalidCLIArguments) {
			t.Fatalf("accepted invalid %v: code %d, error %v", args, code, err)
		}
	}
	if code, err := runSkillCLI([]string{"status", "--client", "invalid", "--project", t.TempDir()},
		&out, &diagnostics); code != 2 || !errors.Is(err, errInvalidCLIArguments) || out.Len() != 0 {
		t.Fatalf("unexpected unsupported-client result: code %d, %v, %q", code, err, diagnostics.String())
	}
	for _, row := range []struct {
		err  error
		exit exitCategory
		want string
	}{
		{agentskill.ErrBusy, temporarilyUnavailable, "requires reconciliation"},
		{agentskill.ErrDrift, stateConflict, "foreign, modified"},
		{agentskill.ErrNotInstalled, notInstalled, "install the skill first"},
		{os.ErrPermission, insufficientPrivilege, "owned and safe"},
		{errors.Join(agentskill.ErrIncomplete, agentskill.ErrBusy), operationIncomplete, "did not confirm"},
		{errors.New("private internal data"), failure, "inspect the selected installation"},
	} {
		diagnostics.Reset()
		result := skillResult(row.err)
		result.writeDiagnostic(&diagnostics)
		if result.category != row.exit || !errors.Is(result.err, row.err) || !strings.Contains(diagnostics.String(), row.want) ||
			strings.Contains(diagnostics.String(), "private internal data") {
			t.Fatalf("unexpected skill error response: %q, %d, %v", diagnostics.String(), result.category, result.err)
		}
	}
}

type failedSkillOutput struct{}

func (failedSkillOutput) Write([]byte) (int, error) { return 0, os.ErrPermission }

type shortSkillOutput struct{}

func (shortSkillOutput) Write(data []byte) (int, error) { return max(0, len(data)-1), nil }

func TestSkillCLIAcknowledgesOutputErrors(t *testing.T) {
	var diagnostics bytes.Buffer
	if code, err := runSkillCLI([]string{"--help"}, failedSkillOutput{}, &diagnostics); code != 1 || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("unwritten help reported code %d, error %v", code, err)
	}
	if code, err := runSkillCLI([]string{"export"}, failedSkillOutput{}, &diagnostics); code != 1 || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("incomplete export reported code %d, error %v", code, err)
	}
	if code, err := runSkillCLI([]string{"export"}, shortSkillOutput{}, &diagnostics); code != 195 || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("partial export reported code %d, error %v", code, err)
	}
	missing := filepath.Join(t.TempDir(), "missing-project")
	if code, err := runSkillCLI([]string{"status", "--client", "codex", "--project", missing}, io.Discard, &diagnostics); code != 2 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing explicit project reported code %d, error %v", code, err)
	}
}

func checkSkillCLISelectedScopeAndStatus(t *testing.T, project string) {
	t.Helper()
	args := []string{"status", "--client", "codex", "--project", project}
	var output, diagnostics bytes.Buffer
	if code, err := runSkillCLI(args, &output, &diagnostics); code != 0 || err != nil || diagnostics.Len() != 0 {
		t.Fatalf("status: code %d, %v, %q", code, err, diagnostics.String())
	}
	var result agentskill.Result
	if err := json.Unmarshal(output.Bytes(), &result); err != nil || result.State != "absent" ||
		result.Target != filepath.Join(project, ".agents", "skills", agentskill.Name) {
		t.Fatalf("unexpected status: %+v, %v", result, err)
	}
	if code, err := runSkillCLI(args, failedSkillOutput{}, &diagnostics); code != 1 || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("unwritten status reported code %d, error %v", code, err)
	}
}

func TestSkillExampleEffectiveRead(t *testing.T) {
	document, err := os.ReadFile("../../internal/agentskill/flashgate/references/filesystem.md")
	if err != nil {
		t.Fatal(err)
	}
	_, fenced, found := strings.Cut(string(document), "```json\n")
	arguments, _, ends := strings.Cut(fenced, "\n```")
	if !found || !ends || !json.Valid([]byte(arguments)) {
		t.Fatal("canonical skill has no valid bounded example")
	}
	root := t.TempDir()
	const expected = "Small FlashGate example."
	testconfig.Write(t, filepath.Join(root, "notes.txt"), []byte(expected))
	sample := selectionCall(2, "read_file", arguments)
	request := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		sample,
		selectionCall(3, "read_file", `{"root_id":"unavailable","path":"notes.txt","max_bytes":64}`),
	}, "\n") + "\n"
	for _, row := range []struct {
		name, options string
		admitted      bool
	}{
		{"read_only", "", true},
		{"restricted", "[profiles]\nexcluded_tools = ['read_file']\n", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			path := writeConfig(t, configDocument(t, root, row.options+"[audit]\nenabled = false\n"))
			frames := selectionFrames(t, path, request)
			if len(frames) != 3 {
				t.Fatalf("unexpected frames: %v", frames)
			}
			var listed struct{ Result wireCatalogFixture }
			if err := json.Unmarshal([]byte(frames[0]), &listed); err != nil {
				t.Fatal(err)
			}
			visible := false
			for _, tool := range listed.Result.Tools {
				switch tool.Name {
				case "read_file":
					visible = true
				case "write_file":
					t.Fatal("read-only example admits write_file")
				}
			}
			if visible != row.admitted || strings.Contains(frames[1], expected) != row.admitted ||
				strings.Contains(frames[2], expected) {
				t.Fatalf("skill example did not follow the effective catalog and root: %v", frames)
			}
			if row.admitted && !strings.Contains(frames[2], `"isError":true`) {
				t.Fatalf("root denial not reported: %s", frames[2])
			}
		})
	}
}

const skillDiagnosticWorkload = "check:skill-scoped-usage"

func TestBL350Coverage(t *testing.T) {
	t.Run(skillDiagnosticWorkload, func(t *testing.T) {
		source, root, _ := checkFixture(t, true, "[audit]\nenabled = false\n")
		exerciseSkillDiagnostics(t, source, root)
	})
}

func TestBL350Budget(t *testing.T) {
	t.Run(skillDiagnosticWorkload, func(t *testing.T) {
		source, root, _ := checkFixture(t, true, "[audit]\nenabled = false\n")
		start := time.Now()
		exerciseSkillDiagnostics(t, source, root)
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Fatalf("skill diagnostic examples exceeded the collection budget: %s", elapsed)
		}
	})
}

func BenchmarkBL350Diagnostics(b *testing.B) {
	b.Run(skillDiagnosticWorkload, func(b *testing.B) {
		source, root, _ := checkFixture(b, true, "[audit]\nenabled = false\n")
		b.ReportAllocs()
		for b.Loop() {
			exerciseSkillDiagnostics(b, source, root)
		}
	})
}

func exerciseSkillDiagnostics(t testing.TB, configPath, root string) {
	t.Helper()
	document, err := os.ReadFile("../../internal/agentskill/flashgate/references/platform-storage.md")
	if err != nil {
		t.Fatal(err)
	}
	var help bytes.Buffer
	if code, err := runCheckCLI(context.Background(), []string{"--help"}, &help, &help); code != 0 || err != nil {
		t.Fatalf("diagnostic help: code %d, error %v", code, err)
	}
	for _, example := range []string{"flashgate-mcp check", "flashgate-mcp check --active files --root <id>"} {
		if !bytes.Contains(document, []byte("`"+example+"`")) {
			t.Fatalf("skill reference is missing the exact example %q", example)
		}
	}
	if !strings.Contains(help.String(), "flashgate-mcp check [--json]") ||
		!strings.Contains(help.String(), "check --active files [--root <id>]") ||
		bytes.Contains(document, []byte("run_active_check")) {
		t.Fatal("skill advice does not match the available local diagnostic CLI")
	}
	runCheckWorkload(t, configPath, false)
	checkEmpty(t, root)
	runCheckWorkload(t, configPath, true)
	checkEmpty(t, root)
}
