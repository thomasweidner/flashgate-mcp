package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

// The expected cases are independent of the fixture settings below and of the
// grants in the production catalog and dispatcher.
func rootPolicyWireObligations(key execution.OperationKey) []mcptest.AuthorizationObligation {
	operation := key.Name
	var obligations []mcptest.AuthorizationObligation
	require := func(boundary mcptest.AuthorizationBoundary, names ...string) {
		for _, name := range names {
			checks := []mcptest.AuthorizationCheck{
				{Kind: mcptest.AuthorizationPoststate}, {Kind: mcptest.AuthorizationRelease},
			}
			for _, evidence := range rootPolicyNativeEvidence(key, name) {
				checks = append(checks, evidence.check)
			}
			obligations = append(obligations, mcptest.AuthorizationObligation{
				Name: name, Boundary: boundary, Checks: checks,
			})
		}
	}
	allow := mcptest.AuthorizationAllowed
	deny := mcptest.AuthorizationDeniedBeforeDispatch
	require(allow, "named-policy-inheritance", "explicit-root-overrides")
	late := mcptest.AuthorizationDeniedAfterDispatch
	if operation == fsapp.StatOperation {
		require(allow, "allow-existing", "allow-missing")
		for _, outcome := range []string{"existing", "missing"} {
			require(allow, "result-limit-exact-"+outcome)
			require(late, "result-limit-exceeded-"+outcome)
		}
	} else {
		require(allow, "allow-complete", "result-limit-exact-complete")
		require(late, "result-limit-exceeded-complete")
	}
	require(deny, "deny-all-exact-id")
	switch operation {
	case fsapp.CopyOperation, fsapp.MoveOperation:
		require(deny, "unknown-source-root", "unknown-target-root", "missing-source-root", "missing-target-root",
			"physical-alias-as-source", "physical-alias-as-target", "distinct-root-as-source", "distinct-root-as-target")
	default:
		require(deny, "unknown-root", "wrong-case-root", "missing-root")
	}
	switch operation {
	case fsapp.WriteOperation, fsapp.MkdirOperation, fsapp.DeleteOperation, fsapp.CopyOperation, fsapp.MoveOperation:
		require(deny, "profile-denied", "risk-denied")
	}
	switch operation {
	case fsapp.CopyOperation, fsapp.MoveOperation:
		require(late, "audit-source-present", "audit-source-missing", "audit-target-present", "audit-target-missing",
			"ordinary-source-missing")
	default:
		require(late, "audit-operand-present", "audit-operand-missing")
	}
	switch operation {
	case fsapp.ListOperation:
		require(allow, "filtered-by-type", "audit-listing-present", "audit-listing-missing",
			"audit-listing-with-exclusion-present", "audit-listing-with-exclusion-missing")
	case fsapp.MkdirOperation:
		require(allow, "directory-independent-of-type")
	default:
		require(late, "denied-by-type")
	}
	var limits []string
	switch operation {
	case fsapp.ListOperation:
		limits = []string{"scan"}
	case fsapp.ReadOperation:
		limits = []string{"file"}
	case fsapp.WriteOperation:
		limits = []string{"file", "write"}
	case fsapp.DeleteOperation:
		if key.Variant == "recursive" {
			limits = []string{"scan"}
		}
	case fsapp.CopyOperation:
		limits = []string{"file", "write", "scan"}
	}
	for _, limit := range limits {
		require(allow, limit+"-limit-exact")
		require(late, limit+"-limit-exceeded")
	}
	if operation == fsapp.CopyOperation {
		for _, scenario := range []struct {
			name     string
			boundary mcptest.AuthorizationBoundary
		}{
			{"audited-copy", allow},
			{"audit-store-source", late},
			{"audit-store-target", late},
		} {
			obligations = append(obligations, mcptest.AuthorizationObligation{
				Name: scenario.name, Boundary: scenario.boundary,
				Checks: []mcptest.AuthorizationCheck{
					{Kind: mcptest.AuthorizationAudit},
					{Kind: mcptest.AuthorizationBytes, Operand: execution.Source},
					{Kind: mcptest.AuthorizationBytes, Operand: execution.Target},
					{Kind: mcptest.AuthorizationPoststate},
					{Kind: mcptest.AuthorizationRelease},
				},
			})
		}
	}
	return obligations
}

type rootPolicyNativeProof struct {
	check mcptest.AuthorizationCheck
	tests []string
}

