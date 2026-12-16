package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/agentskill"
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/fsapp"
	"github.com/thomasweidner/flashgate-mcp/internal/version"
)

var errInvalidCLIArguments = errors.New("invalid CLI arguments")

type command uint8

const (
	hostCommand command = iota
	helpCommand
	versionCommand
	checkCommand
	skillCommand
	serviceCommand
)

type runtimeMode string

const (
	modeStdio   runtimeMode = "stdio"
	modeProxy   runtimeMode = "proxy"
	modeAuto    runtimeMode = "auto"
	modeService runtimeMode = "service"
)

type serviceVerb string

const (
	serviceInstall   serviceVerb = "install"
	serviceUninstall serviceVerb = "uninstall"
	serviceStart     serviceVerb = "start"
	serviceStop      serviceVerb = "stop"
	serviceStatus    serviceVerb = "status"
)

type skillVerb string

const (
	skillStatus    skillVerb = "status"
	skillInstall   skillVerb = "install"
	skillUpdate    skillVerb = "update"
	skillUninstall skillVerb = "uninstall"
	skillExport    skillVerb = "export"
)

type invocation struct {
	command command
	scope   command
	mode    runtimeMode
	config  string
	json    bool
	verbose bool
	check   checkOptions
	skill   skillOptions
	service serviceVerb
}

type skillOptions struct {
	verb            skillVerb
	client, project string
}

type serverRunner func(context.Context, string) error

// parseInvocation admits syntax and operands without reading configuration,
// resolving a user scope, or invoking a host or native manager.
func parseInvocation(args []string) (invocation, error) {
	inv := invocation{mode: modeStdio}
	if len(args) == 0 {
		return inv, nil
	}
	switch args[0] {
	case "--help", "-h":
		if len(args) == 1 {
			inv.command = helpCommand
			return inv, nil
		}
	case "--version":
		if len(args) == 1 || len(args) == 2 && args[1] == "--verbose" {
			inv.command, inv.verbose = versionCommand, len(args) == 2
			return inv, nil
		}
	case "check", "skill", "service":
		switch args[0] {
		case "check":
			inv.command = checkCommand
		case "skill":
			inv.command = skillCommand
		case "service":
			inv.command = serviceCommand
		}
		if len(args) == 2 && args[1] == "--help" {
			inv.command, inv.scope = helpCommand, inv.command
			return inv, nil
		}
		if inv.admitCommand(args[1:]) {
			return inv, nil
		}
	default:
		if inv.admitOptions(args) {
			return inv, nil
		}
	}
	return invocation{}, usageError(inv.command)
}

func usageError(scope command) error {
	var help string
	switch scope {
	case checkCommand:
		help = "check "
	case skillCommand:
		help = "skill "
	case serviceCommand:
		help = "service "
	}
	return fmt.Errorf("%w\nUse %s--help for usage.", errInvalidCLIArguments, help)
}

func (inv *invocation) admitCommand(args []string) bool {
	switch inv.command {
	case checkCommand:
		return inv.admitOptions(args) && (inv.check.active || inv.check.Root == "" && !inv.check.AllRoots)
	case skillCommand:
		if len(args) == 0 {
			return false
		}
		inv.skill.verb = skillVerb(args[0])
		switch inv.skill.verb {
		case skillExport:
			return len(args) == 1
		case skillStatus, skillInstall, skillUpdate, skillUninstall:
			return inv.admitOptions(args[1:]) && inv.skill.client != ""
		}
	case serviceCommand:
		if len(args) == 0 {
			return false
		}
		inv.service = serviceVerb(args[0])
		switch inv.service {
		case serviceInstall, serviceUninstall, serviceStart, serviceStop, serviceStatus:
			return inv.admitOptions(args[1:])
		}
	}
	return false
}

func (inv *invocation) admitOptions(args []string) bool {
	seen := make(map[string]bool)
	for len(args) > 0 {
		name := args[0]
		args = args[1:]
		if seen[name] {
			return false
		}
		seen[name] = true
		switch name {
		case "--json":
			if inv.command != checkCommand && inv.command != serviceCommand {
				return false
			}
			inv.json = true
		case "--all_roots":
			if inv.command != checkCommand {
				return false
			}
			inv.check.AllRoots = true
		default:
			if len(args) == 0 || !inv.admitValue(name, args[0]) {
				return false
			}
			args = args[1:]
		}
	}
	return true
}

