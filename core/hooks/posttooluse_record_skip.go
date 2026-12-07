package hooks

import "regexp"

// recordSkipToolPattern names the page data tools the record hook ignores: a
// mod calls them itself through $.tool.call, the luladoc page polls with
// ArtifactData every few seconds, and recording each poll started a process
// and grew the session log by tens of thousands of lines (bug-1cd6a8aa).
// Claude Code's hook payload has no field that tells a mod's call from the
// model's, so a model's own Artifact call is skipped too.
//
// It is the one list: the Go guard and the Claude matcher both derive from it.
// Keep it free of lookarounds, since Go's regexp must compile it.
const recordSkipToolPattern = `(?:ArtifactData|Artifact|mcp__.+__db_\w+)`

var recordSkipToolRE = regexp.MustCompile(`^` + recordSkipToolPattern + `$`)

// recordSkipsTool reports whether the record hook ignores this tool name.
func recordSkipsTool(name string) bool {
	return recordSkipToolRE.MatchString(name)
}

// RecordHookMatcher is the Claude PostToolUse matcher for the record hook. It
// is a JavaScript regular expression whose negative lookahead matches every
// tool name except the skipped ones, so Claude Code does not start the
// process for them. packages/plugin-core/manifest.json must hold this value.
func RecordHookMatcher() string {
	return `^(?!` + recordSkipToolPattern + `$)`
}
