package main

import (
	"strings"
	"testing"
)

func securityPolicyFixture() map[string]string {
	var policy strings.Builder
	policy.WriteString("# Security policy\n")
	for _, title := range []string{
		"Supported Versions", "Reporting a Vulnerability", "Scope", "Report Requirements",
		"Confidentiality", "Vulnerability Handling", "Coordinated Disclosure",
		"Third-Party Components", "Security Updates", "Release Policy",
	} {
		policy.WriteString("\n## " + title + "\n\nPolicy text.\n")
	}
	policy.WriteString("\n[Report](https://github.com/thomasweidner/flashgate-mcp/security/advisories/new)\n" +
		"\n[Advisories](https://github.com/thomasweidner/flashgate-mcp/security/advisories)\n" +
		"\n[Model](docs/security.md)\n\n[Release](docs/planning/release-scope.md#version-10-release-gate)\n")
	var backlog strings.Builder
	for _, row := range []struct{ id, acceptance string }{
		{"BL-170", "Reconcile public policy scope with evidence of residual risks and actual security boundaries in each documented mode."},
		{"BL-177", "Assign governance responsibility for disclosure authority, security release decisions, and public security policy ownership."},
		{"BL-178", "Define handover of unresolved reports. Name maintainers responsible for triage, advisories, confidential reporting and maintainer succession."},
		{"BL-179", "Align the contributor workflow and security-fix review with coordinated disclosure and confidential reporting."},
		{"BL-180", "Direct each report to its respective channel. Distinguish community complaints from technical vulnerability reports."},
		{"BL-187", "Define official and external provider support boundaries, reporting channels, and security responsibility under the public policy."},
		{"BL-243", "Verify supported behavior. Link the public policy from operation, installation, rollback, troubleshooting, and update guidance. Preserve the private reporting route."},
		{"BL-263", "Implement a reusable security policy check in stable release validation. " +
			"Bind the check to the intended stable publication and the exact release candidate. " +
			"Verify operational evidence, policy completeness, private reporting, disclosure responsibility, and support rules. " +
			"Block stable publication on contradictory, missing, unconfirmed, or invalid evidence. " +
			"Add positive and negative regression tests. " +
			"Verify live provider success using operational evidence separate from static document checks. " +
			"Exclude privileged access and new credentials from default validation. Reuse existing evidence."},
		{"BL-306", "Confirm complete transfer to the named owner before recording completion. At closure verify applicable successor obligations."},
		{"BL-313", "Link the public policy. Document actual support boundaries and reporting channels for official and independently maintained providers."},
		{"BL-315", "Extend the existing documentation and closure gate to detect missing implementation evidence and missing applicable consumer acceptance. " +
			"Add positive and negative regression tests for missing obligations, justified non-applicable obligations and present obligations. Reuse existing authority and validation."},
		{"BL-368", "Preserve the archive-safe README link and security policy navigation under the managed navigation contract. " +
			"Add positive and negative regression tests for unauthorized edits and navigation. Preserve links, naming, idempotence and byte representation."},
		{"BL-369", "Consume existing BL-173 gate evidence bound to the release state and the exact release candidate. " +
			"Distinguish FAIL, PASS, NOT_RUN, NOT_APPLICABLE and UNVERIFIED. Protect confidential reports. " +
			"Add tests for non-applicable evidence, contradictory evidence and missing evidence. Reuse the existing asset inventory and the existing evidence authority."},
	} {
		backlog.WriteString("| " + row.id + " | **Planned** | Owner | " +
			"**BL-173 acceptance.** [Contract](docs/planning/implementation-contract.md#bl-173-public-security-policy). " +
			row.acceptance + " |\n")
	}
	return map[string]string{
		"SECURITY.md":      policy.String(),
		"README.md":        "# README\n\n[Policy][policy]\n\n[policy]: https://github.com/thomasweidner/flashgate-mcp/security/policy\n",
		"CONTRIBUTING.md":  "[Policy](SECURITY.md)\n",
		"docs/README.md":   "[Policy](../SECURITY.md)\n",
		"docs/security.md": "[Policy](../SECURITY.md#scope)\n",
		"BACKLOG.md":       backlog.String(),
	}
}

