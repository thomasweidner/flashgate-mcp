package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	leakContextSchema   = "flashgate-host-leak-context/v1"
	maximumContextBytes = 64 << 10
	maximumMarkerBytes  = 1024
	maximumExtraPaths   = 32
	maximumSyncPaths    = 3
)

type leakHost struct {
	User       string   `json:"user"`
	Host       string   `json:"host"`
	Home       string   `json:"home"`
	Repository string   `json:"repository"`
	Git        string   `json:"git"`
	Task       string   `json:"task"`
	Work       string   `json:"work"`
	Temporary  string   `json:"temporary"`
	Output     string   `json:"output"`
	Additional []string `json:"additional,omitempty"`
}

func (host leakHost) paths() []string {
	return append([]string{
		host.Home, host.Repository, host.Git, host.Task, host.Work, host.Temporary, host.Output,
	}, host.Additional...)
}

func (host *leakHost) normalizePaths(windows bool) bool {
	for _, field := range []*string{&host.Home, &host.Repository, &host.Git, &host.Task, &host.Work, &host.Temporary, &host.Output} {
		normalized, ok := cleanLeakPath(*field, windows)
		if !ok {
			return false
		}
		*field = normalized
	}
	for index, value := range host.Additional {
		normalized, ok := cleanLeakPath(value, windows)
		if !ok {
			return false
		}
		host.Additional[index] = normalized
	}
	return true
}

type leakContext struct {
	Schema    string            `json:"schema"`
	Windows   *leakHost         `json:"windows,omitempty"`
	Linux     *leakHost         `json:"linux,omitempty"`
	WSLDrives map[string]string `json:"wslDrives,omitempty"`
}

var (
	errLeakContext = errors.New("host leak context is missing, unreadable or invalid")
	identityMarker = regexp.MustCompile(`^[\pL\pN_][\pL\pM\pN_.-]{0,252}[$]?$`)
	drivePath      = regexp.MustCompile(`^[A-Za-z]:/`)
)

func readScanInput(name string, limit int64) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("scan input must be a bounded regular file")
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, errors.New("cannot open scan input")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(opened, info) {
		return nil, errors.New("scan input changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("cannot read bounded scan input")
	}
	return data, nil
}

func readLeakJSON(name string, target any) error {
	data, err := readScanInput(name, maximumContextBytes)
	if err != nil || !utf8.Valid(data) || strictCandidateBytes(data, target) != nil {
		return errLeakContext
	}
	return nil
}

func cleanLeakPath(value string, windows bool) (string, bool) {
	if value == "" || len(value) > maximumMarkerBytes || !utf8.ValidString(value) ||
		strings.TrimSpace(value) != value || strings.ContainsRune(value, unicode.ReplacementChar) ||
		strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", false
	}
	if windows {
		value = strings.ReplaceAll(value, `\`, "/")
		if !drivePath.MatchString(value) || strings.ContainsAny(value[3:], `<>:"|?*`) {
			return "", false
		}
	} else if !strings.HasPrefix(value, "/") {
		return "", false
	}
	value = strings.TrimRight(value, "/")
	if value == "" || (windows && len(value) <= 3) || path.Clean(value) != value {
		return "", false
	}
	if windows {
		for _, component := range strings.Split(value[3:], "/") {
			if strings.TrimRight(component, ". ") != component {
				return "", false
			}
		}
	} else {
		switch value {
		case "/home", "/mnt", "/media", "/usr", "/var", "/opt":
			return "", false
		}
	}
	return value, true
}

func validateLeakHost(host *leakHost, windows bool) bool {
	limit := maximumExtraPaths
	if windows {
		limit += maximumSyncPaths
	}
	if host == nil || !identityMarker.MatchString(host.Host) ||
		len(host.User) > 255 || len(host.Host) > 255 || len(host.Additional) > limit {
		return false
	}
	if windows {
		if !validWindowsAccount(host.User) {
			return false
		}
	} else if !identityMarker.MatchString(host.User) {
		return false
	}
	for _, value := range host.paths() {
		if normalized, ok := cleanLeakPath(value, windows); !ok || normalized != value {
			return false
		}
	}
	return true
}

func validWindowsAccount(name string) bool {
	if !utf8.ValidString(name) || strings.HasSuffix(name, ".") ||
		strings.ContainsAny(name, `"/\[]:;|=,+*?<>@`) {
		return false
	}
	hasName := false
	for _, character := range name {
		if !unicode.IsGraphic(character) || character == unicode.ReplacementChar {
			return false
		}
		hasName = hasName || (!unicode.IsSpace(character) && character != '.')
	}
	return hasName
}

func leakDrives(host *leakHost) map[string]string {
	drives := make(map[string]string)
	for _, value := range host.paths() {
		drives[strings.ToLower(value[:1])] = ""
	}
	return drives
}

