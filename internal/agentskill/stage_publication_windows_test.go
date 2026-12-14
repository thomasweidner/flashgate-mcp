//go:build windows

package agentskill

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func publicationFixture(t *testing.T, update bool) stagePublication {
	t.Helper()
	project := privateTestProject(t)
	statePath := filepath.Join(project, ".agents")
	if err := os.MkdirAll(filepath.Join(statePath, "skills", lockName), 0o700); err != nil {
		t.Fatal(err)
	}
	state, err := os.OpenRoot(statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	open := func(root *os.Root, name string) *os.Root {
		child, err := ownedRoot(root, name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = child.Close() })
		return child
	}
	parent := open(state, "skills")
	lock := open(parent, lockName)
	if err := state.Mkdir("txn", 0o700); err != nil {
		t.Fatal(err)
	}
	txn := open(state, "txn")
	bundle, err := embeddedBundle()
	if err != nil {
		t.Fatal(err)
	}
	manifest := installation{manifestFormat, filepath.Join(parent.Name(), Name), bundle.identity, bundle.files}
	if err := prepare(txn, manifest, bundle.payloads); err != nil {
		t.Fatal(err)
	}
	bind := func(name, receipt string) *skillTree {
		tree, err := bindTree(txn, name, manifest.Target)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tree.root.Close() })
		if err := writeNew(txn, receipt, tree.receipt()); err != nil {
			t.Fatal(err)
		}
		return tree
	}
	staged := bind(stageName, nextReceipt)
	var current *skillTree
	if update {
		if err := txn.Mkdir(backupName, 0o700); err != nil {
			t.Fatal(err)
		}
		backup := open(txn, backupName)
		if err := backup.Mkdir(referenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeStagedBundle(backup, open(backup, referenceDir), manifest, bundle.payloads); err != nil {
			t.Fatal(err)
		}
		current = bind(backupName, receiptName)
	}
	return stagePublication{parent: parent, state: state, transaction: txn, lock: lock, staged: staged, current: current,
		confirmScope: func() error { return errors.Join(confirmSkillScope(parent, state), confirmChildRoot(state, txn)) }}
}

func publicationFailure(code syscall.Errno, at time.Time) *windowsStageRenameFailure {
	return &windowsStageRenameFailure{&os.LinkError{Op: "move absent skill", Err: code}, at}
}

