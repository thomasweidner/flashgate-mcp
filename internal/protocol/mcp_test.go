package protocol_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/thomasweidner/flashgate-mcp/internal/mcp/revision"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

func TestProtocolVersionIsSet(t *testing.T) {
	t.Parallel()

	if protocol.ProtocolVersion == "" {
		t.Fatal("expected protocol version to be set")
	}
}

type directSTDIOTarget struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

type protocolMatrix struct {
	SchemaVersion string `json:"schemaVersion"`
	ProductTarget string `json:"productTarget"`
	Revisions     []struct {
		ProtocolVersion            string              `json:"protocolVersion"`
		Opening                    string              `json:"opening"`
		UnsupportedVersionBehavior string              `json:"unsupportedVersionBehavior"`
		Extensions                 []string            `json:"extensions"`
		Transports                 []string            `json:"transports"`
		Targets                    []directSTDIOTarget `json:"targets"`
		EffectiveProfiles          []string            `json:"effectiveProfiles"`
	} `json:"revisions"`
}

func validateProtocolMatrix(data []byte) error {
	if !utf8.Valid(data) {
		return errors.New("matrix is not valid UTF-8")
	}
	if err := strictjson.Validate(data, strictjson.Limits{}); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var matrix protocolMatrix
	if err := decoder.Decode(&matrix); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("trailing JSON: %v", err)
	}
	if matrix.SchemaVersion != "flashgate-mcp-protocol-matrix/v2" || matrix.ProductTarget != "1.0" {
		return errors.New("unexpected matrix schema or product target")
	}
	expected := [...]struct{ version, opening, unsupported string }{
		{protocol.ProtocolVersion, "initialize", "respond-with-supported-revision"},
		{revision.Stateless, "server/discover", "error"},
	}
	if len(matrix.Revisions) != len(expected) {
		return errors.New("incorrect number of advertised revisions")
	}
	for i, entry := range matrix.Revisions {
		want := expected[i]
		if entry.ProtocolVersion != want.version || entry.Opening != want.opening ||
			entry.UnsupportedVersionBehavior != want.unsupported ||
			entry.Extensions == nil || len(entry.Extensions) != 0 ||
			!slices.Equal(entry.Transports, []string{"stdio"}) ||
			!slices.Equal(entry.EffectiveProfiles, []string{"read", "write"}) {
			return errors.New("matrix advertises an unsupported protocol contract")
		}
		var targets []directSTDIOTarget
		for _, os := range []string{"windows", "linux"} {
			for _, arch := range []string{"amd64", "arm64"} {
				if revision.DirectSTDIOPolicy(os, arch).Enabled(want.version) {
					targets = append(targets, directSTDIOTarget{OS: os, Arch: arch})
				}
			}
		}
		if !slices.Equal(entry.Targets, targets) {
			return fmt.Errorf("%s matrix targets differ from the direct STDIO policy", want.version)
		}
	}
	return nil
}

func TestAdvertisedProtocolMatrix(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "mcp-protocol-matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateProtocolMatrix(data); err != nil {
		t.Fatalf("invalid advertised matrix: %v", err)
	}
}

func TestProtocolMatrixUnqualifiedTargetsKeepModernDisabled(t *testing.T) {
	t.Parallel()

	for _, target := range []directSTDIOTarget{
		{OS: "windows", Arch: ""},
		{OS: "", Arch: "amd64"},
		{OS: "freebsd", Arch: "amd64"},
		{OS: "windows", Arch: "386"},
		{OS: "linux", Arch: "riscv64"},
	} {
		if got := revision.DirectSTDIOPolicy(target.OS, target.Arch).Supported(); !slices.Equal(got, []string{protocol.ProtocolVersion}) {
			t.Errorf("%s/%s revision policy = %v; want legacy only", target.OS, target.Arch, got)
		}
	}
}

