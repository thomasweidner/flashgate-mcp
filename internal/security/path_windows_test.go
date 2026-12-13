//go:build windows

package security

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestWindowsPolicyComponentMetadata(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dir := filepath.Join(root, "directory")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "ordinary.txt")
	writeSecurityTestFile(t, file, "content")
	guard := mustNewPathGuard(t, root)
	for _, path := range []string{dir, file} {
		metadata, err := readPolicyComponent(path, Policy{})
		if err != nil {
			t.Fatal(err)
		}
		if metadata.IsDir() != (path == dir) {
			t.Fatalf("unexpected component type for %s: %v", filepath.Base(path), metadata.Mode())
		}
		if err := guard.validatePathChain(path, 0); err != nil {
			t.Fatalf("ordinary component was not traversable: %v", err)
		}
	}
	if err := guard.validatePathChain(filepath.Join(file, "child"), 0); !errors.Is(err, ErrRootNotDirectory) {
		t.Fatalf("regular file was accepted as an ancestor: %v", err)
	}
	missing := filepath.Join(dir, "absent.txt")
	if err := guard.validatePathChain(missing, 0); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing component did not preserve the absence error: %v", err)
	}
	if metadata, err := readPolicyComponent(missing, Policy{}); metadata != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("metadata for an absent component = %v, %v", metadata, err)
	}

	name, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		t.Fatal(err)
	}
	attributes, err := syscall.GetFileAttributes(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetFileAttributes(name, attributes|syscall.FILE_ATTRIBUTE_HIDDEN); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.SetFileAttributes(name, attributes); err != nil {
			t.Error(err)
		}
	})
	if err := guard.validatePathChain(file, 0); !errors.Is(err, ErrHiddenPathDenied) {
		t.Fatalf("fresh component check missed the hidden-attribute change: %v", err)
	}
	if _, err := readPolicyComponent(file, Policy{AllowHiddenFiles: true}); err != nil {
		t.Fatalf("explicit hidden-file policy could not inspect the same file: %v", err)
	}
}

func BenchmarkWindowsPolicyComponentMetadata(b *testing.B) {
	path := filepath.Join(b.TempDir(), "ordinary.txt")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		b.Fatal(err)
	}
	policy := Policy{}
	b.Run("separate-observations", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := validatePathMetadata(path, policy); err != nil {
				b.Fatal(err)
			}
			if _, err := os.Lstat(path); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("one-observation", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := readPolicyComponent(path, policy); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestWindowsCapturedLinkComponentObservesCurrentType(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "entry")
	writeSecurityTestFile(t, path, "content")
	check := func(wantDirectory bool) {
		t.Helper()
		expected, err := PathEntryIdentity(path)
		if err != nil {
			t.Fatal(err)
		}
		component, err := captureLinkComponent(path)
		if err != nil || component.link != nil || component.isDir != wantDirectory ||
			component.isDir != expected.IsDir() {
			t.Fatalf("capture did not match current ordinary type: %+v, %v", component, err)
		}
	}
	check(false)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := captureLinkComponent(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing component did not preserve the absence error: %v", err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	check(true)
}

func TestWindowsPreparedRootResolutionReobservesPath(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	path := filepath.Join(parent, "Directory")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	guard := mustNewPathGuard(t, path)
	resolvers := []struct {
		name    string
		resolve func() (string, error)
	}{
		{"prepared", guard.resolveRoot},
		{"normalized by resolver", prepareRootResolver(path + string(filepath.Separator) + ".")},
	}
	for _, resolver := range resolvers {
		resolved, err := resolver.resolve()
		if err != nil || resolved != guard.EffectiveRoot() {
			t.Fatalf("%s resolution did not match the root: %q, %v", resolver.name, resolved, err)
		}
	}
	if err := os.Rename(path, filepath.Join(parent, "Moved")); err != nil {
		t.Fatal(err)
	}
	for _, resolver := range resolvers {
		if _, err := resolver.resolve(); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s resolution lost track of the missing root: %v", resolver.name, err)
		}
	}
}

func TestResolveExistingRejectsWindowsHiddenAttributeByDefault(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "hidden.txt")
	writeSecurityTestFile(t, path, "hidden")
	setHiddenAttributeOrSkip(t, path)

	guard := mustNewPathGuard(t, root)

	_, err := guard.ResolveExisting("hidden.txt")

	if !errors.Is(err, ErrHiddenPathDenied) {
		t.Fatalf("expected ErrHiddenPathDenied, got %v", err)
	}
}

