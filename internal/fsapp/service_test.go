package fsapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

func directFixture(t *testing.T, profileName string) (*roots.Registry, config.EffectiveProfile, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.toml")
	document := "[files]\ndefault_root_id='work'\nwork.path=" + strconv.Quote(dir) +
		"\nwork.allowed_capabilities=['files.read','files.write']\n" +
		"reader.path=" + strconv.Quote(dir) + "\n" +
		"[profiles]\nbase_profile_id=" + strconv.Quote(profileName) + "\n"
	testconfig.Write(t, path, []byte(document))
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := roots.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return registry, cfg.Profile(), dir
}

func TestDiagnosticFilesCategorizeFailuresAndStopOnLostProof(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		err  error
		code string
		stop bool
	}{
		{"success", nil, "ok", false},
		{"authorization refused", execution.ErrDenied, "denied", false},
		{"unknown root", fs.ErrUnknownRoot, "unknown_root", false},
		{"unsupported backend", execution.ErrUnsupported, "unsupported", false},
		{"file type policy refused", fs.ErrFileTypeDenied, "denied", false},
		{"existing file", fs.ErrFileExists, "collision", false},
		{"resource limit", fs.ErrLimitExceeded, "resource_limit", false},
		{"filesystem identity lost", security.ErrConfigurationAccess, "unsafe_object", true},
		{"audit unavailable", audit.ErrUnavailable, "audit_unavailable", true},
		{"canceled", context.Canceled, "cancelled", true},
		{"deadline", context.DeadlineExceeded, "cancelled", true},
		{"binding mismatch", execution.ErrMismatch, "operation_failed", true},
		{"ordinary failure", errors.New("internal fixture failure"), "operation_failed", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := test.err
			if err != nil {
				err = fmt.Errorf("private native detail: %w", err)
			}
			if code, stop := fileCheckCode(err), checkMustStop(err); code != test.code || stop != test.stop {
				t.Fatalf("diagnostic result = %q, stop = %t, want %q and %t", code, stop, test.code, test.stop)
			}
		})
	}
}

func TestDirectFilesystemServiceRejectsUnboundConfigurationAndIngress(t *testing.T) {
	registry, profile, _ := directFixture(t, "write")
	if service, err := NewDirect(nil, profile); service != nil || !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("missing root registry: service = %v, error = %v", service, err)
	}
	if service, err := NewAuditedDirect(registry, profile, " ", nil, nil); service != nil || !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("empty generation: service = %v, error = %v", service, err)
	}
	service, err := NewAuditedDirect(registry, profile, "fixture", nil, []string{"filesystem.write"})
	if category, ok := config.CategoryOf(err); service != nil || !ok || category != config.CategoryInvalidConfig {
		t.Fatalf("required audit without recorder: service returned = %t, category = %q", service != nil, category)
	}

	service, err = NewDirect(registry, profile)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []struct {
		name     string
		ctx      context.Context
		protocol execution.Protocol
	}{
		{"missing context", nil, execution.MCP20251125},
		{"unsupported protocol", t.Context(), "unknown-protocol"},
	} {
		t.Run(request.name, func(t *testing.T) {
			filesystem, err := service.ForRequest(request.ctx, request.protocol)
			if filesystem != nil || !errors.Is(err, execution.ErrMismatch) {
				t.Fatalf("filesystem returned = %t, error = %v", filesystem != nil, err)
			}
		})
	}
	if _, err := service.CatalogContext(t.Context(), "unknown-protocol"); !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("unsupported catalog protocol: %v", err)
	}
	if filesystem, err := service.ForTool(t.Context(), execution.CatalogInvocation{}); filesystem != nil || !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("unbound catalog invocation: filesystem returned = %t, error = %v", filesystem != nil, err)
	}
}

