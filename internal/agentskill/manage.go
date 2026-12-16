package agentskill

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
)

const (
	lockName       = ".flashgate-skill.lock"
	maxManifest    = 16 * 1024
	stageName      = "staged"
	backupName     = "previous"
	receiptName    = ".flashgate-skill-receipt.json"
	nextReceipt    = "next-receipt.json"
	stateAbsent    = "absent"
	stateCurrent   = "current"
	stateOutdated  = "outdated"
	stateInstalled = "installed"
	stateUpdated   = "updated"
	stateRemoved   = "removed"
)

var (
	ErrTarget       = errors.New("unsupported client or invalid skill target")
	ErrBusy         = errors.New("skill operation already in progress or requires reconciliation")
	ErrDrift        = errors.New("existing skill is foreign, modified, or incomplete")
	ErrNotInstalled = errors.New("install the skill first")
	ErrIncomplete   = errors.New("skill operation did not confirm its effects")
)

type installation struct {
	Format   int      `json:"format"`
	Target   string   `json:"target"`
	Identity string   `json:"sha256"`
	Files    []member `json:"files"`
}

// Result describes the one selected client installation and bundled identity.
type Result struct {
	Target          string `json:"target"`
	State           string `json:"state"`
	BundledSHA256   string `json:"bundled_sha256"`
	InstalledSHA256 string `json:"installed_sha256,omitempty"`
	RecoveryPath    string `json:"recovery_path,omitempty"`
	Changed         bool   `json:"-"`
}

// Manage operates on the documented user path, or on exactly one explicit
// project anchor. It never writes client configuration or loads its server.
func Manage(action, client, project string) (Result, error) {
	source, err := embeddedBundle()
	if err != nil {
		return Result{}, err
	}
	return manage(action, client, project, source)
}

func manage(action, client, project string, source bundle) (Result, error) {
	switch action {
	case "status", "install", "update", "uninstall":
	default:
		return Result{}, ErrTarget
	}
	anchor, components, err := location(client, project)
	if err != nil {
		return Result{}, err
	}
	target := filepath.Join(append([]string{anchor}, append(components, Name)...)...)
	result := Result{Target: target, State: stateAbsent, BundledSHA256: source.identity}
	if err := validateAnchor(anchor); err != nil {
		return result, err
	}
	err = withNativeAnchor(anchor, func(root *os.Root) error {
		return visitParent(root, components[:1], action == "install", func(state *os.Root) error {
			_, receiptErr := state.Lstat(receiptName)
			receiptAbsent := errors.Is(receiptErr, fs.ErrNotExist)
			err := visitParent(state, components[1:], action == "install" && receiptAbsent, func(parent *os.Root) error {
				return manageAt(parent, state, action, source, &result, moveAbsent)
			})
			if errors.Is(err, errMissingParent) && !receiptAbsent {
				return ErrDrift
			}
			return err
		})
	})
	if errors.Is(err, errMissingParent) && !errors.Is(err, ErrIncomplete) {
		if action == "update" {
			return result, ErrNotInstalled
		}
		return result, nil
	}
	return result, err
}

func clientDirectory(client string) string {
	switch client {
	case "codex", "cline", "vscode":
		return ".agents"
	case "claude-code":
		return ".claude"
	case "cursor":
		return ".cursor"
	default:
		return ""
	}
}

func ValidClient(client string) bool { return clientDirectory(client) != "" }

// ValidProjectPath checks operand syntax. The native manager still verifies
// the selected directory, ownership and anchor before accessing it.
func ValidProjectPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path &&
		filepath.Dir(path) != path && !strings.ContainsAny(path, "\x00\r\n")
}

func location(client, project string) (string, []string, error) {
	directory := clientDirectory(client)
	if directory == "" {
		return "", nil, ErrTarget
	}
	anchor := project
	if anchor == "" {
		account, err := user.Current()
		if err != nil {
			return "", nil, err
		}
		anchor = account.HomeDir
	}
	if !ValidProjectPath(anchor) {
		return "", nil, ErrTarget
	}
	return anchor, []string{directory, "skills"}, nil
}

func validateAnchor(anchor string) error {
	for current := anchor; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fs.ErrPermission
		}
		if !info.IsDir() {
			return ErrTarget
		}
		if filepath.Dir(current) == current {
			return nil
		}
	}
}

