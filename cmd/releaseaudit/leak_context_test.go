package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func testLeakContext() leakContext {
	value := leakContext{
		Schema: leakContextSchema,
		Windows: &leakHost{
			User: "zo", Host: "orbit-box", Home: `Q:\Profiles\Zoë 使用者`,
			Repository: `R:\Checkout Area\Repo`, Git: `R:\Checkout Area\Repo\.git`,
			Task: `R:\Task Work\BL-Test`, Work: `R:\Task Work\BL-Test\run`,
			Temporary: `Q:\Local Temp`, Output: `R:\Task Work\BL-Test\output`,
			Additional: []string{`T:\Sync Area\Team`, `R:\Extra, [draft]\雪📁`, `r:/cHECKOUT aREA/REPO`},
		},
		Linux: &leakHost{
			User: "li", Host: "native-unique-example", Home: "/profiles/Local Home",
			Repository: "/opt/Checkouts/Répo", Git: "/opt/Checkouts/Répo/.git",
			Task: "/validation/Task", Work: "/validation/Task/run",
			Temporary: "/scratch/Linux Temp", Output: "/validation/Task/output",
		},
		WSLDrives: map[string]string{"q": "/mnt/q", "r": "/windows/r", "t": "/mnt/t"},
	}
	if !value.Windows.normalizePaths(true) || !value.Linux.normalizePaths(false) {
		panic("invalid synthetic fixture paths")
	}
	return value
}

func writeLeakFixture(t *testing.T, name string, contents []byte) {
	t.Helper()
	if err := os.WriteFile(name, contents, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHostContextFileScans(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	contextFile := filepath.Join(root, "context.json")
	context := testLeakContext()
	context.Windows.Host = "box"
	if err := writeJSON(contextFile, context); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, input, rule string
		wide, odd         bool
	}{
		{name: "clean", input: "root zo liquid box /opt/checkouts/répo Q:/Profiles/Another"},
		{name: "profile", input: `Q:\Profiles\Zoë 使用者\sub`, rule: "windows-host-path"},
		{name: "slash and case", input: "q:/pRoFiLeS/ZOË 使用者", rule: "windows-host-path"},
		{name: "mixed and escaped", input: `r:/CHECKOUT AREA\\Repo\payload`, rule: "windows-host-path"},
		{name: "windows concatenated", input: `nextR:/Checkout Area/Repoend`, rule: "windows-host-path"},
		{name: "windows concatenated wide", input: `nextQ:\Profiles\Zoë 使用者end`, wide: true, odd: true, rule: "windows-host-path"},
		{name: "remapped drive", input: "/windows/R/Checkout Area/Repo/bin", rule: "wsl-host-path"},
		{name: "wsl concatenated wide", input: "next/windows/R/Checkout Area/Repoend", wide: true, rule: "wsl-host-path"},
		{name: "wsl concatenated", input: "next/windows/R/Checkout Area/Repoend", rule: "wsl-host-path"},
		{name: "not the configured mount", input: "/mnt/r/Checkout Area/Repo/bin"},
		{name: "native exact", input: "/opt/Checkouts/Répo/file", rule: "linux-host-path"},
		{name: "native concatenated", input: "next/opt/Checkouts/Répoend", rule: "linux-host-path"},
		{name: "native concatenated wide", input: "next/opt/Checkouts/Répoend", wide: true, rule: "linux-host-path"},
		{name: "native case", input: "/opt/Checkouts/répo/file"},
		{name: "sync root", input: "T:/Sync Area/Team/file", rule: "windows-host-path"},
		{name: "other sync account", input: "OneDrive - Example Fixture", rule: "windows-sync-directory"},
		{name: "optional path wide aligned", input: `R:\Extra, [draft]\雪📁\file`, wide: true, rule: "windows-host-path"},
		{name: "optional path wide unaligned", input: `R:\Extra, [draft]\雪📁\file`, wide: true, odd: true, rule: "windows-host-path"},
		{name: "short user", input: "user=ZO", rule: "windows-host-user"},
		{name: "short linux user", input: "user:li", rule: "linux-host-user"},
		{name: "linux user case", input: "user:LI"},
		{name: "identity token boundary", input: "builduser=zo owner=zoom host=boxes"},
		{name: "quoted user key", input: `{"User":"ZO"}`, rule: "windows-host-user"},
		{name: "quoted linux user key", input: `{"owner": "li"}`, rule: "linux-host-user"},
		{name: "quoted linux user case", input: `{"username":"LI"}`},
		{name: "short host key", input: `{"hostname":"BOX"}`, rule: "windows-host-name"},
		{name: "short host key wide", input: `{"computername": "box"}`, wide: true, odd: true, rule: "windows-host-name"},
		{name: "similar keys are clean", input: `{"builduser":"zo","remote.host":"box","display":"box","user":"zoom","hostname":"boxes"}`},
		{name: "windows host", input: `\\BOX\share`, rule: "windows-host-name"},
		{name: "linux host", input: "li@NATIVE-UNIQUE-EXAMPLE", rule: "linux-host-name"},
		{name: "standalone hostname", input: "native-unique-example", rule: "linux-host-name"},
		{name: "standalone hostname wide", input: "NATIVE-UNIQUE-EXAMPLE", wide: true, odd: true, rule: "linux-host-name"},
		{name: "hostname substrings alone are clean", input: "pre-native-unique-example-end"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			input := filepath.Join(dir, "payload.bin")
			reportPath := filepath.Join(dir, "leak.json")
			data := append([]byte{0xff, 0, 0}, []byte(test.input)...)
			if test.wide {
				data = []byte{0, 0}
				if test.odd {
					data = append(data, 0)
				}
				for _, unit := range utf16.Encode([]rune(test.input)) {
					data = binary.LittleEndian.AppendUint16(data, unit)
				}
			}
			writeLeakFixture(t, input, data)
			err := runScanFile([]string{"--file", input, "--report", reportPath, "--host-context", contextFile})
			var report leakReport
			readJSONFixture(t, reportPath, &report)
			if test.rule == "" {
				if err != nil || report.Status != "PASS" || report.ScannedEntries != 1 {
					t.Fatalf("clean file not admitted: %v, %+v", err, report)
				}
				return
			}
			if err == nil || report.Status != "FAIL" || !slices.Contains(report.Findings, leakFinding{
				Rule: test.rule, Source: "payload.bin",
			}) || len(report.Errors) != 0 {
				t.Fatalf("missing intended finding: %v, %+v", err, report)
			}
			reportBytes, readErr := os.ReadFile(reportPath)
			if readErr != nil || bytes.Contains(reportBytes, []byte(test.input)) {
				t.Fatal("private input appeared in the leak report")
			}
		})
	}
}

