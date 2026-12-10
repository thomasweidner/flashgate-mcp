package fs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

type partialAuditReader struct {
	err error
}

func (r partialAuditReader) Read(buffer []byte) (int, error) {
	return copy(buffer, "part"), r.err
}

type partialAuditWriter struct {
	err error
}

type observedReader func([]byte) (int, error)

func (r observedReader) Read(buffer []byte) (int, error) { return r(buffer) }

type observedWriter func([]byte) (int, error)

func (w observedWriter) Write(buffer []byte) (int, error) { return w(buffer) }

func (w partialAuditWriter) Write(buffer []byte) (int, error) {
	return min(2, len(buffer)), w.err
}

func TestReadAtMostPreservesBytesOnPartialReadError(t *testing.T) {
	failure := errors.New("fixture read failure")
	content, read, err := readAtMost(partialAuditReader{failure}, 16, 16)
	if content != nil || read == nil || *read != 4 || !errors.Is(err, failure) {
		t.Fatalf("read result = %q, %v, %v", content, read, err)
	}
	_, read, err = readAtMost(strings.NewReader("before I/O"), 0, 16)
	if read != nil || !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("pre-I/O rejection = %v, %v", read, err)
	}
}

func TestReadMeasuredRespectsAdmissionAndScanCeiling(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file.txt")
	writeTestFile(t, path, "data")
	limits := DefaultLimits()
	limits.MaxScanSize = 4
	f := mustNewLocalFileSystemWithLimits(t, root, limits)

	denied := errors.New("fixture admission refused")
	calls := 0
	content, read, err := f.ReadMeasured("file.txt", 8, func() error {
		calls++
		return denied
	})
	if content != nil || read != nil || !errors.Is(err, denied) || calls != 1 {
		t.Fatalf("denied read = %q, %v, %v, admission calls = %d", content, read, err, calls)
	}
	content, read, err = f.ReadMeasured("file.txt", 8, func() error { return nil })
	if string(content) != "data" || read == nil || *read != 4 || err != nil {
		t.Fatalf("exact ceiling read = %q, %v, %v", content, read, err)
	}
	content, read, err = f.ReadMeasured("file.txt", 8, func() error {
		return os.Truncate(path, 5)
	})
	if content != nil || read == nil || *read != 4 || !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("read after growth = %q, %v, %v", content, read, err)
	}
}

func TestCopyMeasuredSeparatesPartialReadsAndWrites(t *testing.T) {
	readError := errors.New("fixture read failure")
	writeError := errors.New("fixture write failure")
	for _, tc := range []struct {
		name, data string
		source     io.Reader
		target     io.Writer
		want       error
	}{
		{"partial write", "source", strings.NewReader("source"), partialAuditWriter{writeError}, IOWriteFailed},
		{"short write", "source", strings.NewReader("source"), partialAuditWriter{}, IOIncomplete},
		{"partial read", "part", partialAuditReader{readError}, partialAuditWriter{}, IOIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := IOCompletion{ExpectedBytes: new(uint64(16))}
			err := copyIO(t.Context(), tc.target, tc.source, &got)
			if !errors.Is(err, tc.want) || got.ReadBytes == nil || *got.ReadBytes != uint64(len(tc.data)) ||
				got.WrittenBytes == nil || *got.WrittenBytes != 2 {
				t.Fatalf("incorrect partial counts: %+v (%v)", got, err)
			}
		})
	}
	got := IOCompletion{ExpectedBytes: new(uint64(4))}
	err := copyIO(context.Background(), io.Discard, partialAuditReader{readError}, &got)
	if !errors.Is(err, IOReadFailed) || got.ReadBytes == nil || *got.ReadBytes != 4 || got.WrittenBytes == nil || *got.WrittenBytes != 4 {
		t.Fatalf("incorrect read failure counts: %+v (%v)", got, err)
	}
	got = IOCompletion{ExpectedBytes: new(uint64(16))}
	err = copyIO(context.Background(), io.Discard, strings.NewReader(""), &got)
	if !errors.Is(err, IOIncomplete) || got.ReadBytes == nil || *got.ReadBytes != 0 || got.WrittenBytes != nil {
		t.Fatalf("an unattempted write was measured: %+v (%v)", got, err)
	}
}

