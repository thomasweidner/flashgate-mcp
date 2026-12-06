package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

func configDocument(t testing.TB, root, settings string) string {
	t.Helper()
	return "[files]\ndefault_root_id = 'work'\nwork.path = " + quotedConfigPath(t, root) + "\n" + settings
}

func quotedConfigPath(t testing.TB, root string) string {
	t.Helper()
	encoded, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func writeConfig(t testing.TB, document string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "flashgate_config.toml")
	testconfig.Write(t, path, []byte(document))
	return path
}

func decodeTestConfig(t testing.TB, settings string) config.Config {
	t.Helper()
	cfg, err := config.Decode([]byte(configDocument(t, t.TempDir(), settings)), config.Direct)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func profileSettings(readOnly bool) string {
	if readOnly {
		return ""
	}
	return "[profiles]\nbase_profile_id = 'write'\n"
}

func testRootRegistry(t *testing.T, root string, limits fs.Limits) *roots.Registry {
	t.Helper()
	registry, _ := testRootProfile(t, root, limits, false)
	return registry
}

func testRootProfile(t testing.TB, root string, limits fs.Limits, readOnly bool) (*roots.Registry, config.EffectiveProfile) {
	t.Helper()
	settings := fmt.Sprintf("work.allowed_capabilities = ['files.read', 'files.write']\nmax_file_size = %d\nmax_write_size = %d\nmax_scan_size = %d\nmax_result_size = %d\nmax_temp_size = %d\nmax_list_entries = %d\nmax_delete_entries = %d\n", limits.MaxFileSize, limits.MaxWriteSize, limits.MaxScanSize, limits.MaxResultSize, limits.MaxTempSize, limits.MaxListEntries, limits.MaxDeleteEntries)
	path := writeConfig(t, configDocument(t, root, settings+profileSettings(readOnly)))
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := roots.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return registry, cfg.Profile()
}
