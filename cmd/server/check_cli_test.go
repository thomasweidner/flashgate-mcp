package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/runtimecheck"
)

func checkFixture(t testing.TB, writable bool, audit string) (string, string, string) {
	t.Helper()
	first, second := t.TempDir(), t.TempDir()
	settings := "work.allowed_capabilities = ['files.read', 'files.write']\nother.path = " + quotedConfigPath(t, second) +
		"\nother.allowed_capabilities = ['files.read']\n" + profileSettings(!writable)
	return writeConfig(t, configDocument(t, first, settings+audit)), first, second
}

func invokeCheck(t testing.TB, args ...string) (int, checkReport, string) {
	t.Helper()
	var out, diagnostics bytes.Buffer
	code := runMain(context.Background(), append([]string{"check", "--json"}, args...), &out, &diagnostics,
		func(context.Context, string) error { t.Fatal("check entered the MCP server"); return nil })
	var report checkReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("check report failed to decode: %v (%s)", err, diagnostics.String())
	}
	return code, report, out.String()
}

func checkEmpty(t testing.TB, root string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("unexpected root effect: count=%d, error=%v", len(entries), err)
	}
}

func assertPassiveProfileCheck(t *testing.T, path string, wantExit int, wantCode string) checkReport {
	t.Helper()
	exit, report, jsonOutput := invokeCheck(t, "--config", path)
	if exit != wantExit || report.Code != wantCode || report.Config != "ok" || report.Roots != "bound" {
		t.Fatalf("check exit=%d, report=%+v", exit, report)
	}

	var output, diagnostics bytes.Buffer
	textExit := runMain(t.Context(), []string{"check", "--config", path}, &output, &diagnostics,
		func(context.Context, string) error { t.Fatal("check entered the MCP server"); return nil })
	if textExit != exit || diagnostics.Len() != 0 {
		t.Fatalf("text exit=%d, diagnostic bytes=%d; JSON exit=%d", textExit, diagnostics.Len(), exit)
	}
	textReport := output.String()
	for _, line := range []string{
		"FlashGate check: " + wantCode + "\n",
		"configuration: ok; roots: bound\n",
		"Identity: " + report.Identity + "; backend: " + string(report.Backend) + "; audit: " + report.Audit + "\n",
		"; files: " + report.Files + "\n",
	} {
		if !strings.Contains(textReport, line) {
			t.Fatalf("missing shared observation %q", line)
		}
	}
	for _, diagnostic := range []string{jsonOutput, textReport} {
		assertNoHostPathLeak(t, diagnostic)
		if len(diagnostic) > 4096 || strings.Contains(diagnostic, "profile_probe_root") ||
			strings.Contains(diagnostic, "unmeasured effective profile") || strings.Contains(diagnostic, "invalid profile wire binding") {
			t.Fatal("passive check exceeded its output bound or disclosed private details")
		}
	}
	if report.FilesProbe != "not_checked" || report.ActiveFiles != nil {
		t.Fatalf("passive check reported an active probe: %+v", report)
	}
	if wantExit == 0 {
		if report.Identity != "bound" || report.Files != "supported" || report.FilesAdmission == nil {
			t.Fatalf("supported profile did not report passive observations: %+v", report)
		}
	} else if report.Identity != "not_checked" || report.Backend != "" || report.Files != "not_checked" ||
		report.FilesAdmission != nil || strings.Contains(textReport, "Files authorization:") {
		t.Fatalf("rejected profile reported observations that did not run: %+v", report)
	}
	return report
}

func TestCheckCLIPropagatesOutputFailureWithoutFilesystemEffects(t *testing.T) {
	source, first, second := checkFixture(t, true, "[audit]\nenabled = false\n")
	for _, test := range []struct {
		name string
		args []string
	}{
		{"help", []string{"--help"}},
		{"plain report", []string{"--config", source}},
		{"JSON report", []string{"--config", source, "--json"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			code, err := runCheckCLI(t.Context(), test.args, &checkOutputFailure{remaining: 0}, io.Discard)
			if code != 1 || !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("failed check output was reported as code %d, error %v", code, err)
			}
			checkEmpty(t, first)
			checkEmpty(t, second)
		})
	}
}

