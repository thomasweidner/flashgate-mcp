package benchmark

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

// semanticResult is the compact projection of an independently qualified
// response. Wire sizes are recorded separately from bytes useful to the caller.
type semanticResult struct {
	ResultSHA256  string                `json:"result_sha256"`
	PayloadSHA256 string                `json:"payload_sha256,omitempty"`
	PayloadBytes  uint64                `json:"payload_bytes"`
	Entries       uint64                `json:"entries"`
	Outcome       string                `json:"outcome"`
	RequestBytes  uint64                `json:"request_bytes"`
	ResponseBytes uint64                `json:"response_bytes"`
	ResultBytes   uint64                `json:"result_bytes"`
	Audit         []referenceAuditEvent `json:"audit,omitempty"`
}

type resultReference struct {
	body    json.RawMessage
	payload []WirePayload
	fields  []WireField
	entries uint64
	outcome string
}

type boundRequest struct {
	expectation  mcptest.OperationExpectation[semanticResult]
	wire         WireFixture
	entries      uint64
	requestBytes uint64
	audit        auditExpectation
	alternate    *boundRequest
}

type semanticObservation = mcptest.OperationObservation[semanticResult]

func digestBytes(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func bindRequest(position int, profile string, request requestSpec, reference resultReference) (boundRequest, error) {
	requestBytes, err := marshalRequest(position, request)
	if err != nil {
		return boundRequest{}, err
	}
	canonical, err := CanonicalWireJSON(reference.body)
	if err != nil {
		return boundRequest{}, err
	}
	identity := mcptest.OperationIdentity{
		Method: request.Method, Revision: protocolVersion, Profile: profile,
		Transport: "stdio", Route: "direct_stdio", Backend: "current_process",
	}
	if params, ok := request.Params.(toolCallParams); ok {
		identity.Tool = params.Name
		identity.Variant = reference.outcome
		if operand, ok := params.Arguments["path"].(string); ok {
			identity.Operand = operand
		}
	}
	expect := semanticResult{
		ResultSHA256: digestBytes(canonical), Outcome: reference.outcome, Entries: reference.entries,
		RequestBytes: uint64(len(requestBytes)),
	}
	if len(reference.payload) != 0 {
		expect.PayloadBytes = uint64(len(reference.payload[0].Bytes))
		expect.PayloadSHA256 = digestBytes(reference.payload[0].Bytes)
	}
	fixture := identity.Operand
	if fixture == "" {
		fixture = request.Method
	}
	return boundRequest{
		expectation: mcptest.OperationExpectation[semanticResult]{
			Identity: identity, RequestSHA256: digestBytes(requestBytes),
			CheckResult: func(observed semanticResult) error {
				if observed.Outcome != expect.Outcome || observed.ResultSHA256 != expect.ResultSHA256 ||
					observed.PayloadBytes != expect.PayloadBytes || observed.PayloadSHA256 != expect.PayloadSHA256 ||
					observed.Entries != expect.Entries || observed.RequestBytes != expect.RequestBytes {
					return errors.New("result identity or useful work differs from the reference")
				}
				if observed.ResultBytes == 0 || observed.ResponseBytes <= observed.ResultBytes {
					return errors.New("response wire accounting is incomplete")
				}
				return nil
			},
		},
		wire: WireFixture{
			Identity: WireIdentity{
				Source: WireProduction, Revision: identity.Revision, Profile: profile, Route: identity.Route,
				Tool: identity.Tool, Variant: identity.Variant, Fixture: fixture, Transport: identity.Transport,
				Transfer: "inline", State: "complete", Outcome: reference.wireOutcome(),
			},
			Reference: reference.payload,
			Frames: []WireFrame{{
				Suffix: []byte("\n"), ID: strconv.Itoa(position), Body: "result", Delivery: "direct",
				Expected: reference.body, Fields: reference.fields,
			}},
		},
		entries:      reference.entries,
		requestBytes: uint64(len(requestBytes)),
		audit:        request.audit,
	}, nil
}

func (request boundRequest) observe(position int, requestBytes, line []byte, response json.RawMessage) (semanticObservation, error) {
	value, err := request.observeResult(position, requestBytes, line, response)
	if err != nil && request.alternate != nil {
		return request.alternate.observeResult(position, requestBytes, line, response)
	}
	return value, err
}

func (request boundRequest) observeResult(position int, requestBytes, line []byte, response json.RawMessage) (semanticObservation, error) {
	wire := request.wire
	frame := wire.Frames[0]
	frame.Wire = line
	wire.Frames = []WireFrame{frame}
	measurement, err := MeasureWire(wire)
	if err != nil {
		return semanticObservation{}, err
	}
	canonical, err := CanonicalWireJSON(response)
	if err != nil {
		return semanticObservation{}, err
	}
	value := semanticResult{
		ResultSHA256: digestBytes(canonical), Outcome: wire.Identity.Variant,
		RequestBytes:  uint64(len(requestBytes)),
		ResponseBytes: measurement.Counts.ResponseBytes, ResultBytes: measurement.Counts.ResultBytes,
	}
	if request.entries != 0 {
		var result struct {
			Structured struct {
				Entries []json.RawMessage `json:"entries"`
			} `json:"structuredContent"`
		}
		if err := json.Unmarshal(response, &result); err != nil {
			return semanticObservation{}, err
		}
		value.Entries = uint64(len(result.Structured.Entries))
	}
	if value.Outcome == "" {
		value.Outcome = "success"
	}
	if len(wire.Reference) != 0 {
		decoded, err := mcptest.DecodeSplitCallToolResult(response)
		if err != nil {
			return semanticObservation{}, err
		}
		text, ok := decoded.TextContent.(string)
		if decoded.IsError || !ok {
			return semanticObservation{}, errors.New("file result does not carry a validated text payload")
		}
		value.PayloadBytes = measurement.Counts.UsefulBytes
		value.PayloadSHA256 = digestBytes([]byte(text))
	}
	got := semanticObservation{
		Position: position, Identity: request.expectation.Identity,
		RequestSHA256: digestBytes(requestBytes), Value: value,
	}
	return got, mcptest.CheckOperation(position, request.expectation, got)
}

func (result resultReference) wireOutcome() string {
	if result.outcome == "denied" || result.outcome == "refused" {
		return "error"
	}
	return "success"
}

func readReference(content string) (resultReference, error) {
	object := struct {
		Size int `json:"size"`
	}{Size: len(content)}
	result, err := encodeReference(object, &content, "complete")
	result.payload = []WirePayload{{Class: WireText, Bytes: []byte(content), Encoding: WireUTF8}}
	result.fields = []WireField{{Path: []string{"content", "0", "text"}, Role: WireUseful}}
	return result, err
}

func pathReference(operand string, files map[string]string) (resultReference, error) {
	if content, exists := files[operand]; exists {
		return encodeReference(struct {
			Path   string `json:"path"`
			Exists bool   `json:"exists"`
			Name   string `json:"name"`
			IsDir  bool   `json:"is_dir"`
			Size   int    `json:"size"`
		}{Path: operand, Exists: true, Name: path.Base(operand), Size: len(content)}, nil, "existing")
	}
	return encodeReference(struct {
		Path   string `json:"path"`
		Exists bool   `json:"exists"`
	}{Path: operand}, nil, "missing")
}

func directoryReference(directory string, files map[string]string) (resultReference, error) {
	entries := make([]fs.Entry, 0)
	for operand, content := range files {
		if path.Dir(operand) == directory {
			entries = append(entries, fs.Entry{Name: path.Base(operand), Size: int64(len(content))})
		}
	}
	slices.SortFunc(entries, func(a, b fs.Entry) int { return cmp.Compare(a.Name, b.Name) })
	text := "See structuredContent for the result."
	result, err := encodeReference(struct {
		Entries []fs.Entry `json:"entries"`
	}{Entries: entries}, &text, "complete")
	result.entries = uint64(len(entries))
	return result, err
}

func encodeReference(object any, text *string, outcome string) (resultReference, error) {
	structured, err := json.Marshal(object)
	if err != nil {
		return resultReference{}, fmt.Errorf("encode independently specified result object: %w", err)
	}
	textValue := string(structured)
	if text != nil {
		textValue = *text
	}
	body, err := json.Marshal(protocol.CallToolResult{
		Content:           []protocol.ContentBlock{protocol.NewTextContent(textValue)},
		StructuredContent: structured,
	})
	return resultReference{body: body, outcome: outcome}, err
}

func initializeReference() resultReference {
	return resultReference{
		body:    json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"flashgate","version":"0.1.0-dev"}}`),
		outcome: "success",
	}
}

func catalogReference(contractDir, profile string) (resultReference, error) {
	var snapshotProfile string
	switch profile {
	case "read_only":
		snapshotProfile = "read"
	case "default":
		snapshotProfile = "write"
	default:
		return resultReference{}, fmt.Errorf("unbound catalog profile %q", profile)
	}
	name := protocolVersion + "-" + snapshotProfile + ".json"
	raw, err := os.ReadFile(filepath.Join(contractDir, "..", "..", "cmd", "server", "testdata", "mcp", name))
	if err != nil {
		return resultReference{}, fmt.Errorf("read reviewed %s catalog: %w", snapshotProfile, err)
	}
	fields, err := decodeWireJSON(raw)
	if err != nil {
		return resultReference{}, fmt.Errorf("decode reviewed catalog: %w", err)
	}
	snapshot, ok := fields.(map[string]any)
	if !ok || snapshot["revision"] != protocolVersion || snapshot["profile"] != snapshotProfile || snapshot["toolsList"] == nil {
		return resultReference{}, errors.New("reviewed catalog has a different revision or profile")
	}
	body, err := json.Marshal(snapshot["toolsList"])
	return resultReference{body: body, outcome: "success"}, err
}

func bindScenario(contractDir, profile string, files map[string]string, steps []requestSpec) ([]boundRequest, error) {
	if len(steps) == 0 || steps[0].Method != "initialize" {
		return nil, errors.New("scenario requires an initial handshake")
	}
	bound := make([]boundRequest, len(steps))
	for i, step := range steps {
		var reference resultReference
		var err error
		switch {
		case i == 0:
			reference = initializeReference()
		case step.Method == "tools/list":
			reference, err = catalogReference(contractDir, profile)
		case step.reference != nil:
			reference, err = step.reference(files)
		default:
			return nil, fmt.Errorf("scenario operation %d lacks a semantic reference", i+1)
		}
		if err != nil {
			return nil, err
		}
		bound[i], err = bindRequest(i+1, profile, step, reference)
		if err != nil {
			return nil, err
		}
		if step.alternate != nil {
			alternate, err := step.alternate(files)
			if err != nil {
				return nil, err
			}
			binding, err := bindRequest(i+1, profile, step, alternate)
			if err != nil {
				return nil, err
			}
			bound[i].alternate = &binding
		}
	}
	return bound, nil
}
