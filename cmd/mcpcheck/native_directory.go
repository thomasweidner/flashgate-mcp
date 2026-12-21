package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

const nativeDirectoryTest = "TestNativeDirectoryAcceptance"

var nativeDirectorySelection = regexp.MustCompile("^" + nativeDirectoryTest + "$")

func nativeDirectoryResults(raw []byte) error {
	expected := map[string]bool{
		nativeDirectoryTest: true,
		nativeDirectoryTest + "/" + protocol.ProtocolVersion: true,
		nativeDirectoryTest + "/" + revision.Stateless:       true,
	}
	_, _, err := evaluateTestResults(raw, expected, nativeDirectorySelection, nil, false)
	return err
}

func runNativeDirectory(reportPath string) error {
	if (runtime.GOOS != "windows" && runtime.GOOS != "linux") ||
		(runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		return errors.New("native directory acceptance requires Windows or Linux on AMD64 or ARM64")
	}
	reportPath, logPath, err := evidencePaths(reportPath)
	if err != nil {
		return err
	}
	before, err := sourceIdentity()
	if err != nil {
		return err
	}
	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return errors.New("source HEAD unavailable")
	}
	packageMinutes := 35
	if runtime.GOOS == "windows" {
		packageMinutes = 60
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(packageMinutes+4)*time.Minute)
	defer cancel()
	args := []string{"test", "-mod=vendor", "-count=1", "-json", "-tags=flashgate_native_acceptance",
		fmt.Sprintf("-timeout=%dm", packageMinutes), "-run", nativeDirectorySelection.String(), "./cmd/server"}
	command := exec.CommandContext(ctx, "go", args...)
	command.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	runErr := command.Run()
	raw := stdout.Bytes()
	if err := writeNew(logPath, raw); err != nil {
		return err
	}
	if runErr != nil {
		return fmt.Errorf("native directory tests failed: %w (see %s); %s", runErr, logPath, strings.TrimSpace(stderr.String()))
	}
	if err := nativeDirectoryResults(raw); err != nil {
		return err
	}
	after, err := sourceIdentity()
	if err != nil {
		return err
	}
	afterHead, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil || before != after || !bytes.Equal(head, afterHead) {
		return errors.New("source changed during native directory acceptance")
	}
	report := fmt.Sprintf("# Native directory acceptance\n\nNative contracts: PASS on %s/%s.\n\n"+
		"Source HEAD: `%s`.\n\nSource inventory SHA-256: `%s`.\n\n"+
		"Command: `go %s`.\n\nFixture: 33,000 native files shared by both MCP revisions.\n\n"+
		"Executed: `%s/%s` and `%s/%s`.\n\n"+
		"Original Go test JSONL: %d bytes, SHA-256 `%x`.\n",
		runtime.GOOS, runtime.GOARCH, strings.TrimSpace(string(head)), before, strings.Join(args, " "),
		nativeDirectoryTest, protocol.ProtocolVersion, nativeDirectoryTest, revision.Stateless, len(raw), sha256.Sum256(raw))
	return writeNew(reportPath, []byte(report))
}
