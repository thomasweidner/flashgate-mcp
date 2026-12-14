//go:build windows

package security

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// WindowsFileID reports the volume and complete native ID of an open file.
func WindowsFileID(file *os.File) (uint64, [16]byte, error) {
	var info struct {
		Volume uint64
		File   [16]byte
	}
	const fileIDInfo = 18
	ok, _, _ := attributeTagInfo.Call(file.Fd(), fileIDInfo, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	runtime.KeepAlive(file)
	if ok == 0 || info.File == [16]byte{} {
		return 0, [16]byte{}, os.ErrPermission
	}
	return info.Volume, info.File, nil
}

// PathIdentity returns handle-based metadata so os.SameFile does not need
// to look up a Windows path again to obtain its ID.
func PathIdentity(path string) (os.FileInfo, error) {
	return openPathIdentity(path, 0)
}

// PathEntryIdentity returns handle-based metadata without following the final reparse point.
func PathEntryIdentity(path string) (os.FileInfo, error) {
	return openPathIdentity(path, syscall.FILE_FLAG_OPEN_REPARSE_POINT)
}

func openPathIdentity(path string, flags uint32) (os.FileInfo, error) {
	handle, err := openIdentityHandle(path, flags)
	if err != nil {
		return nil, err
	}
	return identityHandleInfo(path, handle)
}

func openIdentityHandle(path string, flags uint32) (syscall.Handle, error) {
	name := path
	if filepath.IsAbs(path) && len(filepath.VolumeName(path)) == 2 {
		name = `\\?\` + path
	}
	pointer, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return syscall.InvalidHandle, err
	}
	return syscall.CreateFile(pointer, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|
		syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, flags|syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

func identityHandleInfo(path string, handle syscall.Handle) (os.FileInfo, error) {
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	return file.Stat()
}

// captureLinkComponent opens the current entry without following the last
// component. The walker only needs the directory bit for an ordinary disk
// object. Reparse and other handles still use the full Go metadata path.
func captureLinkComponent(path string) (linkComponent, error) {
	handle, err := openIdentityHandle(path, syscall.FILE_FLAG_OPEN_REPARSE_POINT)
	if err != nil {
		return linkComponent{}, err
	}
	kind, err := syscall.GetFileType(handle)
	if err == nil && kind == syscall.FILE_TYPE_DISK {
		var metadata syscall.ByHandleFileInformation
		if err := syscall.GetFileInformationByHandle(handle, &metadata); err != nil {
			_ = syscall.CloseHandle(handle)
			return linkComponent{}, &os.PathError{Op: "GetFileInformationByHandle", Path: path, Err: err}
		}
		if metadata.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
			_ = syscall.CloseHandle(handle)
			return linkComponent{isDir: metadata.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0}, nil
		}
	}
	info, err := identityHandleInfo(path, handle)
	if err != nil {
		return linkComponent{}, err
	}
	return classifyLinkComponent(info), nil
}

func configPathEqual(left, right string) bool {
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

func configNameEqual(left, right string) bool {
	left, _, _ = strings.Cut(left, ":")
	return strings.EqualFold(strings.TrimRight(left, ". "), right)
}

func multipleLinks(path string, expected os.FileInfo) (bool, error) {
	name, err := syscall.UTF16PtrFromString(`\\?\` + path)
	if err != nil {
		return false, err
	}
	handle, err := syscall.CreateFile(name, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|
		syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return false, err
	}
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !os.SameFile(info, expected) {
		return false, ErrAuditPath
	}
	var node syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(handle, &node); err != nil {
		return false, err
	}
	return node.NumberOfLinks > 1, nil
}
