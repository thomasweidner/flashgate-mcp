// This local Go-command fixture emits two lines and waits for the test to release it.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const module = "example.invalid/coverage"
const productPackage = module + "/cmd/server"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(90)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 4 && args[0] == "env" && args[1] == "GOOS" && args[2] == "GOARCH" && args[3] == "CGO_ENABLED":
		_, err := fmt.Fprintf(os.Stdout, "%s\n%s\n0\n", runtime.GOOS, runtime.GOARCH)
		return err
	case len(args) >= 2 && args[0] == "list" && args[1] == "-m":
		_, err := fmt.Fprintln(os.Stdout, module)
		return err
	case len(args) >= 2 && args[0] == "list" && args[1] == "-deps":
		_, err := fmt.Fprintln(os.Stdout, productPackage+"|"+module)
		return err
	case len(args) == 2 && args[0] == "list" && args[1] == "./...":
		_, err := fmt.Fprintln(os.Stdout, productPackage)
		return err
	case len(args) >= 2 && args[0] == "test" && args[1] == "-json":
		return emitTests(args[2:])
	case len(args) == 3 && args[0] == "tool" && args[1] == "cover" && strings.HasPrefix(args[2], "-func="):
		_, err := fmt.Fprintln(os.Stdout, "total: (statements) 100.0%")
		return err
	case len(args) == 4 && args[0] == "tool" && args[1] == "cover" && strings.HasPrefix(args[2], "-html=") && strings.HasPrefix(args[3], "-o="):
		return os.WriteFile(strings.TrimPrefix(args[3], "-o="), []byte("<html></html>\n"), 0600)
	default:
		return fmt.Errorf("unexpected Go fixture arguments: %q", args)
	}
}

func emitTests(args []string) error {
	if len(args) == 0 || args[0] != "-timeout=17s" {
		return fmt.Errorf("Go did not receive the selected package watchdog: %q", args)
	}
	release := os.Getenv("FLASHGATE_COVERAGE_FIXTURE_RELEASE")
	exitCode, err := strconv.Atoi(os.Getenv("FLASHGATE_COVERAGE_FIXTURE_EXIT"))
	if release == "" || err != nil {
		return fmt.Errorf("coverage fixture controls are missing")
	}
	if err := emit(os.Stderr, 1, 2); err != nil {
		return err
	}
	for deadline := time.Now().Add(25 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(release); err == nil {
			break
		} else if !os.IsNotExist(err) || time.Now().After(deadline) {
			return fmt.Errorf("coverage fixture release: %w", err)
		}
	}
	if err := emit(os.Stdout, 3, 32); err != nil {
		return err
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
	for _, arg := range args {
		if profile, ok := strings.CutPrefix(arg, "-coverprofile="); ok {
			return os.WriteFile(profile, []byte("mode: atomic\n"+productPackage+"/main.go:1.1,1.2 1 1\n"), 0600)
		}
	}
	return fmt.Errorf("coverage fixture profile path is missing")
}

func emit(out io.Writer, first, last int) error {
	for number := first; number <= last; number++ {
		if _, err := fmt.Fprintf(out, "{\"Action\":\"output\",\"Output\":\"Zeile %02d café\"}\n", number); err != nil {
			return err
		}
	}
	return nil
}
