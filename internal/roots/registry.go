// Package roots binds configured root identities to confined filesystems.
package roots

import (
	"slices"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

// Registry binds each configured root ID to its access set and confined
// backend and checks the instance profile at the domain boundary.
type Registry struct {
	ids                              []config.RootID
	entries                          map[config.RootID]entry
	profile                          capability.Policy
	operations                       fs.Operations
	maxListEntries, maxDeleteEntries int
}

// Metadata contains only fields that may be used for a public projection.
// Callers must authorize each field before releasing it.
type metadata struct {
	Title          string
	FileTypes      config.FileTypePolicy
	FollowSymlinks bool
}

type entry struct {
	budget          *resource.Meter
	limits          resource.Limits
	access          capability.Set
	backend         *fs.LocalFileSystem
	allowProcessCWD bool
	metadata        metadata
}

// New validates and binds every root before returning the registry.
func New(cfg config.Config) (*Registry, error) {
	return newRegistry(cfg, nil)
}

// NewWithNativeAcquisitionObserver binds native acquisition observations to
// configured root IDs without granting access to the underlying backends.
func NewWithNativeAcquisitionObserver(cfg config.Config, observe func(config.RootID, string)) (*Registry, error) {
	return newRegistry(cfg, observe)
}

func newRegistry(cfg config.Config, observe func(config.RootID, string)) (*Registry, error) {
	profile := cfg.Profile()
	operations, err := fs.BindOperations(profile.Catalog())
	if err != nil {
		return nil, err
	}
	files := cfg.Files()
	definitions := files.Roots()
	policy := security.Policy{
		AllowHiddenFiles: cfg.Security().AllowHiddenFiles(),
		AllowUNCPaths:    cfg.Security().AllowUNCPaths(),
	}
	guards := make([]*security.PathGuard, 0, len(definitions))
	for _, def := range definitions {
		policy.FollowSymlinks = def.FollowSymlinks
		guard, err := security.NewPathGuardWithPolicy(def.Path, policy)
		if err != nil {
			return nil, err
		}
		guards = append(guards, guard)
	}
	bindings, err := cfg.ProtectDataRoots(guards)
	if err != nil {
		return nil, err
	}
	limits := make([]fs.Limits, len(definitions))
	fileTypes := make([]config.FileTypePolicy, len(definitions))
	exclusions := make([]config.PathExclusions, len(definitions))
	for i, def := range definitions {
		l := def.Limits
		fileTypes[i] = def.FileTypes
		exclusions[i] = def.Excluded
		limits[i] = fs.Limits{MaxFileSize: l.File, MaxWriteSize: l.Write, MaxScanSize: l.Scan,
			MaxResultSize: l.Result, MaxTempSize: l.Temp, MaxListEntries: files.MaxListEntries(), MaxDeleteEntries: files.MaxDeleteEntries()}
	}
	backends, err := fs.NewProtectedRootFileSystemsWithExclusions(bindings, limits, exclusions, fileTypes...)
	if err != nil {
		return nil, err
	}
	registry := &Registry{
		ids:     make([]config.RootID, 0, len(definitions)),
		entries: make(map[config.RootID]entry, len(definitions)),
		profile: profile.Policy(), operations: operations,
		maxListEntries: files.MaxListEntries(), maxDeleteEntries: files.MaxDeleteEntries(),
	}
	for i, def := range definitions {
		budget, err := resource.NewMeter(def.Limits)
		if err != nil {
			return nil, err
		}
		registry.ids = append(registry.ids, def.ID)
		backend := backends[i]
		if observe != nil {
			backend = backend.WithNativeAcquisitionObserver(func(relative string) { observe(def.ID, relative) })
		}
		registry.entries[def.ID] = entry{
			access: def.Access, limits: def.Limits, budget: budget, backend: backend, allowProcessCWD: def.AllowProcessCWD,
			metadata: metadata{Title: def.Title, FileTypes: def.FileTypes, FollowSymlinks: def.FollowSymlinks},
		}
	}
	return registry, nil
}

func (r *Registry) TitleForRoot(id config.RootID) string {
	return r.entries[id].metadata.Title
}

func (r *Registry) FileTypesForRoot(id config.RootID) config.FileTypePolicy {
	return r.entries[id].metadata.FileTypes
}

func (r *Registry) FollowSymlinksForRoot(id config.RootID) bool {
	return r.entries[id].metadata.FollowSymlinks
}

func (r *Registry) EntryLimits() (list, delete int) {
	return r.maxListEntries, r.maxDeleteEntries
}

// LimitsForRoot returns the immutable effective value for an exact root ID.
// This grants no access and never exposes a backend or path.
func (r *Registry) LimitsForRoot(id config.RootID) (resource.Limits, error) {
	root, ok := r.entries[id]
	if !ok {
		return resource.Limits{}, fs.ErrUnknownRoot
	}
	return root.limits, nil
}

// AccessForRoot returns immutable resource grants for pre-dispatch admission.
// Native effects still pass through this registry and its confined filesystem.
func (r *Registry) AccessForRoot(id config.RootID) (capability.Set, resource.Limits, error) {
	root, ok := r.entries[id]
	if !ok {
		return capability.Set{}, resource.Limits{}, fs.ErrUnknownRoot
	}
	return root.access, root.limits, nil
}

func (r *Registry) MatchesProfile(policy capability.Policy) bool {
	return r.profile.Ceiling() == policy.Ceiling() && r.profile.Grants().Equal(policy.Grants())
}

// ReserveTemp enforces the aggregate live scratch ceiling for this exact root
// across concurrent operations. It grants no filesystem or backend access.
// Consumers also enforce any tighter operation/request allowance and defer
// release before allocating scratch. Aliased IDs retain separate budgets.
func (r *Registry) ReserveTemp(id config.RootID, n int64) (func(), error) {
	root, ok := r.entries[id]
	if !ok {
		return nil, fs.ErrUnknownRoot
	}
	return root.budget.ReserveTemp(n)
}

// IDs returns an independent snapshot in canonical ID order.
func (r *Registry) IDs() []config.RootID { return slices.Clone(r.ids) }

func (r *Registry) backendFor(id config.RootID, action fs.Operation) (*fs.LocalFileSystem, error) {
	root, ok := r.entries[id]
	if !ok {
		return nil, fs.ErrUnknownRoot
	}
	operation := r.operations[action]
	if !r.profile.Allows(operation) || !operation.Requirement().SatisfiedBy(root.access) {
		return nil, fs.ErrRootAccessDenied
	}
	return root.backend, nil
}
