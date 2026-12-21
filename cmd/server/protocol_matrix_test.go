package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
)

func TestProtocolMatrixProfilesMatchDirectSTDIOAdmission(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "mcp-protocol-matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	var matrix struct {
		Revisions []struct {
			ProtocolVersion   string   `json:"protocolVersion"`
			EffectiveProfiles []string `json:"effectiveProfiles"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(data, &matrix); err != nil {
		t.Fatal(err)
	}
	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		t.Fatal(err)
	}
	var views []string
	for _, binding := range measuredProfiles {
		profile, err := config.BindEffectiveProfile("matrix", catalog, binding.ceiling, binding.grants...)
		if err != nil {
			t.Fatal(err)
		}
		view, err := measuredProfile(profile.Policy())
		if err != nil || view != binding.view {
			t.Fatalf("direct STDIO measured profile = %q, %v; want %q", view, err, binding.view)
		}
		views = append(views, view)
	}
	slices.Sort(views)
	views = slices.Compact(views)
	if len(matrix.Revisions) == 0 || len(views) == 0 {
		t.Fatal("no direct STDIO revisions or admitted profiles")
	}
	for _, revision := range matrix.Revisions {
		if !slices.Equal(revision.EffectiveProfiles, views) {
			t.Errorf("%s matrix profiles = %v; direct STDIO admits %v", revision.ProtocolVersion, revision.EffectiveProfiles, views)
		}
	}
}
