package transport

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestFrameBoundariesRecoverWithoutDiscardingNext(t *testing.T) {
	const limit = 16
	for _, delimiter := range []string{"\n", "\r\n"} {
		for _, delta := range []int{-1, 0, 1} {
			line := strings.Repeat("x", limit+delta-len(delimiter)) + delimiter
			next := "{}\n"
			framing := NewWithLimits(iotest.OneByteReader(strings.NewReader(line+next)), io.Discard, limit, 0)
			msg, err := framing.ReadMessage()
			if delta > 0 {
				if len(msg) != 0 || !errors.Is(err, ErrMessageTooLarge) {
					t.Fatalf("expected discarded frame, got %q: %v", msg, err)
				}
			} else if err != nil || string(msg) != line {
				t.Fatalf("expected exact frame, got %q: %v", msg, err)
			}
			if msg, err := framing.ReadMessage(); err != nil || string(msg) != next {
				t.Fatalf("next frame lost: %q: %v", msg, err)
			}
			if _, err := framing.ReadMessage(); err != io.EOF {
				t.Fatalf("expected clean EOF, got %v", err)
			}
		}
	}
}

func TestRecoveryBudgetAndIncompleteFrames(t *testing.T) {
	const limit = 17
	const next = "{}\n"
	for _, length := range []int{limit + recoveryBytes, limit + recoveryBytes + 1} {
		framing := NewWithLimits(strings.NewReader(strings.Repeat("x", length-1)+"\n"+next), io.Discard, limit, 0)
		_, err := framing.ReadMessage()
		if length > limit+recoveryBytes {
			if !errors.Is(err, ErrRecoveryLimit) {
				t.Fatal(err)
			}
			continue
		}
		if !errors.Is(err, ErrMessageTooLarge) {
			t.Fatal(err)
		}
		if msg, err := framing.ReadMessage(); err != nil || string(msg) != next {
			t.Fatalf("got %q: %v", msg, err)
		}
	}
	for _, length := range []int{limit - 1, limit + 1, 5000} {
		framing := NewWithLimits(strings.NewReader(strings.Repeat("x", length)), io.Discard, limit, 0)
		if msg, err := framing.ReadMessage(); len(msg) != 0 || !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("got %q: %v", msg, err)
		}
	}
}

func TestFramingPropagatesIOAndFlushFailures(t *testing.T) {
	fault := errors.New("injected I/O")
	for _, length := range []int{2, 5000} {
		read := io.MultiReader(strings.NewReader(strings.Repeat("x", length)), iotest.ErrReader(fault))
		framing := NewWithLimits(read, errorWriter{fault}, 16, 0)
		if _, err := framing.ReadMessage(); !errors.Is(err, fault) {
			t.Fatal(err)
		}
		if err := framing.WriteMessage(struct{}{}); !errors.Is(err, fault) {
			t.Fatal(err)
		}
	}
}

type errorWriter struct{ err error }

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

func TestResponseWriterPropagatesFailureAtPayloadAndDelimiter(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		delta int
	}{
		{"payload exceeds buffer", 1},
		{"delimiter follows full buffer", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			fault := errors.New("fixture write failure")
			writer := &recordingErrorWriter{err: fault}
			transport := New(strings.NewReader(""), writer)
			payload := strings.Repeat("x", transport.out.Size()+test.delta-2)
			want := "\"" + payload + "\""
			err := transport.WriteMessageContext(t.Context(), payload)
			if !errors.Is(err, fault) || writer.writes != 1 || string(writer.payload) != want {
				t.Fatalf("failed response: writes = %d, bytes = %d, err = %v", writer.writes, len(writer.payload), err)
			}
		})
	}
}

type recordingErrorWriter struct {
	err     error
	writes  int
	payload []byte
}

func (w *recordingErrorWriter) Write(payload []byte) (int, error) {
	w.writes++
	w.payload = bytes.Clone(payload)
	return 0, w.err
}

func TestResponseEncodingFailureLeavesTheNextFrameIntact(t *testing.T) {
	t.Parallel()
	var wire bytes.Buffer
	transport := New(strings.NewReader(""), &wire)
	if err := transport.WriteMessageContext(t.Context(), map[string]any{"invalid": make(chan int)}); !errors.Is(err, ErrResponseEncoding) || wire.Len() != 0 {
		t.Fatalf("unencodable response reached the transport: len = %d, error = %v", wire.Len(), err)
	}
	if err := transport.WriteMessageContext(t.Context(), map[string]string{"result": "ok"}); err != nil {
		t.Fatal(err)
	}
	if wire.String() != "{\"result\":\"ok\"}\n" {
		t.Fatalf("encoding failure changed the next frame: %q", wire.String())
	}
}

func FuzzSTDIOFrame(f *testing.F) {
	f.Add([]byte("abc\r\n"), uint16(5))
	f.Add([]byte("abc"), uint16(5))
	f.Add([]byte("\n"), uint16(0))
	f.Fuzz(func(t *testing.T, data []byte, n uint16) {
		if len(data) > 8192 {
			return
		}
		limit := 1 + int(n)%8192
		frame, err := NewWithLimits(iotest.HalfReader(bytes.NewReader(data)), io.Discard, int64(limit), 0).ReadMessage()
		first, _, found := bytes.Cut(data, []byte{'\n'})
		switch {
		case len(data) == 0:
			if err != io.EOF {
				t.Fatal(err)
			}
		case !found:
			if err != io.ErrUnexpectedEOF {
				t.Fatal(err)
			}
		case len(first)+1 > limit:
			if err != ErrMessageTooLarge {
				t.Fatal(err)
			}
		default:
			if err != nil || !bytes.Equal(frame, data[:len(first)+1]) {
				t.Fatal(err)
			}
		}
	})
}

func BenchmarkFrameReader(b *testing.B) {
	raw := strings.Repeat("x", 64<<10) + "\n"
	reader := strings.NewReader(raw)
	transport := New(reader, io.Discard)
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		reader.Reset(raw)
		transport.in.Reset(reader)
		if _, err := transport.ReadMessage(); err != nil {
			b.Fatal(err)
		}
	}
}
