package fs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func TestNativeCopyWriteCompletionAtLimit(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxFileSize, limits.MaxWriteSize, limits.MaxScanSize = ioBlockSize*2, ioBlockSize*2, ioBlockSize*2
	for _, size := range []int{0, 7, ioBlockSize*2 - 1, ioBlockSize * 2, ioBlockSize*2 + 1} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			root := t.TempDir()
			f, err := NewLocalFileSystemWithPolicyAndLimits(root, security.DefaultPolicy(), limits)
			if err != nil {
				t.Fatal(err)
			}
			data := bytes.Repeat([]byte{0x61}, size)
			if err := os.WriteFile(filepath.Join(root, "source.txt"), data, 0600); err != nil {
				t.Fatal(err)
			}
			for _, operation := range []string{"copy", "write"} {
				for _, overwrite := range []bool{false, true} {
					path := operation + ".txt"
					if overwrite {
						if err := os.WriteFile(filepath.Join(root, path), []byte("before"), 0600); err != nil {
							t.Fatal(err)
						}
					}
					var got IOCompletion
					if operation == "copy" {
						got, err = f.CopyIO(t.Context(), "source.txt", path, overwrite)
					} else {
						got, err = f.WriteIO(t.Context(), path, data, overwrite)
					}
					after, readErr := os.ReadFile(filepath.Join(root, path))
					if int64(size) > limits.MaxFileSize {
						wantSame := overwrite && readErr == nil && bytes.Equal(after, []byte("before"))
						if !errors.Is(err, ErrLimitExceeded) || got.Effect != IONoEffect ||
							(!wantSame && (overwrite || !errors.Is(readErr, os.ErrNotExist))) {
							t.Fatalf("%s overwrite=%v: %v, %v, %v", operation, overwrite, got, err, readErr)
						}
						continue
					}
					if err != nil || readErr != nil || !bytes.Equal(after, data) || got.Effect != IOComplete ||
						got.ExpectedBytes == nil || *got.ExpectedBytes != uint64(size) ||
						got.WrittenBytes == nil || *got.WrittenBytes != uint64(size) || got.DestinationClose != IOApplied {
						t.Fatalf("%s overwrite=%v: %v, %v, %v", operation, overwrite, got, err, readErr)
					}
					if (overwrite && got.Truncated != IOApplied) || (!overwrite && got.Created != IOApplied) {
						t.Fatalf("unobserved destination mutation: %+v", got)
					}
					if operation == "copy" && (got.ReadBytes == nil || *got.ReadBytes != uint64(size) || got.SourceClose != IOApplied) {
						t.Fatalf("unobserved source completion: %+v", got)
					}
				}
			}
		})
	}
}

func TestNativeCopyDetectsSourceChange(t *testing.T) {
	for _, tc := range []struct {
		name, stage, changed, wantData string
		effect                         IOEffect
		cause                          error
	}{
		{"before truncate", "truncate", "grown source", "before", IONoEffect, IOSourceChanged},
		{"shorter source", "copy_transfer", "x", "x", IOPartial, IOIncomplete},
		{"larger source", "copy_transfer", "grown source", "grown ", IOUncertain, IOSourceChanged},
		{"same length and changed metadata", "copy_transfer", "rework", "rework", IOUncertain, IOSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "target.txt")
			writeIOFixture(t, source, "source")
			writeIOFixture(t, destination, "before")
			f, err := NewLocalFileSystem(root)
			if err != nil {
				t.Fatal(err)
			}
			intercept := func(stage string) {
				if stage == tc.stage {
					writeIOFixture(t, source, tc.changed)
					stamp := time.Unix(1_000_000, 0)
					if err := os.Chtimes(source, stamp, stamp); err != nil {
						t.Fatal(err)
					}
				}
			}
			f.beforeNative = intercept
			f.beforeTransfer = func(stage string, target io.Writer) io.Writer {
				intercept(stage)
				return target
			}
			got, err := f.CopyIO(t.Context(), "source.txt", "target.txt", true)
			data, readErr := os.ReadFile(destination)
			if !errors.Is(err, tc.cause) || got.Effect != tc.effect || readErr != nil || string(data) != tc.wantData {
				t.Fatalf("completion=%+v, error=%v, target=%q (%v)", got, err, data, readErr)
			}
		})
	}
}

