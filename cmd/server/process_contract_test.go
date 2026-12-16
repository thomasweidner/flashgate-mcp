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
	"time"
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
