package main

import "testing"

func TestSkillManagementNativeBoundaries(t *testing.T) {
	const windows = "internal/agentskill/native_windows.go"
	const linux = "internal/agentskill/native_linux.go"
	for _, row := range []struct {
		name, path, target, declaration string
		admitted                        bool
	}{
		{"owned file", windows, "windows/amd64", `var x = syscall.NewLazyDLL("advapi32.dll").NewProc("GetSecurityInfo")`, true},
		{"ACL entry", windows, "windows/arm64", `var x = syscall.NewLazyDLL("advapi32.dll").NewProc("GetAce")`, true},
		{"ordinary directory open", windows, "windows/amd64", `var x = syscall.NewLazyDLL("ntdll.dll").NewProc("NtOpenFile")`, true},
		{"native status translation", windows, "windows/arm64", `var x = syscall.NewLazyDLL("ntdll.dll").NewProc("RtlNtStatusToDosError")`, true},
		{"native security write", windows, "windows/amd64", `var x = syscall.NewLazyDLL("ntdll.dll").NewProc("NtSetSecurityObject")`, false},
		{"other procedure", windows, "windows/amd64", `var x = syscall.NewLazyDLL("advapi32.dll").NewProc("SetSecurityInfo")`, false},
		{"other library", windows, "windows/amd64", `var x = syscall.NewLazyDLL("other.dll").NewProc("GetAce")`, false},
		{"other path", "internal/agentskill/other_windows.go", "windows/amd64", `var x = syscall.NewLazyDLL("advapi32.dll").NewProc("GetAce")`, false},
		{"amd64 rename", linux, "linux/amd64", `func moveAbsent(){ syscall.Syscall6(316, 0, 0, 0, 0, 1, 0) }`, true},
		{"arm64 rename", linux, "linux/arm64", `func moveAbsent(){ syscall.Syscall6(276, 0, 0, 0, 0, 1, 0) }`, true},
		{"replace flag", linux, "linux/amd64", `func moveAbsent(){ syscall.Syscall6(316, 0, 0, 0, 0, 0, 0) }`, false},
		{"unbound caller", linux, "linux/amd64", `func other(){ syscall.Syscall6(316, 0, 0, 0, 0, 1, 0) }`, false},
		{"unbound operation", linux, "linux/amd64", `func moveAbsent(){ syscall.Syscall6(17, 0, 0, 0, 0, 1, 0) }`, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			source := "package fixture\nimport \"syscall\"\n" + row.declaration
			findings := inspectRuntimeSource(row.path, row.target, []byte(source))
			if (len(findings) == 0) != row.admitted {
				t.Fatalf("admitted = %t, findings = %+v", row.admitted, findings)
			}
		})
	}
}
