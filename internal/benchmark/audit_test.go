//go:build windows || linux

package benchmark

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

type auditScenario struct {
	name     string
	settings string
	required bool
}

const auditRequiredSettings = "failure_policy = 'audit_required'\nrequired_operations = ['filesystem.write']"

var auditScenarios = []auditScenario{
	{name: "disabled", settings: "enabled = false"},
	{name: "default", settings: "enabled = true\nfailure_policy = 'operation_first'"},
	{name: "single-record", settings: "max_batch_events = 1\nflush_interval = '10 ms'"},
	{name: "batch-32", settings: "max_batch_events = 32\nflush_interval = '25 ms'"},
	{name: "required", settings: auditRequiredSettings, required: true},
	{name: "required-5s", settings: auditRequiredSettings + "\nrequired_intent_timeout = '5 s'", required: true},
	{name: "pressure", settings: "max_queue_events = 4\nmax_queue_size = '16 KiB'\nmax_batch_events = 4\nmax_batch_size = '16 KiB'"},
	{name: "rotation", settings: "max_segment_size = '16 KiB'\nmax_store_size = '64 KiB'"},
}

// BenchmarkAuditSTDIO reuses the real subprocess, protocol, timing and
// resource collectors. Run it only in the documented measurement window.
func BenchmarkAuditSTDIO(b *testing.B) {
	binary := auditBinary(b, "FLASHGATE_AUDIT_BENCH_BINARY")
	reference := auditBinary(b, "FLASHGATE_AUDIT_REFERENCE_BINARY")
	for _, workers := range []int{1, 10} {
		b.Run(fmt.Sprintf("reference/processes-%d", workers), func(b *testing.B) {
			measureAudit(b, reference, auditScenario{name: "reference"}, workers)
		})
		for _, scenario := range auditScenarios {
			b.Run(fmt.Sprintf("%s/processes-%d", scenario.name, workers), func(b *testing.B) {
				measureAudit(b, binary, scenario, workers)
			})
		}
	}
}

func auditBinary(t testing.TB, key string) string {
	t.Helper()
	binary := os.Getenv(key)
	if binary == "" {
		t.Skipf("bind an absolute server binary with %s", key)
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("server binary path must be absolute")
	}
	return binary
}

func auditWorkloadFixture(t testing.TB, settings string) (config, data string) {
	t.Helper()
	dir := t.TempDir()
	config = filepath.Join(dir, "flashgate_config.toml")
	data = filepath.Join(dir, "data")
	denied := filepath.Join(dir, "denied")
	for _, path := range []string{data, denied} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(data, "read.txt"), []byte(strings.Repeat("data", 256)), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	deniedRoot, err := json.Marshal(denied)
	if err != nil {
		t.Fatal(err)
	}
	doc := fmt.Sprintf("[files]\ndefault_root_id = 'work'\nwork.path = %[1]s\nwork.allowed_capabilities = ['files.read','files.write']\n"+
		"denied.path = %[2]s\ndenied.allowed_capabilities = ['files.write']\n[profiles]\nbase_profile_id = 'write'\n", root, deniedRoot)
	if settings != "" {
		doc += "[audit]\n" + settings + "\n"
	}
	if err := writeConfigFixture(config, []byte(doc)); err != nil {
		t.Fatal(err)
	}
	return config, data
}

const auditWriteBody = "bench"

func auditRequests(worker, repetitions int, allowRefusal bool) []requestSpec {
	requests := []requestSpec{initializeSpec()}
	for n := range repetitions {
		read := referenceReadCall("read.txt")
		denied := toolCallSpec("read_file", map[string]any{"root_id": "denied", "path": "read.txt"})
		denied.reference = auditAccessDeniedReference("denied")
		leaf := fmt.Sprintf("write-%d-%d.txt", worker, n)
		write := toolCallSpec("write_file", map[string]any{
			"root_id": "work", "path": leaf, "content": auditWriteBody, "overwrite": true,
		})
		write.reference = func(map[string]string) (resultReference, error) {
			return encodeReference(struct {
				Path    string `json:"path"`
				Size    int    `json:"size"`
				Written bool   `json:"written"`
			}{Path: leaf, Size: len(auditWriteBody), Written: true}, nil, "written")
		}
		if allowRefusal {
			write.alternate = auditAccessDeniedReference("refused")
		}
		requests = append(requests, read, denied, write)
	}
	return requests
}

func auditAccessDeniedReference(outcome string) func(map[string]string) (resultReference, error) {
	return func(map[string]string) (resultReference, error) {
		// Specify the benchmark oracle separately from the server's error mapping.
		body := protocol.CallToolResult{
			IsError: true,
			Content: []protocol.ContentBlock{protocol.NewTextContent(`{"category":"access_denied","message":"filesystem error: access denied"}`)},
		}
		encoded, err := json.Marshal(body)
		return resultReference{body: encoded, outcome: outcome}, err
	}
}

