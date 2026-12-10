package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

func documentWithRoot(t *testing.T, root string) string {
	t.Helper()
	value, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	return "[files]\ndefault_root_id = 'work'\nwork.path = " + string(value) + "\n"
}

func TestDecodeRequiresATrustedRoleAndCanonicalUnreferencedPolicyIDs(t *testing.T) {
	t.Parallel()
	document := documentWithRoot(t, t.TempDir())
	if _, err := Decode([]byte(document), Role("unbound")); err == nil {
		t.Fatal("a document selected its own unsupported ingress role")
	} else {
		assertCategory(t, err, CategoryUnsupportedRuntime)
	}
	for _, test := range []struct {
		id       string
		accepted bool
	}{
		{"unused-policy", false},
		{"unused_policy", true},
	} {
		body := document + "\n[policy." + test.id + "]\nallowed_capabilities = ['files.read']\n"
		_, err := Decode([]byte(body), Direct)
		if test.accepted {
			if err != nil {
				t.Fatalf("well-formed unreferenced policy rejected: %v", err)
			}
		} else {
			assertCategory(t, err, CategoryInvalidConfig)
		}
	}
}

func TestDecodeDefaultsAndValueSnapshots(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cfg, err := Decode([]byte(documentWithRoot(t, root)), Direct)
	if err != nil {
		t.Fatal(err)
	}
	f := cfg.Files()
	s := cfg.Security()
	p := cfg.Server()
	roots := f.Roots()
	if len(roots) != 1 || roots[0].ID != "work" || roots[0].Path != filepath.Clean(root) ||
		!roots[0].Access.Equal(cfg.Profile().Policy().Grants()) || roots[0].Limits != DefaultConfig().Files().Limits() || f.DefaultID() != "work" ||
		cfg.Profile().ID() != ProfileRead || s.AllowHiddenFiles() ||
		s.AllowUNCPaths() || f.Roots()[0].FollowSymlinks || cfg.Role() != Direct {
		t.Fatal("default filesystem or runtime policy drift")
	}
	if f.MaxFileSize() != defaultFileBytes || f.MaxWriteSize() != defaultFileBytes ||
		f.MaxListEntries() != 1000 || f.MaxDeleteEntries() != 1000 {
		t.Fatal("default filesystem limits drift")
	}
	if p.Name() != "flashgate" || p.Version() != "0.1.0-dev" || p.MaxMessageSize() != defaultWireBytes ||
		p.MaxArgumentSize() != 12*1024*1024 || p.MaxResponseSize() != defaultWireBytes {
		t.Fatal("default protocol settings drift")
	}
	logging := cfg.Logging()
	logging.Level = LogDebug
	endpoints := cfg.Endpoints()
	endpoints.Fallback = DirectIfAbsent
	if cfg.Logging().Level != LogOff || cfg.Endpoints().Fallback != NoFallback {
		t.Fatal("changing a snapshot changed the effective configuration")
	}
	if err := DefaultConfig().Validate(); !errors.Is(err, NewError(CategoryMissingRoot, nil)) {
		t.Fatalf("unbound default configuration was usable: %v", err)
	}
}

