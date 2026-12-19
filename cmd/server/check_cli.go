package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/runtimecheck"
)

const checkHelp = `Usage:
  flashgate-mcp check [--json] [--config <absolute-path>]
  flashgate-mcp check --active files [--root <id>] [--all_roots] [--json] [--config <absolute-path>]
  flashgate-mcp check --help

Options:
  --active files    Create, verify and remove one owned test file per selected root.
  --root <id>       Select one configured root instead of the default root.
  --all_roots       Select all configured roots and ignore --root.
  --json            Print the same findings as structured JSON.
  --config <path>   Use one trusted absolute TOML file.
  --help            Print this help without running checks.
`

func executeCheck(ctx context.Context, inv invocation, stdout, stderr io.Writer) processResult {
	var active runtimecheck.ComponentID
	var cleanupErr error
	if inv.check.active {
		active = fsapp.FilesDiagnostic
	}
	common := runtimecheck.Run(ctx, active, runtimecheck.Runtime{
		Role: config.Direct,
		Configuration: func() (config.Config, error) {
			return config.Load(config.Source{Role: config.Direct, Path: inv.config, LocalStorageOnly: true})
		},
		Revisions: revision.ProductionPolicy().Supported(), RootError: categorizeRootError,
		Compose: func(registry *roots.Registry, cfg config.Config, active runtimecheck.ComponentID) (runtimecheck.Composition, func(), error) {
			var selection *fsapp.FilesSelection
			if active == fsapp.FilesDiagnostic {
				selection = &inv.check.FilesSelection
			}
			application, audit, err := createRuntimeApplication(registry, cfg, serverOptionsFromConfig(cfg, stderr).Diagnostics, selection != nil)
			stop := func() { cleanupErr = audit.closeWithin(context.Background()) }
			if err != nil {
				return runtimecheck.Composition{}, stop, err
			}
			if active == "" {
				catalog, err := registryForApplication(application, cfg.Files().MaxFileSize())
				if err != nil {
					return runtimecheck.Composition{}, stop, err
				}
				if err := admitProfile(catalog); err != nil {
					return runtimecheck.Composition{}, stop, config.NewError(config.CategoryInvalidProfile, err)
				}
			}
			files, err := application.DiagnosticFiles(cfg.Files().DefaultID(), selection)
			if err == nil && audit.start != nil {
				audit.start()
			}
			return runtimecheck.Composition{Binding: files.Binding, Components: []runtimecheck.Component{files}}, stop, err
		},
	})
	report := checkReport{Report: common, Files: "not_checked", FilesProbe: "not_checked"}
	if files, ok := common.Components[fsapp.FilesDiagnostic]; ok {
		report.Files, report.FilesAdmission, report.FilesProbe = files.Support, &files.Admission, files.Probe
		report.ActiveFiles, _ = files.Detail.(*fsapp.FilesReport)
	}
	return reportCheck(report, cleanupErr, inv.json, stdout)
}

func reportCheck(report checkReport, cleanupErr error, asJSON bool, stdout io.Writer) processResult {
	if cleanupErr != nil {
		report.Audit = "cleanup_incomplete"
		if report.ActiveFiles != nil && report.ActiveFiles.NativeEffects > 0 {
			report.Code = "audit_cleanup_incomplete"
		}
	}
	var err error
	if asJSON {
		err = json.NewEncoder(stdout).Encode(report)
	} else {
		err = writeCheckText(stdout, report)
	}
	if err != nil {
		if report.ActiveFiles != nil && report.ActiveFiles.NativeEffects > 0 {
			return processResult{category: operationIncomplete, err: err, message: "flashgate-mcp check: incomplete operation; output failed"}
		}
		return outputResult(err)
	}
	return processResult{category: checkExit(report)}
}

type checkOptions struct {
	fsapp.FilesSelection
	active bool
}

func checkExit(report checkReport) exitCategory {
	switch {
	case report.Code == "audit_cleanup_incomplete":
		return operationIncomplete
	case report.Code == "ok":
		return success
	case report.Config != "ok":
		return configurationExit(config.ErrorCategory(report.Config))
	case report.Roots != "bound":
		return configurationExit(config.ErrorCategory(report.Roots))
	case report.ActiveFiles != nil:
		active := report.ActiveFiles
		if active.ResidualObjects > 0 || active.UnknownPoststate > 0 || active.UncertainEffects > 0 {
			return operationIncomplete
		}
		if active.Checked > 0 && active.NativeEffects == 0 && active.AuditUnavailable == active.Checked {
			return temporarilyUnavailable
		}
		if active.Checked > 0 && active.Checked == active.Selected && active.DeniedWithoutEffect == active.Checked {
			return insufficientPrivilege
		}
	case report.Code == "unknown_root":
		return invalidArgument
	case report.Code == "missing_default_root":
		return notConfigured
	case report.Code == "unsupported":
		return notImplemented
	}
	return configurationExit(config.ErrorCategory(report.Code))
}

type checkReport struct {
	runtimecheck.Report
	Files          string                  `json:"files"`
	FilesAdmission *runtimecheck.Admission `json:"files_admission,omitempty"`
	FilesProbe     string                  `json:"files_probe"`
	ActiveFiles    *fsapp.FilesReport      `json:"active_files,omitempty"`
}

func writeCheckText(out io.Writer, report checkReport) error {
	_, err := fmt.Fprintf(out, "FlashGate check: %s\nBuild: %s %s (modified=%t), %s/%s\n"+
		"Mode: %s; configuration: %s; roots: %s\nIdentity: %s; backend: %s; audit: %s\nRevisions: %v; files: %s\n",
		report.Code, report.Build.Version, report.Build.Commit, report.Build.Modified, report.Build.OS, report.Build.Arch,
		report.Mode, report.Config, report.Roots, report.Identity, report.Backend, report.Audit, report.Revisions, report.Files)
	if err != nil {
		return err
	}
	if admission := report.FilesAdmission; admission != nil {
		if _, err := fmt.Fprintf(out, "Files authorization: %d allowed, %d denied, %d unchecked, probe=%s\n",
			admission.Allowed, admission.Denied, admission.Unchecked, report.FilesProbe); err != nil {
			return err
		}
	}
	if report.ActiveFiles == nil {
		return nil
	}
	files := report.ActiveFiles
	if _, err := fmt.Fprintf(out, "Active files: %d passed, %d checked, %d selected, %d detail rows omitted\n",
		files.Passed, files.Checked, files.Selected, files.Omitted); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Files safety: cleanup failures=%d, residual objects=%d, unknown poststate=%d, uncertain effects=%d\n",
		files.CleanupFailures, files.ResidualObjects, files.UnknownPoststate, files.UncertainEffects); err != nil {
		return err
	}
	for _, root := range files.Results {
		if _, err := fmt.Fprintf(out, "Root %d: %s, admission=%s, effect=%s, finalized=%t, written=%s, read=%s, verified=%t, cleanup=%s, poststate=%s\n",
			root.Position, root.Code, root.Admission, root.Effect, root.WriteFinalized, checkBytes(root.WrittenBytes),
			checkBytes(root.ReadBytes), root.Verified, root.Cleanup, root.Poststate); err != nil {
			return err
		}
	}
	return nil
}

func checkBytes(count *uint64) string {
	if count == nil {
		return "unknown"
	}
	return fmt.Sprint(*count)
}