func TestHostContextArchiveAndChecksumScans(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	context := testLeakContext()
	context.Windows = &leakHost{
		User: "next", Host: "next-box", Home: `D:\Users\Second Profile`,
		Repository: `D:\Custom\Source`, Git: `D:\Custom\Source\.git`,
		Task: `D:\Scratch\Q`, Work: `D:\Scratch\Q\run`,
		Temporary: `D:\Scratch\Tmp`, Output: `D:\Scratch\Q\output`,
	}
	if !context.Windows.normalizePaths(true) {
		t.Fatal("invalid synthetic fixture paths")
	}
	context.WSLDrives = map[string]string{"d": "/mnt/d"}
	contextFile := filepath.Join(root, "context.json")
	if err := writeJSON(contextFile, context); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, member, sum, rule, source string
	}{
		{name: "clean with optional roots absent", member: "binary", sum: "checksum"},
		{name: "archive payload", member: `prefixD:\Custom\Sourceend`, sum: "checksum", rule: "windows-host-path", source: "root/flashgate-mcp"},
		{name: "checksum contents", member: "binary", sum: "prefix/mnt/d/Custom/Sourceend", rule: "wsl-host-path", source: "artifact.sha256"},
		{name: "standalone hostname in archive", member: "native-unique-example", sum: "checksum", rule: "linux-host-name", source: "root/flashgate-mcp"},
		{name: "native path in checksum", member: "binary", sum: "prefix/opt/Checkouts/Répoend", rule: "linux-host-path", source: "artifact.sha256"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			archive, sum, result := filepath.Join(dir, "release.zip"), filepath.Join(dir, "artifact.sha256"), filepath.Join(dir, "scan.json")
			writeZIPFixture(t, archive, []byte(test.member))
			writeLeakFixture(t, sum, []byte(test.sum))
			err := runScan([]string{"--artifact", archive, "--checksum", sum, "--report", result, "--host-context", contextFile})
			var report leakReport
			readJSONFixture(t, result, &report)
			if test.rule == "" {
				if err != nil || report.Status != "PASS" || report.ScannedEntries != 2 {
					t.Fatalf("clean archive not admitted: %v, %+v", err, report)
				}
			} else if err == nil || report.Status != "FAIL" || !slices.Contains(report.Findings, leakFinding{
				Rule: test.rule, Source: test.source,
			}) || len(report.Errors) != 0 {
				t.Fatalf("missing intended finding: %v, %+v", err, report)
			}
		})
	}
}

