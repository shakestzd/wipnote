package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claudesettings"
	"github.com/shakestzd/wipnote/core/usage"
)

const denyRead = `{"permissions":{"deny":["Read"]}}`

func configGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.org"}, args...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// realTempDir is a folder by the name that git gives it. On macOS t.TempDir is
// below a link.
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// Without a wipnote store the project is still the checkout, not the subfolder.
func TestConfigFindsTheRootOfTheCheckout(t *testing.T) {
	configHomes(t)
	repo, tree := t.TempDir(), filepath.Join(t.TempDir(), "tree")
	configGit(t, repo, "init", "-q")
	writeTestFile(t, filepath.Join(repo, ".claude/settings.json"), denyRead)
	writeTestFile(t, filepath.Join(repo, "sub/deep/x"), "")
	configGit(t, repo, "add", ".")
	configGit(t, repo, "commit", "-qm", "x")
	configGit(t, repo, "worktree", "add", "-q", tree)
	writeTestFile(t, filepath.Join(tree, ".claude/settings.json"), `{"permissions":{"deny":["Write"]}}`)
	for dir, tool := range map[string]string{repo: "Read", tree: "Write"} {
		for _, flag := range []string{"", filepath.Join(dir, "sub/deep")} {
			t.Chdir(filepath.Join(dir, "sub/deep"))
			projectDirFlag = flag
			for args, want := range map[string]string{
				"why " + tool: "\t" + tool + "\tdenies every use", "list": "settings.json\tproject", "show .claude/settings.json": `"` + tool + `"`,
			} {
				if out := mustConfig(t, strings.Fields(args)...); !strings.Contains(out, want) {
					t.Errorf("%s with flag %q: %s", args, flag, out)
				}
			}
		}
	}
}

// Claude Code keeps the local settings of every worktree in the main checkout.
func TestConfigWhyReadsTheLocalFileOfTheMainCheckout(t *testing.T) {
	configHomes(t)
	repo, tree := realTempDir(t), filepath.Join(t.TempDir(), "tree")
	configGit(t, repo, "init", "-q")
	configGit(t, repo, "commit", "-qm", "x", "--allow-empty")
	configGit(t, repo, "worktree", "add", "-q", tree)
	local := filepath.Join(repo, claudesettings.LocalFile)
	writeTestFile(t, local, denyRead)
	writeTestFile(t, filepath.Join(repo, claudesettings.File), `{"permissions":{"deny":["Write"]}}`)
	writeTestFile(t, filepath.Join(tree, "sub/x"), "")
	for _, dir := range []string{tree, filepath.Join(tree, "sub")} {
		t.Chdir(dir)
		for _, flag := range []string{"", dir} {
			projectDirFlag = flag
			if out := mustConfig(t, "why", "Read"); !strings.Contains(out, "Read\tdenies every use") || strings.Count(out, local) != 1 {
				t.Errorf("%s with flag %q: %s", dir, flag, out)
			}
			if out := mustConfig(t, "why", "Write"); strings.Contains(out, "Write\tdenies every use") {
				t.Errorf("the shared file of the main checkout is not for a worktree: %s", out)
			}
		}
	}
}

