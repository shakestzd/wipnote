package workshop

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkFind searches 200 entries of 3 files and 1500 saved drafts, 8 KB
// each, where every one matches. The target is under a second.
func BenchmarkFind(b *testing.B) {
	base := b.TempDir()
	s := Store{Dir: filepath.Join(base, "workshop")}
	text := strings.Repeat("a plain line of draft text about rows and stores\n", 160)
	for i := range 200 {
		e := mustNew(b, s, fmt.Sprintf("p%d", i%5), fmt.Sprintf("tool-%d", i), "Copy rows")
		for f := range 3 {
			put(b, filepath.Join(e.Path, fmt.Sprintf("f%d.py", f)), text)
		}
	}
	scratch := filepath.Join(base, "scratch")
	for i := range 1500 {
		put(b, filepath.Join(scratch, fmt.Sprintf("s%d", i%40), "files", fmt.Sprintf("d%d.md", i)), text)
	}
	for b.Loop() {
		hits, err := s.Find("draft stores", "", []Scratch{{Dir: scratch}}, 0)
		if err != nil || len(hits) != 1700 {
			b.Fatalf("%d hits, err %v", len(hits), err)
		}
	}
}
