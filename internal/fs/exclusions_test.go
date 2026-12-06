package fs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func protectedTestExclusions(t *testing.T, dataRoot, patterns string, follow bool) *LocalFileSystem {
	t.Helper()
	source := filepath.Join(t.TempDir(), "active.toml")
	if err := os.WriteFile(source, []byte("protected"), 0o600); err != nil {
		t.Fatal(err)
	}
	document := "[files]\ndefault_root_id='work'\n[files.work]\npath=" + strconv.Quote(filepath.ToSlash(dataRoot)) +
		"\nexcluded_paths=" + patterns + "\n"
	cfg, err := config.Decode([]byte(document), config.Direct)
	if err != nil {
		t.Fatal(err)
	}
	info, err := security.PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuardWithPolicy(dataRoot, security.Policy{FollowSymlinks: follow})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := bindTestConfigProtection(guard, source, info)
	if err != nil {
		t.Fatal(err)
	}
	backends, err := NewProtectedRootFileSystemsWithExclusions([]*security.RootProtection{binding},
		[]Limits{DefaultLimits()}, []config.PathExclusions{cfg.Files().Roots()[0].Excluded})
	if err != nil {
		t.Fatal(err)
	}
	return backends[0]
}

func TestExclusionProjectedMoveRechecksBeforeRename(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	f := protectedTestExclusions(t, root, "['dest/late']", false)
	f.beforeNative = func(stage string) {
		if stage == "rename" {
			if err := os.Mkdir(filepath.Join(source, "late"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.Move("source", "dest", false); !errors.Is(err, ErrPathExcluded) {
		t.Fatalf("projected descendant introduced at rename boundary: %v", err)
	}
	if _, err := os.Stat(filepath.Join(source, "late")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "dest")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked rename reached the destination: %v", err)
	}
}

func TestExclusionRechecksLinkDriftBeforeTruncate(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"excluded", "ordinary"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link, replacement := filepath.Join(root, "selected"), filepath.Join(root, "replacement")
	if err := os.Symlink("ordinary", link); err != nil {
		t.Skipf("relative symlink fixture unavailable: %v", err)
	}
	if err := os.Symlink("excluded", replacement); err != nil {
		t.Fatal(err)
	}
	f := protectedTestExclusions(t, root, "['excluded']", true)
	f.beforeNative = func(stage string) {
		if stage == "truncate" {
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(replacement, link); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.Write("selected", []byte("changed"), true); !errors.Is(err, security.ErrConfigurationAccess) {
		t.Fatalf("expected drift to stop truncation: %v", err)
	}
	for _, name := range []string{"excluded", "ordinary"} {
		if b, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(b) != name {
			t.Fatalf("drift reached an effect: %v", err)
		}
	}
}

func TestAuthorizationAtNativeAcquisitionBoundary(t *testing.T) {
	root := t.TempDir()
	const ordinary = "fixture-data"
	const protected = "protected-fixture-data"
	for name, content := range map[string]string{"ordinary": ordinary, "protected-source": protected, "protected-target": protected} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := protectedTestExclusions(t, root, "['protected-*']", false)
	var boundaries []string
	f.beforeNative = func(stage string) { boundaries = append(boundaries, stage) }

	t.Run("allowed-read", func(t *testing.T) {
		boundaries = nil
		content, count, err := f.ReadMeasured("ordinary", 1024)
		if err != nil || string(content) != ordinary || count == nil ||
			*count != uint64(len(ordinary)) || !slices.Equal(boundaries, []string{"open"}) {
			t.Fatalf("allowed native read returned %q, count %v, error %v, boundaries %v", content, count, err, boundaries)
		}
	})
	t.Run("excluded-read", func(t *testing.T) {
		boundaries = nil
		content, count, err := f.ReadMeasured("protected-source", 1024)
		if !errors.Is(err, ErrPathExcluded) || content != nil || count != nil || len(boundaries) != 0 {
			t.Fatalf("excluded read returned content length %d, count %v, error %v, boundaries %v", len(content), count, err, boundaries)
		}
	})
	t.Run("admission-after-open", func(t *testing.T) {
		boundaries = nil
		rejected := errors.New("fixture admission denied")
		checks := 0
		content, count, err := f.ReadMeasured("ordinary", 1024, func() error {
			checks++
			if !slices.Equal(boundaries, []string{"open"}) {
				t.Errorf("read admission ran at %v, want the native open boundary", boundaries)
			}
			return rejected
		})
		if !errors.Is(err, rejected) || content != nil || count != nil || checks != 1 ||
			!slices.Equal(boundaries, []string{"open"}) {
			t.Fatalf("late admission returned content length %d, count %v, error %v, checks %d, boundaries %v",
				len(content), count, err, checks, boundaries)
		}
	})
	for _, pair := range []struct{ source, target string }{
		{"protected-source", "untouched-copy"}, {"ordinary", "protected-target"},
	} {
		t.Run("excluded-copy/"+pair.source+"/"+pair.target, func(t *testing.T) {
			boundaries = nil
			count, err := f.CopyMeasured(pair.source, pair.target, true)
			if !errors.Is(err, ErrPathExcluded) || count.Read != nil || count.Written != nil || len(boundaries) != 0 {
				t.Fatalf("excluded copy returned counts %+v, error %v, boundaries %v", count, err, boundaries)
			}
			if _, err := os.Lstat(filepath.Join(root, "untouched-copy")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("excluded copy created a destination: %v", err)
			}
			content, err := os.ReadFile(filepath.Join(root, "protected-target"))
			if err != nil || string(content) != protected {
				t.Fatalf("excluded copy changed the protected target: %v", err)
			}
		})
	}
	t.Run("allowed-copy", func(t *testing.T) {
		boundaries = nil
		count, err := f.CopyMeasured("ordinary", "allowed-copy", false)
		if err != nil || count.Read == nil || *count.Read != uint64(len(ordinary)) ||
			count.Written == nil || *count.Written != uint64(len(ordinary)) ||
			!slices.Equal(boundaries, []string{"open", "open"}) {
			t.Fatalf("allowed copy returned counts %+v, error %v, boundaries %v", count, err, boundaries)
		}
		content, err := os.ReadFile(filepath.Join(root, "allowed-copy"))
		if err != nil || string(content) != ordinary {
			t.Fatalf("wrong allowed copy destination: %v", err)
		}
	})
}

func TestAuthorizationOfEachNativeMkdirEffect(t *testing.T) {
	denied := errors.New("fixture effect denied")
	for _, tc := range []struct {
		name                      string
		denyAt, admissions, steps int
	}{
		{"deny-first", 1, 1, 0},
		{"deny-dependent-step", 2, 2, 1},
		{"allow-both", 0, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			f := mustNewLocalFileSystem(t, root)
			admissions, steps := 0, 0
			f.beforeNative = func(stage string) {
				if stage != "mkdir" {
					t.Errorf("unexpected native boundary %q", stage)
				}
				steps++
			}
			created, err := f.Mkdir("parent/child", func() error {
				admissions++
				if steps != admissions-1 {
					t.Errorf("step %d admission observed %d native effects", admissions, steps)
				}
				if admissions == tc.denyAt {
					return denied
				}
				return nil
			})
			allowed := tc.denyAt == 0
			if (allowed && err != nil) || (!allowed && !errors.Is(err, denied)) ||
				created != allowed || admissions != tc.admissions || steps != tc.steps {
				t.Fatalf("mkdir returned %t, %v with %d admissions and %d native boundaries", created, err, admissions, steps)
			}
			var names []string
			err = filepath.WalkDir(root, func(path string, item os.DirEntry, err error) error {
				if err == nil && path != root {
					relative, err := filepath.Rel(root, path)
					if err != nil {
						return err
					}
					if !item.IsDir() {
						t.Errorf("unexpected non-directory effect %q", relative)
					}
					names = append(names, filepath.ToSlash(relative))
				}
				return err
			})
			if want := []string{"parent", "parent/child"}[:tc.steps]; err != nil || !slices.Equal(names, want) {
				t.Fatalf("visible partial state %v, error %v, want %v", names, err, want)
			}
		})
	}
}