func TestDecodeRejectsInvalidDocuments(t *testing.T) {
	t.Parallel()
	root := documentWithRoot(t, t.TempDir())
	cases := []struct {
		name, document string
		category       ErrorCategory
	}{
		{"missing root", "[files]\ndefault_root_id = 'work'\n", CategoryMissingRoot},
		{"missing default", "[files.work]\npath = 'ignored'\n", CategoryMissingRoot},
		{"empty default", strings.Replace(root, "'work'", "''", 1), CategoryMissingRoot},
		{"unknown default", strings.Replace(root, "'work'", "'unknown'", 1), CategoryInvalidRoot},
		{"case alias default", strings.Replace(root, "'work'", "'Work'", 1), CategoryInvalidRoot},
		{"default type", strings.Replace(root, "'work'", "42", 1), CategoryInvalidConfig},
		{"empty root", documentWithRoot(t, ""), CategoryInvalidRoot},
		{"whitespace", documentWithRoot(t, "   "), CategoryInvalidRoot},
		{"relative root", documentWithRoot(t, "other"), CategoryInvalidRoot},
		{"CWD", documentWithRoot(t, "."), CategoryInvalidRoot},
		{"root type", "[files]\ndefault_root_id = 'work'\nwork.path = 42\n", CategoryInvalidConfig},
		{"duplicate root path", root + "work.path = 'x'\n", CategoryInvalidConfig},
		{"duplicate root table", root + "[files.work]\npath = 'x'\n", CategoryInvalidConfig},
		{"duplicate default", root + "default_root_id = 'work'\n", CategoryInvalidConfig},
		{"missing secondary path", root + "[files.archive]\n", CategoryInvalidRoot},
		{"relative secondary path", root + "archive.path = 'subdir'\n", CategoryInvalidRoot},
		{"unknown root policy", root + "work.read_only = true\n", CategoryInvalidConfig},
		{"unknown root table", root + "[files.work.policy]\n", CategoryInvalidConfig},
		{"legacy group", strings.Replace(root, "[files]", "[filesystem]", 1), CategoryInvalidConfig},
		{"legacy group with named roots", root + "[filesystem]\n", CategoryInvalidConfig},
		{"legacy CWD opt-in", root + "allow_cwd_root = true\n", CategoryInvalidConfig},
		{"case alias", root + "[profiles]\nbase_profile_id = 'read'\nBase_Profile_ID = 'write'\n", CategoryInvalidConfig},
		{"case alias in inline table", "files = { Default_Root_ID = \"work\" }\n", CategoryInvalidConfig},
		{"case alias in table header", "[Files]\ndefault_root_id = \"work\"\n", CategoryInvalidConfig},
		{"case collision", root + "Work.path = 'x'\n", CategoryInvalidConfig},
		{"empty unknown domain", root + "[capabilities]\n", CategoryInvalidConfig},
		{"unknown policy", root + "[security]\nadmin = true\n", CategoryInvalidConfig},
		{"unknown domain", root + "[capabilities]\nwrite = true\n", CategoryInvalidConfig},
		{"duplicate table", root + "[files]\nmax_write_size = 1\n", CategoryInvalidConfig},
		{"invalid boolean", root + "[security]\nfollow_symbolic_links = \"true\"\n", CategoryInvalidConfig},
		{"retired read-only key", root + "read_only = true\n", CategoryInvalidConfig},
		{"zero limit", root + "max_write_size = 0\n", CategoryInvalidConfig},
		{"fractional limit", root + "max_write_size = 1.0\n", CategoryInvalidConfig},
		{"negative limit", root + "[protocol]\nmax_message_size = -1\n", CategoryInvalidConfig},
		{"integer overflow", root + "[protocol]\nmax_argument_size = 9223372036854775808\n", CategoryInvalidConfig},
		{"probe limit overflow", root + "max_file_size = 9223372036854775807\n", CategoryInvalidConfig},
		{"future mode", root + "[runtime]\nmode = \"service\"\n", CategoryUnsupportedRuntime},
		{"unsupported logging target", root + "[logging]\ntarget = \"journald\"\n", CategoryInvalidConfig},
		{"unsupported level", root + "[logging]\nlevel = \"trace\"\n", CategoryInvalidConfig},
		{"unsupported format", root + "[logging]\nformat = \"yaml\"\n", CategoryInvalidConfig},
		{"record cap", root + "[logging]\nmax_record_size = 2\n", CategoryInvalidConfig},
		{"record count", root + "[logging]\nmax_records = 1000001\n", CategoryInvalidConfig},
		{"stdio endpoint", root + "[endpoints]\nwindows_pipe_name = \"pipe\"\n", CategoryInvalidConfig},
		{"invalid UTF8", root + "#\xff\n", CategoryInvalidConfig},
		{"oversized", strings.Repeat("#\n", MaxDocumentBytes), CategoryInvalidConfig},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := Decode([]byte(test.document), Direct)
			assertCategory(t, err, test.category)
		})
	}
}