func TestReadMeasuredWithholdsAnOverLimitProbe(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "file.txt")
	writeTestFile(t, path, "data")
	limits := DefaultLimits()
	limits.MaxScanSize = 16
	files := mustNewLocalFileSystemWithLimits(t, root, limits)

	content, read, err := files.ReadMeasured("file.txt", 5, func() error {
		return os.Truncate(path, 12)
	})
	if content != nil || read == nil || *read != 6 || !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("read above caller limit = %q, %v, %v", content, read, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 12 {
		t.Fatalf("read changed file size to %d", info.Size())
	}
}

func TestCopyIOPreservesBothTransferFailureKinds(t *testing.T) {
	source := partialAuditReader{err: errors.New("fixture source I/O failure")}
	target := partialAuditWriter{err: errors.New("fixture destination I/O failure")}
	done := IOCompletion{ExpectedBytes: new(uint64(8))}
	err := copyIO(t.Context(), target, source, &done)
	if !errors.Is(err, IOReadFailed) || !errors.Is(err, IOWriteFailed) {
		t.Fatalf("combined transfer failures = %v", err)
	}
	if done.ReadBytes == nil || *done.ReadBytes != 4 || done.WrittenBytes == nil || *done.WrittenBytes != 2 {
		t.Fatalf("combined failures lost an independent byte observation: %+v", done)
	}
}

func TestCopyIOValidatesReaderObservations(t *testing.T) {
	t.Run("empty source", func(t *testing.T) {
		done := IOCompletion{ExpectedBytes: new(uint64)}
		err := copyIO(t.Context(), io.Discard, strings.NewReader(""), &done)
		if err != nil || done.ReadBytes == nil || *done.ReadBytes != 0 ||
			done.WrittenBytes == nil || *done.WrittenBytes != 0 {
			t.Fatalf("empty copy completion = %+v (%v)", done, err)
		}
	})
	t.Run("oversized read result", func(t *testing.T) {
		done := IOCompletion{ExpectedBytes: new(uint64(1))}
		reader := observedReader(func(buffer []byte) (int, error) { return len(buffer) + 1, nil })
		err := copyIO(t.Context(), io.Discard, reader, &done)
		if !errors.Is(err, IOReadFailed) || done.ReadBytes != nil || done.WrittenBytes != nil {
			t.Fatalf("invalid reader completion = %+v (%v)", done, err)
		}
	})
	t.Run("EOF with exact extent", func(t *testing.T) {
		done := IOCompletion{ExpectedBytes: new(uint64(1))}
		reader := observedReader(func(buffer []byte) (int, error) { return copy(buffer, "x"), io.EOF })
		var target strings.Builder
		err := copyIO(t.Context(), &target, reader, &done)
		if err != nil || target.String() != "x" || done.ReadBytes == nil || *done.ReadBytes != 1 ||
			done.WrittenBytes == nil || *done.WrittenBytes != 1 {
			t.Fatalf("exact EOF completion = %+v, target = %q (%v)", done, target.String(), err)
		}
	})
}

func TestCanceledIODoesNotStartTransfer(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "source.txt"), "data")
	f := mustNewLocalFileSystem(t, root)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	admission := func() error {
		t.Error("canceled I/O reached admission")
		return nil
	}
	operations := map[string]func() (IOCompletion, error){
		"write": func() (IOCompletion, error) {
			return f.WriteIO(ctx, "target.txt", []byte("data"), false, admission)
		},
		"copy": func() (IOCompletion, error) {
			return f.CopyIO(ctx, "source.txt", "target.txt", false, admission)
		},
	}
	for operation, run := range operations {
		done, err := run()
		if !errors.Is(err, context.Canceled) || done.Effect != IONoEffect ||
			done.ExpectedBytes != nil || done.ReadBytes != nil || done.WrittenBytes != nil {
			t.Fatalf("canceled %s = %+v (%v)", operation, done, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "target.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled I/O left a destination: %v", err)
	}
}

