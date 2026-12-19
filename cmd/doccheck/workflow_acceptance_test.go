package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDiskUsageBindsImplementationAndPublicOwners(t *testing.T) {
	const familyLink = "[Adapter acceptance](docs/planning/tool-adapters.md#bl-220-system-and-platform)"
	const implementation = "| BL-062 | **Planned** | Native usage | " + diskUsageProjectionLink + ". " + familyLink + ". |\n"
	const projection = "| BL-154 | **Planned** | Public usage | " + diskUsageImplementationLink + ". " + familyLink + ". |\n"
	const inventory = "| System | `get_disk_usage` | BL-154 | 1.0 / PLANNED | Scoped / O | [Acceptance](#bl-220-system-and-platform) |\n"

	plan, backlog := adapterFixture(inventory, map[string]string{"system-and-platform": "BL-062, BL-154"}, implementation+projection)
	if issues := checkAdapterBindings(plan, backlog); len(issues) != 0 {
		t.Fatalf("planned implementation and projection rejected: %+v", issues)
	}
	completed := strings.ReplaceAll(backlog, "| **Planned** |", "| Completed |")
	activated := strings.Replace(plan, "1.0 / PLANNED", "1.0 / IMPLEMENTED", 1)
	if issues := checkAdapterBindings(activated, completed); len(issues) != 0 {
		t.Fatalf("completed implementation and projection rejected: %+v", issues)
	}

	for _, test := range []struct {
		name, plan, backlog, detail string
	}{
		{"inactive implementation", plan, strings.Replace(backlog, "| **Planned** |", "| Rejected |", 1), "distinct eligible BL-062"},
		{"inactive projection", plan, strings.Replace(backlog, "| BL-154 | **Planned** |", "| BL-154 | Superseded |", 1), "distinct eligible BL-062"},
		{"missing implementation", plan, strings.Replace(backlog, implementation, "", 1), "distinct eligible BL-062"},
		{"duplicate projection", plan, backlog + projection, "distinct eligible BL-062"},
		{"missing public contract", plan, strings.Replace(backlog, diskUsageProjectionLink, "BL-154 handles projection", 1), "BL-062 must link once"},
		{"conflicting public contract", plan, strings.Replace(backlog, diskUsageProjectionLink, diskUsageProjectionLink+" [Public projection owner BL-155](other.md)", 1), "BL-062 must link once"},
		{"wrong implementation contract", plan, strings.Replace(backlog, diskUsageImplementationLink, "[Implementation owner BL-062](other.md)", 1), "BL-154 must link once"},
		{"missing implementation link", plan, strings.Replace(backlog, diskUsageImplementationLink, "", 1), "BL-154 must link once"},
		{"wrong inventory owner", strings.Replace(plan, "| BL-154 |", "| BL-062 |", 1), backlog, "one get_disk_usage entry owned by BL-154"},
		{"missing public row", strings.Replace(plan, "`get_disk_usage`", "`another_tool`", 1), backlog, "one get_disk_usage entry owned by BL-154"},
		{"duplicate public row", strings.Replace(plan, inventory, inventory+inventory, 1), backlog, "one get_disk_usage entry owned by BL-154"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, issue := range checkAdapterBindings(test.plan, test.backlog) {
				if strings.Contains(issue.Detail, test.detail) {
					return
				}
			}
			t.Fatalf("missing ownership finding: %s", test.detail)
		})
	}
}

