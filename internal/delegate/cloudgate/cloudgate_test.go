package cloudgate

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/container"
)

// away are the recorded flags that leave this computer: a cloud session, a
// remote server, or another app. Every other recorded flag is local.
var away = map[string][]string{
	"claude": {"--cloud", "--environment", "--remote", "--ref", "--teleport", "--remote-control", "--rc",
		"--remote-control-session-name-prefix", "--desktop", "--sdk-url", "--attach-serve"},
	"codex": {"--cloud", "--env", "--remote", "--remote-auth-token-env"},
}

type recordedFlag struct{ name, values string }

// recordedFlags reads the recorded flags of a real tool. The files do not end in
// .txt, which .gitignore drops.
func recordedFlags(t *testing.T, tool string) []recordedFlag {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", tool+"-flags.list"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []recordedFlag
	for s := bufio.NewScanner(f); s.Scan(); {
		if name, values, ok := strings.Cut(s.Text(), " "); ok && name != "#" {
			out = append(out, recordedFlag{name, values})
		}
	}
	if len(out) < 50 {
		t.Fatalf("%d recorded flags of %s", len(out), tool)
	}
	return out
}

// spellings are the ways to write a flag on a command line.
func spellings(f recordedFlag) [][]string {
	out := [][]string{{f.name}}
	if f.values != "none" {
		out = append(out, []string{f.name, "value"})
	}
	if strings.HasPrefix(f.name, "--") {
		out = append(out, []string{f.name + "=value"})
	}
	return out
}

// Every flag of the real tools, in every spelling, place and wrapper, is either
// known to stay here or refused.
func TestCheck_EveryRecordedFlag(t *testing.T) {
	inDir := func(argv []string) []string {
		return container.ExecArgv("/repo", []string{"A=b"}, container.InDir("/work/sub", "/work", argv))
	}
	frames := map[string][]func(flag []string) []string{
		"claude": {
			func(f []string) []string { return slices.Concat([]string{"claude", "-p", "Do the task"}, f) },
			func(f []string) []string {
				return slices.Concat([]string{"/opt/bin/claude"}, f, []string{"-p", "Do the task"})
			},
			func(f []string) []string { return slices.Concat([]string{"ccx", "task", "Do the task"}, f) },
			func(f []string) []string { return inDir(slices.Concat([]string{"claude", "-p", "Do the task"}, f)) },
			func(f []string) []string { return Worker("claude", slices.Concat([]string{"Do the task"}, f)) },
			func(f []string) []string { return inDir(Worker("claude", f)) },
		},
		"codex": {
			func(f []string) []string { return slices.Concat([]string{"codex", "exec"}, f, []string{"Do the task"}) },
			func(f []string) []string { return slices.Concat([]string{"codex", "exec", "resume", "id"}, f) },
			func(f []string) []string { return slices.Concat([]string{"codex", "review"}, f) },
			func(f []string) []string { return inDir(slices.Concat([]string{"codex", "e"}, f)) },
			func(f []string) []string { return Worker("codex", slices.Concat([]string{"Do the task"}, f)) },
		},
	}
	for tool, shapes := range frames {
		for _, f := range recordedFlags(t, tool) {
			leaves := slices.Contains(away[tool], f.name)
			for _, flag := range spellings(f) {
				for _, shape := range shapes {
					argv := shape(flag)
					if err := Check(argv); (err != nil) != leaves {
						t.Errorf("%q: %v, want refused %v", argv, err, leaves)
					}
					if err := Admit(Grant(), argv); err != nil {
						t.Errorf("%q with a pass: %v", argv, err)
					}
				}
			}
		}
	}
}

