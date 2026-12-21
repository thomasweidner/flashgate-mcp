//go:build flashgate_native_acceptance

package main

import (
	"runtime"
	"testing"
)

func TestNativeDirectoryAcceptance(t *testing.T) {
	if (runtime.GOOS != "windows" && runtime.GOOS != "linux") ||
		(runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Fatal("native directory acceptance requires Windows or Linux on AMD64 or ARM64")
	}
	const entries = 33_000
	reference := newDirectoryWireFixture(t, "small", 8)
	// Keep one real, shallow fixture for both revisions.
	directory := newDirectoryWireFixture(t, ".", entries)
	for _, version := range mcpConformanceVersions {
		t.Run(version, func(t *testing.T) {
			frame, result := directoryWireCall(t, version, reference, directoryWireBounds(reference))
			meta := checkDirectoryWire(t, version, directoryCallID, reference.count, reference.payload, frame, result)
			checkExpandedDirectoryWire(t, version, reference, directory, frame, result, meta)
		})
	}
}
