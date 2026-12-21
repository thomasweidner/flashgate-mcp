package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

var metadataName = regexp.MustCompile(`^(?:[A-Za-z](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z](?:[A-Za-z0-9-]*[A-Za-z0-9])?)*/)?(?:[A-Za-z0-9](?:[A-Za-z0-9_.-]*[A-Za-z0-9])?)?$`)

// ParseRequest validates the transport-independent JSON-RPC request envelope.
// On an invalid envelope the returned Request only carries a recoverable ID.
func ParseRequest(data []byte, limits strictjson.Limits) (Request, *Error) {
	fields, err := strictjson.Object(data, limits)
	if errors.Is(err, strictjson.ErrObject) {
		err = strictjson.Validate(data, limits)
	}
	if errors.Is(err, strictjson.ErrLimit) {
		return Request{}, invalidRequest()
	}
	if err != nil {
		return Request{}, &Error{Code: ErrParseError, Message: "parse error"}
	}
	id, hasID := fields["id"]
	if hasID && !IsStringOrInteger(id) {
		return Request{}, invalidRequest()
	}
	version, _ := strictjson.String(fields["jsonrpc"])
	method, _ := strictjson.String(fields["method"])
	_, hasResult := fields["result"]
	_, hasError := fields["error"]
	if version != JSONRPCVersion || strings.TrimSpace(method) == "" || hasResult || hasError {
		return Request{ID: id}, invalidRequest()
	}
	return Request{JSONRPC: version, ID: id, Method: method, Params: fields["params"]}, nil
}

func invalidRequest() *Error {
	return &Error{Code: ErrInvalidRequest, Message: "invalid request"}
}

// InvalidParams returns the safe JSON-RPC method parameter error.
func InvalidParams() *Error {
	return &Error{Code: ErrInvalidParams, Message: "invalid params"}
}

// IsStringOrInteger classifies a value from a strictly validated JSON object.
// The original bytes remain available to correlate a response exactly.
func IsStringOrInteger(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	switch raw[0] {
	case '"':
		return true
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return strictjson.IntegralNumber(string(raw))
	default:
		return false
	}
}

// ParamsObject validates MCP parameters and the common metadata shape. The
// caller selects the method's required fields and revision-specific rules.
func ParamsObject(raw json.RawMessage, limits strictjson.Limits) (map[string]json.RawMessage, *Error) {
	if len(raw) == 0 {
		return nil, nil
	}
	fields, err := strictjson.Object(raw, limits)
	if err != nil {
		return nil, InvalidParams()
	}
	if meta, ok := fields["_meta"]; ok {
		if _, rpcErr := MetaObject(meta, limits); rpcErr != nil {
			return nil, rpcErr
		}
	}
	return fields, nil
}

// MetaObject validates the reserved common progress token where present.
func MetaObject(raw json.RawMessage, limits strictjson.Limits) (map[string]json.RawMessage, *Error) {
	fields, err := strictjson.Object(raw, limits)
	if err != nil {
		return nil, InvalidParams()
	}
	for name := range fields {
		if !metadataName.MatchString(name) {
			return nil, InvalidParams()
		}
	}
	if token, ok := fields["progressToken"]; ok && !IsStringOrInteger(token) {
		return nil, InvalidParams()
	}
	return fields, nil
}

// IsObject reports the shape of an already strictly validated member.
func IsObject(raw json.RawMessage) bool {
	return len(raw) != 0 && raw[0] == '{'
}

// IsNull reports whether raw is a JSON null literal.
func IsNull(raw json.RawMessage) bool {
	return bytes.Equal(raw, []byte("null"))
}

// ValidateInlineRequest rejects execution state unsupported by an inline route.
func ValidateInlineRequest(fields map[string]json.RawMessage) *Error {
	// Legacy task augmentation and stateless multi-round-trip continuations
	// both require features this adapter does not implement. Reject the
	// reserved parameters on presence, even when null or from another revision.
	for _, key := range [...]string{"task", "requestState", "inputResponses"} {
		if _, present := fields[key]; present {
			return InvalidParams()
		}
	}
	return nil
}

// ParseToolCall binds the exact required name and optional argument object.
func ParseToolCall(fields map[string]json.RawMessage) (string, json.RawMessage, *Error) {
	if err := ValidateInlineRequest(fields); err != nil {
		return "", nil, err
	}
	name, ok := strictjson.String(fields["name"])
	if !ok || strings.TrimSpace(name) == "" {
		return "", nil, InvalidParams()
	}
	arguments, present := fields["arguments"]
	if !present {
		arguments = json.RawMessage("{}")
	} else if !IsObject(arguments) {
		return "", nil, InvalidParams()
	}
	return name, arguments, nil
}

// ValidateListCursor checks the common optional pagination token shape.
func ValidateListCursor(fields map[string]json.RawMessage) *Error {
	if raw, present := fields["cursor"]; present {
		if _, ok := strictjson.String(raw); !ok {
			return InvalidParams()
		}
	}
	return nil
}
