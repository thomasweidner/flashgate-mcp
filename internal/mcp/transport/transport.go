package transport

import (
	"bufio"
	"context"
	"errors"
	"io"

	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
	"github.com/thomasweidner/flashgate-mcp/internal/wiretrace"
)

// Recovery may consume this many bytes beyond the configured input frame.
const recoveryBytes = 64 * 1024

var (
	// ErrMessageTooLarge is returned when a JSON-RPC message exceeds the configured read limit.
	ErrMessageTooLarge = errors.New("message exceeds maximum allowed size")
	// ErrRecoveryLimit ends processing when a delimiter cannot be reached safely.
	ErrRecoveryLimit = errors.New("frame recovery limit exceeded")

	// ErrResponseTooLarge is returned when a JSON-RPC response exceeds the configured write limit.
	ErrResponseTooLarge = errors.New("response exceeds maximum allowed size")
	// ErrResponseEncoding is the safe error for a response that cannot be encoded.
	ErrResponseEncoding = errors.New("response cannot be encoded")
)

// Transport handles line-based JSON communication over readers and writers.
type Transport struct {
	in            *bufio.Reader
	out           *bufio.Writer
	maxReadBytes  int64
	maxWriteBytes int64
}

// New creates a new transport.
func New(in io.Reader, out io.Writer) *Transport {
	return NewWithLimits(in, out, 0, 0)
}

// NewWithLimits creates a transport. Nonpositive limits use the defaults.
func NewWithLimits(in io.Reader, out io.Writer, maxReadBytes int64, maxWriteBytes int64) *Transport {
	if maxReadBytes <= 0 {
		maxReadBytes = strictjson.DefaultMaxBytes
	}
	if maxWriteBytes <= 0 {
		maxWriteBytes = strictjson.DefaultMaxBytes
	}
	return &Transport{
		in:            bufio.NewReader(in),
		out:           bufio.NewWriter(out),
		maxReadBytes:  maxReadBytes,
		maxWriteBytes: maxWriteBytes,
	}
}

// ResponseLimit is the complete output allowance, including the LF delimiter.
func (t *Transport) ResponseLimit() int64 {
	return t.maxWriteBytes
}

// ReadMessage reads one complete frame, including its LF or CRLF delimiter.
// ErrMessageTooLarge means the delimiter was discarded and reading may resume.
func (t *Transport) ReadMessage() ([]byte, error) {
	var line []byte
	for {
		fragment, err := t.in.ReadSlice('\n')
		if err == io.EOF {
			if len(line) != 0 || len(fragment) != 0 {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, io.EOF
		}
		if err != nil && err != bufio.ErrBufferFull {
			return nil, err
		}
		overflow := int64(len(line)) + int64(len(fragment)) - t.maxReadBytes
		if overflow > 0 {
			if err == nil {
				return nil, ErrMessageTooLarge
			}
			return nil, t.discardLine(recoveryBytes - int(overflow))
		}
		line = append(line, fragment...)
		if err == nil {
			return line, nil
		}
	}
}

// WriteMessage writes a single JSON message.
func (t *Transport) WriteMessage(value any) error {
	return t.WriteMessageContext(context.Background(), value)
}

// WriteMessageContext passes a request-scoped serialization observer, if any.
func (t *Transport) WriteMessageContext(ctx context.Context, value any) error {
	return t.WriteMessageWithin(ctx, value, t.maxWriteBytes)
}

// WriteMessageWithin applies a method-specific frame limit alongside the transport limit.
func (t *Transport) WriteMessageWithin(ctx context.Context, value any, limit int64) error {
	payload, err := wiretrace.MarshalBounded(ctx, value, min(limit, t.maxWriteBytes)-1)
	if errors.Is(err, wiretrace.ErrLimit) {
		return ErrResponseTooLarge
	}
	if err != nil {
		return ErrResponseEncoding
	}

	if _, err := t.out.Write(payload); err != nil {
		return err
	}

	if err := t.out.WriteByte('\n'); err != nil {
		return err
	}

	return t.out.Flush()
}

func (t *Transport) discardLine(remaining int) error {
	for range remaining {
		next, err := t.in.ReadByte()
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		if next == '\n' {
			return ErrMessageTooLarge
		}
	}
	return ErrRecoveryLimit
}
