package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/thomasweidner/flashgate-mcp/internal/config"
)

// exitCategory is the FlashGate process projection, separate from service
// state, diagnostic reports, and observed external termination.
type exitCategory uint8

const (
	success                exitCategory = 0
	failure                exitCategory = 1
	invalidArgument        exitCategory = 2
	notImplemented         exitCategory = 3
	insufficientPrivilege  exitCategory = 4
	notInstalled           exitCategory = 5
	notConfigured          exitCategory = 6
	notRunning             exitCategory = 7
	stateConflict          exitCategory = 193
	shutdownIncomplete     exitCategory = 194
	operationIncomplete    exitCategory = 195
	temporarilyUnavailable exitCategory = 196
	incompatible           exitCategory = 197
)

type processResult struct {
	category exitCategory
	err      error
	message  string
}

func outputResult(err error) processResult {
	if err != nil {
		return processResult{category: failure, err: err, message: "flashgate-mcp: output failed"}
	}
	return processResult{}
}

func (r processResult) writeDiagnostic(stderr io.Writer) {
	switch {
	case r.message != "":
		_, _ = fmt.Fprintln(stderr, r.message)
	case r.category == invalidArgument && errors.Is(r.err, errInvalidCLIArguments):
		_, _ = fmt.Fprintf(stderr, "flashgate-mcp: %v\n", r.err)
	case r.category == notImplemented:
		_, _ = fmt.Fprintln(stderr, "flashgate-mcp: requested operation is unavailable in this build")
	}
}

func configurationExit(category config.ErrorCategory) exitCategory {
	switch category {
	case config.CategoryMissingConfig, config.CategoryInvalidConfig, config.CategoryUntrustedConfig,
		config.CategoryMissingRoot, config.CategoryInvalidRoot, config.CategoryRootNotFound,
		config.CategoryRootNotDirectory, config.CategoryRootNotAllowed, config.CategoryInvalidProfile,
		config.CategoryInvalidDevelopmentOption, config.CategoryUnsupportedRuntime:
		return notConfigured
	default:
		return failure
	}
}

func serverResult(err error) processResult {
	var shutdown *hostShutdownError
	if errors.As(err, &shutdown) {
		return processResult{category: shutdownIncomplete, err: err, message: "flashgate-mcp: host shutdown incomplete"}
	}
	if err == nil {
		return processResult{}
	}
	category, ok := config.CategoryOf(err)
	if !ok {
		if errors.Is(err, context.Canceled) {
			return processResult{}
		}
		category = config.CategoryStartupFailed
	}
	return processResult{
		category: configurationExit(category), err: err,
		message: fmt.Sprintf("flashgate-mcp: startup failed (%s)", category),
	}
}
