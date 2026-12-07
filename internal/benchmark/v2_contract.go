package benchmark

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

type v2Suite struct {
	Version  string `json:"version"`
	Result   string `json:"result"`
	Workflow string `json:"workflows"`
	Corpus   string `json:"corpus"`
	Budgets  string `json:"budgets"`
	Evidence string `json:"evidence"`
}

type v2WorkflowCatalog struct {
	Version   string          `json:"version"`
	Workflows []v2WorkflowRow `json:"workflows"`
}

type v2WorkflowRow struct {
	Name         string   `json:"name"`
	Steps        []string `json:"steps"`
	Calls        int      `json:"calls"`
	PayloadBytes uint64   `json:"payload_bytes"`
	Entries      uint64   `json:"entries"`
}

type v2BudgetPolicy struct {
	Version string      `json:"version"`
	Hard    string      `json:"hard"`
	Soft    softBudgets `json:"soft"`
}

type scenarioKey struct {
	name, profile string
}

type scenarioContract struct {
	steps []requestSpec
	bound []boundRequest
}

type v2Contract struct {
	dir       string
	identity  string
	files     map[string]string
	workflows []workflowDefinition
	scenarios map[scenarioKey]scenarioContract
	budget    budgetFile
}

func loadV2Contract(dir string) (v2Contract, error) {
	return bindV2Workflows(dir, referenceWorkflows())
}

func bindV2Workflows(dir string, workflows []workflowDefinition) (v2Contract, error) {
	if dir == "" {
		dir = filepath.Join("benchmarks", "v2")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return v2Contract{}, err
	}
	var identities bytes.Buffer
	read := func(name string, destination any) error {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return benchmarkReadError("V2 contract", name, err)
		}
		if err := decodeStrictJSON(raw, destination); err != nil {
			return fmt.Errorf("decode V2 contract %s: %w", name, err)
		}
		fmt.Fprintln(&identities, name, digestBytes(raw))
		return nil
	}
	var suite v2Suite
	var corpus referenceCorpus
	var catalog v2WorkflowCatalog
	var policy v2BudgetPolicy
	if err := read("suite.json", &suite); err != nil {
		return v2Contract{}, err
	}
	if err := read("workflows.json", &catalog); err != nil {
		return v2Contract{}, err
	}
	if err := read("corpus.json", &corpus); err != nil {
		return v2Contract{}, err
	}
	if err := read("budgets.json", &policy); err != nil {
		return v2Contract{}, err
	}
	// Both schemas are required artifacts of the contract, even though the
	// executable validator independently verifies their typed semantics.
	for _, entry := range []struct{ file, version string }{
		{"result.schema.json", "https://flashgate.local/schemas/benchmark-result-v2.json"},
		{"semantic-evidence.schema.json", "https://flashgate.local/schemas/benchmark-semantic-evidence-v2.json"},
	} {
		raw, err := os.ReadFile(filepath.Join(dir, entry.file))
		if err != nil {
			return v2Contract{}, benchmarkReadError("V2 contract", entry.file, err)
		}
		value, err := decodeWireJSON(raw)
		fields, ok := value.(map[string]any)
		if err != nil || !ok || fields["$id"] != entry.version {
			return v2Contract{}, fmt.Errorf("invalid V2 schema identity in %s", entry.file)
		}
		fmt.Fprintln(&identities, entry.file, digestBytes(raw))
	}
	if suite != (v2Suite{BenchmarkSuiteV2, ResultSchemaV2, WorkflowCatalogV2, CorpusVersionV2, BudgetSchemaV2, SemanticEvidenceV2}) ||
		catalog.Version != WorkflowCatalogV2 || policy.Version != BudgetSchemaV2 ||
		policy.Hard != "exact_fixture_wire_limits" ||
		corpus != (referenceCorpus{CorpusVersionV2, smallFileContent, 65536, 500, 10}) {
		return v2Contract{}, errors.New("unknown or mixed benchmark V2 definitions")
	}
	contract := v2Contract{
		dir: dir, files: referenceFiles(corpus), workflows: workflows,
		scenarios: make(map[scenarioKey]scenarioContract),
		budget: budgetFile{SchemaVersion: BudgetSchemaV2, Soft: policy.Soft,
			Hard: hardBudgets{
				ToolsList: make(map[string]toolsListBudget), Workflows: make(map[string]workflowBudget),
				Serialization: serializationBudgetSet{},
			}},
	}
	add := func(name, profile string, steps []requestSpec) (scenarioContract, error) {
		key := scenarioKey{name, profile}
		if _, exists := contract.scenarios[key]; exists {
			return scenarioContract{}, fmt.Errorf("duplicate V2 scenario %s/%s", name, profile)
		}
		bound, err := bindScenario(dir, profile, contract.files, steps)
		if err != nil {
			return scenarioContract{}, fmt.Errorf("bind scenario %s/%s: %w", name, profile, err)
		}
		entry := scenarioContract{steps: steps, bound: bound}
		contract.scenarios[key] = entry
		return entry, nil
	}
	for _, name := range []string{"first_process_start", "subsequent_process_start"} {
		if _, err := add(name, "read_only", []requestSpec{initializeSpec()}); err != nil {
			return v2Contract{}, err
		}
	}
	for _, profile := range expectedToolsListProfiles {
		scenario, err := add("tools_list", profile, []requestSpec{initializeSpec(), toolsListSpec()})
		if err != nil {
			return v2Contract{}, err
		}
		request := scenario.bound[1]
		tools, schemas, err := decodeToolsList(request.wire.Frames[0].Expected)
		if err != nil || tools == 0 || tools != schemas {
			return v2Contract{}, fmt.Errorf("incomplete reviewed tools/list catalog for %s", profile)
		}
		counts := request.fixtureSizes()
		fmt.Fprintln(&identities, profile, digestBytes(request.wire.Frames[0].Expected))
		contract.budget.Hard.ToolsList[profile] = toolsListBudget{
			ToolCount: tools, SchemaCount: schemas,
			MaxRequestBytes: counts.RequestBytes, MaxResponseBytes: counts.ResponseBytes, MaxResultBytes: counts.ResultBytes,
		}
	}
	if len(catalog.Workflows) != len(contract.workflows) {
		return v2Contract{}, errors.New("V2 workflow inventory differs from the runner")
	}
	for i, workflow := range contract.workflows {
		scenario, err := add(workflow.name, "read_only", workflow.requests)
		if err != nil {
			return v2Contract{}, err
		}
		counts, steps := scenario.fixtureSummary()
		actual := catalog.Workflows[i]
		if actual.Name != workflow.name || !slices.Equal(actual.Steps, steps) ||
			actual.Calls != counts.Calls || actual.PayloadBytes != counts.ReadBytes || actual.Entries != counts.Entries {
			return v2Contract{}, fmt.Errorf("V2 workflow row differs from independently bound %s", workflow.name)
		}
		contract.budget.Hard.Workflows[workflow.name] = workflowBudget{
			Calls: counts.Calls, MaxRequestBytes: counts.RequestBytes, MaxResponseBytes: counts.ResponseBytes,
			MaxResultBytes: counts.ResultBytes, MaxReadBytes: counts.ReadBytes, MaxEntries: counts.Entries,
		}
	}
	if err := validateBudgetDefinitions(contract.budget, contract.workflowNames()); err != nil {
		return v2Contract{}, err
	}
	contract.identity = digestBytes(identities.Bytes())
	return contract, nil
}

