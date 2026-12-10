package operation

import (
	"strings"
	"testing"
)

func TestSelectionUsesDeclaredKindsAcrossToolsAndCombinedVariants(t *testing.T) {
	const search ID = "future.search"
	const combined VariantID = "deep_replace"
	tools := append(PublicTools(), Tool{
		Name: "search_replace", Operation: search, Variants: []Variant{
			{ID: DefaultVariant},
			{ID: combined, Kinds: []string{"overwrite", "deep"}},
		},
	})
	for _, row := range []struct {
		selectors []string
		move      bool
	}{
		{[]string{"overwrite"}, true},
		{[]string{"deep"}, false},
		{[]string{"search_replace:overwrite"}, false},
	} {
		selection, err := Compile(tools, []string{"delete_path"}, row.selectors)
		if err != nil {
			t.Fatal(err)
		}
		if !selection.Excludes(Key{search, combined}) ||
			selection.Excludes(Key{search, DefaultVariant}) ||
			selection.Excludes(Key{MovePath, OverwriteVariant}) != row.move ||
			!selection.Excludes(Key{DeletePath, DefaultVariant}) ||
			!selection.Excludes(Key{DeletePath, RecursiveVariant}) {
			t.Fatalf("incorrect union for %v", row.selectors)
		}
	}
}

func TestSelectionIdentityBindsOnlyTheEffectiveSet(t *testing.T) {
	tools := PublicTools()
	empty, err := Compile(tools, nil, nil)
	if err != nil || !empty.Empty() || empty.Identity() != (Selection{}).Identity() ||
		empty.Excludes(Key{WriteFile, OverwriteVariant}) {
		t.Fatalf("empty configuration did not produce the default selection: %v", err)
	}
	first, err := Compile(tools, []string{"list_roots"}, []string{"overwrite"})
	if err != nil {
		t.Fatal(err)
	}
	redundant, err := Compile(tools, []string{"list_roots"}, []string{"move_path:overwrite", "overwrite"})
	if err != nil {
		t.Fatal(err)
	}
	specific, err := Compile(tools, []string{"list_roots"}, []string{"move_path:overwrite"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Identity() != redundant.Identity() || first.Identity() == specific.Identity() ||
		first.Identity() == (Selection{}).Identity() {
		t.Fatal("selection identity does not distinguish effective authority")
	}
}

func TestSelectionRejectsInvalidTrustedDeclarations(t *testing.T) {
	valid := Tool{Name: "inspect_path", Operation: "fixture.inspect", Variants: []Variant{{ID: DefaultVariant}}}
	special := Variant{ID: "replace", Kinds: []string{"overwrite"}}
	for _, tc := range []struct {
		name, reason string
		change       func(*Tool) []Tool
	}{
		{"invalid tool name", "tool declaration", func(tool *Tool) []Tool {
			tool.Name = "Inspect_Path"
			return []Tool{*tool}
		}},
		{"duplicate tool", "tool declaration", func(tool *Tool) []Tool {
			return []Tool{*tool, *tool}
		}},
		{"duplicate variant", "operation variant", func(tool *Tool) []Tool {
			tool.Variants = append(tool.Variants, special, special)
			return []Tool{*tool}
		}},
		{"kind on ordinary variant", "operation variant", func(tool *Tool) []Tool {
			tool.Variants = []Variant{{ID: DefaultVariant, Kinds: []string{"overwrite"}}}
			return []Tool{*tool}
		}},
		{"reserved operation kind", "operation kind", func(tool *Tool) []Tool {
			tool.Variants = append(tool.Variants, Variant{ID: "replace", Kinds: []string{"default"}})
			return []Tool{*tool}
		}},
		{"invalid operation kind", "operation kind", func(tool *Tool) []Tool {
			tool.Variants = append(tool.Variants, Variant{ID: "replace", Kinds: []string{"over:write"}})
			return []Tool{*tool}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := valid
			selection, err := Compile(tc.change(&tool), []string{valid.Name}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.reason) || !selection.Empty() {
				t.Fatalf("expected fail-closed declaration validation for %s: %v", tc.name, err)
			}
		})
	}
}
