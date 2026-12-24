// Package revision owns MCP wire revision policy and stateless request metadata.
package revision

import (
	"context"
	"encoding/json"
	"math"
	"runtime"
	"sort"

	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
	"github.com/thomasweidner/flashgate-mcp/internal/wiretrace"
)

const Stateless = "2026-07-28"

const CatalogTTLMilliseconds = 86_400_000

// StableCatalogResult is a trusted internal projection marker consumed only
// by the modern completion encoder. It is not a wire field.
type StableCatalogResult struct{ Result any }

const (
	protocolVersionKey    = "io.modelcontextprotocol/protocolVersion"
	clientCapabilitiesKey = "io.modelcontextprotocol/clientCapabilities"
	clientInfoKey         = "io.modelcontextprotocol/clientInfo"
	logLevelKey           = "io.modelcontextprotocol/logLevel"
)

// Policy is an internal, immutable set of enabled exact MCP revisions.
type Policy struct{ enabled map[string]bool }

// ProductionPolicy is the qualified direct STDIO policy.
func ProductionPolicy() Policy { return DirectSTDIOPolicy(runtime.GOOS, runtime.GOARCH) }

// DirectSTDIOPolicy admits the modern revision on the qualified native targets.
func DirectSTDIOPolicy(platform, architecture string) Policy {
	if (platform == "windows" || platform == "linux") && (architecture == "amd64" || architecture == "arm64") {
		return NewPolicy(protocol.ProtocolVersion, Stateless)
	}
	return NewPolicy(protocol.ProtocolVersion)
}

// NewPolicy permits explicit injection by production-code integration tests.
func NewPolicy(versions ...string) Policy {
	p := Policy{enabled: make(map[string]bool, len(versions))}
	for _, version := range versions {
		if version == protocol.ProtocolVersion || version == Stateless {
			p.enabled[version] = true
		}
	}
	return p
}

func (p Policy) Enabled(version string) bool { return p.enabled[version] }

func (p Policy) Supported() []string {
	versions := make([]string, 0, len(p.enabled))
	for version := range p.enabled {
		versions = append(versions, version)
	}
	sort.Strings(versions)
	return versions
}

// Request contains only adapter-owned data. Client claims never authorize tools.
type Request struct {
	version   string
	params    json.RawMessage
	stateless bool
	fields    map[string]json.RawMessage
}

func (r Request) Version() string         { return r.version }
func (r Request) Params() json.RawMessage { return r.params }
func (r Request) IsStateless() bool       { return r.stateless }
func (r Request) Valid() bool             { return r.stateless || r.version == protocol.ProtocolVersion }

// Inspect classifies each request independently. Only the typed method
// arguments go from the adapter into domain dispatch.
func Inspect(params json.RawMessage) (Request, *protocol.Error) {
	return InspectWithLimits(params, strictjson.Limits{})
}

// InspectWithLimits applies the same strict policy to the admitted frame and
// direct protocol callers, using the transport's bound when supplied.
func InspectWithLimits(params json.RawMessage, limits strictjson.Limits) (Request, *protocol.Error) {
	legacy := Request{version: protocol.ProtocolVersion, params: params}
	if len(params) == 0 {
		return legacy, nil
	}
	fields, err := strictjson.Object(params, limits)
	if err != nil {
		return Request{}, invalidMetadata()
	}
	legacy.fields = fields
	metaRaw, exists := fields["_meta"]
	if !exists {
		return legacy, nil
	}
	meta, rpcErr := protocol.MetaObject(metaRaw, limits)
	if rpcErr != nil {
		return Request{}, rpcErr
	}
	_, hasVersion := meta[protocolVersionKey]
	_, hasCapabilities := meta[clientCapabilitiesKey]
	_, hasInfo := meta[clientInfoKey]
	level, hasLevel := meta[logLevelKey]
	if !hasVersion && !hasCapabilities && !hasInfo && !hasLevel {
		return legacy, nil
	}
	version, validVersion := strictjson.String(meta[protocolVersionKey])
	if !hasVersion || !validVersion || !hasCapabilities {
		return Request{}, invalidMetadata()
	}
	if hasInfo {
		if !protocol.ValidImplementation(meta[clientInfoKey], limits) {
			return Request{}, invalidMetadata()
		}
	}
	if !protocol.ValidClientCapabilities(meta[clientCapabilitiesKey], limits, true) {
		return Request{}, invalidMetadata()
	}
	if hasLevel && !validLogLevel(level) {
		return Request{}, invalidMetadata()
	}
	return Request{version: version, params: params, stateless: true, fields: fields}, nil
}

func validLogLevel(raw json.RawMessage) bool {
	level, _ := strictjson.String(raw)
	switch level {
	case "debug", "info", "notice", "warning", "error", "critical", "alert", "emergency":
		return true
	default:
		return false
	}
}

