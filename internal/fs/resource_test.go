package fs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func TestContentResourceBounds(t *testing.T) {
	for _, dim := range []string{"file", "write", "scan"} {
		t.Run(dim, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "source"), "12345")
			l := DefaultLimits()
			switch dim {
			case "file":
				l.MaxFileSize = 4
			case "write":
				l.MaxWriteSize = 4
			case "scan":
				l.MaxScanSize = 4
			}
			f := mustNewLocalFileSystemWithLimits(t, root, l)
			if err := f.Copy("source", "copy", false); !errors.Is(err, ErrLimitExceeded) {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(root, "copy")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("copy denial wrote target")
			}
			if dim != "scan" {
				if err := f.Write("write", []byte("12345"), false); !errors.Is(err, ErrLimitExceeded) {
					t.Fatal(err)
				}
			}
			if dim != "write" {
				if _, err := f.Read("source", 100); !errors.Is(err, ErrFileTooLarge) {
					t.Fatal(err)
				}
			}
			writeTestFile(t, filepath.Join(root, "source"), "1234")
			if err := f.Copy("source", "exact", false); err != nil {
				t.Fatal(err)
			}
			if dim != "write" {
				if data, err := f.Read("source", 4); err != nil || string(data) != "1234" {
					t.Fatal(string(data), err)
				}
			}
		})
	}
}

func TestScansChargeFilteredNamesAndPreflightTrees(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".hidden"), "content is not scanned")
	l := DefaultLimits()
	l.MaxScanSize = int64(len(".hidden"))
	f := mustNewLocalFileSystemWithLimits(t, root, l)
	if entries, err := f.List("."); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	l.MaxScanSize--
	f = mustNewLocalFileSystemWithLimits(t, root, l)
	if _, err := f.List("."); !errors.Is(err, ErrLimitExceeded) {
		t.Fatal("filtered name not charged", err)
	}
	if err := os.Mkdir(filepath.Join(root, "tree"), 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "tree", "longname"), "x")
	for _, operation := range []string{"delete", "move"} {
		var err error
		if operation == "delete" {
			err = f.Delete("tree", true)
		} else {
			err = f.Move("tree", "moved", false)
		}
		if !errors.Is(err, ErrLimitExceeded) {
			t.Fatal(operation, err)
		}
		if _, err := os.Stat(filepath.Join(root, "tree", "longname")); err != nil {
			t.Fatal("tree changed on denial", err)
		}
	}
	l.MaxScanSize = 8
	f = mustNewLocalFileSystemWithLimits(t, root, l)
	if err := f.Delete("tree", true); err != nil {
		t.Fatal("exact tree scan", err)
	}
}

func TestRootConstructorLimitBinding(t *testing.T) {
	if _, err := NewProtectedRootFileSystems(nil, []Limits{DefaultLimits()}); err == nil {
		t.Fatal("binding mismatch")
	}
	l := DefaultLimits()
	l.MaxTempSize = 0
	if _, err := NewProtectedRootFileSystems(nil, []Limits{l}); err == nil {
		t.Fatal("invalid limit binding")
	}
}

func TestEffectAdmissionPrecedesMutations(t *testing.T) {
	for _, name := range []string{"write", "copy", "move", "delete", "mkdir"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "source"), "safe")
			f := mustNewLocalFileSystem(t, root)
			calls := 0
			deny := func() error { calls++; return ErrLimitExceeded }
			var err error
			switch name {
			case "write":
				err = f.Write("target", []byte("new"), false, deny)
			case "copy":
				err = f.Copy("source", "target", false, deny)
			case "move":
				err = f.Move("source", "target", false, deny)
			case "delete":
				err = f.Delete("source", false, deny)
			case "mkdir":
				_, err = f.Mkdir("parent/target", deny)
			}
			if !errors.Is(err, ErrLimitExceeded) || calls != 1 {
				t.Fatal(name, calls, err)
			}
			data, err := os.ReadFile(filepath.Join(root, "source"))
			if err != nil || string(data) != "safe" {
				t.Fatal("denial changed source")
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 {
				t.Fatal("denial created effects")
			}
			if err := f.Write("../escape", []byte("new"), false, deny); err == nil || calls != 1 {
				t.Fatal("admission before path validation")
			}
		})
	}
	if admitEffect([]func() error{nil, nil}) == nil {
		t.Fatal("multiple admissions")
	}
}

func TestDirectoryListAdmissionAndMissingOperands(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "regular"), "fixture")
	f := mustNewLocalFileSystem(t, root)
	calls := 0
	refuse := func() error {
		calls++
		return ErrLimitExceeded
	}
	if entries, err := f.List(".", refuse); entries != nil || !errors.Is(err, ErrLimitExceeded) || calls != 1 {
		t.Fatalf("denied directory result = %v, %v, admission calls = %d", entries, err, calls)
	}
	if entries, err := f.List("regular", refuse); entries != nil || !errors.Is(err, errReadDirFile) || calls != 1 {
		t.Fatalf("file argument result = %v, %v, admission calls = %d", entries, err, calls)
	}
	if entries, err := f.List("missing", refuse); entries != nil || !errors.Is(err, os.ErrNotExist) || calls != 1 {
		t.Fatalf("missing argument result = %v, %v, admission calls = %d", entries, err, calls)
	}
	entries, err := f.List(".", func() error {
		calls++
		return nil
	})
	if err != nil || calls != 2 || len(entries) != 1 || entries[0].Name != "regular" || entries[0].IsDir {
		t.Fatalf("allowed listing = %v, %v, admission calls = %d", entries, err, calls)
	}
}

func TestMoveMissingSourceAndRenameFailurePreserveOperands(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.txt")
	writeTestFile(t, target, "retained target")
	f := mustNewLocalFileSystem(t, root)
	calls := 0
	admit := func() error {
		calls++
		return nil
	}
	if err := f.Move("missing.txt", "target.txt", true, admit); !errors.Is(err, ErrNotFound) || calls != 0 {
		t.Fatalf("move without source: error = %v, admission calls = %d", err, calls)
	}

	source := filepath.Join(root, "source.txt")
	writeTestFile(t, source, "retained source")
	denied := &os.LinkError{Op: "rename", Old: source, New: target, Err: os.ErrPermission}
	calls = 0
	err := renameOnSameVolume(source, target, true, func(from, to string) error {
		calls++
		if from != source || to != target {
			t.Fatalf("native rename arguments = %q, %q", from, to)
		}
		return denied
	})
	if err != denied || !errors.Is(err, os.ErrPermission) || calls != 1 {
		t.Fatalf("native rename failure: error = %v, calls = %d", err, calls)
	}
	if readTestFile(t, source) != "retained source" || readTestFile(t, target) != "retained target" {
		t.Fatal("rename failure changed an operand")
	}
}

func TestRenameNormalizesNativeCrossVolumeFailure(t *testing.T) {
	root := t.TempDir()
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
	writeTestFile(t, source, "retained")
	var nativeError error = syscall.EXDEV
	if runtime.GOOS == "windows" {
		const errorNotSameDevice syscall.Errno = 17
		nativeError = errorNotSameDevice
	}
	calls := 0
	err := renameOnSameVolume(source, destination, true, func(from, to string) error {
		calls++
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: nativeError}
	})
	if !errors.Is(err, ErrCrossVolumeMoveUnsupported) || calls != 1 {
		t.Fatalf("native cross-volume failure = %v, rename calls = %d", err, calls)
	}
	if readTestFile(t, source) != "retained" {
		t.Fatal("source changed on a failed rename")
	}
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed rename created a destination: %v", err)
	}
}

func TestDiagnosticPreflightReportsPolicyAndTemporaryLimit(t *testing.T) {
	root := t.TempDir()
	fileTypes, err := config.NewFileTypePolicy([]string{".txt"}, false)
	if err != nil {
		t.Fatal(err)
	}
	limits := DefaultLimits()
	limits.MaxTempSize = 4
	f, err := NewLocalFileSystemWithPolicyAndLimits(root, security.DefaultPolicy(), limits, fileTypes)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		size int64
		err  error
	}{
		{".hidden.txt", 1, security.ErrHiddenPathDenied},
		{"ordinary.bin", 1, ErrFileTypeDenied},
		{"ordinary.txt", 5, ErrLimitExceeded},
		{"ordinary.txt", 4, nil},
	} {
		if err := f.CheckCreateFile(tc.name, tc.size); !errors.Is(err, tc.err) {
			t.Errorf("preflight %q at size %d = %v, want %v", tc.name, tc.size, err, tc.err)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("diagnostic preflight changed the directory: %v, %v", entries, err)
	}
}

func TestReadAndListWithholdDataWhenAdmissionLosesRootProof(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "regular.txt")
	writeTestFile(t, path, "fixture")
	configPath := filepath.Join(t.TempDir(), "active.json")
	writeTestFile(t, configPath, "{}")
	info, err := security.PathIdentity(configPath)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := security.BindConfigProtection(configPath, info)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	var proofError error
	proof, err := protection.BindRoot(guard, func() error { return proofError })
	if err != nil {
		t.Fatal(err)
	}
	bindings, err := NewProtectedFileSystems([]*security.RootProtection{proof}, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	f := bindings[0]
	failure := errors.New("root alias proof lost")
	for _, operation := range []string{"read", "list"} {
		t.Run(operation, func(t *testing.T) {
			proofError = nil
			calls := 0
			admit := func() error {
				calls++
				proofError = failure
				return nil
			}
			if operation == "read" {
				data, count, err := f.ReadMeasured("regular.txt", 32, admit)
				if data != nil || count != nil || !errors.Is(err, security.ErrConfigurationAccess) {
					t.Fatalf("read released data after losing root proof: %q, %v, %v", data, count, err)
				}
			} else {
				entries, err := f.List(".", admit)
				if entries != nil || !errors.Is(err, security.ErrConfigurationAccess) {
					t.Fatalf("list released data after losing root proof: %v, %v", entries, err)
				}
			}
			if calls != 1 || readTestFile(t, path) != "fixture" {
				t.Fatalf("admission calls = %d or fixture contents changed", calls)
			}
		})
	}
}