var errMissingParent = errors.New("client skills parent is absent")

func visitParent(root *os.Root, components []string, create bool, use func(*os.Root) error) error {
	if len(components) == 0 {
		return use(root)
	}
	anchor, err := openOwned(root, ".", true)
	if err != nil {
		return err
	}
	defer anchor.Close()
	name := components[0]
	child, err := ownedRoot(root, name)
	created := false
	if errors.Is(err, fs.ErrNotExist) {
		if !create {
			return errMissingParent
		}
		if err = root.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		created = err == nil
		child, err = ownedRoot(root, name)
	}
	if err != nil {
		if created {
			return errors.Join(ErrIncomplete, err)
		}
		return err
	}
	defer child.Close()
	err = visitParent(child, components[1:], create, use)
	if created && err != nil {
		return errors.Join(ErrIncomplete, err)
	}
	return err
}

func ownedRoot(root *os.Root, name string) (*os.Root, error) {
	file, err := openOwned(root, name, true)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	child, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	want, errWant := file.Stat()
	got, errGot := child.Stat(".")
	if errWant != nil || errGot != nil || !os.SameFile(want, got) {
		_ = child.Close()
		return nil, ErrTarget
	}
	return child, nil
}

func withOwnedRoot(parent *os.Root, name string, use func(*os.Root) error) error {
	root, err := ownedRoot(parent, name)
	if err != nil {
		return err
	}
	defer root.Close()
	return use(root)
}

type skillMove func(*os.Root, string, *os.Root, string) error

func manageAt(parent, state *os.Root, action string, source bundle, result *Result, move skillMove) error {
	if err := requireAbsent(parent, lockName); err != nil {
		return err
	}
	current, err := openManaged(parent, state, result.Target)
	if err != nil {
		return err
	}
	if current != nil {
		defer current.root.Close()
		result.InstalledSHA256 = current.manifest.Identity
		result.State = stateOutdated
		if current.manifest.Identity == source.identity {
			result.State = stateCurrent
		}
	}
	switch {
	case action == "status", action != "uninstall" && result.State == stateCurrent,
		action == "uninstall" && current == nil:
		return nil
	case action == "install" && current != nil:
		return fmt.Errorf("%w: use skill update for an older installation", ErrDrift)
	case action == "update" && current == nil:
		return ErrNotInstalled
	}

	if err := parent.Mkdir(lockName, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrBusy
		}
		return err
	}
	locked, err := ownedRoot(parent, lockName)
	if err != nil {
		return errors.Join(ErrIncomplete, err)
	}
	defer locked.Close()
	err = executeTransaction(parent, state, locked, action, current, source, result, move)
	if err != nil {
		// Retain the operation lock after an uncertain transition. Later
		// invocations cannot silently retry or dispose of recovery data.
		return errors.Join(ErrIncomplete, err)
	}
	if err := unlock(parent, locked, nil); err != nil {
		return errors.Join(ErrIncomplete, err)
	}
	result.Changed = true
	return nil
}

