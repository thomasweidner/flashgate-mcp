package fs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	localfs "github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/initialize"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/router"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/server"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

const (
	faultCanary  = "private-native-failure-diagnostic"
	dataCanary   = "private-fixture-content"
	targetBefore = "previous destination"
)

type writeFault func([]byte) (int, error)

func (w writeFault) Write(p []byte) (int, error) { return w(p) }

type ioCase struct {
	name, category, effect  string
	copy, overwrite, absent bool
	wantData                string
	read, written           *uint64
	create, truncate, close string
	release                 audit.Reason
	decisionWriteFailure    bool
}

func cancelReleaseCase(name string) ioCase {
	return ioCase{name: name, category: "result_unavailable", effect: "COMPLETE",
		wantData: dataCanary, written: new(uint64(len(dataCanary))), create: "applied", close: "applied",
		release: audit.Cancelled}
}

func TestNativeIOFaultReceipts(t *testing.T) {
	const oneBlock = 32 * 1024
	cases := []ioCase{
		{name: "complete copy", effect: "COMPLETE", copy: true,
			wantData: dataCanary, read: new(uint64(len(dataCanary))), written: new(uint64(len(dataCanary))),
			create: "applied", close: "applied", release: audit.Completed},
		{name: "early EOF", category: "incomplete_transfer", effect: "PARTIAL", copy: true,
			wantData: dataCanary[:3], read: new(uint64(3)), written: new(uint64(3)), create: "applied", close: "applied"},
		{name: "short write", category: "incomplete_transfer", effect: "PARTIAL",
			wantData: dataCanary[:3], written: new(uint64(3)), create: "applied", close: "applied"},
		{name: "partial write error", category: "write_failed", effect: "PARTIAL", overwrite: true,
			wantData: dataCanary[:3], written: new(uint64(3)), truncate: "applied", close: "applied"},
		{name: "ambiguous create", category: "open_failed", effect: "UNCERTAIN", create: "indeterminate", close: "applied"},
		{name: "ambiguous truncate", category: "truncate_failed", effect: "UNCERTAIN", overwrite: true,
			truncate: "indeterminate", close: "applied"},
		{name: "close failure", category: "finalization_failed", effect: "UNCERTAIN",
			wantData: dataCanary, written: new(uint64(len(dataCanary))), create: "applied", close: "indeterminate"},
		{name: "cancel before truncate", category: "cancelled", effect: "NO_EFFECT", overwrite: true,
			wantData: targetBefore, close: "applied"},
		{name: "cancel during write", category: "cancelled", effect: "PARTIAL",
			wantData: strings.Repeat("x", oneBlock), written: new(uint64(oneBlock)), create: "applied", close: "applied"},
		cancelReleaseCase("cancel release"),
		{name: "read grant denied", category: "access_denied", copy: true, absent: true},
		{name: "write grant denied", category: "access_denied", copy: true, absent: true},
		{name: "receipt budget", category: "limit_exceeded", absent: true},
	}
	for _, version := range []execution.Protocol{execution.MCP20251125, execution.MCP20260728} {
		t.Run(string(version), func(t *testing.T) {
			for _, tt := range cases {
				t.Run(tt.name, func(t *testing.T) {
					// Confirm the durable release chain before starting other
					// cases that create and flush independent native stores.
					if tt.release == "" {
						t.Parallel()
					}
					runNativeFault(t, tt, version)
				})
			}
		})
	}
}

func TestNativeIOCancelReleaseAfterDecisionWriteFailure(t *testing.T) {
	test := cancelReleaseCase("cancel release after decision write failure")
	test.decisionWriteFailure = true
	for _, version := range []execution.Protocol{execution.MCP20251125, execution.MCP20260728} {
		t.Run(string(version), func(t *testing.T) {
			runNativeFault(t, test, version)
		})
	}
}

// decisionFailureSink keeps the native store for intent and outcome writes.
// The recorder's single-event batches let the fixture fail just the decision.
type decisionFailureSink struct {
	*audit.FileStore
	decision faultAuditEvent
	writeErr error
}

