package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/benchmark"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

func TestBenchmarkProjectionRejectsUnboundClaims(t *testing.T) {
	const block = benchmarkInventoryStart + "\n| `read_file` | Exact file bytes |\n" + benchmarkInventoryEnd + "\n"
	if got := checkBenchmarkInventory("# Coverage\r\n"+strings.ReplaceAll(block, "\n", "\r\n"), block); len(got) != 0 {
		t.Fatalf("equivalent projection: %+v", got)
	}
	for name, claim := range map[string]string{
		"unsupported workload": strings.ReplaceAll(block, "read_file", "copy_path"),
		"historical mismatch":  strings.ReplaceAll(block, "Exact file bytes", "Qualified V2 baseline"),
		"unbound section":      strings.ReplaceAll(block, benchmarkInventoryStart, ""),
		"duplicate section":    block + block,
	} {
		t.Run(name, func(t *testing.T) {
			if got := checkBenchmarkInventory(claim, block); len(got) != 1 {
				t.Fatalf("expected claim finding, got %+v", got)
			}
		})
	}
}

func TestBenchmarkCoverageKeepsVariantsAndTransportsDistinct(t *testing.T) {
	const prefix = "candidate/2030-01-01/bounded/"
	const stdio = prefix + "stdio-lf"
	const pipe = prefix + "fixture-pipe"
	const first = "tools/call/fixture/complete/reference"
	const second = "tools/call/fixture/expanded/additional"
	budgets := benchmark.WireBudgets{
		Paths:  map[string]benchmark.WirePathBudget{stdio: {}, pipe: {}},
		Groups: map[string][]string{"direct": {stdio}, "worker": {pipe}},
		Cases: map[string]benchmark.WireBudgetBinding{
			first:  {Class: "small", Group: "direct", Contract: "fixture/default"},
			second: {Class: "large", Group: "worker", Contract: "fixture/expanded"},
		},
		Classes: map[string]benchmark.WireBudget{"small": {}, "large": {}},
	}
	bound, err := budgets.DeclaredCases()
	if err != nil {
		t.Fatal(err)
	}
	if err := benchmark.CheckWireCoverage(bound, budgets); err != nil {
		t.Fatal(err)
	}
	var wire strings.Builder
	writeWireCoverage(&wire, budgets, bound)
	for _, line := range []string{
		"| `" + stdio + "` | `tools/call` | `fixture` | `complete · reference · small · fixture/default` |",
		"| `" + pipe + "` | `tools/call` | `fixture` | `expanded · additional · large · fixture/expanded` |",
	} {
		if !strings.Contains(wire.String(), line) {
			t.Fatalf("missing bound wire coverage line %s in %s", line, wire.String())
		}
	}
	for _, changed := range []func(*benchmark.WireIdentity){
		func(id *benchmark.WireIdentity) { id.Transport = "stdio-lf" },
		func(id *benchmark.WireIdentity) { id.Variant = "complete" },
		func(id *benchmark.WireIdentity) { id.Fixture = "reference" },
		func(id *benchmark.WireIdentity) { id.Contract = "fixture/default" },
	} {
		mixed := append([]benchmark.WireIdentity(nil), bound...)
		changed(&mixed[0]) // Alphabetically, the pipe path is first.
		if err := benchmark.CheckWireCoverage(mixed, budgets); err == nil {
			t.Fatalf("wire gate admitted mixed coverage: %+v", mixed)
		}
	}
	var v2 strings.Builder
	writeReferenceCoverage(&v2, []benchmark.ReferenceScenario{{Name: "mixed", Requests: []benchmark.ReferenceRequest{
		{Position: 1, Identity: mcptest.OperationIdentity{Method: "tools/call", Tool: "fixture", Revision: "2030-01-01", Profile: "bounded", Transport: "stdio", Route: "direct", Backend: "process", Variant: "complete"}, Operation: "fixture", OperationVariant: "default", Wire: benchmark.WireIdentity{Fixture: "reference"}},
		{Position: 2, Identity: mcptest.OperationIdentity{Method: "tools/call", Tool: "fixture", Revision: "2030-01-01", Profile: "bounded", Transport: "fixture-pipe", Route: "proxy", Backend: "worker", Variant: "expanded"}, Operation: "fixture", OperationVariant: "expanded", Wire: benchmark.WireIdentity{Fixture: "additional"}},
	}}})
	for _, line := range []string{
		"`direct`, `process`, `stdio` | `fixture`, `default` | `complete`, `reference`",
		"`proxy`, `worker`, `fixture-pipe` | `fixture`, `expanded` | `expanded`, `additional`",
	} {
		if !strings.Contains(v2.String(), line) {
			t.Fatalf("missing exact workflow coverage %s", line)
		}
	}
	expected := benchmarkInventoryStart + "\n" + v2.String() + wire.String() + benchmarkInventoryEnd + "\n"
	unsupported := strings.Replace(expected, "`proxy`, `worker`, `fixture-pipe`", "`proxy`, `worker`, `stdio`", 1)
	if got := checkBenchmarkInventory(unsupported, expected); len(got) != 1 {
		t.Fatalf("document claimed an unbound transport: %+v", got)
	}
}

func TestBenchmarkCoverageAdmitsNewProducerBindings(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "cmd", "server", "testdata", "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const fixture = `{"revision":"2030-01-01","profile":"bounded","toolsList":{"tools":[{"name":"example"}]},"operationCases":{"example":[{"operation":"fixture/default","resultVariant":"complete","fixture":"reference"},{"operation":"fixture/expanded","resultVariant":"complete","fixture":"additional"}]}}`
	path := filepath.Join(dir, "2030-01-01-bounded.json")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	wire := benchmark.WireBudgets{Paths: map[string]benchmark.WirePathBudget{
		"candidate/2030-01-01/bounded/fixture-pipe": {},
	}}
	actual, err := benchmarkCatalogs(root, wire)
	if err != nil || len(actual["2030-01-01/bounded"].OperationCases["example"]) != 2 {
		t.Fatalf("future producer and added operation variant: %+v, %v", actual, err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(fixture, `"fixture":"additional"`, `"fixture":""`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := benchmarkCatalogs(root, wire); err == nil {
		t.Fatal("admitted missing conformance fixture")
	}
}
