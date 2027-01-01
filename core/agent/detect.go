// Package agent provides agent identity detection and session ID resolution
// for the wipnote CLI and hook subsystems.
//
// It is intentionally dependency-free (no internal imports) so that both the
// hook handlers and CLI commands can import it without creating import cycles.
package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Info describes the detected calling agent.
type Info struct {
	// ID is the agent identifier: "claude-code", "human", or a custom value
	// from WIPNOTE_AGENT_ID.
	ID string

	// Model is the model name from CLAUDE_MODEL, or empty if not set.
	Model string
}

// uuidPattern matches RFC 4122 UUID format (8-4-4-4-12).
// Pre-compiled at module load to avoid repeated compilation.
var uuidPattern = regexp.MustCompile(`([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})`)

// Detect returns the identity of the calling agent using env var priority:
//  1. WIPNOTE_AGENT_ID  — explicit override (e.g. "codex", "copilot")
//  2. CLAUDE_CODE=1 / CLAUDECODE=1 — running inside Claude Code → "claude-code"
//  3. fallback            — "human" (CLI user, not an AI agent)
//
// Model is always read from CLAUDE_MODEL (empty string if unset).
func Detect() Info {
	id := detectID()
	return Info{
		ID:    id,
		Model: os.Getenv("CLAUDE_MODEL"),
	}
}

func detectID() string {
	if v := os.Getenv("WIPNOTE_AGENT_ID"); v != "" {
		return v
	}
	// Claude Code 2.x sets CLAUDECODE=1 (no underscore); older builds set
	// CLAUDE_CODE=1. Accept either so agent_id never silently falls back to
	// "human" — that fallback collides with the agent_events CHECK constraint
	// `NOT (event_type='tool_call' AND agent_id='human' AND tool_name != 'UserQuery')`,
	// which silently rejects every Read/Bash/Edit insert and blinds the
	// research-first yolo guard.
	if os.Getenv("CLAUDE_CODE") != "" || os.Getenv("CLAUDECODE") != "" {
		return "claude-code"
	}
	return "human"
}

const (
	SessionSourcePayload    = "hook-payload"
	SessionSourceHarnessEnv = "harness-env"
	SessionSourceWipnoteEnv = "WIPNOTE_SESSION_ID"
)

// CallerSessionID resolves only identities supplied by the caller.
func CallerSessionID(explicit string) (string, string) {
	if sid := NormaliseSessionID(strings.TrimSpace(explicit)); sid != "" {
		return sid, SessionSourcePayload
	}
	if sid := HarnessNativeEnvSessionID(); sid != "" {
		return sid, SessionSourceHarnessEnv
	}
	if sid := strings.TrimSpace(os.Getenv("WIPNOTE_SESSION_ID")); sid != "" {
		return sid, SessionSourceWipnoteEnv
	}
	if sid := claudeEnvSessionID(); sid != "" && DetectEnvHarness() == "" {
		return sid, SessionSourceHarnessEnv
	}
	return "", ""
}

// ResolveSessionID also allows project and transient identities for CLI startup.
func ResolveSessionID(projectDir string) string {
	if sid, _ := CallerSessionID(""); sid != "" {
		return sid
	}
	if projectDir != "" {
		if sid := readActiveSessionID(projectDir); sid != "" {
			return sid
		}
	}
	return fmt.Sprintf("cli-%d-%d", os.Getpid(), time.Now().Unix())
}

// NormaliseSessionID extracts a UUID from a path-style session_id that Claude
// Code sometimes provides for subagent sessions, e.g.:
//
//	/mock/claude-501/-Users-testuser-/550e8400-e29b-41d4-a716-446655440000
//
// If no UUID is found, or the input has no slash, the original string is
// returned unchanged.
func NormaliseSessionID(raw string) string {
	if raw == "" || !containsSlash(raw) {
		return raw
	}
	if m := uuidPattern.FindString(raw); m != "" {
		return m
	}
	return raw
}

// Harness name constants shared by DetectEnvHarness and its callers. They
// match the closed enum the SessionStart hook accepts for WIPNOTE_HARNESS.
const (
	HarnessClaude      = "claude"
	HarnessCodex       = "codex"
	HarnessGemini      = "gemini"
	HarnessAntigravity = "antigravity"
)

// DetectEnvHarness returns the harness the CURRENT process is running under,
// or "" when nothing in the environment identifies one.
//
// Precedence:
//  1. WIPNOTE_HARNESS — stamped by every wipnote launcher and authoritative,
//     because a nested launch (Codex task → `wipnote claude`) inherits the
//     parent harness's native variables (CODEX_THREAD_ID) alongside its own.
//  2. CLAUDE_CODE_ENTRYPOINT / CLAUDECODE / CLAUDE_CODE — set by Claude Code in
//     every hook invocation and Bash tool shell.
//  3. CODEX_THREAD_ID (or CODEX_SESSION_ID) → GEMINI_SESSION_ID →
//     ANTIGRAVITY_SESSION_ID — the
//     harness-native identity variables, which a plugin-only session (no
//     wipnote launcher, e.g. a Codex desktop task) exposes without any
//     WIPNOTE_HARNESS stamp (issue #148).
func DetectEnvHarness() string {
	switch h := strings.ToLower(strings.TrimSpace(os.Getenv("WIPNOTE_HARNESS"))); h {
	case HarnessClaude, HarnessCodex, HarnessGemini, HarnessAntigravity:
		return h
	}
	if os.Getenv("CLAUDE_CODE_ENTRYPOINT") != "" || os.Getenv("CLAUDECODE") != "" || os.Getenv("CLAUDE_CODE") != "" {
		return HarnessClaude
	}
	if codexEnvSessionID() != "" {
		return HarnessCodex
	}
	if strings.TrimSpace(os.Getenv("GEMINI_SESSION_ID")) != "" {
		return HarnessGemini
	}
	if antigravityEnvSessionID() != "" {
		return HarnessAntigravity
	}
	return ""
}

