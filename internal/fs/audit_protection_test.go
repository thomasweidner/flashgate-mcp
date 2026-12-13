package fs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func auditProtectedFilesystem(t *testing.T, root string, links bool, rules ...config.PathExclusions) *LocalFileSystem {
	t.Helper()
	source := filepath.Join(t.TempDir(), "settings.toml")
	writeTestFile(t, source, "fixture configuration")
	identity, err := security.PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := security.BindConfigProtection(source, identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := protection.ProtectAuditTree(filepath.Join(root, "reserved")); err != nil {
		t.Fatal(err)
	}
	guard, err := security.NewPathGuardWithPolicy(root, security.Policy{FollowSymlinks: links})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := protection.BindRoot(guard, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	filesystems, err := NewProtectedRootFileSystemsWithExclusions([]*security.RootProtection{binding}, []Limits{DefaultLimits()}, rules)
	if err != nil {
		t.Fatal(err)
	}
	return filesystems[0]
}

func TestNativeAuditOperandPresence(t *testing.T) {
	root := t.TempDir()
	protected := filepath.Join(root, "reserved", "present")
	if err := os.MkdirAll(protected, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(protected, "record"), "protected fixture")
	writeTestFile(t, filepath.Join(root, "ordinary"), "ordinary fixture")
	writeTestFile(t, filepath.Join(root, "target"), "target preimage")
	f := auditProtectedFilesystem(t, root, false)
	var stages []string
	f.beforeNative = func(stage string) { stages = append(stages, stage) }
	denied := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, security.ErrAuditPath) || len(stages) != 0 {
			t.Fatalf("protected operand returned %v after native stages %v", err, stages)
		}
	}
	for phase, path := range map[string]string{"present": "reserved/present", "missing": "reserved/missing/parent"} {
		t.Run(phase, func(t *testing.T) {
			file := path + "/record"
			t.Run("list/default", func(t *testing.T) {
				list, err := f.List(path)
				denied(t, err)
				if list != nil {
					t.Fatal("protected directory returned entries")
				}
			})
			t.Run("read/default", func(t *testing.T) {
				content, count, err := f.ReadMeasured(file, 64)
				denied(t, err)
				if content != nil || count != nil {
					t.Fatal("protected file returned content or counted bytes")
				}
			})
			t.Run("stat/default", func(t *testing.T) {
				metadata, err := f.Stat(file)
				denied(t, err)
				if metadata != (Metadata{}) {
					t.Fatal("protected file returned metadata")
				}
			})
			t.Run("mkdir/default", func(t *testing.T) {
				created, err := f.Mkdir(path)
				denied(t, err)
				if created {
					t.Fatal("protected directory was created")
				}
			})
			for _, variant := range []struct {
				modifier bool
				target   string
				name     string
				delete   string
			}{{false, "new-target", "default", "default"}, {true, "target", "overwrite", "recursive"}} {
				t.Run("write/"+variant.name, func(t *testing.T) {
					written, err := f.WriteMeasured(file, []byte("replacement"), variant.modifier)
					denied(t, err)
					if written != nil {
						t.Fatal("protected write recorded transferred bytes")
					}
				})
				t.Run("delete/"+variant.delete, func(t *testing.T) {
					denied(t, f.Delete(file, variant.modifier))
				})
				for _, operand := range []struct{ role, source, target string }{
					{"source", file, variant.target}, {"target", "ordinary", file},
				} {
					t.Run("copy/"+variant.name+"/"+operand.role, func(t *testing.T) {
						counts, err := f.CopyMeasured(operand.source, operand.target, variant.modifier)
						denied(t, err)
						if counts != (CopyCounts{}) {
							t.Fatal("protected copy recorded transferred bytes")
						}
					})
					t.Run("move/"+variant.name+"/"+operand.role, func(t *testing.T) {
						denied(t, f.Move(operand.source, operand.target, variant.modifier))
					})
				}
			}
		})
	}
	for name, want := range map[string]string{
		"reserved/present/record": "protected fixture",
		"ordinary":                "ordinary fixture",
		"target":                  "target preimage",
	} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != want {
			t.Fatalf("wrong fixture poststate: %v", err)
		}
	}
	for _, name := range []string{"new-target", "reserved/missing"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected protected or denied effect: %v", err)
		}
	}
	if got, count, err := f.ReadMeasured("ordinary", 64); err != nil || string(got) != "ordinary fixture" ||
		count == nil || *count != uint64(len(got)) {
		t.Fatalf("allowed sibling read did not run: %v", err)
	}
}