func TestCheckCLISelectionAndRedaction(t *testing.T) {
	source, first, second := checkFixture(t, true, "[audit]\nenabled = false\n")
	for _, tt := range []struct {
		name        string
		options     []string
		exit        int
		code        string
		selected    int
		passed      int
		rootDenials int
	}{
		{"default", nil, 0, "ok", 1, 1, 0},
		{"explicit", []string{"--root", "work"}, 0, "ok", 1, 1, 0},
		{"denied", []string{"--root", "other"}, 4, "files_check_failed", 1, 0, 1},
		{"all", []string{"--all_roots"}, 1, "files_check_failed", 2, 1, 1},
		{"all-first", []string{"--all_roots", "--root", "unknown"}, 1, "files_check_failed", 2, 1, 1},
		{"root-first", []string{"--root", "work", "--all_roots"}, 1, "files_check_failed", 2, 1, 1},
		{"unknown", []string{"--root", "unknown"}, 2, "unknown_root", 0, 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--config", source, "--active", "files"}, tt.options...)
			exit, report, wire := invokeCheck(t, args...)
			if exit != tt.exit || report.Code != tt.code {
				t.Fatalf("exit=%d, report=%+v", exit, report)
			}
			if strings.Contains(wire, "FlashGate_Test_") || strings.Contains(wire, `"work"`) || strings.Contains(wire, `"other"`) {
				t.Fatal("check exposed private operands")
			}
			if tt.selected != 0 {
				result := report.ActiveFiles
				if result == nil || result.Selected != tt.selected || result.Checked != tt.selected || result.Passed != tt.passed {
					t.Fatalf("unexpected root outcomes: %+v", result)
				}
				var denials int
				for _, item := range result.Results {
					if item.Admission == "denied" && item.Effect == fs.IONoEffect {
						denials++
					}
				}
				if denials != tt.rootDenials {
					t.Fatalf("denials = %d, want %d", denials, tt.rootDenials)
				}
			}
			checkEmpty(t, first)
			checkEmpty(t, second)
		})
	}
}

func TestCheckCLIInvalidAndUnavailable(t *testing.T) {
	for _, args := range [][]string{
		{"--active"}, {"--active", "fs"}, {"--all_roots"}, {"--root", "work"},
		{"--active", "files", "--root", "../bad", "--all_roots"}, {"--active", "files", "--path", "data"},
		{"--repair"}, {"--config", "rel.toml"}, {"--json", "--json"}, {"--help", "--json"},
	} {
		var out, diagnostics bytes.Buffer
		exit := runMain(t.Context(), append([]string{"check"}, args...), &out, &diagnostics, nil)
		if exit != 2 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "Use check --help") {
			t.Fatalf("arguments %q were not rejected safely: exit=%d, stderr=%s", args, exit, diagnostics.String())
		}
	}
	var help bytes.Buffer
	if runMain(t.Context(), []string{"check", "--help"}, &help, &help, nil) != 0 || !strings.Contains(help.String(), "--all_roots") {
		t.Fatalf("missing check help: %s", &help)
	}
	missing := filepath.Join(t.TempDir(), "missing.toml")
	invalid := writeConfig(t, "[invalid]")
	for _, item := range []struct{ file, category string }{{missing, "missing_config"}, {invalid, "invalid_config"}} {
		exit, report, _ := invokeCheck(t, "--config", item.file)
		if exit != 6 || report.Config != item.category || report.Roots != "not_checked" {
			t.Fatalf("unsafe config classification: exit=%d, report=%+v", exit, report)
		}
	}
}