// A submodule is the project, not the repository that holds it.
func TestConfigWhyReadsTheLocalFileOfASubmodule(t *testing.T) {
	configHomes(t)
	lib, repo := t.TempDir(), t.TempDir()
	for _, dir := range []string{lib, repo} {
		configGit(t, dir, "init", "-q")
		configGit(t, dir, "commit", "-qm", "x", "--allow-empty")
	}
	configGit(t, repo, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", lib, "sub")
	writeTestFile(t, filepath.Join(repo, "sub", claudesettings.LocalFile), `{"permissions":{"deny":["Read","Bash(git push *)"]}}`)
	writeTestFile(t, filepath.Join(repo, claudesettings.LocalFile), denyRead)
	writeTestFile(t, filepath.Join(repo, "sub/deep/x"), "")
	deep := filepath.Join(repo, "sub/deep")
	t.Chdir(deep)
	for _, flag := range []string{"", deep} {
		projectDirFlag = flag
		if out := mustConfig(t, "why", "Read"); strings.Count(out, "permissions.deny") != 1 || !strings.Contains(out, filepath.Join("sub", claudesettings.LocalFile)) {
			t.Errorf("flag %q: %s", flag, out)
		}
	}
	if !usage.LoadBashGuardRules(deep).Covers("git push x") {
		t.Error("the Bash guard misses the rule")
	}
}

// A session can start in a subfolder, which then has its own project files.
func TestConfigWhyReadsTheCurrentFolder(t *testing.T) {
	configHomes(t)
	repo := t.TempDir()
	configGit(t, repo, "init", "-q")
	for _, name := range []string{claudesettings.File, claudesettings.LocalFile} {
		writeTestFile(t, filepath.Join(repo, name), denyRead)
		writeTestFile(t, filepath.Join(repo, "sub", name), denyRead)
	}
	t.Chdir(filepath.Join(repo, "sub"))
	if out := mustConfig(t, "why", "Read"); strings.Count(out, "permissions.deny") != 4 {
		t.Error("want four files, each once:", out)
	}
	t.Chdir(repo)
	if out := mustConfig(t, "why", "Read"); strings.Count(out, "permissions.deny") != 2 {
		t.Error("want two files, each once:", out)
	}
}

// A rule at the root does not count for a session in a subfolder, so why gives
// no verdict over all files.
func TestConfigWhyGivesNoVerdictForASession(t *testing.T) {
	home, _ := configHomes(t)
	repo := realTempDir(t)
	configGit(t, repo, "init", "-q")
	const starts = "\tcounts for sessions started in its folder\n"
	root, sub, user := filepath.Join(repo, claudesettings.File), filepath.Join(repo, "sub", claudesettings.File), filepath.Join(home, claudesettings.File)
	writeTestFile(t, root, `{"permissions":{"deny":["Bash"]}}`)
	writeTestFile(t, sub, `{"permissions":{"ask":["Read"],"deny":["Write"]}}`)
	writeTestFile(t, filepath.Join(repo, claudesettings.LocalFile), `{}`)
	writeTestFile(t, user, `{"permissions":{"allow":["Bash"]}}`)
	t.Chdir(filepath.Join(repo, "sub"))
	want := user + "\tpermissions.allow\trule 1\tBash\tallows\n" + root + "\tpermissions.deny\trule 1\tBash\tdenies every use" + starts +
		"Read rules can also stop Bash. Run wipnote config why Read too.\nEdit rules can also stop Bash. Run wipnote config why Edit too.\n"
	if out := mustConfig(t, "why", "Bash"); out != want {
		t.Errorf("got %q\nwant %q", out, want)
	}
	want = "Read: No deny rule found in the files checked:\n  " + user + "\n  " + root + starts +
		"  " + filepath.Join(repo, claudesettings.LocalFile) + "\n  " + sub + starts + sub + "\tpermissions.ask\trule 1\tRead\tasks" + starts
	if out := mustConfig(t, "why", "Read"); out != want {
		t.Errorf("got %q\nwant %q", out, want)
	}
}

func TestConfigWhyListsAnExceptionAsOne(t *testing.T) {
	configHomes(t)
	writeTestFile(t, ".claude/settings.json", `{"permissions":{"deny":["Read(!sample.env)"]}}`)
	out := mustConfig(t, "why", "Read")
	if !strings.Contains(out, "No deny rule found") || !strings.Contains(out, "Read(!sample.env)") || !strings.Contains(out, "exempts paths") {
		t.Error(out)
	}
	if out := mustConfig(t, "why", "Read", "--json"); strings.Contains(out, "denied") || strings.Contains(out, "some_uses") || !strings.Contains(out, `"effect":"exempts paths"`) {
		t.Error(out)
	}
}

func TestConfigWhyNamesAManagedFolderItCannotRead(t *testing.T) {
	configHomes(t)
	claudesettings.ManagedPath = filepath.Join(t.TempDir(), "managed-settings.json")
	dir := strings.TrimSuffix(claudesettings.ManagedPath, ".json") + ".d"
	writeTestFile(t, dir, "a file in place of a folder")
	if _, _, err := runConfig(t, "why", "Read"); err == nil || !strings.Contains(err.Error(), dir) {
		t.Error(err)
	}
}

func TestConfigProjectDirMeansThatProjectAlone(t *testing.T) {
	_, project := configHomes(t)
	launch := t.TempDir()
	writeTestFile(t, filepath.Join(launch, ".claude/settings.json"), denyRead)
	t.Setenv("CLAUDE_PROJECT_DIR", launch)
	if out := mustConfig(t, "why", "Read"); !strings.Contains(out, "Read\tdenies every use") {
		t.Error("the launch project does not count:", out)
	}
	projectDirFlag = project
	if out := mustConfig(t, "why", "Read"); strings.Contains(out, "Read\tdenies every use") || strings.Contains(out, launch) {
		t.Error("--project-dir took in the launch project:", out)
	}
}

// A store of the app is a repository of its own, but the project is its code.
func TestConfigProjectDirMayNameAnAppStore(t *testing.T) {
	configHomes(t)
	store, code := t.TempDir(), t.TempDir()
	configGit(t, store, "init", "-q")
	configGit(t, code, "init", "-q")
	writeTestFile(t, filepath.Join(store, "project.json"), `{"kind":"wipnote-external-store","code_root":"`+code+`"}`)
	writeTestFile(t, filepath.Join(code, ".claude/settings.json"), denyRead)
	projectDirFlag = store
	if out := mustConfig(t, "why", "Read"); !strings.Contains(out, "Read\tdenies every use") {
		t.Error(out)
	}
}

// Outside git the project is the current folder. Neither the environment nor a
// store in a folder above picks another one.
func TestConfigOutsideGitTheProjectIsTheCurrentFolder(t *testing.T) {
	_, above := configHomes(t) // has a store
	other, here := t.TempDir(), t.TempDir()
	below := filepath.Join(above, "sub")
	writeTestFile(t, filepath.Join(other, ".wipnote", "styles.css"), "")
	for dir, text := range map[string]string{above: "above", other: "other", here: "here", below: "here"} {
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), text+"\n")
	}
	for _, env := range []string{"", "WIPNOTE_PROJECT_DIR", "CLAUDE_PROJECT_DIR"} {
		t.Setenv("WIPNOTE_SESSION_ID", "session")
		if env != "" {
			t.Setenv(env, other)
		}
		for _, dir := range []string{here, below} {
			t.Chdir(dir)
			if out := mustConfig(t, "show", "AGENTS.md"); out != "here\n" {
				t.Errorf("%s with %q: %q", dir, env, out)
			}
			if out := mustConfig(t, "list"); !strings.Contains(out, filepath.Join(dir, "AGENTS.md")) || strings.Contains(out, other) || strings.Contains(out, filepath.Join(above, "AGENTS.md")) {
				t.Errorf("%s with %q: %s", dir, env, out)
			}
		}
		if env != "" {
			t.Setenv(env, "")
		}
	}
}

