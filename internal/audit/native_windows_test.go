package audit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestWindowsStoreCreatesProtectedNodes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit")
	store, err := NewFileStore(path, "fixture", StoreLimits{12 << 10, 4 << 10, 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Append(t.Context(), [][]byte{[]byte("{\"value\":1}\n")}, true); err != nil {
		t.Fatal(err)
	}
	nodes := 0
	err = filepath.WalkDir(path, func(node string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		file, err := os.Open(node)
		if err != nil {
			return err
		}
		defer file.Close()
		if !ownedNode(file, entry.IsDir()) || !hasProtectedDACL(t, file) {
			t.Errorf("%s: expected an explicitly owned node with a protected DACL", entry.Name())
		}
		nodes++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if nodes != 7 {
		t.Fatalf("inspected %d nodes, want root, two coordination files, three partition directories and a segment", nodes)
	}
}

func hasProtectedDACL(t *testing.T, file *os.File) bool {
	t.Helper()
	type descriptorHeader struct {
		revision, reserved uint8
		control            uint16
	}
	var descriptor *descriptorHeader
	const fileObject = 1
	const daclSecurityInformation = 4
	status, _, _ := getSecurityInfo.Call(file.Fd(), fileObject, daclSecurityInformation,
		0, 0, 0, 0, uintptr(unsafe.Pointer(&descriptor)))
	if status != 0 || descriptor == nil {
		t.Fatalf("reading the DACL security descriptor: status %d", status)
	}
	defer func() { _, _ = syscall.LocalFree(syscall.Handle(uintptr(unsafe.Pointer(descriptor)))) }()
	const daclProtected = 0x1000
	return descriptor.control&daclProtected != 0
}

func TestWindowsRejectsExistingBroadAuditACL(t *testing.T) {
	actor, err := currentSID()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "audit")
	sddl, err := syscall.UTF16PtrFromString("O:" + actor + "D:P(A;OICI;FA;;;" + actor + ")(A;OICI;FR;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	var descriptor uintptr
	ok, _, callErr := convertDescriptor.Call(uintptr(unsafe.Pointer(sddl)), 1, uintptr(unsafe.Pointer(&descriptor)), 0)
	if ok == 0 {
		t.Fatal(callErr)
	}
	defer func() { _, _ = syscall.LocalFree(syscall.Handle(descriptor)) }()
	attributes := syscall.SecurityAttributes{SecurityDescriptor: descriptor}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	name, err := syscall.UTF16PtrFromString(`\\?\` + root)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.CreateDirectory(name, &attributes); err != nil {
		t.Fatal(err)
	}
	store, err := NewFileStore(root, "fixture", StoreLimits{12 << 10, 4 << 10, 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Maintain(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("existing store granted to unrelated identities: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, lockName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store data was created before access verification: %v", err)
	}
}

func TestWindowsStoreCreationWaitsForSafeParentPinning(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "audit")
	marker := filepath.Join(parent, "ordinary.txt")
	if err := os.WriteFile(marker, []byte("retained"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(parent)
	if err != nil {
		t.Fatal(err)
	}
	const deleteAccess = 0x10000
	handle, err := syscall.CreateFile(name, deleteAccess, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	held := true
	t.Cleanup(func() {
		if held {
			_ = syscall.CloseHandle(handle)
		}
	})
	store, err := NewFileStore(root, "pinned-parent", StoreLimits{12 << 10, 4 << 10, 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	line := []byte("{\"value\":1}\n")
	confirmations := 0
	appendLine := func() error {
		return store.appendRecords(t.Context(), []record{{data: line}}, true, func() { confirmations++ })
	}
	const sharingViolation syscall.Errno = 32
	if err := appendLine(); !errors.Is(err, sharingViolation) || confirmations != 0 {
		t.Fatalf("append with a conflicting parent handle: %v, confirmations = %d", err, confirmations)
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("audit root was created without the required native parent handles: %v", err)
	}
	if err := syscall.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	held = false
	if err := appendLine(); err != nil || confirmations != 1 {
		t.Fatalf("append after releasing the conflicting handle: %v, confirmations = %d", err, confirmations)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "retained" {
		t.Fatalf("native audit recovery changed an unrelated file: %v", err)
	}
}

func TestWindowsParentPinFailureReleasesVerifiedAncestors(t *testing.T) {
	base := t.TempDir()
	parent := filepath.Join(base, "existing")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(parent, "missing")
	handles, err := pinStoreParents(missing)
	if !errors.Is(err, os.ErrNotExist) || len(handles) != 0 {
		for _, handle := range handles {
			_ = syscall.CloseHandle(handle)
		}
		t.Fatalf("failed native pin returned %d handles: %v", len(handles), err)
	}
	moved := filepath.Join(base, "retained")
	if err := os.Rename(parent, moved); err != nil {
		t.Fatalf("the failed operation still pins an existing ancestor: %v", err)
	}
	if err := os.Rename(moved, parent); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(missing, 0o700); err != nil {
		t.Fatal(err)
	}
	handles, err = pinStoreParents(missing)
	for _, handle := range handles {
		if err := syscall.CloseHandle(handle); err != nil {
			t.Error(err)
		}
	}
	if err != nil || len(handles) == 0 {
		t.Fatalf("present directory chain did not acquire native pins: %v", err)
	}
}

func TestWindowsAuditRequiresAProvedDirectoryAndSecurityDescriptor(t *testing.T) {
	parent := t.TempDir()
	if err := makeOwnedStoreFixture(parent); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(parent, "audit")
	regular := filepath.Join(parent, "ordinary.txt")
	if err := os.WriteFile(regular, []byte("retained"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, path string }{
		{"volume root", filepath.VolumeName(store) + string(filepath.Separator)},
		{"regular file", regular},
	} {
		t.Run(test.name, func(t *testing.T) {
			handles, err := pinStoreParents(test.path)
			for _, handle := range handles {
				_ = syscall.CloseHandle(handle)
			}
			if !errors.Is(err, ErrUnavailable) || len(handles) != 0 {
				t.Fatalf("unusable parent chain returned handles: %v", err)
			}
		})
	}
	t.Run("attributes without a security descriptor", func(t *testing.T) {
		name, err := syscall.UTF16PtrFromString(store)
		if err != nil {
			t.Fatal(err)
		}
		const readAttributes = 0x80
		handle, err := syscall.CreateFile(name, readAttributes, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
			nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			t.Fatal(err)
		}
		limited := os.NewFile(uintptr(handle), store)
		defer limited.Close()
		if info, err := limited.Stat(); err != nil || !info.IsDir() {
			t.Fatalf("fixture lacked directory attributes: %v", err)
		}
		if privateACL(limited) {
			t.Fatal("attributes were accepted as evidence of a private DACL")
		}
		trusted, err := os.Open(store)
		if err != nil {
			t.Fatal(err)
		}
		defer trusted.Close()
		if !privateACL(trusted) || sameStoreParent(syscall.InvalidHandle, trusted) {
			t.Fatal("the fixture lacked a private DACL or accepted an unavailable pinned identity")
		}
	})
	t.Run("closed store root", func(t *testing.T) {
		root, err := os.OpenRoot(store)
		if err != nil {
			t.Fatal(err)
		}
		if err := root.Close(); err != nil {
			t.Fatal(err)
		}
		file, err := createStoreFile(root, "segment.jsonl")
		if file != nil {
			_ = file.Close()
		}
		if file != nil || !errors.Is(err, os.ErrClosed) {
			t.Fatalf("closed root allowed native child creation: %v", err)
		}
		if _, err := os.Stat(filepath.Join(store, "segment.jsonl")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("closed root created a native filesystem object: %v", err)
		}
	})
}

func TestWindowsAuditRetentionResumesAfterNativeRemovalRefusal(t *testing.T) {
	t.Parallel()
	const sharingViolation = syscall.Errno(32)
	expectNativeRetentionRemovalRefusal(t, sharingViolation, func(t *testing.T, segment string) func() {
		t.Helper()
		path, err := syscall.UTF16PtrFromString(`\\?\` + segment)
		if err != nil {
			t.Fatal(err)
		}
		handle, err := syscall.CreateFile(path, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
			nil, syscall.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		var once sync.Once
		release := func() {
			once.Do(func() {
				if err := syscall.CloseHandle(handle); err != nil {
					t.Error(err)
				}
			})
		}
		t.Cleanup(release)
		return release
	})
}

func TestWindowsAuditChildCreationRequiresALocalNameAndAVerifiedParent(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	if err := makeOwnedStoreFixture(parent); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "audit")
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	blocked, err := createStoreFile(root, "regular")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blocked.WriteString("retained"); err != nil {
		_ = blocked.Close()
		t.Fatal(err)
	}
	if err := blocked.Close(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, leaf string
	}{
		{"store root is not a child", "."},
		{"unverified missing parent", filepath.Join("missing", "event.jsonl")},
		{"regular file is not a parent", filepath.Join("regular", "event.jsonl")},
	} {
		t.Run(test.name, func(t *testing.T) {
			created, err := createStoreFile(root, test.leaf)
			if created != nil {
				_ = created.Close()
			}
			if created != nil || err == nil {
				t.Fatal("unproved native child was published")
			}
		})
	}
	if entries, err := os.ReadDir(path); err != nil || len(entries) != 1 || entries[0].Name() != "regular" {
		t.Fatalf("refused child creation changed the store: %v, %v", entries, err)
	}
	if got, err := os.ReadFile(filepath.Join(path, "regular")); err != nil || string(got) != "retained" {
		t.Fatalf("refused child creation changed the ordinary file: %v", err)
	}
}

func TestWindowsAuditSecureOpenRequiresEveryComponentToBeADirectory(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	if err := makeOwnedStoreFixture(parent); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "audit")
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	regular, err := createStoreFile(root, "ordinary.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err := regular.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"..", filepath.Join("ordinary.jsonl", "entry.jsonl")} {
		file, err := secureOpen(root, path, os.O_RDONLY, 0, false)
		if file != nil {
			_ = file.Close()
		}
		if file != nil || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("unproved native open returned a handle or unexpected error: %v", err)
		}
	}
	file, err := secureOpen(root, "ordinary.jsonl", os.O_RDONLY, 0, false)
	if err != nil {
		t.Fatalf("regular files remain valid final operands: %v", err)
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("validated final operand did not retain regular-file identity: %v", err)
	}
}