func TestDirectoryBindingRequiresDirectoryAndExplicitRoot(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "regular.txt"), "fixture")
	f := mustNewLocalFileSystem(t, root)
	for _, tc := range []struct {
		path string
		err  error
	}{
		{"regular.txt", security.ErrRootNotDirectory},
		{"missing", os.ErrNotExist},
		{"", security.ErrEmptyPath},
		{"./.", security.ErrPathTraversal},
	} {
		binding, err := f.BindDirectory(tc.path)
		if !errors.Is(err, tc.err) {
			t.Errorf("directory binding %q = %v, want %v", tc.path, err, tc.err)
		}
		if err := binding.Revalidate(); !errors.Is(err, os.ErrPermission) {
			t.Errorf("failed selection %q left usable directory authority: %v", tc.path, err)
		}
	}
	binding, err := f.BindDirectory(".")
	if err != nil {
		t.Fatal(err)
	}
	if err := binding.Revalidate(); err != nil {
		t.Fatalf("explicit root could not be revalidated: %v", err)
	}
}

func TestNativeNamespaceChangesRevalidateRootAtEffectBoundary(t *testing.T) {
	root := t.TempDir()
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
	writeTestFile(t, source, "source")
	writeTestFile(t, destination, "destination")
	configPath := filepath.Join(t.TempDir(), "active.json")
	writeTestFile(t, configPath, "{}")
	info, err := security.PathIdentity(configPath)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := security.BindConfigProtection(configPath, info)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	var proofError error
	proof, err := protection.BindRoot(guard, func() error { return proofError })
	if err != nil {
		t.Fatal(err)
	}
	bindings, err := NewProtectedFileSystems([]*security.RootProtection{proof}, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	f := bindings[0]
	failure := errors.New("root alias proof lost at native operation")
	for _, tc := range []struct {
		name  string
		stage string
	}{
		{"mkdir", "mkdir"},
		{"delete", "remove"},
		{"move", "rename"},
		{"overwrite", "truncate"},
		{"copy_overwrite", "truncate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proofError = nil
			calls := 0
			f.beforeNative = func(stage string) {
				if stage == tc.stage {
					calls++
					proofError = failure
				}
			}
			var err error
			switch tc.name {
			case "mkdir":
				var created bool
				created, err = f.Mkdir("new")
				if created {
					t.Fatal("mkdir reported a creation after proof loss")
				}
			case "delete":
				err = f.Delete("source.txt", false)
			case "move":
				err = f.Move("source.txt", "new", false)
			case "overwrite", "copy_overwrite":
				var completion IOCompletion
				if tc.name == "overwrite" {
					completion, err = f.WriteIO(t.Context(), "destination.txt", []byte("modified"), true)
				} else {
					completion, err = f.CopyIO(t.Context(), "source.txt", "destination.txt", true)
				}
				if completion.Effect != IONoEffect || completion.Truncated != "" ||
					completion.DestinationClose != IOApplied || completion.WrittenBytes != nil {
					t.Fatalf("overwrite after proof loss = %+v", completion)
				}
			}
			if !errors.Is(err, security.ErrConfigurationAccess) || calls != 1 {
				t.Fatalf("operation after proof loss = %v, native stage calls = %d", err, calls)
			}
			if readTestFile(t, source) != "source" || readTestFile(t, destination) != "destination" {
				t.Fatal("refusal changed an existing operand")
			}
			if _, err := os.Stat(filepath.Join(root, "new")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("refusal created a destination: %v", err)
			}
		})
	}
}

func TestNativeOpenRequiresExclusiveCreationAndPreservesCollisions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "regular.txt")
	writeTestFile(t, path, "original")
	f := mustNewLocalFileSystem(t, root)
	bound, err := f.bindNative(path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bound.close)
	for _, tc := range []struct {
		name        string
		flags       int
		err         error
		observation IOObservation
	}{
		{"truncate_during_open", os.O_WRONLY | os.O_TRUNC, os.ErrPermission, ""},
		{"nonexclusive_create", os.O_WRONLY | os.O_CREATE, os.ErrPermission, ""},
		{"exclusive_collision", os.O_WRONLY | os.O_CREATE | os.O_EXCL, os.ErrExist, IONotApplied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			completion := IOCompletion{}
			file, err := bound.open(tc.flags, 0600, &completion)
			if file != nil {
				_ = file.Close()
				t.Fatal("refused native open returned a usable handle")
			}
			if !errors.Is(err, tc.err) || completion.Created != tc.observation {
				t.Fatalf("native open = %v, create observation = %q", err, completion.Created)
			}
			if readTestFile(t, path) != "original" {
				t.Fatal("native refusal changed the existing file")
			}
		})
	}
}

func TestNativeOpenRefusesLinksAndConfirmsAnyHandleWasClosed(t *testing.T) {
	t.Parallel()

	path := t.TempDir()
	target := filepath.Join(path, "fixture.txt")
	writeTestFile(t, target, "retained data")
	createTestSymlinkOrSkip(t, "fixture.txt", filepath.Join(path, "link.txt"))
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := bindNativePath(root, "link.txt", path)
	if err != nil {
		_ = root.Close()
		t.Fatal(err)
	}
	t.Cleanup(bound.close)

	for _, test := range []struct {
		name        string
		flags       int
		observe     bool
		sourceClose IOObservation
		targetClose IOObservation
	}{
		{name: "metadata", flags: os.O_RDONLY},
		{name: "read", flags: os.O_RDONLY, observe: true, sourceClose: IOApplied},
		{name: "write", flags: os.O_WRONLY, observe: true, targetClose: IOApplied},
	} {
		t.Run(test.name, func(t *testing.T) {
			var completion *IOCompletion
			if test.observe {
				completion = new(IOCompletion)
			}
			file, err := bound.open(test.flags, 0, completion)
			if file != nil {
				_ = file.Close()
				t.Fatal("refused link returned an I/O handle")
			}
			if !errors.Is(err, os.ErrPermission) {
				t.Fatalf("native open of a link returned %v", err)
			}
			if completion == nil {
				return
			}
			if runtime.GOOS != "windows" {
				test.sourceClose, test.targetClose = "", ""
			}
			if completion.SourceClose != test.sourceClose || completion.DestinationClose != test.targetClose ||
				completion.Created != "" || completion.Truncated != "" || completion.uncertain {
				t.Fatalf("native link refusal returned %+v", completion)
			}
		})
	}
	if readTestFile(t, target) != "retained data" {
		t.Fatal("native refusal changed the link target")
	}
}

func TestNativeBindingRejectsAnUnprovedParentOrEntry(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "regular.txt")
	other := filepath.Join(root, "other.txt")
	writeTestFile(t, path, "bound")
	writeTestFile(t, other, "unrelated")
	f := mustNewLocalFileSystem(t, root)
	bound, err := f.bindNative(path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bound.close)
	parent, err := bound.parentInfo()
	if err != nil {
		t.Fatal(err)
	}
	entry, err := bound.info()
	if err != nil || entry == nil {
		t.Fatalf("native entry metadata = %v, %v", entry, err)
	}
	unrelated, err := security.PathIdentity(other)
	if err != nil {
		t.Fatal(err)
	}
	if err := bound.matches(parent, entry); err != nil {
		t.Fatalf("the captured parent and entry were refused: %v", err)
	}
	if err := bound.matches(parent, unrelated); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("unrelated file identity was admitted: %v", err)
	}
	if err := bound.matches(nil, entry); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("absent parent identity was admitted: %v", err)
	}
	if readTestFile(t, path) != "bound" || readTestFile(t, other) != "unrelated" {
		t.Fatal("checking the identities changed a file")
	}
}

func TestMovePreservesDestinationThatAppearsAfterAdmission(t *testing.T) {
	root := t.TempDir()
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
	writeTestFile(t, source, "original source")
	files := mustNewLocalFileSystem(t, root)
	calls := 0
	err := files.Move("source.txt", "destination.txt", false, func() error {
		calls++
		return os.WriteFile(destination, []byte("independent destination"), 0600)
	})
	if !errors.Is(err, security.ErrConfigurationAccess) || calls != 1 {
		t.Fatalf("move after destination appeared = %v, admission calls = %d", err, calls)
	}
	if readTestFile(t, source) != "original source" || readTestFile(t, destination) != "independent destination" {
		t.Fatal("refused move changed an operand")
	}
}

func TestTreeScanDiscardsAChildLostAfterEnumeration(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	child := filepath.Join(tree, "child")
	retained := filepath.Join(root, "retained")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(child, "marker.txt"), "retained subtree")
	files := mustNewLocalFileSystem(t, root)
	visits := 0
	err := files.scanTreeWithMeter(tree, 2, func(path string, entry os.DirEntry) error {
		visits++
		if path != child || !entry.IsDir() {
			t.Fatalf("unproved subtree was visited: %q", path)
		}
		return os.Rename(child, retained)
	}, nil)
	if !errors.Is(err, ErrMovePathChanged) || visits != 1 {
		t.Fatalf("tree scan after child disappeared = %v, visits = %d", err, visits)
	}
	if readTestFile(t, filepath.Join(retained, "marker.txt")) != "retained subtree" {
		t.Fatal("refused scan changed the moved subtree")
	}
}

