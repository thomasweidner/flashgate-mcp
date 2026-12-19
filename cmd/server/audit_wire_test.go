package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

type wireAuditFinalizationError struct {
	class           string
	elapsed, budget time.Duration
}

func (e *wireAuditFinalizationError) Error() string {
	return fmt.Sprintf("audit finalization failed: class=%s elapsed=%s budget=%s", e.class, e.elapsed, e.budget)
}

func finalizeWireAudit(lifecycle startAudit, budget time.Duration) *wireAuditFinalizationError {
	started := time.Now()
	err := lifecycle.closeWithin(context.Background())
	elapsed := time.Since(started)
	if err == nil {
		return nil
	}
	class := "close_failed"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		class = "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		class = "canceled"
	case isOnlyAuditUnavailable(err):
		class = "unavailable"
	}
	return &wireAuditFinalizationError{class: class, elapsed: elapsed, budget: budget}
}

func isOnlyAuditUnavailable(err error) bool {
	for err != nil {
		if err == audit.ErrUnavailable {
			return true
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			children := joined.Unwrap()
			if len(children) != 1 {
				return false
			}
			err = children[0]
		} else {
			err = errors.Unwrap(err)
		}
	}
	return false
}

type wireAuditCompletion func() *wireAuditFinalizationError

func wireAuditFinalizer(t *testing.T, lifecycle startAudit, budget time.Duration, allowUnavailable bool) wireAuditCompletion {
	t.Helper()
	finalized := false
	var failure *wireAuditFinalizationError
	finish := wireAuditCompletion(func() *wireAuditFinalizationError {
		if !finalized {
			finalized = true
			failure = finalizeWireAudit(lifecycle, budget)
		}
		return failure
	})
	t.Cleanup(func() {
		if !finalized {
			finish.require(t, allowUnavailable)
		}
	})
	return finish
}

func (finish wireAuditCompletion) require(t *testing.T, allowUnavailable bool) {
	t.Helper()
	if failure := finish(); failure != nil {
		if allowUnavailable && failure.class == "unavailable" {
			t.Log(failure)
		} else {
			t.Fatal(failure)
		}
	}
}

func (finish wireAuditCompletion) read(readback func() []wireAuditEvent) ([]wireAuditEvent, *wireAuditFinalizationError) {
	if failure := finish(); failure != nil {
		return nil, failure
	}
	return readback(), nil
}

func TestWireAuditFinalization(t *testing.T) {
	const budget = 2 * time.Second
	for _, tc := range []struct {
		name        string
		closeResult func(context.Context) error
		want        string
	}{
		{"success", func(context.Context) error { return nil }, ""},
		{"unavailable", func(context.Context) error {
			return errors.Join(fmt.Errorf("private fixture detail: %w", audit.ErrUnavailable), nil)
		}, "audit finalization failed: class=unavailable elapsed=0s budget=2s"},
		{"unavailable_with_close_error", func(context.Context) error {
			return fmt.Errorf("private fixture detail: %w", errors.Join(audit.ErrUnavailable, errors.New("private close detail")))
		}, "audit finalization failed: class=close_failed elapsed=0s budget=2s"},
		{"deadline", func(parent context.Context) error {
			ctx, cancel := context.WithTimeout(parent, budget)
			defer cancel()
			<-ctx.Done()
			return fmt.Errorf("private fixture detail: %w", ctx.Err())
		}, "audit finalization failed: class=deadline_exceeded elapsed=2s budget=2s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				t.Cleanup(func() {
					if calls != 1 {
						t.Errorf("audit finalized %d times including cleanup, want once", calls)
					}
				})
				lifecycle := startAudit{close: func(ctx context.Context) error {
					calls++
					return tc.closeResult(ctx)
				}}
				finish := wireAuditFinalizer(t, lifecycle, budget, false)
				reads := 0
				events, failure := finish.read(func() []wireAuditEvent {
					if calls != 1 {
						t.Fatalf("audit readback started after %d finalizations, want one", calls)
					}
					reads++
					return []wireAuditEvent{{Phase: "segment"}}
				})
				got := ""
				if failure != nil {
					got = failure.Error()
				}
				if got != tc.want {
					t.Errorf("audit finalization reported %q, want %q", got, tc.want)
				}
				if tc.want == "" {
					if reads != 1 || len(events) != 1 || events[0].Phase != "segment" {
						t.Errorf("successful finalization made %d readbacks and returned %d events", reads, len(events))
					}
				} else if reads != 0 || events != nil {
					t.Errorf("failed finalization made %d readbacks and returned %d events", reads, len(events))
				}
			})
		})
	}
	t.Run("cleanup_only_expected_unavailability", func(t *testing.T) {
		calls := 0
		t.Cleanup(func() {
			if calls != 1 {
				t.Errorf("audit finalized %d times during cleanup, want once", calls)
			}
		})
		wireAuditFinalizer(t, startAudit{close: func(context.Context) error {
			calls++
			return errors.Join(audit.ErrUnavailable)
		}}, budget, true)
		if calls != 0 {
			t.Fatal("audit finalized before cleanup")
		}
	})
}