func (s *decisionFailureSink) Append(ctx context.Context, records [][]byte, durable bool) error {
	if len(records) == 1 && !durable && s.decision.ID == "" {
		var event faultAuditEvent
		if err := json.Unmarshal(records[0], &event); err != nil {
			return err
		}
		if event.Phase == audit.Decision {
			s.decision = event
			expired, cancel := context.WithDeadline(ctx, time.Time{})
			defer cancel()
			s.writeErr = s.FileStore.Append(expired, records, false)
			return s.writeErr
		}
	}
	return s.FileStore.Append(ctx, records, durable)
}

func runNativeFault(t *testing.T, tt ioCase, version execution.Protocol) {
	t.Helper()
	root := t.TempDir()
	settings := filepath.Join(root, "settings.toml")
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "target.txt")
	testconfig.Write(t, source, []byte(dataCanary))
	if tt.overwrite {
		testconfig.Write(t, destination, []byte(targetBefore))
	}
	rights := "['files.read', 'files.write']"
	switch tt.name {
	case "read grant denied":
		rights = "['files.write']"
	case "write grant denied":
		rights = "['files.read']"
	}
	testconfig.Write(t, settings, []byte("[files]\ndefault_root_id='work'\nwork.path="+strconv.Quote(root)+
		"\nwork.allowed_capabilities="+rights+"\n[profiles]\nbase_profile_id='write'\n"+
		"[audit]\nfailure_policy='audit_required'\nrequired_operations=['filesystem.copy','filesystem.write']\nrequired_intent_timeout='5 s'\n"))
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: settings})
	if err != nil {
		t.Fatal(err)
	}
	acquisitions := 0
	registry, err := roots.NewWithNativeAcquisitionObserver(cfg, func(config.RootID, string) { acquisitions++ })
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Audit()
	store, err := audit.NewFileStore(a.Path, a.Binding, a.Store)
	if err != nil {
		t.Fatal(err)
	}
	var sink audit.Sink = store
	var injected *decisionFailureSink
	if tt.decisionWriteFailure {
		injected = &decisionFailureSink{FileStore: store}
		sink = injected
		a.Recorder.BatchEvents = 1
	}
	recorder, err := audit.NewRecorder(a.Recorder, "native-io-fault", a.PrincipalKey, sink, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Start()
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	app, err := fsapp.NewAuditedDirect(registry, cfg.Profile(), "native-io-fault", recorder, a.RequiredOperations)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = bindNativeFault(t, tt, ctx, cancel, source)
	payload := dataCanary
	if tt.name == "cancel during write" {
		payload = strings.Repeat("x", len(tt.wantData)+1)
	}
	operation := fsapp.WriteOperation
	toolName := "write_file"
	arguments := map[string]any{"root_id": "work", "path": "target.txt", "content": payload, "overwrite": tt.overwrite}
	if tt.copy {
		operation = fsapp.CopyOperation
		toolName = "copy_path"
		arguments = map[string]any{"source_root_id": "work", "target_root_id": "work", "source": "source.txt",
			"target": "target.txt", "overwrite": tt.overwrite}
	}
	limit := int64(1024)
	if tt.name == "receipt budget" {
		// 171 bytes fit the legacy limit refusal, including JSON-RPC and LF.
		// The possible I/O error envelope requires a larger allowance.
		limit = 180
		if version == execution.MCP20260728 {
			limit += revision.CompletionOverhead("tools/call", "fixture", "1")
		}
	}
	response := callNativeIO(t, ctx, app, toolName, arguments, limit, version, cfg.Files().MaxFileSize())
	var wire struct {
		Result json.RawMessage
		Error  *json.RawMessage
	}
	if err := json.Unmarshal(response, &wire); err != nil || wire.Error != nil {
		t.Fatalf("unexpected JSON-RPC response: %s (%v)", response, err)
	}
	if version == execution.MCP20260728 {
		var result map[string]json.RawMessage
		if err := json.Unmarshal(wire.Result, &result); err != nil ||
			string(result["resultType"]) != `"complete"` ||
			string(result["_meta"]) != `{"io.modelcontextprotocol/serverInfo":{"name":"fixture","version":"1"}}` {
			t.Fatalf("incorrect stateless completion metadata: %v", err)
		}
		delete(result, "resultType")
		delete(result, "_meta")
		wire.Result, err = json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := mcptest.DecodeCallToolResult(wire.Result)
	if err != nil || got.IsError != (tt.category != "") {
		t.Fatalf("unexpected MCP result (isError=%v): %v", got.IsError, err)
	}
	if tt.category != "" {
		receipt, ok := got.TextContent.(map[string]any)
		if !ok || receipt["category"] != tt.category || (tt.effect != "" && receipt["effect"] != tt.effect) {
			t.Fatalf("unexpected wire error: %v", got.TextContent)
		}
	}
	checkFaultRedaction(t, response, root)
	actual, err := os.ReadFile(destination)
	if tt.absent {
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected destination after refusal (%d bytes, %v)", len(actual), err)
		}
	} else if err != nil || string(actual) != tt.wantData {
		t.Fatalf("unexpected destination length %d, want %d (%v)", len(actual), len(tt.wantData), err)
	}
	expectedSource := dataCanary
	if tt.name == "early EOF" {
		expectedSource = dataCanary[:3]
	}
	sourceBytes, err := os.ReadFile(source)
	if err != nil || string(sourceBytes) != expectedSource {
		t.Fatalf("unexpected source state (%d bytes, %v)", len(sourceBytes), err)
	}
	if tt.category == "access_denied" && acquisitions != 0 {
		t.Fatal("denied copy acquired native objects")
	}
	if err := recorder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			health := recorder.Health()
			t.Logf("audit recorder after close: available=%t lost=%v", health.Available, health.Lost)
		}
	})
	var decision *faultAuditEvent
	if injected != nil {
		if injected.decision.ID == "" || !errors.Is(injected.writeErr, context.DeadlineExceeded) ||
			recorder.Health().Lost == (audit.LossCounts{}) {
			t.Fatalf("fixture did not observe the expired native decision write: %v", injected.writeErr)
		}
		decision = &injected.decision
	}
	checkFaultAudit(t, tt, a.Path, root, string(operation), len(payload), decision)
}

