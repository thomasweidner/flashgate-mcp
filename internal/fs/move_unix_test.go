//go:build !windows

package fs

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestUnixCrossVolumeErrorClassification(t *testing.T) {
	if !isCrossVolumeError(syscall.EXDEV) {
		t.Fatal("expected EXDEV to be classified")
	}
}

func TestUnixVolumeCheckPreservesMetadataFailures(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	writeTestFile(t, source, "retained")
	missing := filepath.Join(root, "missing")
	if same, err := pathsOnSameVolume(missing, source); same || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("volume check of missing source = %t, %v", same, err)
	}
	if same, err := pathsOnSameVolume(source, filepath.Join(source, "child")); same || !errors.Is(err, syscall.ENOTDIR) {
		t.Fatalf("volume check through a regular file = %t, %v", same, err)
	}
	if same, err := pathsOnSameVolume(source, filepath.Join(missing, "child")); !same || err != nil {
		t.Fatalf("volume check with existing ancestor = %t, %v", same, err)
	}
	if data := readTestFile(t, source); data != "retained" {
		t.Fatalf("volume checks changed the source to %q", data)
	}
}
