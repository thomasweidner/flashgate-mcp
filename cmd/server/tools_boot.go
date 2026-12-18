package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"runtime"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/diagnostics"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
)

func createToolRegistry(registry *roots.Registry, maxFileSize int64, profile config.EffectiveProfile) (*tools.Registry, error) {
	application, err := fsapp.NewDirect(registry, profile)
	if err != nil {
		return nil, err
	}
	return registryForApplication(application, maxFileSize)
}

type startAudit struct {
	start   func()
	close   func(context.Context) error
	observe func() audit.ShutdownStatus
}

type auditDeadlineError struct {
	host bool
}

func (*auditDeadlineError) Error() string { return context.DeadlineExceeded.Error() }
func (*auditDeadlineError) Unwrap() error { return context.DeadlineExceeded }

func auditFinalizer(recorder *audit.Recorder, budget time.Duration) func(context.Context) error {
	return func(parent context.Context) error {
		ctx, cancel := context.WithTimeout(parent, budget)
		defer cancel()
		err := recorder.Close(ctx)
		// Recorder.Close returns the wait context's exact sentinel. Native
		// close results use the store's separate error path.
		if err == context.DeadlineExceeded {
			deadline, _ := ctx.Deadline()
			hostDeadline, hostBound := parent.Deadline()
			return &auditDeadlineError{host: hostBound && deadline.Equal(hostDeadline)}
		}
		return err
	}
}

func (a startAudit) closeWithin(ctx context.Context) error {
	if a.close == nil {
		return nil
	}
	return a.close(ctx)
}

func (a startAudit) stop() {
	_ = a.closeWithin(context.Background())
}

func createRuntimeToolRegistry(registry *roots.Registry, cfg config.Config, logger *diagnostics.Logger) (*tools.Registry, startAudit, error) {
	application, lifecycle, err := createRuntimeApplication(registry, cfg, logger, true)
	if err != nil {
		return nil, lifecycle, err
	}
	result, err := registryForApplication(application, cfg.Files().MaxFileSize())
	return result, lifecycle, err
}

func createRuntimeApplication(registry *roots.Registry, cfg config.Config, logger *diagnostics.Logger,
	enableAudit bool) (*fsapp.Service, startAudit, error) {
	settings := cfg.Audit()
	if !enableAudit || !settings.Enabled || settings.Binding == "" {
		application, err := fsapp.NewDirect(registry, cfg.Profile())
		return application, startAudit{}, err
	}
	store, err := audit.NewFileStore(settings.Path, settings.Binding, settings.Store)
	if err != nil {
		return nil, startAudit{}, err
	}
	namespace := rand.Text()
	recorder, err := audit.NewRecorder(settings.Recorder, namespace, settings.PrincipalKey, store, func(health audit.Health) {
		if !health.Available {
			logger.AuditUnavailable()
		}
	})
	if err != nil {
		return nil, startAudit{}, err
	}
	stop := auditFinalizer(recorder, settings.Recorder.Shutdown)
	application, err := fsapp.NewAuditedDirect(registry, cfg.Profile(), namespace, recorder, settings.RequiredOperations)
	if err != nil {
		_ = stop(context.Background())
		return nil, startAudit{}, err
	}
	return application, startAudit{start: recorder.Start, close: stop, observe: recorder.ShutdownStatus}, nil
}

func registryForApplication(application *fsapp.Service, maxFileSize int64) (*tools.Registry, error) {
	bind := func(ctx handlers.Context) (execution.CatalogContext, error) {
		return application.CatalogContext(ctx.Context, execution.Protocol(ctx.ProtocolVersion))
	}
	var definitions []*tools.CatalogTool
	for _, route := range filesystemTools(maxFileSize) {
		metadata := route.build(nil)
		operationKeys := application.OperationKeys(route.route)
		if len(operationKeys) == 0 {
			return nil, fmt.Errorf("unbound filesystem route %s: %w", route.route, execution.ErrMismatch)
		}
		var outcomes []tools.CatalogOutcome
		for _, operation := range operationKeys {
			for _, result := range route.results {
				outcomes = append(outcomes, tools.CatalogOutcome{Operation: operation, Result: result})
			}
		}
		definition := &tools.CatalogTool{
			Handle: func(ctx handlers.Context, invocation execution.CatalogInvocation, arguments json.RawMessage) (tools.ToolResult, error) {
				filesystem, err := application.ForTool(ctx.Context, invocation)
				if err != nil {
					return tools.ToolResult{}, err
				}
				return route.build(filesystem).Execute(ctx.Context, arguments)
			},
		}
		definition.Representations = currentRepresentations(metadata, operationKeys, outcomes)
		definitions = append(definitions, definition)
	}
	discovery := application.RootDiscovery()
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
			Handle: func(ctx handlers.Context, invocation execution.CatalogInvocation, arguments json.RawMessage) (tools.ToolResult, error) {
				return route.build(discovery, invocation.Request()).Execute(ctx.Context, arguments)
			},
			Representations: currentRepresentations(route.build(nil, execution.Request{}), []execution.OperationKey{key},
				[]tools.CatalogOutcome{{Operation: key, Result: "complete"}}),
		})
	}
	return tools.NewCatalog(bind, validateProfileView, definitions...)
}

func currentRepresentations(metadata tools.Tool, keys []execution.OperationKey, outcomes []tools.CatalogOutcome) []tools.CatalogRepresentation {
	var representations []tools.CatalogRepresentation
	for _, revision := range []execution.Protocol{execution.MCP20251125, execution.MCP20260728} {
		representations = append(representations, tools.CatalogRepresentation{
			Support:  tools.CatalogSupport{Revision: revision, Backend: execution.CurrentProcess, Origin: execution.InheritedSTDIO, Platform: runtime.GOOS},
			Metadata: metadata, Variants: keys, Outcomes: outcomes,
		})
	}
	return representations
}

type filesystemTool func(fs.FileSystem) tools.Tool

type filesystemRegistration struct {
	build   filesystemTool
	route   execution.OperationID
	results []string
}

func filesystemTools(maxFileSize int64) []filesystemRegistration {
	return []filesystemRegistration{
		{func(f fs.FileSystem) tools.Tool { return tools.NewListDirectoryTool(f) }, fsapp.ListOperation, []string{"complete"}},
		{func(f fs.FileSystem) tools.Tool { return tools.NewReadFileTool(f, maxFileSize) }, fsapp.ReadOperation, []string{"complete"}},
		{func(f fs.FileSystem) tools.Tool { return tools.NewGetPathInfoTool(f) }, fsapp.StatOperation, []string{"existing", "missing"}},
		{func(f fs.FileSystem) tools.Tool { return tools.NewWriteFileTool(f) }, fsapp.WriteOperation, []string{"complete"}},
		{func(f fs.FileSystem) tools.Tool { return tools.NewCreateDirectoryTool(f) }, fsapp.MkdirOperation, []string{"complete"}},
		{func(f fs.FileSystem) tools.Tool { return tools.NewDeletePathTool(f) }, fsapp.DeleteOperation, []string{"complete"}},
		{func(f fs.FileSystem) tools.Tool { return tools.NewCopyPathTool(f) }, fsapp.CopyOperation, []string{"complete"}},
		{func(f fs.FileSystem) tools.Tool { return tools.NewMovePathTool(f) }, fsapp.MoveOperation, []string{"complete"}},
	}
}