func bindNativeFault(t *testing.T, tt ioCase, ctx context.Context, cancel context.CancelFunc, source string) context.Context {
	t.Helper()
	if tt.release == audit.Cancelled {
		ctx = execution.ObserveOperations(ctx, func(execution.OperationKey) { cancel() })
	}
	nativeFault := errors.New(faultCanary)
	return localfs.BindObservedIOFixture(ctx, func(stage string) {
		if tt.name == "cancel before truncate" && stage == "truncate" {
			cancel()
		}
	}, func(_ string, target io.Writer) io.Writer {
		switch tt.name {
		case "early EOF":
			if err := os.Truncate(source, 3); err != nil {
				t.Fatal(err)
			}
		case "short write", "partial write error":
			return writeFault(func(data []byte) (int, error) {
				n, err := target.Write(data[:3])
				if err == nil && tt.name == "partial write error" {
					err = nativeFault
				}
				return n, err
			})
		case "cancel during write":
			return writeFault(func(data []byte) (int, error) {
				n, err := target.Write(data)
				cancel()
				return n, err
			})
		}
		return target
	}, func(role string) error {
		if tt.name == "close failure" && role == "destination" {
			return nativeFault
		}
		return nil
	}, func(stage string) error {
		if tt.name == "ambiguous "+stage {
			return nativeFault
		}
		return nil
	})
}

