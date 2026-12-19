package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/benchmark"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

func TestConsolidatedBenchmarkHistoryRequiresExactRow(t *testing.T) {
	t.Parallel()

	const foundation = "| BL-323 | Completed | Foundation | **BL-323 FOUNDATION.** [Contract](implementation-contract.md#bl-323-benchmark-coverage). |\n"
	const historical = "| BL-002 | Completed | Implement root-confined filesystem tools | Current list/read/info/write/create/delete/copy/move implementation **Runtime audit boundary.** Exercise the current filesystem decision and effect retrofit at each original route, including root denial and safe outcomes. |"
	check := func(row string) []finding {
		return checkBenchmarkAcceptance(foundation+row+"\n", "### BL-323 benchmark coverage\n",
			"implementation-contract.md#bl-323-benchmark-coverage", "", benchmarkAcceptanceEvidence{})
	}
	if got := check(historical); len(got) != 0 {
		t.Fatalf("consolidated historical row rejected: %+v", got)
	}
	for _, row := range []string{
		strings.Replace(historical, "Current list", "New list", 1),
		strings.Replace(historical, "| BL-002 |", "| BL-501 |", 1),
		strings.Replace(historical, "| Completed |", "| Planned |", 1),
	} {
		if got := check(row); len(got) != 1 || !strings.Contains(got[0].Detail, "Expected exactly one BL-323 disposition") {
			t.Errorf("changed historical row requires a disposition: %+v", got)
		}
	}
}