func TestMkdirExistingRootRespectsAuditReservation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		reserveRoot bool
		err         error
		calls       int
	}{
		{"ordinary_root", false, nil, 1},
		{"audit_root", true, security.ErrAuditPath, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			configPath := filepath.Join(t.TempDir(), "active.json")
			writeTestFile(t, configPath, "{}")
			info, err := security.PathIdentity(configPath)
			if err != nil {
				t.Fatal(err)
			}
			protection, err := security.BindConfigProtection(configPath, info)
			if err != nil {
				t.Fatal(err)
			}
			audit := filepath.Join(root, "audit")
			if tc.reserveRoot {
				audit = root
			}
			if err := protection.ProtectAuditTree(audit); err != nil {
				t.Fatal(err)
			}
			guard, err := security.NewPathGuard(root)
			if err != nil {
				t.Fatal(err)
			}
			proof, err := protection.BindRoot(guard, func() error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			files, err := NewProtectedFileSystems([]*security.RootProtection{proof}, DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			created, err := files[0].Mkdir(".", func() error {
				calls++
				return nil
			})
			if created || !errors.Is(err, tc.err) || calls != tc.calls {
				t.Fatalf("mkdir at root = %t, %v, admission calls = %d, want %d", created, err, calls, tc.calls)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 0 {
				t.Fatalf("root selection added directory entries: %v, %v", entries, err)
			}
		})
	}
}

func TestDiagnosticFileOwnershipIsBoundToCreatingFilesystem(t *testing.T) {
	root := t.TempDir()
	const name = "check.txt"
	const value = "fixture"
	creator := mustNewLocalFileSystem(t, root)
	other := mustNewLocalFileSystem(t, root)
	admit := func() error { return nil }
	owned, _, err := creator.CreateCheckFile(t.Context(), name, []byte(value), admit)
	if err != nil || owned == nil {
		t.Fatalf("diagnostic file was not created with an identity: %v", err)
	}

	unexpectedAdmission := func() error {
		t.Error("unbound proof reached admission")
		return nil
	}
	data, count, err := other.ReadCheckFile(name, int64(len(value)), owned, unexpectedAdmission)
	if data != nil || count != nil || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("foreign ownership yielded %q and count %v: %v", data, count, err)
	}
	if err := other.RemoveCheckFile(name, owned, unexpectedAdmission); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("foreign ownership authorized cleanup: %v", err)
	}
	data, count, err = creator.ReadCheckFile(name, int64(len(value)), owned, admit)
	if err != nil || string(data) != value || count == nil || *count != uint64(len(value)) {
		t.Fatalf("creating filesystem lost its original file or measurement: %q, %v, %v", data, count, err)
	}
	if err := creator.RemoveCheckFile(name, owned, admit); err != nil {
		t.Fatalf("creating filesystem could not clean up its file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("confirmed cleanup left the file present: %v", err)
	}
}

func TestFilesystemOperationsRefuseARegularFileAsParent(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	blocker := filepath.Join(root, "regular")
	source := filepath.Join(root, "source")
	writeTestFile(t, blocker, "regular file")
	writeTestFile(t, source, "source file")
	path := filepath.Join("regular", "child")
	f := mustNewLocalFileSystem(t, root)
	admissions := 0
	admit := func() error {
		admissions++
		return nil
	}
	for _, test := range []struct {
		name string
		call func() error
	}{
		{"stat", func() error {
			_, err := f.Stat(path, admit)
			return err
		}},
		{"list", func() error {
			_, err := f.List(path, admit)
			return err
		}},
		{"read", func() error {
			_, _, err := f.ReadMeasured(path, 64, admit)
			return err
		}},
		{"write", func() error { return f.Write(path, []byte("new"), true, admit) }},
		{"copy source", func() error { return f.Copy(path, "destination", false, admit) }},
		{"copy destination", func() error { return f.Copy("source", path, true, admit) }},
		{"move source", func() error { return f.Move(path, "destination", false, admit) }},
		{"move destination", func() error { return f.Move("source", path, true, admit) }},
		{"delete", func() error { return f.Delete(path, true, admit) }},
		{"mkdir", func() error {
			_, err := f.Mkdir(path, admit)
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); !errors.Is(err, security.ErrRootNotDirectory) {
				t.Fatalf("operand beneath regular file returned %v", err)
			}
		})
	}
	if admissions != 0 || readTestFile(t, blocker) != "regular file" || readTestFile(t, source) != "source file" {
		t.Fatal("an unproved parent caused admission or changed a fixture")
	}
	if _, err := os.Stat(filepath.Join(root, "destination")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an unproved parent created a destination: %v", err)
	}
}

func TestNativeReadAndListWithholdDataWhenOperandChangesBeforeOpen(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		directory bool
	}{{"read_file", false}, {"list_directory", true}} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			current := filepath.Join(root, "current")
			retained := filepath.Join(root, "retained")
			fixture := func(path, contents string) {
				t.Helper()
				if test.directory {
					if err := os.Mkdir(path, 0o700); err != nil {
						t.Fatal(err)
					}
					path = filepath.Join(path, "entry.txt")
				}
				writeTestFile(t, path, contents)
			}
			fixture(current, "original")
			f := mustNewLocalFileSystem(t, root)
			opened := 0
			f.beforeNative = func(stage string) {
				if stage != "open" {
					t.Fatalf("unexpected stage %q", stage)
				}
				opened++
				if opened != 1 {
					t.Fatal("the read retried after losing its operand")
				}
				if err := os.Rename(current, retained); err != nil {
					t.Fatal(err)
				}
				fixture(current, "replacement")
			}
			if test.directory {
				entries, err := f.List("current")
				if entries != nil || !errors.Is(err, security.ErrConfigurationAccess) {
					t.Fatalf("listing after directory change = %v, %v", entries, err)
				}
				current, retained = filepath.Join(current, "entry.txt"), filepath.Join(retained, "entry.txt")
			} else {
				content, count, err := f.ReadMeasured("current", 64)
				if content != nil || count != nil || !errors.Is(err, security.ErrConfigurationAccess) {
					t.Fatalf("read after file change = %q, %v, %v", content, count, err)
				}
			}
			if opened != 1 || readTestFile(t, retained) != "original" || readTestFile(t, current) != "replacement" {
				t.Fatal("read admission changed a fixture or missed the native open boundary")
			}
		})
	}
}

func TestTreeScanWithholdsDescendantsWhenAChildChangesBeforeOpen(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	child, retained := filepath.Join(tree, "child"), filepath.Join(root, "retained")
	if err := os.MkdirAll(child, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(child, "old.txt"), "retained")
	f := mustNewLocalFileSystem(t, root)
	opens := 0
	f.beforeNative = func(stage string) {
		if stage != "open" {
			t.Fatalf("unexpected stage %q", stage)
		}
		opens++
		if opens == 2 {
			if err := os.Rename(child, retained); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(child, 0o700); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(child, "new.txt"), "replacement")
		}
	}
	var visited []string
	err := f.scanTreeWithMeter(tree, 8, func(path string, _ os.DirEntry) error {
		visited = append(visited, path)
		return nil
	}, nil)
	if !errors.Is(err, security.ErrConfigurationAccess) || opens != 2 || len(visited) != 1 || visited[0] != child {
		t.Fatalf("scan after child changed returned %v, %d opens, visited %v", err, opens, visited)
	}
	if readTestFile(t, filepath.Join(retained, "old.txt")) != "retained" ||
		readTestFile(t, filepath.Join(child, "new.txt")) != "replacement" {
		t.Fatal("scan modified a fixture")
	}
}

func TestTreeScanRequiresTheIdentityOfEachQueuedDirectory(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	for _, name := range []string{"left", "right"} {
		dir := filepath.Join(tree, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(dir, "entry.txt"), name)
	}
	f := mustNewLocalFileSystem(t, root)
	retained := filepath.Join(root, "retained")
	first := ""
	rebound := false
	var visited []string
	err := f.scanTreeWithMeter(tree, 8, func(path string, entry os.DirEntry) error {
		visited = append(visited, path)
		if entry.IsDir() {
			if first == "" {
				first = path
			}
			return nil
		}
		// The scan closes the parent before visiting the other queued directory.
		// Its child provides a stable point to replace the first queued directory.
		if rebound || first == "" || filepath.Dir(path) == first {
			t.Fatalf("expected the sibling's child before opening the queued directory, visited %v", visited)
		}
		if err := os.Rename(first, retained); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(first, 0o700); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(first, "unproved.txt"), "replacement")
		rebound = true
		return nil
	}, nil)
	if !errors.Is(err, ErrMovePathChanged) || !rebound {
		t.Fatalf("scan after queued directory changed = %v, visited %v", err, visited)
	}
	for _, path := range visited {
		if strings.HasPrefix(path, first+string(filepath.Separator)) {
			t.Errorf("scan visited an unproved descendant: %q", path)
		}
	}
	if readTestFile(t, filepath.Join(retained, "entry.txt")) != filepath.Base(first) ||
		readTestFile(t, filepath.Join(first, "unproved.txt")) != "replacement" {
		t.Fatal("scan changed a fixture")
	}
}