func executeAuditWorkload(ctx context.Context, binary, data, config string, scenario auditScenario, worker, repetitions int, observe func(int) error) (processSample, error) {
	requests := auditRequests(worker, repetitions, scenario.required)
	bound, err := bindScenario("", "default", map[string]string{"read.txt": strings.Repeat("data", 256)}, requests)
	if err != nil {
		return processSample{}, err
	}
	return executeScenarioBound(ctx, binary, data, config, requests, observe, bound)
}

func verifyAuditFile(path, content string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("audit workload target is not a regular file: %s", filepath.Base(path))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(data) != content {
		return fmt.Errorf("incorrect bytes in audit workload target: %s", filepath.Base(path))
	}
	return nil
}

func verifyAuditSample(data string, sample processSample) error {
	for _, operation := range sample.semantic.Operations {
		switch operation.Value.Outcome {
		case "written":
			if err := verifyAuditFile(filepath.Join(data, operation.Identity.Operand), auditWriteBody); err != nil {
				return err
			}
		case "refused":
			if _, err := os.Lstat(filepath.Join(data, operation.Identity.Operand)); !os.IsNotExist(err) {
				return fmt.Errorf("refused write did not leave an absent target: %v", err)
			}
		}
	}
	if err := verifyAuditFile(filepath.Join(data, "read.txt"), strings.Repeat("data", 256)); err != nil {
		return err
	}
	denied, err := os.ReadDir(filepath.Join(filepath.Dir(data), "denied"))
	if err != nil || len(denied) != 0 {
		return fmt.Errorf("denied root changed or cannot be read: %v", err)
	}
	return nil
}

