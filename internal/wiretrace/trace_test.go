package wiretrace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestBoundedMarshalPreservesWireAndStopsAtLimit(t *testing.T) {
	value := map[string]any{
		"bytes":    []byte{0, 1, 255},
		"id":       json.RawMessage(`90071992547409931234567890`),
		"message":  "<>&\u2028",
		"nilSlice": []string(nil),
	}
	want, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var events []Event
	ctx := Observe(t.Context(), func(event Event) { events = append(events, event) })
	got, err := MarshalBounded(ctx, value, int64(len(want)))
	if err != nil || !bytes.Equal(got, want) ||
		len(events) != 1 || events[0] != (Event{Encode, len(want)}) {
		t.Fatalf("serialization mismatch: %q, %v, %v", got, err, events)
	}
	got, err = MarshalBounded(ctx, value, int64(len(want)-1))
	if !errors.Is(err, ErrLimit) || got != nil {
		t.Fatalf("oversized value was released: %q, %v", got, err)
	}
}

func TestMarshalBoundedRejectsInvalidOutput(t *testing.T) {
	t.Parallel()

	var events []Event
	ctx := Observe(t.Context(), func(event Event) { events = append(events, event) })
	if data, err := MarshalBounded(ctx, "", 0); data != nil || !errors.Is(err, ErrLimit) || len(events) != 0 {
		t.Fatalf("zero budget did not stop encoding: %q, %v, %v", data, err, events)
	}
	if data, err := MarshalBounded(ctx, make(chan string), 1024); data != nil || err == nil || errors.Is(err, ErrLimit) {
		t.Fatalf("encoder error was not preserved: %q, %v", data, err)
	}
	if len(events) != 1 || events[0] != (Event{Operation: Encode}) {
		t.Fatalf("failed encoding trace = %v", events)
	}
}

func TestUnmarshalRecordsAttemptedInput(t *testing.T) {
	t.Parallel()

	const valid = `"content"`
	const invalid = `"unterminated`
	var events []Event
	ctx := Observe(t.Context(), func(event Event) { events = append(events, event) })
	var value string
	if err := Unmarshal(ctx, []byte(valid), &value); err != nil || value != "content" {
		t.Fatalf("decode = %q, %v", value, err)
	}
	if err := Unmarshal(ctx, []byte(invalid), &value); err == nil {
		t.Fatal("invalid input was accepted")
	}
	if len(events) != 2 || events[0] != (Event{Decode, len(valid)}) || events[1] != (Event{Decode, len(invalid)}) {
		t.Fatalf("decode trace = %v", events)
	}
}

func BenchmarkMarshalResponse(b *testing.B) {
	value := map[string]string{"content": strings.Repeat("file text\n", 6400)}
	for _, bounded := range []bool{false, true} {
		name := "baseline"
		if bounded {
			name = "bounded"
		}
		b.Run(name, func(b *testing.B) {
			ctx := context.Background()
			b.ReportAllocs()
			for b.Loop() {
				var err error
				if bounded {
					_, err = MarshalBounded(ctx, value, 1<<20)
				} else {
					_, err = Marshal(ctx, value)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
