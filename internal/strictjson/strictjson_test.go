package strictjson

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestStrictJSON(t *testing.T) {
	tests := []struct {
		name, input string
		want        error
	}{
		{"valid replacement", `{"name":"�","escaped":"\ufffd"}`, nil},
		{"valid surrogate pair", `{"value":"\ud83d\ude00"}`, nil},
		{"high surrogate", `{"value":"\ud800"}`, ErrInvalid},
		{"low surrogate", `{"value":"\udc00"}`, ErrInvalid},
		{"bad UTF-8", "\"\xff\"", ErrInvalid},
		{"same name", `{"name":1,"name":2}`, ErrInvalid},
		{"escaped nested name", `{"outer":[{"name":1,"\u006eame":2}]}`, ErrInvalid},
		{"same name different objects", `[{"x":1},{"x":2}]`, nil},
		{"foreign whitespace", "\u00a0{}", ErrInvalid},
		{"trailing value", `{} []`, ErrInvalid},
		{"empty", " ", ErrInvalid},
		{"partial", `{"a":[1`, ErrInvalid},
		{"numeric precision", `90071992547409931234567890`, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := Validate([]byte(test.input), Limits{}); !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
		})
	}
}

func TestObjectViewsAndLimits(t *testing.T) {
	const input = " \t" + `{"\u006b" : [1,{"n":null}],"empty":"", "s":"a:b"}` + "\r\n"
	fields, err := Object([]byte(input), Limits{Bytes: int64(len(input)), Depth: 3, Tokens: 20})
	if err != nil || len(fields) != 3 || string(fields["k"]) != `[1,{"n":null}]` ||
		string(fields["empty"]) != `""` || string(fields["s"]) != `"a:b"` {
		t.Fatalf("fields %v, error %v", fields, err)
	}
	for _, limits := range []Limits{{Bytes: int64(len(input) - 1)}, {Depth: 2}, {Tokens: 10}} {
		if _, err := Object([]byte(input), limits); !errors.Is(err, ErrLimit) {
			t.Fatalf("got %v with %+v", err, limits)
		}
	}
	if _, err := Object([]byte("[]"), Limits{}); !errors.Is(err, ErrObject) {
		t.Fatal(err)
	}
	text := `"` + strings.Repeat("x", 1<<20) + `"`
	if err := Validate([]byte(text), Limits{Depth: 1, Tokens: 1}); err != nil {
		t.Fatal(err)
	}
}

func TestStringAndIntegralNumber(t *testing.T) {
	if value, ok := String([]byte(`"\u0061\ufffd"`)); !ok || value != "a�" {
		t.Fatalf("got %q, %t", value, ok)
	}
	for _, invalid := range []string{"null", `"" 0`, `"\ud800"`} {
		if _, ok := String([]byte(invalid)); ok {
			t.Fatal("invalid string admitted")
		}
	}
	for input, want := range map[string]bool{
		"900719925474099312345678": true, "1.2e1": true, "1.2e0": false,
		"-100e-2": true, "1.01e+00000000000000000001": false,
		"1e-999999999999999999999": false, "1e+999999999999999999999": true,
		"-0e-999999999999999999999": true,
	} {
		if IntegralNumber(input) != want {
			t.Errorf("integral test for %s: want %t", input, want)
		}
	}
}

func FuzzStrictJSON(f *testing.F) {
	for _, seed := range []string{`{}`, `[{"a":1,"\u0061":2}]`, `"\udfff"`, "\"\xff\"", "1 2"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data string) {
		limits := Limits{Bytes: 8192, Depth: 32, Tokens: 2048}
		fields, err := Object([]byte(data), limits)
		if err != nil {
			return
		}
		if err := Validate([]byte(data), limits); err != nil {
			t.Fatal(err)
		}
		for _, raw := range fields {
			if err := Validate(raw, limits); err != nil {
				t.Fatalf("invalid field span: %v", err)
			}
		}
	})
}

func BenchmarkStrictObject(b *testing.B) {
	for _, size := range []int{64, 64 << 10, 1 << 20} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			raw := []byte(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"write_file","arguments":{"content":"` +
				strings.Repeat("x", size) + `"}}}`)
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for b.Loop() {
				if _, err := Object(raw, Limits{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
