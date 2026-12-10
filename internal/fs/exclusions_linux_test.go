package fs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func TestExclusionUnsupportedLinuxMount(t *testing.T) {
	t.Parallel()
	// procfs is a different mount with non-ordinary directory semantics.
	// Even an accessible directory there cannot establish an ext root proof.
	if _, err := nativeExclusionDirectory("/proc"); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("unproved mount was accepted: %v", err)
	}
}

func TestExclusionLinuxRequiresAnAbsoluteExistingDirectory(t *testing.T) {
	t.Parallel()

	if _, err := nativeExclusionDirectory("relative"); !errors.Is(err, os.ErrPermission) {
		t.Errorf("relative directory proof = %v", err)
	}
	if _, err := nativeExclusionDirectory(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing directory proof = %v", err)
	}
}

func TestLinuxExclusionRejectsAReboundConfiguredRootAlias(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	first, second := filepath.Join(parent, "first"), filepath.Join(parent, "second")
	for _, root := range []string{first, second} {
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(parent, "current")
	if err := os.Symlink("first", alias); err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuardWithPolicy(alias, security.Policy{FollowSymlinks: true})
	if err != nil {
		t.Fatal(err)
	}
	checks := newExclusionChecks()
	if _, err := checks.rootRoute(guard); err != nil {
		t.Fatalf("initial root alias could not be proved: %v", err)
	}
	if err := os.Rename(alias, filepath.Join(parent, "retained")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("second", alias); err != nil {
		t.Fatal(err)
	}
	checks = newExclusionChecks()
	if route, err := checks.rootRoute(guard); !errors.Is(err, security.ErrConfigurationAccess) || len(route.names) != 0 {
		t.Fatalf("rebound root alias returned %v, %v", route, err)
	}
}

func TestLinuxExclusionRefusesAnUnrepresentableNativeRootName(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "native-name-"+string([]byte{0xff}))
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	checks := newExclusionChecks()
	if route, err := checks.rootRoute(guard); !errors.Is(err, os.ErrPermission) || len(route.names) != 0 {
		t.Fatalf("unrepresentable root name returned %v, %v", route, err)
	}
}

func TestLinuxExclusionRequiresProofOfTheRootMount(t *testing.T) {
	t.Parallel()

	guard, err := security.NewPathGuard("/proc")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("procfs is not mounted")
	}
	if err != nil {
		t.Fatal(err)
	}
	checks := newExclusionChecks()
	if route, err := checks.rootRoute(guard); !errors.Is(err, os.ErrPermission) || len(route.names) != 0 {
		t.Fatalf("an unproved root mount returned %v, %v", route, err)
	}
}

func TestLinuxExclusionRequiresProofOfEveryExistingParent(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	refuseLinuxFixtureRead(t, parent, 0o300, 0o700)
	path := filepath.Join(parent, "future")
	checks := newExclusionChecks()
	if route, err := checks.route(path); !errors.Is(err, os.ErrPermission) || len(route.names) != 0 {
		t.Fatalf("route below an unreadable parent returned %v, %v", route, err)
	}
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	checks = newExclusionChecks()
	if route, err := checks.route(path); err != nil || len(route.names) == 0 || route.names[len(route.names)-1] != "future" {
		t.Fatalf("route after proof recovery = %v, %v", route, err)
	}
}
