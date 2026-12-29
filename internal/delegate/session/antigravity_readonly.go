package session

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// agy reads its flags with Go's flag package (probed on agy 1.6.4): one dash
// or two, a value after "=" or in the next word, and the last of a repeated
// flag wins. These lists say which flags take a value, so a prompt that looks
// like a flag is not read as one.
var (
	agyBoolFlags = strings.Fields("c continue dangerously-skip-permissions disable-slash-commands hub new-project no-server " +
		"remote-agent remote-control sandbox server version")
	agyValueFlags = strings.Fields("add-dir agent conversation effort hub-port i input-format json-schema log-file mode model " +
		"output-format p print print-timeout project prompt prompt-interactive r resume settings v")
	// agyWritingModes are the --mode values that may change files.
	agyWritingModes = []string{"accept-edits", "auto"}
)

// agyChoices are what an agy argv says about the session's own limits. A nil
// pointer is a flag that was not given.
type agyChoices struct {
	mode            *string
	sandbox         *bool
	ownSettings     bool // --settings, which replaces the one that carries a grant
	skipPermissions bool // --dangerously-skip-permissions, whatever its value
}

// agyMayWrite reports that nothing limits the session to reading: not a flag,
// and not the user's saved setting that the flags leave in force. --sandbox and
// its saved form count as read-only, as delegate run's help says. Anything
// wipnote cannot read for certain counts as a limit.
func agyMayWrite(flags []string, settingsPath string) bool {
	c, clear := agyChoicesOf(flags)
	if !clear || c.ownSettings {
		return false
	}
	saved, ok := agySaved(settingsPath)
	if !ok {
		return false
	}
	if c.mode == nil {
		var mode string
		if raw, set := saved["agentMode"]; set && json.Unmarshal(raw, &mode) != nil {
			return false
		}
		// agy saves its Default mode, which asks before a write, as "".
		if mode != "" {
			c.mode = &mode
		}
	}
	if c.sandbox == nil {
		c.sandbox = new(bool)
		if raw, set := saved["enableTerminalSandbox"]; set && json.Unmarshal(raw, c.sandbox) != nil {
			return false
		}
	}
	return !*c.sandbox && (c.mode == nil || slices.Contains(agyWritingModes, *c.mode))
}

// agyChoicesOf reads args as agy does, up to a "--". It is not clear for that
// "--" or for a unit that is not clear. It still reads on after such a unit, so
// a later choice is not missed.
func agyChoicesOf(args []string) (c agyChoices, clear bool) {
	clear = !slices.Contains(args, "--")
	for _, u := range agyUnits(args) {
		clear = clear && agyUnitClear(u)
		value := u.value()
		switch u.name {
		case "sandbox":
			_, _, joined := agyFlag(u.words[0])
			on, _ := strconv.ParseBool(value)
			on = on || !joined
			c.sandbox = &on
		case "dangerously-skip-permissions":
			c.skipPermissions = true
		case "mode":
			c.mode = &value
		case "settings":
			c.ownSettings = true
		}
	}
	return c, clear
}

// agyUnits splits args, up to a "--", into flags with their values, as agy
// does: a flag that takes a value takes the next word, whatever it looks like.
// A word that belongs to no flag stays with the flag before it.
func agyUnits(args []string) []flagUnit {
	var out []flagUnit
	args = ownFlags(args)
	for i := 0; i < len(args); i++ {
		name, _, joined := agyFlag(args[i])
		if name == "" && len(out) > 0 {
			out[len(out)-1].words = append(out[len(out)-1].words, args[i])
			continue
		}
		u := flagUnit{name: name, words: []string{args[i]}}
		if slices.Contains(agyValueFlags, name) && !joined && i+1 < len(args) {
			i++
			u.words = append(u.words, args[i])
		}
		out = append(out, u)
	}
	return out
}

// agyUnitClear is false for an unknown flag, a flag with no value, a boolean
// agy refuses, or a word where agy would stop.
func agyUnitClear(u flagUnit) bool {
	_, value, joined := agyFlag(u.words[0])
	switch {
	case slices.Contains(agyBoolFlags, u.name):
		_, err := strconv.ParseBool(value)
		return len(u.words) == 1 && (!joined || err == nil)
	case slices.Contains(agyValueFlags, u.name):
		return joined && len(u.words) == 1 || !joined && len(u.words) == 2
	}
	return false
}

// agyFlag splits -name, --name and either with =value. The name is empty for a
// word that is no flag, where agy stops reading flags.
func agyFlag(word string) (name, value string, joined bool) {
	name, found := strings.CutPrefix(word, "-")
	if !found {
		return "", "", false
	}
	return strings.Cut(strings.TrimPrefix(name, "-"), "=")
}
