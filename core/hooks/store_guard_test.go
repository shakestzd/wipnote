package hooks

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestBashCommandWritesWipnoteStore pins the per-segment, target-based store
// guard (GH-#180): mutations whose TARGET is inside .wipnote/ are blocked,
// commands that merely mention the path (heredoc bodies, quoted prose, sed
// expressions, unrelated arguments) are allowed.
func TestBashCommandWritesWipnoteStore(t *testing.T) {
	tests := []struct {
		name string
		cmd  string
		want bool
	}{
		// --- blocked: direct file mutations targeting the store ---
		{"rm file", "rm -f .wipnote/features/feat-x.html", true},
		{"rm quoted target", `rm -rf ".wipnote/features/feat-x.html"`, true},
		{"rm whole dir", "rm -rf .wipnote", true},
		{"rm abs path", "rm /home/u/proj/.wipnote/bugs/bug-1.html", true},
		{"rm env-expanded path", "rm $ROOT/.wipnote/bugs/bug-1.html", true},
		{"redirect", "echo wipnote > .wipnote/features/feat-abc.html", true},
		{"redirect no space", "echo x >.wipnote/features/feat-abc.html", true},
		{"append redirect", "echo x >> .wipnote/features/feat-abc.html", true},
		{"fd redirect", "cmd 2>.wipnote/debug.log", true},
		{"combined redirect", "cmd &> .wipnote/debug.log", true},
		{"heredoc with store redirect", "cat > .wipnote/x.html <<'EOF'\n<html>\nEOF", true},
		{"tee", "echo x | tee .wipnote/features/feat-abc.html", true},
		{"mv into store", "mv feat.html .wipnote/features/feat.html", true},
		{"cp into store", "cp -r backup/ .wipnote/", true},
		{"touch", "touch .wipnote/features/feat-abc.html", true},
		{"chmod", "chmod 644 .wipnote/features/feat-abc.html", true},
		{"mkdir", "mkdir -p .wipnote/features", true},
		{"sed in place", "sed -i 's/todo/done/' .wipnote/features/feat-abc.html", true},
		{"sed combined flags", "sed -Ei 's/todo/done/' .wipnote/features/feat-abc.html", true},
		{"python -c", `python3 -c "open('.wipnote/features/f.html','w').write('x')"`, true},
		{"cd then rm", "cd proj && rm .wipnote/features/feat-abc.html", true},
		{"subshell", "(rm -rf .wipnote/features/feat-abc.html)", true},
		{"mixed wipnote CLI and direct write", "wipnote status && echo x > .wipnote/features/feat-abc.html", true},

		// --- blocked: path-taking git subcommands against the store ---
		{"git add dir", "git add .wipnote/ && git commit -m 'x'", true},
		{"git add bare dir", "git add .wipnote", true},
		{"git add file", "git add .wipnote/features/feat-abc.html", true},
		{"git add with global opts", "git -C /repo --no-pager add .wipnote/", true},
		{"git rm", "git rm --cached .wipnote/features/feat-abc.html", true},
		{"git mv", "git mv .wipnote/features/a.html .wipnote/features/b.html", true},
		{"git restore", "git restore --staged .wipnote/", true},
		{"git checkout double dash", "git checkout -- .wipnote/features/feat-abc.html", true},
		{"git checkout ref path", "git checkout HEAD -- .wipnote/", true},
		{"git stash push", "git stash push -m wip -- .wipnote/", true},
		{"git stash implicit push", "git stash -- .wipnote/features/feat-abc.html", true},

		// --- allowed: the wipnote CLI is the sanctioned writer ---
		{"wipnote CLI", "wipnote feature start feat-abc", false},
		{"wipnote CLI with env prefix", "WIPNOTE_AGENT_ID=x wipnote bug complete bug-1 >/dev/null 2>&1", false},
		{"wipnote CLI path", "/usr/local/bin/wipnote feature complete feat-abc", false},

		// --- allowed: mentions that are not operation targets ---
		{"heredoc mention outside store", "cat > ~/notes.md <<'TXT'\nNever run git add against .wipnote/ by hand.\nTXT", false},
		{"heredoc mention with rm", "cat <<EOF > docs/rules.md\nDo not rm -rf .wipnote/ or cp into it.\nEOF", false},
		{"quoted prose argument", `echo "never run git add against .wipnote/ by hand" > notes.md`, false},
		{"git commit message mention", `git commit -m "fix: stop staging .wipnote/ directly"`, false},
		{"sed expression mention", "sed -i 's|.wipnote/|store/|' README.md", false},
		{"grep in store", "grep -r todo .wipnote/features/", false},
		{"cat store file", "cat .wipnote/features/feat-abc.html", false},
		{"ls store", "ls -la .wipnote/", false},
		{"git status store", "git status .wipnote/", false},
		{"git diff store", "git diff -- .wipnote/", false},
		{"git log store", "git log --oneline -- .wipnote/", false},
		{"git add elsewhere", "git add core/hooks/store_guard.go", false},
		{"rm elsewhere", "rm -rf build/.wipnote-cache", false},
		{"redirect elsewhere", "echo x > wipnote.log", false},
		{"stderr to devnull", "wipnote-ish-tool 2>/dev/null", false},
		{"empty", "", false},

		// --- allowed: a semicolon inside a quoted argument is not a segment
		// boundary, so the "rm .wipnote/x" fragment is never split out as
		// its own segment and misclassified as a real rm target ---
		{"quoted semicolon not a boundary", `printf '%s\n' "Never; rm .wipnote/x" > docs/rules.md`, false},
		{"quoted pipe not a boundary", `echo "a | rm .wipnote/x" > docs/rules.md`, false},
		{"quoted && not a boundary", `echo "safe && rm .wipnote/x" > docs/rules.md`, false},

		// --- allowed: .wipnote/logs/ is gitignored runtime scratch space,
		// never part of the committed store, so the context-pack Act-First
		// preamble's mandated mkdir/append can run under a Bash guard ---
		{"mkdir logs progress dir", "mkdir -p .wipnote/logs/progress", false},
		{"append to logs progress note", "printf 'started\\n' >> .wipnote/logs/progress/feat-abc.md", false},

		// --- blocked: logs/ is exempt, but the rest of the store is not ---
		{"redirect into features despite logs exemption elsewhere", "echo x > .wipnote/features/feat-abc.html", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := bashCommandWritesWipnoteStore(tc.cmd); got != tc.want {
				t.Errorf("bashCommandWritesWipnoteStore(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestStripHeredocBodies(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"no heredoc", "echo a\necho b", "echo a\necho b"},
		{"quoted delimiter", "cat > f <<'EOF'\nline1\nline2\nEOF\necho done", "cat > f <<'EOF'\necho done"},
		{"bare delimiter", "cat <<EOF\nbody\nEOF", "cat <<EOF"},
		{"dash delimiter with tabs", "cat <<-EOF\n\tbody\n\tEOF\necho after", "cat <<-EOF\necho after"},
		{"unterminated drops rest", "cat <<EOF\nbody\nmore", "cat <<EOF"},
		{"here-string untouched", "cat <<<'.wipnote/x'\necho y", "cat <<<'.wipnote/x'\necho y"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := stripHeredocBodies(tc.in); got != tc.want {
				t.Errorf("stripHeredocBodies(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTokenizeShellWords(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"plain", "rm -f a b", []string{"rm", "-f", "a", "b"}},
		{"single quotes", `sed -i 's/a b/c/' f`, []string{"sed", "-i", "s/a b/c/", "f"}},
		{"double quotes with escape", `echo "a \"b\" c" f`, []string{"echo", `a "b" c`, "f"}},
		{"backslash escape", `rm a\ b`, []string{"rm", "a b"}},
		{"redirect spaced", "echo x > f", []string{"echo", "x", ">", "f"}},
		{"redirect attached", "echo x>f", []string{"echo", "x", ">", "f"}},
		{"append", "echo x >>f", []string{"echo", "x", ">>", "f"}},
		{"fd redirect", "cmd 2>/dev/null", []string{"cmd", "2>", "/dev/null"}},
		{"fd dup", "cmd 2>&1", []string{"cmd", "2>", "&1"}},
		{"combined redirect", "cmd &>out", []string{"cmd", "&>", "out"}},
		{"combined append", "cmd &>> out", []string{"cmd", "&>>", "out"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenizeShellWords(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("tokenizeShellWords(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsWipnoteStorePath(t *testing.T) {
	tests := []struct {
		arg  string
		want bool
	}{
		{".wipnote", true},
		{".wipnote/", true},
		{".wipnote/features/feat-1.html", true},
		{"./.wipnote/features/feat-1.html", true},
		{"/abs/proj/.wipnote/bugs/bug-1.html", true},
		{"$ROOT/.wipnote/x", true},
		{"--output=.wipnote/x", true},
		{"proj/.wipnote", true},
		{".wipnote/x)", true},
		{"", false},
		{"README.md", false},
		{"my.wipnote/x", false},
		{".wipnote-backup/x", false},
		{"s|.wipnote/|x|", false},
		{"never touch .wipnote/ by hand", false},
	}
	for _, tc := range tests {
		t.Run(tc.arg, func(t *testing.T) {
			if got := isWipnoteStorePath(tc.arg); got != tc.want {
				t.Errorf("isWipnoteStorePath(%q) = %v, want %v", tc.arg, got, tc.want)
			}
		})
	}
}

// Shell forms that hid a store mutation from the guard, or made it block text
// that only mentions the store (bug-f6bf6761). Each command is written the way
// an agent types it.

// wipnote:size-ok: one table of commands and one assertion
func TestStoreGuard_BlocksMutationInEveryShellForm(t *testing.T) {
	cmds := map[string]string{
		"bash -c with --":            "bash -c -- 'rm .wipnote/bugs/bug-1.html'",
		"cp -t attached":             "cp -t.wipnote/bugs a.html",
		"sed --expression":           "sed -i --expression 's/a/b/' .wipnote/bugs/bug-1.html",
		"line continuation":          "git add \\\n  .wipnote/features/feat-1.html",
		"apostrophe in a comment":    "# don't skip this\ngit add .wipnote/",
		"escaped apostrophe":         "echo it\\'s fine\ngit add .wipnote/",
		"background operator":        "sleep 1 & git add .wipnote/",
		"if block":                   "if true; then git add .wipnote/; fi",
		"for loop":                   "for f in a b; do git add .wipnote/bugs/$f.html; done",
		"negated":                    "! git rm .wipnote/bugs/bug-1.html",
		"arithmetic shift":           "echo $((1<<n))\ngit add .wipnote/",
		"heredoc marker in quotes":   "echo 'see <<EOF'\ngit add .wipnote/",
		"heredoc marker in comment":  "ls # then <<EOF\ngit add .wipnote/",
		"after a heredoc":            "cat <<'EOF' > /tmp/n\nit's text\nEOF\ngit add .wipnote/",
		"after two heredocs":         "cat <<A <<B\nx\nA\ny\nB\nrm .wipnote/bugs/bug-1.html",
		"command substitution":       "out=$(git add .wipnote/)",
		"substitution in quotes":     `echo "$(rm .wipnote/bugs/bug-1.html)"`,
		"backticks":                  "out=`git add .wipnote/`",
		"path from substitution":     `git add "$(git rev-parse --show-toplevel)/.wipnote/bugs/bug-1.html"`,
		"clobber redirect":           "echo x >| .wipnote/bugs/bug-1.html",
		"redirect after a group":     "(echo a; echo b) > .wipnote/bugs/bug-1.html",
		"bash -c":                    "bash -c 'git add .wipnote/'",
		"bash -lc":                   `bash -lc "cd /r && git add .wipnote/"`,
		"bash -eo pipefail -c":       "bash -eo pipefail -c 'rm .wipnote/bugs/bug-1.html'",
		"eval":                       "eval 'git add .wipnote/'",
		"env wrapper":                "env GIT_AUTHOR_NAME=x git add .wipnote/",
		"command wrapper":            "command git add .wipnote/",
		"sudo wrapper":               "sudo -u dev rm -rf .wipnote/bugs",
		"absolute git":               "/usr/bin/git add .wipnote/",
		"absolute rm":                "/bin/rm .wipnote/bugs/bug-1.html",
		"--git-dir value":            "git --git-dir /r/.git --work-tree /r add .wipnote/",
		"-C inside the store":        "git -C /r/.wipnote add bugs/bug-1.html",
		"top pathspec":               "git add ':(top).wipnote/bugs'",
		"root pathspec":              "git add ':/.wipnote/'",
		"commit pathspec":            "git commit -m wip -- .wipnote/",
		"commit pathspec before -m":  "git commit .wipnote/bugs/bug-1.html -m wip",
		"commit without hooks":       "git commit -n -m wip .wipnote/",
		"-C out and back":            "git -C .wipnote/bugs -C .. add x.html",
		"sed attached expression":    "sed -i -e's/a/b/' .wipnote/bugs/bug-1.html",
		"sed separate expression":    "sed -i -e 's/a/b/' .wipnote/bugs/bug-1.html",
		"sed BSD empty suffix":       "sed -i '' 's/a/b/' .wipnote/bugs/bug-1.html",
		"dots out of the logs":       "rm .wipnote/logs/../bugs/bug-1.html",
		"heredoc before a long $()":  "cat <<'EOF' > \"$(\n  echo /tmp/r\n  rm .wipnote/bugs/bug-1.html\n)\"\nhello\nEOF",
		"clean":                      "git clean -fd .wipnote/",
		"python write_text":          `python3 -c "import pathlib; pathlib.Path('.wipnote/x.html').write_text('y')"`,
		"python open for append":     `python3 -c "p='.wipnote/x.html'; open(p, mode='a').write('y')"`,
		"python remove":              `python3 -c "import os; os.remove('.wipnote/x.html')"`,
		"substitution in a heredoc":  "cat <<EOF\n$(rm .wipnote/bugs/bug-1.html)\nEOF",
		"after an indented heredoc":  "cat <<-'EOF'\n\ttext\n\tEOF\ngit add .wipnote/",
		"substitution in arithmetic": "echo $(( $(git add .wipnote/; echo 1) + 1 ))",
		"wipnote output to a file":   "wipnote status > .wipnote/bugs/bug-1.html",
		"message says dry run":       "git commit -m --dry-run -- .wipnote/bugs/bug-1.html",
		"two -C options":             "git -C .wipnote -C bugs add bug-1.html",
		"file name with a space":     `rm ".wipnote/bugs/old report.html"`,
		"folder name with a space":   `git add "/Users/me/My Project/.wipnote/bugs/bug-1.html"`,
		"python truncate":            `python3 -c "import os; os.truncate('.wipnote/x.html', 0)"`,
		"python copy into the store": `python3 -c "import shutil; shutil.copy('/tmp/a', '.wipnote/x.html')"`,
		"python Path replace":        `python3 -c "from pathlib import Path; Path('.wipnote/a').replace('/tmp/a')"`,
		"python variable replace":    `python3 -c "from pathlib import Path; p=Path('.wipnote/a'); p.replace('/tmp/a')"`,
		"python Path chmod":          `python3 -c "from pathlib import Path; Path('.wipnote/a').chmod(0o600)"`,
		"python os chmod":            `python3 -c "import os; os.chmod('.wipnote/a', 0o600)"`,
		"python os rename":           `python3 -c "import os; os.rename('.wipnote/a', '/tmp/a')"`,
		"python os renames":          `python3 -c "import os; os.renames('/tmp/a', '.wipnote/a')"`,
		"python os rmdir":            `python3 -c "import os; os.rmdir('.wipnote/old')"`,
		"python os unlink":           `python3 -c "import os; os.unlink('.wipnote/a')"`,
		"python os mkdir":            `python3 -c "import os; os.mkdir('.wipnote/new')"`,
		"python os symlink":          `python3 -c "import os; os.symlink('/tmp/a', '.wipnote/a')"`,
		"python os link":             `python3 -c "import os; os.link('/tmp/a', '.wipnote/a')"`,
		"python Path symlink_to":     `python3 -c "from pathlib import Path; Path('.wipnote/a').symlink_to('/tmp/a')"`,
		"python Path hardlink_to":    `python3 -c "from pathlib import Path; Path('.wipnote/a').hardlink_to('/tmp/a')"`,
		"python shutil copytree":     `python3 -c "import shutil; shutil.copytree('/tmp/a', '.wipnote/a')"`,
		"cp with target flag":        "cp -t .wipnote/bugs a.html b.html",
		"message then store path":    "git stash push -m wip .wipnote/",
		"wipnote then git":           "wipnote status; git add .wipnote/",
		"quoted wipnote then git":    `echo "wipnote" && git add .wipnote/`,
		"wipnote in a substitution":  "git add .wipnote/ $(wipnote status)",
		"store path after an exempt": "touch .wipnote/logs/a .wipnote/bugs/bug-1.html",
		"array command substitution": "args=($(rm .wipnote/bugs/a.html))",
		"array comment":              "args=(\n  # don't\n  x\n)\ngit add .wipnote/",
		"array process substitution": "args=(<(rm .wipnote/bugs/a.html))",
		"array unclosed":             "args=(\nrm .wipnote/bugs/a.html",
		"python Path target":         `python3 -c "from pathlib import Path; p=Path('.wipnote/a'); p.replace(target='/tmp/a')"`,
		"function definition":        "f() { rm .wipnote/x; }",
	}
	for name, cmd := range cmds {
		t.Run(name, func(t *testing.T) {
			if !bashCommandWritesWipnoteStore(cmd) {
				t.Errorf("mutates the store but was allowed: %q", cmd)
			}
		})
	}
}

// wipnote:size-ok: one table of commands and one assertion
func TestStoreGuard_AllowsTextAndReads(t *testing.T) {
	cmds := map[string]string{
		"command -v":                 "command -v rm .wipnote/bugs/bug-1.html",
		"sed --expression elsewhere": "sed -i --expression 's|/r/.wipnote/|docs/|' README.md",
		// Text that only mentions the store.
		"commit body in a heredoc":     "git commit -m \"$(cat <<'EOF'\nfix: block it\n\nDon't run git add .wipnote/; rm .wipnote/x is blocked too.\nEOF\n)\"",
		"PR body in a heredoc":         "gh pr create --title t --body \"$(cat <<'EOF'\nit's `rm .wipnote/x` & git add .wipnote/\nEOF\n)\"",
		"two heredocs":                 "cat <<A <<B\nrm .wipnote/x\nA\ngit add .wipnote/\nB",
		"indented heredoc terminator":  "cat <<-'EOF'\n\tgit add .wipnote/\n\tEOF\nls",
		"escaped quotes in a string":   `echo "he said \"no; rm .wipnote/x\""`,
		"comment after a command":      "ls # then; rm .wipnote/x",
		"comment with a pipe":          "ls # note | git add .wipnote/",
		"escaped semicolon":            `echo a\; rm .wipnote/x`,
		"quoted redirect character":    "grep '>' .wipnote/bugs/bug-1.html",
		"quoted append character":      `rg ">>" .wipnote/bugs`,
		"single-quoted backticks":      "gh issue comment 1 --body 'run `git add .wipnote/`; it is blocked'",
		"escaped backticks":            "git commit -m \"block \\`git add .wipnote/\\`\"",
		"ANSI-C quoting":               `printf $'it\'s; rm .wipnote/x'`,
		"python text for another file": `python3 -c "import sys; sys.stdout.write(sys.stdin.read() + '.wipnote/\n')" > out`,
		"python reads a w file":        `python3 -c "print(open('words.txt').read(), '.wipnote/')"`,
		"here-string":                  "grep add <<< 'git add .wipnote/'",
		"message is a bare store path": "git commit -m .wipnote/",
		"message= is a store path":     "git commit --message=.wipnote/ -a",
		"combined -am":                 "git commit -am .wipnote/",
		"two bare store messages":      "git commit -m docs -m .wipnote/",
		"sed script with a store path": "sed -i 's|/r/.wipnote/|/r/store/|' README.md",
		"sed -e with a store path":     "sed -i -e 's|a|/.wipnote/|' README.md",
		"stash message":                "git stash push -m .wipnote/",
		"branch name":                  "git checkout -b fix/docs/.wipnote/",

		// Reads and dry runs.
		"copy out of the store":     "cp .wipnote/bugs/bug-1.html /tmp/bug-1.html",
		"copy the store elsewhere":  "cp -r .wipnote/ /tmp/backup",
		"copy out with target flag": "cp -t /tmp .wipnote/bugs/bug-1.html",
		"read into a file":          "grep -n x .wipnote/bugs/a.html > /tmp/out 2>&1",
		"python read":               `python3 -c "import json; print(json.load(open('.wipnote/config.json')))"`,
		"python copy out":           `python3 -c "import shutil; shutil.copy('.wipnote/config.json', '/tmp/c.json')"`,
		"python string replace":     `python3 -c "from pathlib import Path; print(Path('.wipnote/a').read_text().replace('a', 'b'))"`,
		"python datetime replace":   `python3 -c "from datetime import datetime; print(datetime.fromisoformat(Path('.wipnote/a').read_text()).replace(tzinfo=None))"`,
		"python copytree out":       `python3 -c "import shutil; shutil.copytree('.wipnote/a', '/tmp/a')"`,
		"array assignment":          "args=(rm .wipnote/bugs/a.html)",
		"array append assignment":   "cmd+=(git add .wipnote/x)",
		"input redirect":            "wc -l < .wipnote/bugs/bug-1.html",
		"loop that reads":           "for f in .wipnote/bugs/*.html; do grep -l todo \"$f\"; done",
		"add dry run":               "git add --dry-run .wipnote/",
		"commit status only":        "git commit --short -- .wipnote/",
		"-C back out of the store":  "git -C .wipnote -C .. add README.md",
		"sed print, attached -e":    "sed -n -e'/important/p' -e '2p' .wipnote/bugs/bug-1.html",
		"clean dry run":             "git clean -nd .wipnote/",
		"stash list":                "git stash list -- .wipnote/",
		"stash show":                "git stash show .wipnote/",
		"status inside the store":   "git -C .wipnote status",
		"log inside the store":      "git -C /r/.wipnote log --oneline",
		"show a store file":         "git show HEAD:.wipnote/bugs/bug-1.html",
		"sed print":                 "sed -n '1,20p' .wipnote/bugs/bug-1.html",

		// Excluding the store is the opposite of touching it.
		"exclude pathspec":      "git add -A -- . ':!.wipnote'",
		"exclude long pathspec": "git add . ':(exclude)./.wipnote/'",
		"stash without store":   "git stash push -- . ':(top,exclude)/.wipnote/'",
		"git add another path":  "git add core/hooks && git commit -m 'guard .wipnote/'",

		// The wipnote CLI is the sanctioned writer.
		"wipnote with prose":     `wipnote bug create "it's: git add .wipnote/ passes; rm .wipnote/x too" --track trk-1`,
		"wipnote quoted env":     "WIPNOTE_AGENT_ID='a b' wipnote bug start bug-1",
		"wipnote in a subshell":  "(cd /r && wipnote bug start bug-1)",
		"wipnote through bash":   "bash -lc 'wipnote bug complete bug-1'",
		"wipnote through env":    "env WIPNOTE_AGENT_ID=x wipnote bug start bug-1 2>&1 | tail -5",
		"wipnote heredoc":        "wipnote bug create --description \"$(cat <<'EOF'\nrm .wipnote/x\nEOF\n)\" title",
		"runtime log append":     "echo started >> .wipnote/logs/progress/feat-1.md",
		"runtime log in a group": "{ date; echo ok; } >> .wipnote/logs/progress/feat-1.md",
	}
	for name, cmd := range cmds {
		t.Run(name, func(t *testing.T) {
			if bashCommandWritesWipnoteStore(cmd) {
				t.Errorf("does not mutate the store but was blocked: %q", cmd)
			}
		})
	}
}

// Input the shell itself would reject must still end, and must not hide a
// mutation that comes first.
func TestStoreGuard_MalformedInput(t *testing.T) {
	for _, tail := range []string{"", "'", `"`, "`", "$(", "$((", "((", "(", ")", "))", "<<", "<<-", "<<'", "<", ">", "&", "\\", "$'", "$", "#", "<(", ">("} {
		t.Run(tail, func(t *testing.T) {
			if bashCommandWritesWipnoteStore("ls " + tail) {
				t.Errorf("blocked: %q", "ls "+tail)
			}
			if cmd := "git add .wipnote/; ls " + tail; !bashCommandWritesWipnoteStore(cmd) {
				t.Errorf("allowed: %q", cmd)
			}
		})
	}
}

// The hook runs before every command, so deep nesting must not stall it.
func TestStoreGuard_DeepNestingIsFast(t *testing.T) {
	for _, open := range []string{"(", "$(", "((", "$((", "<(", `"$(`, "a=(\n", "a=($(", `a=(\$'x\' `, "$(( $(x )) "} {
		start := time.Now()
		bashCommandWritesWipnoteStore(strings.Repeat(open, 100_000))
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("%q repeated took %v", open, took)
		}
	}
	start := time.Now()
	bashCommandWritesWipnoteStore(strings.Repeat("eval ", 100_000) + "true")
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("repeated eval took %v", took)
	}
	nested := strings.Repeat("( ", 20) + "git add .wipnote/" + strings.Repeat(" )", 20)
	if !bashCommandWritesWipnoteStore(nested) {
		t.Error("ordinary nesting hid a mutation")
	}
}
