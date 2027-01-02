package hooks

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/shakestzd/wipnote/core/usage"
)

// A held prompt goes to one launch. The launcher renames the file to a name of
// its own, so a second launch finds nothing. The new session's start deletes
// that file, and a launcher that fails before claude starts puts it back. A
// launcher killed in between leaves the claimed file in the source session's
// folder: the text is not lost, and nothing ever sends it again by itself.

// HandoffPromptEnv names, to the SessionStart hook, the prompt file of the
// launch: the claim it sent, or coldPromptFile when it could not send it.
const HandoffPromptEnv = "WIPNOTE_HANDOFF_PROMPT"

const promptClaimPrefix = "cold-prompt.claimed-"

// PromptClaim is a held prompt as one launch took it.
type PromptClaim struct {
	Text string // the prompt; "" when there is none to send
	File string // the value for HandoffPromptEnv
	// Unsent is the path of a prompt that was kept but not sent, because its
	// age could not be judged (it may be from an earlier idle gap) or it could
	// not be read.
	Unsent string
	path   string
}

// ClaimHeldPrompt takes the prompt held in source for this launch, atomically.
// transcript is source's; without it nobody can tell a current prompt from one
// the person already answered.
func ClaimHeldPrompt(projectDir, source, transcript string) PromptClaim {
	if !usableSessionID(source) {
		return PromptClaim{}
	}
	path := filepath.Join(projectDir, ".wipnote", "sessions", source, coldPromptFile)
	held, err := os.Stat(path)
	if err != nil {
		return PromptClaim{}
	}
	tail, err := usage.Tail(transcript, usage.DefaultTailBudget)
	if err != nil || !tail.Found {
		return PromptClaim{File: coldPromptFile, Unsent: path}
	}
	if held.ModTime().Before(tail.Last.Time) {
		return PromptClaim{}
	}
	name := promptClaimPrefix + uuid.New().String() + ".md"
	c := PromptClaim{File: name, path: filepath.Join(filepath.Dir(path), name)}
	if os.Rename(path, c.path) != nil {
		return PromptClaim{} // another launch took it first
	}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return PromptClaim{Unsent: c.path}
	}
	c.Text = string(data)
	return c
}

// Restore puts the prompt back after a launch that failed before claude
// started. It never overwrites a newer held prompt: the claimed file then
// stays, and Restore returns its path.
func (c PromptClaim) Restore() (left string) {
	if c.path == "" {
		return ""
	}
	if os.Link(c.path, filepath.Join(filepath.Dir(c.path), coldPromptFile)) != nil {
		return c.path
	}
	_ = os.Remove(c.path)
	return ""
}

// settleLaunchPrompt ends a launch's claim at its session's start: claude has
// the prompt, so the claim is deleted. Only a claim is ever deleted. It returns
// a note when the launcher found a prompt it could not send.
func settleLaunchPrompt(projectDir, source string) string {
	name := os.Getenv(HandoffPromptEnv)
	path := filepath.Join(projectDir, ".wipnote", "sessions", source, name)
	switch {
	case name == coldPromptFile:
		if _, err := os.Stat(path); err == nil {
			return "A prompt held in that session was not sent, because its age is unknown. It is at " + path + ". Tell the user."
		}
	case strings.HasPrefix(name, promptClaimPrefix) && usableSessionID(name): // a plain file name
		_ = os.Remove(path)
	}
	return ""
}

// TakeHeldPrompt acknowledges delivery inline, without a launcher to settle it.
func TakeHeldPrompt(dir, source, transcript string) string {
	c := ClaimHeldPrompt(dir, source, transcript)
	if c.Text != "" {
		if err := os.Remove(c.path); err != nil {
			LogError("switch-claim", source, err.Error())
		}
	}
	return c.Text
}