func TestProductionAuditFailurePolicy(t *testing.T) {
	testProductionAuditFailurePolicy(t, nil, execution.MCP20251125)
}

func TestStatelessAuditFailurePolicy(t *testing.T) {
	testProductionAuditFailurePolicy(t, nil, execution.MCP20260728)
}

func TestAnnotationAuthorizationAuditFailurePolicy(t *testing.T) {
	for _, treatment := range annotationWireTreatments() {
		if treatment.full {
			t.Run(treatment.name, func(t *testing.T) { testProductionAuditFailurePolicy(t, &treatment.data, execution.MCP20251125) })
		}
	}
}

func TestAnnotationAuthorizationAuditPriority(t *testing.T) {
	for _, treatment := range annotationWireTreatments() {
		if treatment.full {
			t.Run(treatment.name, func(t *testing.T) { testAnnotationAuthorizationAuditPriority(t, &treatment.data) })
		}
	}
}

func testAnnotationAuthorizationAuditPriority(t *testing.T, metadata *annotationWireMetadata) {
	t.Helper()
	root := t.TempDir()
	source, store := filepath.Join(root, "flashgate_config.toml"), filepath.Join(root, "audit")
	const payload = "private-read-fixture"
	testconfig.Write(t, filepath.Join(root, "seed.txt"), []byte(payload))
	testconfig.Write(t, source, []byte(configDocument(t, root, "work.allowed_capabilities=['files.read']\n"+profileSettings(false)+
		"[audit]\nmax_queue_events=1\nmax_batch_events=1\n")))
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
	finishAudit := wireAuditFinalizer(t, lifecycle, cfg.Audit().Recorder.Shutdown, false)
	if err := admitProfile(registry); err != nil {
		t.Fatal(err)
	}
	route := mcptest.AuthorizationRoute{Tool: "read_file", Protocol: execution.MCP20251125}
	read := wireAuthorizationCall(t, t.Context(), registry, route, json.RawMessage(`{"root_id":"work","path":"seed.txt"}`), metadata)
	result, err := mcptest.DecodeSplitCallToolResult(read["result"])
	if err != nil || result.IsError || result.TextContent != payload {
		t.Fatalf("read control was not admitted: %v", err)
	}
	route.Tool = "write_file"
	before := authorizationDiskState(t, root)
	var observed mcpObservedExecution
	write := wireAuthorizationCall(t, observed.context(t.Context()), registry, route,
		json.RawMessage(`{"root_id":"work","path":"protected.txt","content":"unsent-write-fixture"}`), metadata)
	result, err = mcptest.DecodeCallToolResult(write["result"])
	if err != nil || !result.IsError || result.HasStructuredContent ||
		result.TextContent.(map[string]any)["category"] != "access_denied" ||
		len(observed.operations) != 0 || len(observed.results) != 0 || !maps.Equal(before, authorizationDiskState(t, root)) {
		t.Fatalf("write did not deny before the backend and release: %v", err)
	}
	// Admission fills the queue before the recorder drains it. A denied
	// operation must displace an ordinary read despite client priority claims.
	lifecycle.start()
	events := readFinalizedWireAudit(t, finishAudit, store, payload, root, "unsent-write-fixture", "protected.txt", "fixture-administrator")
	var decisions []wireAuditEvent
	for _, event := range events {
		if event.Phase == "decision" {
			decisions = append(decisions, event)
		}
	}
	if len(decisions) != 1 || decisions[0].Reason != audit.RootDenied || decisions[0].Operation != "filesystem.write" ||
		decisions[0].Risk != uint8(capability.RiskMutation) || decisions[0].Caller == "" ||
		decisions[0].Effective != "" || decisions[0].Backend != "" || len(decisions[0].Operands) != 0 {
		t.Fatalf("audit pressure lost or exposed the denied decision: %+v", decisions)
	}
}

