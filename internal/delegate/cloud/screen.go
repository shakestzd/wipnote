package cloud

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// paneScript runs in the pane. Its words are the clone, claude, the brief file,
// the run's marker and the exit file. It reads the brief from the file, so no
// brief text is in the typed line. The marker lines frame what claude printed.
// The exit file comes last, so all output was printed when it is there.
const paneScript = `printf "\n%s begins\n" "$4"; cd "$1" && brief=$(cat "$3") && "$2" --cloud "$brief" ${6:+"$6"} ${7:+"$7"}; status=$?; printf "\n%s ends\n" "$4"; echo "$status" >"$5"`

func paneLine(clone, bin string, run *runstore.RunFolder, environment string) string {
	words := []string{"sh", "-c", session.Quote(paneScript), "sh"}
	for _, w := range []string{clone, bin, filepath.Join(run.Dir(), runstore.FileBrief), marker(run.ID()), filepath.Join(run.Dir(), runstore.FileCloudExit)} {
		words = append(words, session.Quote(w))
	}
	if environment != "" {
		words = append(words, "--environment", session.Quote(environment))
	}
	return strings.Join(words, " ")
}

// exitStatus reads what paneScript wrote. ended is false until the whole line
// is there.
func exitStatus(run *runstore.RunFolder) (status int, ended bool, err error) {
	data, _, err := run.ReadFrom(runstore.FileCloudExit, 0)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !strings.HasSuffix(string(data), "\n")) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	status, err = strconv.Atoi(strings.TrimSpace(string(data)))
	return status, err == nil, err
}

func marker(runID string) string { return "wipnote cloud " + runID }

// claudeOutput cuts what claude printed out of the pane's screen, without spaces
// and line breaks. Before it are the shell's prompt and the typed line. begun and
// ended are whether the screen shows the marker lines around it.
func claudeOutput(screen, runID string) (out string, begun, ended bool) {
	out, mark := session.SkipBreaks(screen), session.SkipBreaks(marker(runID))
	if i := strings.LastIndex(out, mark+"begins"); i >= 0 {
		out, begun = out[i+len(mark+"begins"):], true
	}
	out, _, ended = strings.Cut(out, mark+"ends")
	return out, begun, ended
}

// created starts the first line of claude's answer. The session's title follows.
const created = "Createdcloudsession:"

// sessionLink and the session's id are the whole link to a session.
const sessionLink = "https://claude.ai/code/"

// createdPattern is the whole end of a good start. The id in the link ends at a
// ? or at the next line's text, and the id of the last line at the end of the
// output.
var createdPattern = regexp.MustCompile(created + `.*View:` + regexp.QuoteMeta(sessionLink) + `(session_[A-Za-z0-9]+)(?:\?[A-Za-z0-9=&_%.-]*?)?Resumewith:claude--teleport(\S*)$`)

// findSession returns the session id in claude's output and the link made from
// it, or nothing. No other text of the screen gets into the link.
// Both lines must name the same whole id. Nothing may follow the last line: on a
// screen, more text and the rest of a longer id look the same.
func findSession(out string) (id, url string) {
	m := createdPattern.FindStringSubmatch(out)
	if m == nil || m[1] != m[2] {
		return "", ""
	}
	return m[1], sessionLink + m[1]
}

// onOtherBranch finds the line claude prints when it starts the session from
// another commit than the branch's. It comes before the answer, whose title can
// hold the same words.
// https://code.claude.com/docs/en/claude-code-on-the-web#branch-is-not-on-github
func onOtherBranch(out string) bool {
	before, _, _ := strings.Cut(out, created)
	return strings.Contains(before, "isnotonGitHub")
}

// read turns what the pane shows into the start's state. exited is whether
// claude ended, and status how. A screen that does not show the end yet is read
// again later. One that lost the beginning may have lost the warning about the
// branch too, so it is not a good start.
func read(s Session, screen, runID string, status int, exited bool) Session {
	out, begun, ended := claudeOutput(screen, runID)
	if !exited || !ended {
		s.State, s.Reason = StateStarting, ""
		if !exited && session.TrustDialog(out) != "" {
			s.State, s.Reason = StateWaiting, ReasonPrompt
		}
		return s
	}
	s.SessionID, s.URL = findSession(out)
	s.State = StateFailed
	switch {
	case onOtherBranch(out):
		s.Reason = ReasonOtherBranch
	case status != 0:
		s.Reason = ReasonExitStatus
	case !begun:
		s.Reason = ReasonOutputCut
	case s.SessionID == "":
		s.Reason = ReasonNoSession
	default:
		s.State, s.Reason = StateStarted, ""
	}
	return s
}
