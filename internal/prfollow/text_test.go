package prfollow

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

func TestMaskHidesCredentials(t *testing.T) {
	login := "ghp_" + strings.Repeat("a", 36)
	for text, want := range map[string]string{
		"check " + login + " failed":                           "check *** failed",
		"fatal: https://me:pass1@example.test/o/r.git refused": "fatal: https://***@example.test/o/r.git refused",
		"https://" + login + "@example.test/o/r":               "https://***@example.test/o/r",
		"ssh://git@example.test/o/r":                           "ssh://git@example.test/o/r",
		"see https://example.test/a@b":                         "see https://example.test/a@b",
	} {
		if got := gitwatch.Mask(text); got != want {
			t.Errorf("Mask(%q) = %q, want %q", text, got, want)
		}
		var out bytes.Buffer
		if n, err := fmt.Fprint(MaskWriter{&out}, text); err != nil || n != len(text) || out.String() != want {
			t.Errorf("written: %q, %d, %v", out.String(), n, err)
		}
	}
}
