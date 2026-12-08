package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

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

func runCheckCLI(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 1 && args[0] == "--help" {
		if _, err := io.WriteString(stdout, checkHelp); err != nil {
			return 1, err
		}
		return 0, nil
	}
	options, err := parseCheckOptions(args)
	if err != nil {
		return 2, err
	}
	common := runtimecheck.Run(ctx, options.active, runtimecheck.Runtime{
		Role: config.Direct,
		Configuration: func() (config.Config, error) {
			return config.Load(config.Source{Role: config.Direct, Path: options.configPath, LocalStorageOnly: true})
		},
		Revisions: revision.ProductionPolicy().Supported(), RootError: categorizeRootError,
		Compose: func(registry *roots.Registry, cfg config.Config, active runtimecheck.ComponentID) (runtimecheck.Composition, func(), error) {
			var selection *fsapp.FilesSelection
			if active == fsapp.FilesDiagnostic {
				selection = &options.FilesSelection
			}
			application, audit, err := createRuntimeApplication(registry, cfg, serverOptionsFromConfig(cfg, stderr).Diagnostics, selection != nil)
			if err != nil {
				return runtimecheck.Composition{}, audit.stop, err
			}
			files, err := application.DiagnosticFiles(cfg.Files().DefaultID(), selection)
			if err == nil && audit.start != nil {
				audit.start()
			}
			return runtimecheck.Composition{Binding: files.Binding, Components: []runtimecheck.Component{files}}, audit.stop, err
		},
	})
	report := checkReport{Report: common, Files: "not_checked", FilesProbe: "not_checked"}
	if files, ok := common.Components[fsapp.FilesDiagnostic]; ok {
		report.Files, report.FilesAdmission, report.FilesProbe = files.Support, &files.Admission, files.Probe
		report.ActiveFiles, _ = files.Detail.(*fsapp.FilesReport)
	}
	if options.asJSON {
		err = json.NewEncoder(stdout).Encode(report)
	} else {
		err = writeCheckText(stdout, report)
	}
	if err != nil {
		return 1, err
	}
	if report.Config != "ok" || report.Roots != "bound" {
		return 3, nil
	}
	if report.Code != "ok" {
		return 1, nil
	}
	return 0, nil
}

type checkOptions struct {
	fsapp.FilesSelection
	active     runtimecheck.ComponentID
	configPath string
	asJSON     bool
}

func parseCheckOptions(args []string) (checkOptions, error) {
	var options checkOptions
	invalid := fmt.Errorf("%w: invalid check options\nUse check --help for usage.", errInvalidCLIArguments)
	seen := make(map[string]bool)
	for len(args) > 0 {
		option := args[0]
		args = args[1:]
		if seen[option] {
			return options, invalid
		}
		seen[option] = true
		switch option {
		case "--json":
			options.asJSON = true
		case "--all_roots":
			options.AllRoots = true
		case "--active", "--root", "--config":
			if len(args) == 0 || !setCheckValue(&options, option, args[0]) {
				return options, invalid
			}
			args = args[1:]
		default:
			return options, invalid
		}
	}
	if options.active == "" && (options.Root != "" || options.AllRoots) {
		return options, invalid
	}
	return options, nil
}

func setCheckValue(options *checkOptions, name, value string) bool {
	switch name {
	case "--active":
		if fsapp.FilesDiagnostic == runtimecheck.ComponentID(value) {
			options.active = fsapp.FilesDiagnostic
			return true
		}
	case "--root":
		options.Root = config.RootID(value)
		return options.Root.Valid()
	case "--config":
		options.configPath = value
		return filepath.IsAbs(value)
	}
	return false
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