func TestHostScanPlatformAdmission(t *testing.T) {
	assertAdmission := func(t *testing.T, wsl bool) {
		t.Helper()
		for _, shape := range []struct {
			name           string
			windows, linux bool
			pass           bool
		}{
			{name: "legacy", pass: true},
			{name: "windows", windows: true, pass: runtime.GOOS == "windows"},
			{name: "linux", linux: true, pass: runtime.GOOS == "linux" && !wsl},
			{name: "combined", windows: true, linux: true, pass: true},
		} {
			t.Run(shape.name, func(t *testing.T) {
				root := t.TempDir()
				var contextArguments []string
				if shape.windows || shape.linux {
					context := testLeakContext()
					if !shape.windows {
						context.Windows = nil
					}
					if !shape.linux {
						context.Linux = nil
					}
					if !shape.windows || !shape.linux {
						context.WSLDrives = nil
					}
					if !context.valid() {
						t.Fatal("platform fixture is not a valid transport shape")
					}
					contextPath := filepath.Join(root, "context.json")
					if err := writeJSON(contextPath, context); err != nil {
						t.Fatal(err)
					}
					contextArguments = []string{"--host-context", contextPath}
				}
				file, archive, checksum := filepath.Join(root, "file.bin"), filepath.Join(root, "release.zip"), filepath.Join(root, "sum")
				writeLeakFixture(t, file, []byte("clean data"))
				writeLeakFixture(t, checksum, []byte("clean data"))
				writeZIPFixture(t, archive, []byte("clean data"))
				for _, command := range []struct {
					name string
					run  func([]string) error
					args []string
				}{
					{"scan-file", runScanFile, []string{"--file", file}},
					{"scan", runScan, []string{"--artifact", archive, "--checksum", checksum}},
				} {
					report := filepath.Join(root, command.name+".json")
					args := append(command.args, "--report", report)
					err := command.run(append(args, contextArguments...))
					if shape.pass {
						var result leakReport
						readJSONFixture(t, report, &result)
						if err != nil || result.Status != "PASS" {
							t.Fatalf("%s did not admit the correct platform: %v, %+v", command.name, err, result)
						}
					} else {
						if err != errLeakContext {
							t.Fatalf("%s did not reject the platform mismatch: %v", command.name, err)
						}
						if _, err := os.Stat(report); !os.IsNotExist(err) {
							t.Fatalf("%s produced evidence for an inadmissible context", command.name)
						}
					}
				}
			})
		}
	}
	if runtime.GOOS == "windows" {
		assertAdmission(t, false)
		return
	}
	if runtime.GOOS != "linux" {
		t.Skip("structured host context supports Windows and Linux")
	}
	wsl, err := isWSL()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("current_linux", func(t *testing.T) { assertAdmission(t, wsl) })
	t.Run("wsl", func(t *testing.T) {
		t.Setenv("WSL_DISTRO_NAME", "test-distribution")
		assertAdmission(t, true)
	})
}

func TestWindowsAccountWithSpacesAndUnicode(t *testing.T) {
	t.Parallel()
	context := testLeakContext()
	context.Windows.User, context.Windows.Host = "Exämple 使用者", "box"
	root := t.TempDir()
	contextPath, reportPath := filepath.Join(root, "context.json"), filepath.Join(root, "scan.json")
	if err := writeJSON(contextPath, context); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(root, "account.bin")
	private := "EXÄMPLE 使用者"
	writeLeakFixture(t, artifact, []byte("owner='"+private+"'"))
	if err := runScanFile([]string{"--file", artifact, "--report", reportPath, "--host-context", contextPath}); err == nil {
		t.Fatal("Windows account leak passed")
	}
	var report leakReport
	readJSONFixture(t, reportPath, &report)
	if !slices.Contains(report.Findings, leakFinding{Rule: "windows-host-user", Source: "account.bin"}) {
		t.Fatal("Windows account rule did not find the leak")
	}
	raw, err := os.ReadFile(reportPath)
	if err != nil || bytes.Contains(raw, []byte(private)) {
		t.Fatal("Windows account appeared in the public scan report")
	}
	cleanReport := filepath.Join(root, "clean.json")
	writeLeakFixture(t, artifact, []byte(private+" outside an identity field, standalone box"))
	if err := runScanFile([]string{"--file", artifact, "--report", cleanReport, "--host-context", contextPath}); err != nil {
		t.Fatal("unqualified username or short hostname produced a finding")
	}
	for _, invalid := range []string{"", " . ", "end.", "Invalid/A", "Name@host", "bad\tname", "bad\x00name", "bad\ufffdname", strings.Repeat("ä", 128)} {
		context.Windows.User = invalid
		if context.valid() {
			t.Fatal("invalid Windows account admitted")
		}
	}
}

