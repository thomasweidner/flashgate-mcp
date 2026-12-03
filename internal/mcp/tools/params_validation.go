package tools

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

func decodeStrictArguments(ctx context.Context, raw json.RawMessage, fields map[string]any) *toolExecutionError {
	values, err := strictjson.Object(raw, strictjson.LimitsFor(ctx))
	if err != nil {
		return invalidArgumentsError()
	}
	for name, value := range values {
		target := fields[name]
		if target == nil || protocol.IsNull(value) || jsonv2.Unmarshal(value, target, jsonv2.RejectUnknownMembers(true)) != nil {
			return invalidArgumentsError()
		}
	}
	return nil
}

func isNonBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}

func invalidParamsError() *protocol.Error {
	return protocol.InvalidParams()
}
