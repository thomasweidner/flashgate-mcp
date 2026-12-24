package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestWorkflowPolicyMutations(t *testing.T) {
	const ci = workflowDir + "ci.yml"
	const publisher = workflowDir + "publish-prerelease.yml"
	const lock = "scripts/tdqs-requirements-windows.txt"
	source, policy := workflowPolicyFixture(t)
	body := workflowFixtureText(t, source, ci)
	checkout, pin, release := fixtureCheckout(t, body, policy)
	goVersion := fixtureMatch(t, body, `go-version: "([0-9]+\.[0-9]+\.[0-9]+)"`)[1]
	tdqs := fixtureMatch(t, body, `Python/([0-9]+\.[0-9]+\.[0-9]+)/x64`)
	unknownPin := unusedCheckoutPin(policy)
	digest := policy.CIEnvironment["POWERSHELL_WINDOWS_SHA256"]
	armDigest := policy.CIEnvironment["POWERSHELL_LINUX_ARM64_SHA256"]
	cases := []struct{ name, file, before, after, diagnostic string }{
		{"floating tag", ci, checkout, "actions/checkout@" + release, "full commit SHA"},
		{"floating branch", ci, checkout, "actions/checkout@main", "full commit SHA"},
		{"short SHA", ci, checkout, "actions/checkout@" + pin[:7], "full commit SHA"},
		{"unreviewed SHA", ci, checkout, strings.Replace(checkout, pin, unknownPin, 1), "unreviewed source, pin or release"},
		{"different upstream", ci, checkout, strings.Replace(checkout, "actions/", "example/", 1), "unreviewed source, pin or release"},
		{"wrong release", ci, checkout, strings.Replace(checkout, release, nextFixturePatch(t, release), 1), "unreviewed source, pin or release"},
		{"duplicate uses", ci, "uses: " + checkout, "uses: " + checkout + "\n        'uses': " + checkout, "duplicate YAML key"},
		{"anchor", ci, "uses: " + checkout, "uses: &pinned " + checkout, "anchor"},
		{"invalid docker action", ci, checkout, "docker://docker.io/library/alpine:latest", "registry and immutable digest"},
		{"persist checkout credentials", ci, "persist-credentials: false", "persist-credentials: true", "persisted credentials"},
		{"automatic toolchain", ci, "GOTOOLCHAIN: local", "GOTOOLCHAIN: auto", "GOTOOLCHAIN: local"},
		{"Go patch drift", ci, "go-version: \"" + goVersion + "\"", "go-version: \"" + nextFixturePatch(t, goVersion) + "\"", "exact module toolchain"},
		{"PowerShell digest", ci, digest, driftFixtureDigest(digest), "PowerShell package identity"},
		{"ARM64 PowerShell digest", ci, armDigest, driftFixtureDigest(armDigest), "PowerShell package identity"},
		{"missing ARM64 PowerShell binding", ci, "POWERSHELL_WINDOWS_ARM64_URI:", "UNREVIEWED_WINDOWS_ARM64_URI:", "PowerShell package identity"},
		{"archive checkout floating tag", workflowDir + "native-archives.yml", "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1", "actions/checkout@v7", "full commit SHA"},
		{"TDQS runner patch", ci, tdqs[0], strings.Replace(tdqs[0], tdqs[1], nextFixturePatch(t, tdqs[1]), 1), "unreviewed workflow document identity"},
		{"TDQS wrong lock consumer", ci, "lock=scripts/tdqs-requirements-windows.txt", "lock=scripts/other-requirements.txt", "unreviewed workflow document identity"},
		{"lock input addition", lock, "\n", "\nunreviewed-package==1.0.0\n", "wheel lock identity"},
		{"global write-all", ci, "permissions:\n  contents: read", "permissions: write-all", "least-privilege mapping"},
		{"global write", ci, "contents: read", "contents: write", "exceed the read-only"},
		{"job write", ci, "  project-quality:\n", "  project-quality:\n    permissions: {contents: write}\n", "exceed the read-only"},
		{"publication OIDC", publisher, "      actions: read", "      actions: read\n      id-token: write", "publication job requires exactly"},
		{"publication moved", publisher, "  publish:\n", "  replaced-publish:\n", "exceed the read-only"},
		{"policy gate removed", ci, policyCommand, "go version", "gate must run exactly once"},
		{"policy gate nonblocking", ci, "      - name: Validate workflow dependencies and permissions\n", "      - name: Validate workflow dependencies and permissions\n        continue-on-error: true\n", "must run unconditionally"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root, policy := workflowPolicyFixture(t)
			data, err := root.ReadFile(test.file)
			if err != nil {
				t.Fatal(err)
			}
			original := strings.ReplaceAll(string(data), "\r\n", "\n")
			if !strings.Contains(original, test.before) {
				t.Fatalf("mutation input missing in %s", test.file)
			}
			if err := root.WriteFile(test.file, []byte(strings.Replace(original, test.before, test.after, 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := verifyWorkflowDependencies(root, policy); err == nil || !strings.Contains(err.Error(), test.diagnostic) {
				t.Fatalf("expected %q, got %v", test.diagnostic, err)
			}
		})
	}
}

func workflowFixtureText(t *testing.T, root *os.Root, name string) string {
	t.Helper()
	data, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

func fixtureMatch(t *testing.T, text, pattern string) []string {
	t.Helper()
	match := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if match == nil {
		t.Fatalf("mutation input missing for %s", pattern)
	}
	return match
}

func fixtureCheckout(t *testing.T, text string, policy workflowPolicy) (string, string, string) {
	t.Helper()
	match := fixtureMatch(t, text, `actions/checkout@([0-9a-f]{40})[ \t]+#[ \t]*(v[0-9]+\.[0-9]+\.[0-9]+)`)
	if policy.References["actions/checkout"][match[1]] != match[2] {
		t.Fatal("checkout fixture differs from the reviewed policy")
	}
	return match[0], match[1], match[2]
}

func nextFixturePatch(t *testing.T, version string) string {
	t.Helper()
	i := strings.LastIndexByte(version, '.')
	patch, err := strconv.Atoi(version[i+1:])
	if i < 0 || err != nil {
		t.Fatalf("expected a fixture patch version: %q", version)
	}
	return version[:i+1] + strconv.Itoa(patch+1)
}

func unusedCheckoutPin(policy workflowPolicy) string {
	for i := 0; ; i++ {
		pin := workflowDigest([]byte("simulated checkout pin " + strconv.Itoa(i)))[:40]
		if policy.References["actions/checkout"][pin] == "" {
			return pin
		}
	}
}

func driftFixtureDigest(digest string) string {
	return strings.Map(func(r rune) rune {
		if r == '0' {
			return '1'
		}
		return '0'
	}, digest)
}

func TestWorkflowPolicyAcceptsReviewedVersionUpdate(t *testing.T) {
	const ci = workflowDir + "ci.yml"
	root, policy := workflowPolicyFixture(t)
	text := workflowFixtureText(t, root, ci)
	checkout, _, release := fixtureCheckout(t, text, policy)
	pin, newRelease := unusedCheckoutPin(policy), nextFixturePatch(t, release)
	policy.References["actions/checkout"][pin] = newRelease
	text = strings.Replace(text, checkout, "actions/checkout@"+pin+" # "+newRelease, 1)

	const packageURI = "POWERSHELL_WINDOWS_URI"
	const packageDigest = "POWERSHELL_WINDOWS_SHA256"
	uri := policy.CIEnvironment[packageURI]
	version := fixtureMatch(t, uri, `/v([0-9]+\.[0-9]+\.[0-9]+)/`)[1]
	policy.CIEnvironment[packageURI] = strings.ReplaceAll(uri, version, nextFixturePatch(t, version))
	text = strings.Replace(text, uri, policy.CIEnvironment[packageURI], 1)
	digest := policy.CIEnvironment[packageDigest]
	policy.CIEnvironment[packageDigest] = driftFixtureDigest(digest)
	text = strings.Replace(text, digest, policy.CIEnvironment[packageDigest], 1)

	// Update the Windows runtime assertion alongside the simulated package pin.
	text = strings.Replace(text, "if ($powerShellVersion -cne '"+version+"')", "if ($powerShellVersion -cne '"+nextFixturePatch(t, version)+"')", 1)
	_, updatedDocument, err := parseWorkflowPolicyYAML([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	policy.Documents[ci] = updatedDocument
	if err := root.WriteFile(ci, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyWorkflowDependencies(root, policy); err != nil {
		t.Fatalf("simulated reviewed action and toolchain update rejected: %v", err)
	}
}

func TestWorkflowPolicyDiscoversReusableAndCompositeDocuments(t *testing.T) {
	root, policy := workflowPolicyFixture(t)
	files := map[string]string{
		workflowDir + "new.yml":             "on: push\npermissions: {}\njobs:\n  call:\n    uses: ./.github/workflows/reusable.yaml\n",
		workflowDir + "reusable.yaml":       "on: workflow_call\npermissions: {}\njobs:\n  run:\n    runs-on: ubuntu-latest\n    steps: [{uses: ./.github/actions/local}]\n",
		".github/actions/local/action.yaml": "runs:\n  using: composite\n  steps: [{uses: ./.github/actions/nested}]\n",
		".github/actions/nested/action.yml": "runs:\n  using: composite\n  steps:\n    - {run: 'go version', shell: bash}\n",
	}
	for file, data := range files {
		if err := root.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile(file, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := verifyWorkflowDependencies(root, policy); err == nil || !strings.Contains(err.Error(), "unreviewed workflow document identity") {
		t.Fatalf("unreviewed documents: %v", err)
	}
	for file, data := range files {
		_, digest, err := parseWorkflowPolicyYAML([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		policy.Documents[file] = digest
	}
	file := ".github/actions/nested/action.yml"
	change := "runs: {steps: [{shell: bash, run: go version}], using: composite}\r\n"
	if err := root.WriteFile(file, []byte(change), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyWorkflowDependencies(root, policy); err != nil {
		t.Fatal(err)
	}
}

func workflowPolicyFixture(t *testing.T) (*os.Root, workflowPolicy) {
	t.Helper()
	source, err := os.OpenRoot("../..")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	policy, err := loadWorkflowPolicy(source)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dest.Close() })
	files := []string{"go.mod", "scripts/tdqs-requirements-windows.txt"}
	for file := range policy.Documents {
		files = append(files, file)
	}
	for _, file := range files {
		data, err := readPolicyInput(source, file)
		if err != nil {
			t.Fatal(err)
		}
		if err := dest.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := dest.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dest, policy
}
