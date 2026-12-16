package security

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrEmptyRoot is returned when the configured root path is empty.
	ErrEmptyRoot = errors.New("root path must not be empty")

	// ErrRootNotDirectory is returned when the configured or effective root is not a directory.
	ErrRootNotDirectory = errors.New("root path is not a directory")

	// ErrAbsolutePath is returned when a user path is absolute.
	ErrAbsolutePath = errors.New("absolute paths are not allowed")

	// ErrEmptyPath is returned when a resource does not name a relative path.
	ErrEmptyPath = errors.New("relative path must not be empty")

	// ErrPathTraversal is returned when a user path attempts to escape the root.
	ErrPathTraversal = errors.New("path traversal detected")

	// ErrOutsideRoot is returned when the resolved path is outside the configured root.
	ErrOutsideRoot = errors.New("access outside root denied")

	// ErrProtectedPath means configuration protection cannot be established at bootstrap.
	ErrProtectedPath = errors.New("cannot establish configuration protection for root")

	// ErrHiddenPathDenied is returned when hidden path access is disabled.
	ErrHiddenPathDenied = errors.New("hidden path access denied")

	// ErrUNCPathDenied is returned when UNC path access is disabled.
	ErrUNCPathDenied = errors.New("UNC path access denied")

	// ErrSymlinkDenied is returned when symlink following is disabled.
	ErrSymlinkDenied = errors.New("symlink access denied")

	// ErrReparsePointDenied is returned when Windows reparse point access is denied.
	ErrReparsePointDenied = errors.New("reparse point access denied")
)

// Policy controls optional filesystem access behavior.
type Policy struct {
	AllowHiddenFiles bool
	AllowUNCPaths    bool
	FollowSymlinks   bool
}

// DefaultPolicy returns the secure default filesystem policy.
func DefaultPolicy() Policy {
	return Policy{
		AllowHiddenFiles: false,
		AllowUNCPaths:    false,
		FollowSymlinks:   false,
	}
}

// SafePath represents a filesystem path that has passed validation.
type SafePath struct {
	path string
}

// String returns the absolute safe path.
func (p SafePath) String() string {
	return p.path
}

// Base returns the last path element.
func (p SafePath) Base() string {
	return filepath.Base(p.path)
}

// Dir returns the directory component.
func (p SafePath) Dir() string {
	return filepath.Dir(p.path)
}

// PathGuard validates and resolves user-provided paths against a sandbox root.
type PathGuard struct {
	root          string
	effectiveRoot string
	resolveRoot   func() (string, error)
	rootInfo      os.FileInfo
	rootLinks     []LinkIdentity
	policy        Policy
}

// NewPathGuard creates a new PathGuard.
func NewPathGuard(root string) (*PathGuard, error) {
	return NewPathGuardWithPolicy(root, DefaultPolicy())
}

// NewPathGuardWithPolicy creates a new PathGuard with an explicit policy.
func NewPathGuardWithPolicy(root string, policy Policy) (*PathGuard, error) {
	if strings.TrimSpace(root) == "" {
		return nil, ErrEmptyRoot
	}

	if !policy.AllowUNCPaths && isUNCPath(root) {
		return nil, ErrUNCPathDenied
	}

	absoluteRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return nil, err
	}

	if !policy.AllowUNCPaths && isUNCPath(absoluteRoot) {
		return nil, ErrUNCPathDenied
	}

	if err := validatePathMetadata(absoluteRoot, policy); err != nil {
		return nil, err
	}
	if err := validateRootChain(absoluteRoot, policy, 0); err != nil {
		return nil, err
	}

	resolveRoot := prepareRootResolver(absoluteRoot)
	effectiveRoot, err := resolveRoot()
	if err != nil {
		return nil, err
	}

	effectiveInfo, err := PathIdentity(effectiveRoot)
	if err != nil {
		return nil, err
	}
	if !effectiveInfo.IsDir() {
		return nil, ErrRootNotDirectory
	}
	rootLinks, err := snapshotLinks(filepath.VolumeName(absoluteRoot)+string(filepath.Separator), absoluteRoot, nil)
	if err != nil {
		return nil, err
	}
	current, err := PathIdentity(absoluteRoot)
	if err != nil || !os.SameFile(current, effectiveInfo) {
		return nil, ErrOutsideRoot
	}

	return &PathGuard{
		root:          absoluteRoot,
		effectiveRoot: effectiveRoot,
		resolveRoot:   resolveRoot,
		rootInfo:      effectiveInfo,
		rootLinks:     rootLinks,
		policy:        policy,
	}, nil
}

