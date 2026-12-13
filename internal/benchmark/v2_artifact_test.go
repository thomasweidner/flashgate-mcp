package benchmark

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

type benchmarkSchemaLoader struct{}

func (benchmarkSchemaLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("unbound benchmark schema: %s", url)
}

func TestV2ArtifactSchemaUsesOfflineHistoricalDefinitions(t *testing.T) {
	dir := filepath.Join("..", "..", "benchmarks")
	contract, err := loadV2Contract(filepath.Join(dir, "v2"))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(benchmarkSchemaLoader{})
	const prefix = "https://flashgate.local/schemas/"
	for id, file := range map[string]string{
		"benchmark-baseline-v1.json":          "baseline.schema.json",
		"benchmark-result-v2.json":            "v2/result.schema.json",
		"benchmark-semantic-evidence-v2.json": "v2/semantic-evidence.schema.json",
	} {
		raw, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		def, err := mcptest.SchemaInstance(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := compiler.AddResource(prefix+id, def); err != nil {
			t.Fatal(err)
		}
	}
	schema, err := compiler.Compile(prefix + "benchmark-result-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	result := validV2Artifact(t, contract)
	result.Warnings, result.UnsupportedMetrics = []string{}, []string{}
	check := func(r Result) error {
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		artifact, err := mcptest.SchemaInstance(raw)
		if err != nil {
			return err
		}
		return schema.Validate(artifact)
	}
	if err := check(result); err != nil {
		t.Fatal(err)
	}
	result.SemanticEvidence = nil
	if err := check(result); err == nil {
		t.Fatal("V2 schema admitted an artifact without its semantic evidence")
	}
}

func TestV2ArtifactRequiresQualifiedWorkWithoutBudgets(t *testing.T) {
	dir := filepath.Join("..", "..", "benchmarks", "v2")
	contract, err := loadV2Contract(dir)
	if err != nil {
		t.Fatal(err)
	}
	result := validV2Artifact(t, contract)
	if err := contract.validateArtifact(result); err != nil {
		t.Fatalf("complete synthetic fixture: %v", err)
	}
	for _, budgets := range []bool{false, true} {
		t.Run(fmt.Sprintf("budgets=%v", budgets), func(t *testing.T) {
			for name, damage := range map[string]func(*Result){
				"unknown suite": func(r *Result) { r.BenchmarkSuiteVersion = BenchmarkSuiteVersion },
				"native change": func(r *Result) { r.SemanticEvidence.NativeCorpusSHA256 = strings.Repeat("0", 64) },
				"missing observation": func(r *Result) {
					r.SemanticEvidence.Samples = r.SemanticEvidence.Samples[1:]
				},
				"additional observation": func(r *Result) {
					r.SemanticEvidence.Samples = append(r.SemanticEvidence.Samples, r.SemanticEvidence.Samples[0])
				},
				"wrong equal-length content": func(r *Result) {
					samples := r.SemanticEvidence.Samples
					batch := samples[len(samples)-1].Operations
					batch[1].Value.PayloadSHA256 = batch[2].Value.PayloadSHA256
				},
				"swapped file responses": func(r *Result) {
					samples := r.SemanticEvidence.Samples
					batch := samples[len(samples)-1].Operations
					batch[1], batch[2] = batch[2], batch[1]
				},
				"wrong dispatch": func(r *Result) {
					r.SemanticEvidence.Samples[0].Operations[0].Identity.Backend = "different"
				},
				"wrong native audit route": func(r *Result) {
					last := r.SemanticEvidence.Samples[len(r.SemanticEvidence.Samples)-1]
					last.Operations[1].Value.Audit[1].Backend = "different"
				},
				"absent native audit lifecycle": func(r *Result) {
					last := r.SemanticEvidence.Samples[len(r.SemanticEvidence.Samples)-1]
					last.Operations[1].Value.Audit = nil
				},
				"replayed native audit operation": func(r *Result) {
					last := r.SemanticEvidence.Samples[len(r.SemanticEvidence.Samples)-1]
					last.Operations[2].Value.Audit = last.Operations[1].Value.Audit
				},
				"fabricated native outcome correlation": func(r *Result) {
					last := r.SemanticEvidence.Samples[len(r.SemanticEvidence.Samples)-1]
					last.Operations[1].Value.Audit[2].Parent = "foreign:9"
				},
				"incorrect lifecycle":        func(r *Result) { r.SemanticEvidence.Samples[0].ExitStatus = 9 },
				"missing measurements":       func(r *Result) { r.SemanticEvidence.Samples[0].Measurements = nil },
				"missing shutdown":           func(r *Result) { r.SemanticEvidence.Samples[0].Measurements.ShutdownNS = 0 },
				"forged startup timing":      func(r *Result) { r.StartMeasurements.FirstProcessStart.DurationNS.Max++ },
				"impossible timing order":    func(r *Result) { r.Workflows[0].DurationNS.P95 = r.Workflows[0].DurationNS.Max + 1 },
				"resource sample undercount": func(r *Result) { r.Resources.IdleWorkingSetBytes.Samples-- },
				"contradictory status":       func(r *Result) { r.Resources.Status = "not_supported" },
				"lost raw CPU measurement":   func(r *Result) { r.SemanticEvidence.Samples[0].Measurements.Resources.UserCPUNS = nil },
				"disguised diagnostic":       func(r *Result) { r.MeasurementQualification = "diagnostic" },
				"forged aggregate":           func(r *Result) { r.Workflows[len(r.Workflows)-1].ReadBytes.Max-- },
				"forged budget report": func(r *Result) {
					r.BudgetEvaluation.SoftWarnings++
				},
			} {
				t.Run(name, func(t *testing.T) {
					result := validV2Artifact(t, contract)
					if budgets {
						result.SemanticEvidence.BudgetsApplied = true
						if err := contract.evaluate(filepath.Join(contract.dir, "budgets.json"), &result); err != nil {
							t.Fatal(err)
						}
					}
					damage(&result)
					for _, platform := range []string{"windows", "linux"} {
						result.OS = platform
						if err := contract.validateArtifact(result); err == nil {
							t.Fatalf("accepted semantically invalid %s artifact", platform)
						}
					}
				})
			}
		})
	}
}

func TestV2ReferenceRejectsWrongActualWireResults(t *testing.T) {
	contract, err := loadV2Contract(filepath.Join("..", "..", "benchmarks", "v2"))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		scenario string
		mutate   func(string) string
	}{
		{"initialize", func(body string) string { return strings.Replace(body, "flashgate", "othergate", 1) }},
		{"read_file_small", func(body string) string { return strings.Replace(body, "FlashGate", "OtherGate", 1) }},
		{"read_file_small", func(body string) string { return strings.Replace(body, "benchmark", "bench", 1) }},
		{"read_file_small", func(body string) string { return strings.Replace(body, `"size":26`, `"size":25`, 1) }},
		{"list_directory_small", func(body string) string { return strings.Replace(body, "b.txt", "a.txt", 1) }},
		{"get_path_info_missing", func(body string) string { return strings.Replace(body, "missing.txt", "another.txt", 1) }},
		{"initialize_tools_list", func(body string) string { return strings.Replace(body, "Read File", "Read Data", 1) }},
	} {
		t.Run(test.scenario, func(t *testing.T) {
			scenario := contract.scenarios[scenarioKey{test.scenario, "read_only"}]
			index := len(scenario.bound) - 1
			bound := scenario.bound[index]
			frame := bound.wire.Frames[0]
			body := test.mutate(string(frame.Expected))
			if body == string(frame.Expected) {
				t.Fatal("regression fixture did not mutate the reference")
			}
			request, err := marshalRequest(index+1, scenario.steps[index])
			if err != nil {
				t.Fatal(err)
			}
			line := fmt.Appendf(nil, "{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":%s}\n", frame.ID, body)
			if _, err := bound.observe(index+1, request, line, json.RawMessage(body)); err == nil {
				t.Fatal("incorrect actual result qualified")
			}
		})
	}
	if _, err := readResponseFrame(bufio.NewReader(strings.NewReader(`{"jsonrpc":"2.0","id":1}`))); err == nil {
		t.Fatal("incomplete response frame was accepted")
	}
}

func validV2Artifact(t *testing.T, contract v2Contract) Result {
	t.Helper()
	result := Result{
		SchemaVersion: ResultSchemaV2, BenchmarkSuiteVersion: BenchmarkSuiteV2,
		WorkflowCatalogVersion: WorkflowCatalogV2, CorpusVersion: CorpusVersionV2,
		Project: "flashgate-mcp", Commit: "unknown", GeneratedAtUTC: time.Unix(1, 0).UTC(), GoVersion: "fixture",
		OS: "linux", Architecture: "amd64", RuntimeMode: "direct_stdio", Transport: "stdio",
		ExecutionBackend: "current_process", Profile: "read_only", Parallelism: 1, Repetitions: 1,
		BudgetEvaluation: BudgetEvaluation{SchemaVersion: BudgetSchemaV2, Messages: []string{}},
		SemanticEvidence: &SemanticEvidence{
			Version: SemanticEvidenceV2, ContractSHA256: contract.identity, NativeCorpusSHA256: corpusIdentity(contract.files),
		},
	}
	var samples []processSample
	observe := func(name, profile string) processSample {
		scenario := contract.scenarios[scenarioKey{name, profile}]
		notification, _ := marshalNotification(initializedNotificationSpec())
		counts, _ := scenario.fixtureSummary()
		sample := processSample{
			startupNS: 1, durationNS: uint64(len(scenario.steps)), shutdownNS: 3, counters: counts,
			resources: sampleResources{
				IdleWorkingSetBytes: metricPointer(4096), PeakWorkingSetBytes: metricPointer(8192),
				UserCPUNS: metricPointer(0), SystemCPUNS: metricPointer(0),
			},
			semantic: semanticSampleEvidence{
				Scenario: name, Profile: profile, Repetition: 1, InitializedSHA256: digestBytes(notification),
			},
		}
		sequence := 1
		for i, bound := range scenario.bound {
			request, err := marshalRequest(i+1, scenario.steps[i])
			if err != nil {
				t.Fatal(err)
			}
			frame := bound.wire.Frames[0]
			line := fmt.Appendf(nil, "{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":%s}\n", frame.ID, frame.Expected)
			observation, err := bound.observe(i+1, request, line, frame.Expected)
			if err != nil {
				t.Fatal(err)
			}
			if bound.audit.Operation != "" {
				observation.Value.Audit = fixtureAuditEvents(name+"-"+profile, i+1, sequence, bound.audit, observation.Value)
				sequence += len(observation.Value.Audit)
			}
			sample.semantic.Operations = append(sample.semantic.Operations, observation)
			sample.records = append(sample.records, responseRecord{
				method: scenario.steps[i].Method, result: frame.Expected, requestBytes: observation.Value.RequestBytes,
				responseBytes: observation.Value.ResponseBytes, resultBytes: observation.Value.ResultBytes,
			})
		}
		sample.semantic.Measurements = sample.measurements()
		result.SemanticEvidence.Samples = append(result.SemanticEvidence.Samples, sample.semantic)
		samples = append(samples, sample)
		return sample
	}
	result.StartMeasurements.FirstProcessStart = startMeasurement([]processSample{observe("first_process_start", "read_only")})
	result.StartMeasurements.SubsequentProcessStart = startMeasurement([]processSample{observe("subsequent_process_start", "read_only")})
	for _, profile := range expectedToolsListProfiles {
		measurement, err := toolsListMeasurement(profile, observe("tools_list", profile))
		if err != nil {
			t.Fatal(err)
		}
		result.ToolsList = append(result.ToolsList, measurement)
	}
	for _, workflow := range contract.workflows {
		result.Workflows = append(result.Workflows, workflowMeasurement(workflow.name, []processSample{observe(workflow.name, "read_only")}))
	}
	result.Resources = summarizeResources(samples)
	result.UnsupportedMetrics, result.MeasurementQualification = qualifyMeasurements(result.Resources, len(samples))
	return result
}

func TestV2ArtifactRetainsPartialResourceMeasurementsAsDiagnostic(t *testing.T) {
	contract, err := loadV2Contract(filepath.Join("..", "..", "benchmarks", "v2"))
	if err != nil {
		t.Fatal(err)
	}
	result := validV2Artifact(t, contract)
	result.SemanticEvidence.Samples[0].Measurements.Resources.SystemCPUNS = nil
	result.StartMeasurements.FirstProcessStart.Resources.SystemCPUNS = nil
	result.Resources.SystemCPUNS.Samples--
	result.UnsupportedMetrics = []string{"system_cpu_ns"}
	result.MeasurementQualification = "diagnostic"
	if err := contract.validateArtifact(result); err != nil {
		t.Fatalf("diagnostic measurements rejected: %v", err)
	}
	result.StartMeasurements.FirstProcessStart.Resources.SystemCPUNS = &MetricSummary{Samples: 1}
	if err := contract.validateArtifact(result); err == nil {
		t.Fatal("accepted a zero placeholder for the missing measurement")
	}
}

// BenchmarkV2Qualification isolates the controller-side check from server
// startup, I/O and process measurements. It uses no external service.
func BenchmarkV2Qualification(b *testing.B) {
	contract, err := loadV2Contract(filepath.Join("..", "..", "benchmarks", "v2"))
	if err != nil {
		b.Fatal(err)
	}
	for _, name := range []string{"read_file_64kib", "list_directory_500_entries"} {
		b.Run(name, func(b *testing.B) {
			scenario := contract.scenarios[scenarioKey{name, "read_only"}]
			bound := scenario.bound[1]
			request, err := marshalRequest(2, scenario.steps[1])
			if err != nil {
				b.Fatal(err)
			}
			frame := bound.wire.Frames[0]
			line := fmt.Appendf(nil, "{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":%s}\n", frame.ID, frame.Expected)
			b.ReportAllocs()
			b.SetBytes(int64(len(line)))
			for b.Loop() {
				if _, err := bound.observe(2, request, line, frame.Expected); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
