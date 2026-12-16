package fsapp

import (
	"context"
	"slices"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/runtimecheck"
)

const FilesDiagnostic runtimecheck.ComponentID = "files"

const (
	reportedRoots = 32
	activeTimeout = 10 * time.Second
)

type FilesSelection struct {
	Root     config.RootID
	AllRoots bool
}

type FilesReport struct {
	Selected            int              `json:"selected"`
	Checked             int              `json:"checked"`
	Passed              int              `json:"passed"`
	Omitted             int              `json:"omitted"`
	CleanupFailures     int              `json:"cleanup_failures"`
	ResidualObjects     int              `json:"residual_objects"`
	UnknownPoststate    int              `json:"unknown_poststate"`
	UncertainEffects    int              `json:"uncertain_effects"`
	Results             []FileRootResult `json:"results"`
	NativeEffects       int              `json:"-"`
	AuditUnavailable    int              `json:"-"`
	DeniedWithoutEffect int              `json:"-"`
}

type FileRootResult struct {
	Position int `json:"position"`
	FileCheck
}

// DiagnosticFiles adapts the existing filesystem service and root snapshot to
// the runtime composition. A nil selection admits effect-free observation.
func (s *Service) DiagnosticFiles(defaultRoot config.RootID, selection *FilesSelection) (runtimecheck.Component, error) {
	binding, err := s.dispatcher.BindDiagnostic(s.session)
	if err != nil {
		return runtimecheck.Component{}, err
	}
	selected := s.roots.IDs()
	var probe func(context.Context) runtimecheck.ProbeResult
	if selection != nil {
		var code string
		selected, code = selectFilesRoots(*selection, defaultRoot, selected)
		probe = func(ctx context.Context) runtimecheck.ProbeResult {
			if code != "ok" {
				return runtimecheck.ProbeResult{Code: code}
			}
			return runFiles(ctx, selected, s.CheckFiles)
		}
	}
	return runtimecheck.Component{
		ID: FilesDiagnostic, Binding: binding, Probe: probe,
		Observe: func(ctx context.Context) runtimecheck.Observation { return s.observeFiles(ctx, selected) },
	}, nil
}

func selectFilesRoots(selection FilesSelection, defaultRoot config.RootID, configured []config.RootID) ([]config.RootID, string) {
	if selection.AllRoots {
		return configured, "ok"
	}
	target := selection.Root
	if target == "" {
		target = defaultRoot
	}
	if target == "" {
		return nil, "missing_default_root"
	}
	if !slices.Contains(configured, target) {
		return nil, "unknown_root"
	}
	return []config.RootID{target}, "ok"
}

func (s *Service) observeFiles(ctx context.Context, selected []config.RootID) runtimecheck.Observation {
	observation := runtimecheck.Observation{Support: "unsupported", Admission: runtimecheck.Admission{Unchecked: len(selected)}}
	if !s.FilesCheckSupported() {
		return observation
	}
	observation.Support = "supported"
	for _, root := range selected {
		if ctx.Err() != nil {
			break
		}
		switch fileCheckCode(s.checkFileAdmission(ctx, s.checkFileOperand(root), false)) {
		case "ok":
			observation.Allowed++
			observation.Unchecked--
		case "denied":
			observation.Denied++
			observation.Unchecked--
		}
	}
	return observation
}

func runFiles(ctx context.Context, selected []config.RootID, check func(context.Context, config.RootID) (FileCheck, bool)) runtimecheck.ProbeResult {
	ctx, cancel := context.WithTimeout(ctx, activeTimeout)
	defer cancel()
	report := &FilesReport{Selected: len(selected), Results: make([]FileRootResult, 0, min(len(selected), reportedRoots))}
	for i, root := range selected {
		if ctx.Err() != nil {
			break
		}
		result, stop := check(ctx, root)
		report.record(i+1, result)
		if stop {
			break
		}
	}
	code := "ok"
	if report.Passed != report.Selected {
		code = "files_check_failed"
	}
	return runtimecheck.ProbeResult{Code: code, Checked: report.Checked > 0, Detail: report}
}

func (r *FilesReport) record(position int, result FileCheck) {
	r.Checked++
	if result.Passed() {
		r.Passed++
	}
	if result.Effect == fs.IOUncertain {
		r.UncertainEffects++
	}
	if result.Effect != fs.IONoEffect {
		r.NativeEffects++
	}
	if result.Code == "audit_unavailable" && result.Effect == fs.IONoEffect {
		r.AuditUnavailable++
	}
	if result.Code == "denied" && result.Effect == fs.IONoEffect {
		r.DeniedWithoutEffect++
	}
	if result.Effect != fs.IONoEffect && (result.Cleanup != "removed" || result.Poststate != "absent") {
		r.CleanupFailures++
		switch result.Poststate {
		case "present":
			r.ResidualObjects++
		case "absent":
			// Removal was not proven, but absence was independently observed.
		default:
			r.UnknownPoststate++
		}
	}
	if len(r.Results) < reportedRoots {
		r.Results = append(r.Results, FileRootResult{Position: position, FileCheck: result})
	} else {
		r.Omitted++
	}
}