// Root returns the absolute sandbox root.
func (g *PathGuard) Root() string {
	return g.root
}

// EffectiveRoot returns the validated, resolved data-root path.
func (g *PathGuard) EffectiveRoot() string {
	return g.effectiveRoot
}

// ValidateRootIdentity binds a native operation's opened root to bootstrap.
// A path-only resolution is never authority to substitute a different root.
func (g *PathGuard) ValidateRootIdentity(info os.FileInfo) error {
	if info == nil || !info.IsDir() || !os.SameFile(g.rootInfo, info) {
		return ErrOutsideRoot
	}
	if err := validateNativeRootMetadata(info, g.policy); err != nil {
		return err
	}
	if err := validateRootChain(g.root, g.policy, 0); err != nil {
		return err
	}
	links, err := snapshotLinks(filepath.VolumeName(g.root)+string(filepath.Separator), g.root, nil)
	if err != nil || !SameLinks(g.rootLinks, links) {
		return ErrOutsideRoot
	}
	return nil
}

// RevalidateEffect rechecks a previously selected absolute operand or an
// implicit descendant of an authorized tree effect. It returns the effective
// name observed by this check, or an empty name for a missing operand. Hidden
// selection is checked before domain dispatch. This metadata-only method
// grants no selection, root access or effect permission.
func (g *PathGuard) RevalidateEffect(path string) (string, error) {
	if !filepath.IsAbs(path) || !isInsideRoot(g.root, path) {
		return "", ErrOutsideRoot
	}
	relative, err := filepath.Rel(g.root, path)
	if err != nil {
		return "", ErrOutsideRoot
	}
	structural := *g
	structural.policy.AllowHiddenFiles = true
	_, effective, err := structural.resolveForCreate(relative)
	return effective, err
}

// Resolve validates and resolves a user path against the sandbox root.
func (g *PathGuard) Resolve(userPath string) (SafePath, error) {
	return g.ResolveForCreate(userPath)
}

// ResolveExisting validates and resolves an existing user path against the sandbox root.
func (g *PathGuard) ResolveExisting(userPath string) (SafePath, error) {
	resolvedPath, err := g.resolveLexical(userPath)
	if err != nil {
		return SafePath{}, err
	}

	if err := g.validateExistingPathPolicy(resolvedPath); err != nil {
		return SafePath{}, err
	}

	effectivePath, err := evalEffectivePath(resolvedPath)
	if err != nil {
		return SafePath{}, err
	}

	if !isInsideRoot(g.effectiveRoot, effectivePath) {
		return SafePath{}, ErrOutsideRoot
	}

	return SafePath{
		path: resolvedPath,
	}, nil
}

// ResolveForCreate validates a user path for creation or replacement.
func (g *PathGuard) ResolveForCreate(userPath string) (SafePath, error) {
	path, _, err := g.resolveForCreate(userPath)
	return path, err
}

func (g *PathGuard) resolveForCreate(userPath string) (SafePath, string, error) {
	resolvedPath, err := g.resolveLexical(userPath)
	if err != nil {
		return SafePath{}, "", err
	}
	// Enforce link policy on existing components before an evaluator can
	// traverse their targets. Missing suffixes still use the parent contract.
	if err := g.validateExistingPathPolicy(resolvedPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return SafePath{}, "", err
	}

	effectivePath, err := evalEffectivePath(resolvedPath)
	if err == nil {
		if err := g.validateExistingPathPolicy(resolvedPath); err != nil {
			return SafePath{}, "", err
		}

		if !isInsideRoot(g.effectiveRoot, effectivePath) {
			return SafePath{}, "", ErrOutsideRoot
		}

		return SafePath{
			path: resolvedPath,
		}, effectivePath, nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return SafePath{}, "", err
	}

	effectiveParent, err := g.resolveExistingParent(resolvedPath)
	if err != nil {
		return SafePath{}, "", err
	}

	if !isInsideRoot(g.effectiveRoot, effectiveParent) {
		return SafePath{}, "", ErrOutsideRoot
	}

	return SafePath{
		path: resolvedPath,
	}, "", nil
}

