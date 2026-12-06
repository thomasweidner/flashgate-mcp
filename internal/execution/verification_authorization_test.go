package execution

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/capability"
)

type verificationItem struct {
	operands []Resource
	want     []verificationValue
}

type verificationValue struct {
	present bool
	content string
}

type verificationCommand struct {
	key  OperationKey
	slot int
	item verificationItem
}

type verificationResult struct {
	Outcome string
	Items   []string
}

func (r verificationResult) verified() bool {
	return r.Outcome == "verified"
}

type verificationBackend struct {
	evidence map[string]string
	reads    []string
	items    []int
	gates    int
}

func (b *verificationBackend) Execute(_ context.Context, invocation Invocation[verificationCommand]) (Completion[string], error) {
	command := invocation.Command()
	binding := invocation.Binding()
	if len(binding.Resources()) == 0 {
		b.gates++
		return Complete(binding, ""), nil
	}
	b.items = append(b.items, command.slot)
	matches := true
	for i, operand := range binding.Resources() {
		b.reads = append(b.reads, operand.Relative)
		content, present := b.evidence[operand.Relative]
		matches = (verificationValue{present: present, content: content} == command.item.want[i]) && matches
	}
	outcome := "mismatch"
	if matches {
		outcome = "match"
	}
	return Complete(binding, outcome), nil
}

// The fixture models independent items, with a whole-call admission check
// before the first item and one dispatcher invocation per authorization unit.
func runVerificationFixture(ctx context.Context, d *Dispatcher[verificationCommand, string], request Request,
	admit, single, pair OperationKey, items []verificationItem) (verificationResult, error) {
	if _, err := d.Dispatch(ctx, request, verificationCommand{key: admit}, nil); err != nil {
		return verificationResult{}, err
	}
	result := verificationResult{Items: make([]string, len(items))}
	var known, mismatches int
	for slot, item := range items {
		key := single
		if len(item.operands) == 2 {
			key = pair
		}
		outcome, err := d.Dispatch(ctx, request, verificationCommand{key: key, slot: slot, item: item}, nil)
		if errors.Is(err, ErrDenied) {
			result.Items[slot] = "access_denied"
			continue
		}
		if err != nil {
			return verificationResult{}, err
		}
		result.Items[slot] = outcome
		known++
		if outcome == "mismatch" {
			mismatches++
		}
	}
	switch {
	case known == 0:
		result.Outcome = "unverified"
	case known < len(items):
		result.Outcome = "partially_verified"
	case mismatches > 0:
		result.Outcome = "mismatch"
	default:
		result.Outcome = "verified"
	}
	return result, nil
}

