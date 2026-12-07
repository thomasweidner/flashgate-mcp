// Package gotest reads selections and execution events from the active Go tool.
package gotest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

type Package struct {
	ImportPath, Dir           string
	TestGoFiles, XTestGoFiles []string
}

// List returns the test sources selected by Go for the current host and build flags.
func List(ctx context.Context, root, pattern string) (Package, error) {
	command := exec.CommandContext(ctx, "go", "list", "-mod=vendor", "-json", pattern)
	command.Dir = root
	raw, err := command.Output()
	if err != nil {
		return Package{}, fmt.Errorf("native test inventory unavailable: %w", err)
	}
	var pkg Package
	if err := json.Unmarshal(raw, &pkg); err != nil || pkg.ImportPath == "" || pkg.Dir == "" {
		return Package{}, errors.New("invalid native test package inventory")
	}
	return pkg, nil
}

type Event struct {
	Action, Test, Package, Time, Output, ImportPath, FailedBuild string
}

// Decode rejects ambiguous fields before decoding a Go test JSON event.
func Decode(line []byte) (Event, error) {
	var event Event
	decoder := json.NewDecoder(bytes.NewReader(line))
	seen := make(map[string]bool)
	open, err := decoder.Token()
	if err != nil || open != json.Delim('{') {
		return event, errors.New("invalid go test JSON evidence")
	}
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[strings.ToLower(name)] {
			return event, errors.New("invalid or duplicate go test event field")
		}
		seen[strings.ToLower(name)] = true
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return event, errors.New("invalid go test event value")
		}
	}
	if err := json.Unmarshal(line, &event); err != nil {
		return event, errors.New("invalid go test JSON evidence")
	}
	return event, nil
}