func TestCopyCancellationAfterReadPreservesObservedBytes(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reader := observedReader(func(buffer []byte) (int, error) {
		cancel()
		return copy(buffer, "x"), nil
	})
	done := IOCompletion{ExpectedBytes: new(uint64(1))}
	var target strings.Builder
	err := copyIO(ctx, &target, reader, &done)
	if !errors.Is(err, context.Canceled) || target.Len() != 0 ||
		done.ReadBytes == nil || *done.ReadBytes != 1 || done.WrittenBytes != nil {
		t.Fatalf("post-read cancellation = %+v, output bytes = %d, error = %v", done, target.Len(), err)
	}
}

func TestNativeCopyCancellationBeforeTransferKeepsOnlyTheObservedDestinationEffect(t *testing.T) {
	for _, test := range []struct {
		name      string
		overwrite bool
	}{
		{"exclusive create", false},
		{"existing destination", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source, target := filepath.Join(root, "source.txt"), filepath.Join(root, "target.txt")
			writeTestFile(t, source, "source bytes")
			if test.overwrite {
				writeTestFile(t, target, "former contents")
			}
			files := mustNewLocalFileSystem(t, root)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			files.beforeTransfer = func(stage string, target io.Writer) io.Writer {
				if stage != "copy_transfer" {
					t.Fatalf("unexpected transfer stage %q", stage)
				}
				cancel()
				return target
			}
			got, err := files.CopyIO(ctx, "source.txt", "target.txt", test.overwrite)
			if !errors.Is(err, context.Canceled) || got.Effect != IOPartial || got.Cause != IOCancelled ||
				got.ReadBytes != nil || got.WrittenBytes != nil || got.SourceClose != IOApplied || got.DestinationClose != IOApplied {
				t.Fatalf("native copy cancelled before transfer = %+v, %v", got, err)
			}
			if (test.overwrite && (got.Truncated != IOApplied || got.Created != "")) ||
				(!test.overwrite && (got.Created != IOApplied || got.Truncated != "")) {
				t.Fatalf("copy reported the wrong native destination transition: %+v", got)
			}
			if readTestFile(t, source) != "source bytes" || readTestFile(t, target) != "" {
				t.Fatal("copy transferred data after cancellation")
			}
		})
	}
}

func TestNativeCopyCancelledBeforeSourceOpenKeepsTheDestinationUntouched(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
	writeTestFile(t, source, "retained source")
	writeTestFile(t, destination, "retained destination")
	files := mustNewLocalFileSystem(t, root)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	opening := false
	files.beforeNative = func(stage string) {
		if opening || stage != "open" {
			t.Fatalf("unexpected native transition after cancellation: %q", stage)
		}
		opening = true
		cancel()
	}
	receipt, err := files.CopyIO(ctx, "source.txt", "destination.txt", true, func() error {
		t.Error("copy reached admission after source cancellation")
		return nil
	})
	if !opening || !errors.Is(err, context.Canceled) || receipt.Effect != IONoEffect || receipt.Cause != IOCancelled ||
		receipt.ReadBytes != nil || receipt.WrittenBytes != nil || receipt.SourceClose != "" || receipt.DestinationClose != "" {
		t.Fatalf("copy before source open returned an unexpected effect: %+v, %v", receipt, err)
	}
	if readTestFile(t, source) != "retained source" || readTestFile(t, destination) != "retained destination" {
		t.Fatal("cancellation before source open changed an operand")
	}
}

func TestCopyEmptySourceRequiresSuccessfulZeroByteObservation(t *testing.T) {
	readFailure := errors.New("fixture empty source read failure")
	done := IOCompletion{ExpectedBytes: new(uint64)}
	reader := observedReader(func(buffer []byte) (int, error) {
		if len(buffer) != 0 {
			t.Fatalf("empty source was asked for %d bytes", len(buffer))
		}
		return 0, readFailure
	})
	var target strings.Builder
	err := copyIO(t.Context(), &target, reader, &done)
	if !errors.Is(err, IOReadFailed) || done.ReadBytes == nil || *done.ReadBytes != 0 ||
		done.WrittenBytes != nil || target.Len() != 0 {
		t.Fatalf("empty source read failure = %+v, output bytes = %d, error = %v", done, target.Len(), err)
	}
}

