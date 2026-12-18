package paths

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// diskCaseCache keeps each answer of diskCase for the life of the process.
var diskCaseCache sync.Map

// diskCase is the absolute path p spelled as the file system stores it. On a
// case-insensitive file system /dev/CODE and /dev/code are one folder, and a
// store keyed by the typed spelling gave that folder two app stores (PR 390
// finding 11, feat-b153fe64). A part that cannot be read keeps its spelling.
func diskCase(p string) string {
	if v, ok := diskCaseCache.Load(p); ok {
		return v.(string)
	}
	vol := filepath.VolumeName(p)
	out := vol + string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(p, out), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		out = filepath.Join(out, storedName(out, part))
	}
	diskCaseCache.Store(p, out)
	return out
}

// storedName is the entry of dir that part names: part itself when dir lists
// it, else the entry that differs only in case and is the same file.
func storedName(dir, part string) string {
	f, err := os.Open(dir)
	if err != nil {
		return part
	}
	names, err := f.Readdirnames(-1)
	f.Close() //nolint:errcheck // read only
	if err != nil {
		return part
	}
	var folded []string
	for _, n := range names {
		if n == part {
			return part
		}
		if strings.EqualFold(n, part) {
			folded = append(folded, n)
		}
	}
	want, err := os.Stat(filepath.Join(dir, part))
	if err != nil {
		return part
	}
	for _, n := range folded {
		if got, err := os.Stat(filepath.Join(dir, n)); err == nil && os.SameFile(want, got) {
			return n
		}
	}
	return part
}
