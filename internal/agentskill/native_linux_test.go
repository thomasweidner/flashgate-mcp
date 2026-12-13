//go:build linux && (amd64 || arm64)

package agentskill

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxSkillAnchorRejectsLinksAndRebinding(t *testing.T) {
	project := privateTestProject(t)
	chosen := filepath.Join(project, "chosen")
	if err := os.Mkdir(chosen, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(project, "alias")
	if err := os.Symlink(chosen, alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(chosen, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, anchor := range []string{"relative", alias, filepath.Join(alias, "child")} {
		if err := withNativeAnchor(anchor, func(*os.Root) error {
			t.Fatalf("opened unbound directory %q", anchor)
			return nil
		}); err == nil {
			t.Fatalf("accepted unbound directory %q", anchor)
		}
	}
	selected, err := bindLinuxAnchor(chosen)
	if err != nil {
		t.Fatal(err)
	}
	defer selected.Close()
	if err := os.Rename(chosen, filepath.Join(project, "retained")); err != nil {
		t.Fatal(err)
	}
	if root, err := openBoundLinuxRoot(selected); !errors.Is(err, os.ErrNotExist) {
		if root != nil {
			_ = root.Close()
		}
		t.Fatalf("accepted missing bound directory: %v", err)
	}
	if err := os.Mkdir(chosen, 0o700); err != nil {
		t.Fatal(err)
	}
	if root, err := openBoundLinuxRoot(selected); !errors.Is(err, ErrTarget) {
		if root != nil {
			_ = root.Close()
		}
		t.Fatalf("accepted a different directory at the bound name: %v", err)
	}
	if err := selected.Close(); err != nil {
		t.Fatal(err)
	}
	if root, err := openBoundLinuxRoot(selected); !errors.Is(err, os.ErrClosed) {
		if root != nil {
			_ = root.Close()
		}
		t.Fatalf("accepted a closed binding: %v", err)
	}
}
