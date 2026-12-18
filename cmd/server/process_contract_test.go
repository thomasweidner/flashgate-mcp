package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/diagnostics"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
)

func TestInvocationDispatch(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "selected configuration.toml")
	for _, args := range [][]string{
		nil, {"--mode", "stdio"}, {"--config", configPath},
		{"--mode", "stdio", "--config", configPath},
		{"--config", configPath, "--mode", "stdio"},
	} {
		var output, diagnostics bytes.Buffer
		calls := 0
		want := ""
		if len(args) > 2 || len(args) == 2 && args[0] == "--config" {
			want = configPath
		}
		exit := runMain(t.Context(), args, &output, &diagnostics, func(_ context.Context, selected string) error {
			calls++
			if selected != want {
				t.Errorf("selected %q, want %q", selected, want)
			}
			return nil
		})
		if calls != 1 || exit != 0 || output.Len() != 0 || diagnostics.Len() != 0 {
			t.Fatalf("%v: calls=%d, exit=%d, stdout=%q, stderr=%q", args, calls, exit, &output, &diagnostics)
		}
	}
	for _, test := range []struct {
		args []string
		want int
	}{
		{[]string{"--mode", "proxy", "--config", configPath}, 3},
		{[]string{"--mode", "auto"}, 3},
		{[]string{"--mode", "service"}, 3},
		{[]string{"--mode", "unknown"}, 2},
		{[]string{"--mode", "stdio", "--mode", "proxy"}, 2},
		{[]string{"--mode", "proxy", "--config", "relative.toml"}, 2},
		{[]string{"--root", "work"}, 2},
		{[]string{"--all_roots"}, 2},
		{[]string{"--path", configPath}, 2},
		{[]string{"--json"}, 2},
		{[]string{"check", "--mode", "stdio"}, 2},
		{[]string{"skill", "status", "--client", "codex", "--config", configPath}, 2},
		{[]string{"skill", "status", "--client", "codex", "--project", "relative"}, 2},
		{[]string{"service", "install", "--config", configPath, "--json"}, 3},
		{[]string{"service", "start"}, 3},
		{[]string{"service", "stop"}, 3},
		{[]string{"service", "status", "--json"}, 3},
		{[]string{"service", "uninstall"}, 3},
		{[]string{"service", "uninstall", "--config", configPath}, 2},
		{[]string{"service", "start", "--root", "work"}, 2},
		{[]string{"service", "unknown"}, 2},
	} {
		var output bytes.Buffer
		if got := runMain(t.Context(), test.args, &output, io.Discard, failIfServerRuns(t)); got != test.want || output.Len() != 0 {
			t.Errorf("%v: exit=%d, want=%d, output=%q", test.args, got, test.want, &output)
		}
	}
	var help bytes.Buffer
	if code := runMain(t.Context(), []string{"service", "--help"}, &help, io.Discard, failIfServerRuns(t)); code != 0 ||
		!strings.Contains(help.String(), "service install") || !strings.Contains(help.String(), "service status") {
		t.Fatalf("service help exit=%d, output=%q", code, &help)
	}
}

