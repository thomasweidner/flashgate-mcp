package config

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxRootTitleBytes = 128

func (id RootID) Valid() bool { return validConfigID(string(id)) }

func validRootTitle(title string) bool {
	if title == "" || len(title) > MaxRootTitleBytes || !utf8.ValidString(title) || strings.TrimSpace(title) != title {
		return false
	}
	for _, char := range title {
		if !unicode.IsPrint(char) {
			return false
		}
	}
	return true
}

// RootDisclosure identifies the specific effective fields used by an operation.
// Only fields with a public projection can contribute to discovery.
type RootDisclosure uint16

const (
	RootMaxFileSize RootDisclosure = 1 << iota
	RootMaxWriteSize
	RootMaxScanSize
	RootMaxResultSize
	RootMaxListEntries
	RootMaxDeleteEntries
	RootFileTypes
	RootFollowSymlinks

	RootLimitFields  = RootMaxFileSize | RootMaxWriteSize | RootMaxScanSize | RootMaxResultSize | RootMaxListEntries | RootMaxDeleteEntries
	RootPublicFields = RootLimitFields | RootFileTypes | RootFollowSymlinks
)
