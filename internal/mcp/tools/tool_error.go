package tools

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

// toolExecutionError belongs to the MCP adapter, never the filesystem core.
type toolExecutionError struct {
	category filesystemErrorCategory
	message  string
	effect   fs.IOEffect
}

func (e *toolExecutionError) Error() string { return e.message }
func invalidArgumentsError() *toolExecutionError {
	return &toolExecutionError{category: "invalid_arguments", message: "invalid arguments"}
}

type filesystemErrorCategory string

const (
	categoryNotFound             filesystemErrorCategory = "not_found"
	categoryAlreadyExists        filesystemErrorCategory = "already_exists"
	categoryAccessDenied         filesystemErrorCategory = "access_denied"
	categoryInvalidPath          filesystemErrorCategory = "invalid_path"
	categoryInvalidTextEncoding  filesystemErrorCategory = "invalid_text_encoding"
	categoryUnsupportedPathType  filesystemErrorCategory = "unsupported_path_type"
	categoryUnsupportedOperation filesystemErrorCategory = "unsupported_operation"
	categoryLimitExceeded        filesystemErrorCategory = "limit_exceeded"
	categoryUnknown              filesystemErrorCategory = ""
)

func classifyFilesystemError(err error) filesystemErrorCategory {
	switch {
	case errors.Is(err, security.ErrAbsolutePath),
		errors.Is(err, security.ErrPathTraversal),
		errors.Is(err, security.ErrOutsideRoot),
		errors.Is(err, security.ErrHiddenPathDenied),
		errors.Is(err, security.ErrUNCPathDenied),
		errors.Is(err, security.ErrSymlinkDenied),
		errors.Is(err, security.ErrReparsePointDenied),
		errors.Is(err, fs.ErrSamePath),
		errors.Is(err, fs.ErrMoveIntoSelf),
		errors.Is(err, fs.ErrMovePathChanged):
		return categoryInvalidPath
	case errors.Is(err, fs.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return categoryNotFound
	case errors.Is(err, fs.ErrFileExists), errors.Is(err, os.ErrExist):
		return categoryAlreadyExists
	case errors.Is(err, os.ErrPermission), errors.Is(err, security.ErrConfigurationAccess), errors.Is(err, fs.ErrRootAccessDenied):
		return categoryAccessDenied
	case errors.Is(err, audit.ErrUnavailable):
		return categoryAccessDenied
	case errors.Is(err, fs.ErrPathIsDirectory),
		errors.Is(err, fs.ErrPathIsNotDirectory),
		errors.Is(err, fs.ErrCopyDirectoryUnsupported),
		errors.Is(err, fs.ErrMoveTypeMismatch),
		errors.Is(err, fs.ErrDirectoryNotEmpty):
		return categoryUnsupportedPathType
	case errors.Is(err, fs.ErrCrossVolumeMoveUnsupported), errors.Is(err, fs.ErrCrossRootOperation):
		return categoryUnsupportedOperation
	case errors.Is(err, fs.ErrFileTooLarge), errors.Is(err, fs.ErrLimitExceeded):
		return categoryLimitExceeded
	case errors.Is(err, fs.ErrInvalidNameEncoding):
		return categoryInvalidTextEncoding
	default:
		return categoryUnknown
	}
}

func mapFilesystemError(err error) error {
	if errors.Is(err, fs.ErrUnknownRoot) || errors.Is(err, security.ErrEmptyPath) {
		return invalidArgumentsError()
	}
	category := classifyFilesystemError(err)
	var observed *fs.IOFailure
	if errors.As(err, &observed) && observed != nil {
		switch observed.Effect {
		case fs.IOComplete, fs.IONoEffect, fs.IOPartial, fs.IOUncertain:
		default:
			return err
		}
		if observed.ResultUnavailable && observed.Effect == fs.IOComplete {
			return &toolExecutionError{category: "result_unavailable", message: "filesystem result unavailable", effect: fs.IOComplete}
		}
		// Pre-effect policy, argument and admission errors retain their existing
		// wire fields and size. An I/O-specific error can include a no-effect result.
		if category != categoryUnknown && observed.Effect == fs.IONoEffect {
			return filesystemToolError(category, "")
		}
		if category == categoryUnknown {
			category = classifyIOFailure(observed)
		}
		if category != categoryUnknown {
			return filesystemToolError(category, observed.Effect)
		}
	}
	if category == categoryUnknown {
		category = cancellationCategory(err)
	}
	if category == categoryUnknown {
		return err
	}
	return filesystemToolError(category, "")
}

func filesystemToolError(category filesystemErrorCategory, effect fs.IOEffect) *toolExecutionError {
	return &toolExecutionError{category: category, message: "filesystem error: " + strings.ReplaceAll(string(category), "_", " "), effect: effect}
}

func cancellationCategory(err error) filesystemErrorCategory {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed_out"
	default:
		return categoryUnknown
	}
}

func classifyIOFailure(err *fs.IOFailure) filesystemErrorCategory {
	if category := cancellationCategory(err); category != categoryUnknown {
		return category
	}
	var cause fs.IOCause
	if errors.As(err, &cause) {
		switch cause {
		case fs.IOIncomplete, fs.IOSourceChanged, fs.IOReadFailed, fs.IOWriteFailed, fs.IOOpenFailed, fs.IOTruncateFailed, fs.IOFinalizeFailed:
			return filesystemErrorCategory(cause)
		}
	}
	if err.Effect == fs.IOUncertain {
		return "effect_uncertain"
	}
	return categoryUnknown
}

func mapRetainedStateError(err error) error {
	switch {
	case errors.Is(err, execution.ErrInvalidStateReference):
		return invalidArgumentsError()
	case errors.Is(err, execution.ErrStateAccessDenied):
		return &toolExecutionError{category: categoryAccessDenied, message: "access denied"}
	case errors.Is(err, execution.ErrStateNotFound):
		return &toolExecutionError{category: categoryNotFound, message: "not found"}
	}
	var action *execution.RetainedActionError
	if !errors.As(err, &action) || action == nil {
		return err
	}
	category := filesystemErrorCategory("operation_failed")
	switch {
	case action.Outcome() == execution.RetainedActionCompleted:
		category = "result_unavailable"
	case action.Outcome() == execution.RetainedEffectUncertain:
		category = "effect_uncertain"
	default:
		if cause := cancellationCategory(action); cause != categoryUnknown {
			category = cause
		}
	}
	return &toolExecutionError{category: category, message: action.Error()}
}