func TestServiceStatusResultIsSeparateFromState(t *testing.T) {
	inv, err := parseInvocation([]string{"service", "status", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	calls := 0
	result := executeService(t.Context(), inv, &output, func(_ context.Context, request serviceRequest) serviceObservation {
		calls++
		if request.verb != serviceStatus || request.config != "" {
			t.Fatalf("unexpected status request: %+v", request)
		}
		return serviceObservation{state: serviceStateStopped}
	})
	if result.category != success || calls != 1 || strings.TrimSpace(output.String()) != `{"state":"stopped"}` {
		t.Fatalf("status: %d, %d calls, %q", result.category, calls, &output)
	}
	output.Reset()
	result = executeService(t.Context(), inv, &output, func(context.Context, serviceRequest) serviceObservation {
		return serviceObservation{admission: insufficientPrivilege, state: serviceStateStopped}
	})
	if result.category != insufficientPrivilege || output.Len() != 0 {
		t.Fatalf("denied query disclosed state: %d, %q", result.category, &output)
	}
}

func TestServiceManagementObservation(t *testing.T) {
	for _, row := range []struct {
		verb  serviceVerb
		state serviceState
	}{
		{serviceInstall, serviceStateStopped},
		{serviceUninstall, serviceStateAbsent},
		{serviceStart, serviceStateRunning},
		{serviceStop, serviceStateStopped},
	} {
		t.Run(string(row.verb), func(t *testing.T) {
			inv := invocation{service: row.verb, json: true}
			var output bytes.Buffer
			observed := func(_ context.Context, request serviceRequest) serviceObservation {
				if request.verb != row.verb {
					t.Fatalf("dispatched %q instead of %q", request.verb, row.verb)
				}
				return serviceObservation{attempted: true, state: row.state}
			}
			if got := executeService(t.Context(), inv, &output, observed); got.category != success ||
				output.String() != fmt.Sprintf("{\"state\":%q}\n", row.state) {
				t.Fatalf("unexpected management result: %d %q", got.category, &output)
			}
			if got := executeService(t.Context(), inv, failedSkillOutput{}, observed); got.category != operationIncomplete {
				t.Fatalf("missing result delivery returned %d", got.category)
			}
			inv.json = false
			output.Reset()
			if got := executeService(t.Context(), inv, &output, observed); got.category != success || output.Len() != 0 {
				t.Fatalf("unexpected management text output: %d %q", got.category, &output)
			}
		})
	}
	for _, attempted := range []bool{false, true} {
		want := failure
		if attempted {
			want = operationIncomplete
		}
		got := executeService(t.Context(), invocation{service: serviceStart}, io.Discard,
			func(context.Context, serviceRequest) serviceObservation {
				return serviceObservation{attempted: attempted, state: serviceStateStopped}
			})
		if got.category != want {
			t.Errorf("unconfirmed start with attempted=%t returned %d, want %d", attempted, got.category, want)
		}
	}
	var status bytes.Buffer
	got := executeService(t.Context(), invocation{service: serviceStatus}, &status,
		func(context.Context, serviceRequest) serviceObservation {
			return serviceObservation{state: serviceStateStopped}
		})
	if got.category != success || status.String() != "stopped\n" {
		t.Fatalf("unexpected status text: %d %q", got.category, &status)
	}
}

func TestNoArgumentAndExplicitSTDIOShareBootstrap(t *testing.T) {
	root := t.TempDir()
	path := writeConfig(t, configDocument(t, root, "[audit]\nenabled = false\n"))
	var first []byte
	for _, args := range [][]string{nil, {"--mode", "stdio"}} {
		var output, diagnostics bytes.Buffer
		const request = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
		exit := runMain(t.Context(), args, &output, &diagnostics, func(ctx context.Context, selected string) error {
			if selected != "" {
				t.Fatalf("STDIO default selection changed: %q", selected)
			}
			return runWithIO(ctx, legacySession(strings.NewReader(request)), &output, &diagnostics, defaultBootstrapDependencies(path))
		})
		if exit != 0 || diagnostics.Len() != 0 {
			t.Fatalf("STDIO %v exit %d: %s", args, exit, &diagnostics)
		}
		frames, err := afterLegacyHandshake(output.Bytes())
		if err != nil || mcpResponses(t, frames, 1)[0]["result"] == nil {
			t.Fatalf("STDIO %v produced no catalog: %v", args, err)
		}
		if first == nil {
			first = bytes.Clone(output.Bytes())
		} else if !bytes.Equal(first, output.Bytes()) {
			t.Fatal("mode selection changed the JSON-RPC response stream")
		}
	}
	checkEmpty(t, root)
}

func TestHostShutdownKeepsFirstReasonAndDeadline(t *testing.T) {
	shutdown := &directShutdown{budget: time.Second}
	initiating := errors.New("private failure")
	calls := 0
	closeAudit := func(ctx context.Context) error {
		calls++
		deadline, ok := ctx.Deadline()
		if !ok || !deadline.Equal(shutdown.deadline) {
			t.Fatal("cleanup did not receive the host deadline")
		}
		return initiating
	}
	result := shutdown.finish(initiating, closeAudit)
	if again := shutdown.finish(nil, closeAudit); again != result || calls != 1 {
		t.Fatalf("secondary observation started cleanup again: %v, %d calls", again, calls)
	}
	var incomplete *hostShutdownError
	if !errors.As(result, &incomplete) || incomplete.reason != internalFatal || !incomplete.deadline.Equal(shutdown.deadline) ||
		incomplete.phase != domainCleanup || incomplete.completed != intakeStopped || incomplete.expired ||
		serverResult(result).category != shutdownIncomplete || strings.Contains(result.Error(), "private") {
		t.Fatalf("unexpected shutdown evidence: %+v, %v", incomplete, result)
	}
	shutdown = &directShutdown{budget: 0}
	result = shutdown.finish(nil, func(ctx context.Context) error { return ctx.Err() })
	if !errors.As(result, &incomplete) || !incomplete.expired || incomplete.reason != transportEOF {
		t.Fatalf("deadline expiry replaced the initiating reason: %+v", incomplete)
	}
	shutdown = &directShutdown{budget: time.Second}
	result = shutdown.finish(initiating, func(context.Context) error { return nil })
	if !errors.Is(result, initiating) || shutdown.completed != domainCompleted || serverResult(result).category != failure {
		t.Fatalf("fatal exit lost behind successful cleanup: %v", result)
	}
	for cause, detail := range map[error]shutdownDetail{io.ErrClosedPipe: pipeClosed, io.ErrUnexpectedEOF: incompleteRead} {
		shutdown = &directShutdown{budget: time.Second}
		result = shutdown.finish(cause, closeAudit)
		if !errors.As(result, &incomplete) || incomplete.reason != transportBroken || incomplete.detail != detail {
			t.Fatalf("transport detail for %v: %+v", cause, incomplete)
		}
	}
	shutdown = &directShutdown{budget: time.Second}
	result = shutdown.finish(context.Canceled, func(context.Context) error { return nil })
	if shutdown.reason != contextStopped || serverResult(result).category != success {
		t.Fatalf("controlled cancellation returned %v with reason %s", result, shutdown.reason)
	}
}

type shutdownProbe struct {
	maintain func() error
	close    func() error
}

func (shutdownProbe) Append(context.Context, [][]byte, bool) error { return nil }
func (s shutdownProbe) Maintain(context.Context) error             { return s.maintain() }
func (s shutdownProbe) Close() error                               { return s.close() }

func TestAuditAndHostShutdownDeadlineObservation(t *testing.T) {
	for _, tt := range []struct {
		name       string
		host       time.Duration
		blockClose bool
		want       string
	}{
		{"audit_waits_for_maintenance", 5 * time.Second, false,
			"host_deadline_expired=false audit_wait_deadline=audit audit_phase=maintenance audit_initial_maintenance=unobserved audit_maintenance=unobserved audit_close=unobserved"},
		{"audit_waits_for_close", 5 * time.Second, true,
			"host_deadline_expired=false audit_wait_deadline=audit audit_phase=close audit_initial_maintenance=ok audit_maintenance=ok audit_close=unobserved"},
		{"host_shortens_audit_wait", time.Second, true,
			"host_deadline_expired=true audit_wait_deadline=host audit_phase=close audit_initial_maintenance=ok audit_maintenance=ok audit_close=unobserved"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				wait := func() error {
					<-release
					return nil
				}
				pass := func() error { return nil }
				sink := shutdownProbe{maintain: wait, close: pass}
				if tt.blockClose {
					sink = shutdownProbe{maintain: pass, close: wait}
				}
				limits := audit.Limits{EventBytes: 1024, QueueEvents: 1, QueueBytes: 1024, BatchEvents: 1,
					BatchBytes: 1024, FlushInterval: time.Second, Shutdown: 2 * time.Second, IntentTimeout: time.Second}
				recorder, err := audit.NewRecorder(limits, "shutdown-test", [32]byte{1}, sink, nil)
				if err != nil {
					t.Fatal(err)
				}
				recorder.Start()
				shutdown := &directShutdown{budget: tt.host, observeAudit: recorder.ShutdownStatus}
				err = shutdown.finish(nil, auditFinalizer(recorder, limits.Shutdown))
				close(release)
				if err == nil || !strings.Contains(err.Error(), tt.want) || serverResult(err).category != 194 {
					t.Fatalf("unexpected host projection: %v", err)
				}
				if err := recorder.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				if got := recorder.ShutdownStatus(); got.Phase.String() != "done" || got.Close.String() != "ok" {
					t.Fatalf("the worker did not finish after release: %+v", got)
				}
			})
		})
	}
}

