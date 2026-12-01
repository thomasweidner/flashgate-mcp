package main

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	securityPolicyPath = "SECURITY.md"
	repoSecurityURL    = "https://github.com/thomasweidner/flashgate-mcp/security/"
	publicPolicyURL    = repoSecurityURL + "policy"
	policyAcceptance   = "**BL-173 acceptance.**"
	policyContract     = "docs/planning/implementation-contract.md#bl-173-public-security-policy"
)

// Policy clauses have a closed grammar. A directive consumes the entire
// sentence, with an exact action and, where required, a closed list of objects.
type policyClause struct {
	head    string
	objects []string
	tail    string
	join    string
}

func policyAction(head string, objects ...string) policyClause {
	return policyClause{head: head, objects: objects}
}

var policyConsumers = []struct {
	id      string
	clauses []policyClause
}{
	{"BL-170", []policyClause{
		{head: "reconcile public policy scope with evidence of", objects: []string{"actual security boundaries", "residual risks"}, tail: "in each documented mode"},
	}},
	{"BL-177", []policyClause{
		policyAction("assign governance responsibility for", "public security policy ownership", "disclosure authority", "security release decisions"),
	}},
	{"BL-178", []policyClause{
		policyAction("name maintainers responsible for", "confidential reporting", "triage", "advisories", "maintainer succession"),
		policyAction("define handover of unresolved reports"),
	}},
	{"BL-179", []policyClause{
		policyAction("align the contributor workflow and security-fix review with", "confidential reporting", "coordinated disclosure"),
	}},
	{"BL-180", []policyClause{
		policyAction("distinguish community complaints from technical vulnerability reports"),
		policyAction("direct each report to its respective channel"),
	}},
	{"BL-187", []policyClause{
		{head: "define official and external provider", objects: []string{"security responsibility", "reporting channels", "support boundaries"}, tail: "under the public policy"},
	}},
	{"BL-243", []policyClause{
		{head: "link the public policy from", objects: []string{"installation", "operation", "update", "rollback", "troubleshooting"}, tail: "guidance"},
		policyAction("verify supported behavior"),
		policyAction("preserve the private reporting route"),
	}},
	{"BL-263", []policyClause{
		policyAction("implement a reusable security policy check in stable release validation"),
		policyAction("bind the check to", "the exact release candidate", "the intended stable publication"),
		policyAction("verify", "policy completeness", "private reporting", "support rules", "disclosure responsibility", "operational evidence"),
		{head: "block stable publication on", objects: []string{"missing", "invalid", "contradictory", "unconfirmed"}, tail: "evidence", join: " or "},
		policyAction("add positive and negative regression tests"),
		policyAction("verify live provider success using operational evidence separate from static document checks"),
		policyAction("reuse existing evidence"),
		policyAction("exclude privileged access and new credentials from default validation"),
	}},
	{"BL-306", []policyClause{
		policyAction("at closure verify applicable successor obligations"),
		policyAction("confirm complete transfer to the named owner before recording completion"),
	}},
	{"BL-313", []policyClause{
		{head: "document actual", objects: []string{"reporting channels", "support boundaries"}, tail: "for official and independently maintained providers"},
		policyAction("link the public policy"),
	}},
	{"BL-315", []policyClause{
		policyAction("extend the existing documentation and closure gate to detect", "missing applicable consumer acceptance", "missing implementation evidence"),
		policyAction("add positive and negative regression tests for", "present obligations", "missing obligations", "justified non-applicable obligations"),
		policyAction("reuse existing authority and validation"),
	}},
	{"BL-368", []policyClause{
		{head: "preserve", objects: []string{"security policy navigation", "the archive-safe readme link"}, tail: "under the managed navigation contract"},
		policyAction("add positive and negative regression tests for", "navigation", "unauthorized edits"),
		policyAction("preserve", "naming", "links", "byte representation", "idempotence"),
	}},
	{"BL-369", []policyClause{
		policyAction("consume existing bl-173 gate evidence bound to", "the exact release candidate", "the release state"),
		policyAction("distinguish", "pass", "fail", "not_run", "not_applicable", "unverified"),
		policyAction("protect confidential reports"),
		policyAction("add tests for", "missing evidence", "contradictory evidence", "non-applicable evidence"),
		policyAction("reuse", "the existing evidence authority", "the existing asset inventory"),
	}},
}