func TestCheckCLIAuditAndReadOnly(t *testing.T) {
	const auditSettings = "[audit]\nfailure_policy = 'audit_required'\nrequired_operations = ['filesystem.write', 'filesystem.delete']\n"
	healthy, healthyRoot, _ := checkFixture(t, true, auditSettings)
	exit, checked, _ := invokeCheck(t, "--config", healthy, "--active", "files")
	if exit != 0 || checked.ActiveFiles == nil || !checked.ActiveFiles.Results[0].Passed() {
		t.Fatalf("healthy required-audit fixture failed: %+v", checked.ActiveFiles)
	}
	events := readWireAudit(t, filepath.Join(filepath.Dir(healthy), "audit"), healthyRoot, healthy)
	intents := map[string]wireAuditEvent{}
	for _, event := range events {
		if event.Phase == "intent" {
			intents[event.Operation] = event
		}
	}
	for _, operation := range []string{"filesystem.write", "filesystem.delete"} {
		intent := intents[operation]
		var decision, outcome bool
		for _, event := range events {
			if event.Operation == operation && bytes.Equal(event.Request, intent.Request) {
				decision = decision || event.Phase == "decision" && event.Reason == audit.Allowed && event.ID == intent.Parent
				outcome = outcome || event.Phase == "outcome" && event.Reason == audit.Completed && event.Parent == intent.ID
			}
		}
		if intent.ID == "" || len(intent.Request) == 0 || !decision || !outcome {
			t.Fatalf("unbound required audit evidence for %s", operation)
		}
	}
	checkEmpty(t, healthyRoot)

	source, first, _ := checkFixture(t, true, auditSettings)
	store := filepath.Join(filepath.Dir(source), "audit")
	exit, passive, _ := invokeCheck(t, "--config", source)
	if exit != 0 || passive.Audit != "configured" || passive.ActiveFiles != nil {
		t.Fatalf("unexpected passive report: %+v", passive)
	}
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatalf("passive check touched audit store: %v", err)
	}
	if err := os.WriteFile(store, []byte("audit store unavailable"), 0o600); err != nil {
		t.Fatal(err)
	}
	if passive := assertPassiveProfileCheck(t, source, 0, "ok"); passive.Audit != "configured" {
		t.Fatalf("passive check lost the configured audit status: %+v", passive)
	}
	if present, err := os.ReadFile(store); err != nil || string(present) != "audit store unavailable" {
		t.Fatalf("passive check modified the audit fixture: %q, %v", present, err)
	}
	exit, report, _ := invokeCheck(t, "--config", source, "--active", "files")
	if exit != 196 || report.ActiveFiles == nil || report.ActiveFiles.Results[0].Code != "audit_unavailable" ||
		report.ActiveFiles.Results[0].Effect != fs.IONoEffect {
		t.Fatalf("required audit was bypassed: %+v", report.ActiveFiles)
	}
	if present, err := os.ReadFile(store); err != nil || string(present) != "audit store unavailable" {
		t.Fatalf("unavailable audit fixture was modified: %q, %v", present, err)
	}
	checkEmpty(t, first)

	readOnly, first, _ := checkFixture(t, false, auditSettings)
	if exit, passive, _ := invokeCheck(t, "--config", readOnly); exit != 0 || passive.Files != "supported" ||
		passive.FilesProbe != "not_checked" || passive.FilesAdmission == nil || passive.FilesAdmission.Allowed != 0 ||
		passive.FilesAdmission.Denied != 2 || passive.ActiveFiles != nil {
		t.Fatalf("passive read-only decision was not effect-free and explicit: %+v", passive)
	}
	readOnlyStore := filepath.Join(filepath.Dir(readOnly), "audit")
	if _, err := os.Stat(readOnlyStore); !os.IsNotExist(err) {
		t.Fatalf("passive authorization opened the audit store: %v", err)
	}
	exit, report, _ = invokeCheck(t, "--config", readOnly, "--active", "files")
	if exit != 4 || report.ActiveFiles == nil || report.ActiveFiles.Results[0].Admission != "denied" {
		t.Fatalf("read-only profile was bypassed: %+v", report.ActiveFiles)
	}
	deniedEvents := readWireAudit(t, readOnlyStore, first, readOnly)
	var denials int
	for _, event := range deniedEvents {
		if event.Phase == "intent" || event.Phase == "outcome" {
			t.Fatalf("preflight denial dispatched an operation: %+v", event)
		}
		if event.Phase == "decision" && event.Operation == "filesystem.write" &&
			(event.Reason == audit.GrantDenied || event.Reason == audit.RiskDenied || event.Reason == audit.RootDenied) && len(event.Request) > 0 {
			denials++
		}
	}
	if denials != 1 {
		t.Fatalf("expected one actual denied diagnostic decision, got %d: %+v", denials, deniedEvents)
	}
	checkEmpty(t, first)
}