// The names here are the required native cases, independent of the Go test
// events and of the wire cases that consume them.
func rootPolicyNativeEvidence(key execution.OperationKey, scenario string) []rootPolicyNativeProof {
	if key.Name == fsapp.ListOperation {
		var phase string
		switch scenario {
		case "audit-listing-present", "audit-listing-missing":
			phase = strings.TrimPrefix(scenario, "audit-listing-")
		case "audit-listing-with-exclusion-present", "audit-listing-with-exclusion-missing":
			phase = "with-exclusion/" + strings.TrimPrefix(scenario, "audit-listing-with-exclusion-")
		}
		if phase != "" {
			return []rootPolicyNativeProof{{mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationAcquisition},
				[]string{"TestNativeAuditListingPresence/" + phase}}}
		}
	}
	if key.Name == fsapp.ReadOperation && scenario == "allow-complete" {
		tests := []string{
			"TestNativeAuditLinkPresence/ordinary/linked-sibling",
			"TestNativeAuditLinkPresence/ordinary/linked-ordinary-hardlink",
			"TestNativeAuditLinkPresence/ordinary/ordinary-hardlink",
		}
		return []rootPolicyNativeProof{
			{mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationIdentity, Operand: execution.Single}, tests},
			{mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationAcquisition, Operand: execution.Single}, tests},
		}
	}
	parts := strings.Split(scenario, "-")
	if len(parts) != 3 || parts[0] != "audit" || (parts[2] != "present" && parts[2] != "missing") {
		return nil
	}
	role, phase := parts[1], parts[2]
	operand := execution.Single
	name := strings.TrimPrefix(string(key.Name), "filesystem.") + "/" + string(key.Variant)
	switch role {
	case "source", "target":
		operand = execution.OperandRole(role)
		name += "/" + role
	case "operand":
	default:
		return nil
	}
	proof := "TestNativeAuditOperandPresence/" + phase + "/" + name
	var evidence []rootPolicyNativeProof
	add := func(kind mcptest.AuthorizationCheckKind, tests ...string) {
		evidence = append(evidence, rootPolicyNativeProof{mcptest.AuthorizationCheck{Kind: kind, Operand: operand}, tests})
	}
	if key.Name != fsapp.StatOperation {
		tests := []string{proof}
		if key.Name == fsapp.CopyOperation {
			linkCase := "TestNativeAuditLinkPresence/protected/" + string(key.Variant) + "/" + role + "/"
			if phase == "missing" {
				tests = append(tests, linkCase+"linked-absent")
			} else {
				tests = append(tests, linkCase+"linked-record", linkCase+"linked-audit-hardlink",
					linkCase+"audit-hardlink", linkCase+"reserved-entry")
			}
		}
		add(mcptest.AuthorizationAcquisition, tests...)
	}
	var identity string
	switch key.Name {
	case fsapp.ReadOperation:
		identity = "TestNativeAuditLinkAvailabilityAndBinding/replaced-target"
	case fsapp.WriteOperation:
		identity = "TestLinkPolicyDeterministicProtectedDrift/create"
		if key.Variant == "overwrite" {
			identity = "TestLinkPolicyDeterministicProtectedDrift/write-truncate"
		}
	case fsapp.MkdirOperation:
		identity = "TestLinkPolicyDeterministicProtectedDrift/mkdir"
	case fsapp.DeleteOperation:
		identity = "TestLinkPolicyDeterministicProtectedDrift/delete"
		if key.Variant == "recursive" {
			identity = "TestProtectedRecursiveDeleteMaintainsSymlinkEntryIdentity"
		}
	case fsapp.CopyOperation, fsapp.MoveOperation:
		if key.Variant == "overwrite" {
			identity = "TestLinkPolicyDeterministicProtectedDrift/" + strings.SplitN(name, "/", 2)[0] + "-" + role
		}
	}
	switch key.Name {
	case fsapp.MkdirOperation:
		add(mcptest.AuthorizationEffect, "TestAuthorizationOfEachNativeMkdirEffect/deny-dependent-step")
	case fsapp.WriteOperation, fsapp.DeleteOperation, fsapp.CopyOperation, fsapp.MoveOperation:
		add(mcptest.AuthorizationEffect, proof)
	}
	if identity != "" && phase == "present" {
		add(mcptest.AuthorizationIdentity, identity)
	}
	return evidence
}