func TestEmptyCopyPreservesZeroReadObservationWhenCanceledBeforeWriting(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := IOCompletion{ExpectedBytes: new(uint64)}
	reader := observedReader(func(buffer []byte) (int, error) {
		if len(buffer) != 0 {
			t.Fatalf("empty source was asked for %d bytes", len(buffer))
		}
		cancel()
		return 0, io.EOF
	})
	writer := observedWriter(func(data []byte) (int, error) {
		t.Fatalf("canceled empty copy reached its writer with %d bytes", len(data))
		return 0, nil
	})
	err := copyIO(ctx, writer, reader, &done)
	if !errors.Is(err, context.Canceled) || done.ReadBytes == nil || *done.ReadBytes != 0 || done.WrittenBytes != nil {
		t.Fatalf("empty copy after cancellation = %+v, %v", done, err)
	}
}

func TestNativeWriteReportsUnconfirmedDestinationSize(t *testing.T) {
	root := t.TempDir()
	f := mustNewLocalFileSystem(t, root)
	f.beforeTransfer = func(stage string, _ io.Writer) io.Writer {
		if stage != "write_transfer" {
			t.Fatalf("unexpected stage %q", stage)
		}
		return io.Discard
	}

	payload := []byte("fixture")
	done, err := f.WriteIO(t.Context(), "target.txt", payload, false)
	if !errors.Is(err, IOFinalizeFailed) || done.Effect != IOUncertain || done.Created != IOApplied ||
		done.DestinationClose != IOApplied || done.WrittenBytes == nil || *done.WrittenBytes != uint64(len(payload)) {
		t.Fatalf("unconfirmed write = %+v, error = %v", done, err)
	}
	after, err := os.ReadFile(filepath.Join(root, "target.txt"))
	if err != nil || len(after) != 0 {
		t.Fatalf("unconfirmed destination has %d bytes: %v", len(after), err)
	}
}

func TestNativeWriteRetainsEffectAndCauseSeparately(t *testing.T) {
	payload := []byte("fixture")
	for _, tc := range []struct {
		name        string
		count       int
		writeError  error
		wantError   error
		wantCause   IOCause
		wantEffect  IOEffect
		wantContent string
	}{
		{"short_write", 2, nil, IOIncomplete, IOIncomplete, IOPartial, "fi"},
		{"permission", 2, os.ErrPermission, os.ErrPermission, IORejected, IOPartial, "fi"},
		{"destination_missing", 2, os.ErrNotExist, ErrNotFound, IORejected, IOPartial, "fi"},
		{"deadline", 2, context.DeadlineExceeded, context.DeadlineExceeded, IOTimedOut, IOPartial, "fi"},
		{"final_bytes_with_error", len(payload), io.ErrClosedPipe, IOWriteFailed, IOWriteFailed, IOUncertain, "fixture"},
		{"invalid_count", -1, nil, IOWriteFailed, IOWriteFailed, IOUncertain, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			f := mustNewLocalFileSystem(t, root)
			f.beforeTransfer = func(stage string, target io.Writer) io.Writer {
				if stage != "write_transfer" {
					t.Fatalf("unexpected stage %q", stage)
				}
				return observedWriter(func(data []byte) (int, error) {
					if tc.count < 0 {
						return tc.count, tc.writeError
					}
					count, err := target.Write(data[:tc.count])
					if err != nil || count != tc.count {
						t.Fatalf("could not write fixture prefix: %d bytes, %v", count, err)
					}
					return count, tc.writeError
				})
			}
			done, err := f.WriteIO(t.Context(), "target.txt", payload, false)
			if !errors.Is(err, tc.wantError) || done.Cause != tc.wantCause || done.Effect != tc.wantEffect {
				t.Fatalf("effect = %s, cause = %s, error = %v; want %s, %s, %v", done.Effect, done.Cause, err, tc.wantEffect, tc.wantCause, tc.wantError)
			}
			if done.Created != IOApplied || done.DestinationClose != IOApplied {
				t.Fatalf("create = %s, close = %s", done.Created, done.DestinationClose)
			}
			if tc.count < 0 {
				if done.WrittenBytes != nil {
					t.Fatalf("invalid count became observed bytes: %d", *done.WrittenBytes)
				}
			} else if done.WrittenBytes == nil || *done.WrittenBytes != uint64(tc.count) {
				t.Fatalf("observed byte count = %v, want %d", done.WrittenBytes, tc.count)
			}
			if actual := readTestFile(t, filepath.Join(root, "target.txt")); actual != tc.wantContent {
				t.Fatalf("destination content = %q, want %q", actual, tc.wantContent)
			}
		})
	}
}

