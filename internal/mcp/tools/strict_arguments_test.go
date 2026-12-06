package tools

import (
	"context"
	"encoding/json"
	"testing"
)

func TestAllToolsRejectMalformedUnknownTrailingAndWrongTypes(t *testing.T) {
	tests := []struct {
		name string
		tool Tool
	}{
		{"list_directory", NewListDirectoryTool(newFakeFileSystem())},
		{"read_file", NewReadFileTool(newFakeFileSystem(), 1024)},
		{"get_path_info", NewGetPathInfoTool(newFakeFileSystem())},
		{"write_file", NewWriteFileTool(newFakeFileSystem())},
		{"create_directory", NewCreateDirectoryTool(newFakeFileSystem())},
		{"delete_path", NewDeletePathTool(newFakeFileSystem())},
		{"copy_path", NewCopyPathTool(newFakeFileSystem())},
		{"move_path", NewMovePathTool(newFakeFileSystem())},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, raw := range []string{`{`, `[]`, `{"unknown":true}`, `{} {}`, `{"root_id":"work","path":1,"source":1,"target":1}`} {
				_, rpcErr := test.tool.Execute(context.Background(), json.RawMessage(raw))
				if rpcErr == nil || errorCategory(rpcErr) != "invalid_arguments" {
					t.Fatalf("expected invalid params for %q, got %#v", raw, rpcErr)
				}
			}
		})
	}
}

func TestRequiredPathsRejectMissingEmptyAndWhitespace(t *testing.T) {
	tests := []struct {
		name    string
		tool    Tool
		missing string
		empty   string
		blank   string
	}{
		{"read_file", NewReadFileTool(newFakeFileSystem(), 1024), `{}`, `{"root_id":"work","path":""}`, `{"root_id":"work","path":"  "}`},
		{"get_path_info", NewGetPathInfoTool(newFakeFileSystem()), `{}`, `{"root_id":"work","path":""}`, `{"root_id":"work","path":"  "}`},
		{"write_file", NewWriteFileTool(newFakeFileSystem()), `{}`, `{"root_id":"work","path":""}`, `{"root_id":"work","path":"  "}`},
		{"create_directory", NewCreateDirectoryTool(newFakeFileSystem()), `{}`, `{"root_id":"work","path":""}`, `{"root_id":"work","path":"  "}`},
		{"delete_path", NewDeletePathTool(newFakeFileSystem()), `{}`, `{"root_id":"work","path":""}`, `{"root_id":"work","path":"  "}`},
		{"copy_path", NewCopyPathTool(newFakeFileSystem()), `{}`, `{"source_root_id":"work","target_root_id":"work","source":"","target":"target"}`, `{"source_root_id":"work","target_root_id":"work","source":"  ","target":"target"}`},
		{"move_path", NewMovePathTool(newFakeFileSystem()), `{}`, `{"source_root_id":"work","target_root_id":"work","source":"source","target":""}`, `{"source_root_id":"work","target_root_id":"work","source":"source","target":"  "}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, raw := range []string{test.missing, test.empty, test.blank} {
				_, rpcErr := test.tool.Execute(context.Background(), json.RawMessage(raw))
				if rpcErr == nil || errorCategory(rpcErr) != "invalid_arguments" {
					t.Fatalf("expected invalid params for %q, got %#v", raw, rpcErr)
				}
			}
		})
	}
}

func TestAllToolsRejectExplicitNullFields(t *testing.T) {
	tests := []struct {
		name string
		tool Tool
		raw  []string
	}{
		{"list_directory", NewListDirectoryTool(newFakeFileSystem()), []string{`{"root_id":"work","path":null}`}},
		{"read_file", NewReadFileTool(newFakeFileSystem(), 1024), []string{`{"root_id":"work","path":null}`, `{"root_id":"work","path":"file","max_bytes":null}`}},
		{"get_path_info", NewGetPathInfoTool(newFakeFileSystem()), []string{`{"root_id":"work","path":null}`}},
		{"write_file", NewWriteFileTool(newFakeFileSystem()), []string{`{"root_id":"work","path":"file","content":null}`, `{"root_id":"work","path":"file","overwrite":null}`}},
		{"create_directory", NewCreateDirectoryTool(newFakeFileSystem()), []string{`{"root_id":"work","path":null}`}},
		{"delete_path", NewDeletePathTool(newFakeFileSystem()), []string{`{"root_id":"work","path":"file","recursive":null}`}},
		{"copy_path", NewCopyPathTool(newFakeFileSystem()), []string{`{"source_root_id":"work","target_root_id":"work","source":"a","target":"b","overwrite":null}`}},
		{"move_path", NewMovePathTool(newFakeFileSystem()), []string{`{"source_root_id":"work","target_root_id":"work","source":"a","target":"b","overwrite":null}`}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, raw := range test.raw {
				_, rpcErr := test.tool.Execute(context.Background(), json.RawMessage(raw))
				if rpcErr == nil || errorCategory(rpcErr) != "invalid_arguments" {
					t.Fatalf("expected invalid params for %q, got %#v", raw, rpcErr)
				}
			}
		})
	}
}

func TestStrictArgumentsPreserveValidPathStrings(t *testing.T) {
	fake := newFakeFileSystem()
	path := "  directory with spaces  "
	_, rpcErr := NewListDirectoryTool(fake).Execute(
		context.Background(), json.RawMessage(`{"root_id":"work","path":"  directory with spaces  "}`),
	)
	if rpcErr != nil || fake.listPath != path {
		t.Fatalf("expected path to remain %q, got %q error=%#v", path, fake.listPath, rpcErr)
	}
}
