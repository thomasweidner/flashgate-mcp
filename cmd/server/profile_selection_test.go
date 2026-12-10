package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/tools"
	"github.com/thomasweidner/flashgate-mcp/internal/operation"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

type selectionWorkload struct {
	name, profile, hidden string
	want                  []string
	allowWriteOverwrite   bool
}

const diagnosticSelectionWorkload = "mcp-diagnosis:restrictive-exposure"
const excludeDiagnosticWrite = "excluded_tools = ['write_file']\n"

var selectionWorkloads = []selectionWorkload{
	{
		name: "selection:global", profile: "excluded_tools = ['delete_path']\nexcluded_operations = ['overwrite']\n",
		hidden: "delete_path",
		want: []string{"list_directory", "read_file", "get_path_info", "write_file", "create_directory",
			"copy_path", "move_path", "list_roots", "get_root_info"},
	},
	{
		name: "selection:specific", profile: "excluded_tools = ['list_directory']\nexcluded_operations = ['move_path:overwrite']\n",
		hidden: "list_directory",
		want: []string{"read_file", "get_path_info", "write_file", "create_directory", "delete_path",
			"copy_path", "move_path", "list_roots", "get_root_info"},
		allowWriteOverwrite: true,
	},
}

func TestBL382Coverage(t *testing.T) {
	for _, workload := range selectionWorkloads {
		t.Run(workload.name, func(t *testing.T) {
			path, root := selectionFixture(t, workload.profile)
			runSelectionWorkload(t, path, root, workload, 0)
		})
	}
	t.Run(diagnosticSelectionWorkload, func(t *testing.T) {
		path, root := selectionFixture(t, excludeDiagnosticWrite)
		runRestrictedDiagnostic(t, path, root)
	})
}

func TestBL382Budget(t *testing.T) {
	for _, workload := range selectionWorkloads {
		t.Run(workload.name, func(t *testing.T) {
			path, root := selectionFixture(t, workload.profile)
			start := time.Now()
			runSelectionWorkload(t, path, root, workload, 0)
			if elapsed := time.Since(start); elapsed > 10*time.Second {
				t.Fatalf("selection fixture exceeded the collection budget: %s", elapsed)
			}
		})
	}
	t.Run(diagnosticSelectionWorkload, func(t *testing.T) {
		path, root := selectionFixture(t, excludeDiagnosticWrite)
		start := time.Now()
		if size := runRestrictedDiagnostic(t, path, root); size > 4096 || time.Since(start) > 10*time.Second {
			t.Fatalf("diagnostic report exceeded its collection budget: %d bytes", size)
		}
	})
}

func BenchmarkBL382Selection(b *testing.B) {
	for _, workload := range selectionWorkloads {
		b.Run(workload.name, func(b *testing.B) {
			path, root := selectionFixture(b, workload.profile)
			b.ReportAllocs()
			var totalBytes, iteration int
			for b.Loop() {
				totalBytes += runSelectionWorkload(b, path, root, workload, iteration)
				iteration++
			}
			b.ReportMetric(float64(totalBytes)/float64(b.N), "catalog-B/op")
		})
	}
	b.Run(diagnosticSelectionWorkload, func(b *testing.B) {
		path, root := selectionFixture(b, excludeDiagnosticWrite)
		b.ReportAllocs()
		var totalBytes int
		for b.Loop() {
			totalBytes += runRestrictedDiagnostic(b, path, root)
		}
		b.ReportMetric(float64(totalBytes)/float64(b.N), "report-B/op")
	})
}

