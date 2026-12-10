//go:build linux

package config

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/thomasweidner/flashgate-mcp/internal/security"
)

func TestLinuxMountProjection(t *testing.T) {
	const base = "10 9 8:1 / / rw - ext4 /dev/root rw\n"
	for _, test := range []struct {
		name, entries, source, root string
		rejected                    bool
	}{
		{"separate", "", "/home/operator/config.toml", "/home/operator/data", false},
		{"bind directory root", "11 10 8:1 /home/operator/private /data rw - ext4 /dev/root rw\n", "/home/operator/private/config.toml", "/data", false},
		{"bind file below root", "11 10 8:1 /home/operator/config.toml /data/alias.toml rw - ext4 /dev/root rw\n", "/home/operator/config.toml", "/data", false},
		{"source is bind alias", "11 10 8:1 /data/config.toml /operator/config.toml rw - ext4 /dev/root rw\n", "/operator/config.toml", "/data", false},
		{"unrelated submount", "11 10 8:1 /other /data/other rw - ext4 /dev/root rw\n", "/home/operator/config.toml", "/data", false},
		{"escaped mountpoint", "11 10 8:1 /home/operator /data/with\\040space rw - ext4 /dev/root rw\n", "/home/operator/config.toml", "/data", false},
		{"unprovable remote subtree", "11 10 8:2 / /data/network rw - cifs //host/share rw\n", "/home/operator/config.toml", "/data", true},
		{"unprovable overlay", "11 10 0:1 / /data rw - overlay overlay rw\n", "/home/operator/config.toml", "/data", true},
		{"ambiguous stacked source", "11 10 8:2 / /home rw - ext4 /dev/other rw\n12 10 8:3 / /home rw - ext4 /dev/other rw\n", "/home/operator/config.toml", "/data", true},
		{"subvolume alias", "11 10 0:25 / /volume rw - btrfs /dev/volume rw\n12 10 0:26 /home /data/mounted rw - btrfs /dev/volume rw\n", "/volume/home/config.toml", "/data", true},
		{"invalid table", "malformed\n", "/home/operator/config.toml", "/data", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkLinuxMounts(strings.NewReader(base+test.entries), test.source, test.root)
			if errors.Is(err, security.ErrProtectedPath) != test.rejected {
				t.Fatalf("isolation result = %v, want rejection %t", err, test.rejected)
			}
		})
	}
}

func TestLinuxMountIsolationRejectsIncompleteNamespaceProof(t *testing.T) {
	const base = "10 9 8:1 / / rw - ext4 /dev/root rw\n"
	const source, root = "/home/operator/config.toml", "/data"
	for _, test := range []struct {
		name  string
		table io.Reader
	}{
		{"ambiguous covering root", strings.NewReader(base + "11 10 8:2 / /data rw - ext4 /dev/other rw\n12 10 8:3 / /data rw - ext4 /dev/third rw\n")},
		{"relative mount root", strings.NewReader(base + "11 10 8:2 private /data rw - ext4 /dev/other rw\n")},
		{"mount table read failure after a valid record", io.MultiReader(strings.NewReader(base), iotest.ErrReader(io.ErrUnexpectedEOF))},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := checkLinuxMounts(test.table, source, root); !errors.Is(err, security.ErrProtectedPath) {
				t.Fatalf("incomplete namespace proof was accepted: %v", err)
			}
		})
	}
}

func TestLinuxMountIsolationRequiresTheCompleteBoundedTable(t *testing.T) {
	t.Parallel()
	const base = "10 9 8:1 / / rw - ext4 /dev/root rw\n"
	const unrelated = "11 10 8:2 / /unrelated rw - ext4 /dev/other rw\n"
	const source, root = "/home/operator/config.toml", "/data"
	control := base + unrelated
	if err := checkLinuxMounts(strings.NewReader(control), source, root); err != nil {
		t.Fatalf("complete and relevant mount proof was refused: %v", err)
	}
	const tableLimit = 4 << 20
	large := base + strings.Repeat(unrelated, tableLimit/len(unrelated)+1)
	if err := checkLinuxMounts(strings.NewReader(large), source, root); !errors.Is(err, security.ErrProtectedPath) {
		t.Fatalf("oversized table was accepted as a partial authority: %v", err)
	}
}