func TestWindowsExclusionVolumeRefusesUnboundLocalDirectories(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "directory")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, path string
		want       error
	}{
		{"existing directory is not a volume root", path, os.ErrPermission},
		{"directory is absent", filepath.Join(root, "missing"), os.ErrNotExist},
	} {
		t.Run(test.name, func(t *testing.T) {
			volume, err := WindowsExclusionVolume(test.path)
			if volume != "" || !errors.Is(err, test.want) {
				t.Fatalf("unbound directory returned a volume authority: %q, %v", volume, err)
			}
		})
	}
	if entries, err := os.ReadDir(path); err != nil || len(entries) != 0 {
		t.Fatalf("volume verification altered its directory operand: %v, %v", entries, err)
	}
}

func TestWindowsNativeNameAndLinkProofRefuseUnusableOperands(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	const original = "Fixture.TxT"
	path := filepath.Join(root, original)
	writeSecurityTestFile(t, path, "retained")
	lookup := path
	if folds, err := WindowsExclusionCase(root); err == nil && folds {
		lookup = filepath.Join(root, strings.ToLower(original))
	}
	if actual, err := WindowsExclusionName(lookup); err != nil || actual != original {
		t.Fatalf("native enumeration did not retain the stored name: %q, %v", actual, err)
	}
	for _, operand := range []string{filepath.Join(root, "missing.txt"), path + "\x00"} {
		if name, err := WindowsExclusionName(operand); name != "" || err == nil {
			t.Fatalf("unusable operand returned native name proof: %q, %v", name, err)
		}
		if target, err := nativeLinkTarget(operand); target != "" || !errors.Is(err, ErrReparsePointDenied) {
			t.Fatalf("unusable operand returned link target proof: %q, %v", target, err)
		}
	}
	if target, err := nativeLinkTarget(path); target != "" || !errors.Is(err, ErrReparsePointDenied) {
		t.Fatalf("ordinary file returned native link proof: %q, %v", target, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "retained" {
		t.Fatalf("native metadata checks changed the fixture: %v", err)
	}
}

func TestResolveRejectsWindowsRootedAndVolumeRelativeOperands(t *testing.T) {
	guard, err := NewPathGuardWithPolicy(t.TempDir(), Policy{AllowUNCPaths: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{`C:relative.txt`, `c:\absolute.txt`, `\rooted.txt`, `\\server\share\file.txt`, `\\?\C:\absolute.txt`} {
		if _, err := guard.ResolveForCreate(path); !errors.Is(err, ErrAbsolutePath) {
			t.Errorf("expected absolute-path denial for %q, got %v", path, err)
		}
	}
}

func TestResolveExistingAllowsWindowsHiddenAttributeWhenConfigured(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "hidden.txt")
	writeSecurityTestFile(t, path, "hidden")
	setHiddenAttributeOrSkip(t, path)

	guard := mustNewPathGuardWithPolicy(t, root, Policy{AllowHiddenFiles: true})

	_, err := guard.ResolveExisting("hidden.txt")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestNewPathGuardAcceptsWindowsRootCaseVariant(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	caseVariant := strings.ToUpper(root)
	guard, err := NewPathGuard(caseVariant)
	if err != nil {
		t.Fatalf("expected case-variant root to be accepted, got %v", err)
	}
	if !strings.EqualFold(guard.Root(), filepath.Clean(root)) {
		t.Fatalf("expected equivalent Windows root, got %q and %q", guard.Root(), root)
	}
}

func TestNewPathGuardAppliesWindowsHiddenPolicyToTheRoot(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "local-root")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	attributes, err := syscall.GetFileAttributes(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetFileAttributes(name, attributes|syscall.FILE_ATTRIBUTE_HIDDEN); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.SetFileAttributes(name, attributes); err != nil {
			t.Error(err)
		}
	})
	if guard, err := NewPathGuard(root); guard != nil || !errors.Is(err, ErrHiddenPathDenied) {
		t.Fatalf("default policy admitted a Windows hidden root: %v", err)
	}
	guard, err := NewPathGuardWithPolicy(root, Policy{AllowHiddenFiles: true})
	if err != nil || guard.Root() != root {
		t.Fatalf("explicit hidden-root policy could not bind: %v", err)
	}
}

func TestNewPathGuardRejectsWindowsJunctionRoot(t *testing.T) {
	t.Parallel()

	target := t.TempDir()
	junction := filepath.Join(t.TempDir(), "junction-root")
	if output, err := exec.Command("cmd", "/c", "mklink", "/J", junction, target).CombinedOutput(); err != nil {
		t.Skipf("junction creation is not available: %v (%s)", err, output)
	}

	_, err := NewPathGuardWithPolicy(junction, Policy{FollowSymlinks: true})
	if !errors.Is(err, ErrReparsePointDenied) {
		t.Fatalf("expected ErrReparsePointDenied, got %v", err)
	}
}

func TestWindowsExclusionProbeDistinguishesTheVolumeRootFromAChild(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	drive := filepath.VolumeName(root) + string(filepath.Separator)
	volume, err := WindowsExclusionVolume(drive)
	if err != nil || !strings.HasPrefix(volume, `\\?\VOLUME{`) {
		t.Fatalf("excluded-path volume identity = %q, %v", volume, err)
	}
	if name, err := WindowsExclusionVolume(root); !errors.Is(err, os.ErrPermission) || name != "" {
		t.Fatalf("the child directory was identified as a volume: %q, %v", name, err)
	}
	if mode, err := WindowsExclusionCase("relative"); !errors.Is(err, os.ErrPermission) || mode {
		t.Fatalf("relative directory case proof = %t, %v", mode, err)
	}
	if _, err := WindowsExclusionName(filepath.Join(root, "bad\x00name")); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("unrepresentable name reached the native lookup: %v", err)
	}
}

func TestResolveForCreateChecksNativeHiddenExistingLeaf(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	name := "fixture.txt"
	path := filepath.Join(root, name)
	writeSecurityTestFile(t, path, "unchanged")
	setHiddenAttributeOrSkip(t, path)
	if resolved, err := mustNewPathGuard(t, root).ResolveForCreate(name); !errors.Is(err, ErrHiddenPathDenied) {
		t.Fatalf("native hidden leaf resolved for creation: %v, %v", resolved, err)
	}
	allowed := mustNewPathGuardWithPolicy(t, root, Policy{AllowHiddenFiles: true})
	if resolved, err := allowed.ResolveForCreate(name); err != nil || resolved.String() != path {
		t.Fatalf("allowed native hidden leaf = %v, %v", resolved, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "unchanged" {
		t.Fatalf("resolution changed the native hidden leaf: %v", err)
	}
}

func TestWindowsAuditLinkCountRequiresTheCapturedFile(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path, previous := filepath.Join(root, "file.txt"), filepath.Join(root, "previous.txt")
	writeSecurityTestFile(t, path, "before")
	info, err := PathIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, previous); err != nil {
		t.Fatal(err)
	}
	if multiple, err := multipleLinks(path, info); multiple || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link count for absent entry = %t, %v", multiple, err)
	}
	writeSecurityTestFile(t, path, "after")
	if multiple, err := multipleLinks(path, info); multiple || !errors.Is(err, ErrAuditPath) {
		t.Fatalf("link count for replacement entry = %t, %v", multiple, err)
	}
	current, err := PathIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	if multiple, err := multipleLinks(path, current); multiple || err != nil {
		t.Fatalf("link count for the confirmed entry = %t, %v", multiple, err)
	}
}

func TestWindowsMetadataProbesRefuseUnrepresentableNames(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "fixture.txt")
	writeSecurityTestFile(t, path, "bound fixture")
	info, err := PathIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	invalid := path + "\x00suffix"
	for _, test := range []struct {
		name string
		call func() error
	}{
		{"path identity", func() error {
			_, err := PathIdentity(invalid)
			return err
		}},
		{"entry identity", func() error {
			_, err := PathEntryIdentity(invalid)
			return err
		}},
		{"case classification", func() error {
			_, err := WindowsExclusionCase(invalid)
			return err
		}},
		{"link count", func() error {
			_, err := multipleLinks(invalid, info)
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); !errors.Is(err, syscall.EINVAL) {
				t.Fatalf("unrepresentable name returned %v", err)
			}
		})
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "bound fixture" {
		t.Fatalf("native metadata probes changed the fixture: %v", err)
	}
}

