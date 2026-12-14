//go:build windows

package agentskill

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	stageRetryBudget = 500 * time.Millisecond
	stageRetryDelay  = 40 * time.Millisecond
	sharingViolation = syscall.Errno(32)
)

var errStageRetryBudget = errors.New("skill publication rename start budget expired")

type publicationReceipts struct {
	next, previous skillIdentity
}

type stageRetryOperations struct {
	now  func() time.Time
	wait func(time.Duration)
	move func(func() error) error
}

func (p stagePublication) moveStage(move skillMove) (error, bool) {
	return p.moveStageWithOps(move, stageRetryOperations{now: time.Now, wait: time.Sleep, move: p.retryNativeMove})
}

func (p stagePublication) moveStageWithOps(move skillMove, ops stageRetryOperations) (error, bool) {
	if p.lock == nil {
		return p.firstMove(move)
	}
	receipts, err := p.readPublicationReceipts()
	if err != nil {
		return err, true
	}
	first, preserve := p.firstMove(move)
	if preserve {
		return first, true
	}
	// Only the direct native error qualifies. A path admission error or a
	// native error joined with a failed scope check cannot grant a retry.
	failure, ok := first.(*windowsStageRenameFailure)
	if !ok || failure.failedAt.IsZero() ||
		(failure.Err != syscall.ERROR_ACCESS_DENIED && failure.Err != sharingViolation) {
		return first, false
	}
	deadline := failure.failedAt.Add(stageRetryBudget)
	if err := p.reconcileFailedPublication(receipts); err != nil {
		return errors.Join(first, err), true
	}
	if deadline.Sub(ops.now()) <= stageRetryDelay {
		return errors.Join(first, errStageRetryBudget), false
	}
	ops.wait(stageRetryDelay)
	second := errStageRetryBudget
	if ops.now().Before(deadline) {
		second = ops.move(func() error {
			if err := p.reconcileFailedPublication(receipts); err != nil {
				return errors.Join(ErrDrift, err)
			}
			if !ops.now().Before(deadline) {
				return errStageRetryBudget
			}
			return nil
		})
	}
	if second == nil {
		if err := errors.Join(p.confirmScope(), p.confirmPublicationLock()); err != nil {
			return err, true
		}
		return nil, false
	}
	if err := p.reconcileFailedPublication(receipts); err != nil {
		return errors.Join(first, second, err), true
	}
	return errors.Join(first, second), errors.Is(second, ErrDrift)
}

func (p stagePublication) reconcileFailedPublication(want publicationReceipts) error {
	if err := p.confirmStage(); err != nil {
		return err
	}
	if err := errors.Join(p.confirmPublicationLock(), confirmManaged(p.parent, p.state, nil)); err != nil {
		return err
	}
	entries := []string{stageName, nextReceipt}
	if p.current != nil {
		entries = append(entries, backupName, receiptName)
		if err := p.current.confirm(p.transaction, backupName); err != nil {
			return err
		}
	}
	if err := expectEntries(p.transaction, entries); err != nil {
		return err
	}
	got, err := p.readPublicationReceipts()
	if err != nil || got != want {
		return errors.Join(ErrDrift, err)
	}
	return nil
}

func (p stagePublication) confirmPublicationLock() error {
	if filepath.Base(p.lock.Name()) != lockName || confirmChildRoot(p.parent, p.lock) != nil {
		return ErrDrift
	}
	return expectEntries(p.lock, nil)
}

func (p stagePublication) readPublicationReceipts() (publicationReceipts, error) {
	next, err := publicationReceiptIdentity(p.transaction, nextReceipt, p.staged.receipt())
	if err != nil {
		return publicationReceipts{}, err
	}
	var previous skillIdentity
	if p.current != nil {
		previous, err = publicationReceiptIdentity(p.transaction, receiptName, p.current.receipt())
		if err != nil {
			return publicationReceipts{}, err
		}
	}
	return publicationReceipts{next: next, previous: previous}, nil
}

func publicationReceiptIdentity(root *os.Root, name string, want []byte) (skillIdentity, error) {
	file, err := openOwned(root, name, false)
	if err != nil {
		return skillIdentity{}, errors.Join(ErrDrift, err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(len(want))+1))
	if err != nil || !bytes.Equal(data, want) {
		return skillIdentity{}, errors.Join(ErrDrift, err)
	}
	return nativeSkillIdentity(file, false)
}

func (p stagePublication) retryNativeMove(verify func() error) error {
	return moveWindowsAbsent(p.transaction, stageName, p.parent, Name, func(from, to string) error {
		parent, err := directoryIdentity(p.parent)
		if err != nil {
			return err
		}
		const deleteAccess, addSubdirectory = 0x00010000, 0x00000004
		if err := confirmWindowsDirectoryAccess(from, deleteAccess, p.staged.directory); err != nil {
			return err
		}
		if err := confirmWindowsDirectoryAccess(filepath.Dir(to), addSubdirectory, parent); err != nil {
			return err
		}
		return verify()
	})
}

func confirmWindowsDirectoryAccess(path string, access uint32, want skillIdentity) (err error) {
	const readAttributes = 0x80
	const shareAll = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	handle, err := openWindowsDirectory(path, access|syscall.STANDARD_RIGHTS_READ|readAttributes, shareAll)
	if err != nil {
		return &os.PathError{Op: "verify skill publication access", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(handle), path)
	defer func() { err = errors.Join(err, file.Close()) }()
	if !ownedHandle(file, true) {
		return ErrDrift
	}
	got, err := nativeSkillIdentity(file, true)
	if err != nil || got != want {
		return errors.Join(ErrDrift, err)
	}
	return nil
}
