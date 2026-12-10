package protocol

import (
	"encoding/json"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

func TestRequestRejectionPreservesSafeCorrelation(t *testing.T) {
	t.Parallel()

	const envelope = `{"jsonrpc":"2.0","id":"fixture","method":"ping"}`
	limits := strictjson.Limits{Bytes: int64(len(envelope))}
	request, err := ParseRequest([]byte(envelope), limits)
	if err != nil || string(request.ID) != `"fixture"` || request.Method != "ping" {
		t.Fatalf("exact-limit request = %+v, error = %+v", request, err)
	}
	limits.Bytes--
	request, err = ParseRequest([]byte(envelope), limits)
	if err == nil || err.Code != ErrInvalidRequest || err.Message != "invalid request" ||
		len(err.Data) != 0 || len(request.ID) != 0 || request.Method != "" {
		t.Fatalf("over-limit request = %+v, error = %+v", request, err)
	}
	if IsStringOrInteger(nil) {
		t.Fatal("absent ID classified as a value")
	}
}

func TestParamsObjectRejectsInvalidProgressMetadata(t *testing.T) {
	t.Parallel()

	limits := strictjson.LimitsFor(t.Context())
	params, err := ParamsObject(json.RawMessage(`{"_meta":{"progressToken":8},"name":"fixture"}`), limits)
	if err != nil || string(params["name"]) != `"fixture"` {
		t.Fatalf("valid progress parameters = %v, error = %+v", params, err)
	}
	params, err = ParamsObject(json.RawMessage(`{"_meta":{"progressToken":false},"name":"fixture"}`), limits)
	if params != nil || err == nil || err.Code != ErrInvalidParams || err.Message != "invalid params" || len(err.Data) != 0 {
		t.Fatalf("invalid progress parameters = %v, error = %+v", params, err)
	}
}

func TestToolCallArgumentsPreserveOmissionAndRefuseUnsupportedParameters(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, params, arguments string
	}{
		{"omitted arguments", `{"name":"fixture"}`, "{}"},
		{"explicit arguments", `{"name":"fixture","arguments":{"path": "notes.txt"}}`, `{"path": "notes.txt"}`},
		{"null arguments", `{"name":"fixture","arguments":null}`, ""},
		{"array arguments", `{"name":"fixture","arguments":[]}`, ""},
		{"missing tool name", `{"arguments":{}}`, ""},
		{"blank tool name", `{"name":" ","arguments":{}}`, ""},
		{"task augmentation", `{"name":"fixture","task":null}`, ""},
		{"continuation state", `{"name":"fixture","requestState":null}`, ""},
		{"continuation inputs", `{"name":"fixture","inputResponses":null}`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			fields, err := ParamsObject(json.RawMessage(test.params), strictjson.LimitsFor(t.Context()))
			if err != nil {
				t.Fatal(err)
			}
			name, arguments, err := ParseToolCall(fields)
			if test.arguments == "" {
				if name != "" || arguments != nil || err == nil || err.Code != ErrInvalidParams ||
					err.Message != "invalid params" || len(err.Data) != 0 {
					t.Fatalf("refused call = %q, %q, %+v", name, arguments, err)
				}
				return
			}
			if err != nil || name != "fixture" || string(arguments) != test.arguments {
				t.Fatalf("accepted call = %q, %q, %+v", name, arguments, err)
			}
		})
	}
}

func TestValidateInitializeRequiredFields(t *testing.T) {
	t.Parallel()

	const valid = `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}`
	limits := strictjson.LimitsFor(t.Context())
	fields, err := strictjson.Object([]byte(valid), limits)
	if err != nil {
		t.Fatal(err)
	}
	if problem := ValidateInitialize(fields, limits); problem != nil {
		t.Fatalf("valid initialization parameters were rejected: %+v", problem)
	}
	tests := []struct {
		field string
		value json.RawMessage
	}{
		{field: "protocolVersion", value: json.RawMessage(`""`)},
		{field: "protocolVersion", value: json.RawMessage(`1`)},
		{field: "capabilities", value: json.RawMessage(`[]`)},
		{field: "clientInfo", value: json.RawMessage(`{"name":"fixture"}`)},
	}
	for _, tt := range tests {
		t.Run(tt.field+"="+string(tt.value), func(t *testing.T) {
			original := fields[tt.field]
			fields[tt.field] = tt.value
			defer func() { fields[tt.field] = original }()

			if problem := ValidateInitialize(fields, limits); problem == nil || problem.Code != ErrInvalidParams || len(problem.Data) != 0 {
				t.Fatalf("invalid initialization parameters did not return a bounded Invalid params error: %+v", problem)
			}
		})
	}
}