func TestMoveChecksExclusionsBeforeReportingTheSamePath(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "excluded"), "excluded fixture")
	writeTestFile(t, filepath.Join(root, "ordinary"), "ordinary fixture")
	f := protectedTestExclusions(t, root, "['excluded']", false)
	if err := f.Move("excluded", "excluded", true); !errors.Is(err, ErrPathExcluded) {
		t.Fatalf("same-path move reported an excluded name: %v", err)
	}
	if err := f.Move("ordinary", "ordinary", true); !errors.Is(err, ErrSamePath) {
		t.Fatalf("ordinary same-path move returned %v", err)
	}
	for _, name := range []string{"excluded", "ordinary"} {
		if readTestFile(t, filepath.Join(root, name)) != name+" fixture" {
			t.Errorf("same-path move changed %q", name)
		}
	}
}

func TestMoveRefusesAReboundDestinationParent(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	parent, retained := filepath.Join(root, "directory"), filepath.Join(root, "retained")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(parent, "destination.txt")
	writeTestFile(t, source, "source")
	writeTestFile(t, destination, "original destination")
	f := mustNewLocalFileSystem(t, root)
	admissions := 0
	err := f.Move("source.txt", filepath.Join("directory", "destination.txt"), true, func() error {
		admissions++
		if err := os.Rename(parent, retained); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(parent, 0o700); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, destination, "replacement destination")
		return nil
	})
	if !errors.Is(err, security.ErrConfigurationAccess) || admissions != 1 {
		t.Fatalf("move after parent rebind = %v, %d admissions", err, admissions)
	}
	if readTestFile(t, source) != "source" || readTestFile(t, destination) != "replacement destination" ||
		readTestFile(t, filepath.Join(retained, "destination.txt")) != "original destination" {
		t.Fatal("refusal changed the source or a destination")
	}
}

func TestMovePreservesBothOperandsWhileAdmissionIsRefused(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
	writeTestFile(t, source, "source")
	writeTestFile(t, target, "target")
	f := mustNewLocalFileSystem(t, root)
	refused := errors.New("move admission refused")
	renameStarted := false
	f.beforeNative = func(stage string) { renameStarted = renameStarted || stage == "rename" }
	if err := f.Move("source", "target", true, func() error { return refused }); !errors.Is(err, refused) || renameStarted {
		t.Fatalf("refused move returned %v, rename started = %t", err, renameStarted)
	}
	if readTestFile(t, source) != "source" || readTestFile(t, target) != "target" {
		t.Fatal("refused move changed an operand")
	}
	if err := f.Move("source", "target", true); err != nil || !renameStarted || readTestFile(t, target) != "source" {
		t.Fatalf("admitted overwrite returned %v, rename started = %t", err, renameStarted)
	}
}

func TestDeleteLeavesTheRetainedFileWhenItsNameDisappearsAfterAdmission(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	file, retained := filepath.Join(root, "file"), filepath.Join(root, "retained")
	writeTestFile(t, file, "retained file")
	f := mustNewLocalFileSystem(t, root)
	admissions := 0
	err := f.Delete("file", false, func() error {
		admissions++
		return os.Rename(file, retained)
	})
	if !errors.Is(err, security.ErrConfigurationAccess) || admissions != 1 {
		t.Fatalf("delete after losing the selected name = %v, %d admissions", err, admissions)
	}
	if readTestFile(t, retained) != "retained file" {
		t.Fatal("delete changed the retained file")
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("delete materialized the missing name: %v", err)
	}
}

func TestMoveKeepsSourceUntilDestinationParentExists(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source := filepath.Join(root, "source")
	parent := filepath.Join(root, "parent")
	relative := filepath.Join("parent", "destination")
	writeTestFile(t, source, "unchanged")
	f := mustNewLocalFileSystem(t, root)
	if err := f.Move("source", relative, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("move into a missing destination parent = %v", err)
	}
	if readTestFile(t, source) != "unchanged" {
		t.Fatal("unbound destination parent changed the source")
	}
	if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file move created its missing parent: %v", err)
	}
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.Move("source", relative, false); err != nil {
		t.Fatal(err)
	}
	if readTestFile(t, filepath.Join(root, relative)) != "unchanged" {
		t.Fatal("admitted move changed file contents")
	}
}

func TestSharedExclusionBindingWithholdsDataAndEffectsWhenPeerRootMoves(t *testing.T) {
	t.Parallel()

	firstRoot, peerRoot := t.TempDir(), t.TempDir()
	first := protectedTestExclusions(t, firstRoot, "[]", false)
	peer := protectedTestExclusions(t, peerRoot, "['excluded']", false)
	filesystems, err := NewProtectedRootFileSystemsWithExclusions(
		[]*security.RootProtection{first.protection, peer.protection},
		[]Limits{DefaultLimits(), DefaultLimits()},
		[]config.PathExclusions{{}, peer.exclusions[0].rules},
	)
	if err != nil {
		t.Fatal(err)
	}
	f := filesystems[0]
	source, destination := filepath.Join(firstRoot, "source"), filepath.Join(firstRoot, "destination")
	writeTestFile(t, source, "unchanged")
	moved := filepath.Join(filepath.Dir(peerRoot), "moved")
	if err := os.Rename(peerRoot, moved); err != nil {
		t.Fatal(err)
	}
	calls := 0
	admit := func() error {
		calls++
		return nil
	}
	if entries, err := f.List(".", admit); entries != nil || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("listing with unproved peer root returned %v, %v", entries, err)
	}
	if err := f.Move("source", "destination", false, admit); !errors.Is(err, security.ErrConfigurationAccess) || calls != 0 {
		t.Fatalf("move with unproved peer root returned %v, admissions = %d", err, calls)
	}
	if readTestFile(t, source) != "unchanged" {
		t.Fatal("refusal changed the source")
	}
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refusal left a destination: %v", err)
	}
	if err := os.Rename(moved, peerRoot); err != nil {
		t.Fatal(err)
	}
	if entries, err := f.List(".", admit); err != nil || len(entries) != 1 || entries[0].Name != "source" || calls != 1 {
		t.Fatalf("listing after peer root returns = %v, %v, admissions = %d", entries, err, calls)
	}
	if err := f.Move("source", "destination", false, admit); err != nil || calls != 2 || readTestFile(t, destination) != "unchanged" {
		t.Fatalf("move after peer root returns = %v, admissions = %d", err, calls)
	}
}

func TestExclusionRouteRejectsUnprovedNamesAndWork(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	fs := protectedTestExclusions(t, root, "['private-*']", false)
	absolute := root + string(filepath.Separator)
	for _, test := range []struct {
		name, path string
	}{
		{"relative", "fixture"},
		{"excessive length", absolute + strings.Repeat("x", maxExclusionRouteBytes)},
		{"excessive depth", absolute + strings.Repeat("p"+string(filepath.Separator), maxExclusionRouteDepth) + "leaf"},
		{"invalid encoding", absolute + string([]byte{0xff})},
	} {
		t.Run(test.name, func(t *testing.T) {
			checks := newExclusionChecks()
			if route, err := checks.route(test.path); !errors.Is(err, os.ErrPermission) || len(route.names) != 0 {
				t.Fatalf("unproved route returned %d components, %v", len(route.names), err)
			}
		})
	}
	checks := newExclusionChecks()
	checks.work = 1
	ordinary := filepath.Join(root, "privileged")
	if err := checks.check(fs.exclusions, ordinary, exclusionProjection{}); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("unproved match after exhausting work returned %v", err)
	}
	checks = newExclusionChecks()
	if err := checks.check(fs.exclusions, ordinary, exclusionProjection{}); err != nil {
		t.Fatalf("ordinary route returned %v with sufficient work", err)
	}
}

func TestMkdirRequiresAdmissionAtEveryMissingDirectory(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	f := mustNewLocalFileSystem(t, root)
	path := filepath.Join("parent", "child", "leaf")
	admissions := 0
	refused := errors.New("directory admission refused")
	created, err := f.Mkdir(path, func() error {
		admissions++
		if admissions == 2 {
			return refused
		}
		return nil
	})
	if created || !errors.Is(err, refused) || admissions != 2 {
		t.Fatalf("mkdir after second admission refusal = %t, %v, %d admissions", created, err, admissions)
	}
	parent := filepath.Join(root, "parent")
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		t.Fatalf("first admitted parent missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "child")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused child exists: %v", err)
	}
	admissions = 0
	created, err = f.Mkdir(path, func() error {
		admissions++
		return nil
	})
	if err != nil || !created || admissions != 2 {
		t.Fatalf("mkdir after admission recovers = %t, %v, %d admissions", created, err, admissions)
	}
	if info, err := os.Stat(filepath.Join(root, path)); err != nil || !info.IsDir() {
		t.Fatalf("admitted leaf is missing: %v", err)
	}
}

func TestListWithholdsEarlierBatchesWhenScanBudgetIsExhausted(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	const pattern = "entry-%03d.txt"
	for i := range listBatchSize + 1 {
		writeTestFile(t, filepath.Join(root, fmt.Sprintf(pattern, i)), "fixture")
	}
	limits := DefaultLimits()
	namesSize := int64((listBatchSize + 1) * len(fmt.Sprintf(pattern, 0)))
	limits.MaxScanSize = namesSize - 1
	f := mustNewLocalFileSystemWithLimits(t, root, limits)
	if entries, err := f.List("."); entries != nil || !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("over-budget listing returned %d entries, %v", len(entries), err)
	}
	limits.MaxScanSize = namesSize
	f = mustNewLocalFileSystemWithLimits(t, root, limits)
	entries, err := f.List(".")
	if err != nil || len(entries) != listBatchSize+1 {
		t.Fatalf("exact-budget listing returned %d entries, %v", len(entries), err)
	}
	for i, entry := range entries {
		if name := fmt.Sprintf(pattern, i); entry.Name != name || entry.IsDir || entry.Size != int64(len("fixture")) {
			t.Errorf("entry %q = %+v", name, entry)
		}
	}
}

