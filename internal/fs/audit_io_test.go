package fs

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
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
