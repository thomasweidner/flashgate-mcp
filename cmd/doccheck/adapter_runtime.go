package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type runtimeTarget struct {
	os   string
	arch string
}

type runtimePackage struct {
	Dir        string
	Name       string
	DepOnly    bool
	Standard   bool
	Incomplete bool
	GoFiles    []string
	SFiles     []string
}

// Match the four CGO-free release configurations. Product roles currently
// share one entry point. Development and test entry points are outside it.
func checkRuntime(root string) []finding {
	var findings []finding
	for _, target := range []runtimeTarget{
		{"windows", "amd64"}, {"windows", "arm64"},
		{"linux", "amd64"}, {"linux", "arm64"},
	} {
		findings = append(findings, checkRuntimeTarget(root, target)...)
	}
	return findings
}

func checkRuntimeTarget(root string, target runtimeTarget) []finding {
	label := target.os + "/" + target.arch
	graphFailure := finding{Rule: "RUNTIME_GRAPH", Detail: label + ": cannot resolve a complete product dependency graph."}
	root, err := filepath.Abs(root)
	if err != nil {
		return []finding{graphFailure}
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return []finding{graphFailure}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "list", "-mod=vendor", "-deps",
		"-json=Dir,Name,DepOnly,Standard,Incomplete,GoFiles,SFiles", "./cmd/server")
	command.Dir = root
	command.Env = append(command.Environ(),
		"GOOS="+target.os, "GOARCH="+target.arch, "CGO_ENABLED=0",
		"GOAMD64=v1", "GOARM64=v8.0", "GOEXPERIMENT=", "GOFLAGS=",
		"GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off")
	output := limitBuffer{limit: 8 * 1024 * 1024}
	command.Stdout = &output
	command.Stderr = io.Discard
	command.WaitDelay = time.Second
	if err := command.Run(); err != nil {
		return []finding{graphFailure}
	}

	var findings []finding
	mainPackages := 0
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	for {
		var pkg runtimePackage
		err := decoder.Decode(&pkg)
		if err == io.EOF {
			break
		}
		if err != nil || pkg.Incomplete {
			return []finding{graphFailure}
		}
		if !pkg.DepOnly && pkg.Name == "main" {
			mainPackages++
		}
		if pkg.Standard {
			continue
		}
		if len(pkg.SFiles) != 0 {
			findings = append(findings, finding{Rule: "RUNTIME_SOURCE", Detail: label + ": product assembly needs a reviewed boundary."})
		}
		for _, file := range pkg.GoFiles {
			findings = append(findings, inspectRuntimeFile(root, filepath.Join(pkg.Dir, file), label)...)
		}
	}
	if mainPackages != 1 {
		return []finding{graphFailure}
	}
	return findings
}

func inspectRuntimeFile(root, file, target string) []finding {
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		return []finding{{Rule: "RUNTIME_SOURCE", Detail: target + ": cannot resolve product source."}}
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return []finding{{Rule: "RUNTIME_SOURCE", Detail: target + ": product source resolves outside the checkout."}}
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return []finding{{Path: filepath.ToSlash(rel), Rule: "RUNTIME_SOURCE", Detail: target + ": product source is not a regular file."}}
	}
	data, err := readDocument(resolved)
	if err != nil {
		return []finding{{Path: filepath.ToSlash(rel), Rule: "RUNTIME_SOURCE", Detail: target + ": cannot read product source."}}
	}
	return inspectRuntimeSource(filepath.ToSlash(rel), target, data)
}