func TestRecursiveDeleteRefusesAReplacedChild(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	if err := os.Mkdir(tree, 0o700); err != nil {
		t.Fatal(err)
	}
	child, original := filepath.Join(tree, "entry.txt"), filepath.Join(root, "original.txt")
	writeTestFile(t, child, "original")
	f := mustNewLocalFileSystem(t, root)
	admissions := 0
	err := f.Delete("tree", true, func() error {
		admissions++
		if err := os.Rename(child, original); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, child, "new entry")
		return nil
	})
	if !errors.Is(err, security.ErrConfigurationAccess) || admissions != 1 {
		t.Fatalf("recursive delete = %v, admissions = %d", err, admissions)
	}
	if readTestFile(t, child) != "new entry" || readTestFile(t, original) != "original" {
		t.Fatal("recursive delete changed an unbound entry")
	}
}

func TestNativeRenameRechecksBothBindingsAfterTreeValidation(t *testing.T) {
	t.Parallel()

	for _, changed := range []string{"source", "target"} {
		t.Run(changed, func(t *testing.T) {
			root := t.TempDir()
			source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
			writeTestFile(t, source, "source")
			writeTestFile(t, target, "target")
			f := mustNewLocalFileSystem(t, root)
			left, err := f.inspectEffect(source, true)
			if err != nil {
				t.Fatal(err)
			}
			right, err := f.inspectEffect(target, true)
			if err != nil {
				t.Fatal(err)
			}
			path, retained := filepath.Join(root, changed), filepath.Join(root, "retained")
			checks := 0
			err = f.renameNative(left, right, func() error {
				checks++
				if err := os.Rename(path, retained); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, path, "replacement")
				return nil
			})
			if !errors.Is(err, security.ErrConfigurationAccess) || checks != 1 {
				t.Fatalf("rename = %v, validation checks = %d", err, checks)
			}
			other := target
			if changed == "target" {
				other = source
			}
			if readTestFile(t, path) != "replacement" || readTestFile(t, retained) != changed ||
				readTestFile(t, other) != filepath.Base(other) {
				t.Fatal("rename changed an operand after validation lost its identity")
			}
		})
	}
}

func TestTreeScanEntryLimitAndVisitorError(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "regular")
	writeTestFile(t, file, "fixture")
	f := mustNewLocalFileSystem(t, root)
	refusal := errors.New("tree visitor refused entry")
	var visits []string
	visit := func(path string, _ os.DirEntry) error {
		visits = append(visits, path)
		return refusal
	}
	if err := f.scanTreeWithMeter(file, 1, visit, nil); !errors.Is(err, ErrPathIsNotDirectory) || len(visits) != 0 {
		t.Fatalf("non-directory scan = %v, visits = %v", err, visits)
	}
	if err := f.scanTreeWithMeter(root, 0, visit, nil); !errors.Is(err, ErrLimitExceeded) || len(visits) != 0 {
		t.Fatalf("exhausted entry scan = %v, visits = %v", err, visits)
	}
	if err := f.scanTreeWithMeter(root, 1, visit, nil); !errors.Is(err, refusal) || len(visits) != 1 || visits[0] != file {
		t.Fatalf("visitor refusal = %v, visits = %v", err, visits)
	}
}

func TestMkdirExistingRootPreservesAdmission(t *testing.T) {
	root := t.TempDir()
	f := mustNewLocalFileSystem(t, root)
	deny := errors.New("mkdir admission refused")
	calls := 0
	created, err := f.Mkdir(".", func() error {
		calls++
		return deny
	})
	if created || !errors.Is(err, deny) || calls != 1 {
		t.Fatalf("denied existing root = %t, %v, admission calls = %d", created, err, calls)
	}
	created, err = f.Mkdir(".", func() error {
		calls++
		return nil
	})
	if created || err != nil || calls != 2 {
		t.Fatalf("admitted existing root = %t, %v, admission calls = %d", created, err, calls)
	}
}

func TestDeletePreflightsRootAndNonRecursiveScanBudget(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "dir")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(directory, "child.txt")
	writeTestFile(t, file, "retained")
	limits := DefaultLimits()
	limits.MaxScanSize = int64(len(filepath.Base(file)) - 1)
	f := mustNewLocalFileSystemWithLimits(t, root, limits)
	admission := func() error {
		t.Error("refused deletion reached admission")
		return nil
	}
	if err := f.Delete(".", true, admission); !errors.Is(err, security.ErrOutsideRoot) {
		t.Fatalf("root deletion = %v", err)
	}
	if err := f.Delete("dir", false, admission); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("non-recursive directory scan = %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "retained" {
		t.Fatalf("refused deletion changed the child: %q, %v", data, err)
	}
}

func TestCopyRefusesOverwriteOfSourceAndDirectory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "source.txt")
	writeTestFile(t, path, "retained")
	if err := os.Mkdir(filepath.Join(root, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	f := mustNewLocalFileSystem(t, root)
	for _, test := range []struct {
		target string
		want   error
	}{
		{"source.txt", ErrSamePath},
		{"directory", ErrPathIsDirectory},
	} {
		counts, err := f.CopyMeasured("source.txt", test.target, true, func() error {
			t.Error("refused copy reached admission")
			return nil
		})
		if !errors.Is(err, test.want) || counts.Read != nil || counts.Written != nil {
			t.Fatalf("copy to %s = %+v (%v), want %v", test.target, counts, err, test.want)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "retained" {
		t.Fatalf("refused copy changed the source: %q, %v", data, err)
	}
}

func TestMoveRevalidationRejectsChangedOperands(t *testing.T) {
	t.Run("replacement source with same type", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source.txt")
		target := filepath.Join(root, "target.txt")
		replacement := filepath.Join(root, "replacement.txt")
		writeTestFile(t, source, "original")
		writeTestFile(t, replacement, "replacement")
		// Capture the original identity now, as Move does before revalidation.
		// Windows os.Stat may defer loading the file ID until SameFile.
		sourceInfo, err := security.PathIdentity(source)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(source); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, source); err != nil {
			t.Fatal(err)
		}
		if err := revalidateMoveState(source, target, sourceInfo, nil, false); !errors.Is(err, ErrMovePathChanged) {
			t.Fatalf("replaced source decision = %v", err)
		}
		if got := readTestFile(t, source); got != "replacement" {
			t.Fatalf("source revalidation changed the replacement: %q", got)
		}
		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("source revalidation created a target: %v", err)
		}
	})

	t.Run("target appeared", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source.txt")
		target := filepath.Join(root, "target.txt")
		writeTestFile(t, source, "original")
		sourceInfo, err := os.Stat(source)
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, target, "new")
		if err := revalidateMoveState(source, target, sourceInfo, nil, false); !errors.Is(err, ErrMovePathChanged) {
			t.Fatalf("newly occupied target decision = %v", err)
		}
		if left, right := readTestFile(t, source), readTestFile(t, target); left != "original" || right != "new" {
			t.Fatalf("target revalidation changed the operands: %q, %q", left, right)
		}
	})
}

func TestMoveRevalidationReportsMissingOperands(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	writeTestFile(t, source, "source")
	writeTestFile(t, target, "target")
	sourceInfo, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	targetInfo, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := revalidateMoveState(source, target, sourceInfo, targetInfo, true); !errors.Is(err, ErrMovePathChanged) {
		t.Fatalf("missing previously observed target = %v", err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := revalidateMoveState(source, target, sourceInfo, nil, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing previously observed source = %v", err)
	}
}

func TestNativeRenamePreservesBothOperandsOnPreflightError(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	writeTestFile(t, source, "source data")
	writeTestFile(t, target, "target data")
	f := mustNewLocalFileSystem(t, root)
	left, err := f.inspectEffect(source, true)
	if err != nil {
		t.Fatal(err)
	}
	right, err := f.inspectEffect(target, true)
	if err != nil {
		t.Fatal(err)
	}

	refused := errors.New("rename preflight refused")
	calls := 0
	err = f.renameNative(left, right, func() error {
		calls++
		return refused
	})
	if !errors.Is(err, refused) || calls != 1 {
		t.Fatalf("rename preflight = %v, checks = %d", err, calls)
	}
	if gotSource, gotTarget := readTestFile(t, source), readTestFile(t, target); gotSource != "source data" || gotTarget != "target data" {
		t.Fatalf("rename changed operands after refusal: %q, %q", gotSource, gotTarget)
	}
}

func TestMoveChargesBothDirectoryInspections(t *testing.T) {
	root := t.TempDir()
	const data = "unchanged contents"
	const name = "child.txt"
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(source, name), data)
	limits := DefaultLimits()
	limits.MaxScanSize = 2*int64(len(name)) - 1
	f := mustNewLocalFileSystemWithLimits(t, root, limits)

	admissions := 0
	admit := func() error {
		admissions++
		return nil
	}
	if err := f.Move("source", "target", false, admit); !errors.Is(err, ErrLimitExceeded) || admissions != 1 {
		t.Fatalf("second scan = %v, successful admissions = %d", err, admissions)
	}
	if got := readTestFile(t, filepath.Join(source, name)); got != data {
		t.Fatalf("denied rename changed the source: %q", got)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("denied rename left a target: %v", err)
	}

	limits.MaxScanSize++
	f = mustNewLocalFileSystemWithLimits(t, root, limits)
	if err := f.Move("source", "target", false); err != nil {
		t.Fatalf("rename with exact scan allowance: %v", err)
	}
	if got := readTestFile(t, filepath.Join(target, name)); got != data {
		t.Fatalf("successful rename changed the contents: %q", got)
	}
	if _, err := os.Stat(source); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("successful rename left a source: %v", err)
	}
}

