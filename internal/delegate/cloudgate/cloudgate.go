// Package cloudgate decides whether a command that wipnote is about to start
// keeps its work on this computer. Every place that starts a vendor's tool calls
// Admit with the final words of the command, after all flags, containers and
// defaults are resolved. Only a caller with a Pass may start one that does not.
//
// It allows what it knows to be local and refuses the rest. So it needs no list
// of cloud spellings, and a flag that a tool adds later is refused until it is
// known here.
package cloudgate

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/shakestzd/wipnote/internal/delegate/container"
)

// ErrRefused is every refusal of this package.
var ErrRefused = errors.New("this call could send work to the cloud unchecked")

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: %s. For the cloud, use delegate run -- codex exec --cloud PROMPT for a review, or delegate spawn NAME --cloud for a worker",
		ErrRefused, fmt.Sprintf(format, a...))
}

// Pass lets one start through to a vendor cloud. The zero value does not.
type Pass struct{ granted bool }

// Grant returns a Pass. Only the cloud service calls it, after the environment
// was proved, the text was checked and a slot was taken.
func Grant() Pass { return Pass{granted: true} }

// Admit is the gate at a process start: a command that may leave this computer
// needs a Pass.
func Admit(p Pass, argv []string) error {
	if p.granted {
		return nil
	}
	return Check(argv)
}

// harnesses are the launchers of a worker and the flags of the tool each starts.
var harnesses = map[string]table{"claude": claudeFlags, "codex": codexFlags, "antigravity": agyFlags}

// Worker is the launcher command of a worker with these words for its tool, as
// far as Check needs it.
func Worker(harness string, words []string) []string {
	return append([]string{"wipnote", harness, "--in-place", "--"}, words...)
}

// Check refuses a command that is not known to stay on this computer.
func Check(argv []string) error {
	if inside, ok := container.Inner(argv); ok {
		argv = inside
	}
	if len(argv) == 0 {
		return refuse("there is no command")
	}
	args := argv[1:]
	switch filepath.Base(argv[0]) {
	case "claude":
		return checkClaude(args)
	case "ccx":
		if len(args) == 0 || args[0] != "task" {
			return refuse("only ccx task is known to run here")
		}
		return checkClaude(args[1:])
	case "codex":
		if len(args) == 0 || !slices.Contains([]string{"exec", "e", "review"}, args[0]) {
			return refuse("only codex exec and codex review are known to run here")
		}
		_, err := codexFlags.parse(args[1:])
		return err
	case "agy", "antigravity":
		_, err := agyFlags.parse(doubleDashes(args))
		return err
	}
	if len(args) > 1 && harnesses[args[0]] != nil && args[1] == "--in-place" {
		return checkLauncher(args[0], args[1:])
	}
	return refuse("%s is not a program that is known to run here", filepath.Base(argv[0]))
}

// checkClaude reads claude's words. A prompt that is a command's name runs that
// command, so a first word alone must be the whole prompt and no such name.
func checkClaude(args []string) error {
	words, err := claudeFlags.parse(args)
	if err != nil {
		return err
	}
	if err := checkClaudeWords(words); err != nil {
		return err
	}
	if len(words.operands) == 0 || !bare(words.operands[0]) {
		return nil
	}
	if first := words.operands[0]; slices.Contains(ClaudeCommands, first) {
		return refuse("claude runs %q as a command", first)
	}
	if len(words.operands) > 1 {
		return refuse("claude may run the first word as a command. Quote the whole prompt")
	}
	return nil
}

// ClaudeCommands are claude's own commands. None of them is a print run.
var ClaudeCommands = strings.Split("mcp|plugin|plugins|auth|agents|attach|auto-mode|daemon|doctor|gateway|import|install|logs|purge|remote-control|respawn|rm|self-hosted-runner|setup-token|stop|kill|ultrareview|update", "|")

// CloudSession is the pattern of how the name of a cloud session starts: an id or a link.
const CloudSession = `^(session_|cse_|https?://)`

var (
	cloudSession = regexp.MustCompile(CloudSession)
	// cloudSlash are claude's slash commands that start or open a cloud session.
	cloudSlash = regexp.MustCompile(`^\s*/(ultrareview|ultraplan|teleport|tp|remote-control|rc|web-setup|(code-)?review\s(.*\s)?ultra)(\s|$)`)
)