func (inv *invocation) admitValue(name, value string) bool {
	switch name {
	case "--config":
		if (inv.command == hostCommand || inv.command == checkCommand ||
			inv.command == serviceCommand && inv.service == serviceInstall) &&
			filepath.IsAbs(value) && !strings.ContainsAny(value, "\x00\r\n") {
			inv.config = value
			return true
		}
	case "--mode":
		if inv.command != hostCommand {
			return false
		}
		switch mode := runtimeMode(value); mode {
		case modeStdio, modeProxy, modeAuto, modeService:
			inv.mode = mode
			return true
		}
	case "--active":
		if inv.command == checkCommand && value == string(fsapp.FilesDiagnostic) {
			inv.check.active = true
			return true
		}
	case "--root":
		if root := config.RootID(value); inv.command == checkCommand && root.Valid() {
			inv.check.Root = root
			return true
		}
	case "--client":
		if inv.command == skillCommand && agentskill.ValidClient(value) {
			inv.skill.client = value
			return true
		}
	case "--project":
		if inv.command == skillCommand && agentskill.ValidProjectPath(value) {
			inv.skill.project = value
			return true
		}
	}
	return false
}

func executeInvocation(ctx context.Context, args []string, stdout, stderr io.Writer, runServer serverRunner) processResult {
	inv, err := parseInvocation(args)
	if err != nil {
		return processResult{category: invalidArgument, err: err}
	}
	return inv.dispatch(ctx, stdout, stderr, runServer)
}

func (inv invocation) dispatch(ctx context.Context, stdout, stderr io.Writer, runServer serverRunner) processResult {
	switch inv.command {
	case helpCommand:
		_, err := io.WriteString(stdout, inv.help())
		return outputResult(err)
	case versionCommand:
		info := version.Get()
		if inv.verbose {
			_, err := fmt.Fprintln(stdout, info.VerboseString())
			return outputResult(err)
		}
		_, err := fmt.Fprintln(stdout, info.String())
		return outputResult(err)
	case hostCommand:
		if inv.mode != modeStdio {
			return processResult{category: notImplemented}
		}
		return serverResult(runServer(ctx, inv.config))
	case checkCommand:
		return executeCheck(ctx, inv, stdout, stderr)
	case skillCommand:
		return executeSkill(inv.skill, stdout)
	case serviceCommand:
		// Native management activation and readback belong to BL-230/231.
		return executeService(ctx, inv, stdout, nil)
	default:
		return processResult{category: failure}
	}
}

func (inv invocation) help() string {
	switch inv.scope {
	case checkCommand:
		return checkHelp
	case skillCommand:
		return skillHelp
	case serviceCommand:
		return serviceHelp
	default:
		return helpText()
	}
}

const serviceHelp = `Usage:
  flashgate-mcp service install [--config <absolute-path>] [--json]
  flashgate-mcp service uninstall [--json]
  flashgate-mcp service start [--json]
  flashgate-mcp service stop [--json]
  flashgate-mcp service status [--json]
  flashgate-mcp service --help

Commands address the system-managed FlashGate service. Install registers it
without starting it. Status queries service state without changing it.
Service management is recognized but unavailable in this build.
`

func helpText() string {
	return `flashgate-mcp

Usage:
  flashgate-mcp
  flashgate-mcp --config <absolute-path>
  flashgate-mcp --mode stdio [--config <absolute-path>]
  flashgate-mcp --version
  flashgate-mcp --version --verbose
  flashgate-mcp --help
  flashgate-mcp check --help
  flashgate-mcp skill --help
  flashgate-mcp service --help

Configuration:
  The executing user's .flashgate/flashgate_config.toml is the default.
  --config replaces that default with one trusted absolute TOML file.
  The file must declare a filesystem root before the server can start.
  Modes proxy, auto and service are recognized but unavailable in this build.
`
}