func TestDecodeNamedRootDefinitions(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	archive := root + string(filepath.Separator) + "archive" + string(filepath.Separator)
	document := fmt.Sprintf("[files]\ndefault_root_id = 'work'\n[files.work]\npath = %q\n[files.a_7]\npath = %q\n", root, archive)
	cfg, err := Decode([]byte(document), Direct)
	if err != nil {
		t.Fatal(err)
	}
	read := cfg.Profile().Policy().Grants()
	want := []RootDefinition{{ID: "a_7", Path: filepath.Clean(archive), Access: read, Limits: DefaultConfig().Files().Limits()}, {ID: "work", Path: filepath.Clean(root), Access: read, Limits: DefaultConfig().Files().Limits()}}
	equal := func(a, b RootDefinition) bool {
		return a.ID == b.ID && a.Path == b.Path && a.Limits == b.Limits && a.Access.Equal(b.Access)
	}
	snapshot := cfg.Files().Roots()
	if !slices.EqualFunc(snapshot, want, equal) {
		t.Fatalf("unexpected definitions: %v", snapshot)
	}
	ids := snapshot[0].Access.IDs()
	ids[0] = capability.FilesWrite
	snapshot[0].ID, snapshot[1].Path, snapshot[1].Access = "changed", "", capability.Set{}
	if !slices.EqualFunc(cfg.Files().Roots(), want, equal) || !cfg.Files().Roots()[0].Access.Contains(capability.FilesRead) {
		t.Fatal("definition changes escaped the snapshot")
	}
	quotedPath, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "Upper", "x-y", "é", "a b", "1root", "_root", strings.Repeat("x", 65)} {
		t.Run(id, func(t *testing.T) {
			doc := documentWithRoot(t, root) + fmt.Sprintf("%q.path = %s\n", id, quotedPath)
			if _, err := Decode([]byte(doc), Direct); err == nil {
				t.Fatal("accepted an invalid root ID")
			}
		})
	}
	var bounded strings.Builder
	bounded.WriteString(documentWithRoot(t, root))
	for i := range MaxRoots - 1 {
		fmt.Fprintf(&bounded, "r%d.path = %s\n", i, quotedPath)
	}
	if cfg, err := Decode([]byte(bounded.String()), Direct); err != nil || len(cfg.Files().Roots()) != MaxRoots {
		t.Fatalf("root limit rejected: %v", err)
	}
	fmt.Fprintf(&bounded, "excess.path = %s\n", quotedPath)
	_, err = Decode([]byte(bounded.String()), Direct)
	assertCategory(t, err, CategoryInvalidConfig)
}

func TestDecodeFlatNamespaceConflicts(t *testing.T) {
	t.Parallel()
	root := documentWithRoot(t, t.TempDir())
	for _, extra := range []string{
		"[files.roots.archive]\npath = 'retired'\n",
		"[files.roots]\npath = 'reserved'\n",
		"roots = {archive = {path = 'retired'}}\n",
		"[profiles.definitions.other]\nallowed_capabilities = []\n",
		"[profiles.definitions]\nallowed_capabilities = []\n",
		"[profiles]\ndefinitions = {other = {allowed_capabilities = []}}\n",
		"[[files.other]]\npath = 'array'\n",
		"[[profiles.other]]\nallowed_capabilities = []\n",
		"[files.other]\nallowed_capabilities = []\nrights = []\n",
		"[files.other]\ngrants = []\n",
		"[files.other]\ncapabilities = []\n",
		"[profiles]\nunknown_option = true\n",
		"[profiles]\nbase_profile_id = 'read'\n[profiles.base_profile_id]\nallowed_capabilities = []\n",
		"[profiles]\nadditional_profile_ids = []\n[profiles.additional_profile_ids]\nallowed_capabilities = []\n",
		"[profiles]\nunknown = 2025-01-01\n",
	} {
		t.Run(extra, func(t *testing.T) {
			_, err := Decode([]byte(root+extra), Direct)
			assertCategory(t, err, CategoryInvalidConfig)
		})
	}
	for _, reserved := range []string{"default_id", "default_root_id", "max_file_size", "max_write_size", "max_scan_size",
		"max_result_size", "max_temp_size", "max_list_entries", "max_delete_entries"} {
		t.Run("files."+reserved, func(t *testing.T) {
			document := fmt.Sprintf("[files.work]\npath = %q\n[files.%s]\npath = %q\n", t.TempDir(), reserved, t.TempDir())
			_, err := Decode([]byte(document), Direct)
			assertCategory(t, err, CategoryInvalidConfig)
		})
	}
	for _, reserved := range []string{"active", "include", "base_profile_id", "additional_profile_ids", "max_risk"} {
		t.Run("profiles."+reserved, func(t *testing.T) {
			_, err := Decode([]byte(root+"[profiles."+reserved+"]\nallowed_capabilities = []\n"), Direct)
			assertCategory(t, err, CategoryInvalidConfig)
		})
	}
}

