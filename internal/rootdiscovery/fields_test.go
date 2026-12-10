package rootdiscovery

import (
	"errors"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
)

func TestRootInfoRejectsMoreFieldGroupsThanItCanDisclose(t *testing.T) {
	t.Parallel()
	available := Groups()
	if !slices.Equal(available, []Group{Limits, FileTypePolicy, LinkPolicyGroup}) || !ValidGroups(available) {
		t.Fatalf("complete field selection was refused: %v", available)
	}
	oversized := append(available, Limits)
	if ValidGroups(oversized) {
		t.Fatalf("oversized field selection was accepted: %v", oversized)
	}
	// An invalid field selection must fail before any dispatcher or root lookup.
	application := &Application{}
	query := InfoQuery{RootID: "work", Fields: oversized}
	if _, err := application.Info(t.Context(), execution.Request{}, query); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("root info with an oversized field selection = %v", err)
	}
}