func rootPolicyObservedNativeChecks(required []rootPolicyNativeProof, passed map[string]bool) ([]mcptest.AuthorizationCheck, error) {
	var checks []mcptest.AuthorizationCheck
	for _, evidence := range required {
		for _, test := range evidence.tests {
			if !passed[test] {
				return nil, fmt.Errorf("missing executed native case %q for %s (%s)", test, evidence.check.Kind, evidence.check.Operand)
			}
		}
		checks = append(checks, evidence.check)
	}
	return checks, nil
}

func checkRetainedNativeRootEvidence(t *testing.T, passed map[string]bool) {
	t.Helper()
	const suite = "TestRetainedNativeRootReplacement/"
	required := []rootPolicyNativeProof{
		{mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationRelease}, []string{suite + "admitted-roots", suite + "restored-roots"}},
		{mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationIdentity, Operand: execution.Source}, []string{suite + "source-root-replaced"}},
		{mcptest.AuthorizationCheck{Kind: mcptest.AuthorizationIdentity, Operand: execution.Target}, []string{suite + "target-root-replaced"}},
	}
	if _, err := rootPolicyObservedNativeChecks(required, passed); err != nil {
		t.Fatal(err)
	}
	for _, leaf := range []string{"source-root-replaced", "target-root-replaced"} {
		t.Run(leaf+"-omission", func(t *testing.T) {
			checkNativeProofOmission(t, required, passed, suite+leaf, "TestNativeAuditLinkAvailabilityAndBinding/replaced-target")
		})
	}
}

func checkNativeProofOmission(t *testing.T, required []rootPolicyNativeProof, passed map[string]bool, missing, substitute string) {
	t.Helper()
	if !passed[missing] || !passed[substitute] {
		t.Fatalf("native omission and substitution controls must both have passed: %q, %q", missing, substitute)
	}
	omitted := maps.Clone(passed)
	delete(omitted, missing)
	delete(omitted, substitute)
	if _, err := rootPolicyObservedNativeChecks(required, omitted); err == nil || !strings.Contains(err.Error(), missing) {
		t.Fatalf("gate accepted omitted concrete native case %q: %v", missing, err)
	}
	// A passing control supplies no evidence for a different case.
	omitted[substitute] = true
	if _, err := rootPolicyObservedNativeChecks(required, omitted); err == nil || !strings.Contains(err.Error(), missing) {
		t.Fatalf("gate accepted substitute %q for native case %q: %v", substitute, missing, err)
	}
}

func checkRootPolicyNativeProofOmissions(t *testing.T, passed map[string]bool) {
	t.Helper()
	for _, scenario := range []struct {
		label, name, test, otherTest string
		operation                    execution.OperationID
	}{
		{"native-acquisition", "audit-listing-missing", "TestNativeAuditListingPresence/missing", "TestNativeAuditListingPresence/present", fsapp.ListOperation},
		{"native-effect", "audit-operand-present", "TestAuthorizationOfEachNativeMkdirEffect/deny-dependent-step", "TestAuthorizationOfEachNativeMkdirEffect/deny-first", fsapp.MkdirOperation},
		{"native-identity", "audit-operand-present", "TestNativeAuditLinkAvailabilityAndBinding/replaced-target", "TestLinkPolicyDeterministicProtectedDrift/read", fsapp.ReadOperation},
		{"listing-exclusion", "audit-listing-with-exclusion-missing", "TestNativeAuditListingPresence/with-exclusion/missing", "TestNativeAuditListingPresence/missing", fsapp.ListOperation},
		{"protected-hardlink", "audit-target-present", "TestNativeAuditLinkPresence/protected/default/target/audit-hardlink", "TestNativeAuditLinkPresence/protected/default/source/audit-hardlink", fsapp.CopyOperation},
		{"ordinary-hardlink", "allow-complete", "TestNativeAuditLinkPresence/ordinary/ordinary-hardlink", "TestNativeAuditLinkAvailabilityAndBinding/replaced-target", fsapp.ReadOperation},
	} {
		t.Run(scenario.label, func(t *testing.T) {
			key := execution.OperationKey{Name: scenario.operation, Variant: execution.DefaultVariant}
			required := rootPolicyNativeEvidence(key, scenario.name)
			if _, err := rootPolicyObservedNativeChecks(required, passed); err != nil {
				t.Fatal(err)
			}
			checkNativeProofOmission(t, required, passed, scenario.test, scenario.otherTest)
		})
	}
}

