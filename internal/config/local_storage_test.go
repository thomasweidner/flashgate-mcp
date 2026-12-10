package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func TestDiagnosticStorageChecksParentBeforeLeaf(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "unproved")
	path := filepath.Join(parent, "unopened.toml")
	var visited []string
	err := checkLocalPath(path, func(component string) bool {
		visited = append(visited, component)
		return component != parent
	})
	if !errors.Is(err, security.ErrProtectedPath) || len(visited) == 0 || visited[len(visited)-1] != parent {
		t.Fatalf("diagnostic crossed an unproved component: %v (%v)", visited, err)
	}
	if err := CheckLocalStorage(filepath.Join(root, "absent.toml")); err != nil {
		t.Fatalf("an absent local config should reach the shared loader: %v", err)
	}
}

func TestDiagnosticStorageRequiresCanonicalAbsolutePathsBeforeProbing(t *testing.T) {
	root := t.TempDir()
	for _, test := range []struct{ name, path string }{
		{"relative", "settings.toml"},
		{"unclean absolute", root + string(os.PathSeparator) + "." + string(os.PathSeparator) + "settings.toml"},
	} {
		t.Run(test.name, func(t *testing.T) {
			probes := 0
			err := checkLocalPath(test.path, func(string) bool { probes++; return true })
			if !errors.Is(err, security.ErrProtectedPath) || probes != 0 {
				t.Fatalf("unbound storage path reached %d native probes: %v", probes, err)
			}
		})
	}
}
