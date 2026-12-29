package gitwatch

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestTailBuffer(t *testing.T) {
	for _, chunk := range []int{1, 3, 10, 64} {
		b := &tailBuffer{keep: 10}
		text := strings.Repeat("0123456789abcdef", 50) + "the end"
		for rest := text; rest != ""; {
			n := min(chunk, len(rest))
			if w, err := io.WriteString(b, rest[:n]); w != n || err != nil {
				t.Fatalf("write = %d, %v", w, err)
			}
			rest = rest[n:]
			if len(b.data) > 2*b.keep {
				t.Fatalf("chunk %d: holds %d bytes, want at most %d", chunk, len(b.data), 2*b.keep)
			}
		}
		if got := string(b.Bytes()); got != text[len(text)-10:] {
			t.Errorf("chunk %d: got %q", chunk, got)
		}
	}
}

func TestExecRunner_RunTail(t *testing.T) {
	out, stderr, code, err := runTail(context.Background(), ExecRunner{}, 5, "sh", "-c", "echo 123456789; echo why >&2; exit 3")
	if string(out) != "6789\n" || string(stderr) != "why\n" || code != 3 || err != nil {
		t.Errorf("got %q %q %d %v", out, stderr, code, err)
	}
}
