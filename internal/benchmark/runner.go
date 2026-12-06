package benchmark

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

// Options configures a benchmark run against a previously built server binary.
type Options struct {
	BinaryPath       string
	Commit           string
	WorkingTreeDirty bool
	Repetitions      int
	BudgetPath       string
	ContractDir      string
}

type processSample struct {
	startupNS   uint64
	durationNS  uint64
	shutdownNS  uint64
	counters    Counters
	records     []responseRecord
	resources   sampleResources
	exitStatus  int
	warnings    []string
	unsupported []string
	semantic    semanticSampleEvidence
}

type sampleResources struct {
	status              string
	idleWorkingSetBytes *uint64
	peakWorkingSetBytes *uint64
	userCPUNS           *uint64
	systemCPUNS         *uint64
}

// Run measures the real FlashGate server process and evaluates optional budgets.
func Run(ctx context.Context, options Options) (Result, error) {
	if options.Repetitions < 1 {
		return Result{}, fmt.Errorf("repetitions must be at least one")
	}
	if options.BinaryPath == "" {
		return Result{}, fmt.Errorf("binary path is required")
	}
	binaryPath, err := filepath.Abs(options.BinaryPath)
	if err != nil {
		return Result{}, fmt.Errorf("normalize benchmark binary path: %w", err)
	}
	binaryPath = filepath.Clean(binaryPath)
	if _, err := os.Stat(binaryPath); err != nil {
		return Result{}, fmt.Errorf("inspect benchmark binary: %w", err)
	}
	options.BinaryPath = binaryPath

	contract, err := loadV2Contract(options.ContractDir)
	if err != nil {
		return Result{}, err
	}
	fixtures, err := createCorpus(contract.files)
	if err != nil {
		return Result{}, err
	}
	defer func() {
		_ = fixtures.remove()
	}()
	configDir, err := makeConfigFixtureDir()
	if err != nil {
		return Result{}, fmt.Errorf("create benchmark configuration directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(configDir) }()
	readOnlyConfig := filepath.Join(configDir, "read-only.toml")
	writeConfig := filepath.Join(configDir, "write.toml")
	root, err := json.Marshal(fixtures.root)
	if err != nil {
		return Result{}, fmt.Errorf("encode benchmark root: %w", err)
	}
	for path, readOnly := range map[string]bool{readOnlyConfig: true, writeConfig: false} {
		if err := writeBenchmarkConfig(path, root, readOnly); err != nil {
			return Result{}, fmt.Errorf("write benchmark configuration: %w", err)
		}
	}
	auditReaders := make(map[string]*scenarioAuditReader, 2)
	for _, path := range []string{readOnlyConfig, writeConfig} {
		reader, err := newScenarioAuditReader(path)
		if err != nil {
			return Result{}, err
		}
		auditReaders[path] = reader
	}

	result := Result{
		SchemaVersion:          ResultSchemaV2,
		BenchmarkSuiteVersion:  BenchmarkSuiteV2,
		WorkflowCatalogVersion: WorkflowCatalogV2,
		CorpusVersion:          CorpusVersionV2,
		Project:                "flashgate-mcp",
		Commit:                 options.Commit,
		WorkingTreeDirty:       options.WorkingTreeDirty,
		GeneratedAtUTC:         time.Now().UTC(),
		GoVersion:              runtime.Version(),
		OS:                     runtime.GOOS,
		Architecture:           runtime.GOARCH,
		RuntimeMode:            "direct_stdio",
		Transport:              "stdio",
		ExecutionBackend:       "current_process",
		Profile:                "read_only",
		Parallelism:            1,
		Repetitions:            options.Repetitions,
		Warnings:               []string{},
		UnsupportedMetrics:     []string{},
		BudgetEvaluation: BudgetEvaluation{
			SchemaVersion: BudgetSchemaV2,
			Messages:      []string{},
		},
		SemanticEvidence: &SemanticEvidence{
			Version: SemanticEvidenceV2, ContractSHA256: contract.identity,
			BudgetsApplied: options.BudgetPath != "",
		},
	}

	allSamples := make([]processSample, 0, 3+options.Repetitions*11)
	execute := func(name string, profile string, configuration string, repetition int) (processSample, error) {
		scenario := contract.scenarios[scenarioKey{name, profile}]
		if len(scenario.bound) == 0 {
			return processSample{}, fmt.Errorf("unbound benchmark scenario %s/%s", name, profile)
		}
		sample, err := executeScenarioBound(ctx, options.BinaryPath, fixtures.root, configuration, scenario.steps, nil, scenario.bound)
		if err != nil {
			return processSample{}, err
		}
		events, err := auditReaders[configuration].next()
		if err != nil {
			return processSample{}, fmt.Errorf("read native audit after %s: %w", name, err)
		}
		if err := qualifyAudit(events, scenario.bound, sample.semantic.Operations); err != nil {
			return processSample{}, fmt.Errorf("qualify native audit for %s: %w", name, err)
		}
		sample.semantic.Scenario, sample.semantic.Profile, sample.semantic.Repetition = name, profile, repetition
		result.SemanticEvidence.Samples = append(result.SemanticEvidence.Samples, sample.semantic)
		return sample, nil
	}
	first, err := execute("first_process_start", "read_only", readOnlyConfig, 1)
	if err != nil {
		return Result{}, fmt.Errorf("first process start: %w", err)
	}
	allSamples = append(allSamples, first)
	result.StartMeasurements.FirstProcessStart = startMeasurement([]processSample{first})

	subsequent := make([]processSample, 0, options.Repetitions)
	for index := 0; index < options.Repetitions; index++ {
		sample, err := execute("subsequent_process_start", "read_only", readOnlyConfig, index+1)
		if err != nil {
			return Result{}, fmt.Errorf("subsequent process start %d: %w", index+1, err)
		}
		subsequent = append(subsequent, sample)
		allSamples = append(allSamples, sample)
	}
	result.StartMeasurements.SubsequentProcessStart = startMeasurement(subsequent)

	for _, profile := range []struct {
		name       string
		configPath string
	}{
		{name: "read_only", configPath: readOnlyConfig},
		{name: "default", configPath: writeConfig},
	} {
		sample, err := execute("tools_list", profile.name, profile.configPath, 1)
		if err != nil {
			return Result{}, fmt.Errorf("tools/list profile %s: %w", profile.name, err)
		}
		measurement, err := toolsListMeasurement(profile.name, sample)
		if err != nil {
			return Result{}, err
		}
		result.ToolsList = append(result.ToolsList, measurement)
		allSamples = append(allSamples, sample)
	}

	for _, workflow := range contract.workflows {
		samples := make([]processSample, 0, options.Repetitions)
		for index := 0; index < options.Repetitions; index++ {
			sample, err := execute(workflow.name, "read_only", readOnlyConfig, index+1)
			if err != nil {
				return Result{}, fmt.Errorf("workflow %s repetition %d: %w", workflow.name, index+1, err)
			}
			samples = append(samples, sample)
			allSamples = append(allSamples, sample)
		}
		result.Workflows = append(result.Workflows, workflowMeasurement(workflow.name, samples))
	}

	result.Resources = summarizeResources(allSamples)
	result.Warnings = collectWarnings(allSamples)
	result.UnsupportedMetrics = collectUnsupported(allSamples)
	result.SemanticEvidence.NativeCorpusSHA256, err = fixtures.verifyReadOnly(contract.files)
	if err != nil {
		return Result{}, fmt.Errorf("verify native read-only workload fixture: %w", err)
	}

	if options.BudgetPath != "" {
		if err := contract.evaluate(options.BudgetPath, &result); err != nil {
			return Result{}, err
		}
	}

	return result, nil
}

func writeBenchmarkConfig(path string, encodedRoot []byte, readOnly bool) error {
	document := fmt.Sprintf("[files]\ndefault_root_id = 'work'\n\n[files.work]\npath = %s\n", encodedRoot)
	if !readOnly {
		document += "allowed_capabilities = ['files.read', 'files.write']\n\n[profiles]\nbase_profile_id = 'write'\n"
	}
	return writeConfigFixture(path, []byte(document))
}

func applyBudgetEvaluation(path string, result *Result) error {
	evaluation, err := EvaluateBudgets(path, *result)
	if err != nil {
		return err
	}
	result.BudgetEvaluation = evaluation
	return nil
}

func executeScenarioBound(ctx context.Context, binaryPath, root, configPath string, requests []requestSpec, observe func(int) error, bound []boundRequest) (sample processSample, returnErr error) {
	if len(bound) != len(requests) || len(requests) == 0 {
		return processSample{}, errors.New("incomplete scenario binding")
	}
	scenarioContext, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	command := exec.CommandContext(scenarioContext, binaryPath, "--config", configPath)
	command.Env = benchmarkEnvironment()
	stdin, err := command.StdinPipe()
	if err != nil {
		return processSample{}, fmt.Errorf("open stdin: %w", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return processSample{}, fmt.Errorf("open stdout: %w", err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr

	startedAt := time.Now()
	if err := command.Start(); err != nil {
		return processSample{}, fmt.Errorf("start server: %w", err)
	}
	waited := false
	stdinClosed := false
	defer func() {
		if !stdinClosed {
			_ = stdin.Close()
		}
		if !waited {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
		_ = stdout.Close()
	}()

	reader := bufio.NewReader(stdout)
	metrics, metricsErr := newProcessMetricReader(command.Process.Pid)
	sample = processSample{exitStatus: -1}
	if metricsErr != nil {
		sample.warnings = append(sample.warnings, "process metrics unavailable on "+runtime.GOOS)
		sample.unsupported = append(sample.unsupported, unsupportedSnapshot().unsupported...)
	} else {
		defer func() {
			if closeErr := metrics.Close(); closeErr != nil {
				if returnErr != nil {
					returnErr = fmt.Errorf("%w (additionally, process metrics close failed on %s: %v)", returnErr, runtime.GOOS, closeErr)
				} else {
					sample.warnings = append(sample.warnings, "process metrics close failed on "+runtime.GOOS)
				}
			}
		}()
	}

	var idleSnapshot processSnapshot
	var qualificationTime time.Duration
	for index, spec := range requests {
		request, err := marshalRequest(index+1, spec)
		if err != nil {
			return sample, err
		}
		requestStarted := time.Now()
		if n, err := stdin.Write(request); err != nil {
			return sample, requestTransportError(scenarioContext, "send", index+1, spec, err)
		} else if n != len(request) {
			return sample, fmt.Errorf("send request %d: incomplete frame", index+1)
		}
		line, err := readResponseFrame(reader)
		if err != nil {
			return sample, requestTransportError(scenarioContext, "receive", index+1, spec, err)
		}
		arrival := time.Now()
		response, err := decodeResponse(line, index+1, spec.Method)
		if err != nil {
			return sample, err
		}
		if spec.Method == "initialize" {
			if err := validateInitializeResult(response.Result); err != nil {
				return sample, err
			}
		}
		record := responseRecord{
			method:        spec.Method,
			requestBytes:  uint64(len(request)),
			responseBytes: uint64(len(line)),
			resultBytes:   uint64(len(response.Result)),
			elapsedNS:     uint64(arrival.Sub(requestStarted).Nanoseconds()),
		}
		if spec.Method == "tools/list" {
			record.result = response.Result
		}
		sample.records = append(sample.records, record)
		sample.counters.RequestBytes += record.requestBytes
		sample.counters.ResponseBytes += record.responseBytes
		sample.counters.ResultBytes += record.resultBytes
		priorQualificationTime := qualificationTime
		checkStarted := time.Now()
		observed, err := bound[index].observe(index+1, request, line, response.Result)
		if err != nil {
			return sample, fmt.Errorf("benchmark request %d: %w", index+1, err)
		}
		if index != 0 {
			qualificationTime += time.Since(checkStarted)
		}
		sample.semantic.Operations = append(sample.semantic.Operations, observed)
		sample.counters.ReadBytes += observed.Value.PayloadBytes
		sample.counters.Entries += observed.Value.Entries
		if spec.Method == "tools/call" {
			sample.counters.Calls++
		}

		if index == 0 {
			sample.startupNS = uint64(time.Since(startedAt).Nanoseconds())
		}
		sample.durationNS = uint64(time.Since(startedAt).Nanoseconds())
		if index != 0 {
			// Remove work done by our result oracles before the observed last response.
			// The handshake remains measured because the initialized notification depends on it.
			if duration := arrival.Sub(startedAt) - priorQualificationTime; duration > 0 {
				sample.durationNS = uint64(duration.Nanoseconds())
			}
		}

		if spec.Method == "initialize" {
			notificationBytes, err := writeNotification(stdin, initializedNotificationSpec())
			if err != nil {
				return sample, err
			}
			sample.counters.RequestBytes += notificationBytes
			notification, err := marshalNotification(initializedNotificationSpec())
			if err != nil {
				return sample, err
			}
			sample.semantic.InitializedSHA256 = digestBytes(notification)
		}

		if index == 0 {
			if metrics != nil {
				idleSnapshot, err = metrics.Snapshot()
				if err != nil {
					sample.warnings = append(sample.warnings, "idle process metrics unavailable on "+runtime.GOOS)
					sample.unsupported = append(sample.unsupported, unsupportedSnapshot().unsupported...)
				} else {
					sample.unsupported = append(sample.unsupported, idleSnapshot.unsupported...)
				}
			}
		}
	}

	var finalSnapshot processSnapshot
	if metrics != nil {
		finalSnapshot, err = metrics.Snapshot()
		if err != nil {
			sample.warnings = append(sample.warnings, "final process metrics unavailable on "+runtime.GOOS)
			sample.unsupported = append(sample.unsupported, unsupportedSnapshot().unsupported...)
		} else {
			sample.unsupported = append(sample.unsupported, finalSnapshot.unsupported...)
		}
	}
	sample.resources = combineResourceSnapshots(idleSnapshot, finalSnapshot)
	if sample.resources.status == "" {
		sample.resources.status = "not_supported"
	}

	if observe != nil {
		if err := observe(command.Process.Pid); err != nil {
			return sample, fmt.Errorf("sample native counters: %w", err)
		}
	}
	shutdownStart := time.Now()
	if err := stdin.Close(); err != nil {
		return sample, fmt.Errorf("close initialized scenario input: %w", err)
	}
	stdinClosed = true
	if _, err := reader.ReadByte(); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("unexpected data after the final response")
		}
		return sample, fmt.Errorf("close qualified response stream: %w", errors.Join(err, scenarioContext.Err()))
	}
	exitStatus, waitErr := waitControlledExit(command)
	sample.shutdownNS = uint64(time.Since(shutdownStart).Nanoseconds())
	waited = true
	stdinClosed = true
	sample.exitStatus = exitStatus
	sample.semantic.ExitStatus = exitStatus
	sample.warnings = append(sample.warnings, sanitizeStderr(stderr.String(), root, binaryPath)...)
	if waitErr != nil {
		return sample, fmt.Errorf("controlled shutdown after %d responses: %w",
			len(sample.records), errors.Join(waitErr, scenarioContext.Err()))
	}
	return sample, nil
}

func readResponseFrame(reader *bufio.Reader) ([]byte, error) {
	var frame []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(frame)+len(part) > strictjson.DefaultMaxBytes+1 {
			return nil, errors.New("benchmark response exceeds the frame limit")
		}
		if frame == nil && err == nil {
			return part, nil
		}
		frame = append(frame, part...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return frame, err
		}
	}
}

func requestTransportError(ctx context.Context, action string, id int, spec requestSpec, err error) error {
	operation := spec.Method
	if params, ok := spec.Params.(toolCallParams); ok {
		operation += "/" + params.Name
	}
	return fmt.Errorf("%s request %d (%s): %w", action, id, operation, errors.Join(err, ctx.Err()))
}

func waitControlledExit(command *exec.Cmd) (int, error) {
	wait := make(chan error, 1)
	go func() { wait <- command.Wait() }()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case err := <-wait:
		exitStatus := command.ProcessState.ExitCode()
		if err != nil {
			return exitStatus, fmt.Errorf("server exit status %d: %w", exitStatus, err)
		}
		return exitStatus, nil
	case <-timer.C:
		_ = command.Process.Kill()
		waitErr := <-wait
		if waitErr != nil {
			return command.ProcessState.ExitCode(), fmt.Errorf("server controlled exit timed out: %w", waitErr)
		}
		return command.ProcessState.ExitCode(), fmt.Errorf("server controlled exit timed out")
	}
}

func benchmarkEnvironment() []string {
	environment := []string{}
	for _, key := range []string{"SYSTEMROOT", "WINDIR"} {
		if value, ok := os.LookupEnv(key); ok {
			environment = append(environment, key+"="+value)
		}
	}
	return environment
}

func combineResourceSnapshots(idle processSnapshot, final processSnapshot) sampleResources {
	status := final.status
	if status == "" {
		status = idle.status
	}
	return sampleResources{
		status:              status,
		idleWorkingSetBytes: idle.workingSetBytes,
		peakWorkingSetBytes: final.peakWorkingSetBytes,
		userCPUNS:           final.userCPUNS,
		systemCPUNS:         final.systemCPUNS,
	}
}

func startMeasurement(samples []processSample) StartMeasurement {
	measurement := StartMeasurement{
		Repetitions:    len(samples),
		DurationNS:     summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.startupNS })),
		RequestBytes:   summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.RequestBytes })),
		ResponseBytes:  summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.ResponseBytes })),
		ResultBytes:    summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.ResultBytes })),
		Resources:      summarizeResources(samples),
		ExitStatuses:   exitStatuses(samples),
		StderrWarnings: collectWarnings(samples),
	}
	measurement.WarningCount = len(measurement.StderrWarnings)
	return measurement
}

