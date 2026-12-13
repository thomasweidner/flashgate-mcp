//go:build linux

package main

import "testing"

func TestSkillCLIReportsSelectedScopeAndStatus(t *testing.T) {
	checkSkillCLISelectedScopeAndStatus(t, skillCLIProject(t))
}

func skillCLIProject(t *testing.T) string { return t.TempDir() }
