package runtimecheck

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/roots"
	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

func TestSharedCoreChecksAdapterFailuresAndCancellation(t *testing.T) {
	source := filepath.Join(t.TempDir(), "check.toml")
	testconfig.Write(t, source, fmt.Appendf(nil, "[files]\ndefault_root_id = 'first'\nfirst.path = %q\n", t.TempDir()))
	cfg, err := config.Load(config.Source{Role: config.Direct, Path: source, LocalStorageOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	valid := Runtime{Role: config.Direct, Configuration: func() (config.Config, error) { return cfg, nil },
		RootError: func(err error) error { t.Fatalf("root binding failed: %v", err); return err },
		Compose: func(*roots.Registry, config.Config, ComponentID) (Composition, func(), error) {
			return Composition{}, nil, nil
		}}
	for _, test := range []struct {
		name, code, identity string
		change               func(*Runtime)
	}{
		{"missing composition", "unsupported", "not_checked", func(r *Runtime) { r.Compose = nil }},
		{"mismatched role", "unsupported_runtime", "not_checked", func(r *Runtime) { r.Role = config.SystemService }},
		{"absent backend", "unsupported", "unsupported", func(*Runtime) {}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := valid
			test.change(&r)
			report := Run(t.Context(), "fixture", r)
			if report.Code != test.code || report.Identity != test.identity || len(report.Components) != 0 {
				t.Fatalf("incorrect adapter admission: %+v", report)
			}
		})
	}
	for _, test := range []struct {
		cause          error
		code, identity string
	}{
		{execution.ErrUnsupported, "unsupported", "unsupported"},
		{errors.New("private native detail"), "startup_failed", "startup_failed"},
		{config.NewError(config.CategoryInvalidProfile, errors.New("private native detail")), "invalid_profile", "not_checked"},
	} {
		r := valid
		stopped := false
		r.Compose = func(*roots.Registry, config.Config, ComponentID) (Composition, func(), error) {
			return Composition{}, func() { stopped = true }, test.cause
		}
		report := Run(t.Context(), "fixture", r)
		if !stopped || report.Code != test.code || report.Identity != test.identity || report.Config != "ok" || report.Roots != "bound" ||
			len(report.Components) != 0 || strings.Contains(fmt.Sprint(report), "private native detail") {
			t.Fatalf("incorrect failed composition result: %+v, stopped=%t", report, stopped)
		}
	}
}