func TestNativeAuditListingPresence(t *testing.T) {
	checkNativeAuditListingPresence(t, false)
	t.Run("with-exclusion", func(t *testing.T) { checkNativeAuditListingPresence(t, true) })
}

func checkNativeAuditListingPresence(t *testing.T, exclude bool) {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"listed", "reserved"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(root, "reserved", "record.txt")
	writeTestFile(t, target, "protected")
	const admittedName = "sibling-\ufffd.txt"
	writeTestFile(t, filepath.Join(root, "listed", admittedName), "sibling")
	for name, destination := range map[string]string{
		"linked.txt": filepath.Join("..", "reserved", "record.txt"),
		"chain.txt":  "linked.txt",
	} {
		if err := os.Symlink(destination, filepath.Join(root, "listed", name)); err != nil {
			t.Fatal(err)
		}
	}
	var rules []config.PathExclusions
	if exclude {
		writeTestFile(t, filepath.Join(root, "listed", "excluded.txt"), "excluded witness")
		document := "[files]\ndefault_root_id='work'\n[files.work]\npath=" + strconv.Quote(filepath.ToSlash(root)) +
			"\nexcluded_paths=['listed/excluded.txt']\n"
		cfg, err := config.Decode([]byte(document), config.Direct)
		if err != nil {
			t.Fatal(err)
		}
		rule := cfg.Files().Roots()[0].Excluded
		if !rule.Active() {
			t.Fatal("listing exclusion fixture is inactive")
		}
		rules = append(rules, rule)
	}
	f := auditProtectedFilesystem(t, root, true, rules...)
	var stages []string
	f.beforeNative = func(stage string) { stages = append(stages, stage) }
	for _, phase := range []string{"present", "missing"} {
		t.Run(phase, func(t *testing.T) {
			if phase == "missing" {
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
			}
			stages = nil
			entries, err := f.List("listed")
			if err != nil || !slices.Equal(entries, []Entry{{Name: admittedName, Size: 7}}) ||
				!slices.Equal(stages, []string{"open"}) {
				t.Fatalf("listing exposed a protected entry, failed, or acquired more than its directory: %v, %v, %v", entries, err, stages)
			}
		})
	}
	t.Run("ordinary-missing", func(t *testing.T) {
		if err := os.Symlink("absent.txt", filepath.Join(root, "listed", "ordinary.txt")); err != nil {
			t.Fatal(err)
		}
		if _, err := f.List("listed"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("ordinary dangling link returned %v", err)
		}
	})
}

