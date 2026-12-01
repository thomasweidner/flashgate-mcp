package execution

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

var ErrRootNotVisible = errors.New("root not found")

// RootUse declares the public projection of a fully admitted operation whose
// operands can all use the same exact root. A root-bearing route with another
// resource relationship must explicitly exclude it until that binding is proved.
type RootUse struct {
	Discoverable bool
	Read, Write  bool
	Fields       config.RootDisclosure
	Excluded     bool
}

func (u RootUse) valid(operands []OperandRequirement) bool {
	if u == (RootUse{}) {
		return true
	}
	if u.Excluded {
		return u == (RootUse{Excluded: true}) && slices.ContainsFunc(operands, rootOperand)
	}
	if !u.Discoverable || u.Fields & ^config.RootPublicFields != 0 || len(operands) == 0 {
		return false
	}
	var read, write bool
	for _, operand := range operands {
		if operand.Kind != Filesystem {
			return false
		}
		for _, id := range operand.Requirement.IDs() {
			read = read || id == capability.FilesRead
			write = write || id == capability.FilesWrite
		}
	}
	return (!u.Read || read) && (!u.Write || write)
}

func rootOperand(operand OperandRequirement) bool {
	return operand.Kind == Filesystem || operand.Kind == WorkingDirectory
}

// RootResource resolves operation inputs from a validated policy snapshot.
// Discovery binds the same immutable snapshot by pointer identity.
type RootResource interface {
	AccessForRoot(config.RootID) (capability.Set, resource.Limits, error)
}

// RootDerivation binds discovery to the active declarations, selected backends,
// and exact policy binding of the trusted domain routes.
type RootDerivation struct {
	policy  *PolicyBinding
	sources []CatalogRoute
}

func BindRootDerivation(snapshot RootResource, sources ...CatalogRoute) (*RootDerivation, error) {
	instance := reflect.ValueOf(snapshot)
	if instance.Kind() != reflect.Pointer || instance.IsNil() || len(sources) == 0 || sources[0].binding == nil {
		return nil, ErrMismatch
	}
	derived := &RootDerivation{policy: sources[0].binding.policy, sources: slices.Clone(sources)}
	seen := make(map[CatalogRoute]bool, len(sources))
	for _, source := range sources {
		if source.binding == nil || source.binding.policy != derived.policy ||
			source.binding.discovery != nil || source.binding.roots != snapshot || seen[source] {
			return nil, ErrMismatch
		}
		seen[source] = true
		for key := range source.binding.operations {
			decl := source.binding.declarations.byKey[key]
			if (decl.RootUse == (RootUse{}) && slices.ContainsFunc(decl.Operands, rootOperand)) ||
				((decl.Creates != nil || decl.Uses != nil) && decl.RootUse.Discoverable) {
				return nil, ErrMismatch
			}
		}
	}
	return derived, nil
}

func (d *RootDerivation) eligible() bool {
	for _, source := range d.sources {
		for key := range source.binding.operations {
			decl := source.binding.declarations.byKey[key]
			if decl.RootUse.Discoverable && source.Eligible(key) {
				return true
			}
		}
	}
	return false
}

func (d *RootDerivation) activeSourcesCovered(active map[CatalogRoute]map[OperationKey]bool) bool {
	for _, source := range d.sources {
		for key := range source.binding.operations {
			decl := source.binding.declarations.byKey[key]
			if decl.RootUse.Discoverable && source.Eligible(key) && !active[source][key] {
				return false
			}
		}
	}
	return true
}

type EffectiveRootUse struct {
	Read, Write  bool
	Capabilities []capability.ID
	Fields       config.RootDisclosure
	ResultBytes  int64
}

// RootUse authorizes every operand of each candidate operation before
// combining any public capability, usage or field from that operation.
func (b *Binding) RootUse(ctx context.Context, id config.RootID) (EffectiveRootUse, error) {
	var use EffectiveRootUse
	if b == nil || b.discovery == nil || !id.Valid() {
		return use, ErrMismatch
	}
	if err := b.Verify(ctx, b.backend, b.effective, b.Generation()); err != nil {
		return use, err
	}
	qualified := false
	for _, source := range b.discovery.sources {
		access, limits, err := source.binding.roots.AccessForRoot(id)
		if err != nil {
			continue
		}
		for key := range source.binding.operations {
			decl := source.binding.declarations.byKey[key]
			if !decl.RootUse.Discoverable || !source.Eligible(key) {
				continue
			}
			allowed := true
			for _, operand := range decl.Operands {
				candidate := Resource{Kind: Filesystem, Role: operand.Role, ID: string(id), Access: access}
				if !operandAllowed(operand, candidate) {
					allowed = false
					break
				}
			}
			if !allowed {
				continue
			}
			use.Read = use.Read || decl.RootUse.Read
			use.Write = use.Write || decl.RootUse.Write
			use.Fields |= decl.RootUse.Fields
			if qualified {
				use.ResultBytes = min(use.ResultBytes, limits.Result)
			} else {
				use.ResultBytes = limits.Result
				qualified = true
			}
			for _, operand := range decl.Operands {
				for _, id := range operand.Requirement.IDs() {
					if !slices.Contains(use.Capabilities, id) {
						use.Capabilities = append(use.Capabilities, id)
					}
				}
			}
		}
	}
	if !qualified {
		return EffectiveRootUse{}, ErrRootNotVisible
	}
	slices.Sort(use.Capabilities)
	return use, nil
}
