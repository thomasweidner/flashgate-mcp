package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPassiveAndSTDIOAdmitSupportedProfiles(t *testing.T) {
	for _, row := range []struct {
		name     string
		writable bool
	}{{"read", false}, {"write", true}} {
		t.Run(row.name, func(t *testing.T) {
			path, first, second := checkFixture(t, row.writable, "[audit]\nenabled = false\n")
			assertPassiveProfileCheck(t, path, 0, "ok")
			checkEmpty(t, first)
			checkEmpty(t, second)

			exit, stdout, stderr := runProfileAdmissionSTDIO(t, path)
			if exit != 0 || stderr != "" {
				t.Fatalf("STDIO exit=%d, stderr=%q", exit, stderr)
			}
			output, err := afterLegacyHandshake(stdout)
			if err != nil {
				t.Fatal(err)
			}
			reply := mcpResponses(t, output, 1)[0]
			if len(reply["result"]) == 0 || len(reply["error"]) != 0 {
				t.Fatalf("supported profile did not return a tool catalog: %s", output)
			}
		})
	}
}

func TestPassiveAndSTDIORejectUnmeasuredProfiles(t *testing.T) {
	for _, row := range []struct{ name, grants, ceiling string }{
		{"no_grants", "[]", ""},
		{"write_only", "['files.write']", ""},
		{"read_and_search", "['files.read', 'search.run']", ""},
		{"read_and_control", "['files.read', 'processes.control']", ""},
		{"read_and_control_high_risk", "['files.read', 'processes.control']", "max_risk = 'high'\n"},
		{"read_write_and_control_high_risk", "['files.read', 'files.write', 'processes.control']", "max_risk = 'high'\n"},
	} {
		t.Run(row.name, func(t *testing.T) {
			root := t.TempDir()
			files := "[files]\ndefault_root_id = 'profile_probe_root'\nprofile_probe_root.path = " + quotedConfigPath(t, root) + "\n"
			profile := "[profiles]\nbase_profile_id = 'private'\n" + row.ceiling + "[profiles.private]\nallowed_capabilities = " + row.grants + "\n"
			path := writeConfig(t, files+profile+"[audit]\nenabled = true\n")
			if report := assertPassiveProfileCheck(t, path, 6, "invalid_profile"); report.Audit != "configured" {
				t.Fatalf("profile rejection lost audit configuration status: %+v", report)
			}
			checkEmpty(t, root)
			if _, err := os.Lstat(filepath.Join(filepath.Dir(path), "audit")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("passive profile rejection touched the audit store: %v", err)
			}
			assertSTDIORejectsProfile(t, path)
		})
	}
}

func TestPassiveAndSTDIORejectInvalidProductionWireBinding(t *testing.T) {
	path, root, _ := checkFixture(t, false, "[audit]\nenabled = false\n")
	assertPassiveProfileCheck(t, path, 0, "ok")

	// This serial test damages the embedded budget for an otherwise admitted
	// profile, so both paths must go beyond recognizing its measured grants.
	original := wireBudgetManifest
	t.Cleanup(func() { wireBudgetManifest = original })
	wireBudgetManifest = "{}"
	assertPassiveProfileCheck(t, path, 6, "invalid_profile")
	assertSTDIORejectsProfile(t, path)
	checkEmpty(t, root)
}

func assertSTDIORejectsProfile(t *testing.T, path string) {
	t.Helper()
	exit, stdout, stderr := runProfileAdmissionSTDIO(t, path)
	if exit != 6 || len(stdout) != 0 || stderr != "flashgate-mcp: startup failed (invalid_profile)\n" {
		t.Fatalf("rejected profile produced exit=%d, stdout=%q, stderr=%q", exit, stdout, stderr)
	}
}

func runProfileAdmissionSTDIO(t *testing.T, path string) (int, []byte, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	deps := defaultBootstrapDependencies(path)
	request := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	exit := runMain(t.Context(), nil, &stdout, &stderr, func(ctx context.Context, _ string) error {
		return runWithIO(ctx, legacySession(request), &stdout, io.Discard, deps)
	})
	return exit, stdout.Bytes(), stderr.String()
}