func requireAbsent(root *os.Root, name string) error {
	_, err := root.Lstat(name)
	if err == nil {
		return ErrBusy
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func unlock(parent, held *os.Root, preceding error) error {
	want, errWant := held.Stat(".")
	got, errGot := parent.Lstat(lockName)
	if errWant != nil || errGot != nil || !os.SameFile(want, got) {
		return errors.Join(preceding, ErrBusy)
	}
	return errors.Join(preceding, parent.Remove(lockName))
}

func sameInstallation(left, right *installation) bool {
	return left.Target == right.Target && left.Identity == right.Identity &&
		slices.Equal(left.Files, right.Files)
}

type skillTree struct {
	root       *os.Root
	manifest   *installation
	directory  skillIdentity
	manifestID skillIdentity
}

type skillIdentity struct {
	Volume uint64   `json:"volume"`
	File   [16]byte `json:"file"`
	Change [2]int64 `json:"change"`
}

type installationReceipt struct {
	Format   int           `json:"format"`
	Target   string        `json:"target"`
	Bundle   string        `json:"bundle_sha256"`
	Native   skillIdentity `json:"native_directory"`
	Manifest skillIdentity `json:"native_manifest"`
}

func bindTree(parent *os.Root, name, target string) (*skillTree, error) {
	root, err := ownedRoot(parent, name)
	if err != nil {
		return nil, err
	}
	native, nativeErr := directoryIdentity(root)
	manifest, manifestID, contentErr := inspectRoot(root, target)
	if nativeErr != nil || contentErr != nil {
		_ = root.Close()
		return nil, ErrDrift
	}
	return &skillTree{root, manifest, native, manifestID}, nil
}

func (tree *skillTree) receipt() []byte {
	value := installationReceipt{manifestFormat, tree.manifest.Target, tree.manifest.Identity, tree.directory, tree.manifestID}
	data, _ := json.Marshal(value)
	return data
}

func (tree *skillTree) confirmReceipt(root *os.Root, name string) error {
	want := tree.receipt()
	got, err := readOwned(root, name, len(want))
	if err != nil || !bytes.Equal(want, got) {
		return ErrDrift
	}
	return nil
}

func (tree *skillTree) confirm(parent *os.Root, name string) error {
	actual, err := bindTree(parent, name, tree.manifest.Target)
	if err != nil {
		return ErrDrift
	}
	defer actual.root.Close()
	if actual.directory != tree.directory || actual.manifestID != tree.manifestID ||
		!sameInstallation(actual.manifest, tree.manifest) {
		return ErrDrift
	}
	return nil
}

func openManaged(parent, state *os.Root, target string) (*skillTree, error) {
	tree, err := bindTree(parent, Name, target)
	if errors.Is(err, fs.ErrNotExist) {
		if err := requireAbsent(state, receiptName); err != nil {
			return nil, ErrDrift
		}
		return nil, nil
	}
	if err != nil {
		return nil, ErrDrift
	}
	if err := tree.confirmReceipt(state, receiptName); err != nil {
		_ = tree.root.Close()
		return nil, err
	}
	return tree, nil
}

func confirmManaged(parent, state *os.Root, expected *skillTree) error {
	if expected != nil {
		return errors.Join(expected.confirm(parent, Name), expected.confirmReceipt(state, receiptName))
	}
	if requireAbsent(parent, Name) != nil || requireAbsent(state, receiptName) != nil {
		return ErrDrift
	}
	return nil
}

func confirmChildRoot(parent, expected *os.Root) error {
	actual, err := ownedRoot(parent, filepath.Base(expected.Name()))
	if err != nil {
		return ErrDrift
	}
	defer actual.Close()
	return confirmSameRoot(actual, expected)
}

func confirmSameRoot(actual, expected *os.Root) error {
	want, wantErr := directoryIdentity(expected)
	got, gotErr := directoryIdentity(actual)
	if wantErr != nil || gotErr != nil || want != got {
		return ErrDrift
	}
	return nil
}

func directoryIdentity(root *os.Root) (skillIdentity, error) {
	file, err := openOwned(root, ".", true)
	if err != nil {
		return skillIdentity{}, err
	}
	defer file.Close()
	return nativeSkillIdentity(file, true)
}

func confirmSkillScope(parent, state *os.Root) error {
	return withNativeAnchor(state.Name(), func(live *os.Root) error {
		if err := confirmSameRoot(live, state); err != nil {
			return err
		}
		return confirmChildRoot(state, parent)
	})
}

func inspectRoot(root *os.Root, target string) (*installation, skillIdentity, error) {
	file, err := openOwned(root, manifestName, false)
	if err != nil {
		return nil, skillIdentity{}, ErrDrift
	}
	defer file.Close()
	selected, err := nativeSkillIdentity(file, false)
	if err != nil {
		return nil, skillIdentity{}, ErrDrift
	}
	data, err := io.ReadAll(io.LimitReader(file, maxManifest+1))
	if err != nil || len(data) > maxManifest {
		return nil, skillIdentity{}, ErrDrift
	}
	var manifest installation
	if err := json.Unmarshal(data, &manifest); err != nil || manifest.Format != manifestFormat ||
		manifest.Target != target || len(manifest.Files) < 2 || len(manifest.Files) > maxSkillFiles ||
		manifest.Identity != memberIdentity(manifest.Files) {
		return nil, skillIdentity{}, ErrDrift
	}
	canonical, _ := json.Marshal(manifest)
	if !bytes.Equal(canonical, data) {
		return nil, skillIdentity{}, ErrDrift
	}
	if err := verifyTree(root, manifest.Files); err != nil {
		return nil, skillIdentity{}, ErrDrift
	}
	observed, err := openOwned(root, manifestName, false)
	if err != nil {
		return nil, skillIdentity{}, ErrDrift
	}
	defer observed.Close()
	if current, err := nativeSkillIdentity(observed, false); err != nil || current != selected {
		return nil, skillIdentity{}, ErrDrift
	}
	return &manifest, selected, nil
}

func verifyTree(root *os.Root, members []member) error {
	if members[0].Path != entryName {
		return ErrDrift
	}
	if err := expectEntries(root, []string{manifestName, entryName, referenceDir}); err != nil {
		return err
	}
	references, err := ownedRoot(root, referenceDir)
	if err != nil {
		return err
	}
	defer references.Close()
	names := make([]string, 0, len(members)-1)
	for i, entry := range members {
		if !validMember(entry.Path) || entry.Bytes < 1 || entry.Bytes > maxSkillFile ||
			(i > 0 && members[i-1].Path >= entry.Path) {
			return ErrDrift
		}
		directory, name := root, entryName
		if i != 0 {
			directory, name = references, filepath.Base(entry.Path)
			names = append(names, name)
		}
		data, err := readOwned(directory, name, entry.Bytes)
		if err != nil || len(data) != entry.Bytes || digest(data) != entry.SHA256 {
			return ErrDrift
		}
	}
	return expectEntries(references, names)
}

func expectEntries(root *os.Root, names []string) error {
	handle, err := root.Open(".")
	if err != nil {
		return err
	}
	defer handle.Close()
	entries, err := handle.ReadDir(len(names) + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(entries) != len(names) {
		return ErrDrift
	}
	for _, entry := range entries {
		if !slices.Contains(names, entry.Name()) {
			return ErrDrift
		}
	}
	return nil
}

func readOwned(root *os.Root, name string, maximum int) ([]byte, error) {
	input, err := openOwned(root, name, false)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	return io.ReadAll(io.LimitReader(input, int64(maximum)+1))
}

type stagePublication struct {
	parent, state, transaction, lock *os.Root
	staged, current                  *skillTree
	confirmScope                     func() error
}

func (p stagePublication) confirmStage() error {
	return errors.Join(p.confirmScope(), p.staged.confirm(p.transaction, stageName),
		p.staged.confirmReceipt(p.transaction, nextReceipt))
}

func (p stagePublication) firstMove(move skillMove) (err error, preserve bool) {
	if err := p.confirmScope(); err != nil {
		return err, true
	}
	err = move(p.transaction, stageName, p.parent, Name)
	if scopeErr := p.confirmScope(); scopeErr != nil {
		return errors.Join(err, scopeErr), true
	}
	return err, false
}

func executeTransaction(parent, state, lock *os.Root, action string, current *skillTree, source bundle, result *Result, moveEntry skillMove) error {
	transactionName := ".flashgate-skill-" + rand.Text()
	// Retained skill bytes must be outside the client skills discovery tree.
	if err := state.Mkdir(transactionName, 0o700); err != nil {
		return err
	}
	transaction, err := ownedRoot(state, transactionName)
	if err != nil {
		return err
	}
	defer transaction.Close()
	confirmScope := func() error {
		return errors.Join(confirmSkillScope(parent, state), confirmChildRoot(state, transaction))
	}
	move := func(from *os.Root, oldName string, to *os.Root, newName string) error {
		if err := confirmScope(); err != nil {
			return err
		}
		return errors.Join(moveEntry(from, oldName, to, newName), confirmScope())
	}
	var staged *skillTree
	if action != "uninstall" {
		next := installation{manifestFormat, result.Target, source.identity, source.files}
		if err := prepare(transaction, next, source.payloads); err != nil {
			return err
		}
		staged, err = bindTree(transaction, stageName, result.Target)
		if err != nil {
			return ErrDrift
		}
		defer staged.root.Close()
		if !sameInstallation(staged.manifest, &next) {
			return ErrDrift
		}
		if err := writeNew(transaction, nextReceipt, staged.receipt()); err != nil {
			return err
		}
	}
	if err := confirmManaged(parent, state, current); err != nil {
		return err
	}
	if current != nil {
		if err := move(parent, Name, transaction, backupName); err != nil {
			return err
		}
		// A no-replace rename protects its destination. The source is still
		// selected by name. Admit the effect only after verifying the moved
		// tree against the open original. Preserve any uncertain contents.
		if err := current.confirm(transaction, backupName); err != nil {
			return err
		}
		if err := current.confirmReceipt(state, receiptName); err != nil {
			return err
		}
		if err := move(state, receiptName, transaction, receiptName); err != nil {
			return err
		}
		if err := current.confirmReceipt(transaction, receiptName); err != nil {
			return err
		}
	}
	if staged != nil {
		if err := staged.confirm(transaction, stageName); err != nil {
			return err
		}
		if err := staged.confirmReceipt(transaction, nextReceipt); err != nil {
			return err
		}
		publication := stagePublication{parent: parent, state: state, transaction: transaction, lock: lock,
			staged: staged, current: current, confirmScope: confirmScope}
		if err, preserve := publication.moveStage(moveEntry); err != nil {
			if preserve {
				return err
			}
			// A failed publication can coincide with a changed stage. Preserve
			// all recovery objects if the original preparation no longer binds.
			if drift := publication.confirmStage(); drift != nil {
				return errors.Join(err, drift)
			}
			if current != nil {
				err = errors.Join(err, restorePrevious(parent, state, transaction, current, move))
			}
			return err
		}
		if err := staged.confirm(parent, Name); err != nil {
			return err
		}
		if err := move(transaction, nextReceipt, state, receiptName); err != nil {
			return err
		}
	}
	if err := errors.Join(confirmManaged(parent, state, staged), confirmScope()); err != nil {
		return err
	}
	if current != nil {
		if err := errors.Join(current.confirm(transaction, backupName), current.confirmReceipt(transaction, receiptName),
			expectEntries(transaction, []string{backupName, receiptName})); err != nil {
			return err
		}
		result.RecoveryPath = filepath.Join(transaction.Name(), backupName)
	} else if err := state.Remove(transactionName); err != nil {
		return err
	}
	switch action {
	case "install":
		result.State = stateInstalled
	case "update":
		result.State = stateUpdated
	case "uninstall":
		result.State = stateRemoved
	}
	result.InstalledSHA256 = source.identity
	if action == "uninstall" {
		result.InstalledSHA256 = ""
	}
	return nil
}

func restorePrevious(parent, state, transaction *os.Root, current *skillTree, move skillMove) error {
	if err := errors.Join(confirmManaged(parent, state, nil), current.confirm(transaction, backupName),
		current.confirmReceipt(transaction, receiptName)); err != nil {
		return err
	}
	if err := move(transaction, backupName, parent, Name); err != nil {
		return err
	}
	if err := current.confirm(parent, Name); err != nil {
		return err
	}
	if err := move(transaction, receiptName, state, receiptName); err != nil {
		return err
	}
	return confirmManaged(parent, state, current)
}

func prepare(transaction *os.Root, manifest installation, payloads map[string][]byte) error {
	if err := transaction.Mkdir(stageName, 0o700); err != nil {
		return err
	}
	return withOwnedRoot(transaction, stageName, func(stage *os.Root) error {
		if err := stage.Mkdir(referenceDir, 0o700); err != nil {
			return err
		}
		return withOwnedRoot(stage, referenceDir, func(references *os.Root) error {
			return writeStagedBundle(stage, references, manifest, payloads)
		})
	})
}

func writeStagedBundle(stage, references *os.Root, manifest installation, payloads map[string][]byte) error {
	for _, entry := range manifest.Files {
		directory, name := stage, entryName
		if entry.Path != entryName {
			directory, name = references, filepath.Base(entry.Path)
		}
		if err := writeNew(directory, name, payloads[entry.Path]); err != nil {
			return err
		}
	}
	data, _ := json.Marshal(manifest)
	if err := writeNew(stage, manifestName, data); err != nil {
		return err
	}
	return verifyTree(stage, manifest.Files)
}

func writeNew(root *os.Root, name string, data []byte) error {
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	syncErr := file.Sync()
	return errors.Join(writeErr, syncErr, file.Close())
}
