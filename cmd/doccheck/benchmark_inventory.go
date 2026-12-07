package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thomasweidner/flashgate-mcp/internal/benchmark"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

const benchmarkGuide = "benchmarks/README.md"
const benchmarkInventoryStart = "<!-- benchmark-inventory:begin -->"
const benchmarkInventoryEnd = "<!-- benchmark-inventory:end -->"

type catalogCoverage struct {
	ToolsList struct {
		Tools []struct{ Name string }
	}
	Revision, Profile string
	OperationCases    map[string][]struct{ Operation, ResultVariant, Fixture string }
}

func benchmarkInventory(root string, inventory map[string]bool) (string, benchmarkAcceptanceEvidence, error) {
	var evidence benchmarkAcceptanceEvidence
	scenarios, err := benchmark.ReferenceInventory(filepath.Join(root, "benchmarks", "v2"))
	if err != nil {
		return "", evidence, fmt.Errorf("cannot bind V2 workflow, fixture and budget inventory: %w", err)
	}
	wire, err := benchmark.LoadWireBudgets(filepath.Join(root, "cmd", "server", "testdata", "wire-budgets.json"))
	if err != nil {
		return "", evidence, err
	}
	wireCases, err := wire.DeclaredCases()
	if err != nil {
		return "", evidence, err
	}
	catalogs, err := benchmarkCatalogs(root, wire)
	if err != nil {
		return "", evidence, err
	}
	goCases, err := goBenchmarkSources(root, inventory)
	if err != nil {
		return "", evidence, err
	}
	evidence = benchmarkAcceptanceEvidence{scenarios: scenarios, wireCases: wireCases, root: root, inventory: inventory}
	var result strings.Builder
	fmt.Fprintln(&result, benchmarkInventoryStart)
	writeReferenceCoverage(&result, scenarios)
	fmt.Fprintln(&result, "\n| Reviewed conformance view | Tool | Operation / result variants and fixtures |")
	fmt.Fprintln(&result, "| --- | --- | --- |")
	for _, key := range slices.Sorted(maps.Keys(catalogs)) {
		view := catalogs[key]
		for _, tool := range view.ToolsList.Tools {
			var fixtures []string
			for _, entry := range view.OperationCases[tool.Name] {
				fixtures = append(fixtures, entry.Operation+" · "+entry.ResultVariant+" · "+entry.Fixture)
			}
			fmt.Fprintf(&result, "| `%s` | `%s` | %s |\n", key, tool.Name, codeList(fixtures))
		}
	}
	fmt.Fprintf(&result, "\nThe wire budgets define %d cases across %d execution paths.\n", len(wire.Cases), len(wire.Paths))
	writeWireCoverage(&result, wire, wireCases)
	fmt.Fprintln(&result)
	fmt.Fprintln(&result, "| Go benchmark source | Benchmark definitions |")
	fmt.Fprintln(&result, "| --- | --- |")
	for _, source := range slices.Sorted(maps.Keys(goCases)) {
		fmt.Fprintf(&result, "| [`%s`](../%s) | %s |\n", source, source, codeList(goCases[source]))
	}
	fmt.Fprintln(&result, "\n| Retained historical V1 artifact | Bound platform |")
	fmt.Fprintln(&result, "| --- | --- |")
	for _, name := range slices.Sorted(maps.Keys(inventory)) {
		platform, ok := strings.CutPrefix(name, "benchmarks/baseline.")
		if ok && strings.HasSuffix(platform, ".json") && platform != "schema.json" {
			qualified, err := benchmark.HistoricalBaselinePlatform(filepath.Join(root, filepath.FromSlash(name)))
			if err != nil {
				return "", evidence, err
			}
			if qualified+".json" != platform {
				return "", evidence, fmt.Errorf("historical artifact name %s disagrees with platform %s", name, qualified)
			}
			fmt.Fprintf(&result, "| [`%s`](%s) | `%s` |\n", name, filepath.Base(name), qualified)
		}
	}
	fmt.Fprintln(&result, benchmarkInventoryEnd)
	return result.String(), evidence, nil
}