func TestMoveInspectionKeepsImplicitHiddenChildren(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tree", ".nested"), 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "tree", ".nested", "file"), "payload is not scanned")
	l := DefaultLimits()
	l.MaxDeleteEntries = 1
	// Both actual inspections spend the same operation allowance. This test
	// isolates structural hidden descendants and the independent deletion cap.
	l.MaxScanSize = 2 * int64(len(".nested")+len("file"))
	f := mustNewLocalFileSystemWithLimits(t, root, l)
	if err := f.Move("tree", "moved", false); err != nil {
		t.Fatal("rename acquired a deletion or hidden-selection limit", err)
	}
	if _, err := os.Stat(filepath.Join(root, "moved", ".nested", "file")); err != nil {
		t.Fatal(err)
	}
}

func TestRecursiveDeleteWaitsForAdmissionAfterInspectingDescendants(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	child := filepath.Join(tree, "nested")
	if err := os.MkdirAll(child, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(child, "file.txt")
	writeTestFile(t, path, "retained")
	files := mustNewLocalFileSystem(t, root)
	refused := errors.New("recursive delete admission refused")
	opened, removed, admissions := 0, 0, 0
	files.beforeNative = func(stage string) {
		switch stage {
		case "open":
			opened++
		case "remove":
			removed++
		}
	}
	err := files.Delete("tree", true, func() error {
		admissions++
		if opened != 2 || removed != 0 {
			t.Fatalf("before admission = %d directory opens, %d removal attempts", opened, removed)
		}
		return refused
	})
	if !errors.Is(err, refused) || admissions != 1 || removed != 0 {
		t.Fatalf("refused delete = %v, admissions = %d, removals = %d", err, admissions, removed)
	}
	if content := readTestFile(t, path); content != "retained" {
		t.Fatalf("refused delete changed nested contents to %q", content)
	}
	if err := files.Delete("tree", true); err != nil {
		t.Fatalf("admitted delete = %v", err)
	}
	if _, err := os.Lstat(tree); !errors.Is(err, os.ErrNotExist) || removed != 3 {
		t.Fatalf("after admitted delete: tree status = %v, removals = %d", err, removed)
	}
}

func TestProtectedBackendsRefuseInconsistentAndStaleRootBindings(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "fixture.txt"), "retained")
	initial := protectedTestExclusions(t, root, "[]", false)
	limits := []Limits{DefaultLimits()}
	bindings := []*security.RootProtection{initial.protection}
	for _, test := range []struct {
		name     string
		bindings []*security.RootProtection
		rules    []config.PathExclusions
		types    []config.FileTypePolicy
		want     error
	}{
		{"unbound root", []*security.RootProtection{nil}, nil, nil, security.ErrProtectedPath},
		{"missing root guard", []*security.RootProtection{{}}, nil, nil, security.ErrProtectedPath},
		{"mismatched type policies", bindings, nil, make([]config.FileTypePolicy, 2), ErrFileTypeDenied},
		{"mismatched exclusions", bindings, make([]config.PathExclusions, 2), nil, security.ErrProtectedPath},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := NewProtectedRootFileSystemsWithExclusions(test.bindings, limits, test.rules, test.types...)
			if got != nil || !errors.Is(err, test.want) {
				t.Fatalf("invalid root bindings returned %v, %v", got, err)
			}
		})
	}
	retained := filepath.Join(parent, "retained")
	if err := os.Rename(root, retained); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := NewProtectedRootFileSystemsWithExclusions(bindings, limits, nil)
	if got != nil || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("stale root binding returned %v, %v", got, err)
	}
	if contents := readTestFile(t, filepath.Join(retained, "fixture.txt")); contents != "retained" {
		t.Fatalf("refused registration changed the retained root: %q", contents)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("refused registration changed the replacement root: %v, %v", entries, err)
	}
}

func TestMoveRevalidationPreservesNativeMetadataFailures(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source, destination := filepath.Join(root, "first.txt"), filepath.Join(root, "second.txt")
	writeTestFile(t, source, "first")
	writeTestFile(t, destination, "second")
	sourceInfo, err := security.PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	destinationInfo, err := security.PathIdentity(destination)
	if err != nil {
		t.Fatal(err)
	}
	invalid := filepath.Join(root, "unrepresentable\x00")
	_, probeErr := os.Stat(invalid)
	var native *os.PathError
	if !errors.As(probeErr, &native) || errors.Is(probeErr, os.ErrNotExist) {
		t.Fatalf("fixture did not establish a native metadata error: %v", probeErr)
	}
	for _, test := range []struct {
		name                string
		source, destination string
		destinationKnown    bool
	}{
		{"source metadata", invalid, destination, true},
		{"known destination metadata", source, invalid, true},
		{"absent destination metadata", source, invalid, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := revalidateMoveState(test.source, test.destination, sourceInfo, destinationInfo, test.destinationKnown)
			if !errors.Is(err, native.Err) {
				t.Fatalf("metadata revalidation lost the native cause: %v", err)
			}
		})
	}
	if readTestFile(t, source) != "first" || readTestFile(t, destination) != "second" {
		t.Fatal("metadata revalidation changed an operand")
	}
}

func TestMoveRevalidationRefusesSameTypeDestinationReplacement(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	destination := filepath.Join(root, "destination.txt")
	retained := filepath.Join(root, "retained.txt")
	writeTestFile(t, source, "source")
	writeTestFile(t, destination, "original")
	sourceInfo, err := security.PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	destinationInfo, err := security.PathIdentity(destination)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(destination, retained); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, destination, "replacement")
	if err := revalidateMoveState(source, destination, sourceInfo, destinationInfo, true); !errors.Is(err, ErrMovePathChanged) {
		t.Fatalf("same-type destination replacement returned %v", err)
	}
	if readTestFile(t, source) != "source" || readTestFile(t, retained) != "original" ||
		readTestFile(t, destination) != "replacement" {
		t.Fatal("destination revalidation changed an operand")
	}
}

func TestMoveRevalidationRefusesDistinctNamesForOneIdentity(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	destination := filepath.Join(root, "alias.txt")
	writeTestFile(t, source, "shared")
	if err := os.Link(source, destination); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			t.Skipf("the native test filesystem does not support hard links: %v", err)
		}
		t.Fatal(err)
	}
	sourceInfo, err := security.PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	destinationInfo, err := security.PathIdentity(destination)
	if err != nil {
		t.Fatal(err)
	}
	if err := revalidateMoveState(source, destination, sourceInfo, destinationInfo, true); !errors.Is(err, ErrSamePath) {
		t.Fatalf("shared file identity returned %v", err)
	}
	if readTestFile(t, source) != "shared" || readTestFile(t, destination) != "shared" {
		t.Fatal("shared-identity revalidation changed either name")
	}
}

func TestReadAndListWithholdResultsAfterTheSelectedEntryChanges(t *testing.T) {
	t.Parallel()

	const original = "original data"
	const replacement = "replacement data"
	for _, test := range []struct {
		name, operand string
		directory     bool
	}{
		{"read", "selected.txt", false},
		{"list", "selected", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			current := filepath.Join(root, test.operand)
			retained := filepath.Join(root, "retained")
			fixturePath := func(path string) string {
				if test.directory {
					return filepath.Join(path, "entry.txt")
				}
				return path
			}
			makeFixture := func(path, contents string) {
				t.Helper()
				if test.directory {
					if err := os.Mkdir(path, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				writeTestFile(t, fixturePath(path), contents)
			}
			makeFixture(current, original)
			files := mustNewLocalFileSystem(t, root)
			admissions, rechecks := 0, 0
			admit := func() error { admissions++; return nil }
			files.acquiredNative = func(relative string) {
				if admissions == 0 || relative != test.operand {
					return
				}
				rechecks++
				// The first recheck precedes native I/O. The second binds the
				// selected entry again before releasing the collected result.
				if rechecks == 2 {
					if err := os.Rename(current, retained); err != nil {
						t.Fatal(err)
					}
					makeFixture(current, replacement)
				}
			}
			if test.directory {
				entries, err := files.List(test.operand, admit)
				if entries != nil || !errors.Is(err, security.ErrConfigurationAccess) {
					t.Fatalf("list after losing its selected entry = %v, %v", entries, err)
				}
			} else {
				data, read, err := files.ReadMeasured(test.operand, 64, admit)
				if data != nil || read == nil || *read != uint64(len(original)) || !errors.Is(err, security.ErrConfigurationAccess) {
					t.Fatalf("read after losing its selected entry = %q, %v, %v", data, read, err)
				}
			}
			if admissions != 1 || rechecks != 2 {
				t.Fatalf("expected one admission and two native rechecks, got %d and %d", admissions, rechecks)
			}
			if readTestFile(t, fixturePath(retained)) != original || readTestFile(t, fixturePath(current)) != replacement {
				t.Fatal("late result refusal changed the original or replacement object")
			}
		})
	}
}

func TestNativeReadRequiresItsOpenedIdentityBeforeAdmission(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	const operand = "selected.txt"
	path, retained := filepath.Join(root, operand), filepath.Join(root, "retained.txt")
	writeTestFile(t, path, "original")
	files := mustNewLocalFileSystem(t, root)
	opening, rebound := false, false
	files.beforeNative = func(stage string) {
		if stage != "open" || opening {
			t.Fatalf("unexpected native transition %q", stage)
		}
		opening = true
	}
	bindings := 0
	files.acquiredNative = func(relative string) {
		if !opening || relative != operand {
			return
		}
		bindings++
		// Native open rechecks the path once. The second bind is the
		// independent check of the already acquired data handle.
		if bindings == 2 {
			if err := os.Rename(path, retained); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, path, "replacement")
			rebound = true
		}
	}
	content, count, err := files.ReadMeasured(operand, 80, func() error {
		t.Error("unproved opened identity reached read admission")
		return nil
	})
	if !rebound || content != nil || count != nil || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("read after losing the opened identity: rebound %t, content %q, count %v, error %v",
			rebound, content, count, err)
	}
	if readTestFile(t, path) != "replacement" || readTestFile(t, retained) != "original" {
		t.Fatal("read refusal altered a fixture file")
	}
}

