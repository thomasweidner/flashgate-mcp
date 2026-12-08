package fs

import (
	"context"
	"path/filepath"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

// CheckFile binds a diagnostic object to its creation-time identity and parent.
// Only an exclusive native create followed by a successful identity check can
// produce a usable value. The object and path are deliberately opaque.
type CheckFile struct {
	backend  *LocalFileSystem
	relative string
	target   effectPath
}

func (f *LocalFileSystem) CheckCreateFile(path string, size int64) error {
	f.effects.Lock()
	defer f.effects.Unlock()
	if path != filepath.Base(path) || path == "." {
		return ErrFileTypeDenied
	}
	if err := f.validateFileOperandSpelling(path); err != nil {
		return err
	}
	if size <= 0 || size > min(f.limits.MaxFileSize, f.limits.MaxWriteSize, f.limits.MaxScanSize,
		f.limits.MaxTempSize, f.limits.MaxResultSize) {
		return ErrLimitExceeded
	}
	resolved, err := f.guard.ResolveForCreate(path)
	if err != nil {
		return err
	}
	target, err := f.inspectEffect(resolved.String(), true)
	if err != nil {
		return err
	}
	if err := f.checkOperandName(path, target, true); err != nil {
		return err
	}
	if target.info != nil || target.leafLink {
		return ErrFileExists
	}
	if err := f.recheckEffect(target, true); err != nil {
		return err
	}
	return f.validateNativeRoot()
}

func (f *LocalFileSystem) CreateCheckFile(ctx context.Context, path string, content []byte,
	admit func() error) (*CheckFile, IOCompletion, error) {
	var created CheckFile
	completion, err := f.writeIO(ctx, path, content, false, &created, []func() error{admit})
	if created.backend == nil {
		return nil, completion, err
	}
	return &created, completion, err
}

func (f *LocalFileSystem) ReadCheckFile(path string, maxBytes int64, owned *CheckFile,
	admit func() error) ([]byte, *uint64, error) {
	if owned == nil {
		return nil, nil, security.ErrConfigurationAccess
	}
	return f.readMeasured(path, maxBytes, owned, []func() error{admit})
}

func (f *LocalFileSystem) RemoveCheckFile(path string, owned *CheckFile, admit func() error) error {
	if owned == nil {
		return security.ErrConfigurationAccess
	}
	return f.delete(path, false, owned, []func() error{admit})
}

func (f *LocalFileSystem) checkOwnedFile(path string, actual effectPath, owned *CheckFile, mutation bool) error {
	if owned.backend != f || owned.relative != path || owned.target.path != actual.path ||
		actual.leafLink || actual.info == nil || !actual.info.Mode().IsRegular() ||
		!sameEffectInfo(owned.target.info, actual.info) {
		return security.ErrConfigurationAccess
	}
	return f.recheckEffect(owned.target, mutation)
}
