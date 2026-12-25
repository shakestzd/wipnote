package launchtui_test

import (
	"strings"
	"testing"

	"github.com/muesli/termenv"
	"github.com/shakestzd/wipnote/cmd/wipnote/launchtui"
)

// Session-thread glyphs the boxless layout must emit. Kept here (mirrored from
// banner.go) so the tests pin the structural shape without importing unexported
// constants.
const (
	glyphNode = "◇"
	glyphTick = "╵"
	glyphWarn = "⚠"
	glyphRail = "│"
)

// sampleInput is a populated BannerInput used by multiple sub-tests.
func sampleInput() launchtui.BannerInput {
	return launchtui.BannerInput{
		Headline:     "Launching Claude Code (default mode)...",
		PluginSource: "/home/user/.local/share/wipnote/plugin",
		Session:      "wipnote-20260618-15.04.05",
		Warning:      "working tree is dirty; commit or stash before launching",
	}
}

// TestRenderLaunchBanner_PlainOnNonTTY verifies that when the renderer uses the
// Ascii (no-color) profile the literal content survives, the boxless glyphs are
// present, and there are no ESC sequences.
func TestRenderLaunchBanner_PlainOnNonTTY(t *testing.T) {
	t.Parallel()

	r := launchtui.MakeRendererForProfile(termenv.Ascii)
	in := sampleInput()
	got := launchtui.RenderLaunchBanner(r, in)

	// Literal content must survive.
	if !strings.Contains(got, in.Session) {
		t.Errorf("non-TTY output missing session %q\ngot:\n%s", in.Session, got)
	}
	if !strings.Contains(got, in.Warning) {
		t.Errorf("non-TTY output missing warning %q\ngot:\n%s", in.Warning, got)
	}
	if !strings.Contains(got, in.Headline) {
		t.Errorf("non-TTY output missing headline %q\ngot:\n%s", in.Headline, got)
	}
	if !strings.Contains(got, in.PluginSource) {
		t.Errorf("non-TTY output missing plugin source %q\ngot:\n%s", in.PluginSource, got)
	}

	// The warning glyph must survive on a monochrome terminal — the advisory
	// must never rely on color alone.
	if !strings.Contains(got, glyphWarn) {
		t.Errorf("non-TTY output missing warning glyph %q\ngot:\n%s", glyphWarn, got)
	}

	// Boxless session-thread structure: opening node, threading rail, closing tick.
	for _, glyph := range []string{glyphNode, glyphRail, glyphTick} {
		if !strings.Contains(got, glyph) {
			t.Errorf("non-TTY output missing session-thread glyph %q\ngot:\n%s", glyph, got)
		}
	}

	// No enclosing box: rounded-border corner glyphs must be absent.
	for _, box := range []string{"╭", "╮", "╰", "╯", "─"} {
		if strings.Contains(got, box) {
			t.Errorf("boxless banner must not contain box-border glyph %q\ngot:\n%s", box, got)
		}
	}

	// No raw ANSI escape codes.
	if strings.Contains(got, "\x1b") {
		t.Errorf("non-TTY output contains ESC sequences (raw ANSI):\n%s", got)
	}
}

// TestRenderLaunchBanner_NoDoubleWarningPrefix verifies that warning text which
// already begins with "Warning:" is not rendered with a doubled "Warning:" label.
func TestRenderLaunchBanner_NoDoubleWarningPrefix(t *testing.T) {
	t.Parallel()

	r := launchtui.MakeRendererForProfile(termenv.Ascii)
	for _, prefixed := range []string{
		"Warning: main has uncommitted changes — pass --work-item <id> to isolate",
		"warning: lowercase label should also be de-duplicated",
	} {
		got := launchtui.RenderLaunchBanner(r, launchtui.BannerInput{Warning: prefixed, WarningSeverity: "red"})
		if strings.Contains(strings.ToLower(got), "warning: warning:") {
			t.Errorf("doubled warning label in output for %q:\n%s", prefixed, got)
		}
		// The substantive message must survive.
		if !strings.Contains(got, "main has uncommitted") && !strings.Contains(got, "lowercase label") {
			t.Errorf("warning body lost after prefix strip for %q:\n%s", prefixed, got)
		}
	}
}