var sharedNativeRootProofs struct {
	sync.Mutex
	consumer string
	passed   map[string]bool
}

func runRootPolicyNativeProofs(t *testing.T) map[string]bool {
	t.Helper()
	sharedNativeRootProofs.Lock()
	defer sharedNativeRootProofs.Unlock()
	// The production and annotation matrices need the same actual native
	// events. Share a successful run with the other matrix in this binary.
	if sharedNativeRootProofs.passed != nil && sharedNativeRootProofs.consumer != t.Name() {
		passed := sharedNativeRootProofs.passed
		sharedNativeRootProofs.passed = nil
		return passed
	}
	sharedNativeRootProofs.passed = nil
	const focused = "^(TestNativeAudit(OperandPresence|ListingPresence|LinkPresence|LinkAvailabilityAndBinding)|TestAuthorizationOfEachNativeMkdirEffect|TestLinkPolicyDeterministicProtectedDrift|TestProtectedRecursiveDeleteMaintainsSymlinkEntryIdentity|TestRetainedNativeRootReplacement)$"
	cmd := exec.CommandContext(t.Context(), "go", "test", "-json", "-count=1", "-run", focused, "./internal/fs", "./internal/execution")
	cmd.Dir = filepath.Join("..", "..")
	output, runErr := cmd.Output()
	passed := make(map[string]bool)
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var event struct{ Package, Test, Action, OutputType, Output string }
		if err := decoder.Decode(&event); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("invalid native Go test event: %v", err)
		}
		if runErr != nil && event.OutputType == "error" {
			t.Log(strings.TrimSpace(event.Output))
		}
		retained := strings.HasPrefix(event.Test, "TestRetainedNativeRootReplacement/")
		if event.Test != "" && event.Action == "pass" &&
			(event.Package == "github.com/thomasweidner/flashgate-mcp/internal/fs" && !retained ||
				event.Package == "github.com/thomasweidner/flashgate-mcp/internal/execution" && retained) {
			passed[event.Test] = true
		}
	}
	if runErr != nil {
		if failed, ok := runErr.(*exec.ExitError); ok && len(failed.Stderr) != 0 {
			t.Logf("native test runner stderr: %s", failed.Stderr)
		}
		t.Fatalf("native proof tests failed: %v", runErr)
	}
	sharedNativeRootProofs.consumer = t.Name()
	sharedNativeRootProofs.passed = maps.Clone(passed)
	return passed
}

func rootPolicyWireCases(route mcptest.AuthorizationRoute, wire mcpOperationCase) []mcptest.AuthorizationCase {
	var cases []mcptest.AuthorizationCase
	add := func(name, settings, outcome string, boundary mcptest.AuthorizationBoundary, changeArgs func(map[string]json.RawMessage)) {
		cases = append(cases, runAuthorizationWireCase(route, wire, name, settings, boundary, outcome, "", changeArgs))
	}
	allow := mcptest.AuthorizationAllowed
	deny := mcptest.AuthorizationDeniedBeforeDispatch
	add("named-policy-inheritance", "inherited", wire.variant, allow, nil)
	add("explicit-root-overrides", "overridden", wire.variant, allow, nil)
	add("deny-all-exact-id", "deny-all-alias", "access_denied", deny, nil)
	replaceRoot := func(field, id string) func(map[string]json.RawMessage) {
		return func(arguments map[string]json.RawMessage) {
			if id == "" {
				delete(arguments, field)
			} else {
				arguments[field] = json.RawMessage(strconv.Quote(id))
			}
		}
	}
	switch route.Operation.Name {
	case fsapp.CopyOperation, fsapp.MoveOperation:
		for _, operand := range []string{"source", "target"} {
			field := operand + "_root_id"
			add("unknown-"+operand+"-root", "work", "invalid_arguments", deny, replaceRoot(field, "unknown"))
			add("missing-"+operand+"-root", "work", "invalid_arguments", deny, replaceRoot(field, ""))
			add("physical-alias-as-"+operand, "same-path-alias", "unsupported_operation", deny, replaceRoot(field, "peer"))
			add("distinct-root-as-"+operand, "separate-root", "unsupported_operation", deny, replaceRoot(field, "peer"))
		}
	default:
		add("unknown-root", "work", "invalid_arguments", deny, replaceRoot("root_id", "unknown"))
		add("wrong-case-root", "work", "invalid_arguments", deny, replaceRoot("root_id", "Work"))
		add("missing-root", "work", "invalid_arguments", deny, replaceRoot("root_id", ""))
	}
	switch route.Operation.Name {
	case fsapp.WriteOperation, fsapp.MkdirOperation, fsapp.DeleteOperation, fsapp.CopyOperation, fsapp.MoveOperation:
		add("profile-denied", "profile-denied", "invalid_params", deny, nil)
		add("risk-denied", "risk-denied", "invalid_params", deny, nil)
	}
	cases = append(cases, rootPolicyWireNativeCases(route, wire)...)
	cases = append(cases, rootPolicyResultBudgetCases(route, wire)...)
	cases = append(cases, rootPolicyAuditProtectionCases(route, wire)...)
	if route.Operation.Name == fsapp.CopyOperation {
		cases = append(cases,
			rootPolicyAuditCopyCase(route, wire, "audited-copy", ""),
			rootPolicyAuditCopyCase(route, wire, "audit-store-source", execution.Source),
			rootPolicyAuditCopyCase(route, wire, "audit-store-target", execution.Target),
		)
	}
	return cases
}

