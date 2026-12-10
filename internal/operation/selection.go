// Package operation defines stable operation identities and the public
// declarations used to compile policy restrictions.
package operation

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type ID string
type VariantID string

const DefaultVariant VariantID = "default"

type Key struct {
	Name    ID
	Variant VariantID
}

// Variant keeps its internal identity separate from the special operation
// kinds it exposes. A combined variant can belong to more than one kind.
type Variant struct {
	ID    VariantID
	Kinds []string
}

type Tool struct {
	Name      string
	Operation ID
	Variants  []Variant
}

// Selection is an immutable deny-only projection of trusted declarations.
// The zero value leaves every admission decision to the remaining policy.
type Selection struct {
	excluded map[Key]struct{}
	identity [sha256.Size]byte
}

func (s Selection) Excludes(key Key) bool {
	_, excluded := s.excluded[key]
	return excluded
}

func (s Selection) Identity() [sha256.Size]byte { return s.identity }
func (s Selection) Empty() bool                 { return len(s.excluded) == 0 }

// Compile resolves both user lists once. It never uses catalog hints or
// information supplied by the caller of an operation.
func Compile(tools []Tool, excludedTools, excludedOperations []string) (Selection, error) {
	if len(excludedTools)+len(excludedOperations) == 0 {
		return Selection{}, nil
	}

	byTool := make(map[string][]Key, len(tools))
	bySelector := make(map[string][]Key)
	for _, tool := range tools {
		if !selectorName(tool.Name) || tool.Operation == "" || len(tool.Variants) == 0 || byTool[tool.Name] != nil {
			return Selection{}, errors.New("invalid or duplicate trusted tool declaration")
		}
		variants := make(map[VariantID]bool, len(tool.Variants))
		for _, variant := range tool.Variants {
			if !selectorName(string(variant.ID)) || variants[variant.ID] ||
				(variant.ID == DefaultVariant && len(variant.Kinds) != 0) {
				return Selection{}, errors.New("invalid or duplicate trusted operation variant")
			}
			variants[variant.ID] = true
			key := Key{tool.Operation, variant.ID}
			byTool[tool.Name] = append(byTool[tool.Name], key)
			for _, kind := range variant.Kinds {
				if !selectorName(kind) || kind == string(DefaultVariant) {
					return Selection{}, errors.New("invalid trusted operation kind")
				}
				bySelector[kind] = append(bySelector[kind], key)
				specific := tool.Name + ":" + kind
				bySelector[specific] = append(bySelector[specific], key)
			}
		}
	}

	excluded := make(map[Key]struct{})
	if err := exclude(excluded, byTool, excludedTools, "excluded_tools"); err != nil {
		return Selection{}, err
	}
	if err := exclude(excluded, bySelector, excludedOperations, "excluded_operations"); err != nil {
		return Selection{}, err
	}
	keys := slices.SortedFunc(maps.Keys(excluded), func(a, b Key) int {
		if order := cmp.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return cmp.Compare(a.Variant, b.Variant)
	})
	var identity strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&identity, "%q/%q\n", key.Name, key.Variant)
	}
	return Selection{excluded: excluded, identity: sha256.Sum256([]byte(identity.String()))}, nil
}

func exclude(dst map[Key]struct{}, known map[string][]Key, selected []string, field string) error {
	seen := make(map[string]bool, len(selected))
	for _, selector := range selected {
		keys, exists := known[selector]
		if !exists {
			return fmt.Errorf("%s contains an unknown or invalid selector", field)
		}
		if seen[selector] {
			return fmt.Errorf("%s contains a duplicate selector", field)
		}
		seen[selector] = true
		for _, key := range keys {
			dst[key] = struct{}{}
		}
	}
	return nil
}

func selectorName(name string) bool {
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	for _, char := range name {
		if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '_' || char == '-') {
			return false
		}
	}
	return true
}
