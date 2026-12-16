package main

import (
	"context"
	"io"
	"os"
)

func main() {
	os.Exit(runMain(context.Background(), os.Args[1:], os.Stdout, os.Stderr, run))
}

func runMain(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer, runServer serverRunner) int {
	result := executeInvocation(ctx, args, stdout, stderr, runServer)
	result.writeDiagnostic(stderr)
	return int(result.category)
}
