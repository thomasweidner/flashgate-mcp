package releasedocs

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	windowsArchive = regexp.MustCompile("^\\$archive = ['\"]([^'\"]+)['\"]$")
	linuxArchive   = regexp.MustCompile("^archive=['\"]([^'\"]+)['\"]$")
	fixedVersion   = regexp.MustCompile(`(?i)flashgate(?:-mcp)?[_ ]v?([0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*)`)
)

type quickstart struct {
	name, language, extension string
	pinned                    *regexp.Regexp
	input                     string
	selection, checks         []string
}

var quickstarts = []quickstart{
	{
		name: "Windows", language: "powershell", extension: ".zip", pinned: windowsArchive,
		input: "$archive = Read-Host ",
		selection: []string{
			"$archive -cnotmatch '^flashgate-mcp_([0-9A-Za-z.+-]+)_windows_(x64|arm64)\\.zip$'",
			"$version = $Matches[1]",
		},
		checks: []string{
			"Get-Content -LiteralPath 'SHA256SUMS'",
			"if ($Matches[2] -ceq $archive) { $Matches[1] }",
			"if ($records.Count -ne 1) { throw ",
			"$zip = (Get-Item -LiteralPath $archive).FullName",
			"$actual = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()",
			"if ($actual -cne $records[0]) { throw ",
			"Expand-Archive -LiteralPath $zip -DestinationPath $destination",
			"$folder = [IO.Path]::GetFileNameWithoutExtension($archive)",
			"Join-Path (Join-Path $destination $folder) 'flashgate-mcp.exe'",
			"$reported = & $binary --version",
			"$reported -cne \"flashgate-mcp $version\") {\nthrow ",
		},
	},
	{
		name: "Linux", language: "sh", extension: ".tar.gz", pinned: linuxArchive,
		input: "IFS= read -r archive || fail ",
		selection: []string{
			"grep -Eq '^flashgate-mcp_[0-9A-Za-z.+-]+_linux_(x64|arm64)\\.tar\\.gz$' ||\nfail ",
			"version=${archive#flashgate-mcp_}",
			"version=${version%_linux_*}",
		},
		checks: []string{
			"expected=$(awk -v archive=\"$archive\" '",
			"if (name == archive) { count++; selected = hash }",
			"if (malformed || count != 1",
			"' SHA256SUMS) || fail ",
			"\"$expected\" \"$archive\" | sha256sum --check --strict --status ||\nfail ",
			"tar -xzf \"$archive\" -C \"$destination\"",
			"binary=\"$destination/${archive%.tar.gz}/flashgate-mcp\"",
			"reported=$(\"$binary\" --version) || fail ",
			"[ \"$reported\" = \"flashgate-mcp $version\" ] ||\nfail ",
		},
	},
}

// CheckQuickstart checks the executable examples linked from the public entry.
// The examples follow the maintained shell and PowerShell recipe: select a
// platform archive, verify its own checksum, then extract and check its version.
func CheckQuickstart(readme, guide, value string) []error {
	readme = comment.ReplaceAllString(strings.ReplaceAll(readme, "\r\n", "\n"), "")
	guide = comment.ReplaceAllString(strings.ReplaceAll(guide, "\r\n", "\n"), "")
	links := prosaicLinks(readme)
	var failures []error
	for _, platform := range quickstarts {
		name := strings.ToLower(platform.name)
		link := "docs/client-setup.md#" + name + "-verification-and-extraction"
		body := section(guide, platform.name+" verification and extraction", 3)
		script := executableBlock(body, platform.language)
		if !slices.Contains(links, link) || !platform.check(body, script, name, value) {
			failures = append(failures, fmt.Errorf("%s verification and extraction must check the selected same-release archive, its checksum and executable version", platform.name))
		}
	}
	return failures
}

func executableBlock(body, language string) string {
	fence := "\x60\x60\x60"
	_, script, ok := strings.Cut(body, "\n"+fence+language+"\n")
	if !ok {
		return ""
	}
	script, after, ok := strings.Cut(script, "\n"+fence)
	if !ok || (len(after) != 0 && after[0] != '\n') || strings.Contains(after, "\n"+fence+language+"\n") {
		return ""
	}
	return script
}

func (q quickstart) check(body, script, platform, value string) bool {
	for _, match := range fixedVersion.FindAllStringSubmatch(body, -1) {
		if strings.TrimRight(match[1], ".") != value {
			return false
		}
	}
	var commands []string
	for line := range strings.SplitSeq(script, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			commands = append(commands, line)
		}
	}
	for i, line := range commands {
		tail := strings.Join(commands[i+1:], "\n")
		if strings.HasPrefix(line, q.input) {
			return q.verifySelected(tail, value, false)
		}
		if match := q.pinned.FindStringSubmatch(line); match != nil {
			return value != "" && archiveName(match[1], value, platform, q.extension) && q.verifySelected(tail, value, true)
		}
	}
	return false
}

func (q quickstart) verifySelected(script, value string, pinned bool) bool {
	if pinned {
		// An explicit archive may still derive its version from its filename,
		// or may compare the executable directly against that same version.
		exact := slices.Clone(q.checks)
		last := len(exact) - 1
		exact[last] = strings.ReplaceAll(exact[last], "$version", value)
		if ordered(script, exact) {
			return true
		}
	}
	return ordered(script, slices.Concat(q.selection, q.checks))
}

func ordered(script string, steps []string) bool {
	for _, step := range steps {
		_, rest, found := strings.Cut(script, step)
		if !found {
			return false
		}
		script = rest
	}
	return true
}