func TestPolicyNavigationBlockProof(t *testing.T) {
	const destination = "https://github.com/thomasweidner/flashgate-mcp/security/policy"
	const link = "[Policy](" + destination + ")"
	const fence = "```"
	tests := []struct {
		name      string
		markdown  string
		wantsLink bool
	}{
		{"G3 A list opening fence", "- " + fence + "markdown\n  " + link + "\n  " + fence, false},
		{"G3 B list opening indentation", "-     " + link, false},
		{"G3 C quoted list opening fence", "> - " + fence + "markdown\n>   " + link + "\n>   " + fence, false},
		{"G3 D HTML block", "<div>\n" + link + "\n</div>", false},
		{"ordered item starts indented code", "1.     " + link, false},
		{"quoted list starts indented code", "> -     " + link, false},
		{"fenced list uses relative tilde marker", "- Example\n\n  ~~~~text\n  " + link + "\n  ~~~~", false},
		{"fence does not close at a shorter marker", "- ~~~~text\n  ~~~\n  " + link + "\n  ~~~~", false},
		{"quote marker inside root fence is literal", fence + "\n> " + link + "\n" + fence, false},
		{"deeper quote marker inside quoted fence is literal", "> " + fence + "\n> > " + link + "\n> " + fence, false},
		{"quote marker inside HTML block is literal", "<div>\n> " + link + "\n</div>", false},
		{"ordinary quote can follow root indented code", "    example\n> " + link, true},
		{"reference definition in list fence cannot be used", "[Policy][policy]\n\n- " + fence + "\n  [policy]: " + destination + "\n  " + fence, false},
		{"reference definition in HTML block cannot be used", "[Policy][policy]\n\n<section>\n[policy]: " + destination + "\n</section>", false},
		{"HTML block inside list", "- <section>\n  " + link + "\n  </section>", false},
		{"HTML literal spans a blank inside quote", "> <pre>\n>\n> " + link + "\n> </pre>", false},
		{"inline HTML comment cannot contribute a link", "Read <!-- " + link + " --> guidance.", false},
		{"HTML comment block masks the rest of the line", "<!-- example --> " + link, false},
		{"unsupported nested list stays outside proof", "- Guidance\n\n  - " + link, false},
		{"paragraph after closed fence in list", "- " + fence + "text\n  example\n  " + fence + "\n\n  " + link, true},
		{"paragraph after closed fence in quoted list", "> - " + fence + "text\n>   example\n>   " + fence + "\n>\n>   " + link, true},
		{"root paragraph after dedent from list fence", "- " + fence + "\n  example\n\n" + link, true},
		{"root paragraph after HTML block", "<div>\nExample\n</div>\n\n" + link, true},
		{"simple quoted list with used reference", "> - [Policy][policy]\n\n[policy]: " + destination, true},
		{"linked image in ordinary item", "- [![badge](badge.svg)](" + destination + ")", true},
		{"four spaces of marker padding are prose", "-    " + link, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			docs := securityPolicyFixture()
			docs["README.md"] = test.markdown
			got := policyLinkTargets(test.markdown)[destination]
			if got != test.wantsLink {
				t.Fatalf("navigation = %v, want %v", got, test.wantsLink)
			}
			missing := false
			for _, finding := range checkPublicSecurityPolicy(docs) {
				if finding.Path == "README.md" && finding.Rule == "POLICY_LINK" {
					missing = true
				}
			}
			if missing == test.wantsLink {
				t.Fatalf("README POLICY_LINK = %v, expected %v", missing, !test.wantsLink)
			}
		})
	}
}

