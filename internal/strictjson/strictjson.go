// Package strictjson validates bounded JSON without decoding untyped values.
package strictjson

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"strconv"
	"strings"
)

const (
	// DefaultMaxBytes accommodates default MCP frames and large scalar payloads.
	DefaultMaxBytes  = 16 * 1024 * 1024
	DefaultMaxDepth  = 64
	DefaultMaxTokens = 256 * 1024
)

// Limits bounds input size, nesting and structural work. Zero uses the default.
type Limits struct {
	Bytes  int64
	Depth  int
	Tokens int
}

var (
	ErrInvalid = errors.New("invalid JSON")
	ErrLimit   = errors.New("JSON limit exceeded")
	ErrObject  = errors.New("JSON object required")
)

const whitespace = " \t\r\n"

// Validate accepts exactly one complete JSON value.
func Validate(data []byte, limits Limits) error {
	return scan(data, limits, nil)
}

// Object validates one JSON object and returns zero-copy views of its fields.
// The views are valid while data is retained and left unchanged.
func Object(data []byte, limits Limits) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimLeft(data, whitespace)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, ErrObject
	}
	fields := make(map[string]json.RawMessage)
	if err := scan(data, limits, fields); err != nil {
		return nil, err
	}
	return fields, nil
}

func scan(data []byte, limits Limits, fields map[string]json.RawMessage) error {
	if limits.Bytes <= 0 {
		limits.Bytes = DefaultMaxBytes
	}
	if limits.Depth <= 0 {
		limits.Depth = DefaultMaxDepth
	}
	if limits.Tokens <= 0 {
		limits.Tokens = DefaultMaxTokens
	}
	if int64(len(data)) > limits.Bytes {
		return ErrLimit
	}

	// jsontext rejects malformed UTF-8, surrogate escapes and duplicate object
	// names by default. A bytes.Buffer lets it read the existing frame in place.
	decoder := jsontext.NewDecoder(bytes.NewBuffer(data))
	var name string
	var fieldStart int
	var haveField bool
	for count := 0; ; count++ {
		depth := decoder.StackDepth()
		if count > 0 && depth == 0 {
			if len(bytes.Trim(data[decoder.InputOffset():], whitespace)) != 0 {
				return ErrInvalid
			}
			return nil
		}
		if count == limits.Tokens {
			return ErrLimit
		}
		token, err := decoder.ReadToken()
		if err != nil {
			return ErrInvalid
		}
		nextDepth := decoder.StackDepth()
		if nextDepth > limits.Depth {
			return ErrLimit
		}
		if fields == nil {
			continue
		}
		if haveField && nextDepth == 1 {
			fields[name] = bytes.TrimLeft(data[fieldStart:decoder.InputOffset()], ":"+whitespace)
			haveField = false
		} else if !haveField && depth == 1 && token.Kind() == '"' {
			name = token.String()
			fieldStart = int(decoder.InputOffset())
			haveField = true
		}
	}
}

// String decodes a bounded JSON string without accepting null or returning raw errors.
func String(raw []byte) (string, bool) {
	raw = bytes.Trim(raw, whitespace)
	if len(raw) == 0 || len(raw) > DefaultMaxBytes || raw[0] != '"' {
		return "", false
	}
	decoder := jsontext.NewDecoder(bytes.NewBuffer(raw))
	token, err := decoder.ReadToken()
	if err != nil || decoder.InputOffset() != int64(len(raw)) {
		return "", false
	}
	return token.String(), true
}

// IntegralNumber reports whether a syntactically valid JSON number has an
// integral value. It compares decimal scale without floating-point rounding.
func IntegralNumber(number string) bool {
	mantissa, exponent := number, "0"
	if split := strings.IndexAny(number, "eE"); split >= 0 {
		mantissa, exponent = number[:split], number[split+1:]
	}
	if strings.Trim(mantissa, "-0.") == "" {
		return true
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	trailingZeros := len(fraction) - len(strings.TrimRight(fraction, "0"))
	if trailingZeros == len(fraction) {
		trailingZeros += len(whole) - len(strings.TrimRight(whole, "0"))
	}

	// Leading exponent zeros do not make a small exponent exceed int range.
	negative := exponent[0] == '-'
	digits := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(exponent, "-"), "+"), "0")
	if digits == "" {
		return trailingZeros >= len(fraction)
	}
	exp, err := strconv.Atoi(digits)
	if err != nil {
		return !negative
	}
	if negative {
		exp = -exp
	}
	return exp >= len(fraction)-trailingZeros
}