var policyComment = regexp.MustCompile("(?s)<!--.*?(?:-->|$)")

func policyLines(markdown string) []string {
	return maskPolicyComments(strings.Join(documentLines(markdown, false), "\n"))
}

func maskPolicyComments(markdown string) []string {
	return strings.Split(policyComment.ReplaceAllStringFunc(markdown, func(comment string) string {
		return strings.Repeat("\n", strings.Count(comment, "\n"))
	}), "\n")
}

func policyLinkTargets(markdown string) map[string]bool {
	return navigationTargets(documentLinksWithDefinitions(strings.Split(markdown, "\n"), map[string]string{}, true))
}

func navigationTargets(links map[int][]linkCheck) map[string]bool {
	targets := map[string]bool{}
	for _, lineLinks := range links {
		for _, link := range lineLinks {
			if !link.missingLabel && !link.nonNavigation {
				targets[link.value] = true
			}
		}
	}
	return targets
}

func checkPublicSecurityPolicy(documents map[string]string) []finding {
	var findings []finding
	policy, present := documents[securityPolicyPath]
	if !present {
		findings = append(findings, finding{Path: securityPolicyPath, Rule: "POLICY_REQUIRED", Detail: "The public security policy must be a regular, maintained root SECURITY.md."})
	} else {
		lines := policyLines(policy)
		sections := map[string]int{}
		hasContent := map[string]bool{}
		currentSection := ""
		for _, line := range lines {
			heading := headingLine.FindStringSubmatch(line)
			if heading != nil {
				currentSection = ""
				if strings.HasPrefix(strings.TrimSpace(line), "## ") {
					currentSection = heading[1]
					sections[currentSection]++
				}
			} else if currentSection != "" && strings.TrimSpace(line) != "" {
				hasContent[currentSection] = true
			}
		}
		for _, title := range []string{
			"Supported Versions", "Reporting a Vulnerability", "Scope", "Report Requirements",
			"Confidentiality", "Vulnerability Handling", "Coordinated Disclosure",
			"Third-Party Components", "Security Updates", "Release Policy",
		} {
			if sections[title] != 1 || !hasContent[title] {
				findings = append(findings, finding{Path: securityPolicyPath, Rule: "POLICY_SECTION", Detail: "Expected exactly one section with content named " + title + "."})
			}
		}
		targets := policyLinkTargets(policy)
		for _, target := range []string{
			repoSecurityURL + "advisories/new", repoSecurityURL + "advisories",
			"docs/security.md", "docs/planning/release-scope.md#version-10-release-gate",
		} {
			if !targets[target] {
				findings = append(findings, finding{Path: securityPolicyPath, Rule: "POLICY_LINK", Detail: "Expected a rendered reference to " + target + "."})
			}
		}
	}
	for _, source := range []string{"README.md", "CONTRIBUTING.md", "docs/README.md", "docs/security.md"} {
		targets := policyLinkTargets(documents[source])
		found := targets[publicPolicyURL]
		relative := false
		for target := range targets {
			local, _, _ := strings.Cut(target, "#")
			if path.Join(path.Dir(source), local) == securityPolicyPath {
				relative = true
			}
		}
		if source == "README.md" {
			if !found || relative {
				findings = append(findings, finding{Path: source, Rule: "POLICY_LINK", Detail: "The archived README must link to " + publicPolicyURL + " without a relative link to SECURITY.md."})
			}
		} else if !found && !relative {
			findings = append(findings, finding{Path: source, Rule: "POLICY_LINK", Detail: "Expected a rendered link to the public security policy."})
		}
	}
	return append(findings, checkSecurityPolicyAcceptance(documents["BACKLOG.md"])...)
}

