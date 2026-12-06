package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
)

func TestNamedPolicyAccess(t *testing.T) {
	t.Parallel()
	const definitions = `
[policy.workspace]
allowed_capabilities = ['files.read', 'files.write']
[policy.no_access]
allowed_capabilities = []
[policy.defaults]
[policy.inert]
allowed_capabilities = ['files.write']
`
	root := documentWithRoot(t, t.TempDir())
	read := []capability.ID{capability.FilesRead}
	write := []capability.ID{capability.FilesWrite}
	both := []capability.ID{capability.FilesRead, capability.FilesWrite}
	for _, tc := range []struct {
		name, settings string
		want           []capability.ID
	}{
		{"default despite unattached policies", "", read},
		{"explicit read", "work.allowed_capabilities = ['files.read']\n", read},
		{"inherit", "work.policy_id = 'workspace'\n", both},
		{"replace", "work.policy_id = 'workspace'\nwork.allowed_capabilities = ['files.write']\n", write},
		{"empty override", "work.policy_id = 'workspace'\nwork.allowed_capabilities = []\n", nil},
		{"empty direct", "work.allowed_capabilities = []\n", nil},
		{"empty inherited", "work.policy_id = 'no_access'\n", nil},
		{"missing policy field", "work.policy_id = 'defaults'\n", read},
		{"inline definition", "work.policy_id = 'inline'\n[policy]\ninline = { allowed_capabilities = ['files.write'] }\n", write},
		{"known future root capability", "work.allowed_capabilities = ['search.run', 'files.read']\n", []capability.ID{capability.FilesRead, capability.SearchRun}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode([]byte(root+tc.settings+definitions), Direct)
			if err != nil {
				t.Fatal(err)
			}
			want, err := cfg.Profile().Catalog().NewSet(tc.want...)
			if err != nil {
				t.Fatal(err)
			}
			got := cfg.Files().Roots()[0].Access
			if !got.Equal(want) || !slices.Equal(got.IDs(), tc.want) {
				t.Fatalf("effective rights = %v, want %v from the profile catalog", got.IDs(), tc.want)
			}
		})
	}
}

func TestNamedPolicyRejectsInvalidConfiguration(t *testing.T) {
	t.Parallel()
	root := documentWithRoot(t, t.TempDir())
	for _, tc := range []struct{ name, settings string }{
		{"unknown reference", "work.policy_id = 'marker'\n"},
		{"unknown despite override", "work.policy_id = 'marker'\nwork.allowed_capabilities = []\n"},
		{"case-sensitive reference", "work.policy_id = 'Marker'\n[policy.marker]\n"},
		{"empty reference", "work.policy_id = ''\n"},
		{"multiple references", "work.policy_id = ['marker']\n"},
		{"invalid name", "[policy.9marker]\n"},
		{"case alias", "[policy.Marker]\n"},
		{"unknown field", "[policy.marker]\npermissions = ['write']\n"},
		{"unknown table", "[policy.marker.unknown]\n"},
		{"recursive inheritance", "[policy.marker]\npolicy_id = 'marker'\n"},
		{"duplicate table", "[policy.marker]\n[policy.marker]\n"},
		{"duplicate field", "[policy.marker]\nallowed_capabilities = ['files.read']\nallowed_capabilities = ['files.write']\n"},
		{"conflicting definitions", "[policy]\nmarker = { allowed_capabilities = [] }\n[policy.marker]\n"},
		{"duplicate reference", "work.policy_id = 'marker'\nwork.policy_id = 'marker'\n[policy.marker]\n"},
		{"duplicate root access", "work.allowed_capabilities = ['files.read']\nwork.allowed_capabilities = ['files.write']\n"},
		{"unreferenced invalid right", "[policy.marker]\nallowed_capabilities = ['marker']\n"},
		{"invalid policy field under override", "work.policy_id = 'marker'\nwork.allowed_capabilities = ['files.read']\n[policy.marker]\nallowed_capabilities = ['marker']\n"},
		{"duplicate policy rights", "[policy.marker]\nallowed_capabilities = ['files.read', 'files.read']\n"},
		{"unknown root right", "work.allowed_capabilities = ['marker']\n"},
		{"wrong case right", "work.allowed_capabilities = ['Files.read']\n"},
		{"global-only right on root", "work.allowed_capabilities = ['processes.read']\n"},
		{"global-only right on unused policy", "[policy.unused]\nallowed_capabilities = ['system.read']\n"},
		{"legacy root shorthand", "work.allowed_capabilities = ['read']\n"},
		{"legacy named-policy shorthand", "[policy.marker]\nallowed_capabilities = ['write']\n"},
		{"duplicate root rights", "work.allowed_capabilities = ['files.write', 'files.write']\n"},
		{"scalar access", "work.allowed_capabilities = 'read'\n"},
		{"non-string right", "work.allowed_capabilities = ['files.read', 1]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode([]byte(root+tc.settings), Direct)
			assertCategory(t, err, CategoryInvalidConfig)
			if strings.Contains(strings.ToLower(err.Error()), "marker") {
				t.Fatalf("error exposed config data: %v", err)
			}
		})
	}
}