func writeReferenceCoverage(result *strings.Builder, scenarios []benchmark.ReferenceScenario) {
	fmt.Fprintln(result, "| V2 scenario | Request order and method | Revision / profile / route / backend / transport | Native operation and variant | Result and fixture |")
	fmt.Fprintln(result, "| --- | --- | --- | --- | --- |")
	for _, scenario := range scenarios {
		for _, request := range scenario.Requests {
			id := request.Identity
			scope := codeList([]string{id.Revision, id.Profile, id.Route, id.Backend, id.Transport})
			method := id.Method
			if id.Tool != "" {
				method += ":" + id.Tool
			}
			var operation []string
			if request.Operation != "" {
				operation = []string{request.Operation, request.OperationVariant}
			}
			resultBinding := request.Wire.Outcome
			if id.Variant != "" {
				resultBinding = id.Variant
			}
			fmt.Fprintf(result, "| `%s` | %d. `%s` | %s | %s | %s |\n", scenario.Name, request.Position, method,
				scope, codeList(operation), codeList([]string{resultBinding, request.Wire.Fixture}))
		}
	}
}

func writeWireCoverage(result *strings.Builder, budgets benchmark.WireBudgets, cases []benchmark.WireIdentity) {
	fmt.Fprintln(result, "\n| Wire source / revision / profile / transport | Route | Tool | Result variant / fixture / budget class and contract |")
	fmt.Fprintln(result, "| --- | --- | --- | --- |")
	type group struct{ path, route, tool string }
	var ordered []group
	rows := make(map[group][]string)
	for _, id := range cases {
		key := group{id.BudgetPath(), id.Route, id.Tool}
		if _, ok := rows[key]; !ok {
			ordered = append(ordered, key)
		}
		entry := id.Fixture + " · " + budgets.Cases[id.BudgetCase()].Class
		if id.Variant != "" {
			entry = id.Variant + " · " + entry
		}
		if id.Contract != "" {
			entry += " · " + id.Contract
		}
		rows[key] = append(rows[key], entry)
	}
	for _, key := range ordered {
		var tool []string
		if key.tool != "" {
			tool = []string{key.tool}
		}
		fmt.Fprintf(result, "| `%s` | `%s` | %s | %s |\n", key.path, key.route, codeList(tool), codeList(rows[key]))
	}
}

func codeList(items []string) string {
	if len(items) == 0 {
		return "—"
	}
	return "`" + strings.Join(items, "`, `") + "`"
}

// The wire gate checks the path list against real frame fixtures. Conformance
// exercises these snapshots against the effective registry on both platforms.
func benchmarkCatalogs(root string, wire benchmark.WireBudgets) (map[string]catalogCoverage, error) {
	catalogs := make(map[string]catalogCoverage)
	for _, binding := range slices.Sorted(maps.Keys(wire.Paths)) {
		fields := strings.Split(binding, "/")
		if len(fields) != 4 {
			return nil, fmt.Errorf("invalid wire path binding %q", binding)
		}
		if fields[0] != string(benchmark.WireProduction) && fields[0] != string(benchmark.WireCandidate) {
			continue
		}
		key := fields[1] + "/" + fields[2]
		if _, exists := catalogs[key]; exists {
			continue
		}
		name := fields[1] + "-" + fields[2] + ".json"
		if filepath.Base(name) != name || strings.ContainsAny(name, "\\:\r\n") {
			return nil, fmt.Errorf("invalid catalog identity for %q", binding)
		}
		raw, err := readDocument(filepath.Join(root, "cmd", "server", "testdata", "mcp", name))
		if err != nil {
			return nil, fmt.Errorf("cannot read reviewed catalog %s", name)
		}
		var snapshot catalogCoverage
		if strictjson.Validate(raw, strictjson.Limits{}) != nil || json.Unmarshal(raw, &snapshot) != nil ||
			snapshot.Revision != fields[1] || snapshot.Profile != fields[2] || len(snapshot.ToolsList.Tools) == 0 {
			return nil, fmt.Errorf("invalid reviewed catalog binding %s", name)
		}
		seen := make(map[string]bool)
		for _, tool := range snapshot.ToolsList.Tools {
			if tool.Name == "" || seen[tool.Name] || len(snapshot.OperationCases[tool.Name]) == 0 {
				return nil, fmt.Errorf("missing or duplicate operation binding for %q in %s", tool.Name, name)
			}
			seen[tool.Name] = true
			cases := make(map[[3]string]bool)
			for _, fixture := range snapshot.OperationCases[tool.Name] {
				id := [3]string{fixture.Operation, fixture.ResultVariant, fixture.Fixture}
				if fixture.Operation == "" || fixture.ResultVariant == "" || fixture.Fixture == "" || cases[id] {
					return nil, fmt.Errorf("missing or duplicate conformance fixture for %s in %s", tool.Name, name)
				}
				cases[id] = true
			}
		}
		if len(seen) != len(snapshot.OperationCases) {
			return nil, fmt.Errorf("unexpected operation coverage in %s", name)
		}
		catalogs[key] = snapshot
	}
	if len(catalogs) == 0 {
		return nil, fmt.Errorf("no reviewed catalog views bound to the wire inventory")
	}
	return catalogs, nil
}

