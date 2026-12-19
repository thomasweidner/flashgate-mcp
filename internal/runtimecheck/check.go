// Package runtimecheck executes typed diagnostics below the host adapters.
package runtimecheck

import (
	"context"
	"errors"
	"regexp"
	"slices"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/version"
)

type ComponentID string

type Observation struct {
	Support string
	Admission
	Probe string
}

type Admission struct {
	Allowed   int `json:"allowed"`
	Denied    int `json:"denied"`
	Unchecked int `json:"unchecked"`
}

// Component supplies effect-free observations and an optional active probe.
// A component's detail type stays with its domain and presentation adapter.
type Component struct {
	ID      ComponentID
	Binding execution.DiagnosticBinding
	Observe func(context.Context) Observation
	Probe   func(context.Context) ProbeResult
}

type ProbeResult struct {
	Code    string
	Checked bool
	Detail  any
}

type Composition struct {
	Binding    execution.DiagnosticBinding
	Components []Component
}

type Runtime struct {
	Role          config.Role
	Configuration func() (config.Config, error)
	Revisions     []string
	RootError     func(error) error
	Compose       func(*roots.Registry, config.Config, ComponentID) (Composition, func(), error)
}

type Build struct {
	Version  string `json:"version"`
	Commit   string `json:"commit"`
	Modified bool   `json:"modified"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
}

type Report struct {
	Build      Build                           `json:"build"`
	Mode       config.Role                     `json:"mode"`
	Code       string                          `json:"code"`
	Config     string                          `json:"configuration"`
	Roots      string                          `json:"roots"`
	Identity   string                          `json:"identity"`
	Backend    execution.BackendID             `json:"backend,omitempty"`
	Revisions  []string                        `json:"revisions"`
	Audit      string                          `json:"audit"`
	Components map[ComponentID]ComponentResult `json:"-"`
}

type ComponentResult struct {
	Observation
	Detail any
}

var publicVersion = regexp.MustCompile(`^[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}(?:[-+][0-9A-Za-z.+-]+)?$`)
var publicCommit = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func Run(ctx context.Context, active ComponentID, runtime Runtime) Report {
	info := version.Get()
	report := Report{
		Build: Build{Version: buildValue(info.Version, publicVersion), Commit: buildValue(info.Commit, publicCommit),
			Modified: info.Modified, OS: info.GOOS, Arch: info.GOARCH},
		Mode: runtime.Role, Revisions: slices.Clone(runtime.Revisions), Code: "ok",
		Config: "not_checked", Roots: "not_checked", Identity: "not_checked", Audit: "not_checked",
	}
	if runtime.Configuration == nil || runtime.RootError == nil || runtime.Compose == nil {
		report.Code = "unsupported"
		return report
	}
	cfg, err := runtime.Configuration()
	if err != nil {
		report.Config = safeError(err)
		report.Code = report.Config
		return report
	}
	if cfg.Role() != runtime.Role {
		report.Config = string(config.CategoryUnsupportedRuntime)
		report.Code = report.Config
		return report
	}
	report.Config = "ok"
	report.Audit = "disabled"
	if cfg.Audit().Enabled && cfg.Audit().Binding != "" {
		report.Audit = "configured"
	}
	var paths []string
	for _, root := range cfg.Files().Roots() {
		paths = append(paths, root.Path)
	}
	if report.Audit == "configured" {
		paths = append(paths, cfg.Audit().Path)
	}
	if err := config.CheckLocalStorage(paths...); err != nil {
		report.Roots = "root_not_allowed"
		report.Code = report.Roots
		return report
	}
	registry, err := roots.New(cfg)
	if err != nil {
		report.Roots = safeError(runtime.RootError(err))
		report.Code = report.Roots
		return report
	}
	report.Roots = "bound"
	composition, stop, err := runtime.Compose(registry, cfg, active)
	if stop != nil {
		defer stop()
	}
	if err != nil {
		report.Code = safeError(err)
		if report.Code != string(config.CategoryInvalidProfile) {
			report.Identity = report.Code
		}
		return report
	}
	if composition.Binding.Backend() == "" {
		report.Code, report.Identity = "unsupported", "unsupported"
		return report
	}
	seen := make(map[ComponentID]bool, len(composition.Components))
	for _, component := range composition.Components {
		if component.ID == "" || seen[component.ID] || component.Observe == nil || !composition.Binding.Matches(component.Binding) {
			report.Code, report.Identity = "startup_failed", "startup_failed"
			return report
		}
		seen[component.ID] = true
	}
	report.Backend = composition.Binding.Backend()
	report.Identity = "bound"
	if active != "" {
		report.Code = "unsupported"
	}
	report.Components = make(map[ComponentID]ComponentResult, len(composition.Components))
	for _, component := range composition.Components {
		result := ComponentResult{Observation: component.Observe(ctx)}
		result.Probe = "not_checked"
		if component.ID == active && component.Probe != nil && result.Support == "supported" {
			probe := component.Probe(ctx)
			report.Code, result.Detail = probe.Code, probe.Detail
			if probe.Checked {
				result.Probe = "checked"
			}
		}
		report.Components[component.ID] = result
	}
	return report
}

func safeError(err error) string {
	if category, ok := config.CategoryOf(err); ok {
		return string(category)
	}
	if errors.Is(err, execution.ErrUnsupported) {
		return "unsupported"
	}
	return string(config.CategoryStartupFailed)
}

func buildValue(value string, pattern *regexp.Regexp) string {
	if len(value) <= 64 && pattern.MatchString(value) {
		return value
	}
	return "unknown"
}
