package benchmark

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

type auditExpectation struct {
	Operation string
	Variant   string
	Root      string
	Operand   string
	Backend   string
}

type referenceAuditEvent struct {
	Version      uint8             `json:"v"`
	ID           audit.EventID     `json:"id"`
	Parent       audit.EventID     `json:"parent,omitempty"`
	Request      audit.Reference   `json:"correlation"`
	Original     *audit.Reference  `json:"original,omitempty"`
	Phase        audit.Phase       `json:"phase"`
	Reason       audit.Reason      `json:"reason"`
	Operation    string            `json:"operation"`
	Variant      string            `json:"variant"`
	Profile      string            `json:"profile"`
	Caller       string            `json:"caller"`
	Effective    string            `json:"effective,omitempty"`
	Origin       string            `json:"origin"`
	Policy       string            `json:"policy"`
	Backend      string            `json:"backend,omitempty"`
	Risk         uint8             `json:"risk"`
	Requirements []string          `json:"requirements"`
	Operands     []audit.Operand   `json:"operands"`
	Counters     *audit.Counters   `json:"counters,omitempty"`
	Losses       *audit.LossCounts `json:"losses,omitempty"`
}

type scenarioAuditReader struct {
	store   string
	offsets map[string]int64
}

func newScenarioAuditReader(configPath string) (*scenarioAuditReader, error) {
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: configPath})
	if err != nil {
		return nil, fmt.Errorf("load benchmark audit binding: %w", err)
	}
	settings := cfg.Audit()
	if !settings.Enabled || settings.Path == "" {
		return nil, errors.New("benchmark requires the bound task-owned audit store")
	}
	return &scenarioAuditReader{store: settings.Path, offsets: map[string]int64{}}, nil
}

func (reader *scenarioAuditReader) next() ([]referenceAuditEvent, error) {
	var events []referenceAuditEvent
	err := filepath.WalkDir(reader.store, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if filepath.Ext(path) != ".jsonl" {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("benchmark audit segment is not a regular file")
		}
		return reader.readSegment(path, &events)
	})
	if errors.Is(err, os.ErrNotExist) && len(reader.offsets) == 0 {
		return nil, nil
	}
	return events, err
}

func (reader *scenarioAuditReader) readSegment(path string, events *[]referenceAuditEvent) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	offset := reader.offsets[path]
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() < offset {
		return errors.New("benchmark audit segment shrank")
	}
	if info.Size() == offset {
		return nil
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var event referenceAuditEvent
		line := scanner.Bytes()
		if err := strictjson.Validate(line, strictjson.Limits{Bytes: 64 * 1024}); err != nil {
			return err
		}
		if err := json.Unmarshal(line, &event); err != nil {
			return err
		}
		if event.Phase == "segment" {
			continue
		}
		*events = append(*events, event)
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	reader.offsets[path] = info.Size()
	return nil
}

func qualifyAudit(events []referenceAuditEvent, requests []boundRequest, observations []semanticObservation) error {
	if len(requests) != len(observations) {
		return errors.New("native audit cannot bind incomplete response observations")
	}
	for i, request := range requests {
		if request.audit.Operation == "" {
			continue
		}
		if len(events) < 3 {
			return errors.New("native audit lacks decision, execution and outcome")
		}
		observations[i].Value.Audit = events[:3:3]
		events = events[3:]
	}
	if len(events) != 0 {
		return errors.New("benchmark audit contains unexpected work or loss")
	}
	_, err := checkAuditEvidence(requests, observations)
	return err
}

func checkAuditEvidence(requests []boundRequest, observations []semanticObservation) (string, error) {
	var runtime, caller, policy string
	var sequence uint64
	for index, request := range requests {
		want, value := request.audit, observations[index].Value
		if want.Operation == "" {
			if len(value.Audit) != 0 {
				return "", errors.New("unexpected audit evidence for an unmeasured operation")
			}
			continue
		}
		if len(value.Audit) != 3 {
			return "", errors.New("missing or additional native audit lifecycle events")
		}
		decision, intent, outcome := value.Audit[0], value.Audit[1], value.Audit[2]
		if sequence == 0 {
			runtime, caller, policy = decision.Request.Runtime, decision.Caller, decision.Policy
		}
		if runtime == "" || caller == "" || policy == "" || decision.Parent != "" ||
			decision.Phase != audit.Decision || decision.Reason != audit.Allowed ||
			intent.Phase != audit.Intent || intent.Reason != audit.Allowed ||
			outcome.Phase != audit.Outcome || outcome.Reason != audit.Completed ||
			intent.Parent != decision.ID || outcome.Parent != intent.ID {
			return "", errors.New("native audit lifecycle differs from the reference")
		}
		for _, event := range value.Audit {
			sequence++
			if event.Version != 1 || event.ID != audit.EventID(runtime+":"+strconv.FormatUint(sequence, 10)) ||
				event.Request != (audit.Reference{Runtime: runtime, Request: uint64(index + 1)}) ||
				event.Original != nil || event.Losses != nil || event.Caller != caller || event.Policy != policy ||
				event.Origin != "inherited-stdio" || event.Profile != "read" || event.Risk != uint8(capability.RiskRead) ||
				!slices.Equal(event.Requirements, []string{string(capability.FilesRead)}) ||
				event.Operation != want.Operation || event.Variant != want.Variant {
				return "", errors.New("native audit request, event or authorization identity differs")
			}
		}
		root := audit.Operand{Kind: "filesystem", Role: "single", ID: want.Root}
		if decision.Effective != "" || decision.Backend != "" || decision.Counters != nil ||
			!slices.Equal(decision.Operands, []audit.Operand{root}) {
			return "", errors.New("native audit authorized a different root or recorded effects before execution")
		}
		operand := root
		operand.Relative = want.Operand
		for _, event := range []referenceAuditEvent{intent, outcome} {
			if event.Effective != caller || event.Backend != want.Backend || !slices.Equal(event.Operands, []audit.Operand{operand}) {
				return "", errors.New("native audit effective identity, operand or backend differs")
			}
		}
		if intent.Counters != nil || !checkAuditCounters(want, outcome.Counters, value) {
			return "", errors.New("native audit work differs from the qualified result")
		}
	}
	return runtime, nil
}

func checkAuditCounters(want auditExpectation, counters *audit.Counters, value semanticResult) bool {
	if counters == nil {
		return want.Operation != string(fsapp.ReadOperation) && value.Entries == 0
	}
	if counters.WrittenBytes != nil || counters.IO != nil || counters.Entries != value.Entries {
		return false
	}
	if want.Operation == string(fsapp.ReadOperation) {
		return counters.RequestedBytes == 10<<20 && counters.ReadBytes != nil && *counters.ReadBytes == value.PayloadBytes
	}
	return counters.RequestedBytes == 0 && counters.ReadBytes == nil
}

func referenceAudit(operation string, operand string) auditExpectation {
	return auditExpectation{
		Operation: operation, Variant: string(execution.DefaultVariant), Root: "work",
		Operand: operand, Backend: string(execution.CurrentProcess),
	}
}
