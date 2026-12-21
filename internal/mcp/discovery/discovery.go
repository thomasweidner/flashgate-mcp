// Package discovery builds stateless MCP discovery from enabled adapter state.
package discovery

import "github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"

// DiscoverResult is the 2026-07-28 discovery DTO. Extensions, when enabled by
// a later decision, belong under capabilities rather than at result top level.
type DiscoverResult struct {
	SupportedVersions []string     `json:"supportedVersions"`
	Capabilities      Capabilities `json:"capabilities"`
	Instructions      string       `json:"instructions,omitempty"`
}

// Capabilities contains only server features actually exposed on this path.
type Capabilities struct {
	Tools      struct{}       `json:"tools"`
	Extensions map[string]any `json:"extensions,omitempty"`
}

// Result describes the revisions supported by the endpoint. Legacy requests
// still use their own handshake and cannot select it with modern metadata.
func Result(policy revision.Policy) DiscoverResult {
	return DiscoverResult{SupportedVersions: policy.Supported(), Capabilities: Capabilities{}}
}
