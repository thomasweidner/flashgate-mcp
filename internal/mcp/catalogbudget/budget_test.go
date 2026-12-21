package catalogbudget

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestPlannedCatalogCapacityCountsWholeComposition(t *testing.T) {
	for _, capacity := range []struct {
		name        string
		tools       uint64
		schemaBytes uint64
		frameBytes  uint64
	}{
		{"Version 1.0 opt-in", 48, 48 * 1024, 96 * 1024},
		{"extended opt-in", 128, 128 * 1024, 256 * 1024},
	} {
		t.Run(capacity.name, func(t *testing.T) {
			limits := Limits{
				MaxTools: capacity.tools, MaxNameBytes: capacity.tools * 32,
				MaxTitleBytes: capacity.tools * 64, MaxDescriptionBytes: capacity.tools * 256,
				MaxInputSchemaBytes: capacity.schemaBytes, MaxOutputSchemaBytes: capacity.schemaBytes,
			}
			// Two synthetic families contribute to one catalog allowance.
			tools := make([]json.RawMessage, capacity.tools+1)
			for i := range tools {
				tools[i] = json.RawMessage(fmt.Sprintf(`{"name":"fixture_%s_%03d","description":"escaped <é>","inputSchema":{"type":"object"},"outputSchema":{"type":"object"}}`,
					[]string{"a", "b"}[i%2], i))
			}
			for _, count := range []uint64{capacity.tools - 1, capacity.tools, capacity.tools + 1} {
				catalog, err := json.Marshal(map[string][]json.RawMessage{"tools": tools[:count]})
				if err != nil {
					t.Fatal(err)
				}
				frame := `{"jsonrpc":"2.0","id":1,"result":` + string(catalog) + "}\n"
				if uint64(len(frame)) >= capacity.frameBytes {
					t.Fatal("synthetic tool count fixture is also over the frame limit")
				}
				actual, err := Check(catalog, limits)
				if count <= capacity.tools && (err != nil || actual.MaxTools != count) {
					t.Fatalf("%d tools within the effective limit failed: %v", count, err)
				}
				if count > capacity.tools && (err == nil || !strings.Contains(err.Error(), "tool count")) {
					t.Fatalf("family composition exceeded the catalog allowance: %v", err)
				}
			}
		})
	}
}

func TestCheckCatalogUsesSerializedBytes(t *testing.T) {
	t.Parallel()

	const inputSchema = `{"type":"object"}`
	const outputSchema = `{}`
	const raw = `{"tools":[{"name":"mé","title":"Ré","description":"é","inputSchema":` + inputSchema + `,"outputSchema":` + outputSchema + `}]}`
	want := Limits{
		MaxTools: 1, MaxNameBytes: 3, MaxTitleBytes: 3, MaxDescriptionBytes: 2,
		MaxInputSchemaBytes: uint64(len(inputSchema)), MaxOutputSchemaBytes: uint64(len(outputSchema)),
	}
	if got, err := Check(json.RawMessage(raw), want); err != nil || got != want {
		t.Fatalf("exact catalog allowance: usage = %+v, error = %v", got, err)
	}
	smaller := want
	smaller.MaxNameBytes--
	if got, err := Check(json.RawMessage(raw), smaller); got != (Limits{}) || err == nil || !strings.Contains(err.Error(), "name bytes") {
		t.Fatalf("smaller name allowance: usage = %+v, error = %v", got, err)
	}
}

func TestCheckCatalogRejectsInvalidInventoriesAndLimits(t *testing.T) {
	t.Parallel()

	limits := Limits{MaxTools: 2, MaxNameBytes: 16, MaxTitleBytes: 16, MaxDescriptionBytes: 16,
		MaxInputSchemaBytes: 16, MaxOutputSchemaBytes: 16}
	tests := []struct{ name, raw, problem string }{
		{"wrong catalog shape", `{"tools":{}}`, "decode catalog fields"},
		{"missing tool array", `{}`, "missing catalog tool array"},
		{"unnamed tool", `{"tools":[{}]}`, "empty or duplicate"},
		{"repeated name", `{"tools":[{"name":"one"},{"name":"one"}]}`, "empty or duplicate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Check(json.RawMessage(tt.raw), limits)
			if got != (Limits{}) || err == nil || !strings.Contains(err.Error(), tt.problem) {
				t.Fatalf("invalid catalog: usage = %+v, error = %v", got, err)
			}
		})
	}
	limits.MaxTools = 0
	if got, err := Check(json.RawMessage(`{"tools":[]}`), limits); got != (Limits{}) || err == nil || !strings.Contains(err.Error(), "zero catalog limit") {
		t.Fatalf("zero tool limit: usage = %+v, error = %v", got, err)
	}
}
