package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/catalogbudget"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/entry"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

const (
	catalogIdentityWorkload = "tools/list:diagnostic-activation-identity"
	entryBudgetWorkload     = "mcp-diagnosis:definition-budget"
)

type viewFixture struct {
	registry *tools.Registry
	view     *tools.CatalogView
	router   *router.Router
	revision string
	snapshot wireSnapshot
}

func packageKViewFixture(t testing.TB, version, profile string) viewFixture {
	t.Helper()
	registry, view, _ := mcpEffectiveRegistry(t, profile == "read", wireFileLimit, fs.DefaultLimits(), version)
	raw, err := profileWireFixtures.ReadFile("testdata/mcp/" + version + "-" + profile + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot wireSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	return viewFixture{registry, view, mcpRouter(registry, version == revision.Stateless), version, snapshot}
}

func (v viewFixture) list(t testing.TB) ([]byte, json.RawMessage) {
	t.Helper()
	frame, err := mcpOperationStdout(t.Context(), v.router, bytes.NewBufferString(mcpRequest("tools/list", `{}`, v.revision)), v.revision)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Result json.RawMessage `json:"result"`
		Error  *protocol.Error `json:"error"`
	}
	if err := json.Unmarshal(frame, &response); err != nil || response.Error != nil || len(response.Result) == 0 {
		t.Fatalf("catalog fixture failed: %s (%v)", frame, err)
	}
	return frame, response.Result
}

func (v viewFixture) entry(t testing.TB) ([]byte, json.RawMessage, string) {
	t.Helper()
	method, params := "initialize", instructionInitializeParams
	if v.revision == revision.Stateless {
		method, params = "server/discover", `{}`
	}
	return instructionResponse(t, v.router, mcpRequest(method, params, v.revision))
}

func compareViewFixture(t *testing.T, actual, expected json.RawMessage) {
	t.Helper()
	if !bytes.Equal(canonicalMCP(t, actual), canonicalMCP(t, expected)) {
		t.Fatal("wire projection differs from its independent effective fixture")
	}
}

func TestBL219EffectiveViewCoverage(t *testing.T) {
	t.Run(catalogIdentityWorkload, func(t *testing.T) {
		fingerprints := make(map[tools.Fingerprint]bool)
		for _, version := range mcpConformanceVersions {
			for _, profile := range mcpConformanceProfiles {
				fixture := packageKViewFixture(t, version, profile)
				frame, result := fixture.list(t)
				compareViewFixture(t, result, fixture.snapshot.ToolsList)
				again, _ := fixture.list(t)
				if !bytes.Equal(frame, again) || bytes.Contains(result, []byte(`"run_check"`)) ||
					bytes.Contains(result, []byte(`"run_active_check"`)) {
					t.Fatal("catalog reuse diverged or exposed a diagnostic operation")
				}
				ctx := handlers.Context{Context: t.Context(), ProtocolVersion: version}
				recomposed, err := fixture.registry.PrepareView(ctx)
				id := fixture.view.Fingerprint()
				if err != nil || recomposed.Fingerprint() != id || fingerprints[id] {
					t.Fatal("catalog identity changed on equivalent composition or crossed a scope")
				}
				fingerprints[id] = true
			}
		}
	})
}

func TestBL256EntryViewCoverage(t *testing.T) {
	t.Run(entryBudgetWorkload, func(t *testing.T) {
		for _, version := range mcpConformanceVersions {
			for _, profile := range mcpConformanceProfiles {
				fixture := packageKViewFixture(t, version, profile)
				_, result, instructions := fixture.entry(t)
				compareViewFixture(t, result, fixture.snapshot.Entry)
				if instructions != fixture.view.Instructions() ||
					bytes.Contains(result, []byte("run_active_check")) || bytes.Contains(result, []byte("run_check")) {
					t.Fatal("CLI diagnostics changed the effective entry view")
				}
			}
		}
	})
}

