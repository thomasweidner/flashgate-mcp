package fs

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

// Write writes a file. Existing files are only overwritten when overwrite is true.
func (f *LocalFileSystem) Write(path string, content []byte, overwrite bool, admission ...func() error) error {
	_, err := f.WriteMeasured(path, content, overwrite, admission...)
	return err
}

// WriteMeasured also returns the byte count actually reported by native I/O.
func (f *LocalFileSystem) WriteMeasured(path string, content []byte, overwrite bool, admission ...func() error) (*uint64, error) {
	completion, err := f.WriteIO(context.Background(), path, content, overwrite, admission...)
	return completion.WrittenBytes, err
}

func (f *LocalFileSystem) WriteIO(ctx context.Context, path string, content []byte, overwrite bool, admission ...func() error) (completion IOCompletion, failure error) {
	return f.writeIO(ctx, path, content, overwrite, nil, admission)
}

func (f *LocalFileSystem) writeIO(ctx context.Context, path string, content []byte, overwrite bool,
	created *CheckFile, admission []func() error) (completion IOCompletion, failure error) {
	owner := f
	f = f.withObservedIOFixture(ctx)
	defer completion.finish(false, &failure)
	f.effects.Lock()
	defer f.effects.Unlock()
	if err := ctx.Err(); err != nil {
		return completion, err
	}
	if err := f.validateFileOperandSpelling(path); err != nil {
		return completion, err
	}

	safePath, err := f.guard.ResolveForCreate(path)
	if err != nil {
		return completion, err
	}

	if int64(len(content)) > min(f.limits.MaxFileSize, f.limits.MaxWriteSize) {
		return completion, ErrLimitExceeded
	}

	target, err := f.inspectEffect(safePath.String(), true)
	if err != nil {
		return completion, err
	}
	if err := f.checkOperandName(path, target, true); err != nil {
		return completion, err
	}
	if info := target.info; info != nil {
		if info.IsDir() {
			return completion, ErrPathIsDirectory
		}

		if !overwrite {
			return completion, ErrFileExists
		}
	}

	completion.ExpectedBytes = new(uint64(len(content)))
	file, err := f.openDestination(ctx, target, 0o600, &completion, func() error { return admitEffect(admission) })
	if err != nil {
		return completion, err
	}
	defer f.finalizeIO(file, "destination", &completion.DestinationClose, &failure)

	info, err := f.checkDestination(file, target)
	if err != nil {
		completion.uncertain = true
		return completion, err
	}
	if created != nil {
		target.info = info
		*created = CheckFile{backend: owner, relative: path, target: target}
	}
	if err := writeContentIO(ctx, f.transferWriter("write_transfer", file), content, &completion); err != nil {
		return completion, err
	}
	err = f.verifyWritten(file, target, &completion)
	return completion, err
}

func (f *LocalFileSystem) verifyWritten(file *os.File, target effectPath, completion *IOCompletion) error {
	info, err := f.checkDestination(file, target)
	if err != nil {
		completion.uncertain = true
		return err
	}
	if uint64(info.Size()) != *completion.ExpectedBytes {
		completion.uncertain = true
		return IOFinalizeFailed
	}
	return nil
}

func (f *LocalFileSystem) mkdirProtected(path string, admission []func() error) (bool, error) {
	var missing []string
	var parentInfo os.FileInfo
	for current := path; ; current = filepath.Dir(current) {
		info, err := effectInfo(current)
		if err != nil {
			return false, err
		}
		if info != nil {
			if current == path {
				if _, err := f.inspectEffect(current, true); err != nil {
					return false, err
				}
			}
			if !info.IsDir() {
				return false, ErrPathIsNotDirectory
			}
			parentInfo = info
			break
		}
		if _, err := f.inspectEffect(current, true); err != nil {
			return false, err
		}
		missing = append(missing, current)
		if filepath.Dir(current) == current {
			return false, security.ErrConfigurationAccess
		}
	}
	if len(missing) == 0 {
		return false, admitEffect(admission)
	}
	slices.Reverse(missing)
	for index, current := range missing {
		operand, err := f.inspectEffect(current, true)
		if err != nil || operand.info != nil || !sameEffectInfo(operand.parent, parentInfo) {
			return false, security.ErrConfigurationAccess
		}
		if err := f.recheckEffect(operand, true); err != nil {
			return false, err
		}
		if err := admitEffect(admission); err != nil {
			return false, err
		}
		if err := f.mkdirNative(operand, 0o700); err != nil {
			return false, err
		}
		if index < len(missing)-1 {
			parentInfo, err = effectInfo(current)
			if err != nil || parentInfo == nil || !parentInfo.IsDir() {
				return false, security.ErrConfigurationAccess
			}
		}
	}
	return true, nil
}

// Mkdir creates a directory and any missing parent directories and reports whether the leaf was created.
func (f *LocalFileSystem) Mkdir(path string, admission ...func() error) (bool, error) {
	f.effects.Lock()
	defer f.effects.Unlock()

	safePath, err := f.guard.ResolveForCreate(path)
	if err != nil {
		return false, err
	}
	if pathsEquivalent(safePath.String(), f.guard.Root()) {
		operand, err := f.inspectPath(safePath.String())
		if err != nil {
			return false, err
		}
		if err := f.recheckPath(operand); err != nil {
			return false, err
		}
		return false, admitEffect(admission)
	}
	return f.mkdirProtected(safePath.String(), admission)
}