func TestCheckTextReportsSamePassiveOutcome(t *testing.T) {
	source, root, _ := checkFixture(t, false, "[audit]\nenabled = false\n")
	exit, report, _ := invokeCheck(t, "--config", source)
	var out bytes.Buffer
	if textExit := runMain(t.Context(), []string{"check", "--config", source}, &out, &out, nil); textExit != exit {
		t.Fatalf("text exit=%d, JSON exit=%d", textExit, exit)
	}
	for _, expected := range []string{
		"FlashGate check: " + report.Code, "configuration: " + report.Config, "roots: " + report.Roots,
		"Identity: " + report.Identity, "backend: " + string(report.Backend), "files: " + report.Files,
	} {
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("missing shared observation %q in %s", expected, &out)
		}
	}
	checkEmpty(t, root)
}

func TestCheckTextReportsActiveCountsAndUnknownObservations(t *testing.T) {
	source, first, second := checkFixture(t, true, "[audit]\nenabled = false\n")
	args := []string{"--config", source, "--active", "files", "--all_roots"}
	exit, report, _ := invokeCheck(t, args...)
	var text bytes.Buffer
	textExit, err := runCheckCLI(t.Context(), args, &text, io.Discard)
	if textExit != exit || err != nil || exit != 1 || report.ActiveFiles == nil {
		t.Fatalf("active text exit=%d, JSON exit=%d, error=%v", textExit, exit, err)
	}
	for _, line := range []string{
		"Active files: 1 passed, 2 checked, 2 selected, 0 detail rows omitted",
		"Root 1: denied, admission=denied", "written=unknown, read=unknown",
		"Root 2: ok, admission=allowed", "verified=true, cleanup=removed, poststate=absent",
	} {
		if !strings.Contains(text.String(), line) {
			t.Errorf("missing active observation %q in %s", line, &text)
		}
	}
	for _, boundary := range []int{0, 1, 2} {
		if err := writeCheckText(&checkOutputFailure{remaining: boundary}, report); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("write failure at output boundary %d: %v", boundary, err)
		}
	}
	for _, options := range [][]string{{"--help"}, {"--config", source, "--json"}} {
		if status, err := runCheckCLI(t.Context(), options, new(checkOutputFailure), io.Discard); status != 1 || !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("closed output did not fail for %v: exit=%d, err=%v", options, status, err)
		}
	}
	checkEmpty(t, first)
	checkEmpty(t, second)
}