func TestProcessWorkingDirectoryPolicy(t *testing.T) {
	t.Parallel()
	const definitions = "[policy.allowed]\nallow_process_working_directory=true\nfollow_symbolic_links=true\n" +
		"[policy.denied]\nallow_process_working_directory=false\n"
	root := documentWithRoot(t, t.TempDir())
	for _, tc := range []struct {
		name, settings string
		want, follow   bool
	}{
		{name: "default"},
		{name: "direct deny", settings: "work.allow_process_working_directory=false\n"},
		{name: "direct allow", settings: "work.allow_process_working_directory=true\n", want: true},
		{name: "inherit allow", settings: "work.policy_id='allowed'\n", want: true, follow: true},
		{name: "inherit deny", settings: "work.policy_id='denied'\n"},
		{name: "override allow", settings: "work.policy_id='denied'\nwork.allow_process_working_directory=true\n", want: true},
		{name: "override deny", settings: "work.policy_id='allowed'\nwork.allow_process_working_directory=false\n", follow: true},
		{name: "independent link override", settings: "work.policy_id='allowed'\nwork.follow_symbolic_links=false\n", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode([]byte(root+tc.settings+definitions), Direct)
			if err != nil {
				t.Fatal(err)
			}
			snapshot := cfg.Files().Roots()
			if snapshot[0].AllowProcessCWD != tc.want || snapshot[0].FollowSymlinks != tc.follow ||
				!slices.Equal(snapshot[0].Access.IDs(), []capability.ID{capability.FilesRead}) {
				t.Fatalf("wrong effective CWD, link or access policy: %+v", snapshot[0])
			}
			snapshot[0].AllowProcessCWD = !tc.want
			if cfg.Files().Roots()[0].AllowProcessCWD != tc.want {
				t.Fatal("caller modified the effective CWD setting")
			}
		})
	}
	for _, value := range []string{"1", "0.0", "'true'", "[true]", "{ enabled=true }"} {
		t.Run(value, func(t *testing.T) {
			for _, prefix := range []string{"work.allow_process_working_directory=", "[policy.unused]\nallow_process_working_directory=",
				"work.policy_id='selected'\nwork.allow_process_working_directory=false\n[policy.selected]\nallow_process_working_directory="} {
				_, err := Decode([]byte(root+prefix+value+"\n"), Direct)
				assertCategory(t, err, CategoryInvalidConfig)
			}
		})
	}
	for _, invalid := range []string{"work.allow_process_workdir=true\n", "[policy.unused]\nallow_process_workdir=true\n",
		"work.allow_process_working_directory=true\nwork.allow_process_working_directory=false\n", "allow_process_working_directory=true\n", "[security]\nallow_process_working_directory=true\n"} {
		_, err := Decode([]byte(root+invalid), Direct)
		assertCategory(t, err, CategoryInvalidConfig)
	}
}
