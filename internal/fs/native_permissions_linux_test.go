package fs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func TestLinuxUnreadableDirectoryWithholdsEntriesAndEffects(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "directory")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(path, "child.txt")
	writeTestFile(t, child, "retained")
	files := mustNewLocalFileSystem(t, root)
	refuseLinuxFixtureRead(t, path, 0o300, 0o700)

	admit := func() error {
		t.Error("operation reached admission without a readable directory")
		return nil
	}
	if entries, err := files.List("directory", admit); entries != nil || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("listing an unreadable directory = %v, %v", entries, err)
	}
	for _, recursive := range []bool{false, true} {
		if err := files.Delete("directory", recursive, admit); !errors.Is(err, os.ErrPermission) {
			t.Errorf("deleting an unreadable directory (recursive = %t) = %v", recursive, err)
		}
	}
	if err := files.Move("directory", "moved", false, admit); !errors.Is(err, os.ErrPermission) {
		t.Errorf("moving an unreadable directory = %v", err)
	}
	if got := readTestFile(t, child); got != "retained" {
		t.Fatalf("refused directory operations changed the child to %q", got)
	}
	if _, err := os.Lstat(filepath.Join(root, "moved")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused move created a destination: %v", err)
	}
}

func TestLinuxUnreadableSourceWithholdsContentAndPreservesDestination(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
	writeTestFile(t, source, "source")
	writeTestFile(t, destination, "retained")
	files := mustNewLocalFileSystem(t, root)
	refuseLinuxFixtureRead(t, source, 0o200, 0o600)

	admit := func() error {
		t.Error("operation reached admission without a readable source")
		return nil
	}
	content, read, err := files.ReadMeasured("source.txt", 64, admit)
	if content != nil || read != nil || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("read from unreadable source = %q, %v, %v", content, read, err)
	}
	observed, err := files.CopyMeasured("source.txt", "destination.txt", true, admit)
	if observed.Read != nil || observed.Written != nil || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("copy from unreadable source = %+v, %v", observed, err)
	}
	if got := readTestFile(t, destination); got != "retained" {
		t.Fatalf("refused copy changed the destination to %q", got)
	}
}

func refuseLinuxFixtureRead(t *testing.T, path string, restricted, original os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, restricted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, original); err != nil {
			t.Error(err)
		}
	})
	file, err := os.Open(path)
	if err == nil {
		_ = file.Close()
		if os.Geteuid() == 0 {
			t.Skip("privileged test process can read the restricted fixture")
		}
		t.Fatal("reading the fixture succeeded despite its restricted mode")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("could not establish the fixture's native read failure: %v", err)
	}
}

func TestLinuxUnsearchableDirectoryWithholdsPartialResults(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "directory")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(path, "child.txt")
	writeTestFile(t, child, "retained")
	files := mustNewLocalFileSystem(t, root)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0o700); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.Stat(child); err == nil && os.Geteuid() == 0 {
		t.Skip("privileged test process can search the restricted directory")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("fixture did not establish the native lookup denial: %v", err)
	}
	if entries, err := files.List("directory"); entries != nil || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("list without entry lookup permission = %v, %v", entries, err)
	}
	admit := func() error {
		t.Error("tree effect reached admission without bound child metadata")
		return nil
	}
	for _, action := range []struct {
		name string
		run  func() error
	}{
		{"delete", func() error { return files.Delete("directory", true, admit) }},
		{"move", func() error { return files.Move("directory", "moved", false, admit) }},
	} {
		if err := action.run(); !errors.Is(err, security.ErrConfigurationAccess) {
			t.Errorf("%s without child metadata = %v", action.name, err)
		}
	}
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if entries, err := files.List("directory"); err != nil || len(entries) != 1 || entries[0].Name != "child.txt" {
		t.Fatalf("list after lookup permission returns = %v, %v", entries, err)
	}
	if got := readTestFile(t, child); got != "retained" {
		t.Fatalf("refused tree effects changed the child to %q", got)
	}
	if _, err := os.Lstat(filepath.Join(root, "moved")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused move created a destination: %v", err)
	}
}

