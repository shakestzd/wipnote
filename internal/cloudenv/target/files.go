package target

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
)

const (
	// SetupFile and VariablesFile are the names of the exported files.
	SetupFile     = "wipnote-cloud-setup.sh"
	VariablesFile = "wipnote-cloud-variables.env"

	// WorkDir is where the setup script keeps its report, logs and checkout.
	WorkDir = "/var/tmp"

	reportFile = "wipnote-cloud-setup.txt"
)

// setupHead takes the environment's name, the report and the checkout.
const setupHead = `#!/usr/bin/env bash
# Setup script for the "%s" cloud environment, written by
# "wipnote cloud env export". Change the definition instead of this file.
#
# It always exits 0, because a non-zero exit can stop a session from starting.
# Each step has a time limit. Its exit code and seconds go to $REPORT, and its
# output goes to a log beside the report.
#
# shellcheck disable=SC2016,SC2329  # step expands the commands and calls the functions
set -uo pipefail

REPORT=%s
STEP_LIMIT=120
`

// setupStep defines step. A step reads no input, so it cannot wait for any.
const setupStep = `
as_root() {
  if [[ $(id -u) == 0 ]]; then "$@"; else sudo -n "$@"; fi
}

# Keep the plugin files in the session user's home.
install_wipnote() {
  local bin="$HOME/.local/bin"
  if [[ $(id -u) == 0 ]]; then bin=/usr/local/bin; fi
  WIPNOTE_BIN_DIR="$bin" WIPNOTE_SETUP_STRICT=1 bash "$1" || return $?
  if [[ $bin != /usr/local/bin && :$PATH: != *":$bin:"* ]]; then
    as_root install -m 755 "$bin/wipnote" /usr/local/bin/wipnote || return $?
  fi
  local installed active
  installed=$("$bin/wipnote" version) || return 1
  active=$(wipnote version) || active=unavailable
  # Only the first line identifies the release. Update notices can change.
  installed=${installed%%$'\n'*}
  active=${active%%$'\n'*}
  if [[ -z $installed || $installed != "$active" ]]; then
    echo "Installed: $installed. On PATH: $active" >&2
    return 1
  fi
}
export -f as_root install_wipnote

# step NAME FOLDER COMMAND runs one step and records its outcome.
step() {
  local name="$1" dir="$2" command="$3" start=$SECONDS rc=0
  (cd "$dir" && timeout --kill-after=10 "$STEP_LIMIT" bash -o pipefail -c "$command") \
    >"${REPORT%/*}/wipnote-setup-$name.log" 2>&1 </dev/null || rc=$?
  printf '%s rc=%d seconds=%d\n' "$name" "$rc" "$((SECONDS - start))" >>"$REPORT"
}

: >"$REPORT"
rm -rf "$CHECKOUT"
`

const setupTail = `
rm -rf "$CHECKOUT"
printf 'total seconds=%d\n' "$SECONDS" >>"$REPORT"
cat "$REPORT"
exit 0
`

// SetupScript is the script that prepares the environment. It keeps its files
// in workDir, which is WorkDir outside tests.
func SetupScript(d definition.Definition, workDir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, setupHead, d.Name, definition.ShellWord(path.Join(workDir, reportFile)))
	if len(d.Variables) > 0 {
		b.WriteString("\n# The environment sets its variables after this script, and the steps need them.\n")
	}
	for _, name := range slices.Sorted(maps.Keys(d.Variables)) {
		fmt.Fprintf(&b, "export %s=%s\n", name, definition.ShellWord(d.Variables[name]))
	}
	fmt.Fprintf(&b, "\n# A copy of the project, for the steps that need its files.\nexport CHECKOUT=%s\n",
		definition.ShellWord(path.Join(workDir, "wipnote-cloud-checkout")))
	b.WriteString(setupStep)
	if len(d.Steps) > 0 {
		b.WriteString("\n")
	}
	for _, s := range d.Steps {
		dir := "."
		if s.Dir != "" {
			dir = `"$CHECKOUT"/` + definition.ShellWord(s.Dir)
		}
		fmt.Fprintf(&b, "step %s %s %s\n", s.Name, dir, definition.ShellWord(s.Run))
	}
	b.WriteString(setupTail)
	return b.String()
}

// Variables is the variables file: one KEY=value line each.
func Variables(d definition.Definition) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(d.Variables)) {
		fmt.Fprintf(&b, "%s=%s\n", name, envValue(d.Variables[name]))
	}
	return b.String()
}

// envValue quotes a value that an .env file would otherwise change: an
// unquoted # starts a comment. A definition never holds both kinds of quote.
func envValue(value string) string {
	if !strings.ContainsAny(value, `#'"`) && strings.TrimSpace(value) == value {
		return value
	}
	if strings.Contains(value, "'") {
		return `"` + value + `"`
	}
	return "'" + value + "'"
}