func TestProtectedFilesystemSetWithholdsAllBackendsWhenARootIsRebound(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	configPath := filepath.Join(parent, "configuration.toml")
	writeTestFile(t, configPath, "selected configuration")
	loaded, err := security.PathIdentity(configPath)
	if err != nil {
		t.Fatal(err)
	}
	protected, err := security.BindConfigProtection(configPath, loaded)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{filepath.Join(parent, "first"), filepath.Join(parent, "second")}
	var bindings []*security.RootProtection
	for _, path := range paths {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		guard, err := security.NewPathGuard(path)
		if err != nil {
			t.Fatal(err)
		}
		binding, err := protected.BindRoot(guard, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		bindings = append(bindings, binding)
	}
	before, err := NewProtectedFileSystems(bindings, DefaultLimits())
	if err != nil || len(before) != 2 {
		t.Fatalf("control did not publish the two proved roots: %v", err)
	}
	previous := filepath.Join(parent, "retained")
	if err := os.Rename(paths[1], previous); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(paths[1], 0o700); err != nil {
		t.Fatal(err)
	}
	if current, err := NewProtectedFileSystems(bindings, DefaultLimits()); current != nil ||
		!errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("construction published an incomplete or rebound backend set: %v", err)
	}
	if entries, err := before[0].List("."); err != nil || len(entries) != 0 ||
		readTestFile(t, configPath) != "selected configuration" {
		t.Fatalf("denied publication changed the unaffected root or configuration: %v, %v", entries, err)
	}
}

func TestMissingEntryAtNativeBindingCannotReleaseDataOrAdmitEffects(t *testing.T) {
	t.Parallel()

	const selected = "selected"
	const original = "retained data"
	for _, operation := range []string{"read", "list", "copy", "move", "delete"} {
		t.Run(operation, func(t *testing.T) {
			root := t.TempDir()
			current := filepath.Join(root, selected)
			retained := filepath.Join(root, "retained")
			fixturePath := func(path string) string { return path }
			if operation == "list" {
				if err := os.Mkdir(current, 0o700); err != nil {
					t.Fatal(err)
				}
				fixturePath = func(path string) string { return filepath.Join(path, "entry.txt") }
			}
			writeTestFile(t, fixturePath(current), original)
			files := mustNewLocalFileSystem(t, root)
			withdrawn := false
			files.acquiredNative = func(relative string) {
				if relative != selected || withdrawn {
					return
				}
				if err := os.Rename(current, retained); err != nil {
					t.Fatal(err)
				}
				withdrawn = true
			}
			admit := func() error {
				t.Error("operation admitted an effect after losing its selected entry")
				return nil
			}
			var err error
			switch operation {
			case "read":
				var data []byte
				var observed *uint64
				data, observed, err = files.ReadMeasured(selected, 64, admit)
				if data != nil || observed != nil {
					t.Errorf("missing entry returned read data or an observation: %q, %v", data, observed)
				}
			case "list":
				var entries []Entry
				entries, err = files.List(selected, admit)
				if entries != nil {
					t.Errorf("missing directory returned entries: %v", entries)
				}
			case "copy":
				var counts CopyCounts
				counts, err = files.CopyMeasured(selected, "target", true, admit)
				if counts.Read != nil || counts.Written != nil {
					t.Errorf("missing source returned a transfer observation: %+v", counts)
				}
			case "move":
				err = files.Move(selected, "target", true, admit)
			case "delete":
				err = files.Delete(selected, false, admit)
			}
			if !withdrawn || !errors.Is(err, ErrNotFound) {
				t.Fatalf("operation after losing its native entry = %v, withdrawn = %t", err, withdrawn)
			}
			if contents := readTestFile(t, fixturePath(retained)); contents != original {
				t.Fatalf("operation changed the retained entry: %q", contents)
			}
			if _, err := os.Lstat(filepath.Join(root, "target")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("operation left a destination: %v", err)
			}
		})
	}
}

func TestTransferRevalidatesSourceAfterBindingDestination(t *testing.T) {
	t.Parallel()

	for _, operation := range []string{"copy", "move"} {
		t.Run(operation, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source.txt")
			destination := filepath.Join(root, "destination.txt")
			retained := filepath.Join(root, "retained.txt")
			writeTestFile(t, source, "original")
			writeTestFile(t, destination, "destination")
			files := mustNewLocalFileSystem(t, root)
			rebound := false
			files.acquiredNative = func(relative string) {
				if relative != "destination.txt" || rebound {
					return
				}
				if err := os.Rename(source, retained); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, source, "replacement")
				rebound = true
			}
			admit := func() error {
				t.Error("operation admitted an effect after its source changed")
				return nil
			}
			if operation == "copy" {
				counts, err := files.CopyMeasured("source.txt", "destination.txt", true, admit)
				if counts.Read != nil || counts.Written != nil || !errors.Is(err, security.ErrConfigurationAccess) {
					t.Fatalf("copy after source rebinding = %+v, %v", counts, err)
				}
			} else if err := files.Move("source.txt", "destination.txt", true, admit); !errors.Is(err, ErrMovePathChanged) {
				t.Fatalf("move after source rebinding = %v", err)
			}
			if !rebound || readTestFile(t, source) != "replacement" || readTestFile(t, retained) != "original" ||
				readTestFile(t, destination) != "destination" {
				t.Fatal("transfer missed the change or changed an operand")
			}
		})
	}
}

func TestMkdirPreservesAnEntryThatAppearsDuringNativeBinding(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	relative := filepath.Join("parent", "selected")
	path := filepath.Join(root, relative)
	files := mustNewLocalFileSystem(t, root)
	bound := false
	files.acquiredNative = func(current string) {
		if current == relative && !bound {
			writeTestFile(t, path, "existing file")
			bound = true
		}
	}
	created, err := files.Mkdir(relative, func() error {
		t.Error("mkdir admitted an effect on an entry that appeared after selection")
		return nil
	})
	if !bound || created || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("mkdir after its entry appeared = %t, %v, bound = %t", created, err, bound)
	}
	if contents := readTestFile(t, path); contents != "existing file" {
		t.Fatalf("refused mkdir changed the existing file: %q", contents)
	}
}

func TestListRechecksItsDirectoryBeforeReadingAfterAdmission(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	retained := filepath.Join(root, "retained")
	if err := os.Mkdir(selected, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(selected, "prior.txt"), "retained")
	files := mustNewLocalFileSystem(t, root)
	admitted := false
	entries, err := files.List("selected", func() error {
		admitted = true
		if err := os.Rename(selected, retained); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(selected, 0o700); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(selected, "current.txt"), "replacement")
		return nil
	})
	if !admitted || entries != nil || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("list after directory replacement during admission: admitted %t, entries %v, error %v", admitted, entries, err)
	}
	if readTestFile(t, filepath.Join(retained, "prior.txt")) != "retained" ||
		readTestFile(t, filepath.Join(selected, "current.txt")) != "replacement" {
		t.Fatal("refusal changed an independently bound directory")
	}
}

func TestRecursiveDeleteRechecksTheInventoriedEntryAfterAdmission(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	if err := os.Mkdir(tree, 0o700); err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(tree, "selected.txt")
	retained := filepath.Join(root, "retained.txt")
	writeTestFile(t, selected, "prior bytes")
	files := mustNewLocalFileSystem(t, root)
	admitted := false
	err := files.Delete("tree", true, func() error {
		admitted = true
		if err := os.Rename(selected, retained); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, selected, "replacement bytes")
		return nil
	})
	if !admitted || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("recursive delete after replacing the inventoried entry: admitted %t, error %v", admitted, err)
	}
	if readTestFile(t, retained) != "prior bytes" || readTestFile(t, selected) != "replacement bytes" {
		t.Fatal("refused recursive delete changed the original or replacement entry")
	}
}

func TestRecursiveDeleteRefusesIncompleteInventoryBeforeAdmission(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	if err := os.Mkdir(tree, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(tree, "selected.txt")
	other := filepath.Join(tree, "other.txt")
	retained := filepath.Join(root, "retained.txt")
	writeTestFile(t, target, "selected")
	writeTestFile(t, other, "other")
	files := mustNewLocalFileSystem(t, root)
	removedFromInventory := false
	files.acquiredNative = func(relative string) {
		if relative == filepath.Join("tree", "selected.txt") && !removedFromInventory {
			if err := os.Rename(target, retained); err != nil {
				t.Fatal(err)
			}
			removedFromInventory = true
		}
	}
	err := files.Delete("tree", true, func() error {
		t.Error("an incomplete inventory reached recursive deletion admission")
		return nil
	})
	if !removedFromInventory || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("recursive delete accepted an incomplete inventory: %t, %v", removedFromInventory, err)
	}
	if readTestFile(t, retained) != "selected" || readTestFile(t, other) != "other" {
		t.Fatal("refusal changed the selected or independent inventory entry")
	}
}