func (value leakContext) valid() bool {
	if value.Schema != leakContextSchema || (value.Windows == nil && value.Linux == nil) ||
		(value.Windows != nil && !validateLeakHost(value.Windows, true)) ||
		(value.Linux != nil && !validateLeakHost(value.Linux, false)) {
		return false
	}
	if value.Windows == nil || value.Linux == nil {
		return len(value.WSLDrives) == 0
	}
	drives := leakDrives(value.Windows)
	if len(drives) != len(value.WSLDrives) {
		return false
	}
	seen := make(map[string]bool)
	for drive := range drives {
		mapped := value.WSLDrives[drive]
		root, ok := cleanLeakPath(mapped, false)
		if !ok || root != mapped || path.Base(root) != drive || seen[root] {
			return false
		}
		seen[root] = true
	}
	return true
}

func isWSL() (bool, error) {
	if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
		return true, nil
	}
	release, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return false, errors.New("cannot identify the native Linux host")
	}
	return strings.Contains(strings.ToLower(string(release)), "microsoft"), nil
}

func mapWSLDrives(windows *leakHost) (map[string]string, error) {
	drives := leakDrives(windows)
	for drive := range drives {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		output, err := exec.CommandContext(ctx, "wslpath", "-u", drive+`:\`).Output()
		cancel()
		if err != nil || len(output) > maximumMarkerBytes+2 || !utf8.Valid(output) {
			return nil, errors.New("required Windows drive mapping is unavailable")
		}
		mapped := strings.TrimSuffix(strings.TrimSuffix(string(output), "\n"), "\r")
		root, ok := cleanLeakPath(mapped, false)
		if !ok || path.Base(root) != drive {
			return nil, errors.New("required Windows drive mapping is invalid")
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return nil, errors.New("required Windows drive mapping is inaccessible")
		}
		drives[drive] = root
	}
	return drives, nil
}

func runLeakContext(arguments []string) error {
	flags := flag.NewFlagSet("leak-context", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	report := flags.String("report", "", "new private context file")
	windowsContext := flags.String("windows-context", "", "Windows context file supplied by the orchestrator")
	additional := flags.String("additional-paths", "", "optional JSON file containing an array of local directories")
	host := leakHost{}
	flags.StringVar(&host.Repository, "repo", "", "bound checkout")
	flags.StringVar(&host.Git, "git-dir", "", "bound Git directory")
	flags.StringVar(&host.Task, "task-root", "", "bound task root")
	flags.StringVar(&host.Work, "work-root", "", "bound work directory")
	flags.StringVar(&host.Output, "output-root", "", "bound output directory")
	if flags.Parse(arguments) != nil || flags.NArg() != 0 || *report == "" {
		return errors.New("invalid leak-context arguments")
	}
	account, err := user.Current()
	if err != nil {
		return errors.New("cannot resolve the current host account")
	}
	host.User, host.Home, host.Temporary = account.Username, account.HomeDir, os.TempDir()
	if host.Host, err = os.Hostname(); err != nil {
		return errors.New("cannot resolve the current host name")
	}
	if *additional != "" {
		if err := readLeakJSON(*additional, &host.Additional); err != nil ||
			host.Additional == nil || len(host.Additional) > maximumExtraPaths {
			return errLeakContext
		}
	}

	value := leakContext{Schema: leakContextSchema}
	switch runtime.GOOS {
	case "windows":
		if *windowsContext != "" {
			return errLeakContext
		}
		if index := strings.LastIndex(host.User, `\`); index >= 0 {
			host.User = host.User[index+1:]
		}
		for _, name := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
			if root := os.Getenv(name); root != "" {
				host.Additional = append(host.Additional, root)
			}
		}
		value.Windows = &host
	case "linux":
		value.Linux = &host
		wsl, err := isWSL()
		if err != nil {
			return err
		}
		if wsl || *windowsContext != "" {
			var windows leakContext
			if *windowsContext == "" || readLeakJSON(*windowsContext, &windows) != nil ||
				!windows.valid() || windows.Windows == nil || windows.Linux != nil {
				return errLeakContext
			}
			value.Windows = windows.Windows
			value.WSLDrives, err = mapWSLDrives(value.Windows)
			if err != nil {
				return err
			}
		}
	default:
		return errors.New("unsupported leak-context platform")
	}
	if !filepath.IsAbs(*report) || filepath.Dir(filepath.Clean(*report)) != filepath.Clean(host.Work) ||
		!host.normalizePaths(runtime.GOOS == "windows") || !value.valid() {
		return errLeakContext
	}
	if err := writeJSON(*report, value); err != nil {
		return errors.New("cannot create private host leak context")
	}
	return nil
}
