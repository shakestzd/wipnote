package hooks

import "strings"

// This file holds the Claude-specific MECHANICS for bug-190950e0: `wipnote
// (feature|bug|spike) (start|complete|reopen)`, run as a Bash command inside
// a dispatched subagent, always wrote its claim under the __root__ sentinel
// instead of the subagent's real identity, because that CLI invocation is a
// plain shell command with no CloudEvent of its own to read an agent_id
// from — it falls back to os.Getenv("WIPNOTE_AGENT_ID"), which the
// undocumented, empirically-unreliable CLAUDE_ENV_FILE mechanism was
// supposed to seed and does not (see feat-7ee73444 research).
//
// The fix is Claude Code's own documented, reliable pairing instead: every
// PreToolUse hook fired inside a subagent carries a real, distinguishing
// agent_id on the CloudEvent (code.claude.com/docs/en/hooks, "Common input
// fields" — "agent_id: Unique identifier for the subagent. Present only when
// the hook fires inside a subagent call."), and PreToolUse can rewrite a
// tool's arguments before it runs via hookSpecificOutput.updatedInput (same
// page, PreToolUse section). This file rewrites a matching Bash command to
// prefix it with WIPNOTE_AGENT_ID=<agentID>.
//
// This file is intentionally Claude-only and knows it: the harness-neutral
// decision of WHETHER to call into this rewrite at all lives in
// agent_identity.go's AgentIdentityAdapter seam, and
// agent_identity_claude.go is the only caller of
// rewriteWipnoteClaimCommandsForAgent below. Nothing here should be called
// directly from the shared PreToolUse path.
//
// This is a high-blast-radius rewrite path — it can alter arbitrary user
// shell commands — so every helper below is deliberately conservative:
// it only ever touches a command it can anchor with high confidence, and
// leaves everything else byte-for-byte untouched.

// Match only commands that use the acting agent's claims.
func usesAgentClaims(args string) bool {
	fields := dropProjectDirFlag(tokenizeShellWords(args))
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
	case "task", "who":
		return true
	case "feature", "bug", "spike", "track":
	default:
		return false
	}
	if len(fields) < 2 {
		return false
	}
	switch fields[1] {
	case "start", "complete":
		return true
	case "reopen":
		return fields[0] != "track"
	case "create":
		for _, word := range fields[2:] {
			if word == "--start" || word == "--start=true" {
				return true
			}
		}
	}
	return false
}

// dropProjectDirFlag removes the persistent flag, which the command line
// accepts before, between and after the command words.
func dropProjectDirFlag(words []string) []string {
	var kept []string
	for i := 0; i < len(words); i++ {
		switch {
		case words[i] == "--project-dir":
			i++ // its value
		case !strings.HasPrefix(words[i], "--project-dir="):
			kept = append(kept, words[i])
		}
	}
	return kept
}

// rewriteWipnoteClaimCommandsForAgent prefixes each matching shell segment with
// "WIPNOTE_AGENT_ID=<agentID> " so the CLI process resolves the correct
// per-subagent claim owner instead of falling back to __root__.
//
// Returns the (possibly unmodified) command and whether any rewrite was
// applied. Deliberately conservative:
//
//   - No-op when agentID or cmd is empty. The root session legitimately has
//     no distinct agent id and must keep resolving to __root__ — this must
//     never emit "WIPNOTE_AGENT_ID=" with an empty value.
//   - No-op for the ENTIRE command when a heredoc redirection ("<<") appears
//     anywhere in it. The segment splitter below has no concept of a heredoc
//     body, so a wipnote-shaped line inside one would otherwise be
//     misidentified as a top-level command. Refusing the whole command is a
//     small, deliberate loss of coverage in exchange for ruling out an
//     entire class of corruption.
//   - Matching is anchored on the first token of each top-level segment
//     (after skipping leading VAR=value assignments, mirroring
//     segmentStartsWithWipnoteCLI's tokenisation) and the command name.
//   - Only the matched segment is rewritten, via a targeted insertion at the
//     exact byte offset immediately before its "wipnote" token — every other
//     segment, separator, and byte of whitespace in the original string is
//     preserved exactly. This is why the implementation locates each
//     already-known segment back inside the original string (via a
//     forward-only cursor) rather than reassembling the command from parts.
func rewriteWipnoteClaimCommandsForAgent(cmd, agentID string) (string, bool) {
	if agentID == "" || strings.TrimSpace(cmd) == "" {
		return cmd, false
	}
	if strings.Contains(cmd, "<<") {
		return cmd, false // heredoc present anywhere — refuse to touch the command at all
	}

	segments := splitShellCommandSegments(cmd)
	if len(segments) == 0 {
		return cmd, false
	}

	prefix := "WIPNOTE_AGENT_ID=" + agentID + " "
	result := cmd
	cursor := 0
	rewrote := false
	for _, seg := range segments {
		idx := strings.Index(result[cursor:], seg)
		if idx < 0 {
			// Should not happen — splitShellCommandSegments only returns
			// trimmed substrings of cmd in order. Be safe and stop rather
			// than risk misplacing a rewrite.
			break
		}
		absStart := cursor + idx
		cursor = absStart + len(seg)

		insertAt, ok := wipnoteClaimCommandInsertOffset(seg)
		if !ok {
			continue
		}
		abs := absStart + insertAt
		result = result[:abs] + prefix + result[abs:]
		cursor += len(prefix)
		rewrote = true
	}
	if !rewrote {
		return cmd, false
	}
	return result, true
}

// wipnoteClaimCommandInsertOffset returns the byte offset (relative to seg,
// the raw untrimmed segment text as returned by splitShellCommandSegments)
// immediately before the "wipnote" token, when seg's leading tokens — after
// skipping leading assignments — identify a command that uses claims.
func wipnoteClaimCommandInsertOffset(seg string) (int, bool) {
	pos := 0
	for {
		for pos < len(seg) && isShellFieldSpace(seg[pos]) {
			pos++
		}
		tokenStart := pos
		for pos < len(seg) && !isShellFieldSpace(seg[pos]) {
			pos++
		}
		token := seg[tokenStart:pos]
		if token == "" {
			return 0, false
		}
		if strings.Contains(token, "=") && !strings.HasPrefix(token, "-") {
			continue // leading env-var assignment (e.g. FOO=bar) — keep scanning
		}
		if token != "wipnote" && !strings.HasSuffix(token, "/wipnote") {
			return 0, false
		}
		return tokenStart, usesAgentClaims(seg[pos:])
	}
}

// isShellFieldSpace matches the whitespace strings.Fields itself splits on
// for the ASCII range this scanner cares about (shell command text). Kept
// narrow and local to this file rather than reusing unicode.IsSpace so the
// tokenisation here stays byte-offset-exact and trivially auditable.
func isShellFieldSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}
