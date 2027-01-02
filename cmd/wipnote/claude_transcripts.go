package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// claudeTranscriptSession is the newest Claude Code session recorded for a
// project, read from Claude's own transcript files — the same source the
// native /resume picker reads — so the launcher can offer "Continue last
// session" with the label the user would recognise.
type claudeTranscriptSession struct {
	ID      string    // transcript file stem: the id `claude --resume` takes
	Label   string    // custom title, else summary, else first prompt, else last prompt
	Cwd     string    // directory the session ran in; --resume must run there
	ModTime time.Time // last write to the transcript
}

// claudeTranscriptScanLimit bounds how much of a transcript is read for its
// label. Early lines can be large hook attachments, but the first prompt and any
// title or summary line sit near the top.
const claudeTranscriptScanLimit = 8 << 20

// claudeProjectsDir is where Claude Code keeps transcripts: $CLAUDE_CONFIG_DIR
// when set, else ~/.claude, then /projects.
func claudeProjectsDir() string {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, "projects")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

// claudeTranscriptCandidates bounds how many transcripts of the project are read
// for a label, newest first, before giving up: enough to step past a few empty
// or aborted sessions.
const claudeTranscriptCandidates = 20

// latestClaudeTranscriptSession returns the most recently written Claude session
// of the project at projectRoot, its worktrees included; usage.Project.Owns says
// which those are. Transcripts are tried newest first, so an empty or aborted
// newest session does not hide an older one. It returns nil when there is none.
func latestClaudeTranscriptSession(projectsDir, projectRoot string) *claudeTranscriptSession {
	if projectsDir == "" || strings.TrimSpace(projectRoot) == "" {
		return nil
	}
	project, tried := usage.ProjectOf(projectRoot), 0
	for _, c := range claudeTranscriptFiles(projectsDir) {
		cwd, err := usage.TranscriptCwd(c.path)
		if err != nil || !project.Owns(filepath.Base(filepath.Dir(c.path)), cwd) {
			continue
		}
		if tried++; tried > claudeTranscriptCandidates {
			return nil
		}
		// A session whose worktree was removed cannot be resumed: Claude finds
		// a transcript only from the directory it ran in.
		if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
			continue
		}
		if s := readClaudeTranscriptSession(c.path); s != nil {
			s.Cwd, s.ModTime = cwd, c.modTime
			return s
		}
	}
	return nil
}

type claudeTranscriptFile struct {
	path    string
	modTime time.Time
}

// claudeTranscriptFiles lists the top-level transcripts of every project,
// newest first.
func claudeTranscriptFiles(projectsDir string) []claudeTranscriptFile {
	dirs, err := os.ReadDir(projectsDir)
	if err != nil {
		return nil
	}
	var out []claudeTranscriptFile
	for _, d := range dirs {
		files, err := os.ReadDir(filepath.Join(projectsDir, d.Name()))
		if err != nil || !d.IsDir() {
			continue
		}
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || !strings.HasSuffix(name, ".jsonl") || strings.HasPrefix(name, "agent-") {
				continue
			}
			info, err := f.Info()
			if err != nil || info.Size() == 0 {
				continue
			}
			out = append(out, claudeTranscriptFile{filepath.Join(projectsDir, d.Name(), name), info.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].modTime.After(out[j].modTime) })
	return out
}

// transcriptLine holds the few fields the label needs; everything else in a
// line is skipped by the decoder.
type transcriptLine struct {
	Type        string `json:"type"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	Summary     string `json:"summary"`
	CustomTitle string `json:"customTitle"`
	LastPrompt  string `json:"lastPrompt"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// readClaudeTranscriptSession reads one transcript's id and label. It
// returns nil for a transcript with no user prompt at all (an empty or aborted
// session is not worth offering).
func readClaudeTranscriptSession(path string) *claudeTranscriptSession {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	s := &claudeTranscriptSession{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl")}
	var title, summary, firstPrompt, lastPrompt string
	dec := json.NewDecoder(io.LimitReader(f, claudeTranscriptScanLimit))
	for {
		var l transcriptLine
		if err := dec.Decode(&l); err != nil {
			break
		}
		switch l.Type {
		case "custom-title":
			if t := strings.TrimSpace(l.CustomTitle); t != "" {
				title = t
			}
		case "summary":
			if summary == "" {
				summary = strings.TrimSpace(l.Summary)
			}
		case "last-prompt":
			if p := promptText(l.LastPrompt); p != "" {
				lastPrompt = p
			}
		case "user":
			if firstPrompt == "" && !l.IsMeta && !l.IsSidechain {
				firstPrompt = userPromptText(l.Message.Content)
			}
		}
	}
	if firstPrompt == "" && lastPrompt == "" {
		return nil
	}
	for _, label := range []string{title, summary, firstPrompt, lastPrompt} {
		if label != "" {
			s.Label = label
			break
		}
	}
	return s
}

// userPromptText returns the text a person typed, from a user message's content
// (a string, or an array whose text parts are joined). Tool results and
// harness-injected messages yield "".
func userPromptText(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return promptText(str)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var texts []string
	for _, p := range parts {
		if p.Type == "tool_result" {
			return ""
		}
		if p.Type == "text" {
			texts = append(texts, p.Text)
		}
	}
	return promptText(strings.Join(texts, " "))
}

// promptText collapses whitespace and drops harness-injected text: slash-command
// wrappers, task notifications, system reminders and the local-command caveat
// all start with '<' or "Caveat:".
func promptText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || strings.HasPrefix(s, "<") || strings.HasPrefix(s, "Caveat:") {
		return ""
	}
	return s
}