func TestValidClientImplementation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{"required fields only", `{"name":"client","version":"1"}`, true},
		{"complete description", `{"name":"client","version":"1","title":"Client","description":"Example","websiteUrl":"https://example.test","icons":[{"src":"https://example.test/light.png","mimeType":"image/png","sizes":["32x32","any"],"theme":"light"},{"src":"https://example.test/dark.png","theme":"dark"},{"src":"https://example.test/icon.png"}]}`, true},
		{"empty icon collection", `{"name":"client","version":"1","icons":[]}`, true},
		{"not an object", `[]`, false},
		{"invalid optional title", `{"name":"client","version":"1","title":null}`, false},
		{"invalid optional description", `{"name":"client","version":"1","description":[]}`, false},
		{"invalid optional website", `{"name":"client","version":"1","websiteUrl":{}}`, false},
		{"icons must be an array", `{"name":"client","version":"1","icons":{}}`, false},
		{"icon must be an object", `{"name":"client","version":"1","icons":[true]}`, false},
		{"icon source required", `{"name":"client","version":"1","icons":[{}]}`, false},
		{"icon mime type must be a string", `{"name":"client","version":"1","icons":[{"src":"icon","mimeType":false}]}`, false},
		{"unknown icon theme", `{"name":"client","version":"1","icons":[{"src":"icon","theme":"automatic"}]}`, false},
		{"icon sizes must be an array", `{"name":"client","version":"1","icons":[{"src":"icon","sizes":"32x32"}]}`, false},
		{"icon size must be a string", `{"name":"client","version":"1","icons":[{"src":"icon","sizes":[32]}]}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidImplementation(json.RawMessage(tt.raw), strictjson.LimitsFor(t.Context())); got != tt.want {
				t.Fatalf("ValidImplementation = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestValidClientCapabilitiesByRevision(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		raw       string
		stateless bool
		want      bool
	}{
		{"legacy without capabilities", `{}`, false, true},
		{"legacy declared shapes", `{"sampling":{"context":{},"tools":{}},"elicitation":{"form":{},"url":{}},"roots":{"listChanged":false},"experimental":{"example":{}},"tasks":{"list":{},"cancel":{},"requests":{"sampling":{"createMessage":{}},"elicitation":{"create":{}}}}}`, false, true},
		{"legacy permits unknown names", `{"futureCapability":[true]}`, false, true},
		{"stateless without extensions", `{}`, true, true},
		{"stateless extension object", `{"extensions":{"example.test/capability":{}}}`, true, true},
		{"stateless roots do not impose the legacy flag type", `{"roots":{"listChanged":"ignored"}}`, true, true},
		{"capabilities must be an object", `null`, false, false},
		{"sampling must be an object", `{"sampling":[]}`, false, false},
		{"sampling tools must be an object", `{"sampling":{"tools":false}}`, false, false},
		{"elicitation url must be an object", `{"elicitation":{"url":true}}`, false, false},
		{"roots must be an object", `{"roots":false}`, false, false},
		{"legacy roots flag must be a boolean", `{"roots":{"listChanged":1}}`, false, false},
		{"experimental must be an object", `{"experimental":[]}`, false, false},
		{"experimental entry must be an object", `{"experimental":{"example":1}}`, false, false},
		{"tasks must be an object", `{"tasks":1}`, false, false},
		{"task cancel must be an object", `{"tasks":{"cancel":true}}`, false, false},
		{"task requests must be an object", `{"tasks":{"requests":true}}`, false, false},
		{"task sampling create must be an object", `{"tasks":{"requests":{"sampling":{"createMessage":true}}}}`, false, false},
		{"task elicitation create must be an object", `{"tasks":{"requests":{"elicitation":{"create":true}}}}`, false, false},
		{"extensions must be an object", `{"extensions":null}`, true, false},
		{"extension value must be an object", `{"extensions":{"example.test/capability":false}}`, true, false},
		{"extension requires a namespace", `{"extensions":{"capability":{}}}`, true, false},
		{"extension namespace uses the identifier grammar", `{"extensions":{"example_test/capability":{}}}`, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidClientCapabilities(json.RawMessage(tt.raw), strictjson.LimitsFor(t.Context()), tt.stateless); got != tt.want {
				t.Fatalf("ValidClientCapabilities = %t, want %t", got, tt.want)
			}
		})
	}
}