func TestBenchmarkAcceptanceExtensions(t *testing.T) {
	t.Parallel()

	const implementation = "### BL-323 benchmark coverage\n"
	const trace = "implementation-contract.md#bl-323-benchmark-coverage"
	const foundation = "| BL-323 | Completed | Foundation | **BL-323 FOUNDATION.** [Contract](implementation-contract.md#bl-323-benchmark-coverage). |\n"
	const owner = "| BL-067 | Planned | Representative filesystem corpus | **BL-323 VALIDATION_CONSUMER.** Scenario: Deliver an admitted native fixture. Evidence: Compare the independent complete bytes. Budget: Gate the total frame size. Positive: Complete bounded data arrives. Negative: Reject a short delivery. Gate: Enforce native producer parity. |\n"
	const exempt = "| BL-501 | Planned | Maintainer guidance | **BL-323 NOT_APPLICABLE.** Reason: The contributor guidance has no executable producer or measured workload. |\n"
	check := func(rows, adapter string, evidence benchmarkAcceptanceEvidence) []finding {
		return checkBenchmarkAcceptance(foundation+rows, implementation, trace, adapter, evidence)
	}
	if got := check(owner+exempt, "", benchmarkAcceptanceEvidence{}); len(got) != 0 {
		t.Fatalf("valid extension: %+v", got)
	}
	for name, input := range map[string]string{
		"new owner unclassified": strings.Replace(owner, "**BL-323 VALIDATION_CONSUMER.**", "", 1),
		"completed owner gap":    "| BL-502 | Completed | Existing producer | New material claim. |\n",
		"missing workload":       strings.Replace(owner, "Scenario: Deliver an admitted native fixture. ", "", 1),
		"missing semantics":      strings.Replace(owner, "Evidence: Compare the independent complete bytes. ", "", 1),
		"missing budget":         strings.Replace(owner, "Budget: Gate the total frame size. ", "", 1),
		"duplicate budget":       strings.Replace(owner, " Positive: ", " Budget: Gate contradictory configured limits. Positive: ", 1),
		"absent gate":            strings.Replace(owner, " Gate: Enforce native producer parity.", "", 1),
		"denied gate exists":     strings.Replace(owner, "Gate: Enforce native producer parity.", "Gate: No executable gate exists.", 1),
		"scenario after gate":    strings.Replace(owner, "parity. |", "parity. Scenario: A conflicting second scenario. |", 1),
		"premature completion":   strings.Replace(owner, "| Planned |", "| Completed |", 1),
		"empty exception":        strings.Replace(exempt, "The contributor guidance has no executable producer or measured workload.", "Not applicable.", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(input, "", benchmarkAcceptanceEvidence{}); len(got) != 1 {
				t.Fatalf("expected one applicability finding, got %+v", got)
			}
		})
	}
	const activated = adapterInventoryStart + "\n| Filesystem | `fixture` | BL-067 | 1.0 / IMPLEMENTED | R | — |\n" + adapterInventoryEnd
	if got := check(owner, activated, benchmarkAcceptanceEvidence{}); len(got) != 1 {
		t.Fatalf("activated public owner without proof: %+v", got)
	}

	proofs := benchmarkProofFixture(t)
	const file = "proof/active_test.go"
	wire := benchmark.WireIdentity{Source: benchmark.WireCandidate, Revision: "2030-01-01", Profile: "bounded", Transport: "fixture-pipe", Route: "tools/call", Tool: "fixture", Variant: "complete", Fixture: "reference"}
	proofs.wireCases = []benchmark.WireIdentity{wire}
	proofs.scenarios = []benchmark.ReferenceScenario{
		{Name: "bound", Profile: "bounded", Requests: []benchmark.ReferenceRequest{
			{Position: 1, Operation: "filesystem.read", Wire: benchmark.WireIdentity{Fixture: "reference"}},
		}},
		{Name: "initialize", Profile: "read_only", Requests: []benchmark.ReferenceRequest{
			{Position: 1, Identity: mcptest.OperationIdentity{Method: "initialize"}, Wire: benchmark.WireIdentity{Fixture: "initialize"}},
		}},
	}
	completed := strings.Replace(owner, "| Planned |", "| Completed |", 1)
	bind := func(row, workloads, proof string) string {
		return strings.Replace(row, " |\n", " Workloads: "+workloads+". Targets: windows linux. Proof: "+proof+". |\n", 1)
	}
	for _, proof := range []struct{ workload, binding string }{
		{"filesystem.read:reference", "V2 bound/bounded " + file + "#TestBL067Coverage"},
		{"fixture:reference", "Wire " + wire.BudgetPath() + " " + wire.BudgetCase() + " " + file + "#TestBL067Coverage"},
		{"filesystem.read:reference", "Go " + file + "#BenchmarkBL067Scenario " + file + "#TestBL067Budget " + file + "#TestBL067Coverage"},
	} {
		if got := check(bind(completed, proof.workload, proof.binding), activated, proofs); len(got) != 0 {
			t.Fatalf("valid proof %q: %+v", proof, got)
		}
	}
	for _, proof := range []string{
		"V2 missing/bounded " + file + "#TestBL067Coverage",
		"V2 initialize/read_only " + file + "#TestBL067Coverage",
		"V2 bound/bounded " + file + "#TestBL500Other",
		"V2 bound/bounded " + file + "#TestBL067Missing",
		"V2 bound/bounded proof/disabled_test.go#TestBL067CoverageOff",
		"V2 bound/bounded " + file + "#TestBL067CoverageSkipped",
		"V2 bound/bounded " + file + "#TestBL067CoverageNoFixture",
		"Wire candidate/2030-01-01/bounded/stdio-lf " + wire.BudgetCase() + " " + file + "#TestBL067Coverage",
		"Wire " + wire.BudgetPath() + " tools/call/fixture/error/reference " + file + "#TestBL067Coverage",
		"Wire " + wire.BudgetPath() + " " + wire.BudgetCase() + " " + file + "#TestBL067Coverage",
		"Go proof/disabled_test.go#BenchmarkBL067Off proof/disabled_test.go#TestBL067BudgetOff proof/disabled_test.go#TestBL067CoverageOff",
		"Go " + file + "#BenchmarkBL067Missing " + file + "#TestBL067Budget " + file + "#TestBL067Coverage",
		"Go " + file + "#BenchmarkBL067Scenario " + file + "#TestBL067MissingBudget " + file + "#TestBL067Coverage",
	} {
		if got := check(bind(completed, "filesystem.read:reference", proof), activated, proofs); len(got) != 1 {
			t.Fatalf("unbound proof %q: %+v", proof, got)
		}
	}
	failed := check(bind(completed, "filesystem.read:reference", "V2 bound/bounded "+file+"#TestBL067CoverageFails"), activated, proofs)
	if len(failed) != 1 {
		t.Fatalf("failing owner proof was admitted: %+v", failed)
	}
	detail := failed[0].Detail
	for _, expected := range []string{"native owner test TestBL067CoverageFails failed", "failed workloads filesystem.read:reference",
		"active_test.go:", "runtime check reported untrusted_config"} {
		if !strings.Contains(detail, expected) {
			t.Errorf("missing safely projected detail %q in %s", expected, detail)
		}
	}
	if strings.Contains(detail, "private-fixture-canary") || strings.Contains(detail, "missing_config") || len(detail) > 320 {
		t.Fatal("failing owner proof disclosed raw or oversized test output")
	}
	direct := strings.Replace(completed, "VALIDATION_CONSUMER", "DIRECT_CONSUMER", 1)
	if got := check(bind(direct, "fixture:reference", "Wire "+wire.BudgetPath()+" "+wire.BudgetCase()+" "+file+"#TestBL067Coverage"), activated, proofs); len(got) != 1 {
		t.Fatalf("wire-only claim admitted a direct performance consumer: %+v", got)
	}
}

