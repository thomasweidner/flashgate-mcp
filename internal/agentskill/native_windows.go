//go:build windows

package agentskill

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func withNativeAnchor(anchor string, use func(*os.Root) error) error {
	// The existing Windows config path binder pins every existing directory
	// in the selected anchor chain. The placeholder is never opened or made.
	return config.WithTrustedUserConfigParent(filepath.Join(anchor, Name), func(path string) error {
		root, err := os.OpenRoot(filepath.Dir(path))
		if err != nil {
			return err
		}
		defer root.Close()
		return use(root)
	})
}

var (
	getSecurityInfo = syscall.NewLazyDLL("advapi32.dll").NewProc("GetSecurityInfo")
	getACE          = syscall.NewLazyDLL("advapi32.dll").NewProc("GetAce")
)

type aclHeader struct {
	revision, reserved uint8
	size, count, tail  uint16
}

type aceHeader struct {
	kind, flags uint8
	size        uint16
	mask        uint32
}

var currentOwner = sync.OnceValues(func() (string, error) {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String()
})

func openOwned(root *os.Root, name string, directory bool) (*os.File, error) {
	file, err := root.OpenFile(name, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	if !ownedHandle(file, directory) {
		_ = file.Close()
		return nil, os.ErrPermission
	}
	return file, nil
}

func ownedHandle(file *os.File, directory bool) bool {
	var info syscall.ByHandleFileInformation
	kind, err := syscall.GetFileType(syscall.Handle(file.Fd()))
	if err != nil || kind != syscall.FILE_TYPE_DISK ||
		syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &info) != nil ||
		info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		directory != (info.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0) ||
		(!directory && info.NumberOfLinks != 1) {
		return false
	}
	expected, err := currentOwner()
	if err != nil {
		return false
	}
	var owner *syscall.SID
	var dacl *aclHeader
	var descriptor syscall.Handle
	const fileObject, ownerAndDACL = 1, 5
	result, _, _ := getSecurityInfo.Call(file.Fd(), fileObject, ownerAndDACL,
		uintptr(unsafe.Pointer(&owner)), 0, uintptr(unsafe.Pointer(&dacl)), 0,
		uintptr(unsafe.Pointer(&descriptor)))
	runtime.KeepAlive(file)
	if descriptor != 0 {
		defer func() { _, _ = syscall.LocalFree(descriptor) }()
	}
	if result != 0 || owner == nil || dacl == nil || dacl.count > 128 {
		return false
	}
	actual, err := owner.String()
	if err != nil || actual != expected {
		return false
	}
	// Generic write/all, owner/DACL changes, delete and file/directory writes.
	const mutationRights = 0x500d0156
	const inheritOnly = 0x08
	for index := range dacl.count {
		var ace *aceHeader
		ok, _, _ := getACE.Call(uintptr(unsafe.Pointer(dacl)), uintptr(index), uintptr(unsafe.Pointer(&ace)))
		if ok == 0 || ace == nil || ace.size < 16 {
			return false
		}
		switch ace.kind {
		case 0:
			if ace.flags&inheritOnly != 0 || ace.mask&mutationRights == 0 {
				continue
			}
			sid := (*syscall.SID)(unsafe.Add(unsafe.Pointer(ace), unsafe.Sizeof(aceHeader{})))
			account, err := sid.String()
			if err != nil || account != expected && account != "S-1-5-18" && account != "S-1-5-32-544" {
				return false
			}
		case 1:
			// A denied access entry cannot broaden the installed directory.
		default:
			return false
		}
	}
	return true
}

func nativeSkillIdentity(file *os.File, _ bool) (skillIdentity, error) {
	volume, id, err := security.WindowsFileID(file)
	if err != nil {
		return skillIdentity{}, errors.Join(err, ErrDrift)
	}
	return skillIdentity{Volume: volume, File: id}, nil
}

func moveAbsent(source *os.Root, oldName string, target *os.Root, newName string) error {
	return config.WithTrustedUserConfigParent(filepath.Join(source.Name(), oldName), func(oldPath string) error {
		return config.WithTrustedUserConfigParent(filepath.Join(target.Name(), newName), func(newPath string) error {
			if !sameWindowsDirectory(source) || !sameWindowsDirectory(target) {
				return os.ErrPermission
			}
			from, fromErr := syscall.UTF16PtrFromString("\\\\?\\" + oldPath)
			to, toErr := syscall.UTF16PtrFromString("\\\\?\\" + newPath)
			if err := errors.Join(fromErr, toErr); err != nil {
				return err
			}
			// MoveFile rejects an existing destination, including an empty directory.
			if err := syscall.MoveFile(from, to); err != nil {
				return &os.LinkError{Op: "move absent skill", Old: oldPath, New: newPath, Err: err}
			}
			return nil
		})
	})
}

func sameWindowsDirectory(root *os.Root) bool {
	bound, err := root.Stat(".")
	if err != nil {
		return false
	}
	current, err := security.PathEntryIdentity(root.Name())
	return err == nil && current.IsDir() && os.SameFile(bound, current)
}
