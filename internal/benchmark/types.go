package benchmark

import "time"

const (
	// ResultSchemaVersion identifies the machine-readable benchmark result contract.
	ResultSchemaVersion = "flashgate-benchmark/v1"
	// BudgetSchemaVersion identifies the machine-readable regression budget contract.
	BudgetSchemaVersion = "flashgate-benchmark-budgets/v1"
	// BenchmarkSuiteVersion identifies the benchmark implementation and measurement semantics.
	BenchmarkSuiteVersion = "flashgate-benchmark-suite/v1"
	// WorkflowCatalogVersion identifies the reference workflow catalog.
	WorkflowCatalogVersion = "flashgate-benchmark-workflows/v1"
	// CorpusVersion identifies the deterministic benchmark fixture corpus.
	CorpusVersion      = "flashgate-benchmark-corpus/v1"
	ResultSchemaV2     = "flashgate-benchmark/v2"
	BudgetSchemaV2     = "flashgate-benchmark-budgets/v2"
	BenchmarkSuiteV2   = "flashgate-benchmark-suite/v2.1"
	WorkflowCatalogV2  = "flashgate-benchmark-workflows/v2"
	CorpusVersionV2    = "flashgate-benchmark-corpus/v2"
	SemanticEvidenceV2 = "flashgate-benchmark-semantic-evidence/v2.1"
)

// Result is the versioned, host-path-free benchmark result.
type Result struct {
	SchemaVersion            string                   `json:"schema_version"`
	BenchmarkSuiteVersion    string                   `json:"benchmark_suite_version"`
	WorkflowCatalogVersion   string                   `json:"workflow_catalog_version"`
	CorpusVersion            string                   `json:"corpus_version"`
	Project                  string                   `json:"project"`
	Commit                   string                   `json:"commit"`
	WorkingTreeDirty         bool                     `json:"working_tree_dirty"`
	GeneratedAtUTC           time.Time                `json:"generated_at_utc"`
	GoVersion                string                   `json:"go_version"`
	OS                       string                   `json:"os"`
	Architecture             string                   `json:"architecture"`
	RuntimeMode              string                   `json:"runtime_mode"`
	Transport                string                   `json:"transport"`
	ExecutionBackend         string                   `json:"execution_backend"`
	Profile                  string                   `json:"profile"`
	Parallelism              int                      `json:"parallelism"`
	Repetitions              int                      `json:"repetitions"`
	StartMeasurements        ProcessStartMeasurements `json:"start_measurements"`
	Resources                ResourceSummary          `json:"resource_measurements"`
	ToolsList                []ToolsListMeasurement   `json:"tools_list_measurements"`
	Workflows                []WorkflowMeasurement    `json:"workflow_measurements"`
	BudgetEvaluation         BudgetEvaluation         `json:"budget_evaluation"`
	Warnings                 []string                 `json:"warnings"`
	UnsupportedMetrics       []string                 `json:"unsupported_metrics"`
	MeasurementQualification string                   `json:"measurement_qualification,omitempty"`
	SemanticEvidence         *SemanticEvidence        `json:"semantic_evidence,omitempty"`
}

// SemanticEvidence retains an ordered compact observation for every qualified
// startup, catalog process and workflow repetition.
type SemanticEvidence struct {
	Version            string                   `json:"version"`
	ContractSHA256     string                   `json:"contract_sha256"`
	NativeCorpusSHA256 string                   `json:"native_corpus_sha256"`
	BudgetsApplied     bool                     `json:"budgets_applied"`
	Samples            []semanticSampleEvidence `json:"samples"`
}

type semanticSampleEvidence struct {
	Scenario          string                `json:"scenario"`
	Profile           string                `json:"profile"`
	Repetition        int                   `json:"repetition"`
	InitializedSHA256 string                `json:"initialized_sha256"`
	ExitStatus        int                   `json:"exit_status"`
	Measurements      *sampleMeasurements   `json:"measurements"`
	Operations        []semanticObservation `json:"operations"`
}

