package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/audit"
)

type shutdownReason string
type shutdownDetail string
type shutdownPhase string

const (
	transportEOF    shutdownReason = "TRANSPORT_EOF"
	transportBroken shutdownReason = "TRANSPORT_BROKEN"
	contextStopped  shutdownReason = "CONTEXT_CANCELLED"
	internalFatal   shutdownReason = "INTERNAL_FATAL"

	pipeClosed     shutdownDetail = "PIPE_CLOSED"
	incompleteRead shutdownDetail = "INCOMPLETE_READ"

	intakeStopped   shutdownPhase = "INTAKE_STOPPED"
	domainCleanup   shutdownPhase = "DOMAIN_CLEANUP"
	domainCompleted shutdownPhase = "DOMAIN_CLEANUP_COMPLETED"
)

// directShutdown records the local boundary between the existing STDIO loop
// and its audit cleanup. Later lifecycle owners coordinate additional scopes
// and external observations.
type directShutdown struct {
	budget       time.Duration
	reason       shutdownReason
	detail       shutdownDetail
	phase        shutdownPhase
	completed    shutdownPhase
	deadline     time.Time
	expired      bool
	result       error
	observeAudit func() audit.ShutdownStatus
}

type hostShutdownError struct {
	reason        shutdownReason
	detail        shutdownDetail
	phase         shutdownPhase
	completed     shutdownPhase
	deadline      time.Time
	expired       bool
	auditDeadline *auditDeadlineError
	auditStatus   *audit.ShutdownStatus
}

func (e *hostShutdownError) Error() string {
	message := fmt.Sprintf("host shutdown incomplete (reason=%s phase=%s host_deadline_expired=%t",
		e.reason, e.phase, e.expired)
	if e.auditDeadline != nil {
		origin := "audit"
		if e.auditDeadline.host {
			origin = "host"
		}
		message += " audit_wait_deadline=" + origin
	}
	if status := e.auditStatus; status != nil {
		message += fmt.Sprintf(" audit_phase=%s audit_initial_maintenance=%s audit_maintenance=%s audit_close=%s",
			status.Phase, status.InitialMaintenance, status.Maintenance, status.Close)
	}
	return message + ")"
}

func (s *directShutdown) finish(cause error, cleanup func(context.Context) error) error {
	if s.reason != "" {
		return s.result
	}
	switch {
	case cause == nil:
		s.reason = transportEOF
	case errors.Is(cause, io.ErrClosedPipe):
		s.reason, s.detail = transportBroken, pipeClosed
	case errors.Is(cause, io.ErrUnexpectedEOF):
		s.reason, s.detail = transportBroken, incompleteRead
	case errors.Is(cause, context.Canceled):
		s.reason = contextStopped
	default:
		s.reason = internalFatal
	}
	s.result = cause
	s.completed, s.phase = intakeStopped, domainCleanup
	s.deadline = time.Now().Add(s.budget)
	ctx, cancel := context.WithDeadline(context.Background(), s.deadline)
	defer cancel()

	err := cleanup(ctx)
	s.expired = !time.Now().Before(s.deadline)
	if err != nil || s.expired {
		failure := &hostShutdownError{
			reason: s.reason, detail: s.detail, phase: s.phase, completed: s.completed,
			deadline: s.deadline, expired: s.expired,
		}
		failure.auditDeadline, _ = err.(*auditDeadlineError)
		if s.observeAudit != nil {
			status := s.observeAudit()
			failure.auditStatus = &status
		}
		s.result = failure
		return s.result
	}
	s.phase, s.completed = domainCompleted, domainCompleted
	return s.result
}
