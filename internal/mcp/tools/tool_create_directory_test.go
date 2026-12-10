package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

func TestCreateDirectoryDefinition(t *testing.T) {
	definition := NewCreateDirectoryTool(newFakeFileSystem()).Definition()
	if definition.Name != "create_directory" || definition.Title != "Create Directory" || definition.Description == "" || definition.InputSchema == nil {
		t.Fatalf("unexpected definition: %#v", definition)
	}
}

func TestCreateDirectoryBudgetCoversBothPossibleReceipts(t *testing.T) {
	const path = "parent/child"
	args := json.RawMessage(`{"root_id":"work","path":"parent/child"}`)
	budget := max(mkdirReceiptSize(path, true), mkdirReceiptSize(path, false))
	for _, created := range []bool{false, true} {
		fake := newFakeFileSystem()
		fake.mkdirCreated = created
		tool := NewCreateDirectoryTool(fake)
		result, failure := tool.Execute(resource.WithResultLimit(t.Context(), budget-1), args)
		if errorCategory(failure) != "limit_exceeded" || result.variant != "" || fake.mkdirPath != "" {
			t.Fatalf("directory creation with insufficient budget reached the effect: %v, %v", result, failure)
		}
		result, failure = tool.Execute(resource.WithResultLimit(t.Context(), budget), args)
		if failure != nil || result.object != (createDirectoryResult{Path: path, Created: created}) || fake.mkdirPath != path {
			t.Fatalf("exact-budget directory creation = %v, %v", result, failure)
		}
	}
}

func TestCreateDirectoryReportsCreatedState(t *testing.T) {
	fake := newFakeFileSystem()
	fake.mkdirCreated = true
	result, rpcErr := NewCreateDirectoryTool(fake).Execute(context.Background(), json.RawMessage(`{"root_id":"work","path":"a/b"}`))
	if rpcErr != nil || result.object != (createDirectoryResult{Path: "a/b", Created: true}) {
		t.Fatalf("unexpected created result=%#v error=%v", result, rpcErr)
	}
	fake.mkdirCreated = false
	result, rpcErr = NewCreateDirectoryTool(fake).Execute(context.Background(), json.RawMessage(`{"root_id":"work","path":"a/b"}`))
	if rpcErr != nil || result.object != (createDirectoryResult{Path: "a/b", Created: false}) {
		t.Fatalf("unexpected existing result=%#v error=%v", result, rpcErr)
	}
}

func TestCreateDirectoryRejectsInvalidArguments(t *testing.T) {
	for _, raw := range []string{`{}`, `{"root_id":"work","path":""}`, `{"root_id":"work","path":" "}`, `{"root_id":"work","path":"a","extra":1}`} {
		_, rpcErr := NewCreateDirectoryTool(newFakeFileSystem()).Execute(context.Background(), json.RawMessage(raw))
		if rpcErr == nil || errorCategory(rpcErr) != "invalid_arguments" {
			t.Fatalf("expected invalid params for %q, got %#v", raw, rpcErr)
		}
	}
}

func TestCreateDirectoryMapsFilesystemError(t *testing.T) {
	fake := newFakeFileSystem()
	fake.mkdirErr = fs.ErrPathIsNotDirectory
	result, rpcErr := NewCreateDirectoryTool(fake).Execute(context.Background(), json.RawMessage(`{"root_id":"work","path":"file"}`))
	if result.variant != "" || rpcErr == nil || errorCategory(rpcErr) != "unsupported_path_type" {
		t.Fatalf("expected Invalid params, result=%#v error=%#v", result, rpcErr)
	}
}

type mkdirWithoutAdmission struct{ *fakeFileSystem }

func (mkdirWithoutAdmission) Mkdir(fs.Operand) (bool, error) { return true, nil }

type mkdirUnavailableRootLimits struct{ *fakeFileSystem }

func (mkdirUnavailableRootLimits) LimitsForRoot(config.RootID) (resource.Limits, error) {
	return resource.Limits{}, fs.ErrRootAccessDenied
}

func TestCreateDirectoryWithholdsReceiptWithoutEffectAdmission(t *testing.T) {
	t.Parallel()

	files := mkdirWithoutAdmission{newFakeFileSystem()}
	tool := NewCreateDirectoryTool(files)
	result, err := tool.Execute(t.Context(), json.RawMessage(`{"root_id":"work","path":"parent/child"}`))
	if result.variant != "" || result.object != nil || !errors.Is(err, errInvalidToolResult) {
		t.Fatalf("unadmitted directory receipt = %#v, %v", result, err)
	}
}

func TestCreateDirectoryCannotAdmitWhenRootLimitsAreUnavailable(t *testing.T) {
	t.Parallel()

	fake := newFakeFileSystem()
	tool := NewCreateDirectoryTool(mkdirUnavailableRootLimits{fake})
	result, err := tool.Execute(t.Context(), json.RawMessage(`{"root_id":"work","path":"parent/child"}`))
	if result.variant != "" || result.object != nil || errorCategory(err) != "access_denied" || fake.mkdirPath != "" {
		t.Fatalf("directory creation with unavailable root limits = %#v, %v, effect path %q", result, err, fake.mkdirPath)
	}
}

func TestCreateDirectoryAdmissionUsesTheActualWireEnvelope(t *testing.T) {
	t.Parallel()
	atParityBoundary := strings.Repeat("a", metadataParityBytes-len(`{"path":"","created":true}`))
	for _, test := range []struct {
		name string
		path string
	}{
		{"escaped metadata", "parent/quote\"slash\\control\tseparator\u2028html<&>"},
		{"outcomes straddle the parity boundary", atParityBoundary},
		{"both outcomes use a summary", atParityBoundary + "/child"},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]string{"root_id": "work", "path": test.path})
			if err != nil {
				t.Fatal(err)
			}
			want := make(map[bool][]byte, 2)
			for _, created := range []bool{false, true} {
				object, err := json.Marshal(createDirectoryResult{Path: test.path, Created: created})
				if err != nil {
					t.Fatal(err)
				}
				summary := "See structuredContent for the result."
				if len(object) <= metadataParityBytes {
					summary = string(object)
				}
				wire, err := json.Marshal(protocol.CallToolResult{
					Content: []protocol.ContentBlock{protocol.NewTextContent(summary)}, StructuredContent: object,
				})
				if err != nil {
					t.Fatal(err)
				}
				want[created] = wire
			}
			budget := int64(max(len(want[false]), len(want[true])))
			for _, created := range []bool{false, true} {
				files := newFakeFileSystem()
				files.mkdirCreated = created
				tool := NewCreateDirectoryTool(files)
				result, err := tool.Execute(resource.WithResultLimit(t.Context(), budget-1), raw)
				if errorCategory(err) != "limit_exceeded" || result.prepared != nil || files.mkdirPath != "" {
					t.Fatalf("receipt below the maximum wire size admitted an effect: error = %v", err)
				}
				result, err = tool.Execute(resource.WithResultLimit(t.Context(), budget), raw)
				if err != nil || files.mkdirPath != test.path || result.prepared == nil {
					t.Fatalf("exact wire budget did not admit outcome %t: %v", created, err)
				}
				wire, err := json.Marshal(result.prepared)
				if err != nil || !bytes.Equal(wire, want[created]) {
					t.Fatalf("admitted outcome %t differs from its measured wire envelope: %v", created, err)
				}
			}
		})
	}
}