func TestCheckTextAndJSONPreserveOmittedSafetyFindings(t *testing.T) {
	for _, safety := range []struct {
		name                        string
		present, unknown, uncertain int
	}{
		{"remaining object", 1, 0, 0},
		{"unknown effect", 0, 1, 1},
	} {
		t.Run(safety.name, func(t *testing.T) {
			rows := make([]fsapp.FileRootResult, 32)
			for i := range rows {
				rows[i] = fsapp.FileRootResult{Position: i + 1, FileCheck: fsapp.FileCheck{Code: "ok", Cleanup: "removed", Poststate: "absent"}}
			}
			view := checkReport{ActiveFiles: &fsapp.FilesReport{
				Selected: 33, Checked: 33, Passed: 32, Omitted: 1, CleanupFailures: 1, ResidualObjects: safety.present,
				UnknownPoststate: safety.unknown, UncertainEffects: safety.uncertain, Results: rows,
			}}
			view.Code = "files_check_failed"
			var text bytes.Buffer
			if err := writeCheckText(&text, view); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			var decoded checkReport
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			files := decoded.ActiveFiles
			line := fmt.Sprintf("cleanup failures=1, residual objects=%d, unknown poststate=%d, uncertain effects=%d", safety.present, safety.unknown, safety.uncertain)
			if decoded.Code != "files_check_failed" || files.CleanupFailures != 1 || files.ResidualObjects != safety.present ||
				files.UnknownPoststate != safety.unknown || files.UncertainEffects != safety.uncertain || len(files.Results) != 32 ||
				!strings.Contains(text.String(), line) || len(raw) > 16*1024 || text.Len() > 16*1024 ||
				strings.Contains(text.String(), "Root 33:") || strings.Contains(string(raw), "FlashGate_Test_") {
				t.Fatalf("unsafe output projection: %s\n%s", raw, &text)
			}
		})
	}
}

func TestActiveCheckTextReportsLateOutputFailures(t *testing.T) {
	t.Parallel()
	report := checkReport{
		ActiveFiles: &fsapp.FilesReport{
			Selected: 1, Checked: 1, ResidualObjects: 1,
			Results: []fsapp.FileRootResult{{Position: 1}},
		},
	}
	var control bytes.Buffer
	if err := writeCheckText(&control, report); err != nil ||
		!strings.Contains(control.String(), "residual objects=1") || !strings.Contains(control.String(), "Root 1:") {
		t.Fatalf("complete report omitted its safety or root details: %v", err)
	}
	for _, boundary := range []int{2, 3} {
		if err := writeCheckText(&checkOutputFailure{remaining: boundary}, report); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("failed safety or root output write %d returned %v", boundary, err)
		}
	}
}

type checkOutputFailure struct{ remaining int }

func (w *checkOutputFailure) Write(data []byte) (int, error) {
	if w.remaining == 0 {
		return 0, io.ErrClosedPipe
	}
	w.remaining--
	return len(data), nil
}

func TestCheckExitKeepsIncompleteEffects(t *testing.T) {
	report := checkReport{
		Report:      runtimecheck.Report{Code: "ok", Config: "ok", Roots: "bound"},
		ActiveFiles: &fsapp.FilesReport{Selected: 1, Checked: 1, Passed: 1, NativeEffects: 1},
	}
	var out bytes.Buffer
	if result := reportCheck(report, io.ErrClosedPipe, true, &out); result.category != operationIncomplete ||
		!strings.Contains(out.String(), `"code":"audit_cleanup_incomplete"`) {
		t.Fatalf("audit cleanup failure lost the observed effects: %d %q", result.category, &out)
	}
	if result := reportCheck(report, nil, false, new(checkOutputFailure)); result.category != operationIncomplete ||
		!errors.Is(result.err, io.ErrClosedPipe) {
		t.Fatalf("undelivered active check result: %d %v", result.category, result.err)
	}
	report.Code = "files_check_failed"
	report.ActiveFiles.UnknownPoststate = 1
	if checkExit(report) != operationIncomplete {
		t.Fatal("unknown native effects projected as a known failure")
	}
	report.ActiveFiles = nil
	for code, expected := range map[string]exitCategory{
		"missing_default_root": notConfigured,
		"unsupported":          notImplemented,
	} {
		report.Code = code
		if got := checkExit(report); got != expected {
			t.Errorf("%s: exit %d, want %d", code, got, expected)
		}
	}
}

