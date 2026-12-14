//go:build linux && (amd64 || arm64)

package agentskill

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func withNativeAnchor(anchor string, use func(*os.Root) error) error {
	selected, err := bindLinuxAnchor(anchor)
	if err != nil {
		return err
	}
	defer selected.Close()
	root, err := openBoundLinuxRoot(selected)
	if err != nil {
		return err
	}
	defer root.Close()
	return use(root)
}

func bindLinuxAnchor(anchor string) (*os.File, error) {
	if !filepath.IsAbs(anchor) || filepath.Clean(anchor) != anchor || anchor == "/" {
		return nil, ErrTarget
	}
	const pathOnly = 0x200000 // Linux O_PATH permits search-only ancestors.
	const flags = pathOnly | syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	parent, err := syscall.Open("/", flags, 0)
	if err != nil {
		return nil, err
	}
	for component := range strings.SplitSeq(anchor[1:], "/") {
		fd, err := syscall.Openat(parent, component, flags, 0)
		_ = syscall.Close(parent)
		if err != nil {
			return nil, err
		}
		parent = fd
	}
	return os.NewFile(uintptr(parent), anchor), nil
}

func openBoundLinuxRoot(selected *os.File) (*os.Root, error) {
	expected, err := selected.Stat()
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(selected.Name())
	if err != nil {
		return nil, err
	}
	// Go opens os.Root by name. Verify its handle against the preceding
	// no-follow walk before any operation can use the selected directory.
	actual, err := root.Stat(".")
	if err != nil || !os.SameFile(expected, actual) {
		_ = root.Close()
		return nil, ErrTarget
	}
	return root, nil
}

func openOwned(root *os.Root, name string, directory bool) (*os.File, error) {
	parent, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	flags := syscall.O_RDONLY | syscall.O_NONBLOCK
	if directory {
		flags |= syscall.O_DIRECTORY
	}
	file, err := security.OpenLocalAt(parent, name, flags, 0)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = file.Close()
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	native, hasIdentity := info.Sys().(*syscall.Stat_t)
	if !hasIdentity || native.Uid != uint32(os.Geteuid()) || info.Mode().Perm()&0o022 != 0 ||
		(directory && !info.IsDir()) || (!directory && (!info.Mode().IsRegular() || native.Nlink != 1)) {
		return nil, os.ErrPermission
	}
	ok = true
	return file, nil
}

func nativeSkillIdentity(file *os.File, directory bool) (skillIdentity, error) {
	var bound syscall.Stat_t
	if err := syscall.Fstat(int(file.Fd()), &bound); err != nil || bound.Ino == 0 {
		return skillIdentity{}, errors.Join(err, ErrDrift)
	}
	identity := skillIdentity{Volume: bound.Dev}
	binary.LittleEndian.PutUint64(identity.File[:8], bound.Ino)
	if !directory {
		identity.Change = [2]int64{bound.Ctim.Sec, bound.Ctim.Nsec}
	}
	return identity, nil
}

func moveAbsent(source *os.Root, oldName string, target *os.Root, newName string) error {
	oldParent, err := source.Open(".")
	if err != nil {
		return err
	}
	defer oldParent.Close()
	newParent, err := target.Open(".")
	if err != nil {
		return err
	}
	defer newParent.Close()
	oldPath, err := syscall.BytePtrFromString(oldName)
	if err != nil {
		return err
	}
	newPath, err := syscall.BytePtrFromString(newName)
	if err != nil {
		return err
	}
	var errno syscall.Errno
	// Linux renameat2 with RENAME_NOREPLACE. The released ABIs use
	// different syscall numbers for the same directory-relative operation.
	if runtime.GOARCH == "amd64" {
		_, _, errno = syscall.Syscall6(316, oldParent.Fd(), uintptr(unsafe.Pointer(oldPath)),
			newParent.Fd(), uintptr(unsafe.Pointer(newPath)), 1, 0)
	} else {
		_, _, errno = syscall.Syscall6(276, oldParent.Fd(), uintptr(unsafe.Pointer(oldPath)),
			newParent.Fd(), uintptr(unsafe.Pointer(newPath)), 1, 0)
	}
	runtime.KeepAlive(oldParent)
	runtime.KeepAlive(newParent)
	if errno != 0 {
		return errno
	}
	return nil
}