// HarnessNativeEnvSessionID returns the live session/thread ID stamped by the
// current harness. The harness comes from DetectEnvHarness: the launcher's
// WIPNOTE_HARNESS stamp first, then the harness's own environment markers, so
// a plugin-only Codex desktop task (no wipnote launcher) still resolves its
// CODEX_THREAD_ID (issue #148). When a non-Claude harness is detected, the
// harness-native ID is preferred over WIPNOTE_SESSION_ID because the latter may
// be inherited (stale) from a parent Claude orchestrator shell (issue #144).
// Returns "" when no harness-native ID is found.
//
// Under Claude Code the native id is CLAUDE_CODE_SESSION_ID (fallback
// CLAUDE_SESSION_ID): it is the session_id the PreToolUse hook receives, and in
// child sessions it can differ from WIPNOTE_SESSION_ID, which is inherited from
// the parent's CLAUDE_ENV_FILE. Claiming under WIPNOTE_SESSION_ID there made
// the claim invisible to the work-item gate (issue #125).
//
// Precedence: CLAUDE_CODE_SESSION_ID / CODEX_THREAD_ID (then CODEX_SESSION_ID)
// / GEMINI_SESSION_ID / ANTIGRAVITY_SESSION_ID depending on the detected harness.
func HarnessNativeEnvSessionID() string {
	switch DetectEnvHarness() {
	case HarnessClaude:
		return claudeEnvSessionID()
	case HarnessCodex:
		return codexEnvSessionID()
	case HarnessGemini:
		return strings.TrimSpace(os.Getenv("GEMINI_SESSION_ID"))
	case HarnessAntigravity:
		return antigravityEnvSessionID()
	}
	return ""
}

// antigravityEnvSessionID returns the Antigravity conversation id from the
// environment. bug-46edc37b: agy 1.5.19 sets ANTIGRAVITY_CONVERSATION_ID in its
// tool shells and hooks, and wipnote read only ANTIGRAVITY_SESSION_ID. A
// `wipnote feature start` in an agy shell then claimed under another session,
// and the work item guard found no claim. The older name stays as a fallback.
func antigravityEnvSessionID() string {
	for _, key := range []string{"ANTIGRAVITY_CONVERSATION_ID", "ANTIGRAVITY_SESSION_ID"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

// sessionIDPattern is the shape a harness session id must have to be trusted
// from the environment: a UUID, a Codex-style ULID, or any similar opaque
// token — no whitespace, path separators or shell metacharacters.
var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// claudeEnvSessionID returns the Claude Code session id from the environment
// (CLAUDE_CODE_SESSION_ID, then CLAUDE_SESSION_ID), normalised from Claude's
// path-style form and validated with sessionIDPattern. Returns "" when neither
// variable carries a usable id.
func claudeEnvSessionID() string {
	for _, key := range []string{"CLAUDE_CODE_SESSION_ID", "CLAUDE_SESSION_ID"} {
		sid := NormaliseSessionID(strings.TrimSpace(os.Getenv(key)))
		if sessionIDPattern.MatchString(sid) {
			return sid
		}
	}
	return ""
}

func containsSlash(s string) bool {
	for _, c := range s {
		if c == '/' {
			return true
		}
	}
	return false
}

// activeSessionFile is the minimal JSON shape read from .wipnote/.active-session.
// We duplicate just the fields we need here to avoid importing internal/hooks
// (which would create an import cycle).
type activeSessionFile struct {
	Harness   string `json:"harness"`
	SessionID string `json:"session_id"`
}

// readActiveSessionID reads the session_id field from .wipnote/.active-session.
// Returns empty string when the file doesn't exist or can't be parsed.
func readActiveSessionID(projectDir string) string {
	path := filepath.Join(projectDir, ".wipnote", ".active-session")
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var f activeSessionFile
	if err := json.Unmarshal(b, &f); err != nil {
		return ""
	}
	if !ActiveSessionMatches(f.Harness, DetectEnvHarness()) {
		return ""
	}
	return f.SessionID
}

// ActiveSessionMatches accepts legacy untagged entries and unknown callers.
func ActiveSessionMatches(entry, caller string) bool {
	return entry == "" || caller == "" || entry == caller
}

// codexEnvSessionID returns the Codex thread ID that shell commands see.
// CODEX_THREAD_ID is the current thread, which is the session_id Codex hooks
// receive; a subagent thread has its own. CODEX_SESSION_ID is the root
// thread's ID, shared by every thread of the session. Codex drops
// CODEX_THREAD_ID when an exec request carries no thread, so the root ID is
// the fallback: it still names a real session wipnote has seen.
func codexEnvSessionID() string {
	if v := strings.TrimSpace(os.Getenv("CODEX_THREAD_ID")); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("CODEX_SESSION_ID"))
}