// The gate reads as many words after a flag as the tool does. A flag that was
// recorded but takes another number could hide a cloud flag as its value.
func TestTables_TakeTheRecordedWords(t *testing.T) {
	names := map[string]arity{"none": none, "one": one, "optional": optional, "many": many}
	for tool, flags := range map[string]table{"claude": claudeFlags, "codex": codexFlags} {
		for _, f := range recordedFlags(t, tool) {
			if got, known := flags[f.name]; known && got != names[f.values] {
				t.Errorf("%s %s takes %s words, and its table says %d", tool, f.name, f.values, got)
			}
		}
	}
}

func TestCheck_Refuses(t *testing.T) {
	for _, argv := range [][]string{
		nil,
		{"claude", "-p", "x", "--brand-new-flag"},
		{"claude", "-p", "--", "--cloud"},
		{"claude", "-p", "x", "--model", "--cloud", "y"},
		{"claude", "-p", "x", "--model", "--", "--cloud=go"},
		{"claude", "-pZ", "x"},
		{"claude", "--model", "opus", "-p", "ultrareview"},
		{"claude", "-p", "remote-control"},
		{"claude", "-p", "newcommand", "with its argument"},
		{"claude", "-p", "--resume", "session_01abc", "x"},
		{"claude", "-p", "--resume=https://claude.ai/code/session_01abc", "x"},
		{"claude", "-p", "-rcse_01abc", "x"},
		{"claude", "-p", "/ultrareview"},
		{"claude", "-p", " /code-review ultra main"},
		{"ccx", "start"},
		{"codex", "cloud", "exec", "x"},
		{"codex", "--model", "m", "cloud"},
		{"codex"},
		{"agy", "-p", "x", "--cloud"},
		{"agy", "-p", "x", "-remote"},
		{"python", "-c", "x"},
		{"devcontainer", "exec", "--workspace-folder", "/r", "python", "x"},
		{"devcontainer", "up"},
		{"devcontainer", "exec", "--workspace-folder", "/r", "sh", "-c", "claude --cloud x"},
		Worker("claude", []string{"ultrareview"}),
		Worker("claude", []string{"Do the task", "ultrareview"}),
		Worker("codex", []string{"Do the task", "--no-daemon", "cloud", "exec", "x y"}),
		{"/bin/wipnote", "claude", "--in-place", "--cloud", "x"},
		{"/bin/wipnote", "claude", "--in-place", "--resume", "session_01abc"},
		{"/bin/wipnote", "claude", "--in-place", "--resume=https://claude.ai/code/session_01abc"},
		{"/bin/wipnote", "delegate", "run"},
	} {
		if err := Check(argv); err == nil {
			t.Errorf("%q was not refused", argv)
		} else if err := Admit(Pass{}, argv); err == nil {
			t.Errorf("%q was admitted without a pass", argv)
		}
	}
}

func TestCheck_StaysLocal(t *testing.T) {
	for _, argv := range [][]string{
		{"claude", "-p", "x"},
		{"claude", "-p", "- a list\n- of --cloud words"},
		{"claude", "-p", "--cloud is a flag. Explain it"},
		{"claude", "-pc", "go on"},
		{"claude", "-p", "--allowedTools", "Bash", "install", "--", "Do the task"},
		{"claude", "-p", "Explain /ultrareview"},
		{"claude", "-p", "--resume", "8d3c0b1e-0000-4000-8000-000000000000", "go on"},
		{"claude", "--name", "install", "-p", "Do the task"},
		{"codex", "exec", "-"},
		{"codex", "exec", "-mgpt", "-c", "a=b", "x"},
		{"codex", "exec", "--sandbox", "read-only", "-o", "/tmp/last.md", "x"},
		{"agy", "-p", "x", "-mode=plan", "--sandbox"},
		{"antigravity", "--print", "x"},
		{"/bin/wipnote", "claude", "--in-place", "--work-dir", "/w", "--project-dir", "/p", "--no-orchestrator-prompt", "--name", "a b", "--", "Do the task", "--model", "haiku"},
		{"/bin/wipnote", "antigravity", "--in-place", "--worktree", "/w", "--work-item", "x", "--", "--settings", "{}"},
		{"/bin/wipnote", "codex", "--in-place", "--resume", "id"},
	} {
		if err := Check(argv); err != nil {
			t.Errorf("%q: %v", argv, err)
		}
	}
}