func TestLinuxTreeScanRequiresSearchPermissionBeforeDescending(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	child := filepath.Join(blocked, "child")
	if err := os.MkdirAll(child, 0o700); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(child, "file.txt")
	writeTestFile(t, data, "retained")
	files := mustNewLocalFileSystem(t, root)
	if err := os.Chmod(blocked, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(blocked, 0o700); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.Stat(child); err == nil && os.Geteuid() == 0 {
		t.Skip("privileged test process can search the restricted directory")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("fixture did not establish the native lookup denial: %v", err)
	}
	var visited []string
	visit := func(path string, _ os.DirEntry) error {
		visited = append(visited, path)
		return nil
	}
	if err := files.scanTreeWithMeter(child, 8, visit, nil); !errors.Is(err, os.ErrPermission) || len(visited) != 0 {
		t.Fatalf("scan rooted below an unsearchable parent = %v, visits = %v", err, visited)
	}
	if err := files.scanTreeWithMeter(blocked, 8, visit, nil); !errors.Is(err, security.ErrConfigurationAccess) ||
		len(visited) != 1 || visited[0] != child {
		t.Fatalf("scan of an unsearchable parent = %v, visits = %v", err, visited)
	}
	if err := os.Chmod(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	if contents := readTestFile(t, data); contents != "retained" {
		t.Fatalf("scan changed nested data: %q", contents)
	}
}

func TestLinuxConfigProofFailureDeniesUnrelatedFileEffects(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "fixture.txt")
	writeTestFile(t, path, "retained")
	configDirectory := t.TempDir()
	source := filepath.Join(configDirectory, "active.toml")
	writeTestFile(t, source, "configuration fixture")
	info, err := security.PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := bindTestConfigProtection(guard, source, info)
	if err != nil {
		t.Fatal(err)
	}
	files := mustProtectedFileSystem(t, binding, DefaultLimits())
	if err := os.Chmod(configDirectory, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(configDirectory, 0o700); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.Stat(source); err == nil && os.Geteuid() == 0 {
		t.Skip("privileged test process can search the restricted configuration directory")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("fixture did not establish the native configuration lookup failure: %v", err)
	}
	admit := func() error {
		t.Error("operation admitted an effect without a configuration proof")
		return nil
	}
	content, read, err := files.ReadMeasured("fixture.txt", 64, admit)
	if content != nil || read != nil || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("read with unavailable configuration proof = %q, %v, %v", content, read, err)
	}
	if err := files.Write("fixture.txt", []byte("unexpected"), true, admit); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("overwrite with unavailable configuration proof = %v", err)
	}
	if err := os.Chmod(configDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if content, err := files.Read("fixture.txt", 64); string(content) != "retained" || err != nil {
		t.Fatalf("read after configuration proof returns = %q, %v", content, err)
	}
}

func TestLinuxUnreadableRootDoesNotPublishANativeBackend(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "fixture.txt"), "retained")
	refuseLinuxFixtureRead(t, root, 0o300, 0o700)
	if backend, err := NewLocalFileSystem(root); backend != nil || err == nil {
		t.Fatalf("unreadable root returned a backend or no error: %v, %v", backend != nil, err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	files := mustNewLocalFileSystem(t, root)
	if content, err := files.Read("fixture.txt", 64); string(content) != "retained" || err != nil {
		t.Fatalf("read after the root is available = %q, %v", content, err)
	}
}

func TestLinuxNamespaceDenialAfterAdmissionPreservesEntries(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("privileged test process can write to a read-only directory")
	}
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(parent, "source.txt")
	writeTestFile(t, source, "retained")
	files := mustNewLocalFileSystem(t, root)
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(parent, 0o700); err != nil {
			t.Error(err)
		}
	})
	for _, test := range []struct {
		name string
		run  func(func() error) error
	}{
		{"mkdir", func(admit func() error) error {
			created, err := files.Mkdir("parent/created", admit)
			if created {
				t.Error("failed mkdir reported an effect")
			}
			return err
		}},
		{"delete", func(admit func() error) error { return files.Delete("parent/source.txt", false, admit) }},
		{"move", func(admit func() error) error {
			return files.Move("parent/source.txt", "parent/moved.txt", false, admit)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			err := test.run(func() error { calls++; return nil })
			if !errors.Is(err, os.ErrPermission) || calls != 1 {
				t.Fatalf("native namespace refusal = %v, admission calls = %d", err, calls)
			}
			if contents := readTestFile(t, source); contents != "retained" {
				t.Fatalf("native refusal changed the source: %q", contents)
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 1 || entries[0].Name() != "source.txt" {
				t.Fatalf("native refusal changed the directory: %v, %v", entries, err)
			}
		})
	}
}