func TestNativeWriteAndCopyRevalidateAfterCreateBeforeTransfer(t *testing.T) {
	for _, operation := range []string{"write", "copy"} {
		t.Run(operation, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source.txt")
			writeTestFile(t, source, "fixture")
			configPath := filepath.Join(t.TempDir(), "active.json")
			writeTestFile(t, configPath, "{}")
			info, err := security.PathIdentity(configPath)
			if err != nil {
				t.Fatal(err)
			}
			protection, err := security.BindConfigProtection(configPath, info)
			if err != nil {
				t.Fatal(err)
			}
			guard, err := security.NewPathGuard(root)
			if err != nil {
				t.Fatal(err)
			}
			var proofError error
			proof, err := protection.BindRoot(guard, func() error { return proofError })
			if err != nil {
				t.Fatal(err)
			}
			files, err := NewProtectedFileSystems([]*security.RootProtection{proof}, DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			f := files[0]
			calls := 0
			f.afterEffect = func(stage string) error {
				calls++
				if stage != "create" {
					t.Fatalf("unexpected native effect: %s", stage)
				}
				proofError = errors.New("root alias proof lost after create")
				return nil
			}
			f.beforeTransfer = func(stage string, target io.Writer) io.Writer {
				t.Errorf("unexpected transfer after proof loss: %s", stage)
				return target
			}
			var completion IOCompletion
			if operation == "write" {
				completion, err = f.WriteIO(t.Context(), "target.txt", []byte("fixture"), false)
			} else {
				completion, err = f.CopyIO(t.Context(), "source.txt", "target.txt", false)
				if completion.SourceClose != IOApplied {
					t.Fatalf("copy source close = %q", completion.SourceClose)
				}
			}
			if !errors.Is(err, security.ErrConfigurationAccess) || completion.Effect != IOUncertain ||
				completion.Created != IOApplied || completion.DestinationClose != IOApplied || calls != 1 ||
				completion.ReadBytes != nil || completion.WrittenBytes != nil {
				t.Fatalf("operation after proof loss = %+v, %v, effect calls = %d", completion, err, calls)
			}
			if data := readTestFile(t, filepath.Join(root, "target.txt")); data != "" {
				t.Fatalf("new destination unexpectedly received content: %q", data)
			}
			if data := readTestFile(t, source); data != "fixture" {
				t.Fatalf("original source content changed: %q", data)
			}
		})
	}
}

func TestCopyWithholdsOverwriteWhenSourceIdentityIsLostBeforeOpen(t *testing.T) {
	root := t.TempDir()
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
	retained := filepath.Join(root, "retained.txt")
	writeTestFile(t, source, "original source")
	writeTestFile(t, destination, "original destination")
	f := mustNewLocalFileSystem(t, root)
	opens, admissions := 0, 0
	f.beforeNative = func(stage string) {
		if stage != "open" {
			t.Fatalf("unexpected stage %q", stage)
		}
		opens++
		if opens != 1 {
			t.Fatal("source identity failure reopened an operand")
		}
		if err := os.Rename(source, retained); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, source, "replacement source")
	}
	completion, err := f.CopyIO(t.Context(), "source.txt", "destination.txt", true, func() error {
		admissions++
		return nil
	})
	if !errors.Is(err, security.ErrConfigurationAccess) || opens != 1 || admissions != 0 ||
		completion.Effect != IONoEffect || completion.SourceClose != "" || completion.DestinationClose != "" ||
		completion.ReadBytes != nil || completion.WrittenBytes != nil {
		t.Fatalf("identity refusal returned %+v, %v, %d opens, %d admissions", completion, err, opens, admissions)
	}
	for path, content := range map[string]string{
		source: "replacement source", retained: "original source", destination: "original destination",
	} {
		if readTestFile(t, path) != content {
			t.Errorf("identity refusal changed %q", filepath.Base(path))
		}
	}
}

