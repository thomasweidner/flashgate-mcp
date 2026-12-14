//go:build windows

package main

import (
	"path/filepath"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/configfixture"
)

func TestSkillCLIReportsSelectedScopeAndStatus(t *testing.T) {
	checkSkillCLISelectedScopeAndStatus(t, skillCLIProject(t))
}

func skillCLIProject(t *testing.T) string {
	t.Helper()
	project := filepath.Join(t.TempDir(), "project")
	if err := configfixture.Mkdir(project); err != nil {
		t.Fatal(err)
	}
	return project
}
