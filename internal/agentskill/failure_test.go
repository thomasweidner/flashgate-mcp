package agentskill

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
)

func TestBundleRejectsInvalidSources(t *testing.T) {
	for _, row := range []struct {
		name string
		file string
		data []byte
	}{
		{"missing entry", "flashgate/references/example.md", []byte("reference")},
		{"executable member", "flashgate/script.sh", []byte("unexpected")},
		{"misplaced reference", "flashgate/other/reference.md", []byte("unexpected")},
		{"invalid reference name", "flashgate/references/not-Portable.md", []byte("unexpected")},
		{"empty entry", "flashgate/SKILL.md", nil},
		{"oversized entry", "flashgate/SKILL.md", bytes.Repeat([]byte{'a'}, maxSkillFile+1)},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, err := loadBundle(fstest.MapFS{row.file: {Data: row.data}})
			if !errors.Is(err, fs.ErrInvalid) {
				t.Fatalf("invalid bundle: %v", err)
			}
		})
	}
	if _, err := loadBundle(fstest.MapFS{}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing source: %v", err)
	}
	unreadable := unreadableBundle{fstest.MapFS{"flashgate/SKILL.md": {Data: []byte("entry")}}}
	if _, err := loadBundle(unreadable); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("unreadable source: %v", err)
	}
	for _, count := range []int{0, 2048} {
		output := &brokenOutput{remaining: count}
		if err := Export(output); !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("incomplete export reported %v", err)
		}
	}
	// Choose a valid payload that fills the local ZIP buffer before the
	// next entry header. A rejected header must terminate export too.
	firstFileBytes := 4096 - 30 - len(Name+"/"+entryName)
	source, err := loadBundle(fstest.MapFS{
		"flashgate/SKILL.md":              {Data: bytes.Repeat([]byte{'a'}, firstFileBytes)},
		"flashgate/references/example.md": {Data: []byte("reference")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeBundleZIP(source, &brokenOutput{}); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("rejected entry header resulted in %v", err)
	}
}

type unreadableBundle struct{ fs.FS }

func (unreadableBundle) ReadFile(string) ([]byte, error) { return nil, fs.ErrPermission }

type brokenOutput struct{ remaining int }

func (w *brokenOutput) Write(data []byte) (int, error) {
	n := min(len(data), w.remaining)
	w.remaining -= n
	if n != len(data) {
		return n, fs.ErrPermission
	}
	return n, nil
}

func TestClientScopesAndPreconditions(t *testing.T) {
	requireNativeManager(t)
	project := privateTestProject(t)
	for client, expected := range map[string]string{
		"codex": ".agents", "claude-code": ".claude", "cline": ".agents", "vscode": ".agents", "cursor": ".cursor",
	} {
		t.Run(client, func(t *testing.T) {
			result, err := Manage("status", client, project)
			if err != nil || result.State != stateAbsent ||
				result.Target != filepath.Join(project, expected, "skills", Name) {
				t.Fatalf("project target: %+v, %v", result, err)
			}
		})
	}
	home, parts, err := location("codex", "")
	if err != nil || !filepath.IsAbs(home) || filepath.Join(parts...) != filepath.Join(".agents", "skills") {
		t.Fatalf("could not bind documented user scope: %q, %v, %v", home, parts, err)
	}
	assertManageError(t, "unknown", project, ErrTarget)
	assertManageError(t, "update", project, ErrNotInstalled)
	assertManageError(t, "status", filepath.Join(project, "nonexistent"), fs.ErrNotExist)
	file := filepath.Join(project, "ordinary-file")
	if err := os.WriteFile(file, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertManageError(t, "status", file, ErrTarget)
	installPriorRelease(t, project)
	assertManageError(t, "install", project, ErrDrift)
	manageState(t, project, "uninstall", stateRemoved)
	assertManageError(t, "update", project, ErrNotInstalled)
	manageState(t, project, "uninstall", stateAbsent)
}

func TestManageRejectsUnboundInventories(t *testing.T) {
	requireNativeManager(t)
	for _, row := range []struct {
		name, path string
		change     func(t *testing.T, path string)
	}{
		{"invalid manifest", manifestName, func(t *testing.T, path string) {
			writeFixture(t, path, []byte("{"))
		}},
		{"missing installed manifest", manifestName, func(t *testing.T, path string) {
			retained := filepath.Join(filepath.Dir(filepath.Dir(path)), "retained-manifest.json")
			if err := os.Rename(path, retained); err != nil {
				t.Fatal(err)
			}
		}},
		{"oversized manifest", manifestName, func(t *testing.T, path string) {
			writeFixture(t, path, bytes.Repeat([]byte(" "), maxManifest+1))
		}},
		{"noncanonical manifest", manifestName, func(t *testing.T, path string) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			writeFixture(t, path, append(data, '\n'))
		}},
		{"extra member", "unexpected.md", func(t *testing.T, path string) {
			writeFixture(t, path, []byte("notes"))
		}},
		{"unmanifested replacement", entryName, func(t *testing.T, path string) {
			if err := os.Rename(path, filepath.Join(filepath.Dir(path), "unexpected.md")); err != nil {
				t.Fatal(err)
			}
		}},
		{"redirected references", referenceDir, func(t *testing.T, path string) {
			saved := filepath.Join(t.TempDir(), "saved")
			if err := os.Rename(path, saved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(saved, path); err != nil {
				t.Skipf("symlink fixture unavailable: %v", err)
			}
		}},
		{"aliased entry", entryName, func(t *testing.T, path string) {
			if err := os.Link(path, filepath.Join(t.TempDir(), "other")); err != nil {
				t.Skipf("hard-link fixture unavailable: %v", err)
			}
		}},
		{"manifest references reordered", manifestName, func(t *testing.T, path string) {
			rewriteFixtureManifest(t, path, func(manifest *installation) {
				manifest.Files[0], manifest.Files[1] = manifest.Files[1], manifest.Files[0]
			})
		}},
		{"invalid described size", manifestName, func(t *testing.T, path string) {
			rewriteFixtureManifest(t, path, func(manifest *installation) {
				manifest.Files[0].Bytes = maxSkillFile + 1
			})
		}},
		{"coherent rewritten content", entryName, func(t *testing.T, path string) {
			data := []byte("locally edited content with a new manifest\n")
			writeFixture(t, path, data)
			rewriteFixtureManifest(t, filepath.Join(filepath.Dir(path), manifestName), func(manifest *installation) {
				manifest.Files[0] = member{entryName, len(data), digest(data)}
			})
		}},
		{"byte-identical manifest replacement", manifestName, func(t *testing.T, path string) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			prior := filepath.Join(filepath.Dir(filepath.Dir(path)), "retained-manifest.json")
			if err := os.Rename(path, prior); err != nil {
				t.Fatal(err)
			}
			writeFixture(t, path, data)
		}},
		{"missing separate receipt", filepath.Join("..", "..", receiptName), func(t *testing.T, path string) {
			if err := os.Rename(path, path+".unavailable"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			project := privateTestProject(t)
			result := manageState(t, project, "install", stateInstalled)
			row.change(t, filepath.Join(result.Target, row.path))
			assertManageError(t, "update", project, ErrDrift)
			assertManageError(t, "uninstall", project, ErrDrift)
			if info, err := os.Stat(result.Target); err != nil || !info.IsDir() {
				t.Fatalf("unproven installation changed: %v", err)
			}
		})
	}
}

func rewriteFixtureManifest(t *testing.T, path string, change func(*installation)) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var manifest installation
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	change(&manifest)
	manifest.Identity = memberIdentity(manifest.Files)
	data, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, path, data)
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFailedPublicationPreservesExistingOrForeignTarget(t *testing.T) {
	requireNativeManager(t)
	for _, occupied := range []bool{false, true} {
		name := "restore verified backup"
		if occupied {
			name = "preserve unexpected destination"
		}
		t.Run(name, func(t *testing.T) {
			project := privateTestProject(t)
			result := installPriorRelease(t, project)
			source, err := embeddedBundle()
			if err != nil {
				t.Fatal(err)
			}
			parent, state, old := openSkillTestRoots(t, result.Target)
			move := func(from *os.Root, oldName string, to *os.Root, newName string) error {
				if oldName == stageName {
					if !occupied {
						return fs.ErrPermission
					}
					if err := parent.Mkdir(Name, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				return moveAbsent(from, oldName, to, newName)
			}
			if err := executeTransaction(parent, state, nil, "update", old, source, &result, move); err == nil {
				t.Fatal("interrupted publication reported success")
			}
			if occupied {
				if err := withOwnedRoot(parent, Name, func(root *os.Root) error { return expectEntries(root, nil) }); err != nil {
					t.Fatalf("unexpected target was replaced: %v", err)
				}
				return
			}
			if err := confirmManaged(parent, state, old); err != nil {
				t.Fatalf("verified backup and receipt not restored: %v", err)
			}
		})
	}
}

func TestReleaseRefusesReplacedLock(t *testing.T) {
	requireNativeManager(t)
	parent, err := os.OpenRoot(privateTestProject(t))
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if err := parent.Mkdir(lockName, 0o700); err != nil {
		t.Fatal(err)
	}
	held, err := ownedRoot(parent, lockName)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := moveAbsent(parent, lockName, parent, "original-lock"); err != nil {
		t.Fatal(err)
	}
	if err := parent.Mkdir(lockName, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := unlock(parent, held, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("accepted replacement lock: %v", err)
	}
	if _, err := parent.Lstat(lockName); err != nil {
		t.Fatalf("replacement lock removed: %v", err)
	}
}

func TestStageRefusesIncompleteOrOccupiedOutput(t *testing.T) {
	requireNativeManager(t)
	parent, err := os.OpenRoot(privateTestProject(t))
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	source, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	manifest := installation{manifestFormat, parent.Name(), source.identity, source.files}
	source.payloads[entryName] = []byte("unverified old bytes")
	if err := prepare(parent, manifest, source.payloads); !errors.Is(err, ErrDrift) {
		t.Fatalf("incorrect staged payload verified: %v", err)
	}
	if err := prepare(parent, manifest, source.payloads); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("alternate attempt modified the existing stage: %v", err)
	}
	if err := writeNew(parent, stageName, []byte("unrelated file")); err == nil {
		t.Fatal("exclusive writer replaced an existing directory")
	}
	if err := requireAbsent(parent, "../unbound"); err == nil {
		t.Fatal("an escaping path was treated as absent")
	}
}

func openSkillTestRoots(t *testing.T, target string) (*os.Root, *os.Root, *skillTree) {
	t.Helper()
	parent, err := os.OpenRoot(filepath.Dir(target))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = parent.Close() })
	state, err := os.OpenRoot(filepath.Dir(parent.Name()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	tree, err := openManaged(parent, state, target)
	if err != nil || tree == nil {
		t.Fatalf("missing installed tree: %v", err)
	}
	t.Cleanup(func() { _ = tree.root.Close() })
	return parent, state, tree
}

func TestByteIdenticalReplacementDoesNotAcquireInstallationProvenance(t *testing.T) {
	requireNativeManager(t)
	project := privateTestProject(t)
	result := manageState(t, project, "install", stateInstalled)
	parent, _, original := openSkillTestRoots(t, result.Target)
	source, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	if err := prepare(parent, *original.manifest, source.payloads); err != nil {
		t.Fatal(err)
	}
	if err := moveAbsent(parent, Name, parent, backupName); err != nil {
		t.Fatal(err)
	}
	if err := moveAbsent(parent, stageName, parent, Name); err != nil {
		t.Fatal(err)
	}
	assertManageError(t, "uninstall", project, ErrDrift)
	assertManageError(t, "update", project, ErrDrift)
	if err := original.confirm(parent, backupName); err != nil {
		t.Fatalf("bound original was changed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(result.Target, entryName))
	if err != nil || !bytes.Equal(data, source.payloads[entryName]) {
		t.Fatalf("replacement was changed: %v", err)
	}
}

func TestManagedTransactionChecksPoststate(t *testing.T) {
	requireNativeManager(t)
	for _, action := range []string{"update", "uninstall", "stale original", "native denial",
		"invalid stage", "changed backup", "replaced source", "unowned transaction entry"} {
		t.Run(action, func(t *testing.T) {
			result := installPriorRelease(t, privateTestProject(t))
			parent, state, old := openSkillTestRoots(t, result.Target)
			source, err := embeddedBundle()
			if err != nil {
				t.Fatal(err)
			}
			operation := "update"
			if action == "uninstall" {
				operation = action
			}
			if action == "stale original" {
				writeFixture(t, filepath.Join(result.Target, entryName), []byte("edited during confirmation"))
			}
			if action == "invalid stage" {
				source.payloads[entryName] = []byte("unverified staged bytes")
			}
			var preserved string
			move := func(from *os.Root, oldName string, to *os.Root, newName string) error {
				if action == "native denial" {
					return fs.ErrPermission
				}
				if action == "replaced source" && oldName == Name {
					if err := moveAbsent(from, Name, from, "owner-original"); err != nil {
						t.Fatal(err)
					}
					if err := parent.Mkdir(Name, 0o700); err != nil {
						t.Fatal(err)
					}
					writeFixture(t, filepath.Join(result.Target, "foreign.md"), []byte("preserve"))
					preserved = filepath.Join(to.Name(), newName, "foreign.md")
				}
				if err := moveAbsent(from, oldName, to, newName); err != nil {
					return err
				}
				if action == "uninstall" && oldName == Name {
					return parent.Mkdir(Name, 0o700)
				}
				if oldName == stageName {
					switch action {
					case "update":
						writeFixture(t, filepath.Join(result.Target, "unexpected.txt"), []byte("new unowned data"))
					case "changed backup":
						preserved = filepath.Join(from.Name(), backupName, "unexpected.txt")
						writeFixture(t, preserved, []byte("preserve"))
					case "unowned transaction entry":
						writeFixture(t, filepath.Join(from.Name(), "unexpected.txt"), []byte("preserve transaction data"))
					}
				}
				return nil
			}
			if err := executeTransaction(parent, state, nil, operation, old, source, &result, move); err == nil {
				t.Fatalf("%s reported a confirmed effect", action)
			}
			if action == "native denial" {
				if err := confirmManaged(parent, state, old); err != nil {
					t.Fatalf("denied move changed the target: %v", err)
				}
			}
			if preserved != "" {
				if data, err := os.ReadFile(preserved); err != nil || string(data) != "preserve" {
					t.Fatalf("uncertain data was changed: %q, %v", data, err)
				}
			}
			if action == "replaced source" {
				if err := old.confirm(parent, "owner-original"); err != nil {
					t.Fatalf("source identity was lost: %v", err)
				}
			}
		})
	}
}

func TestOrphanedReceiptRequiresReconciliation(t *testing.T) {
	requireNativeManager(t)
	for _, entry := range []string{"installation", "skills directory"} {
		t.Run(entry, func(t *testing.T) {
			project := privateTestProject(t)
			result := manageState(t, project, "install", stateInstalled)
			name := result.Target
			if entry == "skills directory" {
				name = filepath.Dir(name)
			}
			if err := os.Rename(name, name+".retained"); err != nil {
				t.Fatal(err)
			}
			assertManageError(t, "status", project, ErrDrift)
			assertManageError(t, "install", project, ErrDrift)
			if _, err := os.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("an orphaned receipt caused a replacement: %v", err)
			}
		})
	}
}

func TestManagedScopeRejectsReboundSkillsDirectory(t *testing.T) {
	requireNativeManager(t)
	result := manageState(t, privateTestProject(t), "install", stateInstalled)
	parent, state, original := openSkillTestRoots(t, result.Target)
	if err := moveAbsent(state, "skills", state, "retained-skills"); err != nil {
		const sharingViolation syscall.Errno = 32
		if runtime.GOOS == "windows" && errors.Is(err, sharingViolation) {
			if err := confirmManaged(parent, state, original); err != nil {
				t.Fatalf("sharing denial affected the original: %v", err)
			}
			return
		}
		t.Fatal(err)
	}
	if err := confirmSkillScope(parent, state); !errors.Is(err, ErrDrift) {
		t.Fatalf("detached original was still admitted: %v", err)
	}
	if err := state.Mkdir("skills", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := confirmSkillScope(parent, state); !errors.Is(err, ErrDrift) {
		t.Fatalf("replacement scope was admitted: %v", err)
	}
	if err := withOwnedRoot(state, "retained-skills", func(held *os.Root) error {
		return original.confirm(held, Name)
	}); err != nil {
		t.Fatalf("rebound scope affected the original: %v", err)
	}
}

func TestInterruptionsPreservePreviousInstallationAndReceipt(t *testing.T) {
	requireNativeManager(t)
	for _, interruption := range []string{"edited old receipt", "blocked receipt move", "substituted receipt",
		"changed stage", "changed next receipt", "blocked next receipt", "blocked rollback tree", "blocked rollback receipt", "blocked rollback with drift"} {
		t.Run(interruption, func(t *testing.T) {
			project := privateTestProject(t)
			oldResult := installPriorRelease(t, project)
			parent, state, old := openSkillTestRoots(t, oldResult.Target)
			source, err := embeddedBundle()
			if err != nil {
				t.Fatal(err)
			}
			const preserved = "bytes to preserve"
			var recovery, edited string
			move := func(from *os.Root, oldName string, to *os.Root, newName string) error {
				if oldName == stageName && strings.HasPrefix(interruption, "blocked rollback") ||
					oldName == nextReceipt && interruption == "blocked next receipt" ||
					oldName == backupName && interruption == "blocked rollback tree" ||
					oldName == receiptName && (interruption == "blocked receipt move" ||
						interruption == "blocked rollback receipt" && from.Name() == recovery) {
					return fs.ErrPermission
				}
				if oldName == receiptName && interruption == "substituted receipt" {
					writeFixture(t, filepath.Join(from.Name(), oldName), []byte(preserved))
					edited = filepath.Join(to.Name(), newName)
				}
				if err := moveAbsent(from, oldName, to, newName); err != nil {
					return err
				}
				if interruption == "blocked rollback with drift" && oldName == backupName {
					edited = filepath.Join(to.Name(), newName, "unexpected.md")
					writeFixture(t, edited, []byte(preserved))
				}
				if oldName == Name {
					recovery = to.Name()
					switch interruption {
					case "edited old receipt":
						edited = filepath.Join(state.Name(), receiptName)
					case "changed stage":
						edited = filepath.Join(to.Name(), stageName, entryName)
					case "changed next receipt":
						edited = filepath.Join(to.Name(), nextReceipt)
					}
					if edited != "" {
						writeFixture(t, edited, []byte(preserved))
					}
				}
				return nil
			}
			if err := manageAt(parent, state, "update", source, &oldResult, move); err == nil {
				t.Fatal("interrupted update reported success")
			}
			if recovery == "" {
				t.Fatal("test did not reach the archive move")
			}
			if edited != "" {
				data, err := os.ReadFile(edited)
				if err != nil || string(data) != preserved {
					t.Fatalf("uncertain bytes changed: %q, %v", data, err)
				}
			}
			if interruption == "blocked rollback with drift" {
				if _, err := state.Lstat(receiptName); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("restoration claimed the modified original: %v", err)
				}
			} else if interruption == "blocked rollback receipt" {
				if err := old.confirm(parent, Name); err != nil {
					t.Fatal("rollback lost the original skill")
				}
			} else {
				if err := withOwnedRoot(state, filepath.Base(recovery), func(root *os.Root) error {
					return old.confirm(root, backupName)
				}); err != nil {
					t.Fatalf("interruption lost the original skill: %v", err)
				}
			}
			assertManageError(t, "status", project, ErrBusy)
		})
	}
}

func TestTransactionRejectsSubstitutedIdenticalStage(t *testing.T) {
	requireNativeManager(t)
	source, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name    string
		moveErr error
	}{
		{"native move", nil},
		{"native denial", fs.ErrPermission},
	} {
		t.Run(row.name, func(t *testing.T) {
			project := privateTestProject(t)
			oldResult := installPriorRelease(t, project)
			parent, state, previous := openSkillTestRoots(t, oldResult.Target)
			var transaction string
			move := func(from *os.Root, oldName string, to *os.Root, newName string) error {
				if oldName != stageName {
					return moveAbsent(from, oldName, to, newName)
				}
				transaction = from.Name()
				if err := moveAbsent(from, stageName, from, "retained-stage"); err != nil {
					t.Fatal(err)
				}
				next := installation{manifestFormat, oldResult.Target, source.identity, source.files}
				if err := prepare(from, next, source.payloads); err != nil {
					t.Fatal(err)
				}
				if row.moveErr != nil {
					return row.moveErr
				}
				if err := moveAbsent(from, oldName, to, newName); err != nil {
					t.Fatalf("test requires a successful native move of the substituted stage: %v", err)
				}
				return nil
			}
			err := manageAt(parent, state, "update", source, &oldResult, move)
			if !errors.Is(err, ErrDrift) {
				t.Fatalf("substituted stage did not report drift: %v", err)
			}
			if row.moveErr != nil {
				if !errors.Is(err, row.moveErr) {
					t.Fatalf("substituted stage lost the native denial: %v", err)
				}
				if err := confirmManaged(parent, state, nil); err != nil {
					t.Fatalf("failed publication changed the live target or receipt: %v", err)
				}
			}
			if err := withOwnedRoot(state, filepath.Base(transaction), func(root *os.Root) error {
				return errors.Join(previous.confirm(root, backupName), previous.confirmReceipt(root, receiptName))
			}); err != nil {
				t.Fatalf("substituted stage lost recovery evidence: %v", err)
			}
			assertManageError(t, "status", project, ErrBusy)
		})
	}
}

func TestTransactionRefusesUnrelatedManagementRoots(t *testing.T) {
	requireNativeManager(t)
	statePath := privateTestProject(t)
	state, err := os.OpenRoot(statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	parent, err := os.OpenRoot(privateTestProject(t))
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	source, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	result := Result{Target: filepath.Join(parent.Name(), Name)}
	rejectMove := func(*os.Root, string, *os.Root, string) error {
		t.Fatal("an unrelated directory got to the move boundary")
		return nil
	}
	for _, replacement := range []bool{false, true} {
		if replacement {
			if err := state.Mkdir(filepath.Base(parent.Name()), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := executeTransaction(parent, state, nil, "install", nil, source, &result, rejectMove); !errors.Is(err, ErrDrift) {
			t.Fatalf("unrelated management roots reported %v", err)
		}
	}
	if err := requireAbsent(parent, Name); err != nil {
		t.Fatalf("unrelated directory received an installation: %v", err)
	}
}

func TestFirstInstallLeavesUnexpectedTransactionData(t *testing.T) {
	requireNativeManager(t)
	project := privateTestProject(t)
	statePath := filepath.Join(project, ".agents")
	parentPath := filepath.Join(statePath, "skills")
	if err := os.MkdirAll(parentPath, 0o700); err != nil {
		t.Fatal(err)
	}
	state, err := os.OpenRoot(statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	parent, err := os.OpenRoot(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	source, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	var extra string
	move := func(from *os.Root, oldName string, to *os.Root, newName string) error {
		if oldName == nextReceipt {
			extra = filepath.Join(from.Name(), "foreign.md")
			writeFixture(t, extra, []byte("needed for recovery"))
		}
		return moveAbsent(from, oldName, to, newName)
	}
	result := Result{Target: filepath.Join(parentPath, Name)}
	if err := manageAt(parent, state, "install", source, &result, move); err == nil {
		t.Fatal("an unresolved installation was reported as complete")
	}
	if got, err := os.ReadFile(extra); err != nil || string(got) != "needed for recovery" {
		t.Fatalf("unowned transaction data was changed: %q, %v", got, err)
	}
	assertManageError(t, "status", project, ErrBusy)
}

func TestNativeRejectsMissingAndClosedAnchors(t *testing.T) {
	requireNativeManager(t)
	project := privateTestProject(t)
	if err := withNativeAnchor(filepath.Join(project, "absent"), func(*os.Root) error {
		t.Fatal("absent anchor used")
		return nil
	}); err == nil {
		t.Fatal("absent anchor reported success")
	}
	live, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	closed, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	for _, roots := range [][2]*os.Root{{live, closed}, {closed, live}} {
		if err := moveAbsent(roots[0], "source", roots[1], "destination"); err == nil {
			t.Fatal("closed root allowed a move")
		}
	}
	for _, paths := range [][2]string{{"source\x00", "destination"}, {"source", "destination\x00"}} {
		if err := moveAbsent(live, paths[0], live, paths[1]); err == nil {
			t.Fatal("invalid native operand allowed a move")
		}
	}
	if file, err := openOwned(closed, entryName, false); err == nil {
		file.Close()
		t.Fatal("closed root allowed a read")
	}
	if _, err := directoryIdentity(closed); err == nil {
		t.Fatal("closed root established an identity")
	}
	file, err := live.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeSkillIdentity(file, true); !errors.Is(err, ErrDrift) {
		t.Fatalf("closed descriptor reported %v", err)
	}
	if err := expectEntries(closed, []string{entryName}); err == nil {
		t.Fatal("closed root was enumerated successfully")
	}
	if err := withOwnedRoot(live, "absent", func(*os.Root) error {
		t.Fatal("missing child was accepted")
		return nil
	}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("bound child error: %v", err)
	}
}

func TestReadOnlySkillTargetsCannotCreateFixtures(t *testing.T) {
	requireNativeManager(t)
	project := filepath.Join(privateTestProject(t), "readonly")
	readonlyTestDirectory(t, project)
	assertManageError(t, "install", project, fs.ErrPermission)

	project = privateTestProject(t)
	account := filepath.Join(project, ".agents")
	if err := os.Mkdir(account, 0o700); err != nil {
		t.Fatal(err)
	}
	readonlyTestDirectory(t, filepath.Join(account, "skills"))
	assertManageError(t, "install", project, fs.ErrPermission)

	readOnly, err := os.OpenRoot(filepath.Join(account, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	if err := executeTransaction(readOnly, readOnly, nil, "install", nil, bundle{}, &Result{}, moveAbsent); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("staging in a readonly directory reported %v", err)
	}
}

func TestFailedTransitionRetainsOperationLock(t *testing.T) {
	requireNativeManager(t)
	project := privateTestProject(t)
	result := installPriorRelease(t, project)
	parent, state, _ := openSkillTestRoots(t, result.Target)
	source, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	failPublish := func(from *os.Root, oldName string, to *os.Root, newName string) error {
		if oldName == stageName {
			return fs.ErrPermission
		}
		return moveAbsent(from, oldName, to, newName)
	}
	if err := manageAt(parent, state, "update", source, &result, failPublish); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("failed transition reported %v", err)
	}
	if _, err := parent.Lstat(lockName); err != nil {
		t.Fatalf("failed transition lost its lock: %v", err)
	}
	assertManageError(t, "update", project, ErrBusy)
}

func TestStagedWritesNeverReplaceAnExistingEntryOrManifest(t *testing.T) {
	requireNativeManager(t)
	for _, occupied := range []string{entryName, manifestName} {
		t.Run(occupied, func(t *testing.T) {
			path := privateTestProject(t)
			stage, err := os.OpenRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			defer stage.Close()
			if err := stage.Mkdir(referenceDir, 0o700); err != nil {
				t.Fatal(err)
			}
			source, err := embeddedBundle()
			if err != nil {
				t.Fatal(err)
			}
			original := []byte("unowned contents")
			writeFixture(t, filepath.Join(path, occupied), original)
			manifest := installation{manifestFormat, path, source.identity, source.files}
			err = withOwnedRoot(stage, referenceDir, func(references *os.Root) error {
				return writeStagedBundle(stage, references, manifest, source.payloads)
			})
			if !errors.Is(err, fs.ErrExist) {
				t.Fatalf("staging output did not refuse occupied data: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(path, occupied))
			if err != nil || !bytes.Equal(got, original) {
				t.Fatalf("staging changed unowned contents: %q, %v", got, err)
			}
		})
	}
}

func TestInspectorRejectsNonDirectoryInstallation(t *testing.T) {
	requireNativeManager(t)
	project := privateTestProject(t)
	target := filepath.Join(project, ".agents", "skills", Name)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, target, []byte("unmanaged file"))
	assertManageError(t, "status", project, ErrDrift)
	assertManageError(t, "install", project, ErrDrift)
}
