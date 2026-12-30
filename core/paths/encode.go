package paths

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// maxShadowName bounds a shadow root's folder name; most filesystems stop at 255
// and the store's temp name during creation is a little longer.
const maxShadowName = 200

// encodeProjectPath names a project's shadow root the way Claude Code names its
// transcript folders: every character that is not an ASCII letter, digit or -
// becomes -.
func encodeProjectPath(realPath string) string {
	var b strings.Builder
	for _, r := range realPath {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// pathSuffix tells two paths that encode alike apart.
func pathSuffix(realPath string) string {
	sum := sha256.Sum256([]byte(realPath))
	return "-" + hex.EncodeToString(sum[:4])
}

// withSuffix is name and suffix, with name cut so both fit in maxShadowName.
func withSuffix(name, suffix string) string {
	return name[:min(len(name), maxShadowName-len(suffix))] + suffix
}