func TestDecodeFlatInlineDefinitions(t *testing.T) {
	t.Parallel()
	document := fmt.Sprintf("files = {default_root_id = 'work', work = {path = %q, allowed_capabilities = []}}\n"+
		"profiles = {base_profile_id = 'custom', additional_profile_ids = ['read'], custom = {allowed_capabilities = ['files.write']}}\n", t.TempDir())
	cfg, err := Decode([]byte(document), Direct)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Profile().ID() != "custom" || !cfg.Profile().Policy().Grants().Contains(capability.FilesWrite) ||
		len(cfg.Files().Roots()[0].Access.IDs()) != 0 {
		t.Fatal("inline tables did not preserve profile composition and explicit empty access")
	}
}

func TestDecodePublicIdentifierCutover(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	settings := []struct {
		scope, old, current, value string
	}{
		{"files", "default_id", "default_root_id", "'work'"},
		{"files.work", "policy", "policy_id", "'shared'"},
		{"files.work", "access", "allowed_capabilities", "[]"},
		{"files.work", "excluded", "excluded_paths", "[]"},
		{"files.work", "allow_process_cwd", "allow_process_working_directory", "false"},
		{"files.work", "follow_symlinks", "follow_symbolic_links", "false"},
		{"files.work", "allow_extensionless", "allow_files_without_extension", "true"},
		{"policy.shared", "access", "allowed_capabilities", "['files.read']"},
		{"policy.shared", "excluded", "excluded_paths", "['private']"},
		{"policy.shared", "allow_process_cwd", "allow_process_working_directory", "true"},
		{"policy.shared", "follow_symlinks", "follow_symbolic_links", "true"},
		{"policy.shared", "allow_extensionless", "allow_files_without_extension", "false"},
		{"profiles", "active", "base_profile_id", "'read'"},
		{"profiles", "include", "additional_profile_ids", "['changes']"},
		{"profiles.changes", "grants", "allowed_capabilities", "['files.write']"},
		{"logging", "sink", "target", "'stderr'"},
	}
	document := func(change int, mixed bool) []byte {
		var config strings.Builder
		var scope string
		for i, setting := range settings {
			if setting.scope != scope {
				scope = setting.scope
				fmt.Fprintf(&config, "[%s]\n", scope)
				if scope == "files.work" {
					fmt.Fprintf(&config, "path = %q\n", root)
				}
			}
			if i != change || mixed {
				fmt.Fprintf(&config, "%s = %s\n", setting.current, setting.value)
			}
			if i == change {
				fmt.Fprintf(&config, "%s = %s\n", setting.old, setting.value)
			}
		}
		return []byte(config.String())
	}
	cfg, err := Decode(document(-1, false), Direct)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Files().DefaultID() != "work" || len(cfg.Files().Roots()[0].Access.IDs()) != 0 ||
		cfg.Profile().ID() != ProfileRead || !cfg.Profile().Policy().Grants().Contains(capability.FilesWrite) ||
		cfg.Logging().Sink != LogStderr {
		t.Fatal("cutover changed root, explicit empty access, profile composition or logging semantics")
	}
	for i, setting := range settings {
		t.Run(setting.scope+"."+setting.old, func(t *testing.T) {
			for _, mixed := range []bool{false, true} {
				_, err := Decode(document(i, mixed), Direct)
				assertCategory(t, err, CategoryInvalidConfig)
			}
		})
	}
}

