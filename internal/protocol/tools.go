package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/wiretrace"
)

// Tool describes a MCP tool exposed by the server.
type Tool struct {
	Name         string          `json:"name"`
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description"`
	InputSchema  any             `json:"inputSchema"`
	OutputSchema map[string]any  `json:"outputSchema,omitempty"`
	Annotations  ToolAnnotations `json:"annotations"`
}

// ToolAnnotations describes non-authoritative MCP discovery hints for a tool.
type ToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

// TextContent is a text content block returned by an MCP tool call.
type TextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ContentBlock is a supported MCP tools/call content block.
type ContentBlock interface {
	contentBlock()
}

func (TextContent) contentBlock() {}

// MediaContent is inline MCP image or audio content. JSON encodes Data as base64.
type MediaContent struct {
	Type     string `json:"type"`
	MIMEType string `json:"mimeType"`
	Data     []byte `json:"data"`
}

func (MediaContent) contentBlock() {}

// NewTextContent creates a text content block with the required MCP type.
func NewTextContent(text string) TextContent {
	return TextContent{Type: "text", Text: text}
}

// CallToolResult is the MCP result envelope for tools/call.
type CallToolResult struct {
	Content           []ContentBlock  `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError,omitempty"`
}

// NewCallToolResult creates a successful result from one serialized JSON object.
func NewCallToolResult(structuredContent json.RawMessage) (CallToolResult, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, structuredContent); err != nil {
		return CallToolResult{}, errors.New("structured content must be a JSON object")
	}

	content := compact.Bytes()
	if len(content) < 2 || content[0] != '{' || content[len(content)-1] != '}' {
		return CallToolResult{}, errors.New("structured content must be a JSON object")
	}

	return CallToolResult{
		Content:           []ContentBlock{NewTextContent(string(content))},
		StructuredContent: content,
	}, nil
}

// NewCallToolErrorResult creates an expected tool failure without success data.
// Callers supply only stable categories and safe, normalized messages.
func NewCallToolErrorResult(category, message string) (CallToolResult, error) {
	return NewCallToolErrorResultContext(context.Background(), category, message)
}

// NewCallToolErrorResultContext observes the normalized error encoding in tests.
func NewCallToolErrorResultContext(ctx context.Context, category, message string) (CallToolResult, error) {
	return NewCallToolEffectErrorResultContext(ctx, category, message, "")
}

// NewCallToolEffectErrorResultContext includes the bounded effect observation
// alongside the cause in the existing single-block error receipt.
func NewCallToolEffectErrorResultContext(ctx context.Context, category, message, effect string) (CallToolResult, error) {
	if strings.TrimSpace(category) == "" || strings.TrimSpace(message) == "" {
		return CallToolResult{}, errors.New("tool error category and message are required")
	}
	payload := struct {
		Category string `json:"category"`
		Message  string `json:"message"`
		Effect   string `json:"effect,omitempty"`
	}{category, message, effect}
	encoded, err := wiretrace.Marshal(ctx, &payload)
	if err != nil {
		return CallToolResult{}, err
	}
	return CallToolResult{Content: []ContentBlock{NewTextContent(wiretrace.Text(ctx, encoded))}, IsError: true}, nil
}