func TestRecursiveDeleteRefusesAnOpaqueProtectedDirectoryEnteringItsInventory(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	selected := filepath.Join(root, "selected")
	for _, dir := range []string{tree, selected} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	configPath := filepath.Join(selected, "config.toml")
	writeTestFile(t, configPath, "selected configuration")
	ordinary := filepath.Join(tree, "ordinary.txt")
	writeTestFile(t, ordinary, "ordinary data")
	loaded, err := security.PathIdentity(configPath)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := bindTestConfigProtection(guard, configPath, loaded)
	if err != nil {
		t.Fatal(err)
	}
	files := mustProtectedFileSystem(t, binding, DefaultLimits())
	carried := filepath.Join(tree, "carried")
	moved := false
	files.beforeNative = func(stage string) {
		if stage != "open" || moved {
			t.Fatalf("unexpected native transition while preparing inventory: %q", stage)
		}
		if err := os.Rename(selected, carried); err != nil {
			t.Fatal(err)
		}
		moved = true
	}
	err = files.Delete("tree", true, func() error {
		t.Error("recursive deletion reached admission after a protected directory entered its inventory")
		return nil
	})
	if !moved || !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("protected directory moved in during preparation: moved %t, error %v", moved, err)
	}
	if readTestFile(t, ordinary) != "ordinary data" ||
		readTestFile(t, filepath.Join(carried, "config.toml")) != "selected configuration" {
		t.Fatal("recursive deletion changed a protected or unrelated entry")
	}
}

func TestListWithholdsEntriesWhenAChildLosesItsNativeProof(t *testing.T) {
	t.Parallel()
	const name = "selected.txt"
	for _, test := range []struct {
		name        string
		binding     int
		replacement bool
		want        error
	}{
		{"missing before metadata", 1, false, ErrFileTypeDenied},
		{"replaced before release", 2, true, security.ErrConfigurationAccess},
	} {
		t.Run(test.name, func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent, "listing")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			selected, retained := filepath.Join(root, name), filepath.Join(parent, "retained.txt")
			writeTestFile(t, selected, "original")
			files := mustNewLocalFileSystem(t, root)
			bindings := 0
			files.acquiredNative = func(relative string) {
				if relative != name {
					return
				}
				bindings++
				if bindings == test.binding {
					if err := os.Rename(selected, retained); err != nil {
						t.Fatal(err)
					}
					if test.replacement {
						writeTestFile(t, selected, "replacement")
					}
				}
			}
			entries, err := files.List(".")
			if entries != nil || bindings != test.binding || !errors.Is(err, test.want) {
				t.Fatalf("listing after loss of child proof: entries = %v, bindings = %d, error = %v", entries, bindings, err)
			}
			if readTestFile(t, retained) != "original" {
				t.Fatal("list refusal changed the retained entry")
			}
			if test.replacement {
				if readTestFile(t, selected) != "replacement" {
					t.Fatal("list refusal changed the replacement entry")
				}
			} else if _, err := os.Stat(selected); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("list refusal changed the absent entry: %v", err)
			}
		})
	}
}

func TestMoveRequiresBothOperandIdentitiesAtItsAdmissionBoundary(t *testing.T) {
	t.Parallel()
	for _, selected := range []string{"source.txt", "target.txt"} {
		t.Run(selected, func(t *testing.T) {
			root := t.TempDir()
			source, target := filepath.Join(root, "source.txt"), filepath.Join(root, "target.txt")
			writeTestFile(t, source, "source")
			writeTestFile(t, target, "target")
			path, retained := filepath.Join(root, selected), filepath.Join(root, "retained.txt")
			original := strings.TrimSuffix(selected, ".txt")
			files := mustNewLocalFileSystem(t, root)
			checks := 0
			files.acquiredNative = func(relative string) {
				if relative != selected {
					return
				}
				checks++
				if checks == 2 {
					if err := os.Rename(path, retained); err != nil {
						t.Fatal(err)
					}
					writeTestFile(t, path, "replacement")
				}
			}
			admitted := false
			err := files.Move("source.txt", "target.txt", true, func() error {
				admitted = true
				return nil
			})
			if admitted || checks != 2 || !errors.Is(err, security.ErrConfigurationAccess) {
				t.Fatalf("move crossed an unproved operand: admitted %t, checks %d, error %v", admitted, checks, err)
			}
			other, otherText := source, "source"
			if selected == "source.txt" {
				other, otherText = target, "target"
			}
			if readTestFile(t, retained) != original || readTestFile(t, path) != "replacement" || readTestFile(t, other) != otherText {
				t.Fatal("refusal changed either original or the replacement")
			}
		})
	}
}

func TestRecursiveDeletePreservesAnEntryAppearingBeforeFinalRemoval(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "selected")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	identity, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	files := mustNewLocalFileSystem(t, root)
	entry := filepath.Join(path, "late.txt")
	attempts := 0
	files.beforeNative = func(stage string) {
		if stage == "remove" {
			attempts++
			writeTestFile(t, entry, "retained")
		}
	}
	var notEmpty error = syscall.ENOTEMPTY
	if runtime.GOOS == "windows" {
		notEmpty = syscall.Errno(145) // ERROR_DIR_NOT_EMPTY
	}
	if err := files.Delete("selected", true); attempts != 1 || !errors.Is(err, notEmpty) {
		t.Fatalf("delete with a late entry: native attempts = %d, error = %v", attempts, err)
	}
	if current, err := os.Stat(path); err != nil || !os.SameFile(identity, current) {
		t.Fatalf("the refused native removal changed the inventoried directory: %v", err)
	}
	if readTestFile(t, entry) != "retained" {
		t.Fatal("recursive delete erased an entry outside its inventory")
	}
}

func TestNamespaceEffectsRequireTheOriginalRootAfterAdmission(t *testing.T) {
	for _, operation := range []string{"mkdir", "delete", "move"} {
		t.Run(operation, func(t *testing.T) {
			parent := t.TempDir()
			root, retained := filepath.Join(parent, "data"), filepath.Join(parent, "retained")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			configPath := filepath.Join(parent, "settings.toml")
			writeTestFile(t, configPath, "trusted settings")
			writeTestFile(t, filepath.Join(root, "source.txt"), "original data")
			trusted, err := security.PathIdentity(configPath)
			if err != nil {
				t.Fatal(err)
			}
			guard, err := security.NewPathGuard(root)
			if err != nil {
				t.Fatal(err)
			}
			protection, err := bindTestConfigProtection(guard, configPath, trusted)
			if err != nil {
				t.Fatal(err)
			}
			files := mustProtectedFileSystem(t, protection, DefaultLimits())
			admissions := 0
			admit := func() error {
				admissions++
				if err := os.Rename(root, retained); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(root, 0o700); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(root, "source.txt"), "replacement data")
				return nil
			}
			switch operation {
			case "mkdir":
				var created bool
				created, err = files.Mkdir("created", admit)
				if created {
					t.Fatal("mkdir claimed an effect after losing its root")
				}
			case "delete":
				err = files.Delete("source.txt", false, admit)
			case "move":
				err = files.Move("source.txt", "moved.txt", false, admit)
			}
			if admissions != 1 || !errors.Is(err, security.ErrConfigurationAccess) {
				t.Fatalf("%s on an unbound root = %v, admissions = %d", operation, err, admissions)
			}
			if readTestFile(t, configPath) != "trusted settings" ||
				readTestFile(t, filepath.Join(root, "source.txt")) != "replacement data" ||
				readTestFile(t, filepath.Join(retained, "source.txt")) != "original data" {
				t.Fatal("the rejected operation changed a protected fixture")
			}
			for _, checked := range []string{root, retained} {
				entries, err := os.ReadDir(checked)
				if err != nil || len(entries) != 1 || entries[0].Name() != "source.txt" {
					t.Fatalf("the refused native effect changed the root inventory: %v, %v", entries, err)
				}
			}
		})
	}
}

func TestMoveWithholdsRenameWhenTheDestinationParentDisappearsDuringNativeBinding(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "destination")
	retained := filepath.Join(root, "retained")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "source.txt"), "source")
	writeTestFile(t, filepath.Join(parent, "marker.txt"), "retained")
	files := mustNewLocalFileSystem(t, root)
	admissions := 0
	moved := false
	files.acquiredNative = func(name string) {
		if admissions == 1 && name == "source.txt" && !moved {
			if err := os.Rename(parent, retained); err != nil {
				t.Fatal(err)
			}
			moved = true
		}
	}
	err := files.Move("source.txt", filepath.Join("destination", "new.txt"), false, func() error {
		admissions++
		return nil
	})
	if !moved || admissions != 1 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("move with missing native destination parent = %v, admitted = %d, fixture changed = %t", err, admissions, moved)
	}
	if readTestFile(t, filepath.Join(root, "source.txt")) != "source" ||
		readTestFile(t, filepath.Join(retained, "marker.txt")) != "retained" {
		t.Fatal("move altered a native operand after the destination parent disappeared")
	}
	if _, err := os.Lstat(filepath.Join(retained, "new.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("move followed the former native parent: %v", err)
	}
	if _, err := os.Lstat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("move recreated the missing native parent: %v", err)
	}
}
