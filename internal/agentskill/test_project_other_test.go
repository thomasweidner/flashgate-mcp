//go:build !windows

package agentskill

import (
	"os"
	"testing"
)

func privateTestProject(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func readonlyTestDirectory(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0o500); err != nil {
		t.Fatal(err)
	}
}
