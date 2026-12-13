//go:build !windows && (!linux || (!amd64 && !arm64))

package agentskill

import "os"

func withNativeAnchor(string, func(*os.Root) error) error { return os.ErrPermission }
func openOwned(*os.Root, string, bool) (*os.File, error)  { return nil, os.ErrPermission }
func moveAbsent(*os.Root, string, *os.Root, string) error { return os.ErrPermission }
func nativeSkillIdentity(*os.File, bool) (skillIdentity, error) {
	return skillIdentity{}, os.ErrPermission
}