func TestWindowsStagePublicationRetryContract(t *testing.T) {
	replaceReceipt := func(t *testing.T, p stagePublication, name string, want []byte) {
		t.Helper()
		if err := moveAbsent(p.transaction, name, p.state, "displaced-receipt"); err != nil {
			t.Fatal(err)
		}
		if err := writeNew(p.transaction, name, want); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		name             string
		code             syscall.Errno
		joinScopeFailure bool
		unboundError     bool
		breakScope       bool
		breakAfterSecond bool
		update           bool
		afterFirst       func(*testing.T, *stagePublication)
		duringWait       func(*testing.T, *stagePublication)
		moveSetup        error
		beforeStart      time.Duration
		afterEffect      func(*testing.T, *stagePublication) error
		wantSecond       bool
		wantPreserve     bool
		wantError        bool
	}{
		{name: "first success"},
		{name: "access status permits one guarded attempt", code: syscall.ERROR_ACCESS_DENIED, wantSecond: true},
		{name: "sharing status permits one guarded attempt", code: sharingViolation, update: true, wantSecond: true},
		{name: "native collision", code: syscall.Errno(183), wantError: true},
		{name: "access status outside the native rename", code: syscall.ERROR_ACCESS_DENIED, unboundError: true, wantError: true},
		{name: "scope error joined to native failure", code: sharingViolation, joinScopeFailure: true, wantError: true},
		{name: "access preflight denied", code: syscall.ERROR_ACCESS_DENIED, moveSetup: fs.ErrPermission, wantError: true},
		{name: "budget consumed before waiting", code: sharingViolation, beforeStart: stageRetryBudget, wantError: true},
		{name: "budget reached at effect boundary", code: sharingViolation, beforeStart: stageRetryBudget - stageRetryDelay, wantError: true},
		{name: "occupation", code: sharingViolation, wantPreserve: true, wantError: true,
			afterFirst: func(t *testing.T, p *stagePublication) {
				if err := p.parent.Mkdir(Name, 0o700); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "live receipt appeared", code: sharingViolation, wantPreserve: true, wantError: true,
			afterFirst: func(t *testing.T, p *stagePublication) {
				writeFixture(t, filepath.Join(p.state.Name(), receiptName), p.staged.receipt())
			}},
		{name: "prepared content drift", code: sharingViolation, wantPreserve: true, wantError: true,
			afterFirst: func(t *testing.T, p *stagePublication) {
				writeFixture(t, filepath.Join(p.staged.root.Name(), entryName), []byte("changed"))
			}},
		{name: "next receipt identity drift", code: sharingViolation, wantPreserve: true, wantError: true,
			afterFirst: func(t *testing.T, p *stagePublication) { replaceReceipt(t, *p, nextReceipt, p.staged.receipt()) }},
		{name: "receipt changed during wait", code: sharingViolation, wantPreserve: true, wantError: true,
			duringWait: func(t *testing.T, p *stagePublication) { replaceReceipt(t, *p, nextReceipt, p.staged.receipt()) }},
		{name: "backup receipt identity drift", code: sharingViolation, update: true, wantPreserve: true, wantError: true,
			afterFirst: func(t *testing.T, p *stagePublication) { replaceReceipt(t, *p, receiptName, p.current.receipt()) }},
		{name: "backup content drift", code: sharingViolation, update: true, wantPreserve: true, wantError: true,
			afterFirst: func(t *testing.T, p *stagePublication) {
				writeFixture(t, filepath.Join(p.current.root.Name(), entryName), []byte("changed backup"))
			}},
		{name: "unowned transaction member", code: sharingViolation, wantPreserve: true, wantError: true,
			afterFirst: func(t *testing.T, p *stagePublication) {
				writeFixture(t, filepath.Join(p.transaction.Name(), "unowned"), []byte("keep"))
			}},
		{name: "lock identity drift", code: sharingViolation, wantPreserve: true, wantError: true,
			afterFirst: func(t *testing.T, p *stagePublication) {
				if err := moveAbsent(p.parent, lockName, p.state, "displaced-lock"); err != nil {
					t.Fatal(err)
				}
				if err := p.parent.Mkdir(lockName, 0o700); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "scope or parent drift", code: sharingViolation, breakScope: true, wantPreserve: true, wantError: true},
		{name: "scope lost after retry", code: sharingViolation, breakAfterSecond: true, wantSecond: true, wantPreserve: true, wantError: true},
		{name: "persistent native conflict", code: sharingViolation, wantSecond: true, wantError: true,
			afterEffect: func(_ *testing.T, _ *stagePublication) error { return sharingViolation }},
		{name: "contradictory second poststate", code: sharingViolation, wantSecond: true, wantPreserve: true, wantError: true,
			afterEffect: func(t *testing.T, p *stagePublication) error {
				if err := p.parent.Mkdir(Name, 0o700); err != nil {
					t.Fatal(err)
				}
				return sharingViolation
			}},
	} {
		t.Run(row.name, func(t *testing.T) {
			p := publicationFixture(t, row.update)
			now := time.Now()
			firstCount, waitCount, secondCount := 0, 0, 0
			confirmScope := p.confirmScope
			p.confirmScope = func() error {
				if row.breakScope && firstCount != 0 || row.breakAfterSecond && secondCount != 0 {
					return ErrDrift
				}
				return confirmScope()
			}
			first := func(*os.Root, string, *os.Root, string) error {
				firstCount++
				if row.code == 0 {
					return nil
				}
				if row.afterFirst != nil {
					row.afterFirst(t, &p)
				}
				if row.joinScopeFailure {
					return errors.Join(publicationFailure(row.code, now), ErrDrift)
				}
				if row.unboundError {
					return row.code
				}
				if row.beforeStart == stageRetryBudget {
					return publicationFailure(row.code, now.Add(-row.beforeStart))
				}
				return publicationFailure(row.code, now)
			}
			ops := stageRetryOperations{
				now: func() time.Time { return now },
				wait: func(delay time.Duration) {
					waitCount++
					now = now.Add(delay)
					if row.duringWait != nil {
						row.duringWait(t, &p)
					}
				},
				move: func(verify func() error) error {
					now = now.Add(row.beforeStart)
					if row.moveSetup != nil {
						return row.moveSetup
					}
					if err := verify(); err != nil {
						return err
					}
					secondCount++
					if row.afterEffect != nil {
						return row.afterEffect(t, &p)
					}
					return nil
				},
			}
			err, preserve := p.moveStageWithOps(first, ops)
			if (err != nil) != row.wantError || preserve != row.wantPreserve || firstCount != 1 ||
				secondCount > 1 || (secondCount == 1) != row.wantSecond || (row.code == 0 && waitCount != 0) {
				t.Fatalf("publication calls first=%d wait=%d second=%d, preserve=%t, err=%v",
					firstCount, waitCount, secondCount, preserve, err)
			}
		})
	}
}

func TestWindowsStagePublicationRefusesUnboundReceipts(t *testing.T) {
	for _, row := range []struct {
		name    string
		receipt string
		missing bool
	}{
		{"missing next receipt", nextReceipt, true},
		{"missing prior receipt", receiptName, true},
		{"changed next receipt", nextReceipt, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			p := publicationFixture(t, row.receipt == receiptName)
			if row.missing {
				if err := moveAbsent(p.transaction, row.receipt, p.state, "held-receipt"); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFixture(t, filepath.Join(p.transaction.Name(), row.receipt), []byte("changed receipt"))
			}
			err, preserve := p.moveStage(func(*os.Root, string, *os.Root, string) error {
				t.Fatal("an unbound receipt reached the first rename")
				return nil
			})
			if !errors.Is(err, ErrDrift) || !preserve {
				t.Fatalf("unbound receipt preserve=%t, err=%v", preserve, err)
			}
		})
	}
}

func TestWindowsRetryAccessBindsTheActualOperands(t *testing.T) {
	t.Run("changed source identity", func(t *testing.T) {
		p := publicationFixture(t, false)
		p.staged.directory = skillIdentity{}
		if err := p.retryNativeMove(func() error { t.Fatal("wrong source reached final dispatch"); return nil }); !errors.Is(err, ErrDrift) {
			t.Fatalf("substituted source reported %v", err)
		}
		if err := requireAbsent(p.parent, Name); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("destination write denied", func(t *testing.T) {
		p := publicationFixture(t, false)
		path := filepath.Join(p.state.Name(), "destination-without-add")
		createWindowsFixtureDirectory(t, path, "0x00130089", "")
		parent, err := os.OpenRoot(path)
		if err != nil {
			t.Fatal(err)
		}
		defer parent.Close()
		p.parent = parent
		if err := p.retryNativeMove(func() error { t.Fatal("denied destination reached final dispatch"); return nil }); !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("denied destination reported %v", err)
		}
		if err := requireAbsent(parent, Name); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("ordinary access without write trust", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "writable-peer")
		createWindowsFixtureDirectory(t, path, "FA", "(A;OICI;FW;;;WD)")
		const addSubdirectory = 0x00000004
		if err := confirmWindowsDirectoryAccess(path, addSubdirectory, skillIdentity{}); !errors.Is(err, ErrDrift) {
			t.Fatalf("untrusted directory reported %v", err)
		}
	})
}

func TestWindowsStagePublicationWithOpenMember(t *testing.T) {
	t.Run("released before retry", func(t *testing.T) { testWindowsStagePublicationWithOpenMember(t, true) })
	t.Run("still held at retry", func(t *testing.T) { testWindowsStagePublicationWithOpenMember(t, false) })
}

func testWindowsStagePublicationWithOpenMember(t *testing.T, release bool) {
	t.Helper()
	p := publicationFixture(t, false)
	path, err := syscall.UTF16PtrFromString(filepath.Join(p.staged.root.Name(), entryName))
	if err != nil {
		t.Fatal(err)
	}
	const shareAll = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	handle, err := syscall.CreateFile(path, syscall.GENERIC_READ, shareAll, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = syscall.CloseHandle(handle)
		}
	})
	now := time.Now()
	first := func(from *os.Root, old string, to *os.Root, name string) error {
		err := moveAbsent(from, old, to, name)
		failure, ok := err.(*windowsStageRenameFailure)
		if !ok || !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			t.Fatalf("fixture open did not cause the expected native denial: %v", err)
		}
		now = failure.failedAt
		return err
	}
	waits, attempts := 0, 0
	ops := stageRetryOperations{
		now: func() time.Time { return now },
		move: func(verify func() error) error {
			return p.retryNativeMove(func() error {
				if err := verify(); err != nil {
					return err
				}
				attempts++
				return nil
			})
		},
		wait: func(delay time.Duration) {
			waits++
			now = now.Add(delay)
			if release {
				if err := syscall.CloseHandle(handle); err != nil {
					t.Fatal(err)
				}
				closed = true
			}
		},
	}
	err, preserve := p.moveStageWithOps(first, ops)
	if preserve || waits != 1 || attempts != 1 {
		t.Fatalf("publication waits=%d, follow-up dispatches=%d, preserve=%t, err=%v", waits, attempts, preserve, err)
	}
	if release {
		if err != nil || p.staged.confirm(p.parent, Name) != nil {
			t.Fatalf("publication after the member closed did not preserve the stage: %v", err)
		}
	} else {
		if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) || p.confirmStage() != nil ||
			confirmManaged(p.parent, p.state, nil) != nil {
			t.Fatalf("persistent conflict did not return denial with intact source and absent target: %v", err)
		}
	}
}

func TestWindowsPublicationAccessRequiresOrdinaryWriteAdmission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "read-only-destination")
	// Give TempDir cleanup delete access without granting add-subdirectory.
	createWindowsFixtureDirectory(t, path, "0x00130089", "")
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	id, err := directoryIdentity(root)
	if err != nil {
		t.Fatal(err)
	}
	const addSubdirectory = 0x00000004
	if err := confirmWindowsDirectoryAccess(path, addSubdirectory, id); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("ordinary destination write admission reported %v", err)
	}
}
