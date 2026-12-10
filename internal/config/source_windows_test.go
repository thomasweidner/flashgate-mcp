//go:build windows

package config

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/testconfig"
)

func TestWindowsConfigPaths(t *testing.T) {
	t.Parallel()
	path, err := defaultPath(SystemService)
	if err != nil || path != "C:\\ProgramData\\FlashGate\\flashgate_config.toml" {
		t.Fatalf("invalid Windows service default: %v", err)
	}
	for _, path := range []string{
		"C:relative.toml", "\\\\server\\share\\config.toml", "\\\\?\\C:\\config.toml",
		"C:\\folder\\..\\config.toml", "C:\\config.toml:secret", "C:\\CON.toml",
		"C:\\folder.\\config.toml", "C:\\",
	} {
		if _, _, ok := splitWindowsPath(path); ok {
			t.Fatalf("unsafe Windows source accepted: %q", path)
		}
	}
	if volume, parts, ok := splitWindowsPath("C:/A Profile/flashgate_config.toml"); !ok || volume != "C:" || len(parts) != 2 {
		t.Fatal("ordinary absolute Windows path rejected")
	}
}

func TestWindowsRejectsJunction(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	testconfig.Write(t, filepath.Join(target, "config.toml"), []byte(documentWithRoot(t, target)))
	junction := filepath.Join(dir, "junction")
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", junction, target)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("junction fixture unavailable: %v %s", err, output)
	}
	_, err := Load(Source{Role: Direct, Path: filepath.Join(junction, "config.toml")})
	assertCategory(t, err, CategoryUntrustedConfig)
}
func TestWindowsConfigurationSharingAndRoles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	testconfig.Write(t, path, []byte("[runtime]\nmode = \"service\"\n"+documentWithRoot(t, dir)))
	if _, err := Load(Source{Role: SystemService, Path: path}); err != nil {
		t.Fatalf("OS-readable service configuration did not load: %v", err)
	}
	_, err := Load(Source{Role: Direct, Path: path})
	assertCategory(t, err, CategoryUnsupportedRuntime)

	err = withTrustedConfig(path, func(*os.File) error {
		writer, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err == nil {
			_ = writer.Close()
			t.Error("writer opened during the configuration read")
		} else if !errors.Is(err, syscall.Errno(32)) {
			t.Errorf("expected sharing violation, got %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWindowsTrustedNodeRequiresTheExactNativeHandleAndPath(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config.toml")
	testconfig.Write(t, path, []byte(documentWithRoot(t, root)))
	handle, err := openWindowsNode(path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.CloseHandle(handle); err != nil {
			t.Error(err)
		}
	})
	const invalidHandle syscall.Errno = 6
	for _, test := range []struct {
		name, path string
		handle     syscall.Handle
		directory  bool
		want       error
	}{
		{"absent handle", path, syscall.InvalidHandle, false, invalidHandle},
		{"wrong object kind", path, handle, true, os.ErrPermission},
		{"wrong native path", filepath.Join(root, "other.toml"), handle, false, os.ErrPermission},
		{"bound file", path, handle, false, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := verifyWindowsNode(test.handle, test.path, test.directory); !errors.Is(err, test.want) {
				t.Fatalf("trusted node verification = %v, want %v", err, test.want)
			}
		})
	}
}

func TestWindowsConfigReaderRejectsAnOversizedNativeDocumentBeforeDecoding(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "config.toml")
	small := []byte(documentWithRoot(t, root))
	large := append(bytes.Clone(small), []byte("\n#")...)
	large = append(large, bytes.Repeat([]byte{'x'}, MaxDocumentBytes)...)
	testconfig.Write(t, path, large)
	document, err := readTrustedConfig(path, Direct)
	assertCategory(t, err, CategoryInvalidConfig)
	if document.data != nil || document.info != nil {
		t.Fatal("oversized input exposed a partially bound document")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, large) {
		t.Fatalf("size refusal changed the native configuration: %v", err)
	}
	if err := os.Truncate(path, int64(len(small))); err != nil {
		t.Fatal(err)
	}
	document, err = readTrustedConfig(path, Direct)
	if err != nil || document.info == nil || !bytes.Equal(document.data, small) {
		t.Fatalf("bounded input did not produce the native configuration proof: %v", err)
	}
}
