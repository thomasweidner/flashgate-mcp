// Package agentskill provides FlashGate's portable skill and offline management.
package agentskill

import (
	"archive/zip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"path"
)

const (
	Name           = "flashgate"
	entryName      = "SKILL.md"
	referenceDir   = "references"
	maxSkillFiles  = 64
	maxSkillFile   = 6000
	manifestName   = ".flashgate-install.json"
	manifestFormat = 1
)

//go:embed flashgate/SKILL.md flashgate/references/*.md
var embedded embed.FS

type member struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type bundle struct {
	files    []member
	identity string
	payloads map[string][]byte
}

func embeddedBundle() (bundle, error) {
	return loadBundle(embedded)
}

func loadBundle(source fs.FS) (bundle, error) {
	result := bundle{payloads: make(map[string][]byte)}
	err := fs.WalkDir(source, Name, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative := name[len(Name)+1:]
		if !validMember(relative) || len(result.files) >= maxSkillFiles {
			return fs.ErrInvalid
		}
		data, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		if len(data) == 0 || len(data) > maxSkillFile {
			return fs.ErrInvalid
		}
		result.files = append(result.files, member{relative, len(data), digest(data)})
		result.payloads[relative] = data
		return nil
	})
	if err != nil {
		return bundle{}, err
	}
	if len(result.files) < 2 || result.files[0].Path != entryName {
		return bundle{}, fs.ErrInvalid
	}
	result.identity = memberIdentity(result.files)
	return result, nil
}

func validMember(name string) bool {
	if name == entryName {
		return true
	}
	if path.Dir(name) != referenceDir || path.Ext(name) != ".md" {
		return false
	}
	base := path.Base(name)
	for _, char := range base[:len(base)-3] {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
			return false
		}
	}
	return len(base) > 3 && len(base) <= 68
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func memberIdentity(files []member) string {
	// Member names, lengths and digests have a fixed order and representation.
	data, _ := json.Marshal(files)
	return digest(data)
}

// Export writes a deterministic ZIP of the portable skill to output.
func Export(output io.Writer) error {
	source, err := embeddedBundle()
	if err != nil {
		return err
	}
	return writeBundleZIP(source, output)
}

func writeBundleZIP(source bundle, output io.Writer) error {
	archive := zip.NewWriter(output)
	for _, file := range source.files {
		name := path.Join(Name, file.Path)
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		if _, err := entry.Write(source.payloads[file.Path]); err != nil {
			return err
		}
	}
	return archive.Close()
}