func toolsListMeasurement(profile string, sample processSample) (ToolsListMeasurement, error) {
	for _, record := range sample.records {
		if record.method != "tools/list" {
			continue
		}
		toolCount, schemaCount, err := decodeToolsList(record.result)
		if err != nil {
			return ToolsListMeasurement{}, err
		}
		return ToolsListMeasurement{
			Profile:            profile,
			ToolCount:          toolCount,
			SchemaCount:        schemaCount,
			RequestBytes:       record.requestBytes,
			ResponseBytes:      record.responseBytes,
			ResultBytes:        record.resultBytes,
			ApproxTokensBytes4: approxTokensBytes4(record.responseBytes),
		}, nil
	}
	return ToolsListMeasurement{}, fmt.Errorf("tools/list response record missing")
}

func workflowMeasurement(name string, samples []processSample) WorkflowMeasurement {
	measurement := WorkflowMeasurement{
		Name:               name,
		Repetitions:        len(samples),
		RequestBytes:       summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.RequestBytes })),
		ResponseBytes:      summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.ResponseBytes })),
		ResultBytes:        summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.ResultBytes })),
		DurationNS:         summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.durationNS })),
		ReadBytes:          summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.ReadBytes })),
		WrittenBytes:       summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.WrittenBytes })),
		ScannedBytes:       summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.ScannedBytes })),
		Entries:            summarize(sampleValues(samples, func(sample processSample) uint64 { return sample.counters.Entries })),
		ApproxTokensBytes4: summarize(sampleValues(samples, func(sample processSample) uint64 { return approxTokensBytes4(sample.counters.ResponseBytes) })),
		Resources:          summarizeResources(samples),
		ExitStatuses:       exitStatuses(samples),
		StderrWarnings:     collectWarnings(samples),
	}
	if len(samples) > 0 {
		measurement.Calls = samples[0].counters.Calls
	}
	measurement.WarningCount = len(measurement.StderrWarnings)
	return measurement
}

