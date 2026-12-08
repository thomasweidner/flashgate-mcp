package config

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

// CheckLocalStorage requires local storage before a diagnostic opens any
// configured object. Unknown mounts and links are left uninspected.
func CheckLocalStorage(paths ...string) error { return checkLocalStorage(paths) }

func checkLocalPath(path string, local func(string) bool) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return security.ErrProtectedPath
	}
	var components []string
	for parent := path; ; parent = filepath.Dir(parent) {
		components = append(components, parent)
		if filepath.Dir(parent) == parent {
			break
		}
	}
	for index := len(components) - 1; index >= 0; index-- {
		component := components[index]
		if !local(component) {
			return security.ErrProtectedPath
		}
		info, err := os.Lstat(component)
		if errors.Is(err, os.ErrNotExist) {
			return nil // Let the shared loader classify an absent local path.
		}
		if err != nil {
			return err
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return security.ErrProtectedPath
		}
	}
	return nil
}