func TestBL067RejectsClassicProofMutations(t *testing.T) {
	root := filepath.Join("..", "..")
	backlog, err := os.ReadFile(filepath.Join(root, "BACKLOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	var owner string
	for _, line := range policyLines(string(backlog)) {
		if strings.HasPrefix(line, "| BL-067 |") {
			owner = strings.Replace(line, "| **Planned** |", "| Completed |", 1)
			break
		}
	}
	before, detail, found := strings.Cut(owner, " **BL-323 ")
	detail, _, _ = strings.Cut(detail, " **")
	if !found || !strings.Contains(detail, " Workloads: filesystem.read:") || !strings.Contains(owner, "| Completed |") {
		t.Fatal("cannot bind the real BL-067 workload requirements")
	}
	owner = before + " **BL-323 " + strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(detail), "|"))
	proofs := benchmarkProofFixture(t)
	proofs.scenarios, err = benchmark.ReferenceInventory(filepath.Join(root, "benchmarks", "v2"))
	if err != nil {
		t.Fatal(err)
	}
	const foundation = "| BL-323 | Completed | Foundation | **BL-323 FOUNDATION.** [Contract](implementation-contract.md#bl-323-benchmark-coverage). |\n"
	for _, proof := range []string{
		"V2 initialize/read_only proof/disabled_test.go#TestBL067CoverageOff",
		"V2 initialize/read_only proof/active_test.go#TestBL067Coverage",
		"Go proof/disabled_test.go#BenchmarkBL067Off proof/disabled_test.go#TestBL067BudgetOff proof/disabled_test.go#TestBL067CoverageOff",
	} {
		row := owner + " Proof: " + proof + ". |"
		findings := checkBenchmarkAcceptance(foundation+row, "### BL-323 benchmark coverage\n",
			"implementation-contract.md#bl-323-benchmark-coverage", "", proofs)
		if len(findings) != 1 || !strings.Contains(findings[0].Detail, "Benchmark proof for BL-067:") {
			t.Fatalf("Classic probe %q did not reach proof rejection: %+v", proof, findings)
		}
	}
}

func benchmarkProofFixture(t *testing.T) benchmarkAcceptanceEvidence {
	t.Helper()
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("FlashGate's native validation targets are Windows and Linux")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod": "module example.test/acceptance\n\ngo 1.23.0\n",
		"proof/active_test.go": `package proof
import "testing"
const fixture = "bounded"
func BenchmarkBL067Scenario(b *testing.B) {
	for i := 0; i < b.N; i++ { if len(fixture) != 7 { b.Fatal("incorrect fixture") } }
}
func TestBL067Budget(t *testing.T) {
	t.Run("filesystem.read:reference", func(t *testing.T) {
		if len(fixture) > 7 { t.Fatal("fixture exceeds budget") }
	})
}
func TestBL067Coverage(t *testing.T) {
	for _, name := range []string{"filesystem.read:reference", "fixture:reference"} {
		t.Run(name, func(t *testing.T) {
			if fixture != "bounded" { t.Fatal("unexpected native result") }
		})
	}
}
func TestBL067CoverageSkipped(t *testing.T) {
	t.Run("filesystem.read:reference", func(t *testing.T) { t.Skip("fixture skipped") })
}
func TestBL067CoverageFails(t *testing.T) {
	t.Run("fixture:reference", func(t *testing.T) {
		t.Log("exit=3, report bytes=322, outcome={Code:missing_config}")
	})
	t.Run("filesystem.read:reference", func(t *testing.T) {
		t.Fatal("exit=3, report bytes=322, outcome={Code:untrusted_config Config:untrusted_config Path:private-fixture-canary}")
	})
}
func TestBL067CoverageNoFixture(t *testing.T) {}
`,
		"proof/disabled_test.go": `//go:build windows && linux

package proof

import "testing"

func BenchmarkBL067Off(b *testing.B) { b.ReportAllocs() }
func TestBL067BudgetOff(t *testing.T) { t.Log("excluded budget") }
func TestBL067CoverageOff(t *testing.T) { t.Log("excluded gate") }
`,
	}
	inventory := make(map[string]bool)
	for name, data := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		inventory[name] = true
	}
	return benchmarkAcceptanceEvidence{root: root, inventory: inventory}
}