func TestPassiveFilesDiagnosticSeparatesDeniedAndUncheckedRoots(t *testing.T) {
	t.Parallel()
	registry, profile, dir := directFixture(t, "write")
	service, err := NewDirect(registry, profile)
	if err != nil {
		t.Fatal(err)
	}
	component, err := service.DiagnosticFiles("work", nil)
	if err != nil || component.Observe == nil || component.Probe != nil {
		t.Fatalf("passive diagnostic did not bind an observation-only component: %v", err)
	}
	observation := component.Observe(t.Context())
	if observation.Support != "supported" || observation.Allowed != 1 || observation.Denied != 1 || observation.Unchecked != 0 {
		t.Fatalf("write and read-only roots were not classified separately: %+v", observation)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	observation = component.Observe(ctx)
	if observation.Support != "supported" || observation.Allowed != 0 || observation.Denied != 0 || observation.Unchecked != 2 {
		t.Fatalf("cancelled observation claimed a root decision: %+v", observation)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "settings.toml" {
		t.Fatalf("passive observation changed the root inventory: %v", err)
	}
}

func TestRootDiscoveryPublishesOnlyFieldsProvedByItsSource(t *testing.T) {
	registry, profile, _ := directFixture(t, "read")
	const generation = "root-disclosure-fixture"
	lifecycle, err := execution.NewRuntime(generation)
	if err != nil {
		t.Fatal(err)
	}
	session, actor, err := execution.BindDirectSTDIO(lifecycle)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := execution.NewPolicyBinding(lifecycle, profile)
	if err != nil {
		t.Fatal(err)
	}
	session, err = session.WithPolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	op, err := profile.Catalog().NewOperation(capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	key := execution.OperationKey{Name: "fixture.metadata", Variant: execution.DefaultVariant}
	routes := execution.Routes[command]{
		Declarations: []execution.Declaration{{Key: key, Operation: op,
			Operands: []execution.OperandRequirement{{Kind: execution.Filesystem, Role: execution.Single, Requirement: op.Requirement()}},
			RootUse:  execution.RootUse{Discoverable: true, Read: true, Fields: config.RootMaxScanSize},
		}},
		RootResource: registry,
		Key:          func(command) execution.OperationKey { return key },
		Resolve: func(context.Context, command) ([]execution.Resource, error) {
			t.Fatal("root metadata projection resolved an effect operand")
			return nil, execution.ErrMismatch
		},
	}
	source, err := execution.NewDispatcher(policy, execution.CurrentProcess, routes, execution.Registration[command, result]{
		ID: execution.CurrentProcess, Identity: actor, Operations: routes.OperationKeys(),
		Backend: simulatedBackend(func(context.Context, execution.Invocation[command]) (execution.Completion[result], error) {
			t.Fatal("root metadata projection entered the source backend")
			return execution.Completion[result]{}, execution.ErrMismatch
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		roots  *roots.Registry
		source execution.CatalogRoute
		actor  execution.Identity
	}{
		{"absent registry", nil, source.CatalogRoute(), actor},
		{"absent source", registry, execution.CatalogRoute{}, actor},
		{"absent identity", registry, source.CatalogRoute(), execution.Identity{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, err := rootdiscovery.BindCurrentProcess(test.roots, policy, test.source, test.actor, generation, nil)
			if app != nil || !errors.Is(err, execution.ErrMismatch) {
				t.Fatalf("unbound discovery published an application: %v", err)
			}
		})
	}
	request, err := session.Request(execution.MCP20251125, 4096)
	if err != nil {
		t.Fatal(err)
	}
	query := rootdiscovery.InfoQuery{RootID: "work", Fields: rootdiscovery.Groups()}
	t.Run("generation mismatch", func(t *testing.T) {
		app, err := rootdiscovery.BindCurrentProcess(registry, policy, source.CatalogRoute(), actor, "another-generation", nil)
		if err != nil {
			t.Fatal(err)
		}
		if info, err := app.Info(t.Context(), request, query); info.RootID != "" || !errors.Is(err, execution.ErrMismatch) {
			t.Fatalf("mismatched generation released root metadata: %v", err)
		}
	})
	t.Run("source fields and byte allowance", func(t *testing.T) {
		app, err := rootdiscovery.BindCurrentProcess(registry, policy, source.CatalogRoute(), actor, generation, nil)
		if err != nil {
			t.Fatal(err)
		}
		info, err := app.Info(t.Context(), request, query)
		limits, limitsErr := registry.LimitsForRoot(query.RootID)
		if err != nil || limitsErr != nil || info.RootID != query.RootID || !info.Read || info.Write ||
			!slices.Equal(info.AvailableFields, []rootdiscovery.Group{rootdiscovery.Limits}) || info.FileTypes != nil || info.LinkPolicy != nil ||
			len(info.Limits) != 1 || info.Limits["max_scan_size"] != limits.Scan {
			t.Fatalf("root metadata exceeded its source declaration: %+v, %v", info, err)
		}
		tight, err := session.Request(execution.MCP20251125, int64(info.EncodedBytes()-1))
		if err != nil {
			t.Fatal(err)
		}
		if refused, err := app.Info(t.Context(), tight, query); refused.RootID != "" || !errors.Is(err, resource.ErrLimitExceeded) {
			t.Fatalf("over-budget projection released root metadata: %v", err)
		}
	})
}

func TestDiagnosticFilesRejectsUnprovedCompletionAndCleanup(t *testing.T) {
	for _, test := range []struct {
		name, code, cleanup, poststate string
		effect                         fs.IOEffect
		finalized, verified, stopped   bool
		calls                          []execution.OperationID
	}{
		{"partial", "operation_failed", "removed", "absent", fs.IOPartial, true, false, false,
			[]execution.OperationID{writeFile, deletePath, pathInfo}},
		{"unfinalized", "operation_failed", "removed", "absent", fs.IOUncertain, false, false, false,
			[]execution.OperationID{writeFile, deletePath, pathInfo}},
		{"unbound", "operation_failed", "unverified", "unknown", fs.IOUncertain, false, false, false,
			[]execution.OperationID{writeFile}},
		{"wrong_content", "verification_failed", "removed", "absent", fs.IOComplete, true, false, false,
			[]execution.OperationID{writeFile, readFile, deletePath, pathInfo}},
		{"cleanup_denied", "cleanup_failed", "unverified", "present", fs.IOComplete, true, true, true,
			[]execution.OperationID{writeFile, readFile, deletePath, pathInfo}},
	} {
		t.Run(test.name, func(t *testing.T) {
			// The receipt cases exercise completion and cleanup semantics.
			// Slow native filesystem calls should not spend the fixture's clock.
			synctest.Test(t, func(t *testing.T) {
				registry, profile, dir := directFixture(t, "write")
				const generation = "diagnostic-test-generation"
				runtime, err := execution.NewRuntime(generation)
				if err != nil {
					t.Fatal(err)
				}
				session, identity, err := execution.BindDirectSTDIO(runtime)
				if err != nil {
					t.Fatal(err)
				}
				policy, err := execution.NewPolicyBinding(runtime, profile)
				if err != nil {
					t.Fatal(err)
				}
				session, err = session.WithPolicy(policy)
				if err != nil {
					t.Fatal(err)
				}
				operations, err := fs.BindOperations(profile.Catalog())
				if err != nil {
					t.Fatal(err)
				}
				routes, err := bindRoutes(registry, operations)
				if err != nil {
					t.Fatal(err)
				}
				local := currentProcess{roots: registry, operations: operations, identity: identity, generation: generation}
				var calls []execution.OperationID
				var path string
				backend := simulatedBackend(func(ctx context.Context, call execution.Invocation[command]) (execution.Completion[result], error) {
					cmd, bound := call.Command(), call.Binding()
					if !call.Diagnostic() || !local.matches(bound, cmd) {
						return execution.Completion[result]{}, execution.ErrMismatch
					}
					calls = append(calls, cmd.name)
					if cmd.name == writeFile {
						path = cmd.path.path
					}
					if test.name == "unbound" && cmd.name == writeFile {
						return execution.Completion[result]{}, fs.IOWriteFailed
					}
					if test.name == "cleanup_denied" && cmd.name == deletePath {
						return execution.Complete(bound, result{}), os.ErrPermission
					}
					value, err := local.execute(ctx, cmd, func() error { return call.AdmitEffect(ctx) })
					if err != nil {
						return execution.Complete(bound, value), err
					}
					switch {
					case test.name == "partial" && cmd.name == writeFile:
						value.io.Effect, value.io.WrittenBytes, err = fs.IOPartial, new(uint64(3)), fs.IOWriteFailed
					case test.name == "unfinalized" && cmd.name == writeFile:
						value.io.Effect, value.io.DestinationClose, err = fs.IOUncertain, fs.IOIndeterminate, fs.IOFinalizeFailed
					case test.name == "wrong_content" && cmd.name == readFile:
						value.content[0] ^= 1
					}
					return execution.Complete(bound, value), err
				})
				dispatcher, err := execution.NewDispatcher(policy, execution.CurrentProcess, routes,
					execution.Registration[command, result]{ID: execution.CurrentProcess, Identity: identity, Backend: backend,
						Operations: routes.OperationKeys(), Counters: auditCounters, TrackCompletion: tracksIOCompletion})
				if err != nil {
					t.Fatal(err)
				}
				service := &Service{roots: registry, session: session, dispatcher: dispatcher}
				observation, stop := service.CheckFiles(t.Context(), "work")
				if observation.Passed() || observation.Code != test.code || observation.Effect != test.effect ||
					observation.WriteFinalized != test.finalized || observation.Verified != test.verified ||
					observation.Cleanup != test.cleanup || observation.Poststate != test.poststate || stop != test.stopped ||
					!slices.Equal(calls, test.calls) || path == "" {
					t.Fatalf("observation=%+v, stop=%t, native calls=%v", observation, stop, calls)
				}
				if _, err := os.Stat(filepath.Join(dir, path)); test.poststate == "present" && err != nil ||
					test.poststate != "present" && !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("actual fixture poststate: %v", err)
				}
			})
		})
	}
}

func TestDirectFilesystemEffectsAndDeniedSources(t *testing.T) {
	r, profile, dir := directFixture(t, "write")
	service, err := NewDirect(r, profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewDirect(r, config.EffectiveProfile{}); !errors.Is(err, execution.ErrMismatch) {
		t.Fatal(err)
	}
	if _, err := service.ForRequest(t.Context(), "payload"); !errors.Is(err, execution.ErrMismatch) {
		t.Fatal(err)
	}
	f, err := service.ForRequest(t.Context(), execution.MCP20251125)
	if err != nil {
		t.Fatal(err)
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	scope := fs.Operand{RootID: "work", Path: "new"}
	created, err := f.Mkdir(scope)
	check(err)
	if !created {
		t.Fatal("mkdir did not create the directory")
	}
	a := fs.Operand{RootID: "work", Path: "new/a.txt"}
	b := fs.Operand{RootID: "work", Path: "new/b.txt"}
	c := fs.Operand{RootID: "work", Path: "new/c.txt"}
	check(f.Write(a, []byte("ordinary"), false))
	check(f.Copy(a, b, false))
	check(f.Move(b, c, false))
	got, err := f.Read(c, 32)
	check(err)
	if string(got) != "ordinary" {
		t.Fatal("copy/move/read changed the native value")
	}
	metadata, err := f.Stat(c)
	check(err)
	original, err := r.Stat(c)
	check(err)
	if metadata != original {
		t.Fatal("stat result differs from the native domain")
	}
	listed, err := f.List(scope)
	check(err)
	if len(listed) != 2 {
		t.Fatalf("list length = %d", len(listed))
	}
	check(f.Delete(c, false))
	_, err = os.Stat(filepath.Join(dir, "new", "c.txt"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("delete effect: %v", err)
	}

	configOperand := fs.Operand{RootID: "work", Path: "settings.toml"}
	for _, protected := range []fs.Operand{configOperand, {RootID: "work", Path: "alias.toml"}} {
		if protected.Path != configOperand.Path {
			check(os.Link(filepath.Join(dir, configOperand.Path), filepath.Join(dir, protected.Path)))
		}
		got, err := f.Read(protected, 4096)
		if err == nil || len(got) != 0 {
			t.Fatal("protected source disclosed data")
		}
		if err := f.Copy(protected, c, true); err == nil {
			t.Fatal("protected copy source reached publication")
		}
	}
	if err := f.Copy(a, fs.Operand{RootID: "reader", Path: c.Path}, false); !errors.Is(err, fs.ErrCrossRootOperation) {
		t.Fatal(err)
	}
	if err := f.Write(fs.Operand{RootID: "reader", Path: c.Path}, []byte("cannot-write"), false); !errors.Is(err, fs.ErrRootAccessDenied) {
		t.Fatal("read-only root did not deny a write", err)
	}
	if data, err := f.Read(fs.Operand{RootID: "unknown", Path: a.Path}, 32); len(data) != 0 || !errors.Is(err, fs.ErrUnknownRoot) {
		t.Fatal("unknown resource returned data", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new", "c.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("denied copy changed the destination")
	}
	got, err = f.Read(a, 32)
	check(err)
	if string(got) != "ordinary" {
		t.Fatal("ordinary sibling denied after a protected read")
	}
}

func TestDeniedReceiptAndCanceledRequestHaveNoEffect(t *testing.T) {
	r, profile, dir := directFixture(t, "write")
	service, err := NewDirect(r, profile)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f, err := service.ForRequest(ctx, execution.MCP20251125)
	if err != nil {
		t.Fatal(err)
	}
	target := fs.Operand{RootID: "work", Path: "result.txt", AdmitEffect: func() error { return fs.ErrLimitExceeded }}
	if err := f.Write(target, []byte("x"), false); !errors.Is(err, fs.ErrLimitExceeded) {
		t.Fatal(err)
	}
	target.AdmitEffect = func() error { cancel(); return nil }
	if err := f.Write(target, []byte("x"), false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if data, err := f.Read(target, 32); len(data) != 0 || !errors.Is(err, context.Canceled) {
		t.Fatal("canceled read delivered data", err)
	}
	if _, err := os.Stat(filepath.Join(dir, target.Path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("denied effect touched target", err)
	}
}

func TestFilesystemWithholdsSuccessForUnboundNativeCompletion(t *testing.T) {
	registry, profile, dir := directFixture(t, "write")
	const generation = "native-completion-fixture"
	lifecycle, err := execution.NewRuntime(generation)
	if err != nil {
		t.Fatal(err)
	}
	session, identity, err := execution.BindDirectSTDIO(lifecycle)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := execution.NewPolicyBinding(lifecycle, profile)
	if err != nil {
		t.Fatal(err)
	}
	session, err = session.WithPolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	operations, err := fs.BindOperations(profile.Catalog())
	if err != nil {
		t.Fatal(err)
	}
	routes, err := bindRoutes(registry, operations)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, backendGeneration string
		wantNativeEffect        bool
	}{
		{"completion-lost", generation, true},
		{"generation-mismatch", "retired-generation", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			local := currentProcess{roots: registry, operations: operations, identity: identity, generation: test.backendGeneration}
			calls := 0
			backend := simulatedBackend(func(ctx context.Context, call execution.Invocation[command]) (execution.Completion[result], error) {
				calls++
				if _, err := local.Execute(ctx, call); err != nil {
					return execution.Completion[result]{}, err
				}
				return execution.Completion[result]{}, nil
			})
			dispatcher, err := execution.NewDispatcher(policy, execution.CurrentProcess, routes, execution.Registration[command, result]{
				ID: execution.CurrentProcess, Identity: identity, Operations: routes.OperationKeys(), Backend: backend,
				TrackCompletion: tracksIOCompletion,
			})
			if err != nil {
				t.Fatal(err)
			}
			service := &Service{roots: registry, session: session, dispatcher: dispatcher}
			files, err := service.ForRequest(t.Context(), execution.MCP20251125)
			if err != nil {
				t.Fatal(err)
			}
			const payload = "native fixture contents"
			path := test.name + ".txt"
			err = files.Write(fs.Operand{RootID: "work", Path: path}, []byte(payload), false)
			var failure *fs.IOFailure
			if !errors.As(err, &failure) || !errors.Is(err, execution.ErrMismatch) || failure.Effect != fs.IOUncertain ||
				failure.ResultUnavailable || calls != 1 || strings.Contains(err.Error(), dir) {
				t.Fatalf("unbound completion projected unexpected native state: %v, backend calls = %d", err, calls)
			}
			got, err := os.ReadFile(filepath.Join(dir, path))
			if test.wantNativeEffect {
				if err != nil || string(got) != payload {
					t.Fatalf("fixture missed the real native effect: %v", err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a retired generation reached native effects: %v", err)
			}
		})
	}
}

func TestCanceledReleasePreservesCompletedEffect(t *testing.T) {
	r, profile, dir := directFixture(t, "write")
	sink := &ioAuditSink{}
	recorder, err := audit.NewRecorder(audit.Limits{
		EventBytes: 4096, QueueEvents: 16, QueueBytes: 32768, BatchEvents: 8, BatchBytes: 16384,
		FlushInterval: time.Millisecond, Shutdown: time.Second, IntentTimeout: time.Second,
	}, "io-test", [32]byte{1}, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	service, err := NewAuditedDirect(r, profile, "io-release", recorder, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = execution.ObserveOperations(ctx, func(key execution.OperationKey) {
		if key.Name == WriteOperation {
			cancel()
		}
	})
	f, err := service.ForRequest(ctx, execution.MCP20251125)
	if err != nil {
		t.Fatal(err)
	}
	err = f.Write(fs.Operand{RootID: "work", Path: "finished.txt"}, []byte("completed"), false)
	var failure *fs.IOFailure
	if !errors.Is(err, context.Canceled) || !errors.As(err, &failure) ||
		failure.Effect != fs.IOComplete || !failure.ResultUnavailable {
		t.Fatalf("release failure: %+v %v", failure, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "finished.txt"))
	if err != nil || string(data) != "completed" {
		t.Fatalf("native outcome: %q %v", data, err)
	}
	if err := recorder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	var finished bool
	for _, line := range sink.lines {
		var event struct {
			Phase    audit.Phase
			Reason   audit.Reason
			Counters audit.Counters
		}
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatal(err)
		}
		if event.Phase == audit.Outcome {
			outcome := event.Counters.IO
			finished = event.Reason == audit.Completed && outcome != nil &&
				outcome.Effect == audit.IOComplete && outcome.ReleaseReason == audit.Cancelled &&
				event.Counters.WrittenBytes != nil && *event.Counters.WrittenBytes == 9
		}
	}
	if !finished {
		t.Fatal("audit did not retain the completed mutation and the independent release failure")
	}
}

type ioAuditSink struct{ lines [][]byte }

func (s *ioAuditSink) Append(_ context.Context, data [][]byte, _ bool) error {
	for _, line := range data {
		s.lines = append(s.lines, append([]byte(nil), line...))
	}
	return nil
}

func (*ioAuditSink) Maintain(context.Context) error { return nil }
func (*ioAuditSink) Close() error                   { return nil }

type simulatedBackend func(context.Context, execution.Invocation[command]) (execution.Completion[result], error)

func (f simulatedBackend) Execute(ctx context.Context, call execution.Invocation[command]) (execution.Completion[result], error) {
	return f(ctx, call)
}

func TestTypedReadParityAndMismatchedOperands(t *testing.T) {
	r, profile, dir := directFixture(t, "write")
	testconfig.Write(t, filepath.Join(dir, "ordinary.txt"), []byte("ordinary"))
	const generation = "test-generation"
	runtime, err := execution.NewRuntime(generation)
	if err != nil {
		t.Fatal(err)
	}
	session, native, err := execution.BindDirectSTDIO(runtime)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := execution.NewPolicyBinding(runtime, profile)
	if err != nil {
		t.Fatal(err)
	}
	session, err = session.WithPolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	req, err := session.Request(execution.MCP20251125, 4096)
	if err != nil {
		t.Fatal(err)
	}
	operations, err := fs.BindOperations(profile.Catalog())
	if err != nil {
		t.Fatal(err)
	}
	routes, err := bindRoutes(r, operations)
	if err != nil {
		t.Fatal(err)
	}
	local := currentProcess{roots: r, operations: operations, identity: native, generation: generation}
	direct := execution.Registration[command, result]{ID: execution.CurrentProcess, Identity: native, Backend: local, Operations: routes.OperationKeys()}
	identity := execution.Identity{Account: "test-account", Binding: "fake-worker"}
	delegate := execution.Registration[command, result]{ID: execution.UserWorker, Identity: identity, Operations: routes.OperationKeys(), Backend: simulatedBackend(func(ctx context.Context, call execution.Invocation[command]) (execution.Completion[result], error) {
		bind := call.Binding()
		if err := bind.Verify(ctx, execution.UserWorker, identity, generation); err != nil {
			return execution.Completion[result]{}, err
		}
		if !local.matches(bind, call.Command()) {
			return execution.Completion[result]{}, execution.ErrMismatch
		}
		data, err := local.execute(ctx, call.Command(), nil)
		return execution.Complete(bind, data), err
	})}
	read := command{name: readFile, path: operand{"work", "ordinary.txt"}, maxBytes: 4096}
	for _, reg := range []execution.Registration[command, result]{direct, delegate} {
		d, err := execution.NewDispatcher(policy, reg.ID, routes, reg)
		if err != nil {
			t.Fatal(err)
		}
		value, err := d.Dispatch(t.Context(), req, read, nil)
		if err != nil || string(value.content) != "ordinary" {
			t.Fatalf("%s: expected allowed parity, err = %v", reg.ID, err)
		}
		protected := read
		protected.path.path = "settings.toml"
		if value, err := d.Dispatch(t.Context(), req, protected, nil); len(value.content) != 0 || err == nil {
			t.Fatalf("%s: protected source returned data", reg.ID)
		}
	}
	forged := local
	forged.identity.Binding = "unrelated-process"
	wrongNative, err := execution.NewDispatcher(policy, direct.ID, routes,
		execution.Registration[command, result]{ID: direct.ID, Identity: forged.identity, Backend: forged, Operations: routes.OperationKeys()})
	if err != nil {
		t.Fatal(err)
	}
	if value, err := wrongNative.Dispatch(t.Context(), req, read, nil); len(value.content) != 0 || !errors.Is(err, execution.ErrMismatch) {
		t.Fatalf("native identity mismatch disclosed data: %v", err)
	}
	if value, err := wrongNative.Dispatch(t.Context(), req, command{name: "fixture.unknown"}, nil); len(value.content) != 0 || !errors.Is(err, execution.ErrDenied) {
		t.Fatalf("undeclared typed operation reached execution: %v", err)
	}
	for _, invalid := range []string{"role", "root", "path", "variant"} {
		misbound := routes
		want := execution.ErrMismatch
		if invalid == "role" {
			want = execution.ErrDenied
		}
		if invalid == "variant" {
			misbound.Key = func(cmd command) execution.OperationKey {
				return execution.OperationKey{Name: cmd.name, Variant: execution.DefaultVariant}
			}
		}
		misbound.Resolve = func(ctx context.Context, cmd command) ([]execution.Resource, error) {
			resources, err := routes.Resolve(ctx, cmd)
			if err != nil {
				return nil, err
			}
			switch invalid {
			case "role":
				resources[0], resources[1] = resources[1], resources[0]
			case "root":
				resources[0].ID = "reader"
			case "path":
				resources[1].Relative = "different.txt"
			}
			return resources, nil
		}
		d, err := execution.NewDispatcher(policy, direct.ID, misbound, direct)
		if err != nil {
			t.Fatal(err)
		}
		copy := command{name: copyPath, path: read.path, target: operand{"work", "copy.txt"}, overwrite: true}
		value, err := d.Dispatch(t.Context(), req, copy, nil)
		if len(value.content) != 0 || !errors.Is(err, want) || strings.Contains(err.Error(), dir) {
			t.Fatalf("%s: %v", invalid, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "copy.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("mismatched copy reached the native effect")
	}
}
