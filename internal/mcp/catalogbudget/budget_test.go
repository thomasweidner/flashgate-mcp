package catalogbudget

import (
	"encoding/json"
	"strings"
	"testing"
)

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