func callNativeIO(t *testing.T, ctx context.Context, app *fsapp.Service, toolName string,
	arguments map[string]any, limit int64, version execution.Protocol, maxFileSize int64,
) []byte {
	t.Helper()
	support := tools.CatalogSupport{Revision: version, Backend: execution.CurrentProcess,
		Origin: execution.InheritedSTDIO, Platform: runtime.GOOS}
	var definitions []*tools.CatalogTool
	// Discovery admission measures all eligible filesystem source operations.
	for _, route := range []struct {
		operation execution.OperationID
		build     func(localfs.FileSystem) tools.Tool
		results   []string
	}{
		{fsapp.ListOperation, func(f localfs.FileSystem) tools.Tool { return tools.NewListDirectoryTool(f) }, []string{"complete"}},
		{fsapp.ReadOperation, func(f localfs.FileSystem) tools.Tool { return tools.NewReadFileTool(f, maxFileSize) }, []string{"complete"}},
		{fsapp.StatOperation, func(f localfs.FileSystem) tools.Tool { return tools.NewGetPathInfoTool(f) }, []string{"existing", "missing"}},
		{fsapp.WriteOperation, func(f localfs.FileSystem) tools.Tool { return tools.NewWriteFileTool(f) }, []string{"complete"}},
		{fsapp.MkdirOperation, func(f localfs.FileSystem) tools.Tool { return tools.NewCreateDirectoryTool(f) }, []string{"complete"}},
		{fsapp.DeleteOperation, func(f localfs.FileSystem) tools.Tool { return tools.NewDeletePathTool(f) }, []string{"complete"}},
		{fsapp.CopyOperation, func(f localfs.FileSystem) tools.Tool { return tools.NewCopyPathTool(f) }, []string{"complete"}},
		{fsapp.MoveOperation, func(f localfs.FileSystem) tools.Tool { return tools.NewMovePathTool(f) }, []string{"complete"}},
	} {
		keys := app.OperationKeys(route.operation)
		var outcomes []tools.CatalogOutcome
		for _, key := range keys {
			for _, name := range route.results {
				outcomes = append(outcomes, tools.CatalogOutcome{Operation: key, Result: name})
			}
		}
		definitions = append(definitions, &tools.CatalogTool{
			Representations: []tools.CatalogRepresentation{{
				Support: support, Metadata: route.build(nil), Variants: keys, Outcomes: outcomes,
			}},
			Handle: func(ctx handlers.Context, invocation execution.CatalogInvocation, raw json.RawMessage) (tools.ToolResult, error) {
				filesystem, err := app.ForTool(ctx.Context, invocation)
				if err != nil {
					return tools.ToolResult{}, err
				}
				return route.build(filesystem).Execute(ctx.Context, raw)
			},
		})
	}
	for _, route := range []struct {
		operation execution.OperationID
		build     func(*rootdiscovery.Application, execution.Request) tools.Tool
	}{
		{rootdiscovery.ListOperation, tools.NewListRootsTool},
		{rootdiscovery.InfoOperation, tools.NewGetRootInfoTool},
	} {
		key := execution.OperationKey{Name: route.operation, Variant: execution.DefaultVariant}
		definitions = append(definitions, &tools.CatalogTool{
			Route: rootdiscovery.Route,
			Representations: []tools.CatalogRepresentation{{
				Support: support, Metadata: route.build(nil, execution.Request{}),
				Variants: []execution.OperationKey{key}, Outcomes: []tools.CatalogOutcome{{Operation: key, Result: "complete"}},
			}},
			Handle: func(ctx handlers.Context, invocation execution.CatalogInvocation, raw json.RawMessage) (tools.ToolResult, error) {
				return route.build(app.RootDiscovery(), invocation.Request()).Execute(ctx.Context, raw)
			},
		})
	}
	registry, err := tools.NewCatalog(func(ctx handlers.Context) (execution.CatalogContext, error) {
		return app.CatalogContext(ctx.Context, execution.Protocol(ctx.ProtocolVersion))
	}, func(view *tools.CatalogView) error {
		if view.Composition().Protocol() != version {
			return execution.ErrMismatch
		}
		return nil
	}, definitions...)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Activate(handlers.Context{Context: t.Context(), ProtocolVersion: string(version)}); err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"name": toolName, "arguments": arguments}
	if version == execution.MCP20260728 {
		params["_meta"] = map[string]any{
			"io.modelcontextprotocol/protocolVersion":    string(version),
			"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		}
	}
	r := router.NewWithPolicy("fixture", "1", revision.NewPolicy(string(version)))
	r.Register(initialize.NewHandler("fixture", "1"))
	r.Register(tools.NewCallHandler(registry))
	request, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": params})
	if err != nil {
		t.Fatal(err)
	}
	var input io.Reader = bytes.NewReader(append(request, '\n'))
	if version == execution.MCP20251125 {
		input = mcptest.LegacySession(input)
	}
	var response bytes.Buffer
	if err := server.NewWithOptions(input, &response, r,
		server.Options{MaxResponseBytes: limit}).Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	wire := response.Bytes()
	if version == execution.MCP20251125 {
		wire, err = mcptest.AfterLegacyHandshake(wire)
		if err != nil {
			t.Fatal(err)
		}
	}
	if int64(len(wire)) > limit || bytes.Count(wire, []byte{'\n'}) != 1 {
		t.Fatalf("response crossed framing or byte allowance (%d bytes, limit %d)", len(wire), limit)
	}
	return wire
}

type faultAuditEvent struct {
	ID, Parent, Caller, Effective, Backend, Operation string
	Request                                           audit.Reference `json:"correlation"`
	Phase                                             audit.Phase
	Reason                                            audit.Reason
	Counters                                          audit.Counters
}

