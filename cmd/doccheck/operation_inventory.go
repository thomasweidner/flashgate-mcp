package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/operation"
)

const operationInventoryPath = "docs/configuration.md"
const operationCatalogPath = "docs/mcp-tool-catalog.json"
const operationInventoryStart = "<!-- operation-inventory:begin -->"
const operationInventoryEnd = "<!-- operation-inventory:end -->"

type toolOperationKinds struct {
	Name  string   `json:"name"`
	Kinds []string `json:"specialKinds"`
}

func publicOperationKinds() []toolOperationKinds {
	tools := operation.PublicTools()
	slices.SortFunc(tools, func(a, b operation.Tool) int { return strings.Compare(a.Name, b.Name) })
	rows := make([]toolOperationKinds, 0, len(tools))
	for _, tool := range tools {
		kinds := make(map[string]bool)
		for _, variant := range tool.Variants {
			for _, kind := range variant.Kinds {
				kinds[kind] = true
			}
		}
		rows = append(rows, toolOperationKinds{tool.Name, append([]string{}, slices.Sorted(maps.Keys(kinds))...)})
	}
	return rows
}

func renderOperationInventory() string {
	var out strings.Builder
	fmt.Fprintln(&out, operationInventoryStart)
	fmt.Fprintln(&out, "| Tool | Special operation kinds |")
	fmt.Fprintln(&out, "| --- | --- |")
	for _, tool := range publicOperationKinds() {
		display := "None"
		if len(tool.Kinds) != 0 {
			display = "`" + strings.Join(tool.Kinds, "`, `") + "`"
		}
		fmt.Fprintf(&out, "| `%s` | %s |\n", tool.Name, display)
	}
	fmt.Fprintln(&out, operationInventoryEnd)
	return out.String()
}

func checkOperationSelectorCatalog(data []byte) []finding {
	var catalog struct {
		Server struct {
			ProfileConfiguration struct {
				Selection json.RawMessage `json:"selection"`
			} `json:"profileConfiguration"`
		} `json:"server"`
	}
	tools := publicOperationKinds()
	global := make(map[string]bool)
	for _, tool := range tools {
		for _, kind := range tool.Kinds {
			global[kind] = true
		}
	}
	wantJSON, _ := json.Marshal(map[string]any{
		"excludedToolsTomlKey":      "profiles.excluded_tools",
		"excludedOperationsTomlKey": "profiles.excluded_operations",
		"globalOperationKinds":      slices.Sorted(maps.Keys(global)),
		"tools":                     tools,
	})
	var got, want any
	if json.Unmarshal(data, &catalog) == nil &&
		json.Unmarshal(catalog.Server.ProfileConfiguration.Selection, &got) == nil &&
		json.Unmarshal(wantJSON, &want) == nil && reflect.DeepEqual(got, want) {
		return nil
	}
	return []finding{{Path: operationCatalogPath, Rule: "OPERATION_SELECTOR_CATALOG",
		Detail: "The profile selection configuration and selector inventory must match trusted declarations."}}
}

func checkOperationInventory(document string) []finding {
	start, end := strings.Index(document, operationInventoryStart), strings.Index(document, operationInventoryEnd)
	if strings.Count(document, operationInventoryStart) != 1 || strings.Count(document, operationInventoryEnd) != 1 ||
		start >= end || document[start:end+len(operationInventoryEnd)]+"\n" != renderOperationInventory() {
		return []finding{{
			Path: operationInventoryPath, Rule: "OPERATION_INVENTORY",
			Detail: "The operation selector table must match trusted declarations. Print it with doccheck -operation-inventory.",
		}}
	}
	return nil
}
