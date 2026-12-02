package fs

import (
	"context"
	"errors"
	"io"
	"os"
)

type IOEffect string

const ioBlockSize = 32 * 1024

const (
	IOComplete  IOEffect = "COMPLETE"
	IONoEffect  IOEffect = "NO_EFFECT"
	IOPartial   IOEffect = "PARTIAL"
	IOUncertain IOEffect = "UNCERTAIN"
)

// An empty observation means that the operation was not observed at this boundary.
type IOObservation string

const (
	IOApplied       IOObservation = "applied"
	IONotApplied    IOObservation = "not_applied"
	IOIndeterminate IOObservation = "indeterminate"
)

type IOCause string

func (c IOCause) Error() string { return string(c) }

const (
	IOIncomplete     IOCause = "incomplete_transfer"
	IOSourceChanged  IOCause = "source_changed"
	IOReadFailed     IOCause = "read_failed"
	IOWriteFailed    IOCause = "write_failed"
	IOOpenFailed     IOCause = "open_failed"
	IOTruncateFailed IOCause = "truncate_failed"
	IOFinalizeFailed IOCause = "finalization_failed"
	IOCancelled      IOCause = "cancelled"
	IOTimedOut       IOCause = "timed_out"
	IORejected       IOCause = "rejected"
)

// IOCompletion describes the filesystem operation independently of publication
// of the result. A nil byte count means no observation exists for that count.
type IOCompletion struct {
	ExpectedBytes, ReadBytes, WrittenBytes *uint64
	Created, Truncated                     IOObservation
	SourceClose, DestinationClose          IOObservation
	Effect                                 IOEffect
	Cause                                  IOCause
	uncertain                              bool
}

// IOFailure is the redacted projection available to an authorized caller.
// Transfer counters and native step observations stay in the domain and audit.
type IOFailure struct {
	Effect            IOEffect
	ResultUnavailable bool
	cause             error
}

func NewIOFailure(effect IOEffect, resultUnavailable bool, cause error) error {
	return &IOFailure{Effect: effect, ResultUnavailable: resultUnavailable, cause: cause}
}

func (e *IOFailure) Error() string { return "filesystem operation failed" }
func (e *IOFailure) Unwrap() error { return e.cause }

func (c *IOCompletion) finish(copying bool, err *error) {
	mutated := c.Created == IOApplied || c.Truncated == IOApplied ||
		c.WrittenBytes != nil && *c.WrittenBytes > 0
	fullWrite := c.ExpectedBytes != nil && c.WrittenBytes != nil && *c.ExpectedBytes == *c.WrittenBytes
	fullRead := !copying || (c.ExpectedBytes != nil && c.ReadBytes != nil && *c.ExpectedBytes == *c.ReadBytes)
	if *err == nil && fullRead && fullWrite && mutated && c.DestinationClose == IOApplied &&
		(!copying || c.SourceClose == IOApplied) && !c.uncertain {
		c.Effect = IOComplete
		return
	}
	if *err == nil {
		*err = IOIncomplete
		c.uncertain = true
	}
	switch {
	case c.uncertain || c.Created == IOIndeterminate || c.Truncated == IOIndeterminate:
		c.Effect = IOUncertain
	case !mutated:
		c.Effect = IONoEffect
	case fullWrite || c.SourceClose == IOIndeterminate || c.DestinationClose != IOApplied:
		c.Effect = IOUncertain
	default:
		c.Effect = IOPartial
	}
	switch {
	case errors.Is(*err, context.Canceled):
		c.Cause = IOCancelled
	case errors.Is(*err, context.DeadlineExceeded):
		c.Cause = IOTimedOut
	case errors.As(*err, &c.Cause):
	default:
		c.Cause = IORejected
	}
}

// Preserve the primary error and record the close result even if the transfer,
// policy recheck, or request already failed.
func observeClose(closeErr error, observation *IOObservation, err *error) {
	if closeErr != nil {
		*observation = IOIndeterminate
		if *err == nil {
			*err = IOFinalizeFailed
		}
		return
	}
	*observation = IOApplied
}

func (f *LocalFileSystem) finalizeIO(file *os.File, role string, observation *IOObservation, err *error) {
	closeErr := file.Close()
	if closeErr == nil && f.afterClose != nil {
		closeErr = f.afterClose(role)
	}
	observeClose(closeErr, observation, err)
}

func (f *LocalFileSystem) transferWriter(stage string, target io.Writer) io.Writer {
	if f.beforeTransfer != nil {
		return f.beforeTransfer(stage, target)
	}
	return target
}

func checkedIOError(err error, cause IOCause) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, os.ErrPermission):
		return os.ErrPermission
	case errors.Is(err, os.ErrNotExist):
		return ErrNotFound
	default:
		return cause
	}
}

// Record the exclusive create separately from any validation of its handle.
func observeCreate(completion *IOCompletion, flags int, err error) {
	if completion == nil || flags&os.O_CREATE == 0 {
		return
	}
	switch {
	case err == nil:
		completion.Created = IOApplied
	case errors.Is(err, os.ErrExist):
		completion.Created = IONotApplied
	default:
		completion.Created = IOIndeterminate
	}
}

func writeIO(target io.Writer, data []byte, completion *IOCompletion) error {
	n, err := target.Write(data)
	if n < 0 || n > len(data) {
		completion.uncertain = true
		return IOWriteFailed
	}
	if completion.WrittenBytes == nil {
		completion.WrittenBytes = new(uint64)
	}
	*completion.WrittenBytes += uint64(n)
	if err != nil {
		return checkedIOError(err, IOWriteFailed)
	}
	if n != len(data) {
		return IOIncomplete
	}
	return nil
}

func writeContentIO(ctx context.Context, target io.Writer, content []byte, completion *IOCompletion) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(len(content), ioBlockSize)
		if err := writeIO(target, content[:n], completion); err != nil {
			return err
		}
		content = content[n:]
		if len(content) == 0 {
			return nil
		}
	}
}
