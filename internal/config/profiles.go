package config

import (
	"errors"
	"maps"
	"slices"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
	"github.com/thomasweidner/flashgate-mcp/internal/operation"
)

type ProfileID string

const (
	ProfileRead  ProfileID = "read"
	ProfileWrite ProfileID = "write"
)

type profileFields struct {
	profileOptions
	Definitions map[ProfileID]profileDefinitionFields
}

type profileOptions struct {
	Active             *ProfileID  `toml:"base_profile_id"`
	Include            []ProfileID `toml:"additional_profile_ids"`
	MaxRisk            string      `toml:"max_risk"`
	ExcludedTools      []string    `toml:"excluded_tools"`
	ExcludedOperations []string    `toml:"excluded_operations"`
}

type profileDefinitionFields struct {
	Grants []capability.ID `toml:"allowed_capabilities"`
}

// EffectiveProfile is the validated, immutable policy of one startup snapshot.
type EffectiveProfile struct {
	id      ProfileID
	catalog capability.Catalog
	policy  capability.Policy
}

func (p EffectiveProfile) ID() ProfileID               { return p.id }
func (p EffectiveProfile) Catalog() capability.Catalog { return p.catalog }
func (p EffectiveProfile) Policy() capability.Policy   { return p.policy }

// WithSelection returns a new effective snapshot with a trusted, compiled
// restriction. The original catalogue, grants and risk ceiling are retained.
func (p EffectiveProfile) WithSelection(selection operation.Selection) EffectiveProfile {
	p.policy = p.policy.WithSelection(selection)
	return p
}

// BindEffectiveProfile admits grants against the trusted definition snapshot.
// It is also usable by a future trusted runtime owner composing a profile
// without reading the direct STDIO configuration.
func BindEffectiveProfile(id ProfileID, catalog capability.Catalog, ceiling capability.Risk, ids ...capability.ID) (EffectiveProfile, error) {
	if !validConfigID(string(id)) {
		return EffectiveProfile{}, errors.New("invalid effective profile ID")
	}
	grants, err := catalog.NewSet(ids...)
	if err != nil {
		return EffectiveProfile{}, err
	}
	policy, err := capability.NewPolicy(grants, ceiling)
	if err != nil {
		return EffectiveProfile{}, err
	}
	return EffectiveProfile{id: id, catalog: catalog, policy: policy}, nil
}

func (p profileFields) resolve() (EffectiveProfile, error) {
	catalog, err := capability.NewCatalog(capability.BaseDefinitions()...)
	if err != nil {
		return EffectiveProfile{}, err
	}
	definitions := make(map[ProfileID]capability.Set, len(p.Definitions)+2)
	for _, id := range []ProfileID{ProfileRead, ProfileWrite} {
		rights := []capability.ID{capability.FilesRead}
		if id == ProfileWrite {
			rights = append(rights, capability.FilesWrite)
		}
		definitions[id], err = catalog.NewSet(rights...)
		if err != nil {
			return EffectiveProfile{}, err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Definitions)) {
		if !validConfigID(string(id)) || id == ProfileRead || id == ProfileWrite {
			return EffectiveProfile{}, errors.New("invalid or reserved profile ID")
		}
		grants := p.Definitions[id].Grants
		if grants == nil {
			return EffectiveProfile{}, errors.New("profile allowed_capabilities is required")
		}
		definitions[id], err = catalog.NewSet(grants...)
		if err != nil {
			return EffectiveProfile{}, err
		}
	}

	active := ProfileRead
	if p.Active != nil {
		active = *p.Active
	} else if len(p.Include) != 0 {
		return EffectiveProfile{}, errors.New("profile composition requires an explicit base")
	}
	grants, exists := definitions[active]
	if !exists {
		return EffectiveProfile{}, errors.New("unknown base profile")
	}
	selected := map[ProfileID]bool{active: true}
	for _, id := range p.Include {
		component, exists := definitions[id]
		if !exists || selected[id] {
			return EffectiveProfile{}, errors.New("unknown or duplicate profile component")
		}
		selected[id] = true
		grants, err = grants.Union(component)
		if err != nil {
			return EffectiveProfile{}, err
		}
	}
	var ceiling capability.Risk
	switch p.MaxRisk {
	case "read":
		ceiling = capability.RiskRead
	case "mutation":
		ceiling = capability.RiskMutation
	case "high":
		ceiling = capability.RiskHigh
	default:
		return EffectiveProfile{}, capability.ErrInvalidRisk
	}
	profile, err := BindEffectiveProfile(active, catalog, ceiling, grants.IDs()...)
	if err != nil {
		return EffectiveProfile{}, err
	}
	if len(p.ExcludedTools)+len(p.ExcludedOperations) == 0 {
		return profile, nil
	}
	selection, err := operation.Compile(operation.PublicTools(), p.ExcludedTools, p.ExcludedOperations)
	if err != nil {
		return EffectiveProfile{}, err
	}
	return profile.WithSelection(selection), nil
}