func (request boundRequest) fixtureSizes() Counters {
	frame := request.wire.Frames[0]
	// JSONL adds the matching JSON-RPC envelope, decimal ID and newline.
	return Counters{
		RequestBytes:  request.requestBytes,
		ResponseBytes: uint64(len(frame.Expected) + len(frame.ID) + len(`{"jsonrpc":"2.0","id":,"result":}`) + 1),
		ResultBytes:   uint64(len(frame.Expected)),
	}
}

func (scenario scenarioContract) fixtureSummary() (Counters, []string) {
	notification, _ := marshalNotification(initializedNotificationSpec())
	counts := Counters{RequestBytes: uint64(len(notification))}
	var steps []string
	for i, request := range scenario.bound {
		sizes := request.fixtureSizes()
		counts.RequestBytes += sizes.RequestBytes
		counts.ResponseBytes += sizes.ResponseBytes
		counts.ResultBytes += sizes.ResultBytes
		counts.Entries += request.entries
		for _, part := range request.wire.Reference {
			counts.ReadBytes += uint64(len(part.Bytes))
		}
		id := request.expectation.Identity
		step := id.Method
		if id.Tool != "" {
			counts.Calls++
			step += ":" + id.Tool + "(" + id.Operand + ")"
		}
		steps = append(steps, step)
		if i == 0 {
			steps = append(steps, "notifications/initialized")
		}
	}
	return counts, steps
}

func (contract v2Contract) workflowNames() []string {
	names := make([]string, len(contract.workflows))
	for i, workflow := range contract.workflows {
		names[i] = workflow.name
	}
	return names
}

func (contract v2Contract) evaluate(path string, result *Result) error {
	canonical := filepath.Join(contract.dir, "budgets.json")
	observed, err := filepath.Abs(path)
	if err != nil || observed != canonical {
		return fmt.Errorf("V2 benchmark budgets must be the bound contract at %s", filepath.Base(canonical))
	}
	evaluation, err := evaluateBoundBudgets(contract.budget, contract.workflowNames(), *result)
	if err != nil {
		return err
	}
	result.BudgetEvaluation = evaluation
	return nil
}
