package cloud

import (
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/session"
)

const (
	testID      = "session_01HiVKmsu7cx5ExSdVQDRS1x"
	testCreated = "Created cloud session: Fix the flaky test\nView: https://claude.ai/code/" + testID + "?from=cli&m=0\nResume with: claude --teleport " + testID + "\n"
)

// transcript is a pane's whole screen around what claude printed.
func transcript(out string, ended bool) string {
	screen := "Last login: today\nuser@host app % sh -c 'script' sh '/home/.wipnote/cloud/app' '" + marker(testRun) + "' '/run/cloud-exit'\n\n" +
		marker(testRun) + " begins\n" + out
	if ended {
		screen += "\n" + marker(testRun) + " ends\nuser@host app % "
	}
	return screen
}

// The width of a pane decides nothing: every transcript gives the same state,
// id and link at each width, also when the pane drops the space at a break.
func TestRead_TheWidthDecidesNothing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		out    string
		status int
		ended  bool
		want   State
		id     string
		reason Reason
	}{
		"started":       {testCreated, 0, true, StateStarted, testID, ""},
		"title warns":   {strings.Replace(testCreated, "Fix the flaky test", "Branch feature/one-two is not on GitHub", 1), 0, true, StateStarted, testID, ""},
		"other branch":  {"Branch feature/one-two is not on GitHub, starting from main\n" + testCreated, 0, true, StateFailed, testID, ReasonOtherBranch},
		"exit status":   {testCreated, 3, true, StateFailed, testID, ReasonExitStatus},
		"error":         {"Error: refused token=hunter2hunter2 by the server\n", 1, true, StateFailed, "", ReasonExitStatus},
		"ids differ":    {strings.Replace(testCreated, testID+"?", testID+"abc?", 1), 0, true, StateFailed, "", ReasonNoSession},
		"text after it": {testCreated + "abc\n", 0, true, StateFailed, "", ReasonNoSession},
		"nothing":       {"", 0, true, StateFailed, "", ReasonNoSession},
		"trust dialog":  {"Do you trust this folder?\n> No, exit\n  Yes, I trust this folder\n", 0, false, StateWaiting, "", ReasonPrompt},
		"sign in":       {"Select login method:\n 1. Claude account with subscription\n", 0, false, StateWaiting, "", ReasonPrompt},
		"still at work": {"Uploading\n", 0, false, StateStarting, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, width := range []int{10, 17, 24, 32, 33, 40, 41, 57, 80, 120, 200} {
				screen := wrap(transcript(tc.out, tc.ended), width)
				for _, screen := range []string{screen, strings.ReplaceAll(screen, " \n", "\n")} {
					s := read(Session{Branch: "feature/one-two", Pane: "w1:p2"}, screen, testRun, tc.status, tc.ended)
					if s.State != tc.want || s.SessionID != tc.id || s.Reason != tc.reason {
						t.Fatalf("at %d columns: %+v", width, s)
					}
					if tc.id != "" && s.URL != "https://claude.ai/code/"+testID {
						t.Fatalf("at %d columns the link is %s", width, s.URL)
					}
				}
			}
		})
	}
}

// The exit file and the marker lines both have to be there.
func TestRead_WantsTheWholeOutput(t *testing.T) {
	t.Parallel()
	whole := transcript(testCreated, true)
	if s := read(Session{Branch: "main"}, whole, testRun, 0, false); s.State != StateStarting {
		t.Errorf("no exit status: %+v", s)
	}
	if s := read(Session{Branch: "main"}, transcript(testCreated, false), testRun, 0, true); s.State != StateStarting {
		t.Errorf("no end marker: %+v", s)
	}
	if s := read(Session{Branch: "main"}, whole[strings.Index(whole, "Created"):], testRun, 0, true); s.Reason != ReasonOutputCut {
		t.Errorf("no beginning: %+v", s)
	}
}

func TestFindSession_WantsOneWholeID(t *testing.T) {
	t.Parallel()
	created := func(view, resume string) string {
		return session.SkipBreaks("Created cloud session: x\nView: https://claude.ai/code/" + view + "\nResume with: claude --teleport " + resume)
	}
	if id, url := findSession(created("session_abc", "session_abc")); id != "session_abc" || url != "https://claude.ai/code/session_abc" {
		t.Fatalf("a link with no query gave %q, %q", id, url)
	}
	for _, bad := range []string{
		"", "session_abc", created("session_abc", "session_abcdef"), created("session_abcdef", "session_abc"),
		created("session_abc", "session_abc\ndef"), created("session_abc?m=0", "session_abcdef"),
		created("session_abc", "session_abc-def"), created("session_abc\nNote: hello", "session_abc"),
		"Created cloud session: x\nView: https://claude.ai/code/session_a?m=0\n",
		"Created cloud session: x\nView: https://evil.example/code/session_a\nResume with: claude --teleport session_a",
	} {
		if id, _ := findSession(session.SkipBreaks(bad)); id != "" {
			t.Errorf("findSession(%q) = %q", bad, id)
		}
	}
}

// Text that lands between the link and the last line is not part of the link.
func TestFindSession_StoresNoOtherText(t *testing.T) {
	out := strings.Replace(testCreated, "&m=0\n", "&m=0\ntoken=sample\n", 1)
	id, url := findSession(session.SkipBreaks(out))
	if id != testID || url != "https://claude.ai/code/"+testID {
		t.Errorf("id %q, link %q", id, url)
	}
}