func inspectRuntimeSource(name, target string, source []byte) []finding {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, name, source, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return []finding{{Path: name, Rule: "RUNTIME_SOURCE", Detail: target + ": cannot parse product source."}}
	}
	var findings []finding
	add := func(pos token.Pos, detail string) {
		findings = append(findings, finding{
			Path: name, Line: files.Position(pos).Line, Rule: "RUNTIME_LAUNCH",
			Detail: target + ": " + detail,
		})
	}
	imports := map[string]string{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			add(spec.Pos(), "Cannot resolve product import.")
			continue
		}
		switch importPath {
		case "os/exec", "golang.org/x/sys/execabs", "plugin", "C":
			add(spec.Pos(), "Product import requires a reviewed execution or loading boundary: "+importPath)
		case "os", "syscall", "golang.org/x/sys/unix", "golang.org/x/sys/windows":
			qualifier := path.Base(importPath)
			if spec.Name != nil {
				qualifier = spec.Name.Name
			}
			if qualifier == "." {
				add(spec.Pos(), "Dot import hides sensitive API use: "+importPath)
			} else {
				imports[qualifier] = importPath
			}
		}
	}
	systemDLLCalls := map[*ast.SelectorExpr]bool{}
	if strings.HasPrefix(target, "windows/") {
		// Admit fixed, reviewed Windows storage or protection procedures.
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || method.Sel.Name != "NewProc" {
				return true
			}
			library, ok := method.X.(*ast.CallExpr)
			procedure, literal := call.Args[0].(*ast.BasicLit)
			if !ok || len(library.Args) != 1 || !literal || procedure.Kind != token.STRING {
				return true
			}
			selector, ok := library.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "NewLazyDLL" {
				return true
			}
			qualifier, ok := selector.X.(*ast.Ident)
			value, literal := library.Args[0].(*ast.BasicLit)
			if ok && imports[qualifier.Name] == "syscall" && literal && value.Kind == token.STRING &&
				allowedSystemProcedure(name, value.Value, procedure.Value) {
				systemDLLCalls[selector] = true
			}
			return true
		})
	}
	const linuxOpen = "internal/security/local_open_linux.go"
	const linuxEffects = "internal/fs/native_linux.go"
	const skillEffects = "internal/agentskill/native_linux.go"
	if (name == linuxOpen || name == linuxEffects || name == skillEffects) && (target == "linux/amd64" || target == "linux/arm64") {
		// BL-107 needs openat2's NO_XDEV/NO_SYMLINKS and parent-relative
		// unlinkat. Permit only direct calls with their fixed operation IDs
		// in the exact implementation functions, never a syscall function value.
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				qualifier, ok := selector.X.(*ast.Ident)
				if !ok || imports[qualifier.Name] != "syscall" || len(call.Args) == 0 {
					return true
				}
				if name == linuxOpen && fn.Recv == nil && fn.Name.Name == "OpenLocalAt" && selector.Sel.Name == "Syscall6" && len(call.Args) == 7 {
					id, ok := call.Args[0].(*ast.BasicLit)
					if ok && id.Kind == token.INT && id.Value == "437" {
						systemDLLCalls[selector] = true
					}
				}
				if name == skillEffects && fn.Recv == nil && fn.Name.Name == "moveAbsent" && selector.Sel.Name == "Syscall6" && len(call.Args) == 7 {
					id, number := call.Args[0].(*ast.BasicLit)
					flags, fixed := call.Args[5].(*ast.BasicLit)
					unused, zero := call.Args[6].(*ast.BasicLit)
					if number && fixed && zero && id.Kind == token.INT && flags.Kind == token.INT &&
						unused.Kind == token.INT && (id.Value == "316" || id.Value == "276") &&
						flags.Value == "1" && unused.Value == "0" {
						systemDLLCalls[selector] = true
					}
				}
				if name == linuxEffects && fn.Recv == nil && fn.Name.Name == "nativeExclusionDirectory" && selector.Sel.Name == "Syscall" && len(call.Args) == 4 {
					id, ok := call.Args[0].(*ast.SelectorExpr)
					request, fixed := call.Args[2].(*ast.BasicLit)
					if ok && fixed && id.Sel.Name == "SYS_IOCTL" && request.Kind == token.INT && request.Value == "0x80086601" {
						q, ok := id.X.(*ast.Ident)
						if ok && imports[q.Name] == "syscall" {
							systemDLLCalls[selector] = true
						}
					}
				}
				if name == linuxEffects && fn.Recv != nil && fn.Name.Name == "remove" && selector.Sel.Name == "Syscall" && len(call.Args) == 4 {
					id, ok := call.Args[0].(*ast.SelectorExpr)
					if ok {
						q, ok := id.X.(*ast.Ident)
						if ok && imports[q.Name] == "syscall" && id.Sel.Name == "SYS_UNLINKAT" {
							systemDLLCalls[selector] = true
						}
					}
				}
				return true
			})
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		qualifier, ok := selector.X.(*ast.Ident)
		if !ok {
			return true
		}
		importPath := imports[qualifier.Name]
		if sensitiveRuntimeAPI(importPath, selector.Sel.Name) && !systemDLLCalls[selector] {
			add(selector.Pos(), fmt.Sprintf("Product API requires a reviewed execution or loading boundary: %s.%s", importPath, selector.Sel.Name))
		}
		return true
	})
	for _, group := range file.Comments {
		for _, comment := range group.List {
			fields := strings.Fields(comment.Text)
			if len(fields) != 0 && fields[0] == "//go:linkname" {
				add(comment.Pos(), "Linker alias can bypass the reviewed source boundary.")
			}
		}
	}
	return findings
}

func allowedSystemProcedure(name, library, procedure string) bool {
	switch name {
	case "internal/config/source_windows.go":
		return library == `"advapi32.dll"` && procedure == `"GetSecurityInfo"` ||
			library == `"kernel32.dll"` && (procedure == `"GetFinalPathNameByHandleW"` || procedure == `"GetDriveTypeW"`)
	case "internal/security/policy_windows.go":
		return library == `"kernel32.dll"` && (procedure == `"GetFileInformationByHandleEx"` ||
			procedure == `"GetFinalPathNameByHandleW"` || procedure == `"GetVolumeInformationByHandleW"`)
	case "internal/audit/native_windows.go":
		return library == `"kernel32.dll"` && (procedure == `"LockFileEx"` || procedure == `"UnlockFileEx"` ||
			procedure == `"GetFinalPathNameByHandleW"`) || library == `"advapi32.dll"` &&
			(procedure == `"GetSecurityInfo"` || procedure == `"GetAce"` ||
				procedure == `"ConvertStringSecurityDescriptorToSecurityDescriptorW"`)
	case "internal/agentskill/native_windows.go":
		return library == `"advapi32.dll"` && (procedure == `"GetSecurityInfo"` || procedure == `"GetAce"`) ||
			library == `"ntdll.dll"` && (procedure == `"NtOpenFile"` || procedure == `"RtlNtStatusToDosError"`)
	}
	return false
}

func sensitiveRuntimeAPI(importPath, name string) bool {
	if importPath == "os" {
		return name == "StartProcess"
	}
	if importPath == "" {
		return false
	}
	switch name {
	case "Exec", "ForkExec", "StartProcess", "WinExec",
		"LoadLibrary", "LoadLibraryEx", "LoadDLL", "MustLoadDLL",
		"NewLazyDLL", "NewLazySystemDLL", "GetProcAddress":
		return true
	}
	for _, prefix := range []string{"CreateProcess", "ShellExecute", "Syscall", "RawSyscall"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