func TestWindowsEffectivePathHonorsTheResolutionBudget(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	volume := filepath.VolumeName(root) + string(filepath.Separator)
	if actual, err := evalEffectivePath(volume); err != nil || !strings.EqualFold(actual, volume) {
		t.Fatalf("native volume root = %q, %v", actual, err)
	}
	path := filepath.Join(root, "regular.txt")
	writeSecurityTestFile(t, path, "bound data")
	if resolved, err := evalEffectivePathDepth(path, 255); err != nil || !strings.EqualFold(resolved, path) {
		t.Fatalf("bound regular file = %q, %v", resolved, err)
	}
	if resolved, err := evalEffectivePathDepth(path, 256); err == nil || resolved != "" {
		t.Fatalf("out-of-budget path resolution = %q, %v", resolved, err)
	}
	if resolved, err := evalEffectivePath(filepath.Join(path, "child")); !errors.Is(err, ErrRootNotDirectory) || resolved != "" {
		t.Fatalf("regular file as a native ancestor = %q, %v", resolved, err)
	}
}

func setHiddenAttributeOrSkip(t *testing.T, path string) {
	t.Helper()

	pointer, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatalf("failed to encode path: %v", err)
	}

	attributes, err := syscall.GetFileAttributes(pointer)
	if err != nil {
		t.Skipf("failed to read file attributes: %v", err)
	}

	if err := syscall.SetFileAttributes(pointer, attributes|fileAttributeHidden); err != nil {
		t.Skipf("failed to set hidden attribute: %v", err)
	}
}
