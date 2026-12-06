package config

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
)

func TestResolveProfiles(t *testing.T) {
	root := documentWithRoot(t, t.TempDir())
	read := []capability.ID{capability.FilesRead}
	write := []capability.ID{capability.FilesRead, capability.FilesWrite}
	const extra = "[profiles.extra]\nallowed_capabilities = ['files.write']\n"
	for _, tc := range []struct {
		name, options string
		id            ProfileID
		grants        []capability.ID
		ceiling       capability.Risk
	}{
		{"omitted", extra, ProfileRead, read, capability.RiskMutation},
		{"write", "[profiles]\nbase_profile_id = 'write'\n" + extra, ProfileWrite, write, capability.RiskMutation},
		{"custom", "[profiles]\nbase_profile_id = 'dev'\n[profiles.dev]\nallowed_capabilities = ['files.write', 'files.read']\n", "dev", write, capability.RiskMutation},
		{"explicit composition", "[profiles]\nbase_profile_id = 'read'\nadditional_profile_ids = ['extra']\n" + extra, ProfileRead, write, capability.RiskMutation},
		{"tight ceiling", "[profiles]\nbase_profile_id = 'write'\nmax_risk = 'read'\n", ProfileWrite, write, capability.RiskRead},
		{"high ceiling with default grants", "[profiles]\nmax_risk = 'high'\n", ProfileRead, read, capability.RiskHigh},
		{"explicit high-risk grant", "[profiles]\nbase_profile_id = 'ops'\nmax_risk = 'high'\n[profiles.ops]\nallowed_capabilities = ['processes.control']\n", "ops", []capability.ID{capability.ProcessesControl}, capability.RiskHigh},
		{"empty grants", "[profiles]\nbase_profile_id = 'empty'\n[profiles.empty]\nallowed_capabilities = []\n", "empty", nil, capability.RiskMutation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode([]byte(root+tc.options), Direct)
			if err != nil {
				t.Fatal(err)
			}
			profile := cfg.Profile()
			if profile.ID() != tc.id || profile.Policy().Ceiling() != tc.ceiling || !slices.Equal(profile.Policy().Grants().IDs(), tc.grants) {
				t.Fatalf("unexpected profile %q and grants %v", profile.ID(), profile.Policy().Grants().IDs())
			}
			var readers sync.WaitGroup
			for range 8 {
				readers.Go(func() {
					ids := cfg.Profile().Policy().Grants().IDs()
					if !slices.Equal(ids, tc.grants) {
						t.Error("effective grants changed")
					}
					clear(ids)
				})
			}
			readers.Wait()
		})
	}
}

func TestRejectInvalidProfiles(t *testing.T) {
	root := documentWithRoot(t, t.TempDir())
	for _, tc := range []struct {
		name, options string
		category      ErrorCategory
	}{
		{"unknown active", "[profiles]\nbase_profile_id = 'admin'\n", CategoryInvalidProfile},
		{"empty active", "[profiles]\nbase_profile_id = ''\n", CategoryInvalidProfile},
		{"invalid base profile type", "[profiles]\nbase_profile_id = 1\n", CategoryInvalidConfig},
		{"missing grants", "[profiles.dev]\n", CategoryInvalidProfile},
		{"invalid grants type", "[profiles.dev]\nallowed_capabilities = 'files.read'\n", CategoryInvalidConfig},
		{"mis-cased name", "[profiles.Dev]\nallowed_capabilities = []\n", CategoryInvalidConfig},
		{"bad name", "[profiles.1bad]\nallowed_capabilities = []\n", CategoryInvalidProfile},
		{"duplicate definition", "[profiles.dev]\nallowed_capabilities = []\n[profiles.dev]\nallowed_capabilities = []\n", CategoryInvalidConfig},
		{"builtin override", "[profiles.read]\nallowed_capabilities = []\n", CategoryInvalidProfile},
		{"wildcard", "[profiles.dev]\nallowed_capabilities = ['files.*']\n", CategoryInvalidProfile},
		{"mixed case grant", "[profiles.dev]\nallowed_capabilities = ['Files.read']\n", CategoryInvalidProfile},
		{"duplicate grant", "[profiles.dev]\nallowed_capabilities = ['files.read', 'files.read']\n", CategoryInvalidProfile},
		{"unknown grant", "[profiles.dev]\nallowed_capabilities = ['files.own']\n", CategoryInvalidProfile},
		{"implicit composition", "[profiles]\nadditional_profile_ids = ['write']\n", CategoryInvalidProfile},
		{"duplicate component", "[profiles]\nbase_profile_id = 'read'\nadditional_profile_ids = ['write','write']\n", CategoryInvalidProfile},
		{"self component", "[profiles]\nbase_profile_id = 'read'\nadditional_profile_ids = ['read']\n", CategoryInvalidProfile},
		{"unknown component", "[profiles]\nbase_profile_id = 'read'\nadditional_profile_ids = ['other']\n", CategoryInvalidProfile},
		{"nested composition", "[profiles.dev]\nallowed_capabilities = []\nadditional_profile_ids = ['read']\n", CategoryInvalidConfig},
		{"unknown risk ceiling", "[profiles]\nmax_risk = 'critical'\n", CategoryInvalidProfile},
		{"mis-cased risk ceiling", "[profiles]\nmax_risk = 'High'\n", CategoryInvalidProfile},
		{"declared risk", "[profiles.dev]\nallowed_capabilities = []\nrisk = 'read'\n", CategoryInvalidConfig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertProfileError(t, root+tc.options, tc.category)
		})
	}
	for _, old := range []string{
		"filesystem.read", "filesystem.write", "search.execute", "process.observe",
		"process.manage", "process.control.external", "command.execute",
	} {
		t.Run(old, func(t *testing.T) {
			document := root + fmt.Sprintf("[profiles.dev]\nallowed_capabilities = ['files.read', '%s']\n", old)
			assertProfileError(t, document, CategoryInvalidProfile)
		})
	}
}

func assertProfileError(t *testing.T, document string, want ErrorCategory) {
	t.Helper()
	cfg, err := Decode([]byte(document), Direct)
	if category, ok := CategoryOf(err); !ok || category != want || cfg.Profile().ID() != "" {
		t.Fatalf("got %v, want %v", err, want)
	}
}