// checkClaudeWords checks what claude's known flags and prompts name.
func checkClaudeWords(words parsed) error {
	for _, id := range append(words.values["--resume"], words.values["-r"]...) {
		if cloudSession.MatchString(id) {
			return refuse("--resume names a cloud session")
		}
	}
	for _, w := range words.operands {
		if cloudSlash.MatchString(w) {
			return refuse("the prompt is a slash command that starts a cloud session")
		}
	}
	return nil
}

// checkLauncher checks the start of a worker: wipnote's own flags, then the
// words for the tool after the --. The brief is always a sentence, so a single
// word there can only be a command.
func checkLauncher(harness string, args []string) error {
	own, rest := args, []string(nil)
	if i := slices.Index(args, "--"); i >= 0 {
		own, rest = args[:i], args[i+1:]
	}
	flags, err := launcherFlags.parse(own)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(flags.values["--resume"], cloudSession.MatchString) {
		return refuse("--resume names a cloud session")
	}
	if harness == "antigravity" {
		rest = doubleDashes(rest)
	}
	words, err := harnesses[harness].parse(rest)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(words.operands, bare) {
		return refuse("%s may run a single word after -- as a command", harness)
	}
	if harness == "claude" {
		return checkClaudeWords(words)
	}
	return nil
}

// liveCommand is a text that a tool's input box can run: a slash command, a shell
// line after !, or a prompt that & sends to the cloud. A path has a second slash.
var liveCommand = regexp.MustCompile(`^(/[^/\s]*(\s|$)|[!&])`)

// CheckMessage is the gate for text that wipnote types into a live worker with no
// words of its own before it. It refuses every command and not only the known cloud
// ones, because a tool completes a short name and adds new ones. It also refuses
// control characters, which can clear the line or submit it early, and an invisible
// character at the start, which hides a command from a reader and from this check.
func CheckMessage(text string) error {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return fmt.Errorf("%w: the text holds a control character, which the worker's input box can read as a key", ErrRefused)
	}
	// A visible format sign is skipped too, because a tool can drop it and run the rest.
	start := strings.TrimLeftFunc(text, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsGraphic(r) || invisible(r) })
	if hides(strings.TrimSuffix(text, start), start) {
		return fmt.Errorf("%w: the text starts with an invisible character, which can hide a command. Start with a word", ErrRefused)
	}
	if liveCommand.MatchString(start) {
		return fmt.Errorf("%w: the text starts with %c, which the worker's tool can run as a command. Start with a word", ErrRefused, start[0])
	}
	return nil
}

// hides reports whether lead, the part of a text before its first visible character,
// can hide a command in rest. Right-to-left text can start with a direction mark, so
// that alone is no reason, unless a slash or nothing visible follows.
func hides(lead, rest string) bool {
	if strings.ContainsFunc(lead, func(r rune) bool { return invisible(r) && !directionMark(r) }) {
		return true
	}
	return strings.ContainsFunc(lead, directionMark) && (rest == "" || rest[0] == '/')
}

// directionMark reports whether r only sets the direction of the text after it.
func directionMark(r rune) bool {
	return r == '\u200e' || r == '\u200f' || '\u2066' <= r && r <= '\u2069'
}

// invisible reports whether r shows nothing of its own at the start of a text and is
// no space: the format characters, what Unicode calls default ignorable, the empty
// braille pattern, and every combining mark, because it has no letter to sit on. The
// signs that Unicode prepends to a number, such as U+06DD, are visible formats.
func invisible(r rune) bool {
	if unicode.Is(unicode.Prepended_Concatenation_Mark, r) {
		return false
	}
	return r == '\u2800' || unicode.In(r, unicode.Cf, unicode.M, unicode.Other_Default_Ignorable_Code_Point)
}

// doubleDashes writes agy's one-dash flags with two.
func doubleDashes(args []string) []string {
	out := slices.Clone(args)
	for i, w := range out {
		if isFlag(w) && !strings.HasPrefix(w, "--") {
			out[i] = "-" + w
		}
	}
	return out
}

// bare reports whether w is one plain word.
func bare(w string) bool { return w != "-" && !strings.ContainsFunc(w, unicode.IsSpace) }

// isFlag reports whether a tool can read w as a flag. A text that starts with a
// dash has a space in its first part.
func isFlag(w string) bool {
	name, _, _ := strings.Cut(w, "=")
	return len(w) > 1 && w != "--" && w[0] == '-' && !strings.ContainsFunc(name, unicode.IsSpace)
}