func TestPublicSecurityPolicy(t *testing.T) {
	tests := []struct {
		name       string
		change     func(map[string]string)
		rule, path string
		detail     string
	}{
		{name: "canonical policy and reference links"},
		{name: "normal inline navigation", change: func(d map[string]string) {
			d["README.md"] = "[Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)\n"
		}},
		{name: "indented paragraph continuation is navigation", change: func(d map[string]string) {
			d["README.md"] = "Read the\n    [policy](https://github.com/thomasweidner/flashgate-mcp/security/policy) for details.\n"
		}},
		{name: "indented list paragraph is navigation", change: func(d map[string]string) {
			d["README.md"] = "- Security guidance\n\n    [Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)\n"
		}},
		{name: "linked image with link-shaped alt still has an outer link", change: func(d map[string]string) {
			d["README.md"] = "[![[Icon](icon.md)](badge.svg)](https://github.com/thomasweidner/flashgate-mcp/security/policy)"
		}},
		{name: "image inside real policy link", change: func(d map[string]string) {
			d["README.md"] = "[![Badge](badge.svg)][policy]\n\n[policy]: https://github.com/thomasweidner/flashgate-mcp/security/policy\n"
		}},
		{name: "escaped image marker leaves a real link", change: func(d map[string]string) {
			d["README.md"] = "\\![Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)\n"
		}},
		{name: "document reference supplies consumer contract", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"],
				"[Contract](docs/planning/implementation-contract.md#bl-173-public-security-policy)", "[Contract][contract-ref]", 1) +
				"\n[contract-ref]: docs/planning/implementation-contract.md#bl-173-public-security-policy\n"
		}},
		{name: "missing", rule: "POLICY_REQUIRED", path: "SECURITY.md", change: func(d map[string]string) {
			delete(d, "SECURITY.md")
		}},
		{name: "wrong case", rule: "POLICY_REQUIRED", path: "SECURITY.md", change: func(d map[string]string) {
			d["Security.md"] = d["SECURITY.md"]
			delete(d, "SECURITY.md")
		}},
		{name: "wrong location", rule: "POLICY_REQUIRED", path: "SECURITY.md", change: func(d map[string]string) {
			d[".github/SECURITY.md"] = d["SECURITY.md"]
			delete(d, "SECURITY.md")
		}},
		{name: "required heading in comment", rule: "POLICY_SECTION", path: "SECURITY.md", detail: "Supported Versions", change: func(d map[string]string) {
			d["SECURITY.md"] = strings.Replace(d["SECURITY.md"], "## Supported Versions", "<!-- ## Supported Versions -->", 1)
		}},
		{name: "empty section", rule: "POLICY_SECTION", path: "SECURITY.md", detail: "Scope", change: func(d map[string]string) {
			d["SECURITY.md"] = strings.Replace(d["SECURITY.md"], "## Scope\n\nPolicy text.", "## Scope", 1)
		}},
		{name: "duplicated heading", rule: "POLICY_SECTION", path: "SECURITY.md", detail: "Scope", change: func(d map[string]string) {
			d["SECURITY.md"] += "\n## Scope\n\nOther text.\n"
		}},
		{name: "missing private report link", rule: "POLICY_LINK", path: "SECURITY.md", detail: "advisories/new", change: func(d map[string]string) {
			d["SECURITY.md"] = strings.Replace(d["SECURITY.md"], "[Report](", "`[Report](", 1)
			d["SECURITY.md"] = strings.Replace(d["SECURITY.md"], "advisories/new)", "advisories/new)`", 1)
		}},
		{name: "unused reporting definition", rule: "POLICY_LINK", path: "SECURITY.md", detail: "advisories/new", change: func(d map[string]string) {
			d["SECURITY.md"] = strings.Replace(d["SECURITY.md"], "[Report](https://github.com/thomasweidner/flashgate-mcp/security/advisories/new)",
				"[unreferenced-report]: https://github.com/thomasweidner/flashgate-mcp/security/advisories/new", 1)
		}},
		{name: "readme only has unused definition", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "[unreferenced-policy]: https://github.com/thomasweidner/flashgate-mcp/security/policy"
		}},
		{name: "readme only has an image reference", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = strings.Replace(d["README.md"], "[Policy][policy]", "![Policy][policy]", 1)
		}},
		{name: "readme only has an inline image", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "![Badge](https://github.com/thomasweidner/flashgate-mcp/security/policy)"
		}},
		{name: "inline link inside image alt is not navigation", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "![[Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)](badge.svg)"
		}},
		{name: "reference link inside image alt is not navigation", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "![[Policy][policy]](badge.svg)\n\n[policy]: https://github.com/thomasweidner/flashgate-mcp/security/policy\n"
		}},
		{name: "inline link inside later resolved reference image is alt text", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "![[Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)][badge]\n\n[badge]: badge.svg\n"
		}},
		{name: "outer badge link does not expose a different target from its alt", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "[![[Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)](badge.svg)](elsewhere.md)"
		}},
		{name: "indent opens a code block", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "    [Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)\n"
		}},
		{name: "tab opens a code block", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "Security guidance\n\n\t[Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)\n"
		}},
		{name: "code block inside list is not navigation", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "- Security guidance\n\n      [Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)\n"
		}},
		{name: "indented code within quote is not navigation", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = ">     [Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)\n"
		}},
		{name: "definition in indented code does not resolve a real reference", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "[Read][policy]\n\n    [policy]: https://github.com/thomasweidner/flashgate-mcp/security/policy\n"
		}},
		{name: "definition cannot interrupt prose", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "[Read][policy]\n\nThis paragraph continues.\n[policy]: https://github.com/thomasweidner/flashgate-mcp/security/policy\n"
		}},
		{name: "raw pre block does not provide navigation", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "Example\n<pre>\n[Policy](https://github.com/thomasweidner/flashgate-mcp/security/policy)\n</pre>\n"
		}},
		{name: "later duplicate definition cannot shadow rendered target", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "[Policy][policy]\n\n[policy]: https://example.com/policy\n[policy]: https://github.com/thomasweidner/flashgate-mcp/security/policy\n"
		}},
		{name: "unused relative definition is not broken archive navigation", change: func(d map[string]string) {
			d["README.md"] += "\n[unused]: SECURITY.md\n"
		}},
		{name: "archive README relative only", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] = "[Policy](SECURITY.md)\n"
		}},
		{name: "archive README still has a broken link", rule: "POLICY_LINK", path: "README.md", change: func(d map[string]string) {
			d["README.md"] += "\n[Policy section](./SECURITY.md#scope)\n"
		}},
		{name: "missing navigation", rule: "POLICY_LINK", path: "docs/README.md", change: func(d map[string]string) {
			d["docs/README.md"] = "[Model](security.md)\n"
		}},
		{name: "navigation index only has an unused definition", rule: "POLICY_LINK", path: "docs/README.md", change: func(d map[string]string) {
			d["docs/README.md"] = "[policy]: ../SECURITY.md\n"
		}},
		{name: "missing release acceptance", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "BL-263", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "| BL-263 |", "| BL-264 |", 1)
		}},
		{name: "contradictory release gate", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "block stable publication", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "Block stable publication", "Do not block stable publication", 1)
		}},
		{name: "review reproduction negates the test action", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "add positive and negative regression tests", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "Add positive and negative regression tests.", "Do not add positive and negative regression tests.", 1)
		}},
		{name: "review reproduction replaces tests with a choice", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "add positive and negative regression tests", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "Add positive and negative regression tests.", "Add positive and negative regression tests or use manual inspection.", 1)
		}},
		{name: "alternate action in required object list", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "bind the check to", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "the intended stable publication and the exact release candidate.", "the intended stable publication or the exact release candidate.", 1)
		}},
		{name: "allowlist of evidence conditions rejects missing condition", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "block stable publication on", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "contradictory, missing, unconfirmed, or invalid evidence", "contradictory, missing, unconfirmed, or missing evidence", 1)
		}},
		{name: "evidence conditions do not allow an alternative action", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "block stable publication on", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "contradictory, missing, unconfirmed, or invalid evidence", "contradictory, missing, unconfirmed, or invalid evidence or publish with a warning", 1)
		}},
		{name: "test topic in an optional clause", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "add positive and negative regression tests", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "Add positive and negative regression tests.", "Add positive and negative regression tests only if time permits.", 1)
		}},
		{name: "test topic used as a negative object", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "add positive and negative regression tests", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "Add positive and negative regression tests.", "Add no positive and negative regression tests.", 1)
		}},
		{name: "mentioning tests is not adding tests", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "add positive and negative regression tests", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "Add positive and negative regression tests.", "Add a note about positive and negative regression tests.", 1)
		}},
		{name: "extra contradictory clause after a required action", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "non-binding", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "Add positive and negative regression tests.", "Add positive and negative regression tests. Waive the tests for stable releases.", 1)
		}},
		{name: "consumer contract image target does not count", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "contract link", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "[Contract](", "![Contract](", 1)
		}},
		{name: "unused definition cannot supply a consumer contract", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "contract link", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "[Contract](docs/planning/implementation-contract.md#bl-173-public-security-policy)", "Policy obligations", 1) +
				"\n[unreferenced-contract]: docs/planning/implementation-contract.md#bl-173-public-security-policy\n"
		}},
		{name: "consumer link alone", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "BL-368", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "security policy navigation", "", 1)
		}},
		{name: "duplicate consumer", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "BL-369", change: func(d map[string]string) {
			d["BACKLOG.md"] += "| BL-369 | **Planned** | Owner | Duplicate. |\n"
		}},
		{name: "wrong consumer link", rule: "POLICY_ACCEPTANCE", path: "BACKLOG.md", detail: "contract link", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.Replace(d["BACKLOG.md"], "#bl-173-public-security-policy", "#another-contract", 1)
		}},
		{name: "completion preserves obligations", change: func(d map[string]string) {
			d["BACKLOG.md"] = strings.ReplaceAll(d["BACKLOG.md"], "**Planned**", "Completed")
		}},
		{name: "new tools need no policy row", change: func(d map[string]string) {
			d["BACKLOG.md"] += "| BL-999 | **Planned** | Add another tool | Reuse existing technical security controls. |\n"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			docs := securityPolicyFixture()
			if test.change != nil {
				test.change(docs)
			}
			findings := checkPublicSecurityPolicy(docs)
			if test.rule == "" {
				if len(findings) != 0 {
					t.Fatalf("unexpected findings: %+v", findings)
				}
				return
			}
			for _, f := range findings {
				if f.Rule == test.rule && f.Path == test.path && strings.Contains(f.Detail, test.detail) {
					return
				}
			}
			t.Fatalf("missing %s for %s (%s): %+v", test.rule, test.path, test.detail, findings)
		})
	}
}
