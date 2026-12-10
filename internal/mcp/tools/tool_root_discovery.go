package tools

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/operation"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/rootdiscovery"
)

type rootDiscoveryTool struct {
	app     *rootdiscovery.Application
	request execution.Request
	detail  bool
}

func NewListRootsTool(a *rootdiscovery.Application, request execution.Request) Tool {
	return rootDiscoveryTool{app: a, request: request}
}

func NewGetRootInfoTool(a *rootdiscovery.Application, request execution.Request) Tool {
	return rootDiscoveryTool{app: a, request: request, detail: true}
}

func (t rootDiscoveryTool) Name() string {
	if t.detail {
		return operation.GetRootInfoTool
	}
	return operation.ListRootsTool
}

func (t rootDiscoveryTool) Description() string {
	if t.detail {
		return "Inspect one authorized root's capabilities and optional policy details. Use list_roots to find root IDs or get_path_info for metadata about a filesystem path."
	}
	return "Discover authorized root IDs for filesystem calls. Results are ordered by root ID. Continue with next_after_root_id only when it is returned."
}

func (t rootDiscoveryTool) InputSchema() any {
	if t.detail {
		return objectOutputSchema(map[string]any{
			"root_id": describedRootIDSchema("Exact authorized root ID returned by list_roots."),
			"fields": map[string]any{
				"type": "array", "uniqueItems": true,
				"description": "Policy groups to include when available. Omit for the root summary and available_fields.",
				"items":       map[string]any{"enum": rootdiscovery.Groups()},
			},
		}, "root_id")
	}
	return closedRootObject(map[string]any{
		"limit": map[string]any{
			"type": "integer", "minimum": 1, "maximum": config.MaxRoots, "default": rootdiscovery.DefaultLimit,
			"description": "Maximum number of roots in this page. Omission uses 32.",
		},
		"after_root_id": describedRootIDSchema("Exclusive starting position in root ID order. Use the previous next_after_root_id to continue."),
	})
}

func (t rootDiscoveryTool) Definition() protocol.Tool {
	title := "List Roots"
	if t.detail {
		title = "Get Root Info"
	}
	return protocol.Tool{
		Name: t.Name(), Title: title, Description: t.Description(), InputSchema: t.InputSchema(),
		OutputSchema: t.outputSchema(), Annotations: protocol.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}
}

func (t rootDiscoveryTool) outputSchema() map[string]any {
	stringValue := map[string]any{"type": "string"}
	boolValue := map[string]any{"type": "boolean"}
	root := map[string]any{
		"root_id": rootIDSchema(), "title": stringValue, "read": boolValue, "write": boolValue,
		"capabilities": map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": stringValue},
	}
	required := []string{"root_id", "read", "write", "capabilities"}
	if !t.detail {
		return objectOutputSchema(map[string]any{
			"roots":              map[string]any{"type": "array", "maxItems": config.MaxRoots, "items": objectOutputSchema(root, required...)},
			"next_after_root_id": rootIDSchema(),
		}, "roots")
	}
	limits := make(map[string]any)
	for _, field := range rootdiscovery.LimitNames() {
		limits[field] = map[string]any{"type": "integer", "minimum": 1}
	}
	root["available_fields"] = map[string]any{
		"type": "array", "uniqueItems": true, "items": map[string]any{"enum": rootdiscovery.Groups()},
	}
	root[string(rootdiscovery.Limits)] = closedRootObject(limits)
	root[string(rootdiscovery.FileTypePolicy)] = objectOutputSchema(map[string]any{
		"allowed_extensions":            map[string]any{"type": []string{"array", "null"}, "items": stringValue},
		"allow_files_without_extension": boolValue,
	}, "allowed_extensions", "allow_files_without_extension")
	root[string(rootdiscovery.LinkPolicyGroup)] = objectOutputSchema(map[string]any{
		"follow_symbolic_links": boolValue,
	}, "follow_symbolic_links")
	return objectOutputSchema(root, append(required, "available_fields")...)
}

func closedRootObject(properties map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
}

func (t rootDiscoveryTool) ResultContract() ResultContract {
	limit := rootdiscovery.MaxListBytes
	if t.detail {
		limit = rootdiscovery.MaxInfoBytes
	}
	return ResultContract{{Name: defaultVariant, ObjectKind: StructuredPayload, Mode: InlineTransfer, State: CompleteResult, MaxObjectBytes: limit}}
}

func (t rootDiscoveryTool) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	if t.app == nil {
		return ToolResult{}, execution.ErrMismatch
	}
	if t.detail {
		var query rootdiscovery.InfoQuery
		if err := decodeStrictArguments(ctx, args, map[string]any{"root_id": &query.RootID, "fields": &query.Fields}); err != nil {
			return ToolResult{}, err
		}
		info, err := t.app.Info(ctx, t.request, query)
		if err != nil {
			return ToolResult{}, rootDiscoveryError(err)
		}
		return prepareResultLimit(ctx, info.ResultLimit, NewToolResult(defaultVariant, rootInfoResult{info}), t.ResultContract())
	}
	query := rootdiscovery.ListQuery{Limit: rootdiscovery.DefaultLimit}
	var after *config.RootID
	if err := decodeStrictArguments(ctx, args, map[string]any{"limit": &query.Limit, "after_root_id": &after}); err != nil {
		return ToolResult{}, err
	}
	if after != nil {
		if !after.Valid() {
			return ToolResult{}, invalidArgumentsError()
		}
		query.After = *after
	}
	page, err := t.app.List(ctx, t.request, query)
	if err != nil {
		return ToolResult{}, rootDiscoveryError(err)
	}
	return prepareResultLimit(ctx, page.ResultLimit, NewToolResult(defaultVariant, rootPageResult{page}), t.ResultContract())
}

func rootDiscoveryError(err error) error {
	switch {
	case errors.Is(err, rootdiscovery.ErrInvalidQuery):
		return invalidArgumentsError()
	case errors.Is(err, execution.ErrRootNotVisible):
		return mapFilesystemError(fs.ErrNotFound)
	case errors.Is(err, resource.ErrLimitExceeded):
		return mapFilesystemError(fs.ErrLimitExceeded)
	case errors.Is(err, audit.ErrUnavailable):
		return mapFilesystemError(err)
	default:
		return err
	}
}

type rootPageResult struct{ rootdiscovery.Page }
type rootInfoResult struct{ rootdiscovery.Info }