func sampleValues(samples []processSample, selectValue func(processSample) uint64) []uint64 {
	values := make([]uint64, 0, len(samples))
	for _, sample := range samples {
		values = append(values, selectValue(sample))
	}
	return values
}

func summarizeResources(samples []processSample) ResourceSummary {
	idle := optionalSampleValues(samples, func(sample processSample) *uint64 { return sample.resources.idleWorkingSetBytes })
	peak := optionalSampleValues(samples, func(sample processSample) *uint64 { return sample.resources.peakWorkingSetBytes })
	userCPU := optionalSampleValues(samples, func(sample processSample) *uint64 { return sample.resources.userCPUNS })
	systemCPU := optionalSampleValues(samples, func(sample processSample) *uint64 { return sample.resources.systemCPUNS })
	result := ResourceSummary{Status: "not_supported"}
	if len(idle)+len(peak)+len(userCPU)+len(systemCPU) > 0 {
		result.Status = "supported"
	}
	if len(idle) > 0 {
		value := summarize(idle)
		result.IdleWorkingSetBytes = &value
	}
	if len(peak) > 0 {
		value := summarize(peak)
		result.PeakWorkingSetBytes = &value
	}
	if len(userCPU) > 0 {
		value := summarize(userCPU)
		result.UserCPUNS = &value
	}
	if len(systemCPU) > 0 {
		value := summarize(systemCPU)
		result.SystemCPUNS = &value
	}
	return result
}