func (g *PathGuard) resolveLexical(userPath string) (string, error) {
	if strings.TrimSpace(userPath) == "" {
		return "", ErrEmptyPath
	}
	normalizedUserPath := filepath.Clean(userPath)

	if !g.policy.AllowUNCPaths && isUNCPath(normalizedUserPath) {
		return "", ErrUNCPathDenied
	}

	if filepath.IsAbs(normalizedUserPath) || filepath.VolumeName(normalizedUserPath) != "" ||
		strings.HasPrefix(normalizedUserPath, string(filepath.Separator)) {
		return "", ErrAbsolutePath
	}

	if isTraversalPath(normalizedUserPath) {
		return "", ErrPathTraversal
	}

	if !g.policy.AllowHiddenFiles && hasHiddenPathComponent(normalizedUserPath) {
		return "", ErrHiddenPathDenied
	}

	resolvedPath, err := filepath.Abs(filepath.Join(g.root, normalizedUserPath))
	if err != nil {
		return "", err
	}

	if !isInsideRoot(g.root, resolvedPath) {
		return "", ErrOutsideRoot
	}

	return resolvedPath, nil
}

func (g *PathGuard) resolveExistingParent(path string) (string, error) {
	current := filepath.Clean(path)

	for {
		parent := filepath.Dir(current)
		if parent == current {
			return "", ErrOutsideRoot
		}

		if !isInsideRoot(g.root, parent) {
			return "", ErrOutsideRoot
		}

		if err := g.validateExistingPathPolicy(parent); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				current = parent
				continue
			}

			return "", err
		}

		effectiveParent, err := evalEffectivePath(parent)
		if err == nil {
			return effectiveParent, nil
		}

		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}

		current = parent
	}
}

// ResolveListEntry admits a discovered entry for native inspection. Filtered
// entries return false. A missing entry retains its error so the caller can
// apply protections for missing operands before reporting absence.
func (g *PathGuard) ResolveListEntry(parent SafePath, name string) (SafePath, bool, error) {
	if !g.policy.AllowHiddenFiles && isHiddenName(name) {
		return SafePath{}, false, nil
	}

	entryPath := filepath.Join(parent.String(), name)
	relative, err := filepath.Rel(g.root, entryPath)
	if err != nil || isTraversalPath(relative) {
		return SafePath{}, false, ErrOutsideRoot
	}
	entryPath, err = g.resolveLexical(relative)
	if err != nil {
		return SafePath{}, false, err
	}

	if err := g.validateExistingPathPolicy(entryPath); err != nil {
		if errors.Is(err, ErrHiddenPathDenied) ||
			errors.Is(err, ErrSymlinkDenied) ||
			errors.Is(err, ErrReparsePointDenied) ||
			errors.Is(err, ErrOutsideRoot) {
			return SafePath{}, false, nil
		}

		return SafePath{}, false, err
	}

	effectivePath, err := evalEffectivePath(entryPath)
	if err != nil {
		return SafePath{}, false, err
	}

	if !isInsideRoot(g.effectiveRoot, effectivePath) {
		return SafePath{}, false, nil
	}

	return SafePath{path: entryPath}, true, nil
}

func (g *PathGuard) validateExistingPathPolicy(path string) error {
	return g.validatePathChain(path, 0)
}

func (g *PathGuard) validatePathChain(path string, depth int) error {
	relative, err := filepath.Rel(g.root, path)
	if err != nil || !isInsideRoot(g.root, path) {
		return ErrOutsideRoot
	}

	if relative == "." {
		return validatePathMetadata(g.root, g.policy)
	}

	_, err = walkLinkComponents(g.effectiveRoot, relative, path, &g.policy, depth, nil)
	return err
}

func isTraversalPath(path string) bool {
	return path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator))
}

func hasHiddenPathComponent(path string) bool {
	if path == "." {
		return false
	}

	for _, component := range strings.Split(path, string(filepath.Separator)) {
		if isHiddenName(component) {
			return true
		}
	}

	return false
}

func isHiddenName(name string) bool {
	return name != "" && name != "." && name != ".." && strings.HasPrefix(name, ".")
}

func isInsideRoot(root string, resolvedPath string) bool {
	relative, err := filepath.Rel(root, resolvedPath)
	if err != nil {
		return false
	}

	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}