// ValidateMethod checks shared method schemas before dispatch. Direct handler
// entry points enforce the same schemas independently.
func (r Request) ValidateMethod(method string, argumentLimit int64, limits strictjson.Limits) *protocol.Error {
	if r.stateless && (method == "server/discover" || method == "tools/list") {
		if rpcErr := protocol.ValidateInlineRequest(r.fields); rpcErr != nil {
			return rpcErr
		}
	}
	switch method {
	case "initialize":
		if !r.stateless {
			return protocol.ValidateInitialize(r.fields, limits)
		}
	case "tools/list":
		return protocol.ValidateListCursor(r.fields)
	case "tools/call":
		_, arguments, rpcErr := protocol.ParseToolCall(r.fields)
		if rpcErr != nil || argumentLimit > 0 && int64(len(arguments)) > argumentLimit {
			return protocol.InvalidParams()
		}
	}
	return nil
}

func invalidMetadata() *protocol.Error {
	return protocol.InvalidParams()
}

// Unsupported returns only safe revision identities in public error data.
func Unsupported(requested string, policy Policy) *protocol.Error {
	return UnsupportedContext(context.Background(), requested, policy)
}

// UnsupportedContext preserves required error data when it can be represented.
func UnsupportedContext(ctx context.Context, requested string, policy Policy) *protocol.Error {
	rpcErr := &protocol.Error{Code: protocol.ErrUnsupportedProtocolVersion, Message: "unsupported protocol version"}
	limit := resource.WireResultLimit(ctx, strictjson.DefaultMaxBytes)
	if int64(len(requested)) >= limit {
		rpcErr.Unrepresentable = true
		return rpcErr
	}
	data, err := wiretrace.MarshalBounded(context.Background(), struct {
		Requested string   `json:"requested"`
		Supported []string `json:"supported"`
	}{requested, policy.Supported()}, limit)
	rpcErr.Data = data
	rpcErr.Unrepresentable = err != nil
	return rpcErr
}

// Complete encodes a synchronous result for the stateless revision. Domain
// values remain unchanged; only the wire result receives revision fields.
func Complete(value any, method, serverName, serverVersion string) (any, *protocol.Error) {
	return CompleteContext(context.Background(), value, method, serverName, serverVersion)
}

// CompletionOverhead is the exact size added to a nonempty MCP result object.
// Routers compute it once for their immutable identity, using the actual
// completion encoder with an empty object instead of a second metadata schema.
func CompletionOverhead(method, serverName, serverVersion string) int64 {
	completed, rpcErr := CompleteContext(context.Background(), struct{}{}, method, serverName, serverVersion)
	if rpcErr != nil {
		return math.MaxInt64
	}
	encoded, err := json.Marshal(completed)
	if err != nil || len(encoded) < 2 {
		return math.MaxInt64
	}
	// Empty-object braces disappear; one comma joins these fields to the
	// existing content fields. Current tools never own these reserved keys.
	return int64(len(encoded) - 1)
}

// CompleteContext allows tests to observe result-wide serialization passes.
func CompleteContext(ctx context.Context, value any, method, serverName, serverVersion string) (any, *protocol.Error) {
	stable, qualified := value.(StableCatalogResult)
	if qualified {
		value = stable.Result
	}
	limit := resource.WireResultLimit(ctx, strictjson.DefaultMaxBytes)
	encoded, err := wiretrace.MarshalBounded(ctx, value, limit)
	if err != nil {
		return nil, &protocol.Error{Code: protocol.ErrInternalError, Message: "internal error"}
	}
	// Each structural token in a bounded encoded result consumes at least
	// one byte. Keep strict validation without applying the ingress token cap
	// to results that have already passed the output byte budget.
	result, err := wiretrace.ProjectObject(ctx, encoded, strictjson.Limits{
		Bytes:  limit,
		Tokens: len(encoded),
	})
	if err != nil {
		return nil, &protocol.Error{Code: protocol.ErrInternalError, Message: "internal error"}
	}
	result["resultType"] = json.RawMessage(`"complete"`)
	serverInfo, _ := wiretrace.Marshal(ctx, map[string]string{"name": serverName, "version": serverVersion})
	meta, _ := wiretrace.Marshal(ctx, map[string]json.RawMessage{"io.modelcontextprotocol/serverInfo": serverInfo})
	result["_meta"] = meta
	if Cacheable(method) {
		result["ttlMs"] = json.RawMessage(`0`)
		if qualified && (method == "tools/list" || method == "server/discover") {
			result["ttlMs"], _ = json.Marshal(CatalogTTLMilliseconds)
		}
		result["cacheScope"] = json.RawMessage(`"private"`)
	}
	return result, nil
}

// Cacheable centralizes revision-specific list/read hint placement. Routing
// still controls which methods exist; this function does not register any.
func Cacheable(method string) bool {
	switch method {
	case "server/discover", "tools/list", "prompts/list", "resources/list", "resources/templates/list", "resources/read":
		return true
	default:
		return false
	}
}
