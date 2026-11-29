package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

func TestProductionAuditFailurePolicy(t *testing.T) {
	for _, tc := range []struct {
		mode     string
		required bool
		healthy  bool
	}{
		{"operation_first", false, true},
		{"operation_first", false, false},
		{"audit_required", true, true},
		{"audit_required", true, false},
	} {
		t.Run(fmt.Sprintf("%s/healthy=%v", tc.mode, tc.healthy), func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "flashgate_config.toml")
			store := filepath.Join(root, "audit")
			if !tc.healthy {
				testconfig.Write(t, store, []byte("owned fixture of the wrong type"))
			}
			settings := "work.access = ['files.read', 'files.write']\n" + profileSettings(false) +
				"[audit]\nfailure_policy = '" + tc.mode + "'\n"
			if tc.required {
				settings += "required_operations = ['filesystem.write']\nrequired_intent_timeout = '5 s'\n"
			}
			testconfig.Write(t, source, []byte(configDocument(t, root, settings)))
			deps := defaultBootstrapDependencies(source)
			cfg, err := deps.loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			roots, err := deps.newRoots(cfg)
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			registry, lifecycle, err := createAuditedToolRegistry(roots, cfg, serverOptionsFromConfig(cfg, &stderr).Diagnostics)
			if err != nil {
				t.Fatal(err)
			}
			defer lifecycle.stop()
			if err := admitProfile(registry); err != nil {
				t.Fatal(err)
			}
			lifecycle.start()
			response, raw := runCallToolWireRequest(t, registry,
				`{"name":"write_file","arguments":{"root_id":"work","path":"write.txt","content":"product-payload-sentinel"}}`)
			result, err := mcptest.DecodeCallToolResult(response.Result)
			denied := tc.required && !tc.healthy
			if err != nil || result.IsError != denied {
				t.Fatalf("unexpected execution result: %s (%v)", raw, err)
			}
			written, err := os.ReadFile(filepath.Join(root, "write.txt"))
			if denied && !os.IsNotExist(err) || !denied && (err != nil || string(written) != "product-payload-sentinel") {
				t.Fatalf("unexpected effect: %q (%v)", written, err)
			}
			lifecycle.stop()
			if !tc.healthy {
				if !bytes.Contains(stderr.Bytes(), []byte("audit storage unavailable")) {
					t.Fatal("degraded audit was not observable")
				}
				return
			}
			assertWrittenAudit(t, store)
		})
	}
}

func TestProductionMetadataAuditAdmission(t *testing.T) {
	for _, mode := range []string{"operation_first", "audit_required"} {
		for _, healthy := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/healthy=%v", mode, healthy), func(t *testing.T) {
				root := t.TempDir()
				source := filepath.Join(root, "flashgate_config.toml")
				if !healthy {
					testconfig.Write(t, filepath.Join(root, "audit"), []byte("unavailable store"))
				}
				if err := os.WriteFile(filepath.Join(root, "present.txt"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				settings := "[audit]\nfailure_policy = '" + mode + "'\n"
				if mode == "audit_required" {
					settings += "required_operations = ['filesystem.stat']\n"
				}
				testconfig.Write(t, source, []byte(configDocument(t, root, settings)))
				deps := defaultBootstrapDependencies(source)
				cfg, err := deps.loadConfig()
				if err != nil {
					t.Fatal(err)
				}
				roots, err := deps.newRoots(cfg)
				if err != nil {
					t.Fatal(err)
				}
				registry, lifecycle, err := createRuntimeToolRegistry(roots, cfg, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer lifecycle.stop()
				if err := admitProfile(registry); err != nil {
					t.Fatal(err)
				}
				lifecycle.start()
				for _, path := range []string{"present.txt", "missing.txt", "missing/child.txt"} {
					params := fmt.Sprintf(`{"name":"get_path_info","arguments":{"root_id":"work","path":%q}}`, path)
					response, raw := runCallToolWireRequest(t, registry, params)
					got, err := mcptest.DecodeCallToolResult(response.Result)
					denied := mode == "audit_required" && !healthy
					if err != nil || got.IsError != denied || got.HasStructuredContent == denied {
						t.Fatalf("%s: %s (%v)", path, raw, err)
					}
					if denied {
						payload := got.TextContent.(map[string]any)
						if payload["category"] != "access_denied" {
							t.Fatalf("unexpected denial for %s: %s", path, raw)
						}
					} else {
						metadata, ok := got.StructuredContent.(map[string]any)
						if !ok || metadata["exists"] != (path == "present.txt") {
							t.Fatalf("wrong metadata for %s: %s", path, raw)
						}
					}
				}
			})
		}
	}
}

