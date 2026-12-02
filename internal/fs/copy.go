package fs

import (
	"context"
	"errors"
	"io"
	"os"
)

// Copy copies a file. Directory copy is intentionally unsupported.
func (f *LocalFileSystem) Copy(source string, target string, overwrite bool, admission ...func() error) error {
	_, err := f.CopyMeasured(source, target, overwrite, admission...)
	return err
}

// CopyMeasured returns independent native read and write observations.
func (f *LocalFileSystem) CopyMeasured(source string, target string, overwrite bool, admission ...func() error) (CopyCounts, error) {
	completion, err := f.CopyIO(context.Background(), source, target, overwrite, admission...)
	return CopyCounts{Read: completion.ReadBytes, Written: completion.WrittenBytes}, err
}

func (f *LocalFileSystem) CopyIO(ctx context.Context, source, target string, overwrite bool, admission ...func() error) (completion IOCompletion, failure error) {
	f = f.withObservedIOFixture(ctx)
	defer completion.finish(true, &failure)
	f.effects.Lock()
	defer f.effects.Unlock()
	if err := ctx.Err(); err != nil {
		return completion, err
	}
	for _, path := range []string{source, target} {
		if err := f.validateFileOperandSpelling(path); err != nil {
			return completion, err
		}
	}

	sourcePath, err := f.resolveExisting(source)
	if err != nil {
		return completion, err
	}

	targetPath, err := f.guard.ResolveForCreate(target)
	if err != nil {
		return completion, err
	}

	sourceOperand, err := f.inspectEffect(sourcePath.String(), false)
	if err != nil {
		return completion, err
	}
	sourceInfo := sourceOperand.info
	if err := f.checkOperandName(source, sourceOperand, false); err != nil {
		return completion, err
	}
	if sourceInfo == nil {
		return completion, ErrNotFound
	}

	if sourceInfo.IsDir() {
		return completion, ErrCopyDirectoryUnsupported
	}

	if sourceInfo.Size() > min(f.limits.MaxFileSize, f.limits.MaxWriteSize, f.limits.MaxScanSize) {
		return completion, ErrLimitExceeded
	}

	targetOperand, err := f.inspectEffect(targetPath.String(), true)
	if err != nil {
		return completion, err
	}
	if err := f.checkOperandName(target, targetOperand, true); err != nil {
		return completion, err
	}
	if info := targetOperand.info; info != nil {
		if !overwrite {
			return completion, ErrFileExists
		}
		if info.IsDir() {
			return completion, ErrPathIsDirectory
		}
		if os.SameFile(info, sourceInfo) {
			return completion, ErrSamePath
		}
	}

	if err := f.recheckEffect(sourceOperand, false); err != nil {
		return completion, err
	}
	sourceFile, err := f.openNativeIO(ctx, sourceOperand, os.O_RDONLY, 0, &completion)
	if err != nil {
		return completion, err
	}
	defer f.finalizeIO(sourceFile, "source", &completion.SourceClose, &failure)
	checkSource := func() error {
		info, err := sourceFile.Stat()
		if err != nil {
			return checkedIOError(err, IOReadFailed)
		}
		if !sameEffectInfo(sourceInfo, info) || sourceInfo.Size() != info.Size() ||
			!sourceInfo.ModTime().Equal(info.ModTime()) || sourceInfo.Mode() != info.Mode() {
			return IOSourceChanged
		}
		return f.recheckEffect(sourceOperand, false)
	}
	completion.ExpectedBytes = new(uint64(sourceInfo.Size()))
	file, err := f.openDestination(ctx, targetOperand, sourceInfo.Mode().Perm(), &completion,
		func() error {
			if err := checkSource(); err != nil {
				return err
			}
			return admitEffect(admission)
		}, checkSource)
	if err != nil {
		return completion, err
	}
	defer f.finalizeIO(file, "destination", &completion.DestinationClose, &failure)

	if _, err := f.checkDestination(file, targetOperand); err != nil {
		completion.uncertain = true
		return completion, err
	}
	err = copyIO(ctx, f.transferWriter("copy_transfer", file), sourceFile, &completion)
	if err == nil {
		err = checkSource()
	}
	if err == nil {
		err = f.verifyWritten(file, targetOperand, &completion)
	}
	return completion, err
}

type CopyCounts struct {
	Read, Written *uint64
}

// Bound each read by the admitted extent. Keep the two counts independent and
// retain reader errors that arrived with bytes, including in the last block.
func copyIO(ctx context.Context, target io.Writer, source io.Reader, completion *IOCompletion) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	remaining := *completion.ExpectedBytes
	if remaining == 0 {
		n, readErr := source.Read(nil)
		if n != 0 {
			return IOReadFailed
		}
		completion.ReadBytes = new(uint64)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return checkedIOError(readErr, IOReadFailed)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return writeIO(target, nil, completion)
	}
	buffer := make([]byte, min(ioBlockSize, remaining))
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		block := buffer[:min(uint64(len(buffer)), remaining)]
		n, readErr := source.Read(block)
		if n < 0 || n > len(block) {
			return IOReadFailed
		}
		if completion.ReadBytes == nil {
			completion.ReadBytes = new(uint64)
		}
		*completion.ReadBytes += uint64(n)
		remaining -= uint64(n)
		readFailure := transferReadFailure(n, readErr, remaining)
		if n > 0 {
			if err := ctx.Err(); err != nil {
				return errors.Join(err, readFailure)
			}
			if err := writeIO(target, block[:n], completion); err != nil {
				return errors.Join(err, readFailure)
			}
		}
		if readFailure != nil {
			return readFailure
		}
	}
	return nil
}

func transferReadFailure(n int, failure error, remaining uint64) error {
	switch {
	case errors.Is(failure, io.EOF) && remaining == 0:
		return nil
	case errors.Is(failure, io.EOF), errors.Is(failure, io.ErrUnexpectedEOF):
		return IOIncomplete
	case failure != nil:
		return checkedIOError(failure, IOReadFailed)
	case n == 0:
		return IOReadFailed
	default:
		return nil
	}
}