func TestDiskUsageOwnersKeepAcceptanceConsumers(t *testing.T) {
	const implementation = "| BL-062 | Planned | Native usage |" +
		" **BL-317 DIRECT_CONSUMER.** Reuse the independent native volume observation. Positive: accept the exact authorized totals. Negative: reject an unrelated volume observation. Gate: native usage boundary tests." +
		" **BL-323 DIRECT_CONSUMER.** Scenario: Measure authorized native capacity. Evidence: Compare independent volume totals. Budget: Bound native query time and query count. Positive: Exact totals are returned. Negative: Wrong volume results fail. Gate: Native scoped workload tests." +
		" **BL-380 NOT_APPLICABLE.** Reason: The native operation supplies facts to the separately owned public diagnostic projection." +
		" **BL-216 NOT_APPLICABLE.** Reason: Public instructions are qualified by the adapter that consumes native totals." +
		" **BL-350 not applicable.** Reason: The public projection owns the platform and storage guidance. |\n"
	const projection = "| BL-154 | Planned | Public usage |" +
		" **BL-317 DIRECT_CONSUMER.** Reuse independent native facts for the admitted response. Positive: return the admitted usage. Negative: reject a response for a different scope. Gate: scoped projection workflow tests." +
		" **BL-323 DIRECT_CONSUMER.** Scenario: Measure the admitted public capacity query. Evidence: Compare the response against independent native facts. Budget: Bound wire bytes and end-to-end latency. Positive: Public totals match the exact authorized volume. Negative: Unrelated capacity disclosure fails. Gate: Scoped public workload tests." +
		" **BL-380 INDIRECT_CONSUMER.** Reuse the bounded and authorized capacity observations. Positive: eligible roots report exact totals. Negative: denied roots reveal nothing. Gate: native scoped readiness tests. Diagnostic workloads: disk-usage:scoped-readiness." +
		" **BL-216 DIRECT_CONSUMER.** Reuse the effective root-scoped instruction contract. Positive: describe admitted volume totals. Negative: hide unauthorized capacity output. Gate: scoped instruction parity tests." +
		" **BL-350 acceptance.** Update the platform and storage reference. Positive: show authorized native usage. Negative: exclude foreign volume observations. Gate: native usage guidance tests. |\n"
	const workflow = "| BL-317 | Completed | Workflow | **BL-317 FOUNDATION.** [Contract](implementation-contract.md#bl-317-workflow-semantics). |\n"
	const benchmark = "| BL-323 | Completed | Benchmark | **BL-323 FOUNDATION.** [Contract](implementation-contract.md#bl-323-benchmark-coverage). |\n"
	const diagnostics = "| BL-380 | Completed | Diagnostics | **BL-380 FOUNDATION.** [Contract](implementation-contract.md#bl-380-shared-runtime-diagnostics). |\n"
	const instructions = "| BL-216 | Completed | Instructions | **BL-216 FOUNDATION.** [Contract](implementation-contract.md#bl-216-server-instructions). |\n"
	const skill = "| BL-350 | Completed | Skill | **BL-350 foundation.** [Contract](implementation-contract.md#bl-350-agent-skill-and-offline-management). |\n"
	proofs := []benchmarkOwnerAdmission{{Owner: "BL-380", Target: runtime.GOOS, Proof: diagnosticProofBinding,
		Workloads: []string{"check:passive", "check:files"}, Executions: []benchmarkExecution{{Test: "TestBL380Coverage"}, {Test: "TestBL380Budget"}}}}

	checks := []struct {
		marker string
		run    func(string) []finding
	}{
		{"BL-317", func(rows string) []finding {
			return checkWorkflowAcceptance(workflow+rows, "### BL-317 workflow semantics\n", "implementation-contract.md"+workflowFoundationAnchor)
		}},
		{"BL-323", func(rows string) []finding {
			return checkBenchmarkAcceptance(benchmark+rows, "### BL-323 benchmark coverage\n", "implementation-contract.md"+benchmarkFoundationAnchor, "", benchmarkAcceptanceEvidence{})
		}},
		{"BL-380", func(rows string) []finding {
			return checkDiagnosticAcceptance(diagnostics+rows, "### BL-380 shared runtime diagnostics\n", "**Diagnostic consumers** BL-154\n", "", proofs)
		}},
		{"BL-216", func(rows string) []finding {
			return checkInstructionAcceptance(instructions+rows, "### BL-216 server instructions\n", "implementation-contract.md"+instructionFoundationAnchor)
		}},
		{"BL-350", func(rows string) []finding {
			return checkSkillAcceptance(skill + rows)
		}},
	}
	for _, check := range checks {
		t.Run(check.marker, func(t *testing.T) {
			if issues := check.run(implementation + projection); len(issues) != 0 {
				t.Fatalf("complete acceptance rejected: %+v", issues)
			}
			marker := "**" + check.marker + " "
			if issues := check.run(strings.Replace(implementation, marker, "**Missing ", 1) + projection); len(issues) == 0 {
				t.Fatal("missing native-owner disposition passed")
			}
			if issues := check.run(implementation + strings.Replace(projection, marker, "**Missing ", 1)); len(issues) == 0 {
				t.Fatal("missing public-owner disposition passed")
			}
		})
	}
	const activated = adapterInventoryStart + "\n| System | `get_disk_usage` | BL-154 | 1.0 / IMPLEMENTED | Scoped / O | — |\n" + adapterInventoryEnd
	if issues := checkBenchmarkAcceptance(benchmark+implementation+projection, "### BL-323 benchmark coverage\n",
		"implementation-contract.md"+benchmarkFoundationAnchor, activated, benchmarkAcceptanceEvidence{}); len(issues) == 0 {
		t.Fatal("the activated public owner passed without benchmark proof")
	}
}