func TestNativeIOCancellationRetainsCreateAndTruncate(t *testing.T) {
	for _, existing := range []bool{false, true} {
		root := t.TempDir()
		target := filepath.Join(root, "target.txt")
		if existing {
			writeIOFixture(t, target, "before")
		}
		f, err := NewLocalFileSystem(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, stage := range []string{"before effect", "write_transfer"} {
			ctx, cancel := context.WithCancel(t.Context())
			f.beforeTransfer = func(point string, target io.Writer) io.Writer {
				if stage == point {
					cancel()
				}
				return target
			}
			got, err := f.WriteIO(ctx, "target.txt", []byte("content"), existing, func() error {
				if stage == "before effect" {
					cancel()
				}
				return nil
			})
			cancel()
			if !errors.Is(err, context.Canceled) || got.Cause != IOCancelled || got.WrittenBytes != nil {
				t.Fatalf("%t %s: %+v %v", existing, stage, got, err)
			}
			data, readErr := os.ReadFile(target)
			if stage == "before effect" {
				if got.Effect != IONoEffect || (existing && (readErr != nil || string(data) != "before")) ||
					(!existing && !errors.Is(readErr, os.ErrNotExist)) {
					t.Fatalf("unexpected pre-effect destination: %+v %q %v", got, data, readErr)
				}
				continue
			}
			if got.Effect != IOPartial || got.DestinationClose != IOApplied || readErr != nil || len(data) != 0 ||
				(existing && got.Truncated != IOApplied) || (!existing && got.Created != IOApplied) {
				t.Fatalf("unexpected post-effect destination: %+v %q %v", got, data, readErr)
			}
		}
	}
}

func TestNativeCopyAndWriteCloseFailures(t *testing.T) {
	for _, failed := range []string{"source", "destination", "write"} {
		t.Run(failed, func(t *testing.T) {
			root := t.TempDir()
			writeIOFixture(t, filepath.Join(root, "source.txt"), "payload")
			f, err := NewLocalFileSystem(root)
			if err != nil {
				t.Fatal(err)
			}
			var closed []string
			f.afterClose = func(role string) error {
				closed = append(closed, role)
				if role == failed || failed == "write" {
					return errors.New("private-native-close-diagnostic")
				}
				return nil
			}
			var got IOCompletion
			wantClosed := []string{"destination", "source"}
			if failed == "write" {
				wantClosed = wantClosed[:1]
				got, err = f.WriteIO(t.Context(), "target.txt", []byte("payload"), false)
			} else {
				got, err = f.CopyIO(t.Context(), "source.txt", "target.txt", false)
			}
			data, readErr := os.ReadFile(filepath.Join(root, "target.txt"))
			if !errors.Is(err, IOFinalizeFailed) || got.Effect != IOUncertain || got.Created != IOApplied ||
				got.WrittenBytes == nil || *got.WrittenBytes != 7 || readErr != nil || string(data) != "payload" ||
				!slices.Equal(closed, wantClosed) {
				t.Fatalf("completion=%+v, error=%v, closes=%v, data=%q (%v)", got, err, closed, data, readErr)
			}
		})
	}
}

type ioReaderFunc func([]byte) (int, error)

func (fn ioReaderFunc) Read(p []byte) (int, error) { return fn(p) }

type ioWriterFunc func([]byte) (int, error)

func (fn ioWriterFunc) Write(p []byte) (int, error) { return fn(p) }

func TestIOBoundaryFailuresAndCancellation(t *testing.T) {
	got := IOCompletion{ExpectedBytes: new(uint64(1))}
	err := copyIO(t.Context(), io.Discard, ioReaderFunc(func([]byte) (int, error) { return 0, nil }), &got)
	if !errors.Is(err, IOReadFailed) || got.ReadBytes == nil || *got.ReadBytes != 0 || got.WrittenBytes != nil {
		t.Fatalf("no-progress result: %+v %v", got, err)
	}
	for _, written := range []int{0, 2, 4} {
		got = IOCompletion{ExpectedBytes: new(uint64(4)), Created: IOApplied, DestinationClose: IOApplied}
		err = writeIO(ioWriterFunc(func([]byte) (int, error) { return written, io.ErrClosedPipe }), []byte("test"), &got)
		got.finish(false, &err)
		want := IOPartial
		if written == 4 {
			want = IOUncertain
		}
		if !errors.Is(err, IOWriteFailed) || got.Effect != want || got.WrittenBytes == nil || *got.WrittenBytes != uint64(written) {
			t.Fatalf("write error with %d bytes: %+v %v", written, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	got = IOCompletion{ExpectedBytes: new(uint64(ioBlockSize + 1)), Created: IOApplied, DestinationClose: IOApplied}
	err = writeContentIO(ctx, ioWriterFunc(func(p []byte) (int, error) {
		cancel()
		return len(p), nil
	}), make([]byte, ioBlockSize+1), &got)
	got.finish(false, &err)
	if got.Effect != IOPartial || got.WrittenBytes == nil || *got.WrittenBytes != ioBlockSize || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled block transfer: %+v %v", got, err)
	}
}

func writeIOFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
