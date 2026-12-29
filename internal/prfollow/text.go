package prfollow

import (
	"io"
	"strings"
	"unicode"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// MaskWriter masks each write to W, so no credential reaches the terminal. One write must hold whole lines.
type MaskWriter struct{ W io.Writer }

func (m MaskWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(m.W, gitwatch.Mask(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// oneLine joins s to one line without control characters, so a title can
// neither start a line of its own nor drive the terminal it is printed on.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)), " ")
}

func short(commit string) string { return commit[:min(10, len(commit))] }
