package fsapp

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/fs"
	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

const checkData = "FlashGate filesystem self-check\n"
const checkResultBytes = 1024

// FileCheck contains observations safe to project outside the files service.
// Neither the chosen root ID nor the generated object name crosses this boundary.
type FileCheck struct {
	Admission      string      `json:"admission"`
	Effect         fs.IOEffect `json:"write_effect"`
	WrittenBytes   *uint64     `json:"written_bytes,omitempty"`
	ReadBytes      *uint64     `json:"read_bytes,omitempty"`
	WriteFinalized bool        `json:"write_finalized"`
	Verified       bool        `json:"verified"`
	Cleanup        string      `json:"cleanup"`
	Poststate      string      `json:"poststate"`
	Code           string      `json:"code"`
}

func (c FileCheck) Passed() bool {
	return c.Code == "ok" && c.Admission == "allowed" && c.Effect == fs.IOComplete && c.WriteFinalized &&
		c.WrittenBytes != nil && c.ReadBytes != nil && *c.WrittenBytes > 0 && *c.WrittenBytes == *c.ReadBytes &&
		c.Verified && c.Cleanup == "removed" && c.Poststate == "absent"
}

func (s *Service) FilesCheckSupported() bool {
	return s != nil && len(s.OperationKeys(WriteOperation)) > 0 && len(s.OperationKeys(ReadOperation)) > 0 &&
		len(s.OperationKeys(StatOperation)) > 0 && len(s.OperationKeys(DeleteOperation)) > 0
}

// CheckFiles checks one already selected root. The bool reports loss of a
// run-wide condition, so the caller can stop before attempting another root.
func (s *Service) CheckFiles(ctx context.Context, root config.RootID) (FileCheck, bool) {
	check := FileCheck{Admission: "not_checked", Effect: fs.IONoEffect, Cleanup: "not_needed", Poststate: "not_checked"}
	path, release, err := s.prepareFilesCheck(ctx, root)
	if err != nil {
		check.Code = fileCheckCode(err)
		check.Admission = check.Code
		return check, checkMustStop(err)
	}
	defer release()
	check.Admission = "allowed"
	target := fileOperand(path)
	content := []byte(checkData)
	created, writeErr := s.checkDispatch(ctx, command{name: writeFile, path: target, content: content, checkFile: true})
	if created.io.Effect != "" {
		check.Effect = created.io.Effect
	}
	check.WrittenBytes = created.io.WrittenBytes
	check.WriteFinalized = created.io.DestinationClose == fs.IOApplied
	check.Code = fileCheckCode(writeErr)
	if writeErr == nil {
		read, readErr := s.checkDispatch(ctx, command{
			name: readFile, path: target, maxBytes: int64(len(content)), checkFile: true, owned: created.owned,
		})
		check.ReadBytes = read.readBytes
		check.Verified = readErr == nil && read.readBytes != nil && *read.readBytes == uint64(len(content)) &&
			created.io.WrittenBytes != nil && *created.io.WrittenBytes == uint64(len(content)) &&
			check.WriteFinalized && bytes.Equal(read.content, content)
		check.Code = fileCheckCode(readErr)
		if readErr == nil && !check.Verified {
			check.Code = "verification_failed"
		}
		writeErr = readErr
	}
	if created.owned == nil {
		if check.Effect != fs.IONoEffect {
			check.Cleanup, check.Poststate = "unverified", "unknown"
		}
		return check, checkMustStop(writeErr)
	}

	// A cancelled transfer still owns its verified object. Give cleanup its
	// own short deadline, through the same authorizer and required audit.
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	_, removeErr := s.checkDispatch(cleanupCtx, command{name: deletePath, path: target, checkFile: true, owned: created.owned})
	post, postErr := s.checkDispatch(cleanupCtx, command{name: pathInfo, path: target})
	check.Cleanup, check.Poststate = "unverified", "unknown"
	if removeErr == nil {
		check.Cleanup = "removed"
	}
	if postErr == nil {
		check.Poststate = "present"
		if post.missing {
			check.Poststate = "absent"
		}
	}
	if check.Code == "ok" && (removeErr != nil || postErr != nil || !post.missing) {
		check.Code = "cleanup_failed"
	}
	return check, check.Poststate != "absent" || checkMustStop(writeErr) ||
		checkMustStop(removeErr) || checkMustStop(postErr)
}

func (s *Service) prepareFilesCheck(ctx context.Context, root config.RootID) (fs.Operand, func(), error) {
	if !s.FilesCheckSupported() {
		return fs.Operand{}, nil, execution.ErrUnsupported
	}
	path := s.checkFileOperand(root)
	if err := s.checkFileAdmission(ctx, path, true); err != nil {
		return fs.Operand{}, nil, err
	}
	if err := s.roots.CheckCreateFile(path, int64(len(checkData))); err != nil {
		return fs.Operand{}, nil, err
	}
	release, err := s.roots.ReserveTemp(root, int64(len(checkData)))
	return path, release, err
}

func (s *Service) checkFileOperand(root config.RootID) fs.Operand {
	policy := s.roots.FileTypesForRoot(root)
	base := fmt.Sprintf("FlashGate_Test_%s_%s", rand.Text(), time.Now().UTC().Format("20060102"))
	if policy.AllowsName(base + ".txt") {
		base += ".txt"
	}
	return fs.Operand{RootID: root, Path: base}
}

func (s *Service) checkFileAdmission(ctx context.Context, path fs.Operand, actual bool) error {
	request, err := s.session.DiagnosticRequest(checkResultBytes)
	if err != nil {
		return err
	}
	admit := s.dispatcher.CheckDiagnosticAdmission
	if actual {
		admit = s.dispatcher.AdmitDiagnostic
	}
	target := fileOperand(path)
	for _, action := range [...]execution.OperationID{writeFile, readFile, deletePath, pathInfo} {
		if err := admit(ctx, request, command{name: action, path: target}); err != nil {
			return err
		}
	}
	if !s.roots.FileTypesForRoot(path.RootID).AllowsName(path.Path) {
		return fs.ErrFileTypeDenied
	}
	return nil
}

func (s *Service) checkDispatch(ctx context.Context, action command) (result, error) {
	request, err := s.session.DiagnosticRequest(checkResultBytes)
	if err != nil {
		return result{}, err
	}
	value, err := s.dispatcher.Dispatch(ctx, request, action, nil)
	var failure *execution.CompletionFailure[result]
	if !errors.As(err, &failure) {
		return value, err
	}
	observation, bound := failure.Observation()
	if !bound {
		return result{io: fs.IOCompletion{Effect: fs.IOUncertain}}, failure.Unwrap()
	}
	return observation, failure.Unwrap()
}

func checkMustStop(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, execution.ErrMismatch) || errors.Is(err, audit.ErrUnavailable) ||
		errors.Is(err, security.ErrConfigurationAccess)
}

func fileCheckCode(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, execution.ErrDenied), errors.Is(err, fs.ErrRootAccessDenied), errors.Is(err, os.ErrPermission):
		return "denied"
	case errors.Is(err, fs.ErrUnknownRoot):
		return "unknown_root"
	case errors.Is(err, execution.ErrUnsupported), errors.Is(err, fs.ErrFileTypeDenied):
		return "unsupported"
	case errors.Is(err, fs.ErrFileExists):
		return "collision"
	case errors.Is(err, fs.ErrLimitExceeded):
		return "resource_limit"
	case errors.Is(err, security.ErrConfigurationAccess):
		return "unsafe_object"
	case errors.Is(err, audit.ErrUnavailable):
		return "audit_unavailable"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "cancelled"
	default:
		return "operation_failed"
	}
}