func TestBL219EffectiveViewBudget(t *testing.T) {
	t.Run(catalogIdentityWorkload, func(t *testing.T) {
		budgets := loadServerWireBudgets(t)
		for _, version := range mcpConformanceVersions {
			for _, profile := range mcpConformanceProfiles {
				fixture := packageKViewFixture(t, version, profile)
				frame, result := fixture.list(t)
				limit := budgets.Classes["catalog-"+profile]
				if limit.Catalog == nil || uint64(len(frame)) > limit.MaxResponseBytes ||
					uint64(len(result)) > limit.MaxResultBytes {
					t.Fatalf("%s/%s catalog exceeds its wire budget", version, profile)
				}
				if _, err := catalogbudget.Check(result, *limit.Catalog); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
}

func TestBL256EntryViewBudget(t *testing.T) {
	t.Run(entryBudgetWorkload, func(t *testing.T) {
		for _, version := range mcpConformanceVersions {
			for _, profile := range mcpConformanceProfiles {
				fixture := packageKViewFixture(t, version, profile)
				frame, result, instructions := fixture.entry(t)
				if len(frame) > entry.MaxFrameBytes || len(result) > entry.MaxResultBytes ||
					len(instructions) > entry.MaxInstructionBytes {
					t.Fatalf("%s/%s entry exceeds its wire budget", version, profile)
				}
			}
		}
	})
}

func TestProfileAdmissionMeasuresEffectiveCatalogBeyondShortFixture(t *testing.T) {
	fixture := packageKViewFixture(t, revision.Stateless, "read")
	fixture.snapshot.ToolsList = json.RawMessage(`{"tools":[]}`)
	snapshot, err := json.Marshal(fixture.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name        string
		maxResult   uint64
		maxTools    uint64
		wantMessage string
	}{
		{"serialized result", 64, 16, "over-budget profile wire case tools/list///read"},
		{"tool count", 24 * 1024, 1, "catalog tool count"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var budgets activationBudgets
			if err := json.Unmarshal([]byte(wireBudgetManifest), &budgets); err != nil {
				t.Fatal(err)
			}
			limit := budgets.Classes["catalog-read"]
			limit.MaxResult = test.maxResult
			limit.Catalog.MaxTools = test.maxTools
			budgets.Classes["catalog-read"] = limit
			manifest, err := json.Marshal(budgets)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkProfileWire(fixture.view, fixture.revision, "read", snapshot, manifest); err == nil ||
				!strings.Contains(err.Error(), test.wantMessage) {
				t.Fatalf("admission returned %v, want %q", err, test.wantMessage)
			}
		})
	}
}

func TestProfileAdmissionRejectsAmbiguousDeclaredOutcome(t *testing.T) {
	outcome := tools.CatalogOutcome{
		Operation: execution.OperationKey{Name: "filesystem.stat", Variant: execution.DefaultVariant},
		Result:    "existing",
	}
	err := checkOperationCases([]tools.CatalogOutcome{outcome, outcome}, nil, func(wireOperationCase) error {
		t.Fatal("duplicate declaration reached fixture validation")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "ambiguous declared operation outcome") {
		t.Fatalf("duplicate declaration returned %v", err)
	}
}

func BenchmarkBL219EffectiveViews(b *testing.B) {
	b.Run(catalogIdentityWorkload, func(b *testing.B) {
		fixture := packageKViewFixture(b, revision.Stateless, "write")
		b.ReportAllocs()
		var count int
		for b.Loop() {
			frame, _ := fixture.list(b)
			count += len(frame)
		}
		b.ReportMetric(float64(count)/float64(b.N), "frame-B/op")
	})
}

func BenchmarkBL256EntryView(b *testing.B) {
	b.Run(entryBudgetWorkload, func(b *testing.B) {
		fixture := packageKViewFixture(b, revision.Stateless, "write")
		b.ReportAllocs()
		var count int
		for b.Loop() {
			frame, _, _ := fixture.entry(b)
			count += len(frame)
		}
		b.ReportMetric(float64(count)/float64(b.N), "frame-B/op")
	})
}
