package security

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPathGuardRequiresBoundDirectoryMetadata(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "regular.txt")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := PathIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []os.FileInfo{nil, info} {
		if err := guard.ValidateRootIdentity(invalid); !errors.Is(err, ErrOutsideRoot) {
			t.Fatalf("accepted unbound root metadata %v: %v", invalid, err)
		}
	}
	directory, err := PathIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := guard.ValidateRootIdentity(directory); err != nil {
		t.Fatalf("rejected the bound root directory: %v", err)
	}
}

func TestConfigurationProtectionRequiresBoundRootAndAliases(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "settings.toml")
	other := filepath.Join(root, "ordinary.txt")
	for _, path := range []string{source, other} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sourceInfo, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	otherInfo, err := PathIdentity(other)
	if err != nil {
		t.Fatal(err)
	}
	if protection, err := BindConfigProtection(source, otherInfo); protection != nil || !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("mismatched source identity produced protection = %t, error = %v", protection != nil, err)
	}
	protection, err := BindConfigProtection(source, sourceInfo)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	if bound, err := protection.BindRoot(guard, nil); bound != nil || !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("missing alias validator produced a binding = %t, error = %v", bound != nil, err)
	}
	aliasUnavailable := errors.New("native aliases not verified")
	aliasState := aliasUnavailable
	checkAliases := func() error { return aliasState }
	if bound, err := protection.BindRoot(guard, checkAliases); bound != nil || !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("unverified aliases produced a binding = %t, error = %v", bound != nil, err)
	}
	aliasState = nil
	binding, err := protection.BindRoot(guard, checkAliases)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := PathIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	if binding.Guard() != guard || binding.ValidateRoot() != nil {
		t.Fatal("bound root was not usable")
	}
	if err := binding.Check(source, sourceInfo, parent, false); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("configuration read decision = %v", err)
	}
	if err := binding.Check(other, otherInfo, parent, true); err != nil {
		t.Fatalf("ordinary mutation decision = %v", err)
	}
	if err := binding.Check(root, parent, nil, true); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("configuration ancestor mutation decision = %v", err)
	}
	aliasState = aliasUnavailable
	if err := binding.ValidateRoot(); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("lost alias evidence was accepted: %v", err)
	}
}

