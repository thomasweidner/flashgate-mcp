package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/catalogbudget"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/discovery"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/entry"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/initialize"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/operation"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

//go:embed testdata/mcp/*-read.json testdata/mcp/*-write.json
var profileWireFixtures embed.FS

//go:embed testdata/instruction-clauses.json
var instructionClauseFixture []byte

//go:embed testdata/wire-budgets.json
var wireBudgetManifest string

// The existing wire gate measures read_file against a 64 KiB reference file
// limit. The actual instance cap remains independently configured and enforced.
const wireFileLimit = 64 * 1024

type wireSnapshot struct {
	Revision       string                                `json:"revision"`
	Profile        string                                `json:"profile"`
	Entry          json.RawMessage                       `json:"entry"`
	ToolsList      json.RawMessage                       `json:"toolsList"`
	Calls          map[string]map[string]json.RawMessage `json:"calls"`
	OperationCases map[string][]wireOperationCase        `json:"operationCases"`
}

// Each operation must identify an executable fixture and its result contract.
// Additional fixtures preserve their separately observed response bytes.
type wireOperationCase struct {
	Operation string          `json:"operation"`
	Fixture   string          `json:"fixture"`
	Variant   string          `json:"resultVariant"`
	Response  json.RawMessage `json:"response,omitempty"`
}

type wireCatalogFixture struct {
	Tools []protocol.Tool `json:"tools"`
}

// Project the independently measured native STDIO fixture, retaining its
// order, definitions and exact operation fixtures. The live catalog is checked
// against this result, including variants that share one tool definition.
func projectWireCatalog(base wireCatalogFixture, cases map[string][]wireOperationCase, selection operation.Selection) (wireCatalogFixture, map[string][]wireOperationCase, error) {
	active := make(map[string][]wireOperationCase, len(cases))
	discovery := make(map[string]bool)
	rooted := false
	for _, tool := range base.Tools {
		rows, exists := cases[tool.Name]
		if !exists || len(rows) == 0 {
			return wireCatalogFixture{}, nil, errors.New("missing base operation fixtures")
		}
		for _, row := range rows {
			name, variant, valid := strings.Cut(row.Operation, "/")
			if !valid || name == "" || variant == "" || strings.Contains(variant, "/") {
				return wireCatalogFixture{}, nil, errors.New("invalid base operation identity")
			}
			key := operation.Key{Name: operation.ID(name), Variant: operation.VariantID(variant)}
			isDiscovery := key.Name == operation.ListRoots || key.Name == operation.GetRootInfo
			discovery[tool.Name] = isDiscovery
			if !selection.Excludes(key) {
				active[tool.Name] = append(active[tool.Name], row)
				// Every other tool of this measured direct composition is a
				// same-root filesystem operation and qualifies for discovery.
				rooted = rooted || !isDiscovery
			}
		}
	}
	result := wireCatalogFixture{Tools: make([]protocol.Tool, 0, len(base.Tools))}
	for _, tool := range base.Tools {
		if len(active[tool.Name]) != 0 && (rooted || !discovery[tool.Name]) {
			result.Tools = append(result.Tools, tool)
		}
	}
	return result, active, nil
}

func checkOperationCases(required []tools.CatalogOutcome, cases []wireOperationCase, check func(wireOperationCase) error) error {
	type outcome struct{ operation, result string }
	expected := make(map[outcome]bool, len(required))
	for _, row := range required {
		pair := outcome{wireOperationKey(row.Operation), row.Result}
		if _, duplicate := expected[pair]; duplicate {
			return fmt.Errorf("ambiguous declared operation outcome %s/%s", pair.operation, pair.result)
		}
		expected[pair] = false
	}
	fixtures := make(map[[2]string]bool, len(cases))
	for _, row := range cases {
		pair := outcome{row.Operation, row.Variant}
		id := [2]string{row.Variant, row.Fixture}
		if _, known := expected[pair]; !known || row.Fixture == "" || strings.Contains(row.Fixture, "/") || fixtures[id] {
			return fmt.Errorf("invalid or duplicate operation fixture %s/%s/%s", row.Operation, row.Variant, row.Fixture)
		}
		if err := check(row); err != nil {
			return err
		}
		expected[pair], fixtures[id] = true, true
	}
	for _, row := range required {
		if !expected[outcome{wireOperationKey(row.Operation), row.Result}] {
			return fmt.Errorf("missing executable operation fixture %s/%s", wireOperationKey(row.Operation), row.Result)
		}
	}
	return nil
}

