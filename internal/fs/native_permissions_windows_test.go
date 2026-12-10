package fs

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func TestWindowsSharingDenialPreservesTransferOperands(t *testing.T) {
	t.Parallel()

	const sharingViolation syscall.Errno = 32
	for _, operation := range []string{"read", "copy", "overwrite"} {
		t.Run(operation, func(t *testing.T) {
			root := t.TempDir()
			source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
			writeTestFile(t, source, "source contents")
			writeTestFile(t, destination, "original destination")
			files := mustNewLocalFileSystem(t, root)
			probeRoot, err := os.OpenRoot(root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := probeRoot.Close(); err != nil {
					t.Error(err)
				}
			})
			lockedPath, share := destination, uint32(syscall.FILE_SHARE_READ|syscall.FILE_SHARE_DELETE)
			access, flags := uint32(syscall.GENERIC_READ), os.O_WRONLY
			if operation == "read" {
				// Hold the source for data I/O and reserve both data access modes.
				// Metadata queries and the delete share remain available.
				lockedPath, share = source, syscall.FILE_SHARE_DELETE
				access, flags = syscall.GENERIC_READ|syscall.GENERIC_WRITE, os.O_RDONLY
			}
			name, err := syscall.UTF16PtrFromString(lockedPath)
			if err != nil {
				t.Fatal(err)
			}
			handle, err := syscall.CreateFile(name, access, share, nil, syscall.OPEN_EXISTING,
				syscall.FILE_ATTRIBUTE_NORMAL, 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := syscall.CloseHandle(handle); err != nil {
					t.Error(err)
				}
			})
			// Match the rooted open and leaf handling used by the product.
			probe, err := probeRoot.OpenFile(filepath.Base(lockedPath), flags|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
			if probe != nil {
				_ = probe.Close()
			}
			if !errors.Is(err, sharingViolation) {
				t.Fatalf("fixture did not establish the native sharing denial: %v", err)
			}
			admit := func() error {
				t.Error("operation admitted an effect before opening the required handle")
				return nil
			}
			if operation == "read" {
				data, count, err := files.ReadMeasured("source.txt", 64, admit)
				if data != nil || count != nil || !errors.Is(err, sharingViolation) {
					t.Fatalf("read from a sharing-denied source = %q, %v, %v", data, count, err)
				}
				return
			}
			var completion IOCompletion
			if operation == "copy" {
				completion, err = files.CopyIO(t.Context(), "source.txt", "destination.txt", true, admit)
			} else {
				completion, err = files.WriteIO(t.Context(), "destination.txt", []byte("new contents"), true, admit)
			}
			if !errors.Is(err, IOOpenFailed) || completion.Cause != IOOpenFailed || completion.Effect != IONoEffect ||
				completion.ReadBytes != nil || completion.WrittenBytes != nil {
				t.Fatalf("%s to a sharing-denied destination = %+v, %v", operation, completion, err)
			}
			if readTestFile(t, source) != "source contents" || readTestFile(t, destination) != "original destination" {
				t.Fatalf("%s changed an operand after native sharing denial", operation)
			}
		})
	}
}

func TestWindowsDirectorySharingDenialPrecedesTreeEffects(t *testing.T) {
	t.Parallel()

	const sharingViolation syscall.Errno = 32
	root := t.TempDir()
	path := filepath.Join(root, "directory")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(path, "child.txt")
	writeTestFile(t, child, "retained")
	files := mustNewLocalFileSystem(t, root)
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.CloseHandle(handle); err != nil {
			t.Error(err)
		}
	})
	probe, err := os.Open(path)
	if probe != nil {
		_ = probe.Close()
	}
	if !errors.Is(err, sharingViolation) {
		t.Fatalf("fixture did not establish directory sharing denial: %v", err)
	}
	admit := func() error {
		t.Error("tree operation reached admission without a readable directory handle")
		return nil
	}
	if entries, err := files.List("directory", admit); entries != nil || !errors.Is(err, sharingViolation) {
		t.Fatalf("list with directory sharing denial = %v, %v", entries, err)
	}
	if err := files.scanTreeWithMeter(path, 8, func(string, os.DirEntry) error {
		t.Error("scan visited an entry without a readable directory handle")
		return nil
	}, nil); !errors.Is(err, sharingViolation) {
		t.Fatalf("scan with directory sharing denial = %v", err)
	}
	for _, recursive := range []bool{false, true} {
		if err := files.Delete("directory", recursive, admit); !errors.Is(err, sharingViolation) {
			t.Errorf("delete with directory sharing denial (recursive = %t) = %v", recursive, err)
		}
	}
	if err := files.Move("directory", "moved", false, admit); !errors.Is(err, sharingViolation) {
		t.Errorf("move with directory sharing denial = %v", err)
	}
	if got := readTestFile(t, child); got != "retained" {
		t.Fatalf("refused tree operations changed the child to %q", got)
	}
	if _, err := os.Lstat(filepath.Join(root, "moved")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused move created a destination: %v", err)
	}
}