func testProductionAuditFailurePolicy(t *testing.T, metadata *annotationWireMetadata, version execution.Protocol) {
	t.Helper()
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
			settings := "work.allowed_capabilities = ['files.read', 'files.write']\n" + profileSettings(false) +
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
			registry, lifecycle, err := createRuntimeToolRegistry(roots, cfg, serverOptionsFromConfig(cfg, &stderr).Diagnostics)
			if err != nil {
				t.Fatal(err)
			}
			finishAudit := wireAuditFinalizer(t, lifecycle, cfg.Audit().Recorder.Shutdown, !tc.healthy)
			if err := admitProfileForRevisions(registry, authorizationWirePolicy(version)); err != nil {
				t.Fatal(err)
			}
			lifecycle.start()
			route := mcptest.AuthorizationRoute{Tool: "write_file", Protocol: version}
			arguments := json.RawMessage(`{"root_id":"work","path":"write.txt","content":"product-payload-sentinel"}`)
			var observed mcpObservedExecution
			response := wireAuthorizationCall(t, observed.context(t.Context()), registry, route, arguments, metadata)
			raw := response["result"]
			if version == execution.MCP20260728 {
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(raw, &fields); err != nil {
					t.Fatal(err)
				}
				mcpCheckRevisionResult(t, fields, string(version), false)
				raw = mcpResultEnvelope(t, fields)
			}
			result, err := mcptest.DecodeCallToolResult(raw)
			denied := tc.required && !tc.healthy
			if err != nil || result.IsError != denied {
				t.Fatalf("unexpected execution result: %s (%v)", response["result"], err)
			}
			key := execution.OperationKey{Name: fsapp.WriteOperation, Variant: execution.DefaultVariant}
			if denied {
				if len(observed.results) != 0 || result.StructuredContent != nil {
					t.Fatal("failed durable intent released a protected result")
				}
			} else if err := observed.check(key, "complete", true); err != nil {
				t.Fatal(err)
			}
			written, err := os.ReadFile(filepath.Join(root, "write.txt"))
			if denied && !os.IsNotExist(err) || !denied && (err != nil || string(written) != "product-payload-sentinel") {
				t.Fatalf("unexpected effect: %q (%v)", written, err)
			}
			if !tc.healthy {
				finishAudit.require(t, true)
				if !bytes.Contains(stderr.Bytes(), []byte("audit storage unavailable")) {
					t.Fatal("degraded audit was not observable")
				}
				return
			}
			assertWrittenAudit(t, finishAudit, store)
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
				wireAuditFinalizer(t, lifecycle, cfg.Audit().Recorder.Shutdown, !healthy)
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

func TestNamedRootDiscoveryAudit(t *testing.T) {
	const hidden = "concealed_root"
	const title = "concealed display title"
	for _, healthy := range []bool{true, false} {
		t.Run(fmt.Sprintf("healthy=%t", healthy), func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "flashgate_config.toml")
			store := filepath.Join(root, "audit")
			if !healthy {
				testconfig.Write(t, store, []byte("unavailable store"))
			}
			settings := hidden + ".path = " + quotedConfigPath(t, root) + "\n" +
				hidden + ".title = '" + title + "'\n" + hidden + ".allowed_capabilities = []\n" +
				"[audit]\nfailure_policy = 'audit_required'\nrequired_operations = ['roots.info','roots.list']\n"
			testconfig.Write(t, source, []byte(configDocument(t, root, settings)))
			deps := defaultBootstrapDependencies(source)
			cfg, err := deps.loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			domain, err := deps.newRoots(cfg)
			if err != nil {
				t.Fatal(err)
			}
			registry, lifecycle, err := createRuntimeToolRegistry(domain, cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			finishAudit := wireAuditFinalizer(t, lifecycle, cfg.Audit().Recorder.Shutdown, !healthy)
			if err := admitProfile(registry); err != nil {
				t.Fatal(err)
			}
			lifecycle.start()
			router := mcpRouter(registry, false)
			for _, tool := range []string{"list_roots", "get_root_info"} {
				args := "{}"
				if tool == "get_root_info" {
					args = `{"root_id":"work"}`
				}
				result := discoveryCall(t, router, protocol.ProtocolVersion, tool, args)
				if !healthy {
					discoveryError(t, result, "access_denied")
				} else if result["structuredContent"] == nil {
					t.Fatal("authorized discovery response was withheld")
				}
			}
			result := discoveryCall(t, router, protocol.ProtocolVersion, "get_root_info", fmt.Sprintf(`{"root_id":%q}`, hidden))
			if !healthy {
				discoveryError(t, result, "access_denied")
				return
			}
			discoveryError(t, result, "not_found")
			events := readFinalizedWireAudit(t, finishAudit, store, hidden, title)
			correlated := map[string][]string{}
			for _, event := range events {
				if event.Operation != "roots.info" && event.Operation != "roots.list" {
					continue
				}
				if len(event.Operands) != 0 || event.Risk != 1 || string(event.Request) == "" {
					t.Fatalf("unsafe or unbound audit event: %+v", event)
				}
				correlated[string(event.Request)] = append(correlated[string(event.Request)], event.Phase)
			}
			if len(correlated) != 3 {
				t.Fatalf("expected three separate request correlations, got %d", len(correlated))
			}
			for _, phases := range correlated {
				if !slices.Equal(phases, []string{"decision", "intent", "outcome"}) {
					t.Fatalf("incomplete audit correlation: %v", phases)
				}
			}
		})
	}
}