func TestAuditShutdownSTDIOProjectsNativeCloseFailure(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		testAuditShutdownSTDIO(t, nil)
	})
	t.Run("failure", func(t *testing.T) {
		testAuditShutdownSTDIO(t, &os.PathError{
			Op: "close", Path: "/private/path\nAuthorization: Bearer synthetic-payload", Err: os.ErrPermission,
		})
	})
}

func testAuditShutdownSTDIO(t *testing.T, closeErr error) {
	t.Helper()
	root := t.TempDir()
	path := writeConfig(t, configDocument(t, root, ""))
	deps := defaultBootstrapDependencies(path)
	compose := deps.newToolRegistry
	var observe func() audit.ShutdownStatus
	var count int
	deps.newToolRegistry = func(registry *roots.Registry, cfg config.Config, logger *diagnostics.Logger) (*tools.Registry, startAudit, error) {
		tools, lifecycle, err := compose(registry, cfg, logger)
		if err != nil {
			return tools, lifecycle, err
		}
		if closeErr != nil {
			lifecycle.stop()
			recorder, err := audit.NewRecorder(cfg.Audit().Recorder, "shutdown-test", [32]byte{1}, shutdownProbe{
				maintain: func() error { return nil },
				close: func() error {
					count++
					return closeErr
				},
			}, nil)
			if err != nil {
				return nil, startAudit{}, err
			}
			lifecycle = startAudit{
				start: recorder.Start, close: auditFinalizer(recorder, cfg.Audit().Recorder.Shutdown),
				observe: recorder.ShutdownStatus,
			}
		}
		observe = lifecycle.observe
		if cfg.Audit().Recorder.Shutdown != 2*time.Second || cfg.Endpoints().ShutdownTimeout != 5*time.Second {
			t.Fatal("default audit or host shutdown budget changed")
		}
		return tools, lifecycle, nil
	}
	var stdout, stderr bytes.Buffer
	code := runMain(t.Context(), []string{"--config", path}, &stdout, &stderr, func(ctx context.Context, _ string) error {
		return runWithIO(ctx, strings.NewReader(""), &stdout, &stderr, deps)
	})
	if stdout.Len() != 0 || observe == nil {
		t.Fatalf("EOF shutdown wrote to MCP stdout or never started audit: exit=%d, stdout bytes=%d", code, stdout.Len())
	}
	state := observe()
	if closeErr == nil {
		if code != 0 || stderr.Len() != 0 || state.InitialMaintenance.String() != "ok" || state.Close.String() != "ok" {
			t.Fatalf("unexpected native EOF outcome: exit=%d, stderr bytes=%d, audit=%+v", code, stderr.Len(), state)
		}
		return
	}
	const want = "flashgate-mcp: host shutdown incomplete (reason=TRANSPORT_EOF phase=DOMAIN_CLEANUP host_deadline_expired=false audit_phase=done audit_initial_maintenance=ok audit_maintenance=ok audit_close=failed)\n"
	if code != 194 || count != 1 || stderr.String() != want {
		t.Fatalf("unsafe or unexpected close-failure projection: exit=%d, closes=%d, expected diagnostic=%t", code, count, stderr.String() == want)
	}
}

