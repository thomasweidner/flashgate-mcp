package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/thomasweidner/flashgate-mcp/internal/gotest"
)

var errBenchmarkWorkload = errors.New("proof does not cover the required workload, fixture and budget identities")

const ownerProofOutputLimit = 16 * 1024 * 1024

var ownerFixtureFailure = regexp.MustCompile(`^Windows configuration fixture failed \((open_token|token_user|user_sid|descriptor_input|descriptor_api|descriptor_create|fixture_name|fixture_create|fixture_write|fixture_close)(, win32=[0-9]{1,10})?\)$`)
var ownerCheckFailure = regexp.MustCompile(`\b(?:Code|Config):(missing_config|invalid_config|untrusted_config|unsupported_runtime|root_not_found|root_not_directory|root_not_allowed|audit_unavailable|files_check_failed)\b`)

type ownerTest struct {
	file, symbol string
}

type benchmarkOwnerAdmission struct {
	Owner      string               `json:"owner"`
	Target     string               `json:"target"`
	Workloads  []string             `json:"workloads"`
	Proof      string               `json:"proof"`
	Executions []benchmarkExecution `json:"executions"`
}

type benchmarkExecution struct {
	Package string `json:"package"`
	Test    string `json:"test"`
	SHA256  string `json:"testEvidenceSHA256"`
}

func (evidence benchmarkAcceptanceEvidence) ownerTest(ref, kind, owner string) (ownerTest, error) {
	file, symbol, ok := strings.Cut(ref, "#")
	prefix := kind + strings.ReplaceAll(owner, "-", "")
	suffix, named := strings.CutPrefix(symbol, prefix)
	first, _ := utf8.DecodeRuneInString(suffix)
	if !ok || !named || !unicode.IsUpper(first) || !token.IsIdentifier(symbol) || !evidence.inventory[file] ||
		!strings.HasSuffix(file, "_test.go") || strings.HasPrefix(file, "vendor/") ||
		path.Clean(file) != file || !filepath.IsLocal(filepath.FromSlash(file)) {
		return ownerTest{}, fmt.Errorf("invalid owner %s locator %q", kind, ref)
	}
	return ownerTest{file: file, symbol: symbol}, nil
}