func optionalSampleValues(samples []processSample, selectValue func(processSample) *uint64) []uint64 {
	values := make([]uint64, 0, len(samples))
	for _, sample := range samples {
		if value := selectValue(sample); value != nil {
			values = append(values, *value)
		}
	}
	return values
}

func exitStatuses(samples []processSample) map[string]int {
	result := make(map[string]int)
	for _, sample := range samples {
		result[strconv.Itoa(sample.exitStatus)]++
	}
	return result
}

func collectWarnings(samples []processSample) []string {
	warnings := []string{}
	for _, sample := range samples {
		warnings = append(warnings, sample.warnings...)
	}
	return uniqueSorted(warnings)
}

func collectUnsupported(samples []processSample) []string {
	values := []string{}
	for _, sample := range samples {
		values = append(values, sample.unsupported...)
	}
	return uniqueSorted(values)
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sanitizeStderr(stderr string, root string, binaryPath string) []string {
	if strings.TrimSpace(stderr) == "" {
		return nil
	}
	replacements := validRedactionPaths(root, hostPathDir(binaryPath), os.TempDir())
	result := []string{}
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, path := range replacements {
			line = path.pattern.ReplaceAllString(line, "[REDACTED_PATH]")
		}
		result = append(result, line)
	}
	return uniqueSorted(result)
}

