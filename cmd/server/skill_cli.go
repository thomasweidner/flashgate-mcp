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

func runSkillCLI(args []string, stdout, stderr io.Writer) (int, error) {
	usageError := fmt.Errorf("%w: invalid skill arguments\nUse skill --help for usage.", errInvalidCLIArguments)
	if len(args) == 1 {
		switch args[0] {
		case "--help":
			if _, err := io.WriteString(stdout, skillHelp); err != nil {
				return 1, err
			}
			return 0, nil
		case "export":
			if err := agentskill.Export(stdout); err != nil {
				return reportSkillError(stderr, err)
			}
			return 0, nil
		}
	}
	if len(args) != 3 && len(args) != 5 {
		return 2, usageError
	}
	action := args[0]
	switch action {
	case "status", "install", "update", "uninstall":
	default:
		return 2, usageError
	}
	var client, project string
	for index := 1; index < len(args); index += 2 {
		option, value := args[index], args[index+1]
		if value == "" {
			return 2, usageError
		}
		switch {
		case option == "--client" && client == "":
			client = value
		case option == "--project" && project == "":
			project = value
		default:
			return 2, usageError
		}
	}
	if client == "" {
		return 2, usageError
	}
	result, err := agentskill.Manage(action, client, project)
	if err != nil {
		return reportSkillError(stderr, err)
	}
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		return reportSkillError(stderr, err)
	}
	return 0, nil
}

func reportSkillError(stderr io.Writer, err error) (int, error) {
	message := "operation failed; inspect the selected installation before retrying"
	switch {
	case errors.Is(err, agentskill.ErrBusy):
		message = agentskill.ErrBusy.Error()
	case errors.Is(err, agentskill.ErrDrift):
		message = agentskill.ErrDrift.Error()
	case errors.Is(err, agentskill.ErrTarget):
		message = agentskill.ErrTarget.Error()
	case errors.Is(err, os.ErrPermission):
		message = "the selected path could not be verified as owned and safe"
	}
	_, writeErr := fmt.Fprintf(stderr, "flashgate-mcp skill: %s\n", message)
	return 1, writeErr
}
