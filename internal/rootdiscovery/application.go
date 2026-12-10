// Package rootdiscovery projects caller-authorized metadata from immutable
// named-root snapshots. Its inputs and results are independent of MCP.
package rootdiscovery

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/operation"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
)

const (
	ListOperation                          = operation.ListRoots
	InfoOperation                          = operation.GetRootInfo
	Route         execution.CatalogRouteID = "roots"
	DefaultLimit                           = 32
	MaxListBytes                           = 512 * 1024
	MaxInfoBytes                           = 128 * 1024
)

var ErrInvalidQuery = errors.New("invalid root discovery query")

type Summary struct {
	RootID       config.RootID   `json:"root_id"`
	Title        string          `json:"title,omitempty"`
	Read         bool            `json:"read"`
	Write        bool            `json:"write"`
	Capabilities []capability.ID `json:"capabilities"`
}

type ListQuery struct {
	Limit int
	After config.RootID
}

type Page struct {
	Roots        []Summary     `json:"roots"`
	Next         config.RootID `json:"next_after_root_id,omitempty"`
	ResultLimit  int64         `json:"-"`
	encodedBytes int
}

func (p Page) EncodedBytes() int { return p.encodedBytes }

type InfoQuery struct {
	RootID config.RootID
	Fields []Group
}

type Info struct {
	Summary
	AvailableFields []Group          `json:"available_fields"`
	Limits          map[string]int64 `json:"limits,omitempty"`
	FileTypes       *FileTypes       `json:"file_types,omitempty"`
	LinkPolicy      *LinkPolicy      `json:"link_policy,omitempty"`
	ResultLimit     int64            `json:"-"`
	encodedBytes    int
}

func (i Info) EncodedBytes() int { return i.encodedBytes }

type FileTypes struct {
	AllowedExtensions  []string `json:"allowed_extensions"`
	AllowExtensionless bool     `json:"allow_files_without_extension"`
}

type LinkPolicy struct {
	FollowSymlinks bool `json:"follow_symbolic_links"`
}

type query struct {
	operation execution.OperationID
	list      ListQuery
	info      InfoQuery
}

type result struct {
	page Page
	info Info
}

type Application struct {
	dispatcher *execution.Dispatcher[query, result]
}

func Declarations() []execution.Declaration {
	var declarations []execution.Declaration
	for _, tool := range operation.RootDiscoveryTools() {
		for _, variant := range tool.Variants {
			key := execution.OperationKey{Name: tool.Operation, Variant: variant.ID}
			declarations = append(declarations, execution.Declaration{Key: key, RootDiscovery: true})
		}
	}
	return declarations
}

func BindCurrentProcess(registry *roots.Registry, policy *execution.PolicyBinding, source execution.CatalogRoute,
	identity execution.Identity, generation string, auditing *execution.Auditing) (*Application, error) {
	if registry == nil {
		return nil, execution.ErrMismatch
	}
	derivation, err := execution.BindRootDerivation(registry, source)
	if err != nil {
		return nil, err
	}
	routes := execution.Routes[query]{
		Audit: auditing, Declarations: Declarations(), RootDerivation: derivation,
		Key: func(q query) execution.OperationKey {
			return execution.OperationKey{Name: q.operation, Variant: execution.DefaultVariant}
		},
		Resolve: func(context.Context, query) ([]execution.Resource, error) { return nil, nil },
	}
	dispatcher, err := execution.NewDispatcher(policy, execution.CurrentProcess, routes, execution.Registration[query, result]{
		ID: execution.CurrentProcess, Identity: identity, Operations: routes.OperationKeys(),
		Backend: currentProcess{registry: registry, identity: identity, generation: generation},
	})
	if err != nil {
		return nil, err
	}
	return &Application{dispatcher: dispatcher}, nil
}

func (a *Application) CatalogRoute() execution.CatalogRoute { return a.dispatcher.CatalogRoute() }

func (a *Application) List(ctx context.Context, request execution.Request, q ListQuery) (Page, error) {
	if q.Limit < 1 || q.Limit > config.MaxRoots || (q.After != "" && !q.After.Valid()) {
		return Page{}, ErrInvalidQuery
	}
	r, err := a.dispatcher.Dispatch(ctx, request, query{operation: ListOperation, list: q}, nil)
	return r.page, err
}

