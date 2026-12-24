package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
)

func TestProtocolMatrixMatchesDirectSTDIOAdmission(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "mcp-protocol-matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	type target struct {
		OS   string `json:"os"`
		Arch string `json:"arch"`
	}
	var matrix struct {
		Revisions []struct {
			ProtocolVersion   string   `json:"protocolVersion"`
			EffectiveProfiles []string `json:"effectiveProfiles"`
			Targets           []target `json:"targets"`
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
	admitted := make(map[target][]string)
	for _, row := range matrix.Revisions {
		if len(row.Targets) == 0 || !slices.Equal(row.EffectiveProfiles, views) {
			t.Fatalf("%s matrix targets = %v, profiles = %v; direct STDIO admits profiles %v", row.ProtocolVersion, row.Targets, row.EffectiveProfiles, views)
		}
		for _, target := range row.Targets {
			admitted[target] = append(admitted[target], row.ProtocolVersion)
		}
	}
	for target, versions := range admitted {
		slices.Sort(versions)
		if actual := revision.DirectSTDIOPolicy(target.OS, target.Arch).Supported(); !slices.Equal(actual, versions) {
			t.Errorf("%s/%s matrix revisions = %v; direct STDIO admits %v", target.OS, target.Arch, versions, actual)
		}
	}
	local := target{runtime.GOOS, runtime.GOARCH}
	if actual := revision.ProductionPolicy().Supported(); admitted[local] != nil && !slices.Equal(actual, admitted[local]) {
		t.Errorf("%s/%s matrix revisions = %v; production policy admits %v", local.OS, local.Arch, admitted[local], actual)
	}
}
