package main

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/benchmark"
)

const benchmarkFoundationAnchor = "#bl-323-benchmark-coverage"

var benchmarkDisposition = regexp.MustCompile(`\*\*BL-323 ([A-Z_]+)\.\*\*`)
var benchmarkLabels = regexp.MustCompile(`(?:^|[ \t]+)(Scenario|Evidence|Budget|Positive|Negative|Gate|Workloads|Targets|Proof|Reason):[ \t]*`)
var benchmarkWorkload = regexp.MustCompile(`^[a-zA-Z0-9._/-]+:[a-zA-Z0-9._/-]+$`)

type benchmarkAcceptanceEvidence struct {
	scenarios []benchmark.ReferenceScenario
	wireCases []benchmark.WireIdentity
	root      string
	inventory map[string]bool
	admitted  *[]benchmarkOwnerAdmission
}

type benchmarkProof struct {
	workloads, targets []string
	binding            string
}

func checkBenchmarkAcceptance(backlog, implementation, traceability, adapterPlan string, evidence benchmarkAcceptanceEvidence) []finding {
	var findings []finding
	add := func(path string, line int, detail string) {
		findings = append(findings, finding{Path: path, Line: line, Rule: "BENCHMARK_ACCEPTANCE", Detail: detail})
	}
	if strings.Count(strings.ReplaceAll(implementation, "\r\n", "\n"), "### BL-323 benchmark coverage\n") != 1 {
		add(workflowImplementation, 0, "Expected one implementation contract heading for the BL-323 foundation.")
	}
	if strings.Count(traceability, "implementation-contract.md"+benchmarkFoundationAnchor) != 1 {
		add(workflowTraceability, 0, "Expected one BL-323 foundation link from architecture traceability.")
	}
	foundations := 0
	notes := make(map[string]string)
	activated, _ := benchmarkActivations(adapterPlan)
	for index, line := range policyLines(backlog) {
		fields := strings.SplitN(line, "|", 5)
		if !strings.HasPrefix(line, "|") || len(fields) != 5 {
			continue
		}
		id := strings.TrimSpace(fields[1])
		if !adapterOwnerID.MatchString(id) {
			continue
		}
		status := strings.Trim(strings.TrimSpace(fields[2]), "*")
		body := fields[4]
		matches := benchmarkDisposition.FindStringSubmatch(body)
		markerCount := strings.Count(body, "**BL-323 ")
		if id == "BL-323" {
			foundations++
			if markerCount != 1 || len(matches) == 0 || matches[1] != "FOUNDATION" ||
				!strings.Contains(body, "implementation-contract.md"+benchmarkFoundationAnchor) {
				add("BACKLOG.md", index+1, "The BL-323 owner must bind its sole foundation disposition to the implementation contract.")
			}
			continue
		}
		if status == "Completed" && markerCount == 0 && historicalBenchmarkAcceptance(line) {
			continue
		}
		if markerCount != 1 || len(matches) == 0 {
			add("BACKLOG.md", index+1, "Expected exactly one BL-323 disposition for "+id+".")
			continue
		}
		_, detail, _ := strings.Cut(body, matches[0])
		detail, _, _ = strings.Cut(detail, " **")
		detail = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(detail), "|"))
		if prior, exists := notes[detail]; exists {
			add("BACKLOG.md", index+1, "BL-323 disposition duplicates "+prior+" for "+id+".")
		}
		notes[detail] = id
		switch matches[1] {
		case "DIRECT_CONSUMER", "INDIRECT_CONSUMER", "VALIDATION_CONSUMER":
			proof, valid := benchmarkConsumerProof(detail)
			if !valid {
				add("BACKLOG.md", index+1, "Expected one concrete scenario, evidence, budget, positive case, negative case and executable gate for "+id+".")
				continue
			}
			if proof.binding == "" {
				if status == "Completed" || activated[id] {
					add("BACKLOG.md", index+1, "A completed or activated benchmark consumer needs executable fixture, budget and gate proof for "+id+".")
				}
			} else if err := evidence.prove(id, matches[1], proof); err != nil {
				add("BACKLOG.md", index+1, "Benchmark proof for "+id+": "+err.Error()+".")
			}
		case "NOT_APPLICABLE":
			reason, ok := strings.CutPrefix(detail, "Reason: ")
			if !ok || len(strings.Fields(reason)) < 8 || len(benchmarkLabels.FindAllStringIndex(detail, -1)) != 1 || activated[id] {
				add("BACKLOG.md", index+1, "Expected a specific benchmark inapplicability reason for "+id+".")
			}
		default:
			add("BACKLOG.md", index+1, "Unknown BL-323 disposition for "+id+".")
		}
	}
	if foundations != 1 {
		add("BACKLOG.md", 0, "Expected exactly one BL-323 foundation row.")
	}
	return findings
}