func goBenchmarkSources(root string, inventory map[string]bool) (map[string][]string, error) {
	benchmarks := make(map[string][]string)
	for _, source := range slices.Sorted(maps.Keys(inventory)) {
		if strings.HasPrefix(source, "vendor/") || !strings.HasSuffix(source, "_test.go") {
			continue
		}
		raw, err := readDocument(filepath.Join(root, filepath.FromSlash(source)))
		if err != nil {
			return nil, fmt.Errorf("cannot read Go benchmark source %s", source)
		}
		file, err := parser.ParseFile(token.NewFileSet(), source, raw, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("cannot parse Go benchmark source %s: %w", source, err)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Recv != nil || function.Type.Results != nil || function.Type.TypeParams != nil || len(function.Type.Params.List) != 1 {
				continue
			}
			suffix, ok := strings.CutPrefix(function.Name.Name, "Benchmark")
			first, _ := utf8.DecodeRuneInString(suffix)
			if ok && !unicode.IsLower(first) && len(function.Type.Params.List[0].Names) <= 1 && goTestingParameter(file, function.Type.Params.List[0].Type, "B") {
				benchmarks[source] = append(benchmarks[source], function.Name.Name)
			}
		}
	}
	return benchmarks, nil
}

func goTestingParameter(file *ast.File, parameter ast.Expr, name string) bool {
	pointer, ok := parameter.(*ast.StarExpr)
	if !ok {
		return false
	}
	var packageName string
	switch target := pointer.X.(type) {
	case *ast.Ident:
		if target.Name == name {
			packageName = "."
		}
	case *ast.SelectorExpr:
		if qualifier, ok := target.X.(*ast.Ident); ok && target.Sel.Name == name {
			packageName = qualifier.Name
		}
	}
	for _, imported := range file.Imports {
		if imported.Path.Value == `"testing"` || imported.Path.Value == "`testing`" {
			if imported.Name == nil {
				return packageName == "testing"
			}
			return packageName == imported.Name.Name
		}
	}
	return false
}

func checkBenchmarkInventory(document, expected string) []finding {
	const rule = "BENCHMARK_INVENTORY"
	document = strings.ReplaceAll(document, "\r\n", "\n")
	start, end := strings.Index(document, benchmarkInventoryStart), strings.Index(document, benchmarkInventoryEnd)
	if strings.Count(document, benchmarkInventoryStart) != 1 || strings.Count(document, benchmarkInventoryEnd) != 1 || start >= end {
		return []finding{{Path: benchmarkGuide, Rule: rule, Detail: "Expected one ordered benchmark inventory block."}}
	}
	if document[start:end+len(benchmarkInventoryEnd)]+"\n" != expected {
		return []finding{{Path: benchmarkGuide, Rule: rule, Detail: "Benchmark inventory differs from executable sources. Print the current inventory with doccheck -benchmark-inventory."}}
	}
	return nil
}
