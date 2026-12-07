package benchmark

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

func TestReferenceInventoryRequiresExecutableSemanticsAndBudgets(t *testing.T) {
	root := t.TempDir()
	upstream := filepath.Join("..", "..")
	contractDir := filepath.Join(root, "benchmarks", "v2")
	for _, rel := range []string{
		"benchmarks/v2/suite.json", "benchmarks/v2/workflows.json", "benchmarks/v2/budgets.json",
		"benchmarks/v2/corpus.json", "benchmarks/v2/result.schema.json", "benchmarks/v2/semantic-evidence.schema.json",
		"cmd/server/testdata/mcp/" + protocolVersion + "-read.json",
		"cmd/server/testdata/mcp/" + protocolVersion + "-write.json",
	} {
		raw, err := os.ReadFile(filepath.Join(upstream, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var catalog v2WorkflowCatalog
	var policy v2BudgetPolicy
	for name, destination := range map[string]any{"workflows.json": &catalog, "budgets.json": &policy} {
		raw, err := os.ReadFile(filepath.Join(contractDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := decodeStrictJSON(raw, destination); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(contractDir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(map[string]any){
		"positive": func(map[string]any) {},
		"missing workflow": func(soft map[string]any) {
			delete(soft["workflow_p95_ns"].(map[string]any), "initialize")
		},
		"unknown workflow": func(soft map[string]any) {
			soft["workflow_p95_ns"].(map[string]any)["unknown"] = 1
		},
		"zero workflow": func(soft map[string]any) {
			soft["workflow_p95_ns"].(map[string]any)["initialize"] = 0
		},
		"null workflow": func(soft map[string]any) {
			soft["workflow_p95_ns"].(map[string]any)["initialize"] = nil
		},
		"missing scalar": func(soft map[string]any) { delete(soft, "max_idle_working_set_bytes") },
		"unknown scalar": func(soft map[string]any) { soft["unknown"] = 1 },
		"zero scalar":    func(soft map[string]any) { soft["max_system_cpu_ns"] = 0 },
		"null scalar":    func(soft map[string]any) { soft["max_idle_working_set_bytes"] = nil },
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(policy)
			if err != nil {
				t.Fatal(err)
			}
			var shape map[string]any
			if err := json.Unmarshal(raw, &shape); err != nil {
				t.Fatal(err)
			}
			change(shape["soft"].(map[string]any))
			write("budgets.json", shape)
			_, err = ReferenceInventory(contractDir)
			if (err == nil) != (name == "positive") {
				t.Fatalf("V2 inventory budget qualification: %v", err)
			}
		})
	}
	write("budgets.json", policy)
	const addition = "additional_path_variant"
	row := v2WorkflowRow{Name: addition, Steps: []string{
		"initialize", "notifications/initialized", "tools/call:get_path_info(existing.txt)",
	}, Calls: 1}
	catalog.Workflows = append(catalog.Workflows, row)
	write("workflows.json", catalog)
	if _, err := ReferenceInventory(contractDir); err == nil || !strings.Contains(err.Error(), "inventory differs") {
		t.Fatalf("declared workload without executable fixture: %v", err)
	}
	workloads := append(referenceWorkflows(), workflowDefinition{name: addition, requests: []requestSpec{
		initializeSpec(), referencePathCall("existing.txt"),
	}})
	if _, err := bindV2Workflows(contractDir, workloads); err == nil || !strings.Contains(err.Error(), "soft workflow p95 budgets") {
		t.Fatalf("compiled workload without a timing budget: %v", err)
	}
	policy.Soft.WorkflowP95NS[addition] = policy.Soft.WorkflowP95NS["get_path_info_existing"]
	write("budgets.json", policy)
	contract, err := bindV2Workflows(contractDir, workloads)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(contract.referenceInventory(), func(entry ReferenceScenario) bool {
		if entry.Name != addition || entry.Profile != "read_only" || len(entry.Requests) != 2 {
			return false
		}
		call := entry.Requests[1]
		return call.Position == 2 && call.Identity.Revision == protocolVersion && call.Identity.Tool == "get_path_info" &&
			call.Wire.Fixture == "existing.txt" && call.Operation == "filesystem.stat" && call.OperationVariant == "default"
	}) {
		t.Fatal("an independently bound extension is absent from the coverage projection")
	}
	catalog.Workflows[len(catalog.Workflows)-1].Calls = 0
	write("workflows.json", catalog)
	if _, err := bindV2Workflows(contractDir, workloads); err == nil || !strings.Contains(err.Error(), addition) {
		t.Fatalf("contradictory fixture contract: %v", err)
	}
}

func TestReferenceInventoryPreservesRequestAndResultIdentities(t *testing.T) {
	makeRequest := func(transport, route, backend, operation, variant, outcome, fixture string) boundRequest {
		return boundRequest{
			expectation: mcptest.OperationExpectation[semanticResult]{Identity: mcptest.OperationIdentity{
				Method: "tools/call", Tool: "fixture", Revision: "2030-01-01", Profile: "bounded",
				Transport: transport, Route: route, Backend: backend, Variant: outcome,
			}},
			audit: auditExpectation{Operation: operation, Variant: variant, Backend: backend},
			wire:  WireFixture{Identity: WireIdentity{Tool: "fixture", Transport: transport, Fixture: fixture, Variant: outcome}},
		}
	}
	first := makeRequest("stdio", "direct", "fixture-process", "filesystem.read", "default", "complete", "first")
	second := makeRequest("fixture-pipe", "proxy", "fixture-worker", "filesystem.read", "expanded", "complete", "second")
	alternative := makeRequest("fixture-pipe", "proxy", "fixture-worker", "filesystem.read", "expanded", "missing", "second-missing")
	second.alternate = &alternative
	contract := v2Contract{scenarios: map[scenarioKey]scenarioContract{
		{name: "mixed", profile: "bounded"}: {bound: []boundRequest{first, second}},
	}}
	rows := contract.referenceInventory()[0].Requests
	if len(rows) != 3 || rows[0].Position != 1 || rows[1].Position != 2 || rows[2].Position != 2 ||
		rows[0].Identity.Transport != "stdio" || rows[1].Identity.Transport != "fixture-pipe" ||
		rows[1].Identity.Route != "proxy" || rows[1].Identity.Backend != "fixture-worker" ||
		rows[0].OperationVariant != "default" || rows[1].OperationVariant != "expanded" ||
		rows[0].Wire.Fixture != "first" || rows[1].Wire.Fixture != "second" ||
		rows[2].Wire.Fixture != "second-missing" || rows[2].Identity.Variant != "missing" {
		t.Fatalf("coverage discarded part of the exercised result or execution identity: %+v", rows)
	}
}

func TestHistoricalBaselineUsesOriginalContract(t *testing.T) {
	for _, platform := range []string{"linux-amd64", "windows-amd64"} {
		path := filepath.Join("..", "..", "benchmarks", "baseline."+platform+".json")
		if got, err := HistoricalBaselinePlatform(path); err != nil || got != platform {
			t.Fatalf("historical platform = %q, err = %v, want %s", got, err, platform)
		}
	}
	if _, err := HistoricalBaselinePlatform(filepath.Join("..", "..", "benchmarks", "v2", "suite.json")); err == nil {
		t.Fatal("accepted V2 definitions as a retained V1 measurement")
	}
}