type redactionPath struct {
	pattern *regexp.Regexp
}

func validRedactionPaths(paths ...string) []redactionPath {
	result := make([]redactionPath, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		cleaned := strings.TrimSpace(path)
		if !isNontrivialAbsolutePath(cleaned) {
			continue
		}
		cleaned = strings.TrimRight(cleaned, `/\`)
		key := strings.ToLower(strings.ReplaceAll(cleaned, `\`, "/"))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		var expression strings.Builder
		if isWindowsAbsolutePath(cleaned) {
			expression.WriteString("(?i)")
		}
		for _, character := range cleaned {
			if character == '/' || character == '\\' {
				expression.WriteString(`[/\\]`)
			} else {
				expression.WriteString(regexp.QuoteMeta(string(character)))
			}
		}
		result = append(result, redactionPath{pattern: regexp.MustCompile(expression.String())})
	}
	return result
}

func isNontrivialAbsolutePath(path string) bool {
	if len(path) < 4 || path == "." {
		return false
	}
	if isWindowsAbsolutePath(path) {
		trimmed := strings.TrimRight(path, `/\`)
		return len(trimmed) > 2
	}
	if strings.HasPrefix(path, "/") {
		return strings.Trim(path, "/") != ""
	}
	return false
}

func isWindowsAbsolutePath(path string) bool {
	if len(path) >= 3 && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) && path[1] == ':' && (path[2] == '\\' || path[2] == '/') {
		return true
	}
	return strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, `//`)
}

func hostPathDir(path string) string {
	if isWindowsAbsolutePath(path) {
		normalized := strings.ReplaceAll(path, `\`, "/")
		index := strings.LastIndexByte(normalized, '/')
		if index <= 2 {
			return normalized[:index+1]
		}
		return normalized[:index]
	}
	return filepath.Dir(path)
}