func TestProductionAuthorizationAudit(t *testing.T) {
	const target = "protected-fixture.txt"
	const payload = "authorization-audit-sentinel"
	for _, tc := range []struct {
		name, settings, extra string
		reason                audit.Reason
	}{
		{"allowed", "work.allowed_capabilities=['files.read','files.write']\n" + profileSettings(false), "", audit.Allowed},
		{"root denied", "work.allowed_capabilities=['files.read']\n" + profileSettings(false), "", audit.RootDenied},
		{"catalog denied", "work.allowed_capabilities=['files.read','files.write']\n", "", audit.Denied},
		{"risk ceiling hides mutation", "work.allowed_capabilities=['files.read','files.write']\n" + profileSettings(false) + "max_risk='read'\n", "", audit.Denied},
		{"untrusted argument", "work.allowed_capabilities=['files.read','files.write']\n" + profileSettings(false), `,"caller":"untrusted-fixture"`, audit.Invalid},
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
			finishAudit := wireAuditFinalizer(t, lifecycle, cfg.Audit().Recorder.Shutdown, false)
			if err := admitProfile(registry); err != nil {
				t.Fatal(err)
			}
			lifecycle.start()
			call := fmt.Sprintf(`{"name":"write_file","arguments":{"root_id":"work","path":%q,"content":%q%s}}`, target, payload, tc.extra)
			response, raw := runCallToolWireRequest(t, registry, call)
			finishAudit.require(t, false)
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
			if tc.reason == audit.Denied {
				protected = append(protected, "write_file")
			}
			events := readFinalizedWireAudit(t, finishAudit, store, protected...)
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
			// Allow for native audit-store latency in the authorization matrices.
			// TestWireAuditFinalization covers the two-second deadline separately.
			configPath := writeConfig(t, configDocument(t, root, "work.allowed_capabilities=['files.read','files.write']\n"+
				profileSettings(false)+"[audit]\nflush_timeout = '10 s'\nstore_path="+quotedConfigPath(t, store)+"\n"))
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
			finishAudit := wireAuditFinalizer(t, lifecycle, cfg.Audit().Recorder.Shutdown, false)
			if err := admitProfileForRevisions(registry, authorizationWirePolicy(route.Protocol)); err != nil {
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
			before := authorizationDiskState(t, data)
			var observed mcpObservedExecution
			response, requestMetadata := observeAuthorizationWireCall(t, observed.context(t.Context()), registry, route, canonicalMCP(t, arguments), wire.metadata)
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(response["result"], &raw); err != nil {
				t.Fatalf("missing audited tool result: %v", err)
			}
			result, err := mcptest.DecodeCallToolResult(mcpResultEnvelope(t, raw))
			if err != nil || result.IsError != (blocked != "") {
				t.Fatalf("unexpected audited copy result: %v", err)
			}
			observation := mcptest.AuthorizationObservation{Operations: observed.operations, Results: observed.results, RequestMetadata: requestMetadata}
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
			events := readFinalizedWireAudit(t, finishAudit, store, payload, reserved, filepath.ToSlash(root))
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
	ioOutcome := outcome.Counters.IO
	operands[0].Relative, operands[1].Relative = source, target
	if intent.Parent != decision.ID || outcome.Parent != intent.ID || intent.Backend != string(route.Backend) ||
		intent.Effective == "" || !bytes.Equal(decision.Request, intent.Request) || !slices.Equal(intent.Operands, operands) ||
		outcome.Reason != audit.Completed || outcome.Counters.ReadBytes == nil || *outcome.Counters.ReadBytes != size ||
		outcome.Counters.WrittenBytes == nil || *outcome.Counters.WrittenBytes != size ||
		ioOutcome == nil || ioOutcome.Effect != audit.IOComplete || ioOutcome.ReleaseReason != audit.Completed ||
		ioOutcome.ExpectedBytes == nil || *ioOutcome.ExpectedBytes != size || ioOutcome.SourceClose != "applied" ||
		ioOutcome.DestinationClose != "applied" {
		t.Fatal("copy audit did not bind the executed operands, backend and measured bytes")
	}
}

func readFinalizedWireAudit(t *testing.T, finish wireAuditCompletion, store string, protected ...string) []wireAuditEvent {
	t.Helper()
	events, failure := finish.read(func() []wireAuditEvent {
		return readWireAudit(t, store, protected...)
	})
	if failure != nil {
		t.Fatal(failure)
	}
	return events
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

func assertWrittenAudit(t *testing.T, finish wireAuditCompletion, store string) {
	t.Helper()
	events := readFinalizedWireAudit(t, finish, store, "product-payload-sentinel")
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