func TestNativeOverwriteDenialPreservesReadOnlyFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the native test must run without root privileges")
	}
	for _, operation := range []string{"copy", "write"} {
		t.Run(operation, func(t *testing.T) {
			root := t.TempDir()
			source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
			writeTestFile(t, source, "new contents")
			writeTestFile(t, destination, "original")
			if err := os.Chmod(destination, 0o400); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(destination, 0o600); err != nil {
					t.Error(err)
				}
			})
			f := mustNewLocalFileSystem(t, root)
			admissions := 0
			admit := func() error {
				admissions++
				return nil
			}
			var completion IOCompletion
			var err error
			var sourceClose IOObservation
			if operation == "copy" {
				completion, err = f.CopyIO(t.Context(), "source.txt", "destination.txt", true, admit)
				sourceClose = IOApplied
			} else {
				completion, err = f.WriteIO(t.Context(), "destination.txt", []byte("new contents"), true, admit)
			}
			if !errors.Is(err, os.ErrPermission) || completion.Effect != IONoEffect || completion.Cause != IORejected ||
				completion.Created != "" || completion.Truncated != "" || completion.SourceClose != sourceClose ||
				completion.DestinationClose != "" || completion.ReadBytes != nil || completion.WrittenBytes != nil || admissions != 0 {
				t.Fatalf("read-only target returned %+v, %v, %d admissions", completion, err, admissions)
			}
			if readTestFile(t, destination) != "original" || readTestFile(t, source) != "new contents" {
				t.Fatal("refused overwrite changed fixture contents")
			}
		})
	}
}

func TestNativeCopyCancellationBetweenBlocksPreservesExactEffects(t *testing.T) {
	root := t.TempDir()
	source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
	payload := bytes.Repeat([]byte("x"), ioBlockSize+1)
	writeTestFile(t, source, string(payload))
	f := mustNewLocalFileSystem(t, root)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	transfers := 0
	f.beforeTransfer = func(stage string, target io.Writer) io.Writer {
		if stage != "copy_transfer" {
			t.Fatalf("unexpected stage %q", stage)
		}
		return observedWriter(func(data []byte) (int, error) {
			transfers++
			n, err := target.Write(data)
			cancel()
			return n, err
		})
	}
	completion, err := f.CopyIO(ctx, "source.txt", "destination.txt", false)
	if !errors.Is(err, context.Canceled) || completion.Effect != IOPartial || completion.Cause != IOCancelled ||
		completion.Created != IOApplied || completion.SourceClose != IOApplied || completion.DestinationClose != IOApplied ||
		completion.ReadBytes == nil || *completion.ReadBytes != ioBlockSize ||
		completion.WrittenBytes == nil || *completion.WrittenBytes != ioBlockSize || transfers != 1 {
		t.Fatalf("cancelled copy = %+v, %v, %d transfers", completion, err, transfers)
	}
	if got := readTestFile(t, destination); got != string(payload[:ioBlockSize]) {
		t.Fatalf("cancelled copy retained %d destination bytes", len(got))
	}
	if got := readTestFile(t, source); got != string(payload) {
		t.Fatal("cancelled copy changed its source")
	}
}

func TestNativeCopyRechecksSourceAfterAdmissionBeforeDestinationChanges(t *testing.T) {
	for _, tc := range []struct {
		name      string
		overwrite bool
	}{
		{"new_destination", false},
		{"existing_destination", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			source, destination := filepath.Join(root, "source.txt"), filepath.Join(root, "destination.txt")
			writeTestFile(t, source, "source")
			if tc.overwrite {
				writeTestFile(t, destination, "original destination")
			}
			f := mustNewLocalFileSystem(t, root)
			calls := 0
			completion, err := f.CopyIO(t.Context(), "source.txt", "destination.txt", tc.overwrite, func() error {
				calls++
				return os.WriteFile(source, []byte("source changed during admission"), 0600)
			})
			if !errors.Is(err, IOSourceChanged) || calls != 1 || completion.Effect != IONoEffect ||
				completion.Created != "" || completion.Truncated != "" || completion.SourceClose != IOApplied ||
				completion.ReadBytes != nil || completion.WrittenBytes != nil {
				t.Fatalf("copy after source change = %+v, %v, admission calls = %d", completion, err, calls)
			}
			if tc.overwrite {
				if completion.DestinationClose != IOApplied || readTestFile(t, destination) != "original destination" {
					t.Fatal("refused overwrite changed the existing destination or left its handle unconfirmed")
				}
			} else if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("refused copy created a destination: %v", err)
			}
		})
	}
}