func TestWindowsNamespaceSharingDenialAfterAdmissionPreservesEntries(t *testing.T) {
	t.Parallel()

	const sharingViolation syscall.Errno = 32
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	writeTestFile(t, source, "retained")
	files := mustNewLocalFileSystem(t, root)
	name, err := syscall.UTF16PtrFromString(source)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.CloseHandle(handle); err != nil {
			t.Error(err)
		}
	})
	for _, test := range []struct {
		name string
		run  func(func() error) error
	}{
		{"delete", func(admit func() error) error { return files.Delete("source.txt", false, admit) }},
		{"move", func(admit func() error) error { return files.Move("source.txt", "moved.txt", false, admit) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			err := test.run(func() error { calls++; return nil })
			if !errors.Is(err, sharingViolation) || calls != 1 {
				t.Fatalf("native namespace sharing refusal = %v, admission calls = %d", err, calls)
			}
			if contents := readTestFile(t, source); contents != "retained" {
				t.Fatalf("native refusal changed the source: %q", contents)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 || entries[0].Name() != "source.txt" {
				t.Fatalf("native refusal changed the directory: %v, %v", entries, err)
			}
		})
	}
}

func TestWindowsCopyRejectsHiddenRootAtNativeHandleValidation(t *testing.T) {
	root := t.TempDir()
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
	writeTestFile(t, source, "source contents")
	writeTestFile(t, destination, "original destination")
	files := mustNewLocalFileSystem(t, root)
	rootName, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	attributes, err := syscall.GetFileAttributes(rootName)
	if err != nil || attributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0 {
		t.Fatalf("fixture root was not initially visible: %#x, %v", attributes, err)
	}
	t.Cleanup(func() {
		if err := syscall.SetFileAttributes(rootName, attributes); err != nil {
			t.Error(err)
		}
	})
	stat := func(name string) os.FileInfo {
		t.Helper()
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	sourceBefore, destinationBefore := stat(source), stat(destination)
	intercepted := false
	var attributeErr error
	files.acquiredNative = func(name string) {
		if name == "source.txt" && !intercepted {
			intercepted = true
			attributeErr = syscall.SetFileAttributes(rootName, attributes|syscall.FILE_ATTRIBUTE_HIDDEN)
		}
	}
	admissions := 0
	admit := func() error { admissions++; return nil }
	counts, err := files.CopyMeasured("source.txt", "destination.txt", true, admit)
	if !intercepted || attributeErr != nil {
		t.Fatalf("fixture did not change root attributes after acquiring the handle: %v", attributeErr)
	}
	if !errors.Is(err, security.ErrOutsideRoot) || counts.Read != nil || counts.Written != nil || admissions != 0 {
		t.Fatalf("copy at a hidden root = %+v, %v, admissions = %d", counts, err, admissions)
	}
	if !os.SameFile(sourceBefore, stat(source)) || !os.SameFile(destinationBefore, stat(destination)) ||
		readTestFile(t, source) != "source contents" || readTestFile(t, destination) != "original destination" {
		t.Fatal("root validation failure changed an operand")
	}
	if err := syscall.SetFileAttributes(rootName, attributes); err != nil {
		t.Fatal(err)
	}
	counts, err = files.CopyMeasured("source.txt", "destination.txt", true, admit)
	want := uint64(len("source contents"))
	if err != nil || counts.Read == nil || *counts.Read != want || counts.Written == nil || *counts.Written != want || admissions != 1 ||
		readTestFile(t, destination) != "source contents" {
		t.Fatalf("copy after restoring root attributes = %+v, %v, admissions = %d", counts, err, admissions)
	}
}
