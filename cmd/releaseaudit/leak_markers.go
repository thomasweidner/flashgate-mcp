package main

import (
	"regexp"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type scanRule struct {
	name    string
	pattern *regexp.Regexp
}

type hostMarkers []scanRule

func scanHostMarkers(name string) (hostMarkers, error) {
	if name == "" {
		return nil, nil
	}
	var value leakContext
	if readLeakJSON(name, &value) != nil || !value.valid() {
		return nil, errLeakContext
	}
	switch runtime.GOOS {
	case "windows":
		if value.Windows == nil {
			return nil, errLeakContext
		}
	case "linux":
		wsl, err := isWSL()
		if err != nil || value.Linux == nil || (wsl && value.Windows == nil) {
			return nil, errLeakContext
		}
	default:
		return nil, errLeakContext
	}
	return value.markers(), nil
}

func markerFold(value string) string {
	return strings.Map(func(r rune) rune {
		lowest := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			lowest = min(lowest, next)
		}
		return lowest
	}, value)
}

func pathAlternatives(values []string, windows bool, mapPath func(string) string) string {
	set := make(map[string]bool)
	for _, normalized := range values {
		if mapPath != nil {
			normalized = mapPath(normalized)
		}
		if windows {
			normalized = markerFold(normalized)
		}
		set[normalized] = true
	}
	alternatives := make([]string, 0, len(set))
	for value := range set {
		quoted := regexp.QuoteMeta(value)
		if windows && mapPath == nil {
			quoted = strings.ReplaceAll(quoted, "/", `[/\\]+`)
		}
		alternatives = append(alternatives, quoted)
	}
	sort.Strings(alternatives)
	return "(?:" + strings.Join(alternatives, "|") + ")"
}

func (value leakContext) markers() hostMarkers {
	var rules hostMarkers
	add := func(name, pattern string) {
		rules = append(rules, scanRule{name: name, pattern: regexp.MustCompile(pattern)})
	}
	// Paths can be embedded between adjacent binary strings without delimiters.
	if value.Windows != nil {
		add("windows-host-path", "(?i)"+pathAlternatives(value.Windows.paths(), true, nil))
		add("windows-sync-directory", `(?i)OneDrive[ ]-[ ][^/\\\x00\r\n]+`)
		if value.Linux != nil {
			mapped := pathAlternatives(value.Windows.paths(), true, func(normalized string) string {
				drive := strings.ToLower(normalized[:1])
				return value.WSLDrives[drive] + normalized[2:]
			})
			add("wsl-host-path", "(?i)"+mapped)
		}
		rules = append(rules, contextualIdentities("windows", value.Windows, "(?i:")...)
	}
	if value.Linux != nil {
		add("linux-host-path", pathAlternatives(value.Linux.paths(), false, nil))
		rules = append(rules, contextualIdentities("linux", value.Linux, "(?:")...)
	}
	return rules
}

func contextualIdentities(platform string, host *leakHost, userCase string) hostMarkers {
	const (
		start = `(?:^|[^\pL\pM\pN_.-])`
		end   = `(?:$|[^\pL\pM\pN_.$-])`
	)
	field := func(names string) string {
		return "(?i:" + names + `|"(?:` + names + `)")\s*[:=]\s*["']?`
	}
	account := userCase + regexp.QuoteMeta(host.User) + ")"
	machine := "(?i:" + regexp.QuoteMeta(host.Host) + ")"
	hostPrefix := start + field(`host(?:name)?|computername`) + `|[/\\]{2}|@`
	if utf8.RuneCountInString(host.Host) >= 8 && !strings.EqualFold(host.Host, "localhost.localdomain") &&
		strings.ContainsAny(host.Host, "0123456789.-") {
		hostPrefix += "|" + start
	}
	return hostMarkers{
		{
			name: platform + "-host-user",
			pattern: regexp.MustCompile(start + "(?:" + field(`user(?:name)?|logname|owner`) +
				account + end + "|" + account + "@" + machine + end + ")"),
		},
		{
			name:    platform + "-host-name",
			pattern: regexp.MustCompile("(?:" + hostPrefix + ")" + machine + end),
		},
	}
}

func (markers hostMarkers) sourceName(name string) string {
	if len(markers) == 0 {
		return name
	}
	for _, rules := range [][]scanRule{markers, genericScanRules} {
		for _, rule := range rules {
			if rule.pattern.MatchString(name) {
				return "[redacted]"
			}
		}
	}
	return name
}
