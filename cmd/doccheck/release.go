package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/releasedocs"
)

type documentationRelease struct {
	Version   string            `json:"version"`
	Channel   string            `json:"channel"`
	Commit    string            `json:"sourceCommit"`
	Tree      string            `json:"sourceTree"`
	Documents map[string]string `json:"documents"`
}

func releaseDocumentation(root, value, channel string, extra []string) (*documentationRelease, []finding) {
	fail := func(detail string) (*documentationRelease, []finding) {
		return nil, []finding{{Rule: "RELEASE_DOCUMENTATION", Detail: detail}}
	}
	git := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0")
		return cmd.Output()
	}
	status, statusErr := git("status", "--porcelain=v1", "--untracked-files=all")
	commit, commitErr := git("rev-parse", "HEAD")
	tree, treeErr := git("rev-parse", "HEAD^{tree}")
	sourceVersion, versionErr := git("show", "HEAD:VERSION")
	if statusErr != nil || len(status) != 0 || commitErr != nil || treeErr != nil ||
		versionErr != nil || strings.TrimSpace(string(sourceVersion)) != value {
		return fail("Release documentation requires the exact clean freeze and its VERSION.")
	}
	readme, err := readDocument(filepath.Join(root, "README.md"))
	if err != nil {
		return fail("Cannot read the release download guidance.")
	}
	release := &documentationRelease{
		Version: value, Channel: channel,
		Commit: strings.TrimSpace(string(commit)), Tree: strings.TrimSpace(string(tree)),
	}
	guideVersion, findings := checkReleaseDownloads(string(readme), value, channel)
	guide, err := readDocument(filepath.Join(root, "docs", "client-setup.md"))
	if err != nil {
		return fail("Cannot read the linked release installation guide.")
	}
	findings = append(findings, checkReleaseInstallGuide(string(readme), string(guide), guideVersion)...)
	release.Documents = make(map[string]string)
	documents := []string{"README.md", "CHANGELOG.md", "docs/client-setup.md",
		"docs/configuration.md", "docs/adr/product-metadata.md", "docs/protocol.md",
		"docs/tools.md", "docs/migration.md", "docs/prerelease-publication.md", "docs/build-metadata.md", "SECURITY.md"}
	for _, name := range extra {
		if !strings.HasPrefix(name, "docs/") || !strings.HasSuffix(name, ".md") || name != path.Clean(name) || !validName(name) {
			return fail("Additional release documents must be canonical Markdown paths under docs/.")
		}
		documents = append(documents, name)
	}
	for _, name := range documents {
		data, err := git("show", "HEAD:"+name)
		if err != nil || len(data) == 0 {
			findings = append(findings, finding{Path: name, Rule: "RELEASE_DOCUMENTATION", Detail: "Cannot bind the tagged release document."})
			continue
		}
		hash := sha256.Sum256(data)
		release.Documents[name] = hex.EncodeToString(hash[:])
	}
	for _, block := range readmeTOML.FindAllSubmatch(readme, -1) {
		if err := checkReleaseTOML(block[1]); err != nil {
			findings = append(findings, finding{Path: "README.md", Rule: "RELEASE_TOML", Detail: "The data-root example fails the production STDIO configuration parser."})
		}
	}
	return release, findings
}

func checkReleaseInstallGuide(readme, guide, value string) []finding {
	var findings []finding
	for _, err := range releasedocs.CheckQuickstart(readme, guide, value) {
		findings = append(findings, finding{Path: "docs/client-setup.md", Rule: "RELEASE_INSTALL_PARITY", Detail: err.Error()})
	}
	return findings
}

var readmeTOML = regexp.MustCompile("(?ms)^" + "```toml[ \t]*\r?\n(.*?)^" + "```[ \t]*\r?$")
var windowsExampleRoot = regexp.MustCompile(`^[A-Za-z]:\\[^<>:"|?*]+$`)

func checkReleaseTOML(document []byte) error {
	var example map[string]any
	if err := toml.Unmarshal(document, &example); err != nil {
		return err
	}
	roots, _ := example["files"].(map[string]any)
	translated := false
	for _, entry := range roots {
		root, _ := entry.(map[string]any)
		source, _ := root["path"].(string)
		switch {
		case runtime.GOOS != "windows" && windowsExampleRoot.MatchString(source):
			// Decode checks path syntax for the host. Project a Windows example
			// to an equivalent absolute path for this schema-only check.
			root["path"] = strings.ReplaceAll(source[2:], "\\", "/")
			translated = true
		case runtime.GOOS == "windows" && strings.HasPrefix(source, "/") && path.Clean(source) == source:
			root["path"] = "C:" + strings.ReplaceAll(source, "/", "\\")
			translated = true
		}
	}
	if translated {
		var err error
		document, err = toml.Marshal(example)
		if err != nil {
			return err
		}
	}
	_, err := config.Decode(document, config.Direct)
	return err
}

func checkReleaseDownloads(readme, value, channel string) (string, []finding) {
	guideVersion, err := releasedocs.DownloadVersion(readme, value, channel)
	if err != nil {
		return "", []finding{{Path: "README.md", Rule: "RELEASE_DOWNLOAD_PARITY", Detail: err.Error()}}
	}
	return guideVersion, nil
}