func TestWorkflowAcceptanceFindsNewIncompleteOwners(t *testing.T) {
	const implementation = "### BL-317 workflow semantics\n"
	const trace = "[Foundation](implementation-contract.md#bl-317-workflow-semantics)\n"
	const foundation = "| BL-317 | Planned | Workflow semantics | **BL-317 FOUNDATION.** [Contract](implementation-contract.md#bl-317-workflow-semantics). |\n"
	const owner = "| BL-500 | Planned | Listing | **BL-317 DIRECT_CONSUMER.** Reuse ordered entry identity checks. Positive: accept the fixture listing. Negative: reject an equal-count substitution. Gate: native listing semantic test. |\n"
	const exempt = "| BL-501 | Planned | Text policy | **BL-317 NOT_APPLICABLE.** Reason: This contribution policy changes no observable runtime contract. |\n"
	const closed = "| BL-386 | Completed | Earlier fixture | Historical evidence. |\n"
	backlog := foundation + owner + exempt + closed
	if issues := checkWorkflowAcceptance(backlog, implementation, trace); len(issues) != 0 {
		t.Fatalf("valid bindings: %v", issues)
	}
	if issues := checkWorkflowAcceptance(foundation+strings.Replace(owner, "Planned", "Completed", 1)+exempt+closed, implementation, trace); len(issues) != 0 {
		t.Fatalf("subsequent completion with retained disposition: %v", issues)
	}
	for name, broken := range map[string]string{
		"missing new owner":        backlog + "| BL-513 | Planned | New native operation | acceptance |\n",
		"completed owner stripped": foundation + exempt + closed + "| BL-500 | Completed | Listing | Published. |\n",
		"new id already closed":    backlog + "| BL-387 | Completed | New operation | Published. |\n",
		"old id completed later":   backlog + "| BL-315 | Completed | Follow-up | Published. |\n",
		"nonhistorical rejected":   backlog + "| BL-513 | Rejected | New operation | Decision. |\n",
		"nonhistorical superseded": backlog + "| BL-513 | Superseded | New operation | Decision. |\n",
		"duplicate marker":         strings.Replace(backlog, "Gate: native", "**BL-317 NOT_APPLICABLE.** Gate: native", 1),
		"missing gate":             strings.Replace(backlog, " Gate: native listing semantic test.", "", 1),
		"copied detail":            backlog + strings.Replace(owner, "BL-500", "BL-513", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if len(checkWorkflowAcceptance(broken, implementation, trace)) == 0 {
				t.Fatal("incomplete workflow acceptance escaped doccheck")
			}
		})
	}
	if len(checkWorkflowAcceptance(backlog, implementation, "")) == 0 {
		t.Fatal("missing architecture trace escaped doccheck")
	}
}