func checkFaultAudit(t *testing.T, tt ioCase, path, root, operation string, expected int, droppedDecision *faultAuditEvent) {
	t.Helper()
	var events []faultAuditEvent
	err := filepath.WalkDir(path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".jsonl" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checkFaultRedaction(t, data, root)
		for _, line := range bytes.Split(bytes.TrimSpace(data), []byte{'\n'}) {
			var event faultAuditEvent
			if err := json.Unmarshal(line, &event); err != nil {
				return err
			}
			if event.Operation == operation {
				events = append(events, event)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tt.category == "access_denied" {
		if len(events) != 1 || events[0].Phase != audit.Decision || events[0].Reason != audit.RootDenied || events[0].Counters.IO != nil {
			t.Fatal("root denial recorded unexpected effect evidence")
		}
		return
	}
	if len(events) == 0 {
		t.Fatal("native invocation has no audit decision")
	}
	decision := events[0]
	effects := events[1:]
	if droppedDecision != nil {
		if events[0].Phase != audit.Intent {
			t.Fatalf("first retained phase after decision-write failure = %q, want %q", events[0].Phase, audit.Intent)
		}
		decision = *droppedDecision
		effects = events
	}
	checkBoundFaultDecision(t, decision)
	if tt.name == "receipt budget" {
		if len(effects) != 1 {
			t.Fatalf("receipt denial has %d effect records, want 1", len(effects))
		}
		end := effects[0]
		if end.Phase != audit.Outcome || end.Parent != decision.ID ||
			end.Counters.IO == nil || end.Counters.IO.Effect != "NO_EFFECT" ||
			end.Counters.IO.Created != "" || end.Counters.WrittenBytes != nil {
			t.Fatal("receipt denial reached effect intent or recorded a mutation")
		}
		return
	}
	if len(effects) != 2 {
		t.Fatalf("expected intent and outcome, got %d effect records", len(effects))
	}
	intent, end := effects[0], effects[1]
	if intent.Phase != audit.Intent || intent.Parent != decision.ID || intent.Request != decision.Request ||
		end.Phase != audit.Outcome || end.Parent != intent.ID || end.Request != decision.Request ||
		end.Backend != string(execution.CurrentProcess) || end.Caller != decision.Caller || end.Effective == "" {
		t.Fatal("native result lost request, authorization or backend correlation")
	}
	observation := end.Counters.IO
	wantCause := tt.category
	if tt.release != "" {
		wantCause = ""
	}
	if observation == nil || observation.Effect != tt.effect || observation.Created != tt.create ||
		observation.Truncated != tt.truncate || observation.DestinationClose != tt.close ||
		observation.Cause != wantCause || observation.ReleaseReason != tt.release ||
		observation.ExpectedBytes == nil || *observation.ExpectedBytes != uint64(expected) ||
		!equalObservation(end.Counters.ReadBytes, tt.read) || !equalObservation(end.Counters.WrittenBytes, tt.written) {
		t.Fatalf("unexpected I/O observation: %+v", observation)
	}
	if tt.copy && observation.SourceClose != "applied" {
		t.Fatal("copy lost the source close result")
	}
}

func checkBoundFaultDecision(t *testing.T, decision faultAuditEvent) {
	t.Helper()
	switch {
	case decision.Phase != audit.Decision:
		t.Fatalf("first operation audit event has phase %q, want %q", decision.Phase, audit.Decision)
	case decision.Reason != audit.Allowed:
		t.Fatalf("audit decision has reason %q, want %q", decision.Reason, audit.Allowed)
	case decision.Caller == "":
		t.Fatal("allowed audit decision has no caller binding")
	case decision.Request.Request == 0:
		t.Fatal("allowed audit decision has no request sequence")
	}
}

func equalObservation(actual, expected *uint64) bool {
	if actual == nil || expected == nil {
		return actual == expected
	}
	return *actual == *expected
}

func checkFaultRedaction(t *testing.T, bytes []byte, root string) {
	t.Helper()
	for _, sensitive := range []string{faultCanary, dataCanary, root, filepath.ToSlash(root), strings.ReplaceAll(root, "\\", "\\\\")} {
		if strings.Contains(string(bytes), sensitive) {
			t.Fatal("raw fault, protected path or payload crossed the projection")
		}
	}
}
