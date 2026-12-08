package fs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func TestCheckFileRejectsCollisionAndReplacement(t *testing.T) {
	root := t.TempDir()
	files, err := NewLocalFileSystem(root)
	if err != nil {
		t.Fatal(err)
	}
	const name = "FlashGate_Test_native.txt"
	path := filepath.Join(root, name)
	admit := func() error { return nil }
	file, completion, err := files.CreateCheckFile(t.Context(), name, []byte("first"), admit)
	if err != nil || file == nil || completion.Effect != IOComplete {
		t.Fatalf("owned create: %+v, %v", completion, err)
	}
	if copy, completion, err := files.CreateCheckFile(t.Context(), name, []byte("new"), admit); copy != nil ||
		completion.Effect != IONoEffect || !errors.Is(err, ErrFileExists) {
		t.Fatalf("exclusive collision: %+v, %v", completion, err)
	}
	read, readCount, err := files.ReadCheckFile(name, 5, file, admit)
	if err != nil || readCount == nil || *readCount != 5 || string(read) != "first" {
		t.Fatalf("read native result: %v, %q, %v", readCount, read, err)
	}
	if err := os.Rename(path, filepath.Join(root, "first.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := files.ReadCheckFile(name, 5, file, admit); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("read accepted a replacement: %v", err)
	}
	if err := files.RemoveCheckFile(name, file, admit); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("cleanup accepted a replacement: %v", err)
	}
	remaining, err := os.ReadFile(path)
	if err != nil || string(remaining) != "other" {
		t.Fatalf("replacement was changed: %q, %v", remaining, err)
	}
}

func TestCheckFileAdmissionRequiresUnusedRootLeafAndOwnership(t *testing.T) {
	root := t.TempDir()
	files, err := NewLocalFileSystem(root)
	if err != nil {
		t.Fatal(err)
	}
	const name = "FlashGate_Test_native.txt"
	if err := files.CheckCreateFile(name, 5); err != nil {
		t.Fatalf("unused root leaf was refused: %v", err)
	}
	if err := files.CheckCreateFile(name, 0); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("unusable data size: %v", err)
	}
	if err := files.CheckCreateFile(filepath.Join("child", name), 5); !errors.Is(err, ErrFileTypeDenied) {
		t.Fatalf("non-root probe was admitted: %v", err)
	}
	path := filepath.Join(root, name)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := files.CheckCreateFile(name, 5); !errors.Is(err, ErrFileExists) {
		t.Fatalf("existing directory was not a collision: %v", err)
	}
	admit := func() error { t.Fatal("unowned object reached native admission"); return nil }
	if _, _, err := files.ReadCheckFile(name, 5, nil, admit); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("missing ownership did not prevent read: %v", err)
	}
	if err := files.RemoveCheckFile(name, nil, admit); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("missing ownership did not prevent removal: %v", err)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("preexisting directory was affected: %v", err)
	}
}