func rootPolicyResultBudgetCases(route mcptest.AuthorizationRoute, wire mcpOperationCase) []mcptest.AuthorizationCase {
	var cases []mcptest.AuthorizationCase
	for _, budget := range []struct {
		prefix   string
		delta    int
		boundary mcptest.AuthorizationBoundary
		outcome  string
	}{
		{"result-limit-exact-", 0, mcptest.AuthorizationAllowed, wire.variant},
		{"result-limit-exceeded-", -1, mcptest.AuthorizationDeniedAfterDispatch, "limit_exceeded"},
	} {
		name := budget.prefix + wire.authorizationOutcomeKey()
		cases = append(cases, mcptest.AuthorizationCase{
			Name: name, Boundary: budget.boundary, Outcome: budget.outcome,
			Exercise: func(t *testing.T) mcptest.AuthorizationObservation {
				limit := rootPolicyReceiptSize(t, route, wire) + budget.delta
				setting := fmt.Sprintf("work.max_result_size = %d\n", limit)
				return runAuthorizationWireCase(route, wire, name, "work", budget.boundary, budget.outcome, setting, nil).Exercise(t)
			},
		})
	}
	return cases
}

func rootPolicyReceiptSize(t *testing.T, route mcptest.AuthorizationRoute, wire mcpOperationCase) int {
	t.Helper()
	registry, _ := authorizationWireRegistryWithOverrides(t, wire.setup, "work", "", authorizationWirePolicy(route.Protocol))
	measure := func() int {
		response := wireAuthorizationCall(t, t.Context(), registry, route, json.RawMessage(wire.success.arguments), wire.metadata)
		raw := response["result"]
		var envelope struct {
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil || envelope.IsError {
			t.Fatalf("unbounded wire control did not return a receipt: %v", err)
		}
		return len(raw)
	}
	size := measure()
	if route.Operation.Name == fsapp.MkdirOperation {
		// Mkdir must admit both outcomes before creating a native directory.
		size = max(size, measure())
	}
	return size
}

func rootPolicyAuditProtectionCases(route mcptest.AuthorizationRoute, wire mcpOperationCase) []mcptest.AuthorizationCase {
	var cases []mcptest.AuthorizationCase
	add := func(name, field, value, outcome string) {
		cases = append(cases, runAuthorizationWireCase(route, wire, name, "audit-protection",
			mcptest.AuthorizationDeniedAfterDispatch, outcome, "", func(arguments map[string]json.RawMessage) {
				arguments[field] = json.RawMessage(strconv.Quote(value))
			}))
	}
	const present = "reserved-audit/present/bound.txt"
	const missing = "reserved-audit/absent/leaf.txt"
	switch route.Operation.Name {
	case fsapp.CopyOperation, fsapp.MoveOperation:
		for _, role := range []string{"source", "target"} {
			add("audit-"+role+"-present", role, present, "access_denied")
			add("audit-"+role+"-missing", role, missing, "access_denied")
		}
		add("ordinary-source-missing", "source", "absent.txt", "not_found")
	case fsapp.ListOperation, fsapp.MkdirOperation:
		add("audit-operand-present", "path", "reserved-audit/present", "access_denied")
		add("audit-operand-missing", "path", "reserved-audit/absent", "access_denied")
		if route.Operation.Name == fsapp.ListOperation {
			cases = append(cases, rootPolicyAuditListingCases(route, wire)...)
		}
	default:
		add("audit-operand-present", "path", present, "access_denied")
		add("audit-operand-missing", "path", missing, "access_denied")
	}
	return cases
}

func rootPolicyAuditListingCases(route mcptest.AuthorizationRoute, wire mcpOperationCase) []mcptest.AuthorizationCase {
	wire.setup = func(root string) error {
		listing := filepath.Join(root, "listed")
		if err := os.Mkdir(listing, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(listing, "sibling.txt"), []byte("sibling"), 0o600); err != nil {
			return err
		}
		if err := os.Symlink(filepath.Join("..", "reserved-audit", "present", "bound.txt"), filepath.Join(listing, "linked.txt")); err != nil {
			return err
		}
		return os.Symlink("linked.txt", filepath.Join(listing, "chain.txt"))
	}
	wire.success.want = []any{map[string]any{"name": "sibling.txt", "is_dir": false, "size": json.Number("7")}}
	var cases []mcptest.AuthorizationCase
	for _, phase := range []struct {
		name, policy string
		exclusion    bool
	}{
		{"audit-listing-present", "audit-protection", false}, {"audit-listing-missing", "audit-protection-missing", false},
		{"audit-listing-with-exclusion-present", "audit-protection", true},
		{"audit-listing-with-exclusion-missing", "audit-protection-missing", true},
	} {
		fixture := wire
		settings := "work.follow_symbolic_links = true\n"
		if phase.exclusion {
			settings += "work.excluded_paths = ['listed/excluded.txt']\n"
			fixture.setup = func(root string) error {
				if err := wire.setup(root); err != nil {
					return err
				}
				return os.WriteFile(filepath.Join(root, "listed", "excluded.txt"), []byte("excluded witness"), 0o600)
			}
		}
		cases = append(cases, runAuthorizationWireCase(route, fixture, phase.name, phase.policy,
			mcptest.AuthorizationAllowed, wire.variant, settings, func(args map[string]json.RawMessage) {
				args["path"] = json.RawMessage(`"listed"`)
			}))
	}
	return cases
}

func rootPolicyWireNativeCases(route mcptest.AuthorizationRoute, wire mcpOperationCase) []mcptest.AuthorizationCase {
	var cases []mcptest.AuthorizationCase
	allow := mcptest.AuthorizationAllowed
	late := mcptest.AuthorizationDeniedAfterDispatch
	const restrictedTypes = "work.allowed_extensions = ['.md']\n"
	switch route.Operation.Name {
	case fsapp.ListOperation:
		filtered := wire
		filtered.success.want = []any{}
		cases = append(cases, runAuthorizationWireCase(route, filtered, "filtered-by-type", "work", allow, wire.variant, restrictedTypes, nil))
	case fsapp.MkdirOperation:
		cases = append(cases, runAuthorizationWireCase(route, wire, "directory-independent-of-type", "work", allow, wire.variant,
			restrictedTypes, func(arguments map[string]json.RawMessage) {
				arguments["path"] = json.RawMessage(`"directory.txt"`)
			}))
	default:
		cases = append(cases, runAuthorizationWireCase(route, wire, "denied-by-type", "work", late, "access_denied", restrictedTypes, nil))
	}
	limit := func(dimension string, ceiling int) {
		setting := "work.max_" + dimension + "_size = %d\n"
		cases = append(cases,
			runAuthorizationWireCase(route, wire, dimension+"-limit-exact", "work", allow, wire.variant, fmt.Sprintf(setting, ceiling), nil),
			runAuthorizationWireCase(route, wire, dimension+"-limit-exceeded", "work", late, "limit_exceeded", fmt.Sprintf(setting, ceiling-1), nil),
		)
	}
	switch route.Operation.Name {
	case fsapp.ListOperation:
		limit("scan", len("seed.txt"))
	case fsapp.ReadOperation:
		limit("file", len("seed"))
	case fsapp.WriteOperation:
		limit("file", len("new"))
		limit("write", len("new"))
	case fsapp.DeleteOperation:
		if route.Operation.Variant == "recursive" {
			limit("scan", len("first.txt")+len("second.txt"))
		}
	case fsapp.CopyOperation:
		limit("file", len("seed"))
		limit("write", len("seed"))
		limit("scan", len("seed"))
	}
	return cases
}