func TestPublicTOMLKeySpelling(t *testing.T) {
	snakeCase := regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	seen := make(map[reflect.Type]bool)
	var check func(reflect.Type)
	check = func(typ reflect.Type) {
		if seen[typ] {
			return
		}
		seen[typ] = true
		switch typ.Kind() {
		case reflect.Pointer, reflect.Map, reflect.Slice:
			check(typ.Elem())
		case reflect.Struct:
			for i := range typ.NumField() {
				field := typ.Field(i)
				name, _, _ := strings.Cut(field.Tag.Get("toml"), ",")
				if name != "" && name != "-" && !snakeCase.MatchString(name) {
					t.Errorf("%s.%s declares noncanonical TOML key %q", typ.Name(), field.Name, name)
				}
				check(field.Type)
			}
		}
	}
	check(reflect.TypeFor[settings]())
}

func TestCanonicalTOMLKeysInCollections(t *testing.T) {
	t.Parallel()
	for _, document := range []string{
		`groups = [[{ item = { leaf = [{ key = "value" }] } }]]`,
		"[[groups]]\nitems = [{ nested.key = true }]\n",
		`items = [{ "quoted_key" = [{ inner = 1 }] }]`,
	} {
		if err := checkTOMLKeys([]byte(document)); err != nil {
			t.Errorf("canonical collection rejected: %v", err)
		}
	}
	for _, document := range []string{
		`groups = [[{ item = { leaf = [{ Key = "value" }] } }]]`,
		"[[groups]]\nitems = [{ nested.Key = true }]\n",
		`items = [{ "quoted_key" = [{ inner = 1, Inner = 2 }] }]`,
	} {
		if err := checkTOMLKeys([]byte(document)); err == nil {
			t.Error("case alias in a collection was accepted")
		}
	}
}

func TestDecodeManagedEndpointPolicy(t *testing.T) {
	t.Parallel()
	document := documentWithRoot(t, t.TempDir()) + "[runtime]\nmode = \"auto\"\n[endpoints]\n" +
		"windows_pipe_name = \"FlashGate.local\"\nlinux_socket_path = \"/run/flashgate.sock\"\n" +
		"fallback = \"direct-if-absent\"\nconnect_timeout_ms = 123\n"
	cfg, err := Decode([]byte(document), Auto)
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.Endpoints()
	if cfg.Role() != Auto || got.WindowsPipeName != "FlashGate.local" || got.LinuxSocketPath != "/run/flashgate.sock" ||
		got.Fallback != DirectIfAbsent || got.ConnectTimeout != 123*time.Millisecond || got.IPCVersion != 1 {
		t.Fatalf("managed configuration was not preserved: %+v", got)
	}
	_, err = Decode([]byte(document), Direct)
	assertCategory(t, err, CategoryUnsupportedRuntime)
	for _, entry := range []string{
		"windows_pipe_name = \"remote/name\"",
		"linux_socket_path = \"/run/../unsafe.sock\"",
		"linux_socket_path = \"relative.sock\"",
		"fallback = \"direct-if-absent\"",
		"connect_timeout_ms = 3600001",
		"request_timeout_ms = 0",
		"shutdown_timeout_ms = -1",
		"ipc_version = 2",
		"max_frame_size = 67108865",
	} {
		_, err = Decode([]byte(documentWithRoot(t, t.TempDir())+"[endpoints]\n"+entry+"\n"), Proxy)
		assertCategory(t, err, CategoryInvalidConfig)
	}
}

func TestManagedEndpointRejectsReservedNamesAndBoundsThePipeName(t *testing.T) {
	base := documentWithRoot(t, t.TempDir()) + "[endpoints]\n"
	for _, test := range []struct {
		name, pipe string
		valid      bool
	}{
		{"current object", ".", false},
		{"parent object", "..", false},
		{"one byte beyond the limit", strings.Repeat("a", 129), false},
		{"exact limit", strings.Repeat("a", 128), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg, err := Decode([]byte(base+fmt.Sprintf("windows_pipe_name = %q\n", test.pipe)), Proxy)
			if test.valid {
				if err != nil || cfg.Endpoints().WindowsPipeName != test.pipe {
					t.Fatalf("valid local endpoint was not preserved: %v", err)
				}
				return
			}
			assertCategory(t, err, CategoryInvalidConfig)
			if cfg.Endpoints().WindowsPipeName != "" {
				t.Fatal("an unusable named pipe escaped configuration validation")
			}
		})
	}
}