func checkSecurityPolicyAcceptance(backlog string) []finding {
	type ownerRow struct {
		line   int
		status string
		body   string
	}
	rows := map[string][]ownerRow{}
	lines := policyLines(backlog)
	definitions := map[string]string{}
	documentLinksWithDefinitions(strings.Split(backlog, "\n"), definitions, true)
	for i, line := range lines {
		fields := strings.SplitN(line, "|", 5)
		if len(fields) == 5 && fields[0] == "" {
			id := strings.TrimSpace(fields[1])
			if adapterOwnerID.MatchString(id) {
				rows[id] = append(rows[id], ownerRow{i + 1, strings.Trim(strings.TrimSpace(fields[2]), "*"), fields[4]})
			}
		}
	}
	var findings []finding
	for _, consumer := range policyConsumers {
		matches := rows[consumer.id]
		if len(matches) != 1 {
			findings = append(findings, finding{Path: "BACKLOG.md", Rule: "POLICY_ACCEPTANCE", Detail: "Expected one canonical consumer row for " + consumer.id + "."})
			continue
		}
		row := matches[0]
		f := finding{Path: "BACKLOG.md", Line: row.line, Rule: "POLICY_ACCEPTANCE"}
		if row.status != "Planned" && row.status != "In Progress" && row.status != "Blocked" && row.status != "Completed" {
			f.Detail = "Expected an active or completed security policy consumer for " + consumer.id + "."
			findings = append(findings, f)
			continue
		}
		_, acceptance, found := strings.Cut(row.body, policyAcceptance)
		if !found || strings.Contains(acceptance, policyAcceptance) {
			f.Detail = "Expected exactly one BL-173 acceptance in the row for " + consumer.id + "."
			findings = append(findings, f)
			continue
		}
		// Read only this acceptance paragraph. A later foundation's acceptance
		// cannot compensate for missing policy obligations.
		acceptance, _, _ = strings.Cut(acceptance, " **")
		acceptance = strings.TrimSuffix(strings.TrimSpace(acceptance), "|")
		contract, obligations, _ := strings.Cut(strings.TrimSpace(acceptance), ". ")
		if !navigationTargets(documentLinksWithDefinitions(strings.Split(contract, "\n"), definitions, true))[policyContract] {
			f.Detail = "Missing the BL-173 contract link for " + consumer.id + "."
			findings = append(findings, f)
		}
		// In the marked acceptance, each sentence must affirm a distinct
		// required action. Free-form commentary belongs outside this block.
		seen := make([]bool, len(consumer.clauses))
		for _, sentence := range strings.Split(strings.TrimSuffix(obligations, "."), ". ") {
			sentence = strings.ToLower(strings.Join(strings.Fields(sentence), " "))
			matched := -1
			for i, clause := range consumer.clauses {
				if !seen[i] && clause.matches(sentence) {
					matched = i
					break
				}
			}
			if matched < 0 {
				f.Detail = consumer.id + " has an unrecognized, duplicate or non-binding BL-173 obligation."
				findings = append(findings, f)
				continue
			}
			seen[matched] = true
		}
		for i, present := range seen {
			if !present {
				f.Detail = consumer.id + " acceptance must affirm " + consumer.clauses[i].head + "."
				findings = append(findings, f)
			}
		}
	}
	return findings
}

func (clause policyClause) matches(sentence string) bool {
	if len(clause.objects) == 0 {
		return sentence == clause.head
	}
	body, ok := strings.CutPrefix(sentence, clause.head+" ")
	if !ok {
		return false
	}
	if clause.tail != "" {
		body, ok = strings.CutSuffix(body, " "+clause.tail)
		if !ok {
			return false
		}
	}
	join := clause.join
	if join == "" {
		join = " and "
	}
	end := strings.LastIndex(body, join)
	if end < 0 {
		return false
	}
	objects := strings.Split(strings.TrimSuffix(body[:end], ","), ", ")
	objects = append(objects, body[end+len(join):])
	if len(objects) != len(clause.objects) {
		return false
	}
	seen := map[string]bool{}
	for _, object := range objects {
		if seen[object] || !slices.Contains(clause.objects, object) {
			return false
		}
		seen[object] = true
	}
	return true
}
