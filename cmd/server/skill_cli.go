package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/thomasweidner/flashgate-mcp/internal/agentskill"
)

const skillHelp = `Usage:
  flashgate-mcp skill status --client <client> [--project <absolute-path>]
  flashgate-mcp skill install --client <client> [--project <absolute-path>]
  flashgate-mcp skill update --client <client> [--project <absolute-path>]
  flashgate-mcp skill uninstall --client <client> [--project <absolute-path>]
  flashgate-mcp skill export
  flashgate-mcp skill --help

Clients: codex, claude-code, vscode, cursor, cline

Management selects the executing account's user scope unless an existing
absolute project directory is specified. Select one scope and client explicitly.
Export writes the portable skill ZIP to standard output.
`

func executeSkill(options skillOptions, stdout io.Writer) processResult {
	output := &skillOutput{writer: stdout}
	if options.verb == skillExport {
		return skillOutputResult(agentskill.Export(output), output.written)
	}
	result, err := agentskill.Manage(string(options.verb), options.client, options.project)
	if err != nil {
		return skillResult(err)
	}
	return skillOutputResult(json.NewEncoder(output).Encode(result), result.Changed || output.written)
}

type skillOutput struct {
	writer  io.Writer
	written bool
}

func (w *skillOutput) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	w.written = w.written || n > 0
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return n, err
}

func skillOutputResult(err error, effects bool) processResult {
	if err == nil {
		return processResult{}
	}
	if effects {
		return skillResult(errors.Join(agentskill.ErrIncomplete, err))
	}
	return processResult{category: failure, err: err, message: "flashgate-mcp skill: output failed"}
}

func skillResult(err error) processResult {
	category := failure
	message := "operation failed; inspect the selected installation before retrying"
	switch {
	case errors.Is(err, agentskill.ErrIncomplete):
		category, message = operationIncomplete, agentskill.ErrIncomplete.Error()
	case errors.Is(err, agentskill.ErrBusy):
		category, message = temporarilyUnavailable, agentskill.ErrBusy.Error()
	case errors.Is(err, agentskill.ErrDrift):
		category, message = stateConflict, agentskill.ErrDrift.Error()
	case errors.Is(err, agentskill.ErrNotInstalled):
		category, message = notInstalled, agentskill.ErrNotInstalled.Error()
	case errors.Is(err, os.ErrPermission):
		category, message = insufficientPrivilege, "the selected path could not be verified as owned and safe"
	case errors.Is(err, agentskill.ErrTarget), errors.Is(err, os.ErrNotExist):
		category, message = invalidArgument, agentskill.ErrTarget.Error()
	}
	return processResult{category: category, err: err, message: fmt.Sprintf("flashgate-mcp skill: %s", message)}
}