func TestLoadUsesExactlyTheTrustedOverride(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "server.toml")
	document := documentWithRoot(t, root) + "[profiles]\nbase_profile_id = 'write'\n"
	testconfig.Write(t, path, []byte(document))
	t.Setenv("MCP_ROOT", "/legacy")
	t.Setenv("MCP_READ_ONLY", "false")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	cfg, err := Load(Source{Role: Direct, Path: path})
	if err != nil || cfg.Files().Roots()[0].Path != filepath.Clean(root) || cfg.Profile().ID() != ProfileWrite {
		t.Fatalf("explicit TOML source was not honored: %v", err)
	}
	_, err = Load(Source{Role: Direct, Path: filepath.Join(filepath.Dir(path), "absent.toml")})
	assertCategory(t, err, CategoryMissingConfig)
	for _, path := range []string{"relative.toml", filepath.Dir(path), filepath.Dir(path) + string(filepath.Separator) + ".." + string(filepath.Separator) + "other.toml"} {
		_, err := Load(Source{Role: Direct, Path: path})
		assertCategory(t, err, CategoryUntrustedConfig)
	}
	_, err = Load(Source{Role: "http", Path: path})
	assertCategory(t, err, CategoryUnsupportedRuntime)
	after, err := os.ReadFile(path)
	if err != nil || string(after) != document {
		t.Fatal("loading changed the source file")
	}
}

func TestLoadRejectsUnprovedSourceSelection(t *testing.T) {
	t.Parallel()

	t.Run("default lookup failed", func(t *testing.T) {
		lookupErr := errors.New("configuration directory unavailable")
		_, err := load(Source{Role: Direct}, func(role Role) (string, error) {
			if role != Direct {
				t.Fatalf("default source role = %q, want %q", role, Direct)
			}
			return "", lookupErr
		})
		assertCategory(t, err, CategoryUntrustedConfig)
		if !errors.Is(err, lookupErr) {
			t.Fatalf("load error = %v, want underlying lookup failure", err)
		}
	})
	t.Run("explicit path without local identity", func(t *testing.T) {
		_, err := load(Source{Role: Direct, Path: "relative.toml", LocalStorageOnly: true}, func(Role) (string, error) {
			t.Fatal("an explicit source must not fall back to the default")
			return "", nil
		})
		assertCategory(t, err, CategoryUntrustedConfig)
	})
}