// Exercise the workload configuration and native counters during functional
// validation without collecting or reporting timing values.
func TestAuditSTDIOFixture(t *testing.T) {
	scenarios := append([]auditScenario{{name: "reference"}}, auditScenarios...)
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			key := "FLASHGATE_AUDIT_FIXTURE_BINARY"
			if scenario.name == "reference" {
				key = "FLASHGATE_AUDIT_REFERENCE_BINARY"
			}
			binary := auditBinary(t, key)
			config, data := auditWorkloadFixture(t, scenario.settings)
			sample, err := executeAuditWorkload(t.Context(), binary, data, config, scenario, 0, 1, func(pid int) error {
				_, err := auditProcessIO(pid)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if sample.counters.Calls != 3 || sample.counters.ReadBytes != 1024 {
				t.Fatalf("unexpected fixture counters: %+v", sample.counters)
			}
			if err := verifyAuditSample(data, sample); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAuditWorkloadSemanticQualification(t *testing.T) {
	requests := auditRequests(0, 1, true)
	bound, err := bindScenario("", "default", map[string]string{"read.txt": strings.Repeat("data", 256)}, requests)
	if err != nil {
		t.Fatal(err)
	}
	sample := processSample{}
	for i, operation := range bound {
		position := i + 1
		request, err := marshalRequest(position, requests[i])
		if err != nil {
			t.Fatal(err)
		}
		observe := func(binding boundRequest, result []byte) (semanticObservation, error) {
			frame := fmt.Appendf(nil, "{\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":%s}\n", position, result)
			return binding.observe(position, request, frame, result)
		}
		expected := operation.wire.Frames[0].Expected
		value, err := observe(operation, expected)
		if err != nil {
			t.Fatal(err)
		}
		sample.semantic.Operations = append(sample.semantic.Operations, value)
		switch i {
		case 1:
			if _, err := observe(operation, []byte(strings.Replace(string(expected), "data", "fake", 1))); err == nil {
				t.Fatal("accepted an equal-length but incorrect read")
			}
		case 2:
			if _, err := observe(operation, []byte(strings.ReplaceAll(string(expected), "access_denied", "invalid_path"))); err == nil {
				t.Fatal("accepted an unrelated denial")
			}
		case 3:
			if _, err := observe(operation, []byte(strings.ReplaceAll(string(expected), "write-0-0.txt", "write-9-9.txt"))); err == nil {
				t.Fatal("accepted the wrong write target")
			}
			refusal := operation.alternate.wire.Frames[0].Expected
			refused, err := observe(operation, refusal)
			if err != nil || refused.Value.Outcome != "refused" {
				t.Fatalf("required write refusal did not qualify: %v", err)
			}
			operation.alternate = nil
			if _, err := observe(operation, refusal); err == nil {
				t.Fatal("accepted refusal for an ordinary write")
			}
			_, data := auditWorkloadFixture(t, "")
			target := filepath.Join(data, value.Identity.Operand)
			if err := os.WriteFile(target, []byte("wrong"), 0o600); err != nil {
				t.Fatal(err)
			}
			if verifyAuditSample(data, sample) == nil {
				t.Fatal("accepted incorrect native write bytes of equal length")
			}
			if err := os.WriteFile(target, []byte(auditWriteBody), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := verifyAuditSample(data, sample); err != nil {
				t.Fatal(err)
			}
			sample.semantic.Operations[3] = refused
			if verifyAuditSample(data, sample) == nil {
				t.Fatal("accepted a refused write that left a target")
			}
		}
	}
}

func measureAudit(b *testing.B, binary string, scenario auditScenario, workers int) {
	config, data := auditWorkloadFixture(b, scenario.settings)
	var allowed, denied, writes, refusals, startup, shutdown, peak, cpu, readIO, writeIO []uint64
	var totalRequests int
	var elapsed time.Duration
	iteration := 0
	for b.Loop() {
		started := time.Now()
		samples := make([]processSample, workers)
		counters := make([][2]uint64, workers)
		failures := make([]error, workers)
		var group sync.WaitGroup
		for index := range workers {
			group.Go(func() {
				samples[index], failures[index] = executeAuditWorkload(b.Context(), binary, data, config, scenario, iteration*workers+index, 8, func(pid int) error {
					var err error
					counters[index], err = auditProcessIO(pid)
					return err
				})
			})
		}
		group.Wait()
		elapsed += time.Since(started)
		for i, sample := range samples {
			if failures[i] != nil {
				b.Fatal(failures[i])
			}
			if err := verifyAuditSample(data, sample); err != nil {
				b.Fatal(err)
			}
		}
		for i, sample := range samples {
			startup = append(startup, sample.startupNS)
			shutdown = append(shutdown, sample.shutdownNS)
			readIO = append(readIO, counters[i][0])
			writeIO = append(writeIO, counters[i][1])
			totalRequests += int(sample.counters.Calls)
			if sample.resources.peakWorkingSetBytes != nil {
				peak = append(peak, *sample.resources.peakWorkingSetBytes)
			}
			if sample.resources.userCPUNS != nil && sample.resources.systemCPUNS != nil {
				cpu = append(cpu, *sample.resources.userCPUNS+*sample.resources.systemCPUNS)
			}
			for j, record := range sample.records[1:] {
				switch sample.semantic.Operations[j+1].Value.Outcome {
				case "complete":
					allowed = append(allowed, record.elapsedNS)
				case "denied":
					denied = append(denied, record.elapsedNS)
				case "refused":
					refusals = append(refusals, record.elapsedNS)
				case "written":
					writes = append(writes, record.elapsedNS)
				}
			}
		}
		iteration++
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) != len(writes)+1 {
		b.Fatalf("audit workload left unexpected native effects: %v", err)
	}
	for _, metric := range []struct {
		name   string
		values []uint64
	}{
		{"allowed_read_ns", allowed}, {"denied_read_ns", denied}, {"write_ns", writes}, {"refused_write_ns", refusals},
		{"startup_ns", startup}, {"shutdown_ns", shutdown},
		{"peak_rss_B", peak}, {"cpu_ns", cpu},
		{auditReadIOName, readIO}, {auditWriteIOName, writeIO},
	} {
		if data := summarize(metric.values); data.Samples != 0 {
			b.ReportMetric(float64(data.P50), metric.name+"_p50")
			b.ReportMetric(float64(data.P95), metric.name+"_p95")
		}
	}
	b.ReportMetric(float64(totalRequests)/elapsed.Seconds(), "requests/s")
	b.ReportMetric(float64(len(refusals)), "refused_writes")
	b.ReportMetric(float64(len(writes)), "completed_writes")
	var retained int64
	var retainedEvents uint64
	var retainedLosses [5]uint64
	store := filepath.Join(filepath.Dir(config), "audit")
	if err := filepath.WalkDir(store, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		retained += info.Size()
		if filepath.Ext(path) == ".jsonl" {
			events, losses, err := auditSegmentMetrics(path)
			if err != nil {
				return err
			}
			retainedEvents += events
			for cause, count := range losses {
				retainedLosses[cause] += count
			}
		}
		return nil
	}); err != nil && !os.IsNotExist(err) {
		b.Fatal(err)
	}
	b.ReportMetric(float64(retained), "retained_B")
	b.ReportMetric(float64(retainedEvents), "retained_events")
	for cause, name := range [...]string{"pressure", "projection", "write_failure", "shutdown", "intent_timeout"} {
		b.ReportMetric(float64(retainedLosses[cause]), "retained_loss_"+name)
	}
}

func auditSegmentMetrics(path string) (events uint64, losses [5]uint64, err error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, losses, err
	}
	defer file.Close()
	lines := bufio.NewScanner(file)
	lines.Buffer(make([]byte, 1024), 128<<10)
	for lines.Scan() {
		var record struct {
			Phase  string      `json:"phase"`
			Losses [][5]uint64 `json:"losses"`
		}
		if err := json.Unmarshal(lines.Bytes(), &record); err != nil {
			return 0, losses, fmt.Errorf("decode retained audit record: %w", err)
		}
		if record.Phase == "segment" {
			continue
		}
		events++
		for _, priority := range record.Losses {
			for cause, count := range priority {
				losses[cause] += count
			}
		}
	}
	return events, losses, lines.Err()
}
