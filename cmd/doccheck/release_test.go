package main

import (
	"os"
	"strings"
	"testing"
)

func TestReleaseInstallGuideWithFuturePatch(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	guide, err := os.ReadFile("../../docs/client-setup.md")
	if err != nil {
		t.Fatal(err)
	}
	value, findings := checkReleaseDownloads(string(readme), "0.5.1", "regular")
	if len(findings) != 0 {
		t.Fatal(findings)
	}
	if findings := checkReleaseInstallGuide(string(readme), string(guide), value); len(findings) != 0 {
		t.Fatal(findings)
	}
	stale := strings.Replace(string(guide), "$archive = Read-Host 'Exact downloaded Windows archive filename'", "$archive = 'flashgate-mcp_0.5.0_windows_x64.zip'", 1)
	if findings := checkReleaseInstallGuide(string(readme), stale, value); len(findings) != 1 {
		t.Fatalf("Expected stale Windows guide to fail: %v", findings)
	}
}

func TestReleaseDownloadParity(t *testing.T) {
	const heading = "## Download and verify\n"
	const latest = "[Latest](https://github.com/thomasweidner/flashgate-mcp/releases/latest) and SHA256SUMS"
	const downloads = "https://github.com/thomasweidner/flashgate-mcp/releases/download/v0.6.1/"
	direct := heading + strings.Join([]string{
		"[Windows x64](" + downloads + "flashgate-mcp_0.6.1_windows_x64.zip)",
		"[Windows ARM64](" + downloads + "flashgate-mcp_0.6.1_windows_arm64.zip)",
		"[Linux x64](" + downloads + "flashgate-mcp_0.6.1_linux_x64.tar.gz)",
		"[Linux ARM64](" + downloads + "flashgate-mcp_0.6.1_linux_arm64.tar.gz)",
		"[Checksums](" + downloads + "SHA256SUMS)",
	}, "\n")
	for _, tt := range []struct {
		name, readme, version, channel string
		pass                           bool
	}{
		{"direct originals", direct, "0.6.1", "regular", true},
		{"future patch with unchanged docs", heading + latest, "0.6.2", "regular", true},
		{"old tagged download guidance", direct, "0.6.2", "regular", false},
		{"foreign checksum", strings.Replace(direct, downloads+"SHA256SUMS", strings.Replace(downloads, "0.6.1", "0.6.0", 1)+"SHA256SUMS", 1), "0.6.1", "regular", false},
		{"wrong Linux suffix", strings.Replace(direct, "linux_x64.tar.gz", "linux_x64.zip", 1), "0.6.1", "regular", false},
		{"wrong origin", strings.Replace(direct, "github.com", "example.invalid", 1), "0.6.1", "regular", false},
		{"prerelease retains published regular links", direct, "0.7.0-rc.1", "prerelease", true},
		{"RC cannot claim Latest regular", heading + latest, "0.7.0-rc.1", "regular", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, results := checkReleaseDownloads(tt.readme, tt.version, tt.channel)
			if (len(results) == 0) != tt.pass {
				t.Fatalf("unexpected documentation findings: %+v", results)
			}
		})
	}
}

func TestReleaseTOML(t *testing.T) {
	const good = "[files]\ndefault_root_id = 'work'\n[files.work]\npath = 'C:\\FlashGateData\\ReadOnlyRoot'\n"
	if err := checkReleaseTOML([]byte(good)); err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(good, "default_root_id", "defaultRootId", 1)
	if err := checkReleaseTOML([]byte(bad)); err == nil {
		t.Fatal("invalid configuration key accepted")
	}
}