func TestDiagnosticAcceptanceBindsIndividualOwners(t *testing.T) {
	const implementation = "### BL-380 shared runtime diagnostics\n"
	const trace = "**Diagnostic consumers** BL-223 BL-388\n"
	const foundation = "| BL-380 | Planned | Diagnostics | **BL-380 FOUNDATION.** [Contract](implementation-contract.md#bl-380-shared-runtime-diagnostics). |\n"
	const cli = "| BL-223 | Planned | CLI | **BL-380 INDIRECT_CONSUMER.** Reuse the local diagnostic dispatch contract. Positive: accept the explicit subcommand. Negative: reject fallthrough into startup. Gate: native CLI checks. Diagnostic workloads: check:passive,check:files. |\n"
	const mcp = "| BL-388 | Planned | MCP | **BL-380 DIRECT_CONSUMER.** Reuse the typed passive diagnostic result. Positive: accept an authorized report. Negative: reject disallowed root projection. Gate: framed diagnostic fixture. Diagnostic workloads: run_check:authorized-readiness. |\n"
	const exempt = "| BL-394 | Planned | Distribution | **BL-380 NOT_APPLICABLE.** Reason: Archive storage does not change diagnostic operation. |\n"
	proof := benchmarkOwnerAdmission{Owner: "BL-380", Target: runtime.GOOS, Proof: diagnosticProofBinding,
		Workloads: []string{"check:passive", "check:files"}, Executions: []benchmarkExecution{{Test: "TestBL380Coverage"}, {Test: "TestBL380Budget"}}}
	proofs := []benchmarkOwnerAdmission{proof}
	if issues := checkDiagnosticAcceptance(foundation+cli+mcp+exempt, implementation, trace, "", proofs); len(issues) != 0 {
		t.Fatalf("valid contracts rejected: %v", issues)
	}
	for _, invalid := range []string{
		foundation + mcp,
		foundation + strings.Replace(cli, " Gate: native CLI checks.", "", 1) + mcp,
		foundation + strings.Replace(cli, " Diagnostic workloads: check:passive,check:files.", "", 1) + mcp,
		foundation + strings.Replace(cli, "check:files", "check:passive", 1) + mcp,
		foundation + strings.Replace(cli, "check:files", "malformed/workload", 1) + mcp,
		foundation + cli + mcp + "| BL-394 | Planned | New owner | Missing acceptance. |\n",
	} {
		if len(checkDiagnosticAcceptance(invalid, implementation, trace, "", proofs)) == 0 {
			t.Fatal("incomplete diagnostic acceptance was admitted")
		}
	}
	changed := "| BL-223 | Completed | Materially changed CLI | Integrated report route. |\n"
	if len(checkDiagnosticAcceptance(foundation+changed+mcp, implementation, strings.Replace(trace, " BL-223", "", 1), "", proofs)) == 0 {
		t.Fatal("removing both declarations hid a changed existing owner")
	}
	wrong := proof
	wrong.Workloads = []string{"check:unrelated", "check:files"}
	skipped := proof
	skipped.Executions = []benchmarkExecution{{Test: "TestBL380Budget"}}
	for name, admissions := range map[string][]benchmarkOwnerAdmission{
		"absent": nil, "wrong": {wrong}, "skipped": {skipped},
	} {
		if len(checkDiagnosticAcceptance(foundation+cli+mcp+exempt, implementation, trace, "", admissions)) == 0 {
			t.Errorf("%s diagnostic proof was accepted", name)
		}
	}
	completed := foundation + cli + strings.Replace(mcp, "Planned", "Completed", 1)
	const ownerBinding = "Go example_test.go#BenchmarkBL388Fixture example_test.go#TestBL388Budget example_test.go#TestBL388Coverage"
	const proofRow = " **BL-323 DIRECT_CONSUMER.** Scenario: run the admitted fixture. Evidence: observe the complete result. Budget: enforce bounded response size. Positive: release the admitted observation. Negative: reject an incomplete observation. Gate: executable native diagnostic tests. Workloads: run_check:authorized-readiness. Targets: windows linux. Proof: " + ownerBinding + ". |\n"
	completed = strings.TrimSuffix(completed, " |\n") + proofRow
	ownerProof := benchmarkOwnerAdmission{Owner: "BL-388", Target: runtime.GOOS, Workloads: []string{"tools/list:ordinary"},
		Proof: ownerBinding, Executions: []benchmarkExecution{{Test: "TestBL388Coverage"}}}
	if len(checkDiagnosticAcceptance(completed, implementation, trace, "", append(proofs, ownerProof))) == 0 {
		t.Fatal("an unrelated successful owner workload qualified diagnosis")
	}
	ownerProof.Workloads = []string{"run_check:authorized-readiness"}
	if issues := checkDiagnosticAcceptance(completed, implementation, trace, "", append(proofs, ownerProof)); len(issues) != 0 {
		t.Fatalf("qualified diagnostic workload rejected: %v", issues)
	}
}