func TestProductionAuthorizationAudit(t *testing.T) {
	const target = "protected-fixture.txt"
	const payload = "authorization-audit-sentinel"
	for _, tc := range []struct {
		name, settings, extra string
		reason                audit.Reason
	}{
		{"allowed", "work.access=['files.read','files.write']\n" + profileSettings(false), "", audit.Allowed},
		{"root denied", "work.access=['files.read']\n" + profileSettings(false), "", audit.RootDenied},
		{"catalog denied", "work.access=['files.read','files.write']\n", "", audit.Denied},
		{"untrusted argument", "work.access=['files.read','files.write']\n" + profileSettings(false), `,"caller":"untrusted-fixture"`, audit.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "flashgate_config.toml")
			store := filepath.Join(root, "audit")
			testconfig.Write(t, source, []byte(configDocument(t, root, tc.settings)))
			deps := defaultBootstrapDependencies(source)
			cfg, err := deps.loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			roots, err := deps.newRoots(cfg)
			if err != nil {
				t.Fatal(err)
			}
			registry, lifecycle, err := createRuntimeToolRegistry(roots, cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer lifecycle.stop()
			if err := admitProfile(registry); err != nil {
				t.Fatal(err)
			}
			lifecycle.start()
			call := fmt.Sprintf(`{"name":"write_file","arguments":{"root_id":"work","path":%q,"content":%q%s}}`, target, payload, tc.extra)
			response, raw := runCallToolWireRequest(t, registry, call)
			lifecycle.stop()
			if tc.reason == audit.Denied {
				if response.Error == nil || response.Error.Code != protocol.ErrInvalidParams || response.Result != nil {
					t.Fatalf("catalog denial disclosed a result: %s", raw)
				}
			} else {
				result, err := mcptest.DecodeCallToolResult(response.Result)
				if err != nil || result.IsError != (tc.reason != audit.Allowed) {
					t.Fatalf("unexpected authorization response: %s (%v)", raw, err)
				}
				if result.IsError {
					want := "access_denied"
					if tc.reason == audit.Invalid {
						want = "invalid_arguments"
					}
					if result.TextContent.(map[string]any)["category"] != want {
						t.Fatalf("request reached the wrong denial boundary: %s", raw)
					}
				}
			}
			data, err := os.ReadFile(filepath.Join(root, target))
			if tc.reason == audit.Allowed {
				if err != nil || string(data) != payload {
					t.Fatalf("allowed write did not publish fixture data: %v", err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("denied write changed or obscured the target state: %v", err)
			}

			protected := []string{payload, "untrusted-fixture"}
			if tc.reason != audit.Allowed {
				protected = append(protected, target)
			}
			events := readWireAudit(t, store, protected...)
			want := []string{"segment", "decision"}
			if tc.reason == audit.Allowed {
				want = append(want, "intent", "outcome")
			}
			phases := make([]string, len(events))
			for i, event := range events {
				phases[i] = event.Phase
			}
			if !slices.Equal(phases, want) {
				t.Fatalf("audit phases %v, want %v", phases, want)
			}
			decision := events[1]
			var request audit.Reference
			if err := json.Unmarshal(decision.Request, &request); err != nil || request.Request == 0 || request.Runtime == "" {
				t.Fatalf("missing trusted request correlation: %v", err)
			}
			if decision.Reason != tc.reason || decision.ID == "" || decision.Caller == "" ||
				decision.Effective != "" || decision.Backend != "" || decision.Parent != "" {
				t.Fatalf("unsafe decision record: %+v", decision)
			}
			if tc.reason == audit.Denied || tc.reason == audit.Invalid {
				if decision.Operation != "" || len(decision.Operands) != 0 {
					t.Fatalf("ingress decision exposed undeclared scope: %+v", decision)
				}
			} else if decision.Operation != "filesystem.write" {
				t.Fatalf("wrong operation in decision: %+v", decision)
			}
			if tc.reason == audit.RootDenied && len(decision.Operands) != 0 {
				t.Fatalf("denied decision exposed operand scope: %+v", decision)
			}
			if tc.reason == audit.Allowed {
				assertAuditWriteCorrelation(t, events[1:])
			}
		})
	}
}

type wireAuditEvent struct {
	ID        string          `json:"id"`
	Parent    string          `json:"parent"`
	Caller    string          `json:"caller"`
	Effective string          `json:"effective"`
	Backend   string          `json:"backend"`
	Phase     string          `json:"phase"`
	Reason    audit.Reason    `json:"reason"`
	Operation string          `json:"operation"`
	Variant   string          `json:"variant"`
	Origin    string          `json:"origin"`
	Profile   string          `json:"profile"`
	Policy    string          `json:"policy"`
	Risk      uint8           `json:"risk"`
	Operands  []audit.Operand `json:"operands"`
	Counters  audit.Counters  `json:"counters"`
	Request   json.RawMessage `json:"correlation"`
}

func rootPolicyAuditCopyCase(route mcptest.AuthorizationRoute, wire mcpOperationCase, name string, blocked execution.OperandRole) mcptest.AuthorizationCase {
	boundary, outcome := mcptest.AuthorizationAllowed, wire.variant
	if blocked != "" {
		boundary, outcome = mcptest.AuthorizationDeniedAfterDispatch, "access_denied"
	}
	return mcptest.AuthorizationCase{
		Name: name, Boundary: boundary, Outcome: outcome,
		Exercise: func(t *testing.T) mcptest.AuthorizationObservation {
			root := t.TempDir()
			data := filepath.Join(root, "data")
			if err := os.Mkdir(data, 0o700); err != nil {
				t.Fatal(err)
			}
			const payload = "native-audit-fixture-data"
			testconfig.Write(t, filepath.Join(data, "seed.txt"), []byte(payload))
			if wire.setup != nil {
				if err := wire.setup(data); err != nil {
					t.Fatal(err)
				}
			}
			store := filepath.Join(root, "protected-audit")
			configPath := writeConfig(t, configDocument(t, root, "work.access=['files.read','files.write']\n"+
				profileSettings(false)+"[audit]\nstore_path="+quotedConfigPath(t, store)+"\n"))
			deps := defaultBootstrapDependencies(configPath)
			cfg, err := deps.loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			roots, err := deps.newRoots(cfg)
			if err != nil {
				t.Fatal(err)
			}
			registry, lifecycle, err := createRuntimeToolRegistry(roots, cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer lifecycle.stop()
			if err := admitProfile(registry); err != nil {
				t.Fatal(err)
			}
			lifecycle.start()

			source, target := "data/seed.txt", "data/copied.txt"
			const reserved = "protected-audit/fixture.txt"
			switch blocked {
			case execution.Source:
				source = reserved
			case execution.Target:
				target = reserved
			}
			arguments := map[string]any{
				"source_root_id": "work", "target_root_id": "work", "source": source, "target": target,
				"overwrite": route.Operation.Variant == "overwrite",
			}
			params := canonicalMCP(t, map[string]any{"name": route.Tool, "arguments": arguments})
			before := authorizationDiskState(t, data)
			var observed mcpObservedExecution
			raw := mcpResultContext(t, observed.context(t.Context()), mcpRouter(registry, false),
				"tools/call", string(params), string(route.Protocol))
			result, err := mcptest.DecodeCallToolResult(canonicalMCP(t, raw))
			if err != nil || result.IsError != (blocked != "") {
				t.Fatalf("unexpected audited copy result: %v", err)
			}
			observation := mcptest.AuthorizationObservation{Operations: observed.operations, Results: observed.results}
			if blocked == "" {
				if result.StructuredContent.(map[string]any)["copied"] != true {
					t.Fatal("allowed audited copy did not release the expected receipt")
				}
				before["copied.txt"] = before["seed.txt"]
				observation.PoststateChanged = true
			} else {
				body := result.TextContent.(map[string]any)
				observation.Denial, _ = body["category"].(string)
				observation.Disclosed = len(body) != 2 || body["message"] != "filesystem error: access denied"
				if observation.Denial != outcome || observation.Disclosed {
					t.Errorf("protected audit operand returned category %q, want %q and the standard error text", observation.Denial, outcome)
				}
			}
			if !maps.Equal(before, authorizationDiskState(t, data)) {
				t.Fatal("audited copy affected unexpected fixture objects")
			}
			lifecycle.stop()
			events := readWireAudit(t, store, payload, reserved, filepath.ToSlash(root))
			assertRootPolicyCopyAudit(t, route, events, source, target, uint64(len(payload)), blocked != "")
			observation.Checks = []mcptest.AuthorizationCheck{
				{Kind: mcptest.AuthorizationAudit},
				{Kind: mcptest.AuthorizationBytes, Operand: execution.Source},
				{Kind: mcptest.AuthorizationBytes, Operand: execution.Target},
				{Kind: mcptest.AuthorizationPoststate},
				{Kind: mcptest.AuthorizationRelease},
			}
			return observation
		},
	}
}

func assertRootPolicyCopyAudit(t *testing.T, route mcptest.AuthorizationRoute, events []wireAuditEvent,
	source, target string, size uint64, denied bool,
) {
	t.Helper()
	phases := []string{"segment", "decision", "intent", "outcome"}
	if denied {
		phases = []string{"segment", "decision", "outcome"}
	}
	actual := make([]string, 0, len(events))
	for _, event := range events {
		actual = append(actual, event.Phase)
	}
	if !slices.Equal(actual, phases) {
		t.Fatalf("audit phases %v, want %v", actual, phases)
	}
	decision, outcome := events[1], events[len(events)-1]
	operands := []audit.Operand{
		{Kind: "filesystem", Role: "source", ID: "work"},
		{Kind: "filesystem", Role: "target", ID: "work"},
	}
	var request audit.Reference
	if err := json.Unmarshal(decision.Request, &request); err != nil || request.Runtime == "" || request.Request == 0 ||
		decision.Operation != string(route.Operation.Name) || decision.Variant != string(route.Operation.Variant) ||
		decision.Origin != string(route.Origin) || decision.Profile != "write" || decision.Policy == "" ||
		decision.Risk != uint8(capability.RiskMutation) || decision.Reason != audit.Allowed ||
		decision.Caller == "" || decision.Effective != "" || decision.Backend != "" || !slices.Equal(decision.Operands, operands) ||
		!bytes.Equal(decision.Request, outcome.Request) {
		t.Fatal("audit decision is not bound to the admitted operation and operands")
	}
	if denied {
		if outcome.Reason != audit.NativeDenied || outcome.Parent != decision.ID || outcome.Backend != "" ||
			outcome.Counters.ReadBytes != nil || outcome.Counters.WrittenBytes != nil {
			t.Fatalf("protected audit outcome reason %q, decision parent %t, backend set %t, read/write counters set %t/%t",
				outcome.Reason, outcome.Parent == decision.ID, outcome.Backend != "", outcome.Counters.ReadBytes != nil, outcome.Counters.WrittenBytes != nil)
		}
		return
	}
	intent := events[2]
	operands[0].Relative, operands[1].Relative = source, target
	if intent.Parent != decision.ID || outcome.Parent != intent.ID || intent.Backend != string(route.Backend) ||
		intent.Effective == "" || !bytes.Equal(decision.Request, intent.Request) || !slices.Equal(intent.Operands, operands) ||
		outcome.Reason != audit.Completed || outcome.Counters.ReadBytes == nil || *outcome.Counters.ReadBytes != size ||
		outcome.Counters.WrittenBytes == nil || *outcome.Counters.WrittenBytes != size {
		t.Fatal("copy audit did not bind the executed operands, backend and measured bytes")
	}
}

func readWireAudit(t *testing.T, store string, protected ...string) []wireAuditEvent {
	t.Helper()
	var events []wireAuditEvent
	err := filepath.WalkDir(store, func(path string, entry os.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".jsonl" {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := scanner.Bytes()
			for _, value := range protected {
				if bytes.Contains(line, []byte(value)) {
					t.Fatal("protected fixture data leaked into audit")
				}
			}
			var event wireAuditEvent
			if err := json.Unmarshal(line, &event); err != nil {
				return err
			}
			events = append(events, event)
		}
		return scanner.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func assertWrittenAudit(t *testing.T, store string) {
	t.Helper()
	events := readWireAudit(t, store, "product-payload-sentinel")
	if len(events) != 4 || events[0].Phase != "segment" ||
		events[1].Phase != "decision" || events[2].Phase != "intent" || events[3].Phase != "outcome" {
		t.Fatalf("unexpected event lifecycle: %+v", events)
	}
	assertAuditWriteCorrelation(t, events[1:])
}

func assertAuditWriteCorrelation(t *testing.T, events []wireAuditEvent) {
	t.Helper()
	decision, intent, outcome := events[0], events[1], events[2]
	if decision.Effective != "" || decision.Caller == "" || intent.Effective == "" || intent.Operation != "filesystem.write" ||
		intent.Parent != decision.ID || outcome.Parent != intent.ID ||
		!bytes.Equal(intent.Request, decision.Request) || !bytes.Equal(outcome.Request, decision.Request) {
		t.Fatalf("unbound audit evidence: %+v", events)
	}
}