func (a *Application) Info(ctx context.Context, request execution.Request, q InfoQuery) (Info, error) {
	if !q.RootID.Valid() || !ValidGroups(q.Fields) {
		return Info{}, ErrInvalidQuery
	}
	r, err := a.dispatcher.Dispatch(ctx, request, query{operation: InfoOperation, info: q}, nil)
	return r.info, err
}

type currentProcess struct {
	registry   *roots.Registry
	identity   execution.Identity
	generation string
}

func (b currentProcess) Execute(ctx context.Context, invocation execution.Invocation[query]) (execution.Completion[result], error) {
	binding := invocation.Binding()
	if err := binding.Verify(ctx, execution.CurrentProcess, b.identity, b.generation); err != nil {
		return execution.Completion[result]{}, err
	}
	if !b.registry.MatchesProfile(binding.Profile().Policy()) {
		return execution.Completion[result]{}, execution.ErrMismatch
	}
	if err := execution.CheckCurrentProcess(b.identity); err != nil {
		return execution.Completion[result]{}, err
	}
	if err := invocation.AdmitEffect(ctx); err != nil {
		return execution.Completion[result]{}, err
	}
	q := invocation.Command()
	var value result
	var err error
	if q.operation == ListOperation {
		value.page, err = b.list(ctx, binding, q.list)
	} else {
		value.info, err = b.info(ctx, binding, q.info)
	}
	if err == nil {
		err = execution.CheckCurrentProcess(b.identity)
	}
	return execution.Complete(binding, value), err
}

func (b currentProcess) list(ctx context.Context, binding *execution.Binding, q ListQuery) (Page, error) {
	page := Page{Roots: make([]Summary, 0, q.Limit), ResultLimit: binding.Request().ResultBytes()}
	for _, id := range b.registry.IDs() {
		if id <= q.After {
			continue
		}
		use, err := binding.RootUse(ctx, id)
		if errors.Is(err, execution.ErrRootNotVisible) {
			continue
		}
		if err != nil {
			return Page{}, err
		}
		if len(page.Roots) == q.Limit {
			page.Next = page.Roots[len(page.Roots)-1].RootID
			break
		}
		page.ResultLimit = min(page.ResultLimit, use.ResultBytes)
		page.Roots = append(page.Roots, b.summary(id, use))
	}
	size, err := checkSize(page, min(MaxListBytes, page.ResultLimit))
	if err != nil {
		return Page{}, err
	}
	page.encodedBytes = size
	return page, nil
}

func (b currentProcess) info(ctx context.Context, binding *execution.Binding, q InfoQuery) (Info, error) {
	use, err := binding.RootUse(ctx, q.RootID)
	if err != nil {
		return Info{}, err
	}
	info := Info{
		Summary: b.summary(q.RootID, use), AvailableFields: make([]Group, 0, len(groups)),
		ResultLimit: min(use.ResultBytes, MaxInfoBytes),
	}
	for _, spec := range groups {
		if use.Fields&spec.fields == 0 {
			continue
		}
		info.AvailableFields = append(info.AvailableFields, spec.group)
		if !slices.Contains(q.Fields, spec.group) {
			continue
		}
		switch spec.group {
		case Limits:
			limits, err := b.registry.LimitsForRoot(q.RootID)
			if err != nil {
				return Info{}, execution.ErrMismatch
			}
			list, deleteEntries := b.registry.EntryLimits()
			info.Limits = projectLimits(use.Fields, limits, list, deleteEntries)
		case FileTypePolicy:
			policy := b.registry.FileTypesForRoot(q.RootID)
			info.FileTypes = &FileTypes{policy.AllowedExtensions(), policy.AllowExtensionless()}
		case LinkPolicyGroup:
			info.LinkPolicy = &LinkPolicy{b.registry.FollowSymlinksForRoot(q.RootID)}
		}
	}
	size, err := checkSize(info, min(info.ResultLimit, binding.Request().ResultBytes()))
	if err != nil {
		return Info{}, err
	}
	info.encodedBytes = size
	return info, nil
}

func (b currentProcess) summary(id config.RootID, use execution.EffectiveRootUse) Summary {
	return Summary{RootID: id, Title: b.registry.TitleForRoot(id), Read: use.Read,
		Write: use.Write, Capabilities: use.Capabilities}
}

func checkSize(value any, limit int64) (int, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return 0, execution.ErrMismatch
	}
	if int64(len(encoded)) > limit {
		return 0, resource.ErrLimitExceeded
	}
	return len(encoded), nil
}
