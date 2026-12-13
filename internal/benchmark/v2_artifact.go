package benchmark

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"

	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

// ValidateV2Artifact independently checks a new result against the bound V2
// contract. Historical artifacts continue through the existing V1 validator.
func ValidateV2Artifact(artifactPath, contractDir string) (string, error) {
	raw, err := os.ReadFile(artifactPath)
	if err != nil {
		return "", benchmarkReadError("V2 benchmark artifact", artifactPath, err)
	}
	var result Result
	if err := decodeStrictJSON(raw, &result); err != nil {
		return "", fmt.Errorf("decode V2 benchmark artifact: %w", err)
	}
	contract, err := loadV2Contract(contractDir)
	if err != nil {
		return "", err
	}
	if err := contract.validateArtifact(result); err != nil {
		return "", err
	}
	return result.MeasurementQualification, nil
}

func (contract v2Contract) validateArtifact(result Result) error {
	if result.SchemaVersion != ResultSchemaV2 || result.BenchmarkSuiteVersion != BenchmarkSuiteV2 ||
		result.WorkflowCatalogVersion != WorkflowCatalogV2 || result.CorpusVersion != CorpusVersionV2 {
		return errors.New("V2 artifact schema, suite, workflow or corpus identity differs")
	}
	if err := validateArtifactMeasurements(result, BudgetSchemaV2); err != nil {
		return err
	}
	evidence := result.SemanticEvidence
	if evidence == nil || evidence.Version != SemanticEvidenceV2 || evidence.ContractSHA256 != contract.identity ||
		evidence.NativeCorpusSHA256 != corpusIdentity(contract.files) {
		return errors.New("missing or unbound V2 semantic evidence")
	}
	if len(result.Workflows) != len(contract.workflows) || len(result.ToolsList) != len(expectedToolsListProfiles) {
		return errors.New("V2 workflow or catalog inventory differs")
	}
	notification, err := marshalNotification(initializedNotificationSpec())
	if err != nil {
		return err
	}
	notificationDigest := digestBytes(notification)
	samples := evidence.Samples
	allObserved := make([]processSample, 0, len(samples))
	runtimes := make(map[string]bool)
	take := func(key scenarioKey, count int) ([]processSample, error) {
		if count < 1 || count > len(samples) {
			return nil, fmt.Errorf("missing samples for %s/%s", key.name, key.profile)
		}
		scenario := contract.scenarios[key]
		bound := make([]mcptest.OperationExpectation[semanticResult], len(scenario.bound))
		for i, request := range scenario.bound {
			bound[i] = request.expectation
		}
		observed := make([]processSample, count)
		for index, sample := range samples[:count] {
			if sample.Scenario != key.name || sample.Profile != key.profile || sample.Repetition != index+1 ||
				sample.InitializedSHA256 != notificationDigest || sample.ExitStatus != 0 {
				return nil, fmt.Errorf("incorrect sample identity or lifecycle for %s/%s", key.name, key.profile)
			}
			timing := sample.Measurements
			if timing == nil || timing.Resources == nil || timing.StartupNS == 0 || timing.ShutdownNS == 0 ||
				timing.DurationNS < timing.StartupNS ||
				(len(bound) == 1 && timing.DurationNS != timing.StartupNS) {
				return nil, fmt.Errorf("missing or inconsistent process measurements for %s/%s repetition %d", key.name, key.profile, sample.Repetition)
			}
			if err := mcptest.CheckWorkflow(bound, sample.Operations); err != nil {
				return nil, fmt.Errorf("%s repetition %d: %w", key.name, sample.Repetition, err)
			}
			runtime, err := checkAuditEvidence(scenario.bound, sample.Operations)
			if err != nil {
				return nil, fmt.Errorf("%s repetition %d: %w", key.name, sample.Repetition, err)
			}
			if runtime != "" {
				if runtimes[runtime] {
					return nil, fmt.Errorf("%s repetition %d: replayed native audit runtime", key.name, sample.Repetition)
				}
				runtimes[runtime] = true
			}
			counter := Counters{RequestBytes: uint64(len(notification))}
			for i, observation := range sample.Operations {
				request := scenario.bound[i]
				size := request.fixtureSizes()
				value := observation.Value
				if value.ResultBytes != size.ResultBytes || value.ResponseBytes != size.ResponseBytes {
					return nil, fmt.Errorf("%s repetition %d has invalid frame sizes", key.name, sample.Repetition)
				}
				counter.RequestBytes += value.RequestBytes
				counter.ResponseBytes += value.ResponseBytes
				counter.ResultBytes += value.ResultBytes
				counter.ReadBytes += value.PayloadBytes
				counter.Entries += value.Entries
				if observation.Identity.Method == "tools/call" {
					counter.Calls++
				}
			}
			observed[index] = processSample{
				startupNS: timing.StartupNS, durationNS: timing.DurationNS, resources: *timing.Resources,
				counters: counter, semantic: sample, exitStatus: sample.ExitStatus,
			}
		}
		samples = samples[count:]
		allObserved = append(allObserved, observed...)
		return observed, nil
	}
	for _, entry := range []struct {
		key         string
		count       int
		measurement StartMeasurement
	}{
		{"first_process_start", 1, result.StartMeasurements.FirstProcessStart},
		{"subsequent_process_start", result.Repetitions, result.StartMeasurements.SubsequentProcessStart},
	} {
		observed, err := take(scenarioKey{entry.key, "read_only"}, entry.count)
		if err != nil {
			return err
		}
		measurement, expected := entry.measurement, startMeasurement(observed)
		if measurement.Repetitions != expected.Repetitions || measurement.RequestBytes != expected.RequestBytes ||
			measurement.ResponseBytes != expected.ResponseBytes || measurement.ResultBytes != expected.ResultBytes ||
			measurement.DurationNS != expected.DurationNS ||
			!reflect.DeepEqual(measurement.Resources, expected.Resources) ||
			!reflect.DeepEqual(measurement.ExitStatuses, expected.ExitStatuses) {
			return fmt.Errorf("startup aggregates differ from evidence for %s", entry.key)
		}
	}
	for i, profile := range expectedToolsListProfiles {
		observed, err := take(scenarioKey{"tools_list", profile}, 1)
		if err != nil {
			return err
		}
		catalog := observed[0].semantic.Operations[1].Value
		budget := contract.budget.Hard.ToolsList[profile]
		if result.ToolsList[i] != (ToolsListMeasurement{
			Profile: profile, ToolCount: budget.ToolCount, SchemaCount: budget.SchemaCount,
			RequestBytes: catalog.RequestBytes, ResponseBytes: catalog.ResponseBytes, ResultBytes: catalog.ResultBytes,
			ApproxTokensBytes4: approxTokensBytes4(catalog.ResponseBytes),
		}) {
			return fmt.Errorf("catalog measurement differs from evidence for %s", profile)
		}
	}
	for i, workflow := range contract.workflows {
		observed, err := take(scenarioKey{workflow.name, "read_only"}, result.Repetitions)
		if err != nil {
			return err
		}
		measurement, expected := result.Workflows[i], workflowMeasurement(workflow.name, observed)
		if measurement.Name != expected.Name || measurement.Calls != expected.Calls ||
			measurement.Repetitions != expected.Repetitions || measurement.RequestBytes != expected.RequestBytes ||
			measurement.ResponseBytes != expected.ResponseBytes || measurement.ResultBytes != expected.ResultBytes ||
			measurement.ReadBytes != expected.ReadBytes || measurement.Entries != expected.Entries ||
			measurement.WrittenBytes != expected.WrittenBytes || measurement.ScannedBytes != expected.ScannedBytes ||
			measurement.ApproxTokensBytes4 != expected.ApproxTokensBytes4 || measurement.DurationNS != expected.DurationNS ||
			!reflect.DeepEqual(measurement.Resources, expected.Resources) || !completeWorkflowMeasurement(measurement) ||
			!reflect.DeepEqual(measurement.ExitStatuses, expected.ExitStatuses) {
			return fmt.Errorf("workflow aggregates differ from evidence for %s", workflow.name)
		}
	}
	if len(samples) != 0 {
		return errors.New("V2 artifact has unexpected additional samples")
	}
	resources := summarizeResources(allObserved)
	missing, qualification := qualifyMeasurements(resources, len(allObserved))
	if !reflect.DeepEqual(result.Resources, resources) || !slices.Equal(result.UnsupportedMetrics, missing) ||
		result.MeasurementQualification != qualification {
		return errors.New("global resource aggregates or measurement qualification differ from sample evidence")
	}
	budget := BudgetEvaluation{SchemaVersion: BudgetSchemaV2, Messages: []string{}}
	if evidence.BudgetsApplied {
		budget, err = evaluateBoundBudgets(contract.budget, contract.workflowNames(), result)
		if err != nil {
			return err
		}
	}
	if budget.HardFailures != result.BudgetEvaluation.HardFailures || budget.SoftWarnings != result.BudgetEvaluation.SoftWarnings ||
		!slices.Equal(budget.Messages, result.BudgetEvaluation.Messages) {
		return errors.New("embedded budget evaluation differs from independently evaluated V2 budgets")
	}
	if budget.HardFailures != 0 {
		return fmt.Errorf("V2 artifact exceeds %d hard budget limits", budget.HardFailures)
	}
	return nil
}
