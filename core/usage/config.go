// Package usage measures what Claude Code sessions cost and holds the levers
// wipnote pulls to keep their context small: clipping big tool output,
// bounding large Read calls, writing a handoff before a session gets huge,
// and warning before a cold resume rewrites the whole cache.
//
// Every lever is visible (the user sees what wipnote did and why), can be
// switched off by one config key, never blocks a prompt, and never loses
// information: anything trimmed stays recoverable from a file.
package usage

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
)

// ConfigSection is the key of the usage object in wipnote's layered config
// (~/.wipnote/config.json, .wipnote/config.json, .wipnote/config.local.json).
const ConfigSection = "usage"

// KillSwitchEnv turns every lever off at once when set to 0, off or false.
const KillSwitchEnv = "WIPNOTE_USAGE_GUARD"

// Preserve invalid values for the warning. Decoding straight into a string
// would silently leave the default auto mode on for a boolean or null.
type FreshMode string

const (
	FreshAuto FreshMode = "auto"
	FreshAsk  FreshMode = "ask"
	FreshOff  FreshMode = "off"
)

func (m *FreshMode) UnmarshalJSON(data []byte) error {
	var text string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
	} else {
		text = string(data)
	}
	*m = FreshMode(text)
	return nil
}

// Asks reports whether the store asks the person at the threshold. Any value
// but auto and off means ask.
func (m FreshMode) Asks() bool { return m != FreshAuto && !m.Off() }

// Off reports whether the store switches no session.
func (m FreshMode) Off() bool { return m == FreshOff }

// Config holds one switch per lever plus its thresholds. Keys are flat so the
// layered config merges them one by one. A missing key keeps its default.
type Config struct {
	FreshStart FreshMode `json:"fresh_start"`
	// Monitor (zero context cost).
	Statusline      bool `json:"statusline"`
	StatuslineAmber int  `json:"statusline_amber_tokens"`
	StatuslineRed   int  `json:"statusline_red_tokens"`

	// Bash output clipping (PreToolUse rewrite to `wipnote clip --`).
	ClipBash      bool     `json:"clip_bash"`
	ClipHeadLines int      `json:"clip_head_lines"`
	ClipTailLines int      `json:"clip_tail_lines"`
	ClipMaxLines  int      `json:"clip_max_lines"`
	ClipMaxBytes  int      `json:"clip_max_bytes"`
	ClipCommands  []string `json:"clip_commands"`
	// ClipBashModes are the permission modes the wrapper works in. Claude
	// Code checks permission rules against the rewritten command (verified
	// with 2.1.346, 2026-12-12: an allowed `echo` rewritten to `touch` asked
	// for approval), so in default mode a wrapped command would lose a
	// `Bash(go test:*)` allow rule and prompt. Hence only modes that do not
	// match rules by prefix.
	ClipBashModes []string `json:"clip_bash_modes"`

	// Read bounding (PreToolUse adds a limit to a large file read).
	ReadLimit      bool `json:"read_limit"`
	ReadLimitBytes int  `json:"read_limit_bytes"`
	ReadLimitLines int  `json:"read_limit_lines"`

	// MCP and browser output clipping (PostToolUse updatedToolOutput).
	ClipMCP      bool `json:"clip_mcp"`
	ClipMCPChars int  `json:"clip_mcp_chars"`

	// Handoff before the session gets huge.
	Handoff           bool  `json:"handoff"`
	HandoffThresholds []int `json:"handoff_thresholds"`

	// Cold-resume advisory.
	ColdResume           bool `json:"cold_resume"`
	ColdResumeMinContext int  `json:"cold_resume_min_context"`
	// ColdResumeBlock holds the first prompt sent to a cold session, once per
	// idle gap, so it costs nothing until the user picks a fresh start or
	// sends it again (needs cold_resume).
	ColdResumeBlock bool `json:"cold_resume_block"`
	// FreshSessionTokens is what a fresh session is assumed to write to the
	// cache first, until MinSample fresh sessions were measured (EstimateFresh).
	FreshSessionTokens int `json:"fresh_session_tokens"`

	// Delegation hint at session start.
	DelegateHint bool `json:"delegate_hint"`
}