func TestInvalidHostContextFailsClosed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	input := filepath.Join(dir, "clean.bin")
	writeLeakFixture(t, input, []byte("clean"))
	for _, test := range []struct {
		name  string
		bytes []byte
	}{
		{name: "absent"},
		{name: "empty", bytes: []byte{}},
		{name: "malformed", bytes: []byte(`{"schema":`)},
		{name: "oversized", bytes: bytes.Repeat([]byte(" "), maximumContextBytes+1)},
		{name: "unknown", bytes: []byte(`{"schema":"flashgate-host-leak-context/v1","unexpected":true}`)},
		{name: "duplicate", bytes: []byte(`{"schema":"untrusted","schema":"flashgate-host-leak-context/v1"}`)},
		{name: "invalid UTF-8", bytes: []byte{0xff}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			contextPath, report := filepath.Join(root, "private-context.json"), filepath.Join(root, "scan.json")
			if test.bytes != nil {
				writeLeakFixture(t, contextPath, test.bytes)
			}
			err := runScanFile([]string{"--file", input, "--report", report, "--host-context", contextPath})
			if err != errLeakContext {
				t.Fatalf("expected the redacted context error, got %v", err)
			}
			if _, err := os.Stat(report); !os.IsNotExist(err) {
				t.Fatal("invalid context produced scan evidence")
			}
		})
	}
	if err := runScanFile([]string{"--file", input, "--report", filepath.Join(dir, "empty-flag.json"), "--host-context="}); err != errLeakContext {
		t.Fatalf("empty context option silently disabled checks: %v", err)
	}
}

func TestHostContextValidationAndDeduplication(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "x", `Q:\`, `Q:\A\..\B`, `Q:\bad*value`, "Q:/a\nb", `\\host\share`, "Q:/" + strings.Repeat("x", maximumMarkerBytes)} {
		context := testLeakContext()
		context.Windows.Home = bad
		if context.valid() {
			t.Fatalf("invalid host path passed: %q", bad)
		}
	}
	for _, bad := range []string{"", " ", "a b", "-a", "\n"} {
		context := testLeakContext()
		context.Linux.User = bad
		if context.valid() {
			t.Fatalf("invalid identity passed: %q", bad)
		}
	}
	context := testLeakContext()
	one := pathAlternatives(context.Windows.paths(), true, nil)
	slices.Reverse(context.Windows.Additional)
	context.Windows.Additional = append(context.Windows.Additional, context.Windows.Repository)
	two := pathAlternatives(context.Windows.paths(), true, nil)
	if one != two {
		t.Fatal("marker pattern changed on reordering or repetition")
	}
	delete(context.WSLDrives, "r")
	if context.valid() {
		t.Fatal("partial drive mapping passed")
	}
}

func TestWSLContextRequiresWindowsTransport(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("WSL collection uses the Linux releaseaudit build")
	}
	t.Setenv("WSL_DISTRO_NAME", "test-distribution")
	root := t.TempDir()
	report := filepath.Join(root, "context.json")
	args := []string{"--report", report, "--repo", root, "--git-dir", root,
		"--task-root", root, "--work-root", root, "--output-root", root}
	for _, transport := range [][]string{nil, {"--windows-context", filepath.Join(root, "missing.json")}} {
		if err := runLeakContext(append(slices.Clone(args), transport...)); err != errLeakContext {
			t.Fatalf("required transport failure was not enforced: %v", err)
		}
		if _, err := os.Stat(report); !os.IsNotExist(err) {
			t.Fatal("missing Windows transport produced context evidence")
		}
	}
}

func TestScanReadFailureAndReportRedaction(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	contextPath, result := filepath.Join(root, "context.json"), filepath.Join(root, "scan.json")
	if err := writeJSON(contextPath, testLeakContext()); err != nil {
		t.Fatal(err)
	}
	privateName := "owner=zo"
	if err := runScanFile([]string{"--file", filepath.Join(root, privateName), "--report", result, "--host-context", contextPath}); err == nil {
		t.Fatal("missing input reported success")
	}
	var report leakReport
	readJSONFixture(t, result, &report)
	if report.Status != "FAIL" || report.ScannedEntries != 0 || len(report.Errors) != 1 ||
		report.Artifact != "[redacted]" || strings.Contains(report.Errors[0], privateName) {
		t.Fatalf("read failure was not reported safely: %+v", report)
	}
}