func TestCheckMessage(t *testing.T) {
	for _, r := range "\u034f\u115f\u1160\u17b4\u17b5\u180b\u180c\u180d\u180e\u180f\u200b\u2060\u2065\u2800\u3164\ufe00\ufe0f\ufeff\uffa0\ufff0\U000e0001\U000e0100\U000e01ef\u0301\U0001107f\U00016fe4" {
		for _, text := range []string{string(r) + "/teleport", " \n" + string(r) + " /teleport", "\ue000" + string(r) + "!x", string(r) + "yes", string(r)} {
			if err := CheckMessage(text); !errors.Is(err, ErrRefused) {
				t.Errorf("%+q = %v, want a refusal", text, err)
			}
		}
		if err := CheckMessage("Yes" + string(r) + " /teleport"); err != nil {
			t.Errorf("%U after a visible character = %v", r, err)
		}
	}
	for _, text := range []string{
		"/ultrareview", "/teleport session_01abc", "/remote-control", " \n/rc", "/ultra", "/code-review ultra\nmain",
		"\u200b/teleport", "\ufeff/teleport", "/", "!claude --cloud x", "& Review it",
		"yes\r/teleport\r", "yes\x15/teleport", "\x1b[201~/teleport",
	} {
		if err := CheckMessage(text); !errors.Is(err, ErrRefused) {
			t.Errorf("%q = %v, want a refusal", text, err)
		}
	}
	for _, text := range []string{
		"", "yes, proceed", "1", "Do not run /ultrareview", "/repo/main.go is the file", "/tmp/a", "- one\r\n- two\n\t/three", "Ja, größer & schneller!", "☎\ufe0f /teleport", " \n ",
	} {
		if err := CheckMessage(text); err != nil {
			t.Errorf("%q = %v", text, err)
		}
	}
}

// Right-to-left text can start with a direction mark. The mark must not hide a command.
func TestCheckMessage_DirectionMarks(t *testing.T) {
	for _, r := range "\u200e\u200f\u2066\u2067\u2068\u2069" {
		mark := string(r)
		for _, text := range []string{mark + "نعم", mark + "כן, /teleport", " " + mark + mark + "yes", mark + "1"} {
			if err := CheckMessage(text); err != nil {
				t.Errorf("%+q = %v", text, err)
			}
		}
		for _, text := range []string{
			mark, mark + " \n", mark + "/teleport", mark + " \n/rc", mark + "/tmp/a", mark + "!x", mark + "& x",
			mark + "\u200b/teleport", mark + "\u200byes", "\u0301" + mark + "yes", mark + "\U0001107f/teleport",
		} {
			if err := CheckMessage(text); !errors.Is(err, ErrRefused) {
				t.Errorf("%+q = %v, want a refusal", text, err)
			}
		}
	}
}

// Some format characters are visible signs, such as the Arabic end of ayah.
func TestCheckMessage_VisibleFormatSigns(t *testing.T) {
	for _, r := range "\u0600\u0605\u06dd\u08e2" {
		if err := CheckMessage(string(r) + "نعم"); err != nil {
			t.Errorf("%U before a letter = %v", r, err)
		}
		if err := CheckMessage(string(r) + "/teleport"); !errors.Is(err, ErrRefused) {
			t.Errorf("%U before a command = %v, want a refusal", r, err)
		}
	}
}

// The refusal names the two ways that are checked.
func TestCheck_SaysWhatToDo(t *testing.T) {
	err := Check([]string{"claude", "-p", "x", "--environment", "ccpool_x"})
	for _, want := range []string{"--environment", "delegate run -- codex exec --cloud", "delegate spawn NAME --cloud"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not name %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "ccpool_x") {
		t.Errorf("the refusal repeats the value: %v", err)
	}
}
