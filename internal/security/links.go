package security

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func relativeLinkTarget(path string) (string, error) {
	target, err := nativeLinkTarget(path)
	if err != nil {
		return "", err
	}
	if target == "" || filepath.IsAbs(target) || filepath.VolumeName(target) != "" ||
		strings.HasPrefix(target, string(filepath.Separator)) || isUNCPath(target) {
		return "", ErrSymlinkDenied
	}
	return target, nil
}

// RelativeLinkTarget returns the native relative substitute target after
// platform classification. It reads link metadata only and grants no access.
func RelativeLinkTarget(path string) (string, error) { return relativeLinkTarget(path) }

// EffectivePath resolves existing components with the same native link
// semantics as PathGuard. Missing suffixes retain their exact names. This
// metadata helper is not authorization; callers must first use their guard.
func EffectivePath(path string) (string, error) {
	current := filepath.Clean(path)
	var missing []string
	for {
		effective, err := evalEffectivePath(current)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				effective = filepath.Join(effective, missing[i])
			}
			return filepath.Clean(effective), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
}

// LinkIdentity is an opaque metadata-only snapshot. It grants no access.
// Native consumers recheck it together with their opened parent and object.
type LinkIdentity struct {
	path         string
	info         os.FileInfo
	target       string
	selectedPath string
}

// HasLeafLink identifies the input entry in an already captured link snapshot.
// It grants no access and does not classify or follow an uncaptured object.
func HasLeafLink(path string, links []LinkIdentity) bool {
	return LeafLinkEntryInfo(path, links) != nil
}

// LeafLinkEntryInfo returns the captured identity of the selected link entry.
// Its metadata describes the entry itself, separate from the resolved target.
func LeafLinkEntryInfo(path string, links []LinkIdentity) os.FileInfo {
	for _, link := range links {
		if configPathEqual(path, link.selectedPath) {
			return link.info
		}
	}
	return nil
}

// LinkIdentities records every followed link, including chained targets.
// Callers first resolve the operand through PathGuard. Missing suffixes have
// no link identities; their existing parents are still inspected.
func (g *PathGuard) LinkIdentities(path string) ([]LinkIdentity, error) {
	return g.captureLinks(path, nil)
}

// ExclusionRoute is a spelling used during a PathGuard traversal. A complete
// spelling identifies the whole operand. A prefix before a ".." identifies
// only the traversed directory and cannot be projected as the operand.
type ExclusionRoute struct {
	Path     string
	Complete bool
}

// ExclusionTraversal records link spellings with their pending names, the
// resolved target, and directories traversed before a link target's "..".
// Missing suffixes preserve their names for policy evaluation.
// Its link identities bind this same traversal. The caller must first
// admit the operand through this PathGuard.
func (g *PathGuard) ExclusionTraversal(path string) ([]LinkIdentity, []ExclusionRoute, error) {
	var visited []ExclusionRoute
	if len(g.rootLinks) != 0 {
		// Another root's exclusions may cover directories traversed while
		// resolving this root, including ones removed by ".." in a link target.
		relative, err := filepath.Rel(g.root, path)
		if err != nil || !filepath.IsLocal(relative) {
			return nil, nil, ErrOutsideRoot
		}
		volume := filepath.VolumeName(g.root) + string(filepath.Separator)
		rootLinks, err := snapshotLinks(volume, g.root, &visited)
		if err != nil || !SameLinks(g.rootLinks, rootLinks) {
			return nil, nil, ErrOutsideRoot
		}
		for i, route := range visited {
			if route.Complete {
				visited[i].Path = filepath.Join(route.Path, relative)
			}
		}
	}
	links, err := g.captureLinks(path, &visited)
	return links, visited, err
}

func (g *PathGuard) captureLinks(path string, visited *[]ExclusionRoute) ([]LinkIdentity, error) {
	if !isInsideRoot(g.root, path) {
		return nil, ErrSymlinkDenied
	}
	relative, err := filepath.Rel(g.root, path)
	if err != nil {
		return nil, ErrOutsideRoot
	}
	return walkLinkComponents(g.effectiveRoot, relative, path, nil, 0, visited)
}

func snapshotLinks(base, path string, visited *[]ExclusionRoute) ([]LinkIdentity, error) {
	if !isInsideRoot(base, path) {
		return nil, ErrSymlinkDenied
	}
	relative, err := filepath.Rel(base, path)
	if err != nil {
		return nil, ErrOutsideRoot
	}
	return walkLinkComponents(base, relative, path, nil, 0, visited)
}

type linkComponent struct {
	link  os.FileInfo
	isDir bool
}

func classifyLinkComponent(info os.FileInfo) linkComponent {
	if info.Mode()&os.ModeSymlink != 0 {
		return linkComponent{link: info}
	}
	return linkComponent{isDir: info.IsDir()}
}

