package benchmark

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const smallFileContent = "FlashGate benchmark text.\n"

type corpus struct {
	root string
}

func createCorpus(files map[string]string) (_ corpus, err error) {
	root, err := os.MkdirTemp("", "flashgate-benchmark-")
	if err != nil {
		return corpus{}, fmt.Errorf("create benchmark corpus: %w", err)
	}
	created := false
	defer func() {
		if !created {
			_ = os.RemoveAll(root)
		}
	}()
	root, err = filepath.Abs(root)
	if err != nil {
		return corpus{}, fmt.Errorf("normalize benchmark corpus path: %w", err)
	}
	root = filepath.Clean(root)

	directories := []string{"small-dir", "large-dir", "path-checks", "read-files"}
	for _, relative := range directories {
		if err := os.Mkdir(filepath.Join(root, relative), 0o700); err != nil {
			return corpus{}, fmt.Errorf("create corpus directory: %w", err)
		}
	}

	for relative, content := range files {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(relative)), []byte(content), 0o600); err != nil {
			return corpus{}, fmt.Errorf("write corpus file: %w", err)
		}
	}

	created = true
	return corpus{root: root}, nil
}

type referenceCorpus struct {
	Version        string `json:"version"`
	SmallFile      string `json:"small_file"`
	LargeFileBytes int    `json:"large_file_bytes"`
	LargeEntries   int    `json:"large_directory_entries"`
	RepeatedCalls  int    `json:"repeated_calls"`
}

func referenceFiles(contract referenceCorpus) map[string]string {
	files := map[string]string{
		"existing.txt":    contract.SmallFile,
		"small.txt":       contract.SmallFile,
		"text-64kib.txt":  strings.Repeat("x", contract.LargeFileBytes),
		"small-dir/a.txt": "a",
		"small-dir/b.txt": "bb",
		"small-dir/c.txt": "ccc",
	}
	for index := 0; index < contract.LargeEntries; index++ {
		files[fmt.Sprintf("large-dir/entry-%04d.txt", index)] = strings.Repeat("x", index%17)
	}
	for index := 0; index < contract.RepeatedCalls; index++ {
		name := fmt.Sprintf("entry-%02d.txt", index)
		files["path-checks/"+name] = string(rune('0' + index))
		files["read-files/"+name] = fmt.Sprintf("FlashGate benchmark %05d\n", index)
	}
	return files
}

func (c corpus) remove() error {
	return os.RemoveAll(c.root)
}

func corpusIdentity(files map[string]string) string {
	var evidence strings.Builder
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintln(&evidence, name, digestBytes([]byte(files[name])))
	}
	return digestBytes([]byte(evidence.String()))
}

func (c corpus) verifyReadOnly(files map[string]string) (string, error) {
	root, err := os.OpenRoot(c.root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	dirs := map[string]bool{"small-dir": true, "large-dir": true, "path-checks": true, "read-files": true}
	observed := make(map[string]string, len(files))
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == "." {
			return nil
		}
		if entry.IsDir() {
			if !dirs[name] {
				return fmt.Errorf("unexpected native benchmark directory %s", name)
			}
			delete(dirs, name)
			return nil
		}
		expected, ok := files[name]
		if !ok || !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected native benchmark entry %s", name)
		}
		content, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		if string(content) != expected {
			return fmt.Errorf("native benchmark fixture changed at %s", name)
		}
		observed[name] = string(content)
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(dirs) != 0 || len(observed) != len(files) {
		return "", fmt.Errorf("native benchmark fixture is incomplete")
	}
	return corpusIdentity(observed), nil
}