type sampleMeasurements struct {
	StartupNS  uint64           `json:"startup_ns"`
	DurationNS uint64           `json:"duration_ns"`
	ShutdownNS uint64           `json:"shutdown_ns"`
	Resources  *sampleResources `json:"resources"`
}

type sampleResources struct {
	IdleWorkingSetBytes *uint64 `json:"idle_working_set_bytes,omitempty"`
	PeakWorkingSetBytes *uint64 `json:"peak_working_set_bytes,omitempty"`
	UserCPUNS           *uint64 `json:"user_cpu_ns,omitempty"`
	SystemCPUNS         *uint64 `json:"system_cpu_ns,omitempty"`
}

// ProcessStartMeasurements separates the first start after build from later new processes.
type ProcessStartMeasurements struct {
	FirstProcessStart      StartMeasurement `json:"first_process_start"`
	SubsequentProcessStart StartMeasurement `json:"subsequent_process_start"`
}

// StartMeasurement aggregates real process startup samples through initialize.
type StartMeasurement struct {
	Repetitions    int             `json:"repetitions"`
	DurationNS     MetricSummary   `json:"duration_ns"`
	RequestBytes   MetricSummary   `json:"request_bytes"`
	ResponseBytes  MetricSummary   `json:"response_bytes"`
	ResultBytes    MetricSummary   `json:"result_bytes"`
	Resources      ResourceSummary `json:"resources"`
	ExitStatuses   map[string]int  `json:"exit_statuses"`
	StderrWarnings []string        `json:"stderr_warnings"`
	WarningCount   int             `json:"stderr_warning_count"`
}

// ResourceSummary aggregates supported process resource measurements.
type ResourceSummary struct {
	Status              string         `json:"status"`
	IdleWorkingSetBytes *MetricSummary `json:"idle_working_set_bytes,omitempty"`
	PeakWorkingSetBytes *MetricSummary `json:"peak_working_set_bytes,omitempty"`
	UserCPUNS           *MetricSummary `json:"user_cpu_ns,omitempty"`
	SystemCPUNS         *MetricSummary `json:"system_cpu_ns,omitempty"`
}

// ToolsListMeasurement records deterministic tools/list wire sizes for one profile.
type ToolsListMeasurement struct {
	Profile            string `json:"profile"`
	ToolCount          int    `json:"tool_count"`
	SchemaCount        int    `json:"schema_count"`
	RequestBytes       uint64 `json:"request_bytes"`
	ResponseBytes      uint64 `json:"response_bytes"`
	ResultBytes        uint64 `json:"result_bytes"`
	ApproxTokensBytes4 uint64 `json:"approx_tokens_bytes4"`
}

// WorkflowMeasurement aggregates one reference workflow over new server processes.
type WorkflowMeasurement struct {
	Name               string          `json:"name"`
	Repetitions        int             `json:"repetitions"`
	Calls              int             `json:"calls"`
	RequestBytes       MetricSummary   `json:"request_bytes"`
	ResponseBytes      MetricSummary   `json:"response_bytes"`
	ResultBytes        MetricSummary   `json:"result_bytes"`
	DurationNS         MetricSummary   `json:"duration_ns"`
	ReadBytes          MetricSummary   `json:"read_bytes"`
	WrittenBytes       MetricSummary   `json:"written_bytes"`
	ScannedBytes       MetricSummary   `json:"scanned_bytes"`
	Entries            MetricSummary   `json:"entries"`
	ApproxTokensBytes4 MetricSummary   `json:"approx_tokens_bytes4"`
	Resources          ResourceSummary `json:"resources"`
	ExitStatuses       map[string]int  `json:"exit_statuses"`
	StderrWarnings     []string        `json:"stderr_warnings"`
	WarningCount       int             `json:"stderr_warning_count"`
}

// BudgetEvaluation reports hard failures separately from soft review warnings.
type BudgetEvaluation struct {
	SchemaVersion string   `json:"schema_version"`
	HardFailures  int      `json:"hard_failures"`
	SoftWarnings  int      `json:"soft_warnings"`
	Messages      []string `json:"messages"`
}
