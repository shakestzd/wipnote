package session

import "strings"

// trustDialogs are the folder-trust dialogs, matched by BOTH of their labels
// (Phase B runs 1-3, Claude Code 2.1.310 and codex-cli 0.164.0). Claude's
// default row is "No, exit", so a bare enter or a digit declines trust and
// the worker quits: delegate never presses a key on either dialog.
var trustDialogs = []struct {
	harness string
	labels  [2]string
}{
	// agy 1.5.20 shows Claude's two labels too, with the cursor on "Yes". Its
	// own line comes first here, so the dialog is named for the right harness.
	{HarnessAntigravity, [2]string{"Antigravity CLI requires permission", "Yes, I trust this folder"}},
	{HarnessClaude, [2]string{"No, exit", "Yes, I trust this folder"}},
	{HarnessCodex, [2]string{"1. Trust and continue", "2. Quit"}},
}

// loginScreens are a harness's first-run sign-in screens. A worker there never
// binds a session, and without this wait reports only a timeout (Codex 0.166.0).
// Claude's labels are read from the text of the 2.1.358 binary.
var loginScreens = []struct {
	harness, command string
	labels           [2]string
}{
	{HarnessCodex, "codex login", [2]string{"Welcome to Codex", "Sign in with ChatGPT"}},
	{HarnessClaude, "claude auth login", [2]string{"Select login method", "Claude account with subscription"}},
}

// SkipBreaks returns screen without its spaces and line breaks. A pane breaks a
// line at its width, in the middle of a word too, so text on a screen is matched
// in this form.
func SkipBreaks(screen string) string { return strings.Join(strings.Fields(screen), "") }

// TrustDialog names the folder-trust dialog or sign-in screen on screen, or
// returns "". The width of the pane does not matter.
func TrustDialog(screen string) string {
	text := SkipBreaks(screen)
	shows := func(labels [2]string) bool {
		for _, label := range labels {
			if !strings.Contains(text, SkipBreaks(label)) {
				return false
			}
		}
		return true
	}
	for _, d := range trustDialogs {
		if shows(d.labels) {
			return d.harness + ` folder-trust dialog ("` + d.labels[0] + `" / "` + d.labels[1] + `")`
		}
	}
	for _, d := range loginScreens {
		if shows(d.labels) {
			return d.harness + " is not signed in: run `" + d.command + "`, or sign in in the pane"
		}
	}
	return ""
}