// Each entry binds a complete grant set and ceiling to one measured view.
// Named roots share the same contract because discovery excludes root data.
var measuredProfiles = []struct {
	grants  []capability.ID
	ceiling capability.Risk
	view    string
}{
	{[]capability.ID{capability.FilesRead}, capability.RiskRead, "read"},
	{[]capability.ID{capability.FilesRead}, capability.RiskMutation, "read"},
	{[]capability.ID{capability.FilesRead}, capability.RiskHigh, "read"},
	{[]capability.ID{capability.FilesRead, capability.FilesWrite}, capability.RiskRead, "read"},
	{[]capability.ID{capability.FilesRead, capability.FilesWrite}, capability.RiskMutation, "write"},
	{[]capability.ID{capability.FilesRead, capability.FilesWrite}, capability.RiskHigh, "write"},
}

func measuredProfile(policy capability.Policy) (string, error) {
	grants := policy.Grants().IDs()
	for _, binding := range measuredProfiles {
		if policy.Ceiling() == binding.ceiling && slices.Equal(grants, binding.grants) {
			return binding.view, nil
		}
	}
	return "", errors.New("unmeasured effective profile")
}

// activationBudgets projects the fields needed to bind startup to BL-214/215.
// The executable BL-205/214/215 gate consumes the full manifest and fixtures.
type activationBudgets struct {
	Version string                     `json:"schema_version"`
	Paths   map[string]json.RawMessage `json:"paths"`
	Groups  map[string][]string        `json:"groups"`
	Cases   map[string]struct {
		Class    string `json:"class"`
		Group    string `json:"group"`
		Contract string `json:"contract"`
	} `json:"cases"`
	Classes map[string]struct {
		MaxResponse  uint64                `json:"max_response_bytes"`
		MaxResult    uint64                `json:"max_result_bytes"`
		MaxOverhead  uint64                `json:"max_overhead_bytes"`
		Catalog      *catalogbudget.Limits `json:"catalog"`
		Instructions *uint64               `json:"max_instructions_bytes"`
	} `json:"classes"`
}

func admitProfile(registry *tools.Registry) error {
	return admitProfileForRevisions(registry, revision.ProductionPolicy())
}

func admitProfileForRevisions(registry *tools.Registry, revisions revision.Policy) error {
	var contexts []handlers.Context
	for _, version := range revisions.Supported() {
		contexts = append(contexts, handlers.Context{Context: context.Background(), ProtocolVersion: version})
	}
	return registry.ActivateStableSTDIO(contexts...)
}

func validateProfileView(view *tools.CatalogView) error {
	composition := view.Composition()
	version := string(composition.Protocol())
	profile, err := measuredProfile(composition.Policy())
	if err != nil {
		return err
	}
	data, err := profileWireFixtures.ReadFile("testdata/mcp/" + version + "-" + profile + ".json")
	if err != nil {
		return err
	}
	return checkProfileWire(view, version, profile, data, []byte(wireBudgetManifest))
}

