// Package wiretrace exposes explicit response operations to a local
// test observer. It has no process-wide state, output, or payload retention.
package wiretrace

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"

	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

type Operation string

const (
	Encode Operation = "encode"
	Decode Operation = "decode"
	Copy   Operation = "copy"
)

type Event struct {
	Operation Operation
	Bytes     int
}

type observerKey struct{}

func Observe(ctx context.Context, observe func(Event)) context.Context {
	return context.WithValue(ctx, observerKey{}, observe)
}

func record(ctx context.Context, operation Operation, size int) {
	if ctx != nil {
		if observe, ok := ctx.Value(observerKey{}).(func(Event)); ok {
			observe(Event{operation, size})
		}
	}
}

func Marshal(ctx context.Context, value any) ([]byte, error) {
	data, err := json.Marshal(value)
	record(ctx, Encode, len(data))
	return data, err
}

// ErrLimit means that the entire value could not be staged within the budget.
var ErrLimit = errors.New("JSON output exceeds its byte limit")

// MarshalBounded stages one value before any transport write. It preserves
// the wire format of Marshal while letting the encoder stop at the byte cap.
func MarshalBounded(ctx context.Context, value any, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, ErrLimit
	}
	buffer := boundedBuffer{remaining: limit}
	err := jsonv2.MarshalWrite(&buffer, value, json.DefaultOptionsV1())
	record(ctx, Encode, buffer.Len())
	if buffer.exceeded {
		return nil, ErrLimit
	}
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

type boundedBuffer struct {
	bytes.Buffer
	remaining int64
	exceeded  bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if int64(len(p)) > b.remaining {
		b.exceeded = true
		return 0, ErrLimit
	}
	b.remaining -= int64(len(p))
	return b.Buffer.Write(p)
}

func Unmarshal(ctx context.Context, data []byte, value any) error {
	record(ctx, Decode, len(data))
	return json.Unmarshal(data, value)
}

// ProjectObject records one decode and reuses the already serialized bytes.
func ProjectObject(ctx context.Context, data []byte, limits strictjson.Limits) (map[string]json.RawMessage, error) {
	record(ctx, Decode, len(data))
	return strictjson.Object(data, limits)
}

func Text(ctx context.Context, data []byte) string {
	if len(data) != 0 {
		record(ctx, Copy, len(data))
	}
	return string(data)
}