func benchmarkConsumerProof(detail string) (benchmarkProof, bool) {
	var proof benchmarkProof
	labels := benchmarkLabels.FindAllStringSubmatchIndex(detail, -1)
	expected := []string{"Scenario", "Evidence", "Budget", "Positive", "Negative", "Gate", "Workloads", "Targets", "Proof"}
	if (len(labels) != 6 && len(labels) != 8 && len(labels) != 9) || labels[0][0] != 0 {
		return proof, false
	}
	for i, match := range labels {
		if detail[match[2]:match[3]] != expected[i] {
			return proof, false
		}
		end := len(detail)
		if i+1 < len(labels) {
			end = labels[i+1][0]
		}
		value := strings.TrimSpace(detail[match[1]:end])
		fields := strings.Fields(strings.TrimSuffix(value, "."))
		switch expected[i] {
		case "Workloads":
			if !validBenchmarkWorkloads(fields) {
				return proof, false
			}
			proof.workloads = fields
		case "Targets":
			for _, target := range fields {
				if (target != "windows" && target != "linux") || slices.Contains(proof.targets, target) {
					return proof, false
				}
				proof.targets = append(proof.targets, target)
			}
			if len(fields) == 0 {
				return proof, false
			}
		case "Proof":
			proof.binding = strings.Join(fields, " ")
			if len(fields) < 3 {
				return proof, false
			}
		default:
			if len(fields) < 3 || (expected[i] == "Gate" && strings.HasPrefix(strings.ToLower(value), "no ")) {
				return proof, false
			}
		}
	}
	return proof, true
}

func validBenchmarkWorkloads(workloads []string) bool {
	seen := make(map[string]bool, len(workloads))
	for _, workload := range workloads {
		if !benchmarkWorkload.MatchString(workload) || seen[workload] {
			return false
		}
		seen[workload] = true
	}
	return len(workloads) > 0
}

// The adapter gate validates the public inventory's structure and owner IDs.
// An implemented surface also needs benchmark proof before its owner closes.
func benchmarkActivations(plan string) (map[string]bool, map[string]map[string]bool) {
	owners := make(map[string]bool)
	routes := make(map[string]map[string]bool)
	_, marked, ok := strings.Cut(plan, adapterInventoryStart)
	if !ok {
		return owners, routes
	}
	marked, _, _ = strings.Cut(marked, adapterInventoryEnd)
	for _, line := range strings.Split(marked, "\n") {
		fields := strings.Split(strings.TrimSpace(line), "|")
		if len(fields) != 8 {
			continue
		}
		state, transports, valid := adapterActivationState(fields[4])
		if !valid {
			continue
		}
		owner, activation, staged := strings.Cut(strings.TrimSpace(fields[3]), " / activation ")
		if staged {
			owner = activation
		}
		if state == "IMPLEMENTED" {
			owners[owner] = true
		}
		for _, transport := range transports {
			if routes[transport.owner] == nil {
				routes[transport.owner] = make(map[string]bool)
			}
			implemented := transport.state == "IMPLEMENTED"
			for _, raw := range strings.Split(strings.TrimSpace(fields[2]), ", ") {
				if name := publicToolName.FindStringSubmatch(raw); name != nil {
					routes[transport.owner][transport.transport+"/"+name[1]] = implemented
				}
			}
			owners[transport.owner] = owners[transport.owner] || implemented
		}
	}
	return owners, routes
}

func (evidence benchmarkAcceptanceEvidence) prove(id, disposition string, proof benchmarkProof) error {
	fields := strings.Fields(proof.binding)
	var bench, budget string
	switch fields[0] {
	case "V2":
		if len(fields) != 3 || !slices.ContainsFunc(evidence.scenarios, func(scenario benchmark.ReferenceScenario) bool {
			if scenario.Name+"/"+scenario.Profile != fields[1] {
				return false
			}
			for _, need := range proof.workloads {
				if !slices.ContainsFunc(scenario.Requests, func(request benchmark.ReferenceRequest) bool {
					operation := request.Operation
					if operation == "" {
						operation = request.Identity.Method
					}
					return operation+":"+request.Wire.Fixture == need
				}) {
					return false
				}
			}
			return true
		}) {
			return errBenchmarkWorkload
		}
	case "Wire":
		if len(fields) != 4 || len(proof.workloads) != 1 || disposition == "DIRECT_CONSUMER" ||
			!slices.ContainsFunc(evidence.wireCases, func(wire benchmark.WireIdentity) bool {
				operation := wire.Tool
				if operation == "" {
					operation = wire.Route
				}
				return (wire.Source == benchmark.WireProduction || wire.Source == benchmark.WireCandidate) &&
					wire.BudgetPath() == fields[1] && wire.BudgetCase() == fields[2] &&
					operation+":"+wire.Fixture == proof.workloads[0]
			}) {
			return errBenchmarkWorkload
		}
	case "Go":
		if len(fields) != 4 {
			return errBenchmarkWorkload
		}
		_, budgetSymbol, _ := strings.Cut(fields[2], "#")
		if !strings.Contains(budgetSymbol, "Budget") || fields[2] == fields[3] {
			return errBenchmarkWorkload
		}
		bench, budget = fields[1], fields[2]
	default:
		return errBenchmarkWorkload
	}
	gate, err := evidence.ownerTest(fields[len(fields)-1], "Test", id)
	if err != nil {
		return err
	}
	if !slices.Contains(proof.targets, runtime.GOOS) {
		return nil
	}
	executions, err := evidence.runOwnerProof(id, proof.workloads, gate, bench, budget)
	if err == nil && evidence.admitted != nil {
		*evidence.admitted = append(*evidence.admitted, benchmarkOwnerAdmission{
			Owner: id, Target: runtime.GOOS, Workloads: proof.workloads, Proof: proof.binding, Executions: executions,
		})
	}
	return err
}

func historicalBenchmarkAcceptance(line string) bool {
	digest := sha256.Sum256([]byte(strings.TrimRight(line, "\r")))
	return strings.Contains(benchmarkHistoricalRows, "\n"+hex.EncodeToString(digest[:])+"\n")
}
