package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/entry"
)

// The measured fixtures declare the expected text and accepted operation
// combinations independently of the runtime projection.
func expectedProfileInstructions(raw []byte, catalog wireCatalogFixture, cases map[string][]wireOperationCase) (string, error) {
	var clauses []struct {
		ID   string   `json:"id"`
		Text string   `json:"text"`
		All  []string `json:"all"`
		Any  []string `json:"any"`
	}
	if json.Unmarshal(raw, &clauses) != nil || len(clauses) != 23 {
		return "", errors.New("invalid entry instruction fixture inventory")
	}
	operations := make(map[string]bool)
	for _, tool := range catalog.Tools {
		for _, row := range cases[tool.Name] {
			operations[row.Operation] = true
		}
	}
	var lines []string
	seen := make(map[string]bool, len(clauses))
	for i, clause := range clauses {
		if clause.ID != fmt.Sprintf("C%02d", i+1) || clause.Text == "" || seen[clause.Text] ||
			(i != 0 && len(clause.All)+len(clause.Any) == 0) {
			return "", errors.New("invalid or duplicate entry instruction fixture")
		}
		seen[clause.Text] = true
		if slices.ContainsFunc(clause.All, func(key string) bool { return !operations[key] }) ||
			(len(clause.Any) > 0 && !slices.ContainsFunc(clause.Any, func(key string) bool { return operations[key] })) {
			continue
		}
		lines = append(lines, clause.Text)
	}
	text := strings.Join(lines, "\n")
	if len(text) > entry.MaxInstructionBytes || !utf8.ValidString(text) {
		return "", errors.New("entry instructions exceed their fixture budget")
	}
	return text, nil
}