func TestActiveCheckExitUsesCompletedProbeOutcomes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		passive runtimecheck.Admission
		active  fsapp.FilesReport
		want    exitCategory
	}{
		{"active denial after passive allowance", runtimecheck.Admission{Allowed: 1},
			fsapp.FilesReport{Selected: 1, Checked: 1, DeniedWithoutEffect: 1}, insufficientPrivilege},
		{"active failure after passive denial", runtimecheck.Admission{Denied: 1},
			fsapp.FilesReport{Selected: 1, Checked: 1}, failure},
		{"unvisited root after active denial", runtimecheck.Admission{Denied: 2},
			fsapp.FilesReport{Selected: 2, Checked: 1, DeniedWithoutEffect: 1}, failure},
		{"mixed active denial and failure", runtimecheck.Admission{Denied: 2},
			fsapp.FilesReport{Selected: 2, Checked: 2, DeniedWithoutEffect: 1}, failure},
		{"active denial with confirmed effects", runtimecheck.Admission{Denied: 1},
			fsapp.FilesReport{Selected: 1, Checked: 1, NativeEffects: 1}, failure},
		{"active denial with uncertain effects", runtimecheck.Admission{Denied: 2},
			fsapp.FilesReport{Selected: 2, Checked: 2, DeniedWithoutEffect: 1, NativeEffects: 1, UncertainEffects: 1}, operationIncomplete},
		{"required audit unavailable after passive denial", runtimecheck.Admission{Denied: 1},
			fsapp.FilesReport{Selected: 1, Checked: 1, AuditUnavailable: 1}, temporarilyUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := checkReport{
				Report:         runtimecheck.Report{Code: "files_check_failed", Config: "ok", Roots: "bound"},
				FilesAdmission: &tc.passive,
				ActiveFiles:    &tc.active,
			}
			if got := reportCheck(report, nil, true, io.Discard).category; got != tc.want {
				t.Fatalf("exit %d, want %d", got, tc.want)
			}
		})
	}
}

func TestCheckCLINativePreconditions(t *testing.T) {
	const write = "work.allowed_capabilities = ['files.read', 'files.write']\n"
	for _, tc := range []struct {
		name, settings, code string
		exit                 int
	}{
		{"type_denied", "work.allowed_extensions = ['.csv']\nwork.allow_files_without_extension = false\n", "denied", 4},
		{"extensionless", "work.allowed_extensions = ['.csv']\nwork.allow_files_without_extension = true\n", "ok", 0},
		{"excluded", "work.excluded_paths = ['FlashGate_Test_*']\n", "denied", 4},
		{"write_limit", "max_write_size = 1\n", "resource_limit", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			original := filepath.Join(root, "existing.csv")
			if err := os.WriteFile(original, []byte("untouched"), 0o600); err != nil {
				t.Fatal(err)
			}
			source := writeConfig(t, configDocument(t, root, write+tc.settings+profileSettings(false)+"[audit]\nenabled = false\n"))
			exit, report, _ := invokeCheck(t, "--config", source, "--active", "files")
			if report.ActiveFiles == nil || len(report.ActiveFiles.Results) != 1 {
				t.Fatalf("missing selected root observation: %+v", report)
			}
			result := report.ActiveFiles.Results[0]
			passed := tc.exit == 0
			if exit != tc.exit || result.Code != tc.code || result.Passed() != passed ||
				(!passed && result.Effect != fs.IONoEffect) {
				t.Fatalf("exit=%d, diagnostic observation=%+v", exit, result)
			}
			if tc.name == "excluded" && (report.FilesAdmission == nil || report.FilesAdmission.Denied != 0) {
				t.Fatalf("excluded file fixture must reach an active-only denial: %+v", report.FilesAdmission)
			}
			content, readErr := os.ReadFile(original)
			entries, dirErr := os.ReadDir(root)
			if readErr != nil || string(content) != "untouched" || dirErr != nil || len(entries) != 1 {
				t.Fatalf("fixture effects: %q, %v, %v, %v", content, readErr, entries, dirErr)
			}
		})
	}
	root := filepath.Join(t.TempDir(), "absent-root")
	source := writeConfig(t, configDocument(t, root, ""))
	exit, report, _ := invokeCheck(t, "--config", source, "--active", "files")
	if exit != 6 || report.Config != "ok" || report.Roots != "root_not_found" || report.ActiveFiles != nil {
		t.Fatalf("missing root exit=%d, result=%+v", exit, report)
	}
}

