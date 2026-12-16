package fsapp

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
)

func TestRootDetailLimitPreservesFullCheckCounts(t *testing.T) {
	ids := make([]config.RootID, reportedRoots+2)
	for i := range ids {
		ids[i] = config.RootID(fmt.Sprintf("root-%02d", i))
	}
	if selected, code := selectFilesRoots(FilesSelection{}, "", ids); selected != nil || code != "missing_default_root" {
		t.Fatalf("missing default fell back to another root: %v %s", selected, code)
	}
	ok := FileCheck{
		Code: "ok", Admission: "allowed", Effect: fs.IOComplete, WriteFinalized: true, Verified: true,
		WrittenBytes: new(uint64(32)), ReadBytes: new(uint64(32)), Cleanup: "removed", Poststate: "absent",
	}
	for _, tc := range []struct {
		name, code                                    string
		last                                          FileCheck
		passed, failures, present, unknown, uncertain int
		denials                                       int
	}{
		{"all_passed", "ok", ok, len(ids), 0, 0, 0, 0, 0},
		{"denial_after_limit", "files_check_failed", FileCheck{Code: "denied", Admission: "allowed", Effect: fs.IONoEffect}, len(ids) - 1, 0, 0, 0, 0, 1},
		{"denial_after_write", "files_check_failed", FileCheck{Code: "denied", Admission: "allowed", Effect: fs.IOComplete, Cleanup: "removed", Poststate: "absent"}, len(ids) - 1, 0, 0, 0, 0, 0},
		{"residual_after_limit", "files_check_failed", FileCheck{Code: "cleanup_failed", Effect: fs.IOComplete, Cleanup: "unverified", Poststate: "present"}, len(ids) - 1, 1, 1, 0, 0, 0},
		{"unknown_after_limit", "files_check_failed", FileCheck{Code: "operation_failed", Effect: fs.IOUncertain, Cleanup: "unverified", Poststate: "unknown"}, len(ids) - 1, 1, 0, 1, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var visited []config.RootID
			probe := runFiles(t.Context(), ids, func(_ context.Context, id config.RootID) (FileCheck, bool) {
				visited = append(visited, id)
				if id == ids[len(ids)-1] {
					return tc.last, true
				}
				return ok, false
			})
			files := probe.Detail.(*FilesReport)
			if probe.Code != tc.code || !probe.Checked || files.Selected != len(ids) || files.Checked != len(ids) || files.Passed != tc.passed ||
				files.Omitted != 2 || len(files.Results) != reportedRoots || files.Results[reportedRoots-1].Position != reportedRoots ||
				files.CleanupFailures != tc.failures || files.ResidualObjects != tc.present || files.UnknownPoststate != tc.unknown ||
				files.UncertainEffects != tc.uncertain || files.DeniedWithoutEffect != tc.denials || !slices.Equal(visited, ids) {
				t.Fatalf("bounded detail hid the complete result: %+v, visits=%v", files, visited)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if probe := runFiles(ctx, ids, func(context.Context, config.RootID) (FileCheck, bool) {
		t.Fatal("cancelled probe was dispatched")
		return FileCheck{}, true
	}); probe.Code != "files_check_failed" || probe.Checked {
		t.Fatalf("cancelled probe reported success: %+v", probe)
	}
}
