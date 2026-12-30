package scratch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// benchStore is a store of 200 sessions with 10 rows each, beside a
// scratchpad of 60 scripts and 20 documents of 8 KB.
func benchStore(b *testing.B) (store, pad string) {
	b.Helper()
	base := b.TempDir()
	base, err := filepath.EvalSymlinks(base)
	if err != nil {
		b.Fatal(err)
	}
	store, pad = filepath.Join(base, ".wipnote"), filepath.Join(base, "pad")
	fill := func(dir, ext, seed string, n int) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		for i := range n {
			body := fmt.Sprintf("%s %d\n", seed, i) + strings.Repeat("a line of text in a draft\n", 310)
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d%s", i, ext)), []byte(body), 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := os.MkdirAll(store, 0o755); err != nil {
		b.Fatal(err)
	}
	for s := range 200 {
		err := Update(store, fmt.Sprintf("old-%d", s), func(m *Manifest) error {
			for i := range 10 {
				hash := fmt.Sprintf("%064d", s*10+i)
				m.Files = append(m.Files, Row{Path: fmt.Sprintf("f%d.md", i), Kind: KindDocument, Size: 8 << 10, SHA256: hash, Saved: true, State: StatePresent})
			}
			return nil
		})
		if err != nil {
			b.Fatal(err)
		}
	}
	fill(pad, ".py", "script", 60)
	fill(pad, ".md", "doc", 20)
	return store, pad
}

// BenchmarkCapture times the Stop pass of a session: one that finds nothing new,
// and one that finds one new script.
func BenchmarkCapture(b *testing.B) {
	store, pad := benchStore(b)
	pass := func() {
		if _, err := Capture(Request{StoreDir: store, SessionID: "live", ScratchpadDir: pad}); err != nil {
			b.Fatal(err)
		}
	}
	for range 3 { // a slow disk may need more than one pass to save them all
		pass()
	}
	b.Run("nothing-new", func(b *testing.B) {
		for b.Loop() {
			pass()
		}
	})
	n := 0
	b.Run("one-new-script", func(b *testing.B) {
		for b.Loop() {
			n++
			if err := os.WriteFile(filepath.Join(pad, "new.py"), []byte(fmt.Sprintf("print(%09d)\n", n)), 0o644); err != nil {
				b.Fatal(err)
			}
			pass()
		}
	})
}