func TestVerificationAuthorizationUnits(t *testing.T) {
	_, session, _ := sessionFixture(t, nil)
	profile := profileFixture(t, "")
	catalog := profile.Catalog()
	granted := profile.Policy().Grants()
	noRead, err := catalog.NewSet()
	if err != nil {
		t.Fatal(err)
	}
	admit := OperationKey{Name: "fixture.verify", Variant: DefaultVariant}
	single := OperationKey{Name: "fixture.verify-item", Variant: DefaultVariant}
	pair := OperationKey{Name: "fixture.verify-item", Variant: "pair"}
	operation, err := catalog.NewOperation(capability.RiskRead, capability.FilesRead)
	if err != nil {
		t.Fatal(err)
	}
	right := operation.Requirement()
	operand := func(role OperandRole, name string, access capability.Set) Resource {
		return Resource{Kind: Filesystem, Role: role, ID: "fixture-root", Relative: name, Access: access}
	}
	item := func(name string, want verificationValue, access capability.Set) verificationItem {
		return verificationItem{[]Resource{operand(Single, name, access)}, []verificationValue{want}}
	}
	absent := verificationValue{}
	presentEmpty := verificationValue{present: true}
	presentA := verificationValue{present: true, content: "a"}
	private := verificationValue{present: true, content: "synthetic-private-value"}
	match := item("match", presentA, granted)
	mismatch := item("mismatch", presentA, granted)
	denied := item("private", presentA, noRead)
	deniedAbsence := item("private", absent, noRead)
	allowedAbsence := item("absent", absent, granted)
	emptyInsteadOfAbsent := item("empty", absent, granted)
	nonemptyInsteadOfAbsent := item("match", absent, granted)
	allowedEmpty := item("empty", presentEmpty, granted)
	deniedPair := verificationItem{
		[]Resource{operand(Source, "match", granted), operand(Target, "private", noRead)},
		[]verificationValue{presentA, presentA},
	}
	allowedPair := verificationItem{
		[]Resource{operand(Source, "match", granted), operand(Target, "second", granted)},
		[]verificationValue{presentA, presentA},
	}
	for _, tc := range []struct {
		name        string
		input       []verificationItem
		private     verificationValue
		want        verificationResult
		reads       []string
		slots       []int
		missingGate bool
	}{
		{"mixed denied present", []verificationItem{match, mismatch, denied}, private,
			verificationResult{"partially_verified", []string{"match", "mismatch", "access_denied"}}, []string{"match", "mismatch"}, []int{0, 1}, false},
		{"mixed denied present empty", []verificationItem{match, mismatch, denied}, presentEmpty,
			verificationResult{"partially_verified", []string{"match", "mismatch", "access_denied"}}, []string{"match", "mismatch"}, []int{0, 1}, false},
		{"mixed denied absent", []verificationItem{match, mismatch, denied}, absent,
			verificationResult{"partially_verified", []string{"match", "mismatch", "access_denied"}}, []string{"match", "mismatch"}, []int{0, 1}, false},
		{"mixed denied expected absence with absent object", []verificationItem{match, mismatch, deniedAbsence}, absent,
			verificationResult{"partially_verified", []string{"match", "mismatch", "access_denied"}}, []string{"match", "mismatch"}, []int{0, 1}, false},
		{"mixed denied expected absence with empty object", []verificationItem{match, mismatch, deniedAbsence}, presentEmpty,
			verificationResult{"partially_verified", []string{"match", "mismatch", "access_denied"}}, []string{"match", "mismatch"}, []int{0, 1}, false},
		{"mixed denied expected absence with nonempty object", []verificationItem{match, mismatch, deniedAbsence}, private,
			verificationResult{"partially_verified", []string{"match", "mismatch", "access_denied"}}, []string{"match", "mismatch"}, []int{0, 1}, false},
		{"denied pair releases neither operand", []verificationItem{deniedPair, match}, presentA,
			verificationResult{"partially_verified", []string{"access_denied", "match"}}, []string{"match"}, []int{1}, false},
		{"authorized absence, empty value and pair", []verificationItem{allowedAbsence, allowedEmpty, allowedPair}, absent,
			verificationResult{"verified", []string{"match", "match", "match"}}, []string{"absent", "empty", "match", "second"}, []int{0, 1, 2}, false},
		{"empty and nonempty values refute absence", []verificationItem{emptyInsteadOfAbsent, nonemptyInsteadOfAbsent}, absent,
			verificationResult{"mismatch", []string{"mismatch", "mismatch"}}, []string{"empty", "match"}, []int{0, 1}, false},
		{"authorized mismatch", []verificationItem{mismatch}, absent,
			verificationResult{"mismatch", []string{"mismatch"}}, []string{"mismatch"}, []int{0}, false},
		{"no items authorized", []verificationItem{denied}, presentA,
			verificationResult{"unverified", []string{"access_denied"}}, nil, nil, false},
		{"whole request requires action grant", []verificationItem{match, mismatch}, absent,
			verificationResult{}, nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy, request := fixturePolicy(t, session, profile)
			gate := operation
			if tc.missingGate {
				gate, err = catalog.NewOperation(capability.RiskRead, capability.SystemRead)
				if err != nil {
					t.Fatal(err)
				}
			}
			routes := Routes[verificationCommand]{
				Declarations: []Declaration{
					{Key: admit, Operation: gate},
					{Key: single, Operation: operation, Operands: []OperandRequirement{{Kind: Filesystem, Role: Single, Requirement: right}}},
					{Key: pair, Operation: operation, Operands: []OperandRequirement{
						{Kind: Filesystem, Role: Source, Requirement: right},
						{Kind: Filesystem, Role: Target, Requirement: right},
					}},
				},
				Key:     func(c verificationCommand) OperationKey { return c.key },
				Resolve: func(_ context.Context, c verificationCommand) ([]Resource, error) { return c.item.operands, nil },
			}
			backend := &verificationBackend{evidence: map[string]string{"match": "a", "mismatch": "b", "second": "a", "empty": ""}}
			if tc.private.present {
				backend.evidence["private"] = tc.private.content
			}
			d, err := NewDispatcher(policy, CurrentProcess, routes, Registration[verificationCommand, string]{
				ID: CurrentProcess, Identity: Identity{Account: "fixture", Binding: "verification"},
				Backend: backend, Operations: routes.OperationKeys(),
			})
			if err != nil {
				t.Fatal(err)
			}
			result, err := runVerificationFixture(t.Context(), d, request, admit, single, pair, tc.input)
			var wantError error
			wantGates := 1
			if tc.missingGate {
				wantError, wantGates = ErrDenied, 0
			}
			if !errors.Is(err, wantError) || !reflect.DeepEqual(result, tc.want) || result.verified() != (tc.want.Outcome == "verified") {
				t.Fatalf("verification = %+v, %v; want %+v, %v", result, err, tc.want, wantError)
			}
			if backend.gates != wantGates || !slices.Equal(backend.items, tc.slots) || !slices.Equal(backend.reads, tc.reads) {
				t.Fatalf("observed %d gates, items %v and reads %v; want %d, %v and %v",
					backend.gates, backend.items, backend.reads, wantGates, tc.slots, tc.reads)
			}
		})
	}
}

