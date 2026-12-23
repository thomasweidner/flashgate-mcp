package releasedocs

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/version"
)

const repository = "https://github.com/thomasweidner/flashgate-mcp"

var (
	comment  = regexp.MustCompile("(?s)<!--.*?(?:-->|$)")
	fenced   = regexp.MustCompile(`(?ms)^ {0,3}(?:\x60{3,}|~{3,})[^\n]*\n.*?^ {0,3}(?:\x60{3,}|~{3,})[ \t]*$`)
	inline   = regexp.MustCompile(`\x60[^\x60\n]*\x60`)
	banner   = regexp.MustCompile(`(?m)^> \*\*Current public release v([^* \t\n]+)\*\*[ \t]*$`)
	heading  = regexp.MustCompile("(?m)^ {0,3}#{1,6} .+$")
	download = regexp.MustCompile("^" + regexp.QuoteMeta(repository) + "/releases/download/v([^/[:space:]?#]+)/([^/[:space:]?#]+)$")
	tagLink  = regexp.MustCompile("^" + regexp.QuoteMeta(repository) + "/releases/tag/v([^/[:space:]?#]+)$")
)

// prosaicLinks projects the canonical inline links used in release navigation.
// Code examples, comments, and images cannot supply navigation.
func prosaicLinks(markdown string) []string {
	var links []string
	markdown = inline.ReplaceAllString(fenced.ReplaceAllString(markdown, ""), " ")
	for _, match := range inlineLink.FindAllStringSubmatchIndex(markdown, -1) {
		if match[0] == 0 || !strings.ContainsRune("!\\", rune(markdown[match[0]-1])) {
			links = append(links, markdown[match[2]:match[3]])
		}
	}
	return links
}

func section(markdown, title string, level int) string {
	prose := fenced.ReplaceAllStringFunc(markdown, func(block string) string { return strings.Repeat(" ", len(block)) })
	headings := heading.FindAllStringIndex(prose, -1)
	for i, span := range headings {
		line := strings.TrimSpace(prose[span[0]:span[1]])
		if line != strings.Repeat("#", level)+" "+title {
			continue
		}
		for _, next := range headings[i+1:] {
			line := strings.TrimSpace(prose[next[0]:next[1]])
			if strings.IndexByte(line, ' ') <= level {
				return markdown[span[1]:next[0]]
			}
		}
		return markdown[span[1]:]
	}
	return ""
}

// DownloadVersion checks the active download entry and returns the package
// version it identifies for the guide. Dynamic prerelease navigation can leave
// that version open because Latest is a separate regular release.
func DownloadVersion(readme, value, channel string) (string, error) {
	if _, err := version.WindowsFileVersion(value); err != nil ||
		(channel != "regular" && channel != "prerelease" && channel != "candidate") {
		return "", fmt.Errorf("a canonical version and valid release documentation channel are required")
	}
	core, _, _ := strings.Cut(value, "+")
	if channel == "regular" && strings.Contains(core, "-") {
		return "", fmt.Errorf("a SemVer prerelease cannot become the regular release")
	}
	readme = comment.ReplaceAllString(strings.ReplaceAll(readme, "\r\n", "\n"), "")
	active := section(readme, "Download and verify", 2)
	if active == "" {
		return "", fmt.Errorf("the download and verification section is missing")
	}
	advertised := ""
	banners := banner.FindAllStringSubmatch(fenced.ReplaceAllString(readme, ""), -1)
	if len(banners) > 1 {
		return "", fmt.Errorf("the current public release is stated more than once")
	}
	if len(banners) == 1 {
		advertised = banners[0][1]
		if _, err := version.WindowsFileVersion(advertised); err != nil || (channel == "regular" && advertised != value) {
			return "", fmt.Errorf("the advertised current release is invalid or differs from the regular release version")
		}
	}

	latest, listing := false, false
	var direct []string
	var tags []string
	for _, link := range prosaicLinks(active) {
		switch {
		case link == repository+"/releases/latest":
			latest = true
		case link == repository+"/releases":
			listing = true
		case strings.Contains(link, "/releases/download/"):
			direct = append(direct, link)
		case strings.Contains(link, "/releases/tag/"):
			match := tagLink.FindStringSubmatch(link)
			if match == nil {
				return "", fmt.Errorf("the active release tag link must use the official canonical URL")
			}
			tags = append(tags, match[1])
		}
	}
	linked := ""
	if len(direct) != 0 {
		seen := make(map[string]bool)
		for _, link := range direct {
			match := download.FindStringSubmatch(link)
			if match == nil {
				return "", fmt.Errorf("direct downloads must use the official canonical URL")
			}
			if linked == "" {
				linked = match[1]
			}
			name := match[2]
			if match[1] != linked || seen[name] || (name != "SHA256SUMS" &&
				!archiveName(name, linked, "windows", ".zip") && !archiveName(name, linked, "linux", ".tar.gz")) {
				return "", fmt.Errorf("unexpected or duplicate same-release download %q", name)
			}
			seen[name] = true
		}
		if len(seen) != 5 {
			return "", fmt.Errorf("direct downloads must include four platform archives and SHA256SUMS")
		}
	}
	for _, tag := range tags {
		if linked == "" {
			linked = tag
		}
		if tag != linked {
			return "", fmt.Errorf("the active entry links to different release versions")
		}
	}
	if linked != "" {
		linkedCore, _, _ := strings.Cut(linked, "+")
		if _, err := version.WindowsFileVersion(linked); err != nil ||
			(linked != value && (channel == "regular" || (channel == "prerelease" && strings.Contains(linkedCore, "-")))) ||
			(advertised != "" && linked != advertised) {
			return "", fmt.Errorf("the active release links must use the exact advertised package version")
		}
	}
	if len(direct) == 0 && ((!latest && !(listing && channel != "regular")) || !strings.Contains(active, "SHA256SUMS")) {
		return "", fmt.Errorf("link to the Latest release or the applicable release listing and explain checksum verification")
	}
	switch {
	case linked != "":
		return linked, nil
	case advertised != "":
		return advertised, nil
	case channel == "regular":
		return value, nil
	default:
		return "", nil
	}
}

func archiveName(name, value, platform, extension string) bool {
	prefix := "flashgate-mcp_" + value + "_" + platform
	return name == prefix+"_x64"+extension || name == prefix+"_arm64"+extension
}

var inlineLink = regexp.MustCompile(`\[[^]\n]+\]\(([^[:space:]()]+)\)`)