func (evidence benchmarkAcceptanceEvidence) runOwnerProof(owner string, workloads []string, gate ownerTest, benchmark, budget string) ([]benchmarkExecution, error) {
	tests := []ownerTest{gate}
	var benchmarks []ownerTest
	if benchmark != "" {
		bench, err := evidence.ownerTest(benchmark, "Benchmark", owner)
		if err != nil {
			return nil, err
		}
		budgetTest, err := evidence.ownerTest(budget, "Test", owner)
		if err != nil {
			return nil, err
		}
		benchmarks = append(benchmarks, bench)
		tests = append(tests, budgetTest)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	packages := make(map[string]gotest.Package)
	for _, test := range append(append([]ownerTest(nil), benchmarks...), tests...) {
		dir := path.Dir(test.file)
		pkg, loaded := packages[dir]
		if !loaded {
			var err error
			pkg, err = gotest.List(ctx, evidence.root, "./"+dir)
			if err != nil {
				return nil, fmt.Errorf("test selection for %s: %w", test.file, err)
			}
			packages[dir] = pkg
		}
		if err := evidence.selectedOwnerTest(test, pkg); err != nil {
			return nil, err
		}
	}
	for _, bench := range benchmarks {
		pattern := "^" + regexp.QuoteMeta(bench.symbol) + "$"
		command := exec.CommandContext(ctx, "go", "test", "-mod=vendor", "-count=1", "-list", pattern, "./"+path.Dir(bench.file))
		command.Dir = evidence.root
		raw, err := command.Output()
		if err != nil || !slices.Contains(strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n"), bench.symbol) {
			return nil, fmt.Errorf("Go did not select benchmark %s in %s", bench.symbol, bench.file)
		}
	}
	executions := make([]benchmarkExecution, 0, len(tests))
	for _, test := range tests {
		dir := path.Dir(test.file)
		pattern := "^" + regexp.QuoteMeta(test.symbol) + "$"
		command := exec.CommandContext(ctx, "go", "test", "-mod=vendor", "-count=1", "-json", "-run", pattern, "./"+dir)
		command.Dir = evidence.root
		captured := limitBuffer{limit: ownerProofOutputLimit}
		command.Stdout = &captured
		command.WaitDelay = time.Second
		if err := command.Run(); err != nil {
			detail := ownerTestFailure(captured.Bytes(), packages[dir].ImportPath, test, workloads)
			return nil, fmt.Errorf("native owner test %s failed: %w (%s)", test.symbol, err, detail)
		}
		raw := captured.Bytes()
		if err := ownerTestResults(raw, packages[dir].ImportPath, test.symbol, workloads); err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		executions = append(executions, benchmarkExecution{
			Package: packages[dir].ImportPath, Test: test.symbol, SHA256: hex.EncodeToString(sum[:]),
		})
	}
	return executions, nil
}

// Owner tests can print arbitrary paths, fixture contents and credentials.
// Retain the declared workload and fixed diagnostic categories only.
func ownerTestFailure(raw []byte, pkg string, test ownerTest, workloads []string) string {
	var failed []string
	detail := ""
	pending := make(map[string]string)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	for scanner.Scan() {
		event, err := gotest.Decode(scanner.Bytes())
		if err != nil || event.Package != pkg || len(event.Test) > 256 {
			continue
		}
		switch event.Action {
		case "fail":
			if workload, ok := strings.CutPrefix(event.Test, test.symbol+"/"); ok &&
				len(failed) < 2 && len(workload) <= 64 && slices.Contains(workloads, workload) && !slices.Contains(failed, workload) {
				failed = append(failed, workload)
			}
			if detail == "" {
				detail = pending[event.Test]
				if event.FailedBuild != "" {
					detail = "Go test build failed"
				}
			}
			delete(pending, event.Test)
		case "pass", "skip":
			delete(pending, event.Test)
		case "output":
			if detail != "" || len(pending) >= 16 || pending[event.Test] != "" ||
				(event.Test != test.symbol && !strings.HasPrefix(event.Test, test.symbol+"/")) {
				continue
			}
			if message := safeOwnerTestMessage(event.Output, filepath.Base(test.file)); message != "" {
				pending[event.Test] = message
			}
		}
	}
	if detail == "" {
		detail = "test output redacted"
	}
	if len(failed) > 0 {
		detail = "failed workloads " + strings.Join(failed, ", ") + "; " + detail
	}
	return detail
}

func safeOwnerTestMessage(output, file string) string {
	line, found := strings.CutPrefix(strings.TrimSpace(output), file+":")
	number, message, separated := strings.Cut(line, ": ")
	if !found || !separated || len(number) == 0 || len(number) > 6 ||
		strings.Trim(number, "0123456789") != "" {
		return ""
	}
	switch {
	case strings.HasPrefix(message, "TempDir:"):
		message = "test temporary directory setup failed"
	case strings.HasPrefix(message, "TempDir RemoveAll cleanup:"):
		message = "test temporary directory cleanup failed"
	case ownerFixtureFailure.MatchString(message):
		// The entire message is a known fixture phase and optional Win32 number.
	case strings.HasPrefix(message, "exit=") && strings.Contains(message, ", outcome="):
		category := ownerCheckFailure.FindStringSubmatch(message)
		if category == nil {
			return ""
		}
		message = "runtime check reported " + category[1]
	default:
		return ""
	}
	return file + ":" + number + " " + message
}

// Use the selected source to bind a locator to its declaration. The Go test
// binary separately establishes registration and the required test executions.
func (evidence benchmarkAcceptanceEvidence) selectedOwnerTest(test ownerTest, pkg gotest.Package) error {
	full := filepath.Join(evidence.root, filepath.FromSlash(test.file))
	name := filepath.Base(full)
	relative, err := filepath.Rel(pkg.Dir, filepath.Dir(full))
	if err != nil || relative != "." || (!slices.Contains(pkg.TestGoFiles, name) && !slices.Contains(pkg.XTestGoFiles, name)) {
		return fmt.Errorf("Go excludes %s from the active test package", test.file)
	}
	info, err := os.Lstat(full)
	effective, linkErr := filepath.EvalSymlinks(full)
	if err != nil || linkErr != nil || !info.Mode().IsRegular() || effective != full {
		return fmt.Errorf("owner test file %s is not an ordinary project source", test.file)
	}
	raw, err := readDocument(full)
	if err != nil {
		return fmt.Errorf("cannot read selected owner test %s", test.file)
	}
	source, err := parser.ParseFile(token.NewFileSet(), test.file, raw, parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("cannot parse selected owner test %s", test.file)
	}
	for _, declaration := range source.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if ok && function.Name.Name == test.symbol && function.Recv == nil && function.Body != nil {
			return nil
		}
	}
	return fmt.Errorf("owner symbol %s is absent from selected source %s", test.symbol, test.file)
}

func ownerTestResults(raw []byte, pkg, test string, workloads []string) error {
	if !bytes.HasSuffix(raw, []byte("\n")) || !utf8.Valid(raw) {
		return errors.New("incomplete native owner test evidence")
	}
	required := map[string]string{test: ""}
	for _, workload := range workloads {
		required[test+"/"+workload] = ""
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	started, completed := false, false
	for scanner.Scan() {
		event, err := gotest.Decode(scanner.Bytes())
		if err != nil {
			return err
		}
		if event.Action == "build-output" && event.ImportPath != "" {
			continue
		}
		if event.Package != pkg || event.FailedBuild != "" || event.Time == "" || completed {
			return errors.New("native owner evidence has an invalid package event")
		}
		if event.Test == "" {
			switch event.Action {
			case "start":
				if started {
					return errors.New("duplicate native owner package start")
				}
				started = true
			case "pass":
				completed = started
			case "output":
				if strings.HasSuffix(strings.TrimSpace(event.Output), "(cached)") {
					return errors.New("cached owner evidence")
				}
			default:
				return errors.New("native owner package did not pass")
			}
			continue
		}
		state, needed := required[event.Test]
		if !needed {
			continue
		}
		switch {
		case event.Action == "run" && started && state == "":
			required[event.Test] = "run"
		case event.Action == "pause" && state == "run":
			required[event.Test] = "pause"
		case event.Action == "cont" && state == "pause":
			required[event.Test] = "run"
		case event.Action == "pass" && state == "run":
			required[event.Test] = "pass"
		case event.Action == "output":
		default:
			return fmt.Errorf("invalid or skipped native workload %s", event.Test)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !completed || required[test] != "pass" {
		return fmt.Errorf("owner test %s did not run and pass", test)
	}
	for _, workload := range workloads {
		if required[test+"/"+workload] != "pass" {
			return fmt.Errorf("required native workload %s/%s did not run and pass", test, workload)
		}
	}
	return nil
}
