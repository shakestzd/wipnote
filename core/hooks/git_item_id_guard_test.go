package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

const guardItem = "feat-0a1b2c3d"

// quietProject is a repo whose app-owned store holds guardItem.
func quietProject(t *testing.T) (repo, owner string) {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", filepath.Join(base, "home"))
	for _, k := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(k+"_NAME", "t")
		t.Setenv(k+"_EMAIL", "t@t")
	}
	repo = filepath.Join(base, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	quietGit(t, repo, "init", "-q", "-b", "main")
	quietGit(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	owner, _, err := paths.CreateExternalStore(repo, paths.OriginInit, func(dir string) error {
		if err := os.MkdirAll(filepath.Join(dir, "features"), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "features", guardItem+".html"), []byte("<html></html>"), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return repo, owner
}

func quietGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func shellEvent(dir, cmd string) *CloudEvent {
	return &CloudEvent{ToolName: "Bash", CWD: dir, ToolInput: map[string]any{"command": cmd}}
}

// TestGitItemIDGuard is one table of commands and whether the guard stops them.
// wipnote:size-ok: one flat table; splitting it would hide the blocked and allowed pairs.
func TestGitItemIDGuard(t *testing.T) {
	repo, owner := quietProject(t)
	body := filepath.Join(repo, "body.md")
	if err := os.WriteFile(body, []byte("Closes "+guardItem+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, cmd string
		block     bool
	}{
		{"id in message", `git commit -m "add login (` + guardItem + `)"`, true},
		{"id in heredoc message", "git commit -m \"$(cat <<'EOF'\nadd login\n\nRefs: " + guardItem + "\nEOF\n)\"", true},
		{"id after a bracket in a heredoc body", "gh pr create --body \"$(cat <<'EOF'\nIt's 1) done\n" + guardItem + "\nEOF\n)\"", true},
		{"wipnote command after a heredoc message", "git commit --allow-empty -m \"$(cat <<'EOF'\nIt's done\nEOF\n)\" && wipnote feature complete " + guardItem, false},
		{"heredoc message from an item's worktree", "(cd /r/.claude/worktrees/lanes/" + guardItem + " && git add /r/.claude/worktrees/lanes/" + guardItem + "/a && git commit -m \"$(cat <<'EOF'\nadd login\nEOF\n)\")", false},
		{"worktree path in the message itself", "echo 'Clean .claude/worktrees/" + guardItem + "' | git commit -F -", true},
		{"id in a heredoc from an item's worktree", "cd /r/.claude/worktrees/" + guardItem + " && git commit -m \"$(cat <<'EOF'\nadd login\n" + guardItem + "\nEOF\n)\"", true},
		{"id in an inline script", `bash -c "git commit -m ` + guardItem + `"`, true},
		{"id fed to an inline script", "echo " + guardItem + " | bash -c 'git commit -F -'", true},
		{"id in a file fed to the message", "git commit -F - < body.md", true},
		{"id in a file git -C does not move", "git -C .git commit -F - < 'body.md'", true},
		{"id in a file a command prints", `git commit -m "$(cat body.md)"`, true},
		{"id in a file under the home folder", `git commit -m "$(cat ~/../repo/body.md)"`, true},
		{"id in a file the shell prints", `git commit -m "$(<body.md)"`, true},
		{"file name inside a quoted message", "printf 'Example: <body.md' | git commit --allow-empty -F -", false},
		{"id joined from quoted parts", "bash -c 'echo feat-'0a1b2c3d' | git commit -F -'", true},
		{"id in a process substitution", "gh pr create --body-file <(echo " + guardItem + ")", true},
		{"id in a branch name a command prints", `git switch -c "$(echo ` + guardItem + `)"`, true},
		{"id in message file", "git commit -F body.md", true},
		{"id in pull request text", `gh pr create --title "Login (` + guardItem + `)"`, true},
		{"id in pull request body file", "gh pr create --title Login --body-file body.md", true},
		{"id in new branch", "git checkout -b feature/" + guardItem, true},
		{"id in pushed branch", "git push -u origin feature/" + guardItem, true},
		{"plain message", `git commit -m "add login"`, false},
		{"id that names nothing here", `git commit -m "fix bug-deadbeef"`, false},
		{"id only in a wipnote command", `git commit -m "add login" && wipnote feature complete ` + guardItem, false},
		{"id in commit through -C", "git -C " + repo + ` commit -m "x ` + guardItem + `"`, true},
		{"upper case id", `git commit -m "x FEAT-0A1B2C3D"`, true},
		{"id in git branch", "git branch feature/" + guardItem, true},
		{"id in switch --create", "git switch --create feature/" + guardItem, true},
		{"id in quoted worktree path of a body", `gh pr create --body "see .claude/worktrees/` + guardItem + `"`, true},
		{"file flag inside a quoted body", `gh pr create --title Login --body "Run --file ` + guardItem + `"`, true},
		{"id in unquoted merge message", "git merge --no-ff -m " + guardItem + " feature/login", true},
		{"default message of an old branch", "git merge --no-ff feature/" + guardItem, true},
		{"old branch merged with a message", `git merge --no-ff -m "add login" feature/` + guardItem, false},
		{"old branch squashed", "git merge --squash feature/" + guardItem, false},
		{"message file path with an id", "git commit -F /tmp/" + guardItem + ".txt", false},
		{"deleting an old branch", "git branch -D feature/" + guardItem, false},
		{"deleting an old remote branch", "git push origin --delete feature/" + guardItem, false},
		{"renaming an old branch", "git branch -m feature/" + guardItem + " feature/login", false},
		{"id only in the worktree path", "git -C .claude/worktrees/lanes/trk-1/" + guardItem + ` commit -m "add login"`, false},
		{"old branch under a plain name", "git push origin feature/" + guardItem + ":feature/login", false},
		{"id in a quoted new branch", `git checkout -b "feature/` + guardItem + `"`, true},
		{"id in message file given with =", "git commit --file=body.md", true},
		{"id in message after -am", "git commit -am 'x " + guardItem + "'", true},
		{"id in merge message file", "git merge --no-ff -F body.md feature/login", true},
		{"after an environment variable", "GIT_EDITOR=true git commit -m " + guardItem, true},
		{"message that looks like a file flag", `git commit -m "--file=` + guardItem + `"`, true},
		{"message after an escaped quote", `git commit -m "fix \" # ` + guardItem + `"`, true},
		{"id in a branch joined to its flag", "git switch -cfeature/" + guardItem, true},
		{"worktree folder that names its branch", "git worktree add ../" + guardItem, true},
		{"worktree folder with its own branch", "git worktree add -b feature/login ../" + guardItem, false},
		{"id next to an underscore", "git switch -c fix_" + guardItem + "_cleanup", true},
		{"id broken over two lines", "git commit -m \"feat-0a1b\\\n2c3d\"", true},
		{"pull request in a named repo", "gh -R o/r pr create --title " + guardItem + " --body ok", true},
		{"approval with a body file", "gh pr review 42 -a -F body.md", true},
		{"message from standard input", "echo " + guardItem + " | git commit -F -", true},
		{"git by its full path", "env A=b /usr/bin/git commit -m " + guardItem, true},
		{"reading a pull request", "gh pr view feature/" + guardItem, false},
		{"not a git command", "wipnote feature show " + guardItem, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := checkGitItemIDGuard(shellEvent(repo, c.cmd), owner)
			if (got != "") != c.block {
				t.Errorf("%s: blocked=%v (%q), want %v", c.cmd, got != "", got, c.block)
			}
		})
	}
}

func TestGitItemIDGuard_ReadsTheStagedLines(t *testing.T) {
	repo, owner := quietProject(t)
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("// see "+guardItem+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	quietGit(t, repo, "add", "a.go")
	if checkGitItemIDGuard(shellEvent(repo, "git commit -m ok"), owner) == "" {
		t.Error("a staged line with an item id must block the commit")
	}
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("// plain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if checkGitItemIDGuard(shellEvent(repo, `git commit -m"add login"`), owner) == "" {
		t.Error("the staged line counts even when the file has changed since")
	}
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("// see "+guardItem+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	quietGit(t, repo, "reset", "-q")
	if checkGitItemIDGuard(shellEvent(repo, "git add a.go && git commit -m ok"), owner) == "" {
		t.Error("a file added in the same command must be read before the commit")
	}
	if checkGitItemIDGuard(shellEvent(repo, "git add a.go && git commit -am ok"), owner) == "" {
		t.Error("a new file added before git commit -a must be read too")
	}
	if got := checkGitItemIDGuard(shellEvent(repo, "git add b.go && git commit -m ok"), owner); got != "" {
		t.Errorf("a file the command does not add must not block, got %q", got)
	}
	quietGit(t, repo, "add", "-N", "a.go")
	if checkGitItemIDGuard(shellEvent(repo, "git commit a.go -m ok"), owner) == "" {
		t.Error("a path given to git commit must be read before the commit")
	}
	quietGit(t, repo, "add", "a.go")
	if got := checkGitItemIDGuard(shellEvent(repo, "git commit -m ok -- b.go"), owner); got != "" {
		t.Errorf("a commit of another path leaves the staged file out, got %q", got)
	}
	if checkGitItemIDGuard(shellEvent(repo, "git commit -m ok 2>/dev/null"), owner) == "" {
		t.Error("a redirection is no path, so the staged file counts")
	}
	quietGit(t, repo, "commit", "-q", "-m", "made where no hook runs")
	for _, push := range []string{"git push origin main", "git push --all origin"} {
		if checkGitItemIDGuard(shellEvent(repo, push), owner) == "" {
			t.Errorf("%s: a commit that holds an id must not be published", push)
		}
	}
	quietGit(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	if got := checkGitItemIDGuard(shellEvent(repo, "git push"), owner); got != "" {
		t.Errorf("origin has the commit already, got %q", got)
	}
	quietGit(t, repo, "config", "remote.pushDefault", "public")
	if checkGitItemIDGuard(shellEvent(repo, "git push"), owner) == "" {
		t.Error("the push goes to remote.pushDefault, which does not have the commit")
	}
	cfg := filepath.Join(owner, ".wipnote", "config.json")
	if err := os.WriteFile(cfg, []byte(`{"git":{"itemIds":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := checkGitItemIDGuard(shellEvent(repo, "git commit -m ok"), owner); got != "" {
		t.Errorf("git.itemIds=true must switch the guard off, got %q", got)
	}
}

// Agents write `cd ~/repo && git commit` often, and the guard must look in the
// repo the shell would, not in a folder named ~.
func TestGitItemIDGuard_FollowsTheHomeFolder(t *testing.T) {
	repo, owner := quietProject(t)
	t.Setenv("HOME", filepath.Dir(repo))
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(cmd string, block bool) {
		t.Helper()
		if got := checkGitItemIDGuard(shellEvent("/", cmd), owner); (got != "") != block {
			t.Errorf("%s: blocked=%v (%q), want %v", cmd, got != "", got, block)
		}
	}
	write("~/a.go", "// see "+guardItem+"\n")
	check("cd ~/repo && git add . && git commit -m ok", true) // a folder really named ~
	check("cd ~/repo && git commit -m ok", false)
	if err := os.RemoveAll(filepath.Join(repo, "~")); err != nil {
		t.Fatal(err)
	}

	write("a.go", "// see "+guardItem+"\n")
	check("cd ~/repo && git add ~/repo/a.go && git commit -m ok", true)
	quietGit(t, repo, "add", "a.go")
	check("cd ~/repo && git commit -m ok", true)
	check("cd ~ && cd repo && git commit -m ok", true)
	check("git -C ~/repo commit -m ok", true)
	check("git -C ~/repo commit -m ok -- ~/repo/a.go", true)
	quietGit(t, repo, "commit", "-q", "-m", "made where no hook runs")
	check("cd ~/repo && git push origin main", true)

	t.Setenv("HOME", "")
	write("notes.md", guardItem+"\n")
	if got := checkGitItemIDGuard(shellEvent(repo, "git commit --allow-empty -F ~/notes.md"), owner); got != "" {
		t.Errorf("with no HOME, ~/notes.md is not the repo's notes.md, got %q", got)
	}
}

// Two repos and a worktree folder named after an item: the guard must judge the
// repo each commit runs in, however the shell got there, and no other.
func TestGitItemIDGuard_JudgesTheRepoTheShellIsIn(t *testing.T) {
	repo, owner := quietProject(t)
	home := filepath.Dir(repo)
	t.Setenv("HOME", home)
	other := filepath.Join(home, "other")
	worktree := filepath.Join(repo, ".claude", "worktrees", guardItem)
	quietGit(t, home, "init", "-q", "-b", "main", other)
	quietGit(t, other, "commit", "-q", "--allow-empty", "-m", "first")
	quietGit(t, repo, "worktree", "add", "-q", "-b", "login", worktree)
	image := filepath.Join(worktree, guardItem+".png") // binary, so its patch has no lines
	if err := os.WriteFile(image, []byte("\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	quietGit(t, worktree, "add", image)
	quietGit(t, worktree, "commit", "-q", "-m", "an image from before the rule")
	if err := os.WriteFile(image, []byte("\x00\x01"), 0o644); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		repo + "/a.go":                     "// see " + guardItem + "\n",
		repo + "/sub/keep":                 "",
		other + "/new.go":                  "// see " + guardItem + "\n",
		worktree + "/ok.go":                "// plain\n",
		worktree + "/" + guardItem + ".md": "plain\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	quietGit(t, repo, "add", "a.go") // repo is dirty from here on, other is clean
	commit := " && git commit -m ok"
	cases := []struct {
		dir, cmd string
		block    bool
	}{
		{other, "cd -- ../repo" + commit, true},
		{other, "cd -P ../repo" + commit, true},
		{other, "pushd ../repo" + commit, true},
		{other, "pushd ../repo && pushd ../other && popd" + commit, true},
		{other, "cd ../repo && cd /tmp && cd -" + commit, true},
		{home, "cd other && cd && cd repo" + commit, true},
		{repo, "(cd ../other && git status)" + commit, true},
		{repo, "cd ../other | cat; git commit -m ok", true},
		{repo, "cd ../other && git status & git commit -m ok", true},
		{repo, "cd ../other &&\n git status |& cat; git commit -m ok", false},
		{repo, "pushd ../other" + commit, false},
		{other, "(cd ../repo && git status)" + commit, false},
		{other, "x=$(cd ../repo && git status)" + commit, false},

		// A move that may not happen leaves two folders to judge.
		{repo, "true || pushd ../other; git commit -m ok", true},
		{repo, "if false; then cd ../other; fi; git commit -m ok", true},
		{repo, "if false; then cd ../other; else git commit -m ok; fi", true},
		{repo, "f() { cd ../other; }; git commit -m ok", true},
		{repo, "f()\n{\n cd ../other\n}\ngit commit -m ok", true},
		{repo, "function f { cd ../other; }; git commit -m ok", true},
		{repo, "{ cd ../other; true; } & git commit -m ok", true},
		{repo, "case x in y) cd ../other;; x) git commit -m ok;; esac", true},
		{repo, "for d in; do cd ../other; done; git commit -m ok", true},
		{repo, "! cd ../other || git commit -m ok", false},
		{repo, "cd ../missing; git commit -m ok", true},
		{repo, "cd ../missing || git commit -m ok", true},
		{repo, "cd ../missing" + commit, false},
		{repo, "cd ../other || exit 1\ngit commit -m ok", false},
		{repo, "cd ../other || { echo no; exit 1; }; git commit -m ok", false},
		{repo, "{ cd ../other; }" + commit, false},
		{repo, "if false; then cd ../other; else cd /; fi; git commit -m ok", false},
		{other, "if true; then cd ../repo; else cd /; fi; git commit -m ok", true},
		{repo, "cd a; cd b; cd c; cd d; git commit -m ok", true}, // more places than are followed
		{repo, "mkdir ../new; cd ../new" + commit, false},
		{repo, "git worktree add ../wt nosuchref; cd ../wt; git commit -m ok", true},
		{repo, "cd \"$DIR\"; git commit -m ok", false},
		{repo, "pushd ../other; popd +1; cd -; git commit -m ok", true},
		{other, "true | cd ../repo; git commit -m ok", true}, // zsh
		{other, "cd ../repo && git status | cat && cd ../other" + commit, false},
		{repo, "pushd ../other; pushd /; popd -n; popd; git commit -m ok", true},
		{other, "pushd -n ../repo; popd" + commit, true},
		{repo, "pushd ../other && pushd / && pushd +1 && popd" + commit, true},
		{repo, "pushd ../other; echo `popd; git commit -m ok`", true},
		{other, "cd ../repo; cd ../other; cd ~-" + commit, true},

		{worktree, "(cd ~/other && git add new.go) && git add ok.go" + commit, false},
		{worktree, "git add ok.go" + commit + " -- " + worktree + "/ok.go", false},
		{worktree, "git add ." + commit + " -- " + guardItem + ".md", true},
		{worktree, "git add -n " + guardItem + ".md && git commit --allow-empty -m ok", false},
		{worktree, "git commit -m ok -- " + guardItem + ".png", true},
		{worktree, "git commit --allow-empty --mess " + guardItem, true},
		{repo, "mkdir -p x/y && cd x/y" + commit, true}, // a folder of the same repo
		{other, "mkdir x && cd x && git add ../new.go" + commit, true},
		{repo, "git worktree add -q -b w wt && cd wt && git add -A" + commit, false}, // a stage of its own
		{repo, "git clone -q ../other/.git && cd other" + commit, false},
		{repo, "mkdir n && cd n && git init -q" + commit, false},
		{repo, "git worktree add wt nosuchref; cd wt; git commit -m ok", true},
	}
	for _, c := range cases {
		if got := checkGitItemIDGuard(shellEvent(c.dir, c.cmd), owner); (got != "") != c.block {
			t.Errorf("in %s: %s: blocked=%v (%q), want %v", filepath.Base(c.dir), c.cmd, got != "", got, c.block)
		}
	}
}