func (budgets activationBudgets) check(path, name, contract string, result json.RawMessage) error {
	binding := budgets.Cases[name]
	budget := budgets.Classes[binding.Class]
	if binding.Contract != contract || !slices.Contains(budgets.Groups[binding.Group], path) ||
		budget.MaxOverhead == 0 || budget.MaxResult == 0 || budget.MaxResponse == 0 || len(result) == 0 {
		return fmt.Errorf("missing profile wire case %s", name)
	}
	var compact bytes.Buffer
	if json.Compact(&compact, result) != nil || compact.Len() == 0 || compact.Bytes()[0] != '{' {
		return fmt.Errorf("invalid profile result fixture %s", name)
	}
	const framing = uint64(len("{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":}\n"))
	if size := uint64(compact.Len()); size > budget.MaxResult || size+framing > budget.MaxResponse || framing > budget.MaxOverhead {
		return fmt.Errorf("over-budget profile wire case %s", name)
	}
	return nil
}

func checkProfileWire(registry *tools.CatalogView, version, profile string, fixture, manifest []byte) error {
	var snapshot wireSnapshot
	var budgets activationBudgets
	composition := registry.Composition()
	route, current := composition.Route("")
	measured, err := measuredProfile(composition.Policy())
	if err != nil || profile != measured || version != string(composition.Protocol()) ||
		!current || route.Backend() != execution.CurrentProcess || composition.Origin() != execution.InheritedSTDIO ||
		route.Representation() != "" {
		return errors.New("wire binding differs from the effective composition")
	}
	if json.Unmarshal(fixture, &snapshot) != nil || snapshot.Revision != version || snapshot.Profile != profile ||
		json.Unmarshal(manifest, &budgets) != nil || budgets.Version != "flashgate-benchmark-wire-budgets/v1" {
		return errors.New("invalid profile wire binding")
	}
	path := "production/" + version + "/" + profile + "/stdio-lf"
	entryCase := "initialize///entry"
	if version == revision.Stateless {
		entryCase = "server/discover///entry"
	}
	if budgets.Paths[path] == nil {
		return errors.New("missing profile wire path")
	}
	check := func(name, contract string, result json.RawMessage) error {
		return budgets.check(path, name, contract, result)
	}
	if err := check(entryCase, "", snapshot.Entry); err != nil {
		return err
	}
	entryBudget := budgets.Classes[budgets.Cases[entryCase].Class]
	if entryBudget.Instructions == nil || *entryBudget.Instructions != entry.MaxInstructionBytes ||
		entryBudget.MaxResult != entry.MaxResultBytes || entryBudget.MaxResponse != entry.MaxFrameBytes {
		return errors.New("missing exact entry instruction and wire limit binding")
	}
	catalogCase := "tools/list///" + profile
	if err := check(catalogCase, "", snapshot.ToolsList); err != nil {
		return err
	}
	expectedClass := "catalog-" + profile
	if budgets.Cases[catalogCase].Class != expectedClass {
		return errors.New("catalog budget class differs from the effective profile")
	}
	catalog := budgets.Classes[expectedClass]
	if catalog.Catalog == nil || catalog.MaxResponse != uint64(catalogFrameLimit(profile)) {
		return errors.New("missing catalog field limits")
	}
	list := registry.ListResult()
	const fixtureVersion = "0.0.0-dev"
	if version == revision.Stateless {
		var rpcErr *protocol.Error
		list, rpcErr = revision.Complete(list, "tools/list", "flashgate", fixtureVersion)
		if rpcErr != nil {
			return errors.New("effective catalog completion failed")
		}
	}
	effectiveList, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if err := check(catalogCase, "", effectiveList); err != nil {
		return err
	}
	if _, err := catalogbudget.Check(effectiveList, *catalog.Catalog); err != nil {
		return err
	}
	var compactList bytes.Buffer
	if err := json.Compact(&compactList, snapshot.ToolsList); err != nil {
		return err
	}
	const catalogFraming = len("{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":}\n")
	if catalogbudget.ApproxTokens(uint64(compactList.Len()+catalogFraming)) > catalogbudget.ApproxTokens(catalog.MaxResponse) {
		return errors.New("read catalog exceeds the framed token planning ceiling")
	}
	if _, err := catalogbudget.Check(compactList.Bytes(), *catalog.Catalog); err != nil {
		return err
	}
	var expected wireCatalogFixture
	if json.Unmarshal(snapshot.ToolsList, &expected) != nil || len(snapshot.Calls) != len(expected.Tools) {
		return errors.New("profile catalog or fixture inventory differs from measured tools")
	}
	if len(snapshot.OperationCases) != len(expected.Tools) {
		return errors.New("profile operation fixture inventory differs from measured tools")
	}
	expectedCases := snapshot.OperationCases
	fullCatalog := expected
	if selection := composition.Policy().Selection(); !selection.Empty() {
		expected, expectedCases, err = projectWireCatalog(expected, snapshot.OperationCases, selection)
		if err != nil {
			return err
		}
		projected, err := json.Marshal(expected)
		if err != nil {
			return err
		}
		if err := check(catalogCase, "", projected); err != nil {
			return err
		}
		if _, err := catalogbudget.Check(projected, *catalog.Catalog); err != nil {
			return err
		}
	}
	registered := registry.List()
	if len(expected.Tools) != len(registered) {
		return errors.New("profile catalog inventory differs from effective tools")
	}
	for i, tool := range registered {
		name := tool.Name()
		actual, err := json.Marshal(tool.Definition())
		want, wantErr := json.Marshal(expected.Tools[i])
		if err != nil || wantErr != nil || name != expected.Tools[i].Name || !bytes.Equal(actual, want) {
			return fmt.Errorf("unmeasured tool definition %s", name)
		}
		outcomes := snapshot.Calls[name]
		variants := registry.ResultContract(name)
		references := 0
		for _, row := range snapshot.OperationCases[name] {
			if row.Fixture == "reference" {
				references++
			}
		}
		err = checkOperationCases(registry.Outcomes(name), expectedCases[name], func(operation wireOperationCase) error {
			index := slices.IndexFunc(variants, func(variant tools.ResultVariant) bool { return variant.Name == operation.Variant })
			response := operation.Response
			if operation.Fixture == "reference" {
				if len(operation.Response) != 0 {
					return fmt.Errorf("duplicate reference response for %s", operation.Operation)
				}
				response = outcomes[wireResultOutcome(index, operation.Variant)]
			}
			variant := variants[index]
			if name == "read_file" && variant.Name == "complete" {
				variant.MaxPayloadBytes = wireFileLimit
			}
			return check("tools/call/"+name+"/"+variant.Name+"/"+operation.Fixture, wireVariantBinding(variant), response)
		})
		if err != nil {
			return err
		}
		if len(outcomes) != references+1 {
			return fmt.Errorf("incomplete profile result fixtures for %s", name)
		}
		if err := check("tools/call/"+name+"/error/denied", denialContract(name), outcomes["denied"]); err != nil {
			return err
		}
	}
	fullInstructions, err := expectedProfileInstructions(instructionClauseFixture, fullCatalog, snapshot.OperationCases)
	if err != nil {
		return err
	}
	var entryFields map[string]json.RawMessage
	var fixtureInstructions string
	if json.Unmarshal(snapshot.Entry, &entryFields) != nil ||
		json.Unmarshal(entryFields["instructions"], &fixtureInstructions) != nil || fixtureInstructions != fullInstructions {
		return errors.New("entry instruction snapshot differs from its independent fixtures")
	}
	instructions := fullInstructions
	if !composition.Policy().Selection().Empty() {
		instructions, err = expectedProfileInstructions(instructionClauseFixture, expected, expectedCases)
		if err != nil {
			return err
		}
	}
	if instructions != registry.Instructions() {
		return errors.New("entry instructions differ from the effective operation fixtures")
	}
	var effectiveEntry any
	var rpcErr *protocol.Error
	if version == revision.Stateless {
		result := discovery.Result(revision.NewPolicy(protocol.ProtocolVersion, revision.Stateless))
		result.Instructions = registry.Instructions()
		if registry.PrivateCache() {
			effectiveEntry = revision.StableCatalogResult{Result: result}
		} else {
			effectiveEntry = result
		}
		effectiveEntry, rpcErr = revision.Complete(effectiveEntry, "server/discover", "flashgate", fixtureVersion)
	} else {
		handler := initialize.NewWithInstructions("flashgate", fixtureVersion, func(handlers.Context) (string, *protocol.Error) {
			return registry.Instructions(), nil
		})
		effectiveEntry, rpcErr = handler.Handle(handlers.Context{Context: context.Background()}, json.RawMessage(
			`{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"admission","version":"1"}}`,
		))
	}
	if rpcErr != nil {
		return errors.New("effective entry completion failed")
	}
	entryResult, err := json.Marshal(effectiveEntry)
	if err != nil {
		return err
	}
	return check(entryCase, "", entryResult)
}

func catalogFrameLimit(profile string) int64 {
	switch profile {
	case "read":
		return 24 * 1024
	case "write":
		return 64 * 1024
	default:
		return 0
	}
}

func denialContract(name string) string {
	switch name {
	case "list_roots":
		return "result/invalid_arguments"
	case "get_root_info":
		return "result/not_found"
	default:
		return "result/invalid_path"
	}
}

func wireResultOutcome(index int, variant string) string {
	if index == 0 {
		return "success"
	}
	return "success_" + variant
}

func wireOperationKey(key execution.OperationKey) string {
	return string(key.Name) + "/" + string(key.Variant)
}

func wireVariantBinding(variant tools.ResultVariant) string {
	kinds := []string{string(variant.ObjectKind)}
	for _, part := range variant.Parts {
		kinds = append(kinds, string(part))
	}
	return fmt.Sprintf("%s/%s/%s/%d/%d", strings.Join(kinds, "+"), variant.Mode, variant.State,
		variant.MaxObjectBytes, variant.MaxPayloadBytes)
}