func BenchmarkBL382CompileSelection(b *testing.B) {
	declarations := operation.PublicTools()
	for _, selectors := range [][]string{nil, {"overwrite"}, {"move_path:overwrite"}} {
		b.Run(strings.Join(append([]string{"selection"}, selectors...), ":"), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := operation.Compile(declarations, nil, selectors); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkBL382Dispatch(b *testing.B) {
	for _, row := range []struct{ name, options string }{
		{"unrestricted", ""},
		{"restricted", selectionWorkloads[0].profile},
	} {
		b.Run(row.name, func(b *testing.B) {
			path, _ := selectionFixture(b, row.options)
			cfg, err := config.Load(config.Source{Role: config.Direct, Path: path})
			if err != nil {
				b.Fatal(err)
			}
			rootRegistry, err := roots.New(cfg)
			if err != nil {
				b.Fatal(err)
			}
			registry, err := createToolRegistry(rootRegistry, cfg.Files().MaxFileSize(), cfg.Profile())
			if err != nil {
				b.Fatal(err)
			}
			if err := admitProfile(registry); err != nil {
				b.Fatal(err)
			}
			handler := tools.NewCallHandler(registry)
			ctx := handlers.Context{Context: context.Background(), ProtocolVersion: protocol.ProtocolVersion}
			args := json.RawMessage(`{"name":"get_path_info","arguments":{"root_id":"work","path":"missing.txt"}}`)
			b.ReportAllocs()
			for b.Loop() {
				if got, err := handler.Handle(ctx, args); err != nil || got == nil {
					b.Fatalf("dispatch failed: %v", err)
				}
			}
		})
	}
}

func selectionFixture(t testing.TB, exclusions string) (string, string) {
	t.Helper()
	root := t.TempDir()
	settings := "work.allowed_capabilities = ['files.read', 'files.write']\n" +
		profileSettings(false) + exclusions + "[audit]\nenabled = false\n"
	testconfig.Write(t, filepath.Join(root, "origin.txt"), []byte("origin"))
	testconfig.Write(t, filepath.Join(root, "target.txt"), []byte("original target"))
	return writeConfig(t, configDocument(t, root, settings)), root
}

func runSelectionWorkload(t testing.TB, configPath, root string, workload selectionWorkload, iteration int) int {
	t.Helper()
	created := fmt.Sprintf("allowed-%d.txt", iteration)
	input := strings.Join([]string{
		// The denied variant is requested before discovery. Independent native
		// post-state checks below prove the denial happened before any effect.
		selectionCall(1, "move_path", `{"source_root_id":"work","source":"origin.txt","target_root_id":"work","target":"target.txt","overwrite":true}`),
		selectionCall(2, workload.hidden, `{"root_id":"work","path":"target.txt"}`),
		selectionCall(3, "write_file", fmt.Sprintf(`{"root_id":"work","path":%q,"content":"allowed"}`, created)),
		selectionCall(4, "write_file", `{"root_id":"work","path":"target.txt","content":"updated","overwrite":true}`),
		`{"jsonrpc":"2.0","id":5,"method":"tools/list"}`,
	}, "\n") + "\n"
	lines := selectionFrames(t, configPath, input)
	if len(lines) != 5 || !strings.Contains(lines[0], `"isError":true`) ||
		!strings.Contains(lines[1], `"code":-32602`) || !strings.Contains(lines[2], `"written":true`) {
		t.Fatalf("expected separate denied, hidden and allowed outcomes: %v", lines)
	}
	expectedTarget, expectedWrite := "original target", `"isError":true`
	if workload.allowWriteOverwrite {
		expectedTarget, expectedWrite = "updated", `"written":true`
	}
	if !strings.Contains(lines[3], expectedWrite) {
		t.Fatalf("write overwrite did not follow its own selection: %s", lines[3])
	}
	var response struct{ Result wireCatalogFixture }
	if err := json.Unmarshal([]byte(lines[4]), &response); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range response.Result.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Equal(names, workload.want) || len(lines[4])+1 > 64*1024 {
		t.Fatalf("catalog = %v (%d wire bytes), want %v within the frame ceiling", names, len(lines[4])+1, workload.want)
	}
	for _, pair := range [][2]string{{"origin.txt", "origin"}, {"target.txt", expectedTarget}, {created, "allowed"}} {
		content, err := os.ReadFile(filepath.Join(root, pair[0]))
		if err != nil || string(content) != pair[1] {
			t.Fatalf("unexpected native post-state for %s: %q, %v", pair[0], content, err)
		}
	}
	if err := os.Remove(filepath.Join(root, created)); err != nil {
		t.Fatal(err)
	}
	if workload.allowWriteOverwrite {
		if err := os.WriteFile(filepath.Join(root, "target.txt"), []byte("original target"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return len(lines[4]) + 1
}

func selectionCall(id int, tool, arguments string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, tool, arguments)
}

func selectionFrames(t testing.TB, path, input string) []string {
	t.Helper()
	var output, diagnostics bytes.Buffer
	if err := runWithIO(context.Background(), legacySession(strings.NewReader(input)), &output, &diagnostics,
		defaultBootstrapDependencies(path)); err != nil {
		t.Fatalf("STDIO startup: %v", err)
	}
	if diagnostics.Len() != 0 {
		t.Fatalf("unexpected diagnostics: %q", diagnostics.String())
	}
	responses, err := afterLegacyHandshake(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(responses)), "\n")
}

func TestBL382RootDiscoveryCanBeHiddenWithoutDenyingReads(t *testing.T) {
	path, _ := selectionFixture(t, "excluded_tools = ['list_roots','get_root_info']\n")
	lines := selectionFrames(t, path, strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		selectionCall(2, "read_file", `{"root_id":"work","path":"origin.txt"}`),
		selectionCall(3, "get_root_info", `{"root_id":"work"}`),
	}, "\n")+"\n")
	if len(lines) != 3 || strings.Contains(lines[0], `"name":"get_root_info"`) ||
		strings.Contains(lines[0], `"name":"list_roots"`) ||
		!strings.Contains(lines[1], "origin") || !strings.Contains(lines[2], `"code":-32602`) {
		t.Fatalf("unexpected root discovery projection: %v", lines)
	}
}

func runRestrictedDiagnostic(t testing.TB, path, root string) int {
	t.Helper()
	exit, report, wire := invokeCheck(t, "--config", path, "--active", "files")
	if exit != 1 || report.Code != "files_check_failed" || report.ActiveFiles == nil ||
		len(report.ActiveFiles.Results) != 1 || report.ActiveFiles.Results[0].Admission != "denied" ||
		report.ActiveFiles.Results[0].Effect != fs.IONoEffect {
		t.Fatalf("restrictive policy admitted a diagnostic effect: exit=%d, report=%+v", exit, report)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 2 {
		t.Fatalf("diagnostic left a native effect: %v, %v", entries, err)
	}
	return len(wire)
}