func TestPathGuardListEntryDecisions(t *testing.T) {
	root, sibling := t.TempDir(), t.TempDir()
	for _, directory := range []string{root, sibling} {
		if err := os.WriteFile(filepath.Join(directory, "visible.txt"), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := guard.ResolveExisting(".")
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewPathGuard(sibling)
	if err != nil {
		t.Fatal(err)
	}
	otherParent, err := other.ResolveExisting(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		parent SafePath
		entry  string
		allow  bool
		err    error
	}{
		{"visible", parent, "visible.txt", true, nil},
		{"disappeared", parent, "gone.txt", false, os.ErrNotExist},
		{"unrelated_directory", otherParent, "visible.txt", false, ErrOutsideRoot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry, allow, err := guard.ResolveListEntry(tc.parent, tc.entry)
			if allow != tc.allow || !errors.Is(err, tc.err) {
				t.Fatalf("entry decision = %t, %v; want %t, %v", allow, err, tc.allow, tc.err)
			}
			if allow && entry.String() != filepath.Join(parent.String(), tc.entry) {
				t.Fatalf("admitted path = %q for %q", entry.String(), tc.entry)
			}
			if !allow && entry.String() != "" {
				t.Fatalf("unadmitted entry returned path %q", entry.String())
			}
		})
	}
}

func TestConfigurationProtectionAfterSelectedFileRemoval(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(root, "settings")
	if err := os.Mkdir(settings, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(settings, "active.json")
	if err := os.WriteFile(source, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := BindConfigProtection(source, loaded)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := protection.BindRoot(guard, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	parent, err := PathIdentity(settings)
	if err != nil {
		t.Fatal(err)
	}
	outside, err := PathIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := binding.Check(source, nil, parent, true); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("selected name after removal: %v", err)
	}
	var sameDirectoryError error
	if runtime.GOOS == "linux" {
		sameDirectoryError = ErrConfigurationAccess
	}
	if err := binding.Check(filepath.Join(settings, "queued.json"), nil, parent, true); !errors.Is(err, sameDirectoryError) {
		t.Fatalf("new name in the selected directory: %v; want %v", err, sameDirectoryError)
	}
	if err := binding.Check(filepath.Join(root, "queued.json"), nil, outside, true); err != nil {
		t.Fatalf("ordinary name in a different directory: %v", err)
	}
}

func TestConfigurationProtectionReservesTheSelectedNameInItsMovedNativeParent(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	selected, retained := filepath.Join(root, "selected"), filepath.Join(root, "retained")
	if err := os.Mkdir(selected, 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(selected, "config.toml")
	writeSecurityTestFile(t, source, "original configuration")
	loaded, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := BindConfigProtection(source, loaded)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := protection.BindRoot(mustNewPathGuard(t, root), func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(selected, retained); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(root, "kept.toml")
	reserved := filepath.Join(retained, filepath.Base(source))
	if err := os.Rename(reserved, kept); err != nil {
		t.Fatal(err)
	}
	identity, err := PathIdentity(retained)
	if err != nil {
		t.Fatal(err)
	}
	if err := bound.Check(reserved, nil, identity, false); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("selected name in its renamed parent became readable: %v", err)
	}
	if err := bound.Check(reserved, nil, identity, true); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("selected name in its renamed parent became writable: %v", err)
	}
	if err := bound.Check(filepath.Join(retained, "ordinary.txt"), nil, identity, false); err != nil {
		t.Fatalf("unrelated name in the retained directory was denied: %v", err)
	}
	if got, err := os.ReadFile(kept); err != nil || string(got) != "original configuration" {
		t.Fatalf("native parent check changed the original file: %v", err)
	}
}

func TestConfigurationProtectionRejectsUnboundPaths(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "active.json")
	if err := os.WriteFile(source, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		path string
		info os.FileInfo
	}{
		{"relative_source", "active.json", loaded},
		{"missing_metadata", source, nil},
		{"missing_parent", filepath.Join(root, "missing", "active.json"), loaded},
		{"missing_source", filepath.Join(root, "missing.json"), loaded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			protection, err := BindConfigProtection(tc.path, tc.info)
			if protection != nil || !errors.Is(err, ErrProtectedPath) {
				t.Fatalf("unbound source produced protection = %t, error = %v", protection != nil, err)
			}
		})
	}
}

func TestAuditAncestorsAllowMetadataButDenyMutation(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(t.TempDir(), "active.json")
	if err := os.WriteFile(selected, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := PathIdentity(selected)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := BindConfigProtection(selected, info)
	if err != nil {
		t.Fatal(err)
	}
	ancestor := filepath.Join(root, "logs")
	neighbor := filepath.Join(root, "ordinary")
	for _, dir := range []string{ancestor, neighbor} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := protection.ProtectAuditTree(filepath.Join(ancestor, "audit")); err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := protection.BindRoot(guard, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	parent, err := PathIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path     string
		mutation bool
		err      error
	}{
		{ancestor, false, nil},
		{ancestor, true, ErrAuditPath},
		{neighbor, true, nil},
	} {
		info, err := PathIdentity(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		if err := binding.Check(tc.path, info, parent, tc.mutation); !errors.Is(err, tc.err) {
			t.Errorf("path %q with mutation %t = %v, want %v", filepath.Base(tc.path), tc.mutation, err, tc.err)
		}
	}
}

func TestAuditReservationSurvivesUnavailableStore(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "settings.toml")
	if err := os.WriteFile(source, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	config, err := BindConfigProtection(source, info)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := config.BindRoot(guard, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if bound.ReservesAuditTree() || bound.CheckAudit(filepath.Join(root, "future"), nil, nil) != nil {
		t.Fatal("an unconfigured store acquired a reservation")
	}
	store := filepath.Join(root, "audit")
	if err := config.ProtectAuditTree(store); err != nil {
		t.Fatal(err)
	}
	for _, unavailable := range []string{"absent", "regular file"} {
		t.Run(unavailable, func(t *testing.T) {
			if unavailable == "regular file" {
				if err := os.WriteFile(store, []byte("unavailable store"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if !bound.ReservesAuditTree() {
				t.Fatal("the selected audit namespace lost its reservation")
			}
			if err := bound.CheckAudit(filepath.Join(store, "future"), nil, nil); !errors.Is(err, ErrAuditPath) {
				t.Fatalf("reserved audit destination = %v", err)
			}
			if err := bound.CheckAudit(filepath.Join(root, "ordinary"), nil, nil); err != nil {
				t.Fatalf("unavailable store blocked unrelated ordinary data: %v", err)
			}
		})
	}
}

func TestAuditProtectionRequiresTheCurrentProofOfAMissingLink(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "settings.toml")
	if err := os.WriteFile(source, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := BindConfigProtection(source, info)
	if err != nil {
		t.Fatal(err)
	}
	if err := protection.ProtectAuditTree(filepath.Join(root, "audit")); err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuardWithPolicy(root, Policy{FollowSymlinks: true})
	if err != nil {
		t.Fatal(err)
	}
	bound, err := protection.BindRoot(guard, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "alias")
	createSecurityTestSymlinkOrSkip(t, "ordinary-missing", link)
	before, _, err := guard.ExclusionTraversal(link)
	if err != nil || len(before) != 1 || bound.CheckMissingAuditLink(link, before) != nil {
		t.Fatalf("ordinary missing target was not bound: %v, %v", before, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	createSecurityTestSymlinkOrSkip(t, "different-missing", link)
	if err := bound.CheckMissingAuditLink(link, before); !errors.Is(err, ErrAuditPath) {
		t.Fatalf("stale link proof = %v", err)
	}
	after, _, err := guard.ExclusionTraversal(link)
	if err != nil || len(after) != 1 || bound.CheckMissingAuditLink(link, after) != nil {
		t.Fatalf("replacement ordinary target was not bound: %v, %v", after, err)
	}
}

func TestAuditIdentityScanBoundsDirectoryWork(t *testing.T) {
	path := t.TempDir()
	file := filepath.Join(path, "entry")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	remaining := 0
	if err := checkAuditIdentity(root, ".", 0, nil, &remaining); !errors.Is(err, ErrAuditPath) || remaining != 0 {
		t.Fatalf("audit scan with no entries available = %v, remaining = %d", err, remaining)
	}
	remaining = 1
	if err := checkAuditIdentity(root, "missing", 0, nil, &remaining); !errors.Is(err, ErrAuditPath) || remaining != 1 {
		t.Fatalf("audit scan of missing directory = %v, remaining = %d", err, remaining)
	}
	if err := checkAuditIdentity(root, ".", 0, nil, &remaining); err != nil || remaining != 0 {
		t.Fatalf("audit scan with exact entry allowance = %v, remaining = %d", err, remaining)
	}
}

func TestAuditIdentityScanRefusesAnUnclassifiedDeeperPartition(t *testing.T) {
	path := t.TempDir()
	partition := filepath.Join(path, "2026", "12", "09")
	if err := os.MkdirAll(partition, 0700); err != nil {
		t.Fatal(err)
	}
	segment := filepath.Join(partition, "audit-000001.jsonl")
	if err := os.WriteFile(segment, []byte("audit record"), 0600); err != nil {
		t.Fatal(err)
	}
	ordinary := filepath.Join(t.TempDir(), "ordinary.txt")
	if err := os.WriteFile(ordinary, []byte("ordinary content"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := PathIdentity(ordinary)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	remaining := 4
	if err := checkAuditIdentity(root, ".", 0, info, &remaining); err != nil || remaining != 0 {
		t.Fatalf("normal day partition = %v, remaining = %d", err, remaining)
	}
	if err := os.Mkdir(filepath.Join(partition, "extra"), 0700); err != nil {
		t.Fatal(err)
	}
	remaining = 5
	if err := checkAuditIdentity(root, ".", 0, info, &remaining); !errors.Is(err, ErrAuditPath) {
		t.Fatalf("an unclassified deeper partition admitted the identity check: %v", err)
	}
	for file, want := range map[string]string{ordinary: "ordinary content", segment: "audit record"} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Fatalf("identity check changed %s: %v", filepath.Base(file), err)
		}
	}
}

type fileInfoWithoutNativeIdentity struct{ os.FileInfo }

func (fileInfoWithoutNativeIdentity) Sys() any { return nil }

func TestAuditCheckRequiresNativeMetadataForOrdinaryFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	source := filepath.Join(root, "settings.toml")
	ordinary := filepath.Join(root, "ordinary.txt")
	store := filepath.Join(root, "audit")
	writeSecurityTestFile(t, source, "config")
	writeSecurityTestFile(t, ordinary, "ordinary")
	if err := os.Mkdir(store, 0o700); err != nil {
		t.Fatal(err)
	}
	sourceInfo, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := BindConfigProtection(source, sourceInfo)
	if err != nil {
		t.Fatal(err)
	}
	if err := protection.ProtectAuditTree(store); err != nil {
		t.Fatal(err)
	}
	binding, err := protection.BindRoot(mustNewPathGuard(t, root), func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	file, err := PathIdentity(ordinary)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := PathIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := binding.CheckAudit(ordinary, fileInfoWithoutNativeIdentity{file}, parent); !errors.Is(err, ErrAuditPath) {
		t.Fatalf("unproved file metadata returned %v", err)
	}
	if err := binding.CheckAudit(ordinary, file, parent); err != nil {
		t.Fatalf("confirmed file metadata returned %v", err)
	}
}

func TestAuditAncestorProofMustBeReestablishedAfterParentMoves(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	container := filepath.Join(root, "data")
	parent := filepath.Join(container, "nested")
	audit := filepath.Join(root, "audit")
	for _, directory := range []string{parent, audit} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	parentInfo, err := PathIdentity(parent)
	if err != nil {
		t.Fatal(err)
	}
	auditInfo, err := PathIdentity(audit)
	if err != nil {
		t.Fatal(err)
	}
	operand := filepath.Join(parent, "new.txt")
	if err := checkAuditAncestors(operand, parentInfo, auditInfo); err != nil {
		t.Fatal(err)
	}
	retained := filepath.Join(root, "retained")
	if err := os.Rename(container, retained); err != nil {
		t.Fatal(err)
	}
	if err := checkAuditAncestors(operand, parentInfo, auditInfo); !errors.Is(err, ErrAuditPath) {
		t.Fatalf("stale ancestry returned %v", err)
	}
	if err := os.Rename(retained, container); err != nil {
		t.Fatal(err)
	}
	if err := checkAuditAncestors(operand, parentInfo, auditInfo); err != nil {
		t.Fatalf("restored ancestry returned %v", err)
	}
	if _, err := os.Stat(operand); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ancestry proof created an entry: %v", err)
	}
}

func TestConfigurationProtectionRetainsPriorDirectoryAndBothFileIdentities(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	settings := filepath.Join(root, "settings")
	if err := os.Mkdir(settings, 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(settings, "active.toml")
	if err := os.WriteFile(source, []byte("loaded"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := BindConfigProtection(source, info)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := protection.BindRoot(guard, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	retained := filepath.Join(root, "retained")
	if err := os.Rename(settings, retained); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(settings, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	rootInfo, err := PathIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	retainedInfo, err := PathIdentity(retained)
	if err != nil {
		t.Fatal(err)
	}
	if err := binding.Check(retained, retainedInfo, rootInfo, false); err != nil {
		t.Fatalf("read-only metadata for retained directory = %v", err)
	}
	if err := binding.Check(retained, retainedInfo, rootInfo, true); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("retained directory mutation = %v", err)
	}
	for _, file := range []struct {
		object, alias, data string
	}{
		{filepath.Join(retained, "active.toml"), "original-copy.toml", "loaded"},
		{source, "selected-copy.toml", "current"},
	} {
		alias := filepath.Join(root, file.alias)
		if err := os.Link(file.object, alias); err != nil {
			t.Fatal(err)
		}
		info, err := PathIdentity(alias)
		if err != nil {
			t.Fatal(err)
		}
		for _, mutation := range []bool{false, true} {
			if err := binding.Check(alias, info, rootInfo, mutation); !errors.Is(err, ErrConfigurationAccess) {
				t.Errorf("configuration identity at %q, mutation %t = %v", file.alias, mutation, err)
			}
		}
		if content, err := os.ReadFile(file.object); err != nil || string(content) != file.data {
			t.Errorf("configuration fixture %q changed: %v", file.alias, err)
		}
	}
}

func TestPathGuardDoesNotTreatRegularFileAsCreationParent(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "regular")
	if err := os.WriteFile(path, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := guard.ResolveForCreate(filepath.Join("regular", "child")); err == nil {
		t.Fatalf("resolved a child beneath a regular file: %v", resolved)
	}
	relative := filepath.Join("future", "nested", "child")
	if resolved, err := guard.ResolveForCreate(relative); err != nil || resolved.String() != filepath.Join(root, relative) {
		t.Fatalf("proved existing ancestor for missing directories = %v, %v", resolved, err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "untouched" {
		t.Fatalf("resolution changed file contents: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "future")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("resolution materialized a directory: %v", err)
	}
}

func TestConfigurationProtectionRetainsAncestorWhenSelectedParentMoves(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(root, "settings")
	oldParent := filepath.Join(settings, "active")
	if err := os.MkdirAll(oldParent, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(oldParent, "selected.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := PathIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	protection, err := BindConfigProtection(path, loaded)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard(root)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := protection.BindRoot(guard, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	parent, err := PathIdentity(settings)
	if err != nil {
		t.Fatal(err)
	}
	retained := filepath.Join(settings, "retained")
	if err := os.Rename(oldParent, retained); err != nil {
		t.Fatal(err)
	}
	if err := bound.Check(settings, parent, nil, true); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("the selected ancestor lost mutation protection: %v", err)
	}
	var want error
	if runtime.GOOS == "linux" {
		want = ErrConfigurationAccess
	}
	if err := bound.Check(filepath.Join(settings, "ordinary.json"), nil, parent, true); !errors.Is(err, want) {
		t.Fatalf("new sibling after selected parent moved = %v, want %v", err, want)
	}
	if got, err := os.ReadFile(filepath.Join(retained, "selected.json")); err != nil || string(got) != "{}" {
		t.Fatalf("the moved configuration was changed: %q, %v", got, err)
	}
}

func TestLinuxConfigProtectionDeniesAccessWhenTheSelectedSourceCannotBeProved(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("requires an ordinary Linux account")
	}
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	if err := os.Mkdir(selected, 0o700); err != nil {
		t.Fatal(err)
	}
	source, ordinary := filepath.Join(selected, "config.toml"), filepath.Join(root, "ordinary.txt")
	writeSecurityTestFile(t, source, "retained configuration")
	writeSecurityTestFile(t, ordinary, "ordinary fixture")
	sourceInfo, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	config, err := BindConfigProtection(source, sourceInfo)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := config.BindRoot(mustNewPathGuard(t, root), func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	file, err := PathIdentity(ordinary)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := PathIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if err := os.Chmod(selected, 0o700); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(restore)
	if err := os.Chmod(selected, 0o400); err != nil {
		t.Fatal(err)
	}
	if _, err := PathIdentity(source); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("fixture still permits selected source metadata: %v", err)
	}
	if err := bound.Check(ordinary, file, parent, false); !errors.Is(err, ErrConfigurationAccess) {
		t.Fatalf("ordinary file was admitted while the selected source identity was unavailable: %v", err)
	}
	restore()
	if err := bound.Check(ordinary, file, parent, false); err != nil {
		t.Fatalf("ordinary file stayed blocked after restoring source identity: %v", err)
	}
	if got, err := os.ReadFile(source); err != nil || string(got) != "retained configuration" {
		t.Fatalf("configuration changed during refusal: %v", err)
	}
}

func TestLinuxAuditProtectionRequiresReadableStorePartitionsForHardlinks(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("requires an ordinary Linux account")
	}
	root := t.TempDir()
	source, ordinary := filepath.Join(root, "config.toml"), filepath.Join(root, "ordinary.txt")
	store := filepath.Join(root, "audit")
	partition := filepath.Join(store, "2026")
	if err := os.MkdirAll(partition, 0o700); err != nil {
		t.Fatal(err)
	}
	writeSecurityTestFile(t, source, "config")
	writeSecurityTestFile(t, ordinary, "ordinary")
	if err := os.Link(ordinary, filepath.Join(root, "ordinary-alias.txt")); err != nil {
		t.Fatal(err)
	}
	sourceInfo, err := PathIdentity(source)
	if err != nil {
		t.Fatal(err)
	}
	config, err := BindConfigProtection(source, sourceInfo)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.ProtectAuditTree(store); err != nil {
		t.Fatal(err)
	}
	bound, err := config.BindRoot(mustNewPathGuard(t, root), func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	file, err := PathIdentity(ordinary)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := PathIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if err := os.Chmod(partition, 0o700); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(restore)
	if err := os.Chmod(partition, 0o100); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadDir(partition); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("fixture audit partition still permits enumeration: %v", err)
	}
	if err := bound.CheckAudit(ordinary, file, parent); !errors.Is(err, ErrAuditPath) {
		t.Fatalf("hardlink admitted with an unreadable audit partition: %v", err)
	}
	restore()
	if err := bound.CheckAudit(ordinary, file, parent); err != nil {
		t.Fatalf("independent hardlink stayed blocked after restoring audit proof: %v", err)
	}
}
