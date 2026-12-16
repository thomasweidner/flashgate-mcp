package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
)

type serviceState string

const (
	serviceStateAbsent  serviceState = "absent"
	serviceStateStopped serviceState = "stopped"
	serviceStateRunning serviceState = "running"
)

type serviceRequest struct {
	verb   serviceVerb
	config string
}

// Service adapters supply a verified admission decision before acting and
// report attempted effects separately from the observed service state.
type serviceObservation struct {
	admission        exitCategory
	attempted        bool
	effectsUncertain bool
	outcome          exitCategory
	state            serviceState
}

type serviceManager func(context.Context, serviceRequest) serviceObservation

func executeService(ctx context.Context, inv invocation, stdout io.Writer, manage serviceManager) processResult {
	if manage == nil {
		return processResult{category: notImplemented}
	}
	observation := manage(ctx, serviceRequest{verb: inv.service, config: inv.config})
	category := serviceExit(observation)
	if category != success {
		return processResult{category: category}
	}
	state := observation.state
	if !servicePoststateConfirmed(inv.service, state) {
		if observation.attempted {
			return processResult{category: operationIncomplete}
		}
		return processResult{category: failure}
	}
	if inv.json {
		err := json.NewEncoder(stdout).Encode(struct {
			State serviceState `json:"state"`
		}{state})
		if err != nil && observation.attempted {
			return processResult{category: operationIncomplete, err: err, message: "flashgate-mcp service: result output failed"}
		}
		return outputResult(err)
	}
	if inv.service == serviceStatus {
		_, err := fmt.Fprintln(stdout, state)
		return outputResult(err)
	}
	return processResult{}
}

func servicePoststateConfirmed(verb serviceVerb, state serviceState) bool {
	switch verb {
	case serviceInstall, serviceStop:
		return state == serviceStateStopped
	case serviceUninstall:
		return state == serviceStateAbsent
	case serviceStart:
		return state == serviceStateRunning
	case serviceStatus:
		return state == serviceStateStopped || state == serviceStateRunning || state == serviceStateAbsent
	default:
		return false
	}
}

func serviceExit(observation serviceObservation) exitCategory {
	if observation.attempted && (observation.effectsUncertain || observation.admission != success) {
		return operationIncomplete
	}
	switch observation.admission {
	case success:
	case invalidArgument, notImplemented, insufficientPrivilege, notInstalled, notConfigured,
		notRunning, stateConflict, temporarilyUnavailable, incompatible:
		return observation.admission
	default:
		return failure
	}
	switch observation.outcome {
	case success, failure, shutdownIncomplete, operationIncomplete:
		return observation.outcome
	default:
		return failure
	}
}
