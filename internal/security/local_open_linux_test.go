//go:build linux

package security

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenLocalAtRejectsUnrepresentableNameBeforeNativeIO(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	const name = "fixture"
	writeSecurityTestFile(t, filepath.Join(root, name), "bound data")
	parent, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = parent.Close() })

	refused, err := OpenLocalAt(parent, name+"\x00suffix", os.O_RDONLY, 0)
	if refused != nil {
		_ = refused.Close()
		t.Fatal("an unrepresentable name opened a file handle")
	}
	if !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("unrepresentable name returned %v", err)
	}
	file, err := OpenLocalAt(parent, name, os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "bound data" {
		t.Fatalf("read after refusal = %q, %v", data, err)
	}
}

func TestOpenLocalAtPreservesNoFollowOnTheLeaf(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeSecurityTestFile(t, filepath.Join(root, "fixture"), "bound data")
	if err := os.Symlink("fixture", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	parent, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = parent.Close() })
	refused, err := OpenLocalAt(parent, "link", os.O_RDONLY, 0)
	if refused != nil {
		_ = refused.Close()
		t.Fatal("native open returned a handle for a link")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("native open of a link returned %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "fixture")); err != nil || string(data) != "bound data" {
		t.Fatalf("refusal changed the file: %v", err)
	}
}