// DefaultClipCommands are the known-noisy command prefixes the Bash wrapper
// clips. Grow the list from `wipnote usage --actions`, which counts how often
// each prefix actually clipped.
var DefaultClipCommands = []string{
	"go test", "go build", "go vet", "go run", "scripts/go-test-streaming.sh",
	"npm test", "npm run test", "npm run build", "npm run lint", "npx jest", "npx vitest",
	"yarn test", "yarn build", "pnpm test", "pnpm build", "bun test",
	"pytest", "python -m pytest", "python3 -m pytest", "uv run pytest", "tox",
	"cargo test", "cargo build", "cargo clippy", "make", "cmake --build",
	"mvn", "gradle", "./gradlew", "dotnet test", "dotnet build", "tsc", "eslint",
	"git log", "git diff", "git show",
	"find", "cat", "grep -r", "grep -R", "grep -rn", "grep -Rn", "rg", "ls -R", "tree",
	"docker logs", "journalctl", "kubectl logs",
}

// ClipsInMode reports whether the Bash wrapper may rewrite a command in
// permission mode.
func (c Config) ClipsInMode(mode string) bool {
	for _, m := range c.ClipBashModes {
		if m == mode || m == "*" {
			return true
		}
	}
	return false
}

// DefaultConfig is every lever on with the thresholds the 30-day baseline
// suggested (amber at 250k context, red and second handoff at 500k).
func DefaultConfig() Config {
	return Config{
		Statusline: true, StatuslineAmber: 250_000, StatuslineRed: 500_000,
		ClipBash: true, ClipHeadLines: 60, ClipTailLines: 40, ClipMaxLines: 200, ClipMaxBytes: 24_000,
		ClipCommands: DefaultClipCommands, ClipBashModes: []string{"bypassPermissions", "auto"},
		ReadLimit: true, ReadLimitBytes: 100_000, ReadLimitLines: 600,
		ClipMCP: true, ClipMCPChars: 40_000,
		FreshStart: FreshAuto, Handoff: true, HandoffThresholds: []int{250_000, 500_000},
		ColdResume: true, ColdResumeBlock: true, ColdResumeMinContext: 100_000, FreshSessionTokens: 30_000,
		DelegateHint: true,
	}
}

// LoadConfig merges the usage section of the layered config over the
// defaults. projectDir is the folder that holds .wipnote/ ("" reads only the
// user file). The kill switch turns every lever off.
func LoadConfig(projectDir string) Config {
	cfg := DefaultConfig()
	paths.ReadLayeredConfig(projectDir, paths.LayeredOptions{Section: ConfigSection}, &cfg)
	if killed() {
		cfg.Statusline, cfg.ClipBash, cfg.ReadLimit, cfg.ClipMCP = false, false, false, false
		cfg.Handoff, cfg.ColdResume, cfg.ColdResumeBlock, cfg.DelegateHint = false, false, false, false
	}
	return cfg.sane()
}

func killed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(KillSwitchEnv))) {
	case "0", "off", "false", "no":
		return true
	}
	return false
}

// sane replaces nonsensical numbers with defaults so a typo in config can
// never make a lever clip everything or nothing.
func (c Config) sane() Config {
	d := DefaultConfig()
	fix := func(v *int, def int) {
		if *v <= 0 {
			*v = def
		}
	}
	fix(&c.StatuslineAmber, d.StatuslineAmber)
	fix(&c.StatuslineRed, d.StatuslineRed)
	fix(&c.ClipHeadLines, d.ClipHeadLines)
	fix(&c.ClipTailLines, d.ClipTailLines)
	fix(&c.ClipMaxLines, d.ClipMaxLines)
	fix(&c.ClipMaxBytes, d.ClipMaxBytes)
	fix(&c.ReadLimitBytes, d.ReadLimitBytes)
	fix(&c.ReadLimitLines, d.ReadLimitLines)
	fix(&c.ClipMCPChars, d.ClipMCPChars)
	fix(&c.ColdResumeMinContext, d.ColdResumeMinContext)
	fix(&c.FreshSessionTokens, d.FreshSessionTokens)
	if c.ClipMaxLines < c.ClipHeadLines+c.ClipTailLines {
		c.ClipMaxLines = c.ClipHeadLines + c.ClipTailLines
	}
	return c
}