const trustedConfigWorkload = "check:trusted-configuration-override"

func TestBL223Coverage(t *testing.T) {
	t.Run(trustedConfigWorkload, func(t *testing.T) {
		configPath, root, secondary := checkFixture(t, true, "[audit]\nenabled = false\n")
		exerciseTrustedConfig(t, configPath, root, secondary)
	})
}

func TestBL223Budget(t *testing.T) {
	t.Run(trustedConfigWorkload, func(t *testing.T) {
		configPath, root, secondary := checkFixture(t, true, "[audit]\nenabled = false\n")
		start := time.Now()
		exerciseTrustedConfig(t, configPath, root, secondary)
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Fatalf("trusted configuration fixture exceeded its collection budget: %s", elapsed)
		}
	})
}

func BenchmarkBL223TrustedConfig(b *testing.B) {
	b.Run(trustedConfigWorkload, func(b *testing.B) {
		configPath, root, secondary := checkFixture(b, true, "[audit]\nenabled = false\n")
		b.ReportAllocs()
		for b.Loop() {
			exerciseTrustedConfig(b, configPath, root, secondary)
		}
	})
}

func exerciseTrustedConfig(t testing.TB, configPath, root, secondary string) {
	t.Helper()
	runCheckWorkload(t, configPath, false)
	missing := filepath.Join(filepath.Dir(configPath), "absent-override.toml")
	exit, report, raw := invokeCheck(t, "--config", missing)
	if exit != int(notConfigured) || report.Code != "missing_config" || report.Roots != "not_checked" ||
		report.ActiveFiles != nil || len(raw) > 4096 {
		t.Fatalf("selected absent override returned exit %d and an unexpected report: %+v", exit, report)
	}
	checkEmpty(t, root)
	checkEmpty(t, secondary)
}

func TestBL380Coverage(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(checkWorkload(active), func(t *testing.T) {
			source, root, _ := checkFixture(t, true, "[audit]\nenabled = false\n")
			runCheckWorkload(t, source, active)
			checkEmpty(t, root)
			if active {
				t.Run("audit_and_denial", TestCheckCLIAuditAndReadOnly)
				t.Run("omitted_safety", TestCheckTextAndJSONPreserveOmittedSafetyFindings)
			}
		})
	}
}

func TestBL380Budget(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(checkWorkload(active), func(t *testing.T) {
			source, root, _ := checkFixture(t, true, "[audit]\nenabled = false\n")
			start := time.Now()
			runCheckWorkload(t, source, active)
			if actual := time.Since(start); actual > 10*time.Second {
				t.Fatalf("fixture exceeded the 10-second collection budget: %s", actual)
			}
			checkEmpty(t, root)
		})
	}
}

func BenchmarkBL380Runtime(b *testing.B) {
	for _, active := range []bool{false, true} {
		b.Run(checkWorkload(active), func(b *testing.B) {
			source, root, _ := checkFixture(b, true, "[audit]\nenabled = false\n")
			b.ReportAllocs()
			for b.Loop() {
				runCheckWorkload(b, source, active)
			}
			checkEmpty(b, root)
		})
	}
}

const nativeARM64Fixture = "check:native-arm64-fixture"

func TestBL384Coverage(t *testing.T) {
	t.Run(nativeARM64Fixture, func(t *testing.T) {
		source, root, _ := checkFixture(t, true, "[audit]\nenabled = false\n")
		runCheckWorkload(t, source, true)
		checkEmpty(t, root)
		t.Run("denied_effect", TestCheckCLIAuditAndReadOnly)
	})
}

func TestBL384Budget(t *testing.T) {
	t.Run(nativeARM64Fixture, func(t *testing.T) {
		source, root, _ := checkFixture(t, true, "[audit]\nenabled = false\n")
		start := time.Now()
		runCheckWorkload(t, source, true)
		if actual := time.Since(start); actual > 10*time.Second {
			t.Fatalf("fixture exceeded the 10-second collection budget: %s", actual)
		}
		checkEmpty(t, root)
	})
}