func TestProtectDataRootsRefusesPartialBindingWhenRootMoves(t *testing.T) {
	t.Parallel()
	first, second := t.TempDir(), t.TempDir()
	secondPath, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "server.toml")
	document := documentWithRoot(t, first) + "second.path = " + string(secondPath) + "\n"
	testconfig.Write(t, path, []byte(document))
	cfg, err := Load(Source{Role: Direct, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	guards := make([]*security.PathGuard, 0, 2)
	for _, root := range []string{first, second} {
		guard, err := security.NewPathGuard(root)
		if err != nil {
			t.Fatal(err)
		}
		guards = append(guards, guard)
	}
	moved := filepath.Join(filepath.Dir(second), "moved")
	if err := os.Rename(second, moved); err != nil {
		t.Fatal(err)
	}
	bindings, err := cfg.ProtectDataRoots(guards)
	if bindings != nil || !errors.Is(err, security.ErrProtectedPath) {
		t.Errorf("bindings after root moved = %v, %v, want no bindings and protected path", bindings, err)
	}
	if err := os.Rename(moved, second); err != nil {
		t.Fatal(err)
	}
	bindings, err = cfg.ProtectDataRoots(guards)
	if len(bindings) != len(guards) || err != nil {
		t.Fatalf("bindings after root restoration = %v, %v", bindings, err)
	}
	for i, binding := range bindings {
		if binding.Guard() != guards[i] {
			t.Errorf("binding %d has a different guard", i)
		}
		if err := binding.ValidateRoot(); err != nil {
			t.Errorf("binding %d after root restoration: %v", i, err)
		}
	}
}

func TestProtectDataRootsRefusesAuditStoreContainingActiveConfig(t *testing.T) {
	t.Parallel()
	configDir := t.TempDir()
	auditPath, err := json.Marshal(configDir)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(configDir, "server.toml")
	document := documentWithRoot(t, root) + "[audit]\nstore_path = " + string(auditPath) + "\n"
	testconfig.Write(t, path, []byte(document))
	cfg, err := Load(Source{Role: Direct, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	bindings, err := cfg.ProtectDataRoots([]*security.PathGuard{guard})
	if bindings != nil || !errors.Is(err, security.ErrProtectedPath) {
		t.Errorf("overlapping audit store returned bindings = %v, %v, want no bindings and protected path", bindings, err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || string(saved) != document {
		t.Fatalf("configuration changed when audit reservation was rejected: %v", err)
	}
}

func TestDefaultConfigSourceProtectionBindsOverlappingAndSeparateRoots(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	homeConfig := filepath.Join(base, ".flashgate")
	dataRoot := filepath.Join(base, "data")
	for _, dir := range []string{homeConfig, dataRoot} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(homeConfig, defaultFileName)
	resolve := func(role Role) (string, error) {
		if role != Direct {
			t.Fatal("incorrect default source role")
		}
		return path, nil
	}
	for _, test := range []struct {
		root string
		want error
	}{
		{base, nil},
		{dataRoot, nil},
	} {
		testconfig.Write(t, path, []byte(documentWithRoot(t, test.root)))
		cfg, err := load(Source{Role: Direct}, resolve)
		if err != nil {
			t.Fatal(err)
		}
		guard, err := security.NewPathGuard(cfg.Files().Roots()[0].Path)
		if err != nil {
			t.Fatal(err)
		}
		if _, got := cfg.ProtectDataRoots([]*security.PathGuard{guard}); !errors.Is(got, test.want) {
			t.Errorf("default source isolation = %v, want %v", got, test.want)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal("removing the default configuration fixture failed")
		}
	}
}

func TestSourceIdentityChangeDeniesDataRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), defaultFileName)
	document := []byte(documentWithRoot(t, root))
	testconfig.Write(t, source, document)
	cfg, err := Load(Source{Role: Direct, Path: source})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(source, filepath.Join(root, "moved.toml")); err != nil {
		t.Fatal(err)
	}
	testconfig.Write(t, source, document)
	guard, err := security.NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.ProtectDataRoots([]*security.PathGuard{guard}); !errors.Is(err, security.ErrProtectedPath) {
		t.Fatalf("replacement source did not cause a safe denial: %v", err)
	}
}

func TestDataRootRejectsUnprovableSourceIdentity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), defaultFileName)
	document := []byte(documentWithRoot(t, root))
	testconfig.Write(t, source, document)
	guard, err := security.NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(Source{Role: Direct, Path: source})
	if err != nil {
		t.Fatal(err)
	}
	unbound := cfg
	unbound.sourceInfo = nil
	if _, err := unbound.ProtectDataRoots([]*security.PathGuard{guard}); !errors.Is(err, security.ErrProtectedPath) {
		t.Fatalf("unbound source identity did not cause a safe denial: %v", err)
	}
	if err := os.Rename(source, source+".moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.ProtectDataRoots([]*security.PathGuard{guard}); !errors.Is(err, security.ErrProtectedPath) {
		t.Fatalf("missing source did not cause a safe denial: %v", err)
	}
}

func TestLinkedSourceStillAppliesDocumentSizeLimit(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	path := filepath.Join(base, "source.toml")
	testconfig.Write(t, path, []byte(strings.Repeat("#\n", MaxDocumentBytes)))
	_, err := Load(Source{Role: Direct, Path: path})
	assertCategory(t, err, CategoryInvalidConfig)
	if err := os.Link(path, filepath.Join(base, "hardlink.toml")); err != nil {
		t.Fatal(err)
	}
	_, err = Load(Source{Role: Direct, Path: path})
	assertCategory(t, err, CategoryInvalidConfig)
}

