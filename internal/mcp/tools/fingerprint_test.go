package tools

import (
	"encoding/json"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
)

func TestViewFingerprintReference(t *testing.T) {
	const definition = `{"name":"peek","description":"value","inputSchema":{"type":"object","minimum":1},"annotations":{"readOnlyHint":true}}`
	const equivalent = `{"annotations":{"readOnlyHint":true},"inputSchema":{"minimum":0.010e+2,"type":"object"},"description":"value","name":"peek"}`
	first, err := canonicalDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	second, err := canonicalDefinition(equivalent)
	if err != nil {
		t.Fatal(err)
	}
	const canonical = `{"annotations":{"readOnlyHint":true},"description":"value","inputSchema":{"minimum":1,"type":"object"},"name":"peek"}`
	if string(first) != canonical || string(second) != canonical {
		t.Fatalf("canonical projections differ: %s vs %s", first, second)
	}
	fingerprint, err := viewFingerprint("flashgate/catalog-view/v1", execution.MCP20251125, []json.RawMessage{first})
	if err != nil {
		t.Fatal(err)
	}
	if got := fingerprint.String(); len(fingerprint) != 32 || got != "sha256:b61b0128bc627f4ee508cf54fc756a83daeade9a8727d32968dc54de72a3481b" {
		t.Fatalf("unexpected fingerprint: %s", got)
	}
	modern, err := viewFingerprint("flashgate/catalog-view/v1", execution.MCP20260728, []json.RawMessage{second})
	if err != nil || modern == fingerprint {
		t.Fatal("revision must affect the fingerprint")
	}
}

func TestFingerprintKeepsArrayOrderAndExactNumbers(t *testing.T) {
	canonical, err := canonicalDefinition(`{"sequence":[2,1],"bounds":[9007199254740993,9007199254740992,-0.00,-1.20,10.00,1E+1000]}`)
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != `{"bounds":[9007199254740993,9007199254740992,0,-12e-1,1e1,1e1000],"sequence":[2,1]}` {
		t.Fatalf("unexpected normalization: %s", canonical)
	}
}

func TestCatalogFingerprintUsesCanonicalOperationOrder(t *testing.T) {
	read := execution.OperationKey{Name: "fixture.read", Variant: execution.DefaultVariant}
	stat := execution.OperationKey{Name: "fixture.stat", Variant: execution.DefaultVariant}
	project := func(keys ...execution.OperationKey) Fingerprint {
		t.Helper()
		view := CatalogView{
			order: []string{"peek"},
			entries: map[string]registeredTool{
				"peek": {tool: catalogMetadata{canonical: `{"name":"peek"}`}, variants: keys},
			},
		}
		if err := view.identify(); err != nil {
			t.Fatal(err)
		}
		return view.Fingerprint()
	}
	fingerprint := project(read, stat)
	if project(stat, read) != fingerprint || project(read) == fingerprint {
		t.Fatal("catalog identity must depend on operation membership and ignore declaration order")
	}
}

func TestCatalogFingerprintRejectsMalformedDefinition(t *testing.T) {
	const corrupt = `{"name":`
	if definition, err := canonicalDefinition(corrupt); err == nil || definition != nil {
		t.Fatalf("malformed definition returned %s, %v", definition, err)
	}
	view := CatalogView{
		order: []string{"peek"},
		entries: map[string]registeredTool{
			"peek": {tool: catalogMetadata{canonical: corrupt}},
		},
	}
	if err := view.identify(); err == nil || view.Fingerprint() != (Fingerprint{}) {
		t.Fatal("malformed canonical definition produced an effective identity")
	}
}