func BenchmarkBL384NativeFixture(b *testing.B) {
	b.Run(nativeARM64Fixture, func(b *testing.B) {
		source, root, _ := checkFixture(b, true, "[audit]\nenabled = false\n")
		b.ReportAllocs()
		for b.Loop() {
			runCheckWorkload(b, source, true)
		}
		checkEmpty(b, root)
	})
}

func checkWorkload(active bool) string {
	if active {
		return "check:files"
	}
	return "check:passive"
}

func runCheckWorkload(t testing.TB, source string, active bool) {
	t.Helper()
	args := []string{"--config", source}
	if active {
		args = append(args, "--active", "files")
	}
	exit, report, raw := invokeCheck(t, args...)
	if exit != 0 || len(raw) > 4096 {
		t.Fatalf("exit=%d, report bytes=%d, outcome=%+v", exit, len(raw), report)
	}
	if report.Build.OS != runtime.GOOS || report.Build.Arch != runtime.GOARCH {
		t.Fatalf("report target = %s/%s; executing target = %s/%s", report.Build.OS, report.Build.Arch, runtime.GOOS, runtime.GOARCH)
	}
	observedRevision := strings.Join(report.Revisions, ",")
	expectedRevisions := "2025-11-25"
	if (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64") && (runtime.GOOS == "linux" || runtime.GOOS == "windows") {
		expectedRevisions += ",2026-07-28"
	}
	wantID := mcptest.OperationIdentity{Method: "check", Revision: expectedRevisions, Profile: "write",
		Transport: "cli", Route: "stdio", Backend: "current-process", Variant: checkWorkload(active)}
	actualID := wantID
	actualID.Revision, actualID.Route, actualID.Backend = observedRevision, string(report.Mode), string(report.Backend)
	digest := sha256.Sum256([]byte(strings.Join(args, "\x00")))
	request := hex.EncodeToString(digest[:])
	want := mcptest.OperationExpectation[checkReport]{Identity: wantID, RequestSHA256: request,
		CheckResult: func(got checkReport) error {
			if got.Code != "ok" || got.Config != "ok" || got.Roots != "bound" || got.Identity != "bound" ||
				got.Audit != "disabled" || got.Files != "supported" {
				return fmt.Errorf("incomplete runtime findings: %+v", got)
			}
			if got.FilesAdmission == nil || got.FilesAdmission.Allowed != 1 || got.FilesAdmission.Unchecked != 0 {
				return fmt.Errorf("missing effective policy observation: %+v", got.FilesAdmission)
			}
			if !active && got.ActiveFiles == nil && got.FilesProbe == "not_checked" && got.FilesAdmission.Denied == 1 {
				return nil
			}
			if !active || got.ActiveFiles == nil || got.FilesProbe != "checked" || got.FilesAdmission.Denied != 0 ||
				got.ActiveFiles.Selected != 1 || len(got.ActiveFiles.Results) != 1 || got.ActiveFiles.CleanupFailures != 0 ||
				got.ActiveFiles.ResidualObjects != 0 || got.ActiveFiles.UnknownPoststate != 0 || got.ActiveFiles.UncertainEffects != 0 {
				return fmt.Errorf("unexpected active files projection: %+v", got.ActiveFiles)
			}
			probe := got.ActiveFiles.Results[0]
			const expectedBytes = 32
			if !probe.Passed() || probe.WrittenBytes == nil || *probe.WrittenBytes != expectedBytes ||
				probe.ReadBytes == nil || *probe.ReadBytes != expectedBytes {
				return fmt.Errorf("incomplete native effect: %+v", probe)
			}
			return nil
		}}
	got := mcptest.OperationObservation[checkReport]{Position: 1, Identity: actualID, RequestSHA256: request, Value: report}
	if err := mcptest.CheckOperation(1, want, got); err != nil {
		t.Fatal(err)
	}
}