func TestProtocolMatrixRejectsUnsupportedContracts(t *testing.T) {
	t.Parallel()
	const profiles = `,"effectiveProfiles":["read","write"]`
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "mcp-protocol-matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateProtocolMatrix(data); err != nil {
		t.Fatalf("fixture must be valid: %v", err)
	}
	var matrix protocolMatrix
	if err := json.Unmarshal(data, &matrix); err != nil {
		t.Fatal(err)
	}
	compact := func(value any) string {
		t.Helper()
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	valid := compact(matrix)
	legacy, modern := compact(matrix.Revisions[0]), compact(matrix.Revisions[1])
	legacyTargets := `"targets":` + compact(matrix.Revisions[0].Targets)
	modernTargets := `"targets":` + compact(matrix.Revisions[1].Targets)
	withoutLastTarget := func(targets []directSTDIOTarget) string {
		return `"targets":` + compact(targets[:len(targets)-1])
	}
	tests := []struct{ name, old, replacement string }{
		{"unknown top-level field", `"productTarget":"1.0"`, `"productTarget":"1.0","unknown":true`},
		{"unknown revision field", `"opening":"initialize"`, `"opening":"initialize","unknown":true`},
		{"wrong schema", `flashgate-mcp-protocol-matrix/v2`, `other/v2`},
		{"wrong product target", `"productTarget":"1.0"`, `"productTarget":"2.0"`},
		{"missing revisions", `,"revisions":[` + legacy + "," + modern + "]", ""},
		{"zero revisions", `"revisions":[` + legacy + "," + modern + "]", `"revisions":[]`},
		{"missing modern revision", "," + modern, ""},
		{"invalid modern opening", `"opening":"server/discover"`, `"opening":"initialize"`},
		{"wrong revision", `"protocolVersion":"2025-11-25"`, `"protocolVersion":"2026-07-28"`},
		{"extra extension", `"extensions":[]`, `"extensions":["example/extension"]`},
		{"wrong transport", `"transports":["stdio"]`, `"transports":["http"]`},
		{"extra transport", `"transports":["stdio"]`, `"transports":["stdio","ipc"]`},
		{"wrong opening", `"opening":"initialize"`, `"opening":"server/discover"`},
		{"wrong unsupported behavior", `"unsupportedVersionBehavior":"respond-with-supported-revision"`, `"unsupportedVersionBehavior":"error"`},
		{"null extensions", `"extensions":[]`, `"extensions":null`},
		{"duplicate property", `"productTarget":"1.0"`, `"productTarget":"2.0","productTarget":"1.0"`},
		{"missing modern targets", modern, strings.Replace(modern, ","+modernTargets, "", 1)},
		{"empty targets", legacyTargets, `"targets":[]`},
		{"missing modern target", modern, strings.Replace(modern, modernTargets, withoutLastTarget(matrix.Revisions[1].Targets), 1)},
		{"missing legacy target", legacy, strings.Replace(legacy, legacyTargets, withoutLastTarget(matrix.Revisions[0].Targets), 1)},
		{"duplicate target", legacyTargets, `"targets":[{"os":"windows","arch":"amd64"},{"os":"windows","arch":"amd64"}]`},
		{"unknown target field", `"os":"windows","arch":"amd64"`, `"os":"windows","arch":"amd64","extra":true`},
		{"missing architecture", `"os":"windows","arch":"amd64"`, `"os":"windows"`},
		{"unsupported platform", `"os":"windows","arch":"amd64"`, `"os":"freebsd","arch":"amd64"`},
		{"unsupported architecture", `"os":"windows","arch":"amd64"`, `"os":"windows","arch":"386"`},
		{"missing profiles", profiles, ""},
		{"unqualified profile", profiles, `,"effectiveProfiles":["read","write","extra"]`},
		{"missing profile", profiles, `,"effectiveProfiles":["read"]`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mutated := strings.Replace(valid, tc.old, tc.replacement, 1)
			if mutated == valid {
				t.Fatal("fixture mutation had no effect")
			}
			if err := validateProtocolMatrix([]byte(mutated)); err == nil {
				t.Fatal("unsupported matrix was accepted")
			}
		})
	}
	for name, data := range map[string][]byte{
		"invalid UTF-8":      append([]byte(valid), 0xff),
		"null revisions":     []byte(`{"schemaVersion":"flashgate-mcp-protocol-matrix/v2","productTarget":"1.0","revisions":null}`),
		"trailing JSON":      []byte(valid + ` {}`),
		"duplicate revision": []byte(strings.Replace(valid, `}]}`, `},{"protocolVersion":"2025-11-25","opening":"initialize","unsupportedVersionBehavior":"respond-with-supported-revision","extensions":[],"transports":["stdio"]}]}`, 1)),
		"extra revision":     []byte(strings.Replace(valid, `}]}`, `},{"protocolVersion":"2027-01-01","opening":"server/discover","unsupportedVersionBehavior":"error","extensions":[],"transports":["stdio"]}]}`, 1)),
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateProtocolMatrix(data); err == nil {
				t.Fatal("unsupported matrix was accepted")
			}
		})
	}
}