func readLinkComponent(path string, policy *Policy) (linkComponent, error) {
	if policy == nil {
		return captureLinkComponent(path)
	}
	info, err := readPolicyComponent(path, *policy)
	if err != nil {
		return linkComponent{}, err
	}
	return classifyLinkComponent(info), nil
}

// walkLinkComponents shares the actual component order between policy checks
// and identity snapshots. A target is spliced before the remaining components;
// it is never cleaned across an unresolved link. current is therefore always
// the resolved parent when a relative target or its ".." component is applied.
// A policy binds the validation walk. An already admitted path is observed
// separately for identity capture without a policy argument.
func walkLinkComponents(base, relative, selected string, policy *Policy, depth int, visited *[]ExclusionRoute) ([]LinkIdentity, error) {
	var links []LinkIdentity
	current := base
	pending := strings.Split(relative, string(filepath.Separator))
	selectingLeaf := true
	for len(pending) > 0 {
		if depth > 8 {
			return nil, ErrSymlinkDenied
		}
		part := pending[0]
		pending = pending[1:]
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if visited != nil {
				*visited = append(*visited, ExclusionRoute{Path: current})
			}
			current = filepath.Dir(current)
			if !isInsideRoot(base, current) {
				return nil, ErrOutsideRoot
			}
			continue
		}
		if policy != nil && !policy.AllowHiddenFiles && isHiddenName(part) {
			return nil, ErrHiddenPathDenied
		}
		entry := filepath.Join(current, part)
		component, err := readLinkComponent(entry, policy)
		if os.IsNotExist(err) && policy == nil {
			if visited != nil {
				for _, name := range pending {
					if name == ".." {
						return nil, ErrSymlinkDenied
					}
					entry = filepath.Join(entry, name)
				}
				*visited = append(*visited, ExclusionRoute{Path: entry, Complete: true})
			}
			return links, nil
		}
		if err != nil {
			return nil, err
		}
		if component.link != nil {
			if visited != nil {
				*visited = append(*visited, linkExclusionRoute(entry, pending))
			}
			target, err := relativeLinkTarget(entry)
			if err != nil {
				return nil, err
			}
			leaf := len(pending) == 0 && selectingLeaf
			if policy == nil {
				link := LinkIdentity{path: entry, info: component.link, target: target}
				if leaf {
					link.selectedPath = selected
				}
				links = append(links, link)
			}
			if leaf {
				selectingLeaf = false
			}
			depth++
			pending = append(strings.Split(filepath.FromSlash(target), string(filepath.Separator)), pending...)
			continue
		}
		if len(pending) > 0 && !component.isDir {
			return nil, ErrRootNotDirectory
		}
		current = entry
	}
	if depth > 8 {
		return nil, ErrSymlinkDenied
	}
	if visited != nil {
		*visited = append(*visited, ExclusionRoute{Path: current, Complete: true})
	}
	return links, nil
}

func linkExclusionRoute(entry string, pending []string) ExclusionRoute {
	// Keep the unconsumed names under the link spelling. Stop before a
	// parent component, which must be applied after actual link resolution.
	if parent := slices.Index(pending, ".."); parent >= 0 {
		return ExclusionRoute{Path: filepath.Join(append([]string{entry}, pending[:parent]...)...)}
	}
	return ExclusionRoute{Path: filepath.Join(append([]string{entry}, pending...)...), Complete: true}
}

// Root ancestors participate in native resolution too. Inspect their reparse
// classification without treating an explicitly configured ancestor's hidden
// name as a client selection. Only relative supported links may be followed.
func validateRootChain(path string, policy Policy, depth int) error {
	policy.AllowHiddenFiles = true
	base := filepath.VolumeName(path) + string(filepath.Separator)
	relative, err := filepath.Rel(base, path)
	if err != nil {
		return ErrOutsideRoot
	}
	_, err = walkLinkComponents(base, relative, path, &policy, depth, nil)
	return err
}

// SameLinks reports unchanged order, spelling, link objects and raw targets.
func SameLinks(left, right []LinkIdentity) bool {
	if len(left) != len(right) {
		return false
	}
	for i, l := range left {
		r := right[i]
		if !configPathEqual(l.path, r.path) || l.selectedPath != r.selectedPath || l.target != r.target || !os.SameFile(l.info, r.info) || !SamePolicyMetadata(l.info, r.info) {
			return false
		}
	}
	return true
}

// SamePolicyMetadata compares mutable native policy metadata only. It is not
// an object-identity or authorization check; missing observations never match.
func SamePolicyMetadata(left, right os.FileInfo) bool {
	if left == nil || right == nil {
		return false
	}
	return samePolicyMetadata(left, right)
}