func TestNativeProcessExitProjection(t *testing.T) {
	tests := []struct {
		fixture     string
		observation serviceObservation
		want        int
	}{
		{"success", serviceObservation{}, 0},
		{"failure", serviceObservation{outcome: failure}, 1},
		{"argument", serviceObservation{admission: invalidArgument}, 2},
		{"unimplemented", serviceObservation{admission: notImplemented}, 3},
		{"denied", serviceObservation{admission: insufficientPrivilege}, 4},
		{"absent", serviceObservation{admission: notInstalled}, 5},
		{"configuration", serviceObservation{admission: notConfigured}, 6},
		{"stopped", serviceObservation{admission: notRunning}, 7},
		{"conflict", serviceObservation{admission: stateConflict}, 193},
		{"shutdown", serviceObservation{attempted: true, outcome: shutdownIncomplete}, 194},
		{"partial", serviceObservation{attempted: true, effectsUncertain: true, outcome: failure}, 195},
		{"denial-after-attempt", serviceObservation{attempted: true, admission: insufficientPrivilege}, 195},
		{"busy", serviceObservation{admission: temporarilyUnavailable}, 196},
		{"peer", serviceObservation{admission: incompatible}, 197},
		{"reserved-admission", serviceObservation{admission: 198}, 1},
		{"reserved-outcome", serviceObservation{outcome: 199}, 1},
	}
	if fixture := os.Getenv("FLASHGATE_TEST_EXIT_OBSERVATION"); fixture != "" {
		for _, test := range tests {
			if test.fixture == fixture {
				os.Exit(int(serviceExit(test.observation)))
			}
		}
		t.Fatal("unknown native exit fixture")
	}
	for _, test := range tests {
		t.Run(test.fixture, func(t *testing.T) {
			if got := int(serviceExit(test.observation)); got != test.want {
				t.Fatalf("projection returned %d, want %d", got, test.want)
			}
			command := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestNativeProcessExitProjection$")
			command.Env = append(os.Environ(), fmt.Sprintf("FLASHGATE_TEST_EXIT_OBSERVATION=%s", test.fixture))
			output, err := command.CombinedOutput()
			var exit *exec.ExitError
			got := 0
			if errors.As(err, &exit) {
				got = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if got != test.want || len(output) != 0 {
				t.Fatalf("native exit %d, want %d, output=%q", got, test.want, output)
			}
		})
	}
}
