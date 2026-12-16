package fs

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/thomasweidner/flashgate-mcp/internal/resource"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

const (
	listBatchSize     = 64
	maxListResultCost = 16 * 1024 * 1024
	listEntryCost     = 32
)

var errReadDirFile = errors.New("cannot read directory entries from a file")

// List lists directory entries.
func (f *LocalFileSystem) List(path string, admission ...func() error) ([]Entry, error) {
	f.effects.Lock()
	defer f.effects.Unlock()

	safePath, err := f.resolveExisting(path)
	if err != nil {
		return nil, err
	}

	operand, err := f.inspectPath(safePath.String())
	if err != nil {
		return nil, err
	}
	if operand.info == nil {
		return nil, ErrNotFound
	}
	if !operand.info.IsDir() {
		// Keep the directory-read failure on the existing redacted error
		// path while avoiding a content handle on a regular file.
		return nil, &os.PathError{Op: "readdir", Path: operand.path, Err: errReadDirFile}
	}
	if err := f.recheckPath(operand); err != nil {
		return nil, err
	}
	dir, err := f.openNative(operand, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Stat()
	if err != nil || !sameEffectInfo(operand.info, info) {
		return nil, security.ErrConfigurationAccess
	}
	if len(admission) != 0 {
		if err := admitEffect(admission); err != nil {
			return nil, err
		}
		if err := f.recheckPath(operand); err != nil {
			return nil, err
		}
	}

	result := make([]Entry, 0)
	meter, err := resource.NewMeter(f.limits.ResourceLimits())
	if err != nil {
		return nil, err
	}
	scanRemaining := f.limits.MaxListEntries
	resultRemaining := maxListResultCost
	var invalidNameEncoding bool
	for {
		// Once the budget is exhausted, read one entry only to distinguish
		// an exact fit from overflow. Never inspect that entry's policy.
		batch, readErr := dir.ReadDir(min(listBatchSize, max(1, scanRemaining)))
		if readErr != nil && readErr != io.EOF {
			return nil, readErr
		}
		if len(batch) > scanRemaining {
			return nil, ErrLimitExceeded
		}
		scanRemaining -= len(batch)
		for _, dirEntry := range batch {
			name := dirEntry.Name()
			if err := meter.Charge(resource.Scan, int64(len(name))); err != nil {
				return nil, err
			}
			// Only a known regular entry can be filtered before resolution.
			// A permitted directory link keeps its structural semantics.
			if dirEntry.Type().IsRegular() && (!f.fileTypes.AllowsName(name) || ambiguousNativeFileName(name)) {
				continue
			}
			entryPath, allowed, err := f.guard.ResolveListEntry(safePath, name)
			if errors.Is(err, os.ErrNotExist) {
				// Apply the protections for a missing target, including the
				// reserved audit namespace, before reporting absence.
				entryPath, err = f.resolveExisting(filepath.Join(path, name))
				allowed = err == nil
			}
			if errors.Is(err, ErrPathExcluded) || errors.Is(err, security.ErrAuditPath) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !allowed {
				continue
			}
			entryOperand, err := f.inspectPath(entryPath.String())
			if err != nil {
				if errors.Is(err, ErrPathExcluded) || errors.Is(err, security.ErrAuditPath) {
					continue
				}
				return nil, err
			}
			if entryOperand.info == nil {
				return nil, ErrFileTypeDenied
			}
			if err := f.checkFileType(entryOperand, false); err != nil {
				if errors.Is(err, ErrFileTypeDenied) {
					continue
				}
				return nil, err
			}
			if err := f.recheckPath(entryOperand); err != nil {
				return nil, err
			}
			// Bound retained raw names and per-entry storage even when the
			// configured entry limit is raised. The adapter also checks wire size.
			cost := len(name) + listEntryCost
			if cost > resultRemaining {
				return nil, ErrLimitExceeded
			}
			resultRemaining -= cost
			// Keep scanning under the existing limits. Report an encoding error
			// only after all policy checks and the final directory recheck.
			if !utf8.ValidString(name) {
				invalidNameEncoding = true
				continue
			}
			// Use the identity-bound metadata already checked above. A deferred
			// DirEntry.Info call could reopen a directory name after an exchange.
			result = append(result, Entry{Name: name, IsDir: entryOperand.info.IsDir(), Size: entryOperand.info.Size()})
		}
		if readErr == io.EOF {
			break
		}
	}

	if err := f.recheckPath(operand); err != nil {
		return nil, err
	}
	if invalidNameEncoding {
		return nil, ErrInvalidNameEncoding
	}
	slices.SortFunc(result, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })
	return result, nil
}
