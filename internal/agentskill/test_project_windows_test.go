//go:build windows

package agentskill

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

func privateTestProject(t *testing.T) string {
	t.Helper()
	project := filepath.Join(t.TempDir(), "project")
	createWindowsFixtureDirectory(t, project, "FA", "")
	return project
}

func readonlyTestDirectory(t *testing.T, path string) {
	t.Helper()
	createWindowsFixtureDirectory(t, path, "FR", "")
}

func createWindowsFixtureDirectory(t *testing.T, project, ownerAccess, additional string) {
	t.Helper()
	actor, err := currentOwner()
	if err != nil {
		t.Fatal(err)
	}
	sddl, err := syscall.UTF16PtrFromString("O:" + actor + "D:P(A;OICI;" + ownerAccess + ";;;" + actor + ")" + additional)
	if err != nil {
		t.Fatal(err)
	}
	convert := syscall.NewLazyDLL("advapi32.dll").NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	var descriptor uintptr
	ok, _, err := convert.Call(uintptr(unsafe.Pointer(sddl)), 1, uintptr(unsafe.Pointer(&descriptor)), 0)
	if ok == 0 {
		t.Fatal(err)
	}
	defer func() { _, _ = syscall.LocalFree(syscall.Handle(descriptor)) }()
	attributes := syscall.SecurityAttributes{SecurityDescriptor: descriptor}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	name, err := syscall.UTF16PtrFromString(project)
	if err != nil {
		t.Fatal(err)
	}
	// Set the ACL on creation of the isolated fixture. Existing paths are
	// never changed to make the ownership checks pass.
	if err := syscall.CreateDirectory(name, &attributes); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsSkillScopeVerifiesWriteTrust(t *testing.T) {
	for _, row := range []struct {
		name, ace string
		deny      bool
	}{
		{"readonly peer", "(A;OICI;FR;;;WD)", false},
		{"writable peer", "(A;OICI;FW;;;WD)", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "project")
			createWindowsFixtureDirectory(t, path, "FA", row.ace)
			_, err := Manage("status", "codex", path)
			if row.deny != errors.Is(err, os.ErrPermission) || !row.deny && err != nil {
				t.Fatalf("unexpected scope admission: %v", err)
			}
		})
	}
	path := privateTestProject(t)
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	// A handle with no security-descriptor access must never establish
	// ownership, even when it points at a regular private directory.
	handle, err := syscall.CreateFile(name, 0, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	if ownedHandle(file, true) {
		t.Fatal("verified a descriptor without READ_CONTROL")
	}
	if _, err := file.Stat(); errors.Is(err, fs.ErrClosed) {
		t.Fatal("identity verification took ownership of its caller's handle")
	}
}

func TestWindowsAttributesAloneCannotOpenSkillAnchor(t *testing.T) {
	project := filepath.Join(t.TempDir(), "attributes-only")
	const attributesOnly = 0x001301a0
	// Allow reading attributes and traversing the fixture without listing.
	createWindowsFixtureDirectory(t, project, fmt.Sprintf("0x%08x", attributesOnly), "")
	if mask := windowsFixtureAccessMask(t, project); mask != attributesOnly {
		t.Fatalf("fixture DACL grants %#x, want %#x", mask, attributesOnly)
	}
	if info, err := os.Stat(project); err != nil || !info.IsDir() {
		t.Fatalf("directory attributes were unavailable: %v", err)
	}
	err := withNativeAnchor(project, func(*os.Root) error {
		t.Fatal("an attributes-only directory was opened for skill management")
		return nil
	})
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("attributes-only scope reported %v", err)
	}
}

func TestWindowsSkillAnchorFailsClosedWhenNativeAdmissionIsUnavailable(t *testing.T) {
	project := privateTestProject(t)
	previous := ntOpenFile
	ntOpenFile = syscall.NewLazyDLL("ntdll.dll").NewProc("FlashGateTestMissingDirectoryProcedure")
	t.Cleanup(func() { ntOpenFile = previous })
	err := withNativeAnchor(project, func(*os.Root) error {
		t.Fatal("skill management reached a directory without a native admission check")
		return nil
	})
	if !errors.Is(err, syscall.ERROR_PROC_NOT_FOUND) {
		t.Fatalf("unavailable native admission reported %v", err)
	}
}

func TestWindowsSkillDirectoryRejectsAnEmbeddedNUL(t *testing.T) {
	project := privateTestProject(t)
	handle, err := openWindowsSkillDirectory(project + "\x00trailing")
	if handle != 0 {
		_ = syscall.CloseHandle(handle)
		t.Fatal("native admission opened a truncated path")
	}
	if !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("invalid native path reported %v", err)
	}
}

func windowsFixtureAccessMask(t *testing.T, path string) uint32 {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.STANDARD_RIGHTS_READ, syscall.FILE_SHARE_READ,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.CloseHandle(handle) }()
	var dacl *aclHeader
	var descriptor syscall.Handle
	const fileObject, daclInformation = 1, 4
	result, _, _ := getSecurityInfo.Call(uintptr(handle), fileObject, daclInformation, 0, 0,
		uintptr(unsafe.Pointer(&dacl)), 0, uintptr(unsafe.Pointer(&descriptor)))
	if descriptor != 0 {
		defer func() { _, _ = syscall.LocalFree(descriptor) }()
	}
	if result != 0 || dacl == nil || dacl.count != 1 {
		t.Fatalf("expected one fixture DACL entry, error %d", result)
	}
	var ace *aceHeader
	ok, _, err := getACE.Call(uintptr(unsafe.Pointer(dacl)), 0, uintptr(unsafe.Pointer(&ace)))
	if ok == 0 || ace == nil || ace.kind != 0 || ace.size < 16 {
		t.Fatalf("expected an access-allowed fixture DACL entry: %v", err)
	}
	return ace.mask
}

func TestWindowsOpenMemberDoesNotCausePartialRemoval(t *testing.T) {
	project := privateTestProject(t)
	result := manageState(t, project, "install", stateInstalled)
	parent, state, previous := openSkillTestRoots(t, result.Target)
	memberPath := filepath.Join(result.Target, entryName)
	before, err := os.ReadFile(memberPath)
	if err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(memberPath)
	if err != nil {
		t.Fatal(err)
	}
	// An existing reader denies deletion of this member. A verified directory
	// move may preserve it in recovery. A denied move must leave it in place.
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	removed, removeErr := Manage("uninstall", "codex", project)
	if err := syscall.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	if removeErr != nil {
		const sharingViolation syscall.Errno = 32
		if !errors.Is(removeErr, sharingViolation) && !errors.Is(removeErr, fs.ErrPermission) {
			t.Fatalf("removal of an open member returned %v", removeErr)
		}
		if err := confirmManaged(parent, state, previous); err != nil {
			t.Fatalf("denied move changed the original installation: %v", err)
		}
	} else {
		checkRetainedSkill(t, removed, result)
		memberPath = filepath.Join(removed.RecoveryPath, entryName)
	}
	if after, err := os.ReadFile(memberPath); err != nil || digest(after) != digest(before) {
		t.Fatalf("removal changed the blocked member: %v", err)
	}
}