func TestAuthorizationOfOptionalResultField(t *testing.T) {
	publicKey := OperationKey{Name: "fixture.metadata", Variant: "public"}
	protectedKey := OperationKey{Name: "fixture.metadata", Variant: "protected"}
	const protectedValue = "fixture-private-value"
	for _, tc := range []struct {
		name, profile string
		protected     bool
	}{
		{"public field still released", "", false},
		{"both fields released", "base_profile_id='fixture'\n[profiles.fixture]\nallowed_capabilities=['files.read','system.read']\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, session, _ := sessionFixture(t, nil)
			profile := profileFixture(t, tc.profile)
			policy, request := fixturePolicy(t, session, profile)
			public := fixtureDeclaration(t, profile, capability.RiskRead, capability.FilesRead)
			public.Key = publicKey
			protected := fixtureDeclaration(t, profile, capability.RiskRead, capability.SystemRead)
			protected.Key = protectedKey
			routes := Routes[probe]{
				Declarations: []Declaration{public, protected},
				Key:          func(c probe) OperationKey { return OperationKey{Name: publicKey.Name, Variant: VariantID(c.selection)} },
				Resolve:      func(context.Context, probe) ([]Resource, error) { return nil, nil },
			}
			var acquisitions []OperationKey
			d, err := NewDispatcher(policy, CurrentProcess, routes, Registration[probe, string]{
				ID: CurrentProcess, Identity: Identity{Account: "fixture", Binding: "fields"}, Operations: routes.OperationKeys(),
				Backend: probeBackend(func(_ context.Context, call Invocation[probe]) (Completion[string], error) {
					binding := call.Binding()
					acquisitions = append(acquisitions, binding.Key())
					if binding.Key() == protectedKey {
						return Complete(binding, protectedValue), nil
					}
					return Complete(binding, "fixture-public-name"), nil
				}),
			})
			if err != nil {
				t.Fatal(err)
			}
			name, err := d.Dispatch(t.Context(), request, probe{selection: string(publicKey.Variant)}, nil)
			if err != nil || name != "fixture-public-name" {
				t.Fatalf("allowed public field returned %q, %v", name, err)
			}
			result := map[string]any{"name": name}
			private, err := d.Dispatch(t.Context(), request, probe{selection: string(protectedKey.Variant)}, nil)
			if err == nil {
				result["private_value"] = private
				result["private_length"] = len(private)
			} else if !errors.Is(err, ErrDenied) || private != "" {
				t.Fatalf("unexpected protected field outcome %q, %v", private, err)
			}
			want := map[string]any{"name": "fixture-public-name"}
			wantAcquisitions := []OperationKey{publicKey}
			if tc.protected {
				want["private_value"], want["private_length"] = protectedValue, len(protectedValue)
				wantAcquisitions = append(wantAcquisitions, protectedKey)
			}
			if !reflect.DeepEqual(result, want) || !slices.Equal(acquisitions, wantAcquisitions) {
				t.Fatalf("field release %v and acquisitions %v, want %v and %v", result, acquisitions, want, wantAcquisitions)
			}
		})
	}
}