func TestConfigProjectDirMustBeAFolder(t *testing.T) {
	configHomes(t)
	projectDirFlag = filepath.Join(t.TempDir(), "missing")
	if _, _, err := runConfig(t, "why", "Read"); err == nil || !strings.Contains(err.Error(), projectDirFlag) {
		t.Error(err)
	}
}

// The home folder is no project, so its .claude is not read when
// CLAUDE_CONFIG_DIR names another folder.
func TestConfigInHomeReadsTheConfigFolderAlone(t *testing.T) {
	home, _ := configHomes(t)
	writeTestFile(t, filepath.Join(home, ".claude/settings.json"), denyRead)
	t.Chdir(home)
	if out := mustConfig(t, "why", "Read"); !strings.Contains(out, "Read\tdenies every use") {
		t.Error(out)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	for _, launch := range []string{"", home} {
		t.Setenv("CLAUDE_PROJECT_DIR", launch)
		if out := mustConfig(t, "why", "Read"); strings.Contains(out, home) {
			t.Error("read the old folder:", out)
		}
	}
}

// CLAUDE_CONFIG_DIR can name the usual folder, and then changes nothing.
func TestConfigInHomeWithTheUsualFolderNamed(t *testing.T) {
	home, _ := configHomes(t)
	writeTestFile(t, filepath.Join(home, claudesettings.LocalFile), denyRead)
	t.Chdir(home)
	for _, dir := range []string{"", filepath.Join(home, ".claude")} {
		t.Setenv("CLAUDE_CONFIG_DIR", dir)
		if out := mustConfig(t, "why", "Read"); strings.Count(out, "Read\tdenies every use") != 1 {
			t.Errorf("with %q: %s", dir, out)
		}
	}
}

func TestConfigWhyKeepsBothPlacesOfOneFile(t *testing.T) {
	_, project := configHomes(t)
	configGit(t, project, "init", "-q")
	writeTestFile(t, filepath.Join(project, claudesettings.LocalFile), denyRead)
	writeTestFile(t, filepath.Join(project, "sub", "x"), "")
	if err := os.Symlink(filepath.Base(claudesettings.LocalFile), filepath.Join(project, claudesettings.File)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(project, ".claude"), filepath.Join(project, "sub", ".claude")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(project, "sub"))
	out := mustConfig(t, "why", "Read")
	for _, file := range []string{claudesettings.File, claudesettings.LocalFile, "sub/" + claudesettings.File, "sub/" + claudesettings.LocalFile} {
		if !strings.Contains(out, "/"+filepath.Base(project)+"/"+file+"\t") {
			t.Errorf("%s is missing, and it counts for other sessions:\n%s", file, out)
		}
	}
}

// A project.json in the current folder names no other project.
func TestConfigFollowsNoStoreMarkByItself(t *testing.T) {
	_, project := configHomes(t)
	other := t.TempDir()
	for _, dir := range []string{project, other} {
		configGit(t, dir, "init", "-q")
	}
	writeTestFile(t, filepath.Join(project, "project.json"), `{"kind":"wipnote-external-store","code_root":"`+other+`"}`)
	writeTestFile(t, filepath.Join(project, claudesettings.File), denyRead)
	writeTestFile(t, filepath.Join(other, claudesettings.File), `{"permissions":{"deny":["Bash"]}}`)
	for _, args := range [][]string{{"why", "Read"}, {"why", "Bash"}, {"list"}} {
		if out := mustConfig(t, args...); strings.Contains(out, other) || !strings.Contains(out, filepath.Base(project)) {
			t.Errorf("%v: %s", args, out)
		}
	}
}

// Claude Code follows links, so why does too. show and list do not.
func TestConfigWhyFollowsLinks(t *testing.T) {
	_, project := configHomes(t)
	other := t.TempDir()
	writeTestFile(t, filepath.Join(other, "settings.json"), denyRead)
	for link, target := range map[string]string{".claude": other, ".claude/settings.json": filepath.Join(other, "settings.json")} {
		if err := os.RemoveAll(filepath.Join(project, ".claude")); err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(link) != "." {
			if err := os.Mkdir(filepath.Join(project, ".claude"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(target, filepath.Join(project, link)); err != nil {
			t.Fatal(err)
		}
		if out, _, err := runConfig(t, "why", "Read"); err != nil || !strings.Contains(out, "Read\tdenies every use") {
			t.Errorf("%s: %s %v", link, out, err)
		}
		if out, _, err := runConfig(t, "show", ".claude/settings.json"); err == nil {
			t.Errorf("show followed %s: %s", link, out)
		}
		if out := mustConfig(t, "list"); !strings.Contains(out, "is a link") {
			t.Errorf("list %s: %s", link, out)
		}
	}
}

func TestConfigShowNeedsNoGit(t *testing.T) {
	configHomes(t)
	writeTestFile(t, ".git", "gitdir: /nowhere\n")
	writeTestFile(t, "CLAUDE.md", "plain\n")
	path, err := filepath.Abs("CLAUDE.md")
	if err != nil {
		t.Fatal(err)
	}
	if out := mustConfig(t, "show", path); out != "plain\n" {
		t.Error(out)
	}
	// A short path starts at the root of the checkout, which is not known here.
	if out, _, err := runConfig(t, "show", "CLAUDE.md"); err == nil || out != "" || !strings.Contains(err.Error(), "full path") {
		t.Errorf("showed one of several files: %q %v", out, err)
	}
}

// The first git call decides. A later one that works again must not hide that the
// project is not the root of the checkout.
func TestConfigStopsWhenTheFirstGitCallFails(t *testing.T) {
	configHomes(t)
	repo := t.TempDir()
	configGit(t, repo, "init", "-q")
	writeTestFile(t, filepath.Join(repo, "CLAUDE.md"), "root\n")
	writeTestFile(t, filepath.Join(repo, "sub", "CLAUDE.md"), "sub\n")
	t.Chdir(filepath.Join(repo, "sub"))
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir, path := t.TempDir(), os.Getenv("PATH")
	mark := filepath.Join(dir, "failed")
	script := "#!/bin/sh\n[ -e '" + mark + "' ] && exec '" + real + "' \"$@\"\n: > '" + mark + "'\necho 'fatal: broken once' >&2\nexit 128\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+path)
	for _, args := range [][]string{{"list"}, {"show", "CLAUDE.md"}, {"why", "Read"}} {
		if err := os.RemoveAll(mark); err != nil {
			t.Fatal(err)
		}
		if out, _, err := runConfig(t, args...); err == nil || out != "" || !strings.Contains(err.Error(), "broken once") {
			t.Errorf("%v: %q %v", args, out, err)
		}
	}
}

func TestConfigWhyNamesAnAdministratorsRule(t *testing.T) {
	configHomes(t)
	claudesettings.ManagedPath = filepath.Join(t.TempDir(), "managed-settings.json")
	writeTestFile(t, claudesettings.ManagedPath, denyRead)
	if out := mustConfig(t, "why", "Read"); !strings.Contains(out, "set by an administrator") || strings.Contains(out, "Remove") {
		t.Error(out)
	}
}

func TestConfigWhyReadsRulesLikeClaudeCode(t *testing.T) {
	configHomes(t)
	for rule, want := range map[string]string{
		"Bash()": "\tdenies every use\t", "Bash(*)": "\tdenies every use\t", "Bash(:*)": "\tdenies some uses\t", " Bash ": "\tdenies every use\t", "Bash(git push *)": "\tdenies some uses\t", "Bash(! x)": "\tdenies some uses\t",
		"Read(": "malformed", "Bash(x CANARY": "malformed", "Bash(a) b": "malformed", "Bash)": "malformed", "": "malformed", "(x)": "malformed",
	} {
		writeTestFile(t, ".claude/settings.json", `{"permissions":{"deny":["Write","`+rule+`"]}}`)
		out, _, err := runConfig(t, "why", "Bash")
		if err != nil {
			out += err.Error()
		}
		if !strings.Contains(out, want) || strings.Contains(out, "CANARY") || (want == "malformed") != (err != nil) {
			t.Errorf("%q: %s", rule, out)
		}
		if want == "malformed" && !strings.Contains(out, "permissions.deny rule 2") {
			t.Errorf("%q is not named: %s", rule, out)
		}
	}
}

// brokenGit puts a git that always fails first in the PATH.
func brokenGit(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\necho 'fatal: broken here' >&2\nexit 128\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// When git fails, the rules of the main checkout are unknown, not absent.
func TestConfigWhyReportsAGitThatFails(t *testing.T) {
	configHomes(t)
	repo, tree := t.TempDir(), filepath.Join(t.TempDir(), "tree")
	configGit(t, repo, "init", "-q")
	configGit(t, repo, "commit", "-qm", "x", "--allow-empty")
	configGit(t, repo, "worktree", "add", "-q", tree)
	writeTestFile(t, filepath.Join(repo, claudesettings.LocalFile), denyRead)
	writeTestFile(t, filepath.Join(tree, "sub", "x"), "")
	brokenGit(t)
	t.Chdir(filepath.Join(tree, "sub"))
	if out, _, err := runConfig(t, "list"); err == nil || !strings.Contains(err.Error(), "broken here") || out != "" {
		t.Errorf("list can lack the project's files: %q %v", out, err)
	}
	t.Chdir(tree)
	for _, flag := range []string{"", tree} {
		projectDirFlag = flag
		out, _, err := runConfig(t, "why", "Read")
		if err == nil || !strings.Contains(err.Error(), "broken here") || !strings.Contains(err.Error(), tree) || strings.Contains(out, "No deny rule") {
			t.Errorf("flag %q: %q %v", flag, out, err)
		}
	}
}