func TestLoadRejectsSymlinkParentsAndLeaves(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "trusted")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "config.toml")
	testconfig.Write(t, file, []byte(documentWithRoot(t, dir)))
	for _, tc := range []struct{ target, link, child string }{
		{file, filepath.Join(base, "leaf.toml"), ""},
		{dir, filepath.Join(base, "parent"), "config.toml"},
	} {
		if err := os.Symlink(tc.target, tc.link); err != nil {
			t.Skip("native symlink creation is unavailable")
		}
		_, err := Load(Source{Role: Direct, Path: filepath.Join(tc.link, tc.child)})
		assertCategory(t, err, CategoryUntrustedConfig)
	}
}

func TestDefaultPathUsesOSIdentity(t *testing.T) {
	fake := t.TempDir()
	t.Setenv("HOME", fake)
	t.Setenv("USERPROFILE", fake)
	t.Setenv("ProgramData", fake)
	for _, role := range []Role{Direct, Proxy, Auto, UserHost, SystemService} {
		path, err := defaultPath(role)
		if err != nil || !filepath.IsAbs(path) || filepath.Base(path) != defaultFileName || strings.HasPrefix(path, fake) {
			t.Fatalf("role %s used an untrusted default: %v", role, err)
		}
	}
}

func TestConfigErrorSupportsErrorsIsAndAs(t *testing.T) {
	t.Parallel()
	cause := errors.New("private path")
	err := NewError(CategoryInvalidRoot, cause)
	var categorized *ConfigError
	if !errors.Is(err, cause) || !errors.Is(err, NewError(CategoryInvalidRoot, nil)) ||
		!errors.As(err, &categorized) || err.Error() != string(CategoryInvalidRoot) {
		t.Fatalf("configuration error contract drifted: %v", err)
	}
}

func assertCategory(t *testing.T, err error, expected ErrorCategory) {
	t.Helper()
	if got, ok := CategoryOf(err); !ok || got != expected {
		t.Fatalf("wanted %s, got %v", expected, err)
	}
}

func TestBindEffectiveProfileRejectsInvalidTrustedInputs(t *testing.T) {
	t.Parallel()

	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		id      ProfileID
		catalog capability.Catalog
		ceiling capability.Risk
		grants  []capability.ID
		want    error
	}{
		{"invalid profile id", "Invalid", catalog, capability.RiskRead, []capability.ID{capability.FilesRead}, nil},
		{"unbound catalog", ProfileRead, capability.Catalog{}, capability.RiskRead, nil, capability.ErrInvalidCatalog},
		{"unknown capability", ProfileRead, catalog, capability.RiskRead, []capability.ID{"files.unknown"}, capability.ErrUnknownID},
		{"duplicate grant", ProfileRead, catalog, capability.RiskRead, []capability.ID{capability.FilesRead, capability.FilesRead}, capability.ErrDuplicateID},
		{"invalid risk ceiling", ProfileRead, catalog, 0, []capability.ID{capability.FilesRead}, capability.ErrInvalidRisk},
	} {
		t.Run(test.name, func(t *testing.T) {
			profile, err := BindEffectiveProfile(test.id, test.catalog, test.ceiling, test.grants...)
			if err == nil || test.want != nil && !errors.Is(err, test.want) ||
				profile.ID() != "" || len(profile.Policy().Grants().IDs()) != 0 {
				t.Fatalf("invalid trusted binding returned profile %q, grants %v, error %v",
					profile.ID(), profile.Policy().Grants().IDs(), err)
			}
		})
	}
	profile, err := BindEffectiveProfile("owner", catalog, capability.RiskRead, capability.FilesWrite, capability.FilesRead)
	if err != nil || profile.ID() != "owner" || profile.Policy().Ceiling() != capability.RiskRead ||
		!slices.Equal(profile.Policy().Grants().IDs(), []capability.ID{capability.FilesRead, capability.FilesWrite}) {
		t.Fatalf("valid trusted binding returned profile %q, grants %v, error %v",
			profile.ID(), profile.Policy().Grants().IDs(), err)
	}
}
