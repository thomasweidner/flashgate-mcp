package revision

import (
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

func TestStatelessCompletionWithholdsUnrepresentableResults(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		value any
	}{
		{"non-object result", []string{"private fixture payload"}},
		{"unencodable result", make(chan int)},
		{"over-limit object", map[string]string{"value": strings.Repeat("x", 64)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := resource.WithWireResultLimit(t.Context(), 48)
			result, err := CompleteContext(ctx, test.value, "tools/call", "fixture", "1")
			if result != nil || err == nil || err.Code != protocol.ErrInternalError ||
				err.Message != "internal error" || len(err.Data) != 0 {
				t.Fatalf("stateless completion released invalid result data: %v, %#v", result, err)
			}
		})
	}
}

func TestStatelessUnsupportedRevisionWithholdsOverBudgetData(t *testing.T) {
	t.Parallel()
	const requested = "unknown-revision"
	policy := NewPolicy(protocol.ProtocolVersion, Stateless)
	for _, limit := range []int{len(requested), len(requested) + 1} {
		ctx := resource.WithWireResultLimit(t.Context(), int64(limit))
		err := UnsupportedContext(ctx, requested, policy)
		if err.Code != protocol.ErrUnsupportedProtocolVersion || !err.Unrepresentable || len(err.Data) != 0 {
			t.Fatalf("unsupported revision at %d bytes: %#v", limit, err)
		}
	}
}