func TestNativeAuditLinkPresence(t *testing.T) {
	root := t.TempDir()
	store := filepath.Join(root, "reserved")
	if err := os.Mkdir(store, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(store, "record"), "protected fixture")
	writeTestFile(t, filepath.Join(root, "ordinary"), "ordinary fixture")
	if err := os.Link(filepath.Join(store, "record"), filepath.Join(root, "audit-hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(root, "ordinary"), filepath.Join(root, "ordinary-hardlink")); err != nil {
		t.Fatal(err)
	}
	for alias, target := range map[string]string{
		"linked-record":                    filepath.Join("reserved", "record"),
		"linked-absent":                    filepath.Join("reserved", "absent", "record"),
		"linked-audit-hardlink":            "audit-hardlink",
		"linked-sibling":                   "ordinary",
		"linked-ordinary-hardlink":         "ordinary-hardlink",
		filepath.Join("reserved", "entry"): filepath.Join("..", "ordinary"),
	} {
		if err := os.Symlink(target, filepath.Join(root, alias)); err != nil {
			if runtime.GOOS == "windows" && os.IsPermission(err) {
				t.Skipf("native relative symlink fixture unavailable: %v", err)
			}
			t.Fatal(err)
		}
	}
	f := auditProtectedFilesystem(t, root, true)
	t.Run("protected", func(t *testing.T) {
		for _, item := range []struct{ label, path string }{
			{"linked-record", "linked-record"}, {"linked-absent", "linked-absent"},
			{"linked-audit-hardlink", "linked-audit-hardlink"}, {"audit-hardlink", "audit-hardlink"},
			{"reserved-entry", "reserved/entry"},
		} {
			for _, variant := range []struct {
				name      string
				overwrite bool
			}{{"default", false}, {"overwrite", true}} {
				for _, operand := range []struct{ role, source, target string }{
					{"source", item.path, "target"}, {"target", "ordinary", item.path},
				} {
					t.Run(variant.name+"/"+operand.role+"/"+item.label, func(t *testing.T) {
						f.beforeNative = func(stage string) { t.Fatalf("protected fixture reached native %s", stage) }
						t.Cleanup(func() { f.beforeNative = nil })
						counts, err := f.CopyMeasured(operand.source, operand.target, variant.overwrite)
						if !errors.Is(err, security.ErrAuditPath) || counts != (CopyCounts{}) {
							t.Fatalf("protected link produced an unexpected native result: %v", err)
						}
					})
				}
			}
		}
	})
	t.Run("ordinary", func(t *testing.T) {
		ordinary, err := security.PathIdentity(filepath.Join(root, "ordinary"))
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range []struct {
			path    string
			symlink bool
		}{{"linked-sibling", true}, {"linked-ordinary-hardlink", true}, {"ordinary-hardlink", false}} {
			t.Run(item.path, func(t *testing.T) {
				path := filepath.Join(root, item.path)
				entry, entryErr := security.PathEntryIdentity(path)
				target, targetErr := security.PathIdentity(path)
				if entryErr != nil || targetErr != nil || (entry.Mode()&os.ModeSymlink != 0) != item.symlink ||
					os.SameFile(entry, target) == item.symlink || !os.SameFile(ordinary, target) {
					t.Fatalf("unexpected entry and target identity binding: %v, %v", entryErr, targetErr)
				}
				var stages []string
				f.beforeNative = func(stage string) { stages = append(stages, stage) }
				t.Cleanup(func() { f.beforeNative = nil })
				data, count, err := f.ReadMeasured(item.path, 64)
				if err != nil || string(data) != "ordinary fixture" || count == nil || *count != uint64(len(data)) ||
					!slices.Equal(stages, []string{"open"}) {
					t.Fatalf("ordinary link had unexpected acquisition or result: %v, %v", err, stages)
				}
			})
		}
	})
}

func TestNativeAuditLinkAvailabilityAndBinding(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "ordinary")
	writeTestFile(t, target, "first native object")
	if err := os.Symlink("ordinary", filepath.Join(root, "selected")); err != nil {
		if runtime.GOOS == "windows" && os.IsPermission(err) {
			t.Skipf("native relative symlink fixture unavailable: %v", err)
		}
		t.Fatal(err)
	}
	f := auditProtectedFilesystem(t, root, true)
	if got, err := f.Read("selected", 64); err != nil || string(got) != "first native object" {
		t.Fatalf("permitted relative link without a store returned %v", err)
	}
	if err := os.Mkdir(filepath.Join(root, "reserved"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Read("selected", 64); err != nil || string(got) != "first native object" {
		t.Fatalf("permitted relative link with a store returned %v", err)
	}
	blocked := auditProtectedFilesystem(t, root, false)
	if got, count, err := blocked.ReadMeasured("selected", 64); !errors.Is(err, security.ErrSymlinkDenied) || got != nil || count != nil {
		t.Fatalf("disabled link policy returned %v", err)
	}
	t.Run("replaced-target", func(t *testing.T) {
		var reached int
		f.beforeNative = func(stage string) {
			if stage != "open" {
				t.Fatalf("unexpected native stage %q", stage)
			}
			reached++
			if err := os.Rename(target, filepath.Join(root, "held")); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, target, "replacement native object")
		}
		got, count, err := f.ReadMeasured("selected", 64)
		if !errors.Is(err, security.ErrConfigurationAccess) || reached != 1 || got != nil || count != nil {
			t.Fatalf("replaced target reached a read or disclosure: %v, stages %d", err, reached)
		}
		f.beforeNative = nil
		if got, err := f.Read("held", 64); err != nil || string(got) != "first native object" {
			t.Fatalf("allowed sibling did not retain its contents: %v", err)
		}
	})
}
