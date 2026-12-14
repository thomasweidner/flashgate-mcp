package agentskill

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/catalogbudget"
)

func TestEmbeddedSkill(t *testing.T) {
	source, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	if len(source.files) != 7 || source.files[0].Path != entryName {
		t.Fatalf("unexpected embedded members: %v", source.files)
	}
	core, err := embedded.ReadFile(Name + "/" + entryName)
	if err != nil {
		t.Fatal(err)
	}
	frontmatter := regexp.MustCompile("^---\nname: flashgate\ndescription: [^\n]+\nlicense: GPL-3.0-only\n---\n").Find(core)
	if len(frontmatter) == 0 || catalogbudget.ApproxTokens(uint64(len(frontmatter))) > 150 {
		t.Fatal("invalid or over-budget skill frontmatter")
	}
	referenceLink := regexp.MustCompile(`\]\((references/[a-z0-9-]+\.md)\)`)
	var names []string
	for _, part := range referenceLink.FindAllSubmatch(core, -1) {
		names = append(names, string(part[1]))
	}
	slices.Sort(names)
	for i, entry := range source.files {
		if catalogbudget.ApproxTokens(uint64(entry.Bytes)) > 1500 {
			t.Errorf("%s exceeds its context budget", entry.Path)
		}
		if i > 0 && (i > len(names) || names[i-1] != entry.Path) {
			t.Errorf("%s is missing from the core reference list", entry.Path)
		}
	}
	if len(names) != len(source.files)-1 {
		t.Fatal("reference links and embedded reference count differ")
	}
	var first, second bytes.Buffer
	if err := Export(&first); err != nil {
		t.Fatal(err)
	}
	if err := Export(&second); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatal("export is not deterministic")
	}
	reader, err := zip.NewReader(bytes.NewReader(first.Bytes()), int64(first.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != len(source.files) {
		t.Fatalf("export length mismatch: %d", len(reader.File))
	}
	for i, entry := range source.files {
		data, err := fs.ReadFile(reader, Name+"/"+entry.Path)
		if err != nil || reader.File[i].Name != Name+"/"+entry.Path ||
			len(data) != entry.Bytes || digest(data) != entry.SHA256 {
			t.Fatalf("export content mismatch for %s: %v", entry.Path, err)
		}
	}
}

func TestManageLifecycle(t *testing.T) {
	requireNativeManager(t)
	project := privateTestProject(t)
	result := manageState(t, project, "status", stateAbsent)
	if _, err := os.Stat(filepath.Dir(result.Target)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("status created a directory: %v", err)
	}
	result = manageState(t, project, "install", stateInstalled)
	entry := filepath.Join(result.Target, entryName)
	before, err := os.Stat(entry)
	if err != nil {
		t.Fatal(err)
	}
	manageState(t, project, "install", stateCurrent)
	after, err := os.Stat(entry)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("identical install replaced or changed the entry: %v", err)
	}
	manageState(t, project, "uninstall", stateRemoved)
	manageState(t, project, "status", stateAbsent)

	previous := installPriorRelease(t, project)
	manageState(t, project, "status", stateOutdated)
	updated := manageState(t, project, "update", stateUpdated)
	checkRetainedSkill(t, updated, previous)
	current := manageState(t, project, "status", stateCurrent)
	removed := manageState(t, project, "uninstall", stateRemoved)
	checkRetainedSkill(t, removed, current)
	manageState(t, project, "status", stateAbsent)
}

func TestManageRefusesForeignChangedAndBusyInstallations(t *testing.T) {
	requireNativeManager(t)
	project := privateTestProject(t)
	target := filepath.Join(project, ".agents", "skills", Name)
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	assertManageError(t, "install", project, ErrDrift)
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	manageState(t, project, "install", stateInstalled)
	entry := filepath.Join(target, entryName)
	modified := []byte("edited content\n")
	if err := os.WriteFile(entry, modified, 0o600); err != nil {
		t.Fatal(err)
	}
	assertManageError(t, "update", project, ErrDrift)
	assertManageError(t, "uninstall", project, ErrDrift)
	data, err := os.ReadFile(entry)
	if err != nil || !bytes.Equal(data, modified) {
		t.Fatalf("modified skill was changed: %v", err)
	}
	if err := os.Mkdir(filepath.Join(filepath.Dir(target), lockName), 0o700); err != nil {
		t.Fatal(err)
	}
	assertManageError(t, "status", project, ErrBusy)
	assertManageError(t, "uninstall", project, ErrBusy)
}

func TestManageRefusesRedirectedTargets(t *testing.T) {
	requireNativeManager(t)
	project, outside := privateTestProject(t), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(project, ".agents")); err != nil {
		t.Skipf("symlink fixture unavailable: %v", err)
	}
	if _, err := Manage("install", "codex", project); err == nil {
		t.Fatal("redirected skills parent accepted")
	}
	files, err := os.ReadDir(outside)
	if err != nil || len(files) != 0 {
		t.Fatalf("redirect target changed: %v, %v", files, err)
	}
	if _, err := Manage("status", "unsupported-client", project); !errors.Is(err, ErrTarget) {
		t.Fatalf("unexpected unknown client result: %v", err)
	}
	if _, err := Manage("install", "codex", "relative"); !errors.Is(err, ErrTarget) {
		t.Fatalf("unexpected relative path result: %v", err)
	}
}

func manageState(t *testing.T, project, action, state string) Result {
	t.Helper()
	got, err := Manage(action, "codex", project)
	if err != nil || got.State != state {
		t.Fatalf("%s = %+v, %v; want state %s", action, got, err, state)
	}
	return got
}

func assertManageError(t *testing.T, action, project string, expected error) {
	t.Helper()
	if _, err := Manage(action, "codex", project); !errors.Is(err, expected) {
		t.Fatalf("%s: got %v; want %v", action, err, expected)
	}
}

func installPriorRelease(t *testing.T, project string) Result {
	t.Helper()
	source, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	// An earlier bundle goes through the same admission and receipt publication
	// as the current bundle. There is no earlier public FlashGate skill release.
	entry := append(source.payloads[entryName], []byte("\nPrior bundle fixture.\n")...)
	source.payloads[entryName] = entry
	source.files[0] = member{entryName, len(entry), digest(entry)}
	source.identity = memberIdentity(source.files)
	result, err := manage("install", "codex", project, source)
	if err != nil || result.State != stateInstalled || result.InstalledSHA256 != source.identity {
		t.Fatalf("prior version install: %+v, %v", result, err)
	}
	return result
}

func checkRetainedSkill(t *testing.T, result, previous Result) {
	t.Helper()
	if result.RecoveryPath == "" {
		t.Fatal("missing recovery path")
	}
	if filepath.Dir(filepath.Dir(result.RecoveryPath)) != filepath.Dir(filepath.Dir(result.Target)) {
		t.Fatalf("backup is inside client discovery or outside selected scope: %s", result.RecoveryPath)
	}
	transaction, err := os.OpenRoot(filepath.Dir(result.RecoveryPath))
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Close()
	tree, err := bindTree(transaction, backupName, previous.Target)
	if err != nil || tree == nil {
		t.Fatalf("could not read retained skill: %v", err)
	}
	defer tree.root.Close()
	if tree.manifest.Identity != previous.InstalledSHA256 || tree.confirmReceipt(transaction, receiptName) != nil {
		t.Fatal("retained installation and published receipt differ from the original")
	}
}

func requireNativeManager(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("local management is supported on Windows and Linux")
	}
}