func TestDiagnosticTransportActivationsUseQualifiedRouteProof(t *testing.T) {
	t.Parallel()

	const implementation = "### BL-317 workflow semantics\n### BL-323 benchmark coverage\n### BL-380 shared runtime diagnostics\n"
	const trace = "implementation-contract.md#bl-323-benchmark-coverage\n**Diagnostic consumers** BL-391\n"
	const foundation = "| BL-380 | Planned | Diagnostics | **BL-380 FOUNDATION.** [Contract](implementation-contract.md#bl-380-shared-runtime-diagnostics). |\n"
	const benchmarks = "| BL-323 | Completed | Foundation | **BL-323 FOUNDATION.** [Contract](implementation-contract.md#bl-323-benchmark-coverage). |\n"
	const passive = "streamable-http/run_check:authorized-readiness"
	const active = "streamable-http/run_active_check:explicit-probe"
	const owner = "| BL-391 | In Progress | HTTP diagnostics | **BL-380 DIRECT_CONSUMER.** Reuse the typed passive and active result. Positive: accept an authorized report. Negative: reject disallowed root projection. Gate: framed diagnostic fixture. Diagnostic workloads: transport " + passive + "," + active + ". **BL-323 DIRECT_CONSUMER.** Scenario: run admitted HTTP fixtures. Evidence: observe the exact route response. Budget: enforce bounded response size. Positive: release the admitted result. Negative: reject an unrelated result. Gate: executable native HTTP diagnostics tests."
	const bench = "Go proof/diagnostics_test.go#BenchmarkBL391Fixture "
	const passiveTool = "| Runtime | `run_check` | BL-388 | Unassigned / IMPLEMENTED / streamable-http BL-391 "
	const activeTool = "| Runtime | `run_active_check` | BL-389 | Unassigned / IMPLEMENTED / streamable-http BL-391 "
	const rowEnd = " | Scoped / O | — |\n"
	plan := func(passiveState, activeState string) string {
		return adapterInventoryStart + "\n" + passiveTool + passiveState + rowEnd + activeTool + activeState + rowEnd + adapterInventoryEnd
	}
	fixture := benchmarkProofFixture(t)
	path := "proof/diagnostics_test.go"
	if err := os.WriteFile(filepath.Join(fixture.root, filepath.FromSlash(path)), []byte(`package proof
import (
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
)
const passive = "`+passive+`"
const active = "`+active+`"
func BenchmarkBL391Fixture(b *testing.B) { for i := 0; i < b.N; i++ { httptest.NewRequest("POST", "/mcp", nil) } }
func verifyRoute(t *testing.T, name string) {
    t.Run(name, func(t *testing.T) {
        op, _, _ := strings.Cut(strings.TrimPrefix(name, "streamable-http/"), ":")
        request := httptest.NewRequest("POST", "/mcp/"+op, nil)
        out := httptest.NewRecorder()
        http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            switch r.URL.Path {
            case "/mcp/run_check": w.Write([]byte("readiness"))
            case "/mcp/run_active_check": w.Write([]byte("verified cleanup"))
            default: w.WriteHeader(http.StatusNotFound)
            }
        }).ServeHTTP(out, request)
        want := "readiness"
        if name == active { want = "verified cleanup" }
        if out.Code != http.StatusOK || out.Body.String() != want || out.Body.Len() > 32 { t.Fatal("incorrect route, result, or budget") }
    })
}
func TestBL391PassiveBudget(t *testing.T) { verifyRoute(t, passive) }
func TestBL391ActiveBudget(t *testing.T) { verifyRoute(t, active) }
func TestBL391BothBudget(t *testing.T) { verifyRoute(t, passive); verifyRoute(t, active) }
func TestBL391PassiveCoverage(t *testing.T) { verifyRoute(t, passive) }
func TestBL391ActiveCoverage(t *testing.T) { verifyRoute(t, active) }
func TestBL391BothCoverage(t *testing.T) { verifyRoute(t, passive); verifyRoute(t, active) }
func TestBL391SkippedCoverage(t *testing.T) { t.Run(active, func(t *testing.T) { t.Skip("fixture skipped") }) }
`), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture.inventory[path] = true
	bind := func(workloads, budget, gate string) string {
		return owner + " Workloads: " + workloads + ". Targets: windows linux. Proof: " + bench + path + "#" + budget + " " + path + "#" + gate + ". |\n"
	}
	passiveProof := bind(passive, "TestBL391PassiveBudget", "TestBL391PassiveCoverage")
	activeProof := bind(active, "TestBL391ActiveBudget", "TestBL391ActiveCoverage")
	bothProof := bind(passive+" "+active, "TestBL391BothBudget", "TestBL391BothCoverage")
	baseline := benchmarkOwnerAdmission{Owner: "BL-380", Target: runtime.GOOS, Proof: diagnosticProofBinding,
		Workloads: []string{"check:passive", "check:files"}, Executions: []benchmarkExecution{{Test: "TestBL380Coverage"}, {Test: "TestBL380Budget"}}}
	for _, tc := range []struct {
		name, plan, row string
		benchmarkFail   bool
		diagnosticFail  bool
	}{
		{"passive only", plan("IMPLEMENTED", "PLANNED"), passiveProof, false, false},
		{"active only", plan("PLANNED", "IMPLEMENTED"), activeProof, false, false},
		{"both routes", plan("IMPLEMENTED", "IMPLEMENTED"), bothProof, false, false},
		{"active proof missing", plan("IMPLEMENTED", "IMPLEMENTED"), passiveProof, false, true},
		{"wrong route proof", plan("PLANNED", "IMPLEMENTED"), passiveProof, false, true},
		{"wrong route activation", strings.ReplaceAll(plan("PLANNED", "IMPLEMENTED"), "streamable-http BL-391", "other-transport BL-391"), activeProof, false, true},
		{"wrong transport owner", strings.ReplaceAll(plan("PLANNED", "IMPLEMENTED"), "streamable-http BL-391", "streamable-http BL-399"), activeProof, false, true},
		{"skipped active fixture", plan("PLANNED", "IMPLEMENTED"), bind(active, "TestBL391ActiveBudget", "TestBL391SkippedCoverage"), true, true},
		{"wrong owner locator", plan("PLANNED", "IMPLEMENTED"), bind(active, "TestBL391ActiveBudget", "TestBL067Coverage"), true, true},
		{"missing route declaration", plan("IMPLEMENTED", "PLANNED"), strings.Replace(passiveProof, ","+active, "", 1), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var proved []benchmarkOwnerAdmission
			fixture.admitted = &proved
			benchmarkIssues := checkBenchmarkAcceptance(benchmarks+tc.row, implementation, trace, tc.plan, fixture)
			diagnosticIssues := checkDiagnosticAcceptance(foundation+tc.row, implementation, trace, tc.plan, append(proved, baseline))
			if (len(benchmarkIssues) > 0) != tc.benchmarkFail || (len(diagnosticIssues) > 0) != tc.diagnosticFail {
				t.Fatalf("benchmark issues=%+v, diagnostic issues=%+v", benchmarkIssues, diagnosticIssues)
			}
		})
	}
}
