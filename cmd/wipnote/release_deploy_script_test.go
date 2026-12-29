package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These run a copy of the real deploy-all.sh in a temporary repo whose origin is
// a local bare repo. The environment is built from nothing: HOME is a temp
// folder, go and wipnote are stubs, and git may only use the file protocol.

type deployRepo struct {
	releaseRepo
	remote string
	env    []string
}

func newDeployRepo(t *testing.T) deployRepo {
	t.Helper()
	d := deployRepo{releaseRepo: newReleaseRepo(t), remote: t.TempDir()}
	stubs, home := t.TempDir(), t.TempDir()
	writeStub(t, stubs, "go", "exit 0\n")
	writeStub(t, stubs, "wipnote", "exit 0\n")
	d.env = []string{
		"PATH=" + stubs + ":/usr/bin:/bin", "HOME=" + home, "TMPDIR=" + t.TempDir(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=file",
	}
	for _, name := range []string{"deploy-all.sh", "release-commit.sh"} {
		body, err := os.ReadFile(filepath.Join("../../scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		d.write("scripts/"+name, string(body))
	}
	for _, name := range []string{"plugin/.claude-plugin/plugin.json", "packages/plugin-core/manifest.json", ".claude-plugin/marketplace.json"} {
		d.write(name, "{\n  \"version\": \"1.0.0\"\n}\n")
	}
	d.write("scripts/cloud-env-setup.sh", "#!/bin/sh\nWIPNOTE_PIN=\"1.0.0\"\n# WIPNOTE_PIN=\"x\" stays\n")
	d.write("CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n\n- a change\n")
	d.write("port/packages/codex-marketplace/a.md", "a\n")
	d.write("port/packages/antigravity-extension/a.md", "a\n")
	d.write("docs/guide.md", "1\n")
	d.write("docs/old.md", "old\n")
	d.git("add", "-A")
	d.git("commit", "-q", "-m", "project")
	d.git("branch", "-M", "main")
	d.git("init", "-q", "--bare", d.remote)
	d.git("remote", "add", "origin", d.remote)
	d.git("push", "-q", "origin", "main")
	return d
}

func (d deployRepo) deploy(args ...string) (string, error) {
	d.t.Helper()
	return d.deployWithInput("", args...)
}

// deployWithInput answers the script's prompts from stdin.
func (d deployRepo) deployWithInput(stdin string, args ...string) (string, error) {
	d.t.Helper()
	cmd := exec.Command("/bin/bash", append([]string{"scripts/deploy-all.sh"}, args...)...)
	cmd.Dir, cmd.Env = d.dir, d.env
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// remoteRefs lists every ref on the remote with its commit id.
func (d deployRepo) remoteRefs() string {
	d.t.Helper()
	return d.git("ls-remote", d.remote)
}

func TestDeployPushesMainAndTag(t *testing.T) {
	d := newDeployRepo(t)

	if out, err := d.deploy("9.9.9", "--no-confirm"); err != nil {
		t.Fatalf("deploy failed: %v\n%s", err, out)
	}
	head := d.git("rev-parse", "HEAD")
	refs := d.remoteRefs()
	for _, want := range []string{head + "\trefs/heads/main", head + "\trefs/tags/v9.9.9"} {
		if !strings.Contains(refs, want) {
			t.Errorf("remote refs are missing %q:\n%s", want, refs)
		}
	}
	if got, want := d.git("log", "-1", "--format=%s"), "release: v9.9.9"; got != want {
		t.Errorf("subject = %q, want %q", got, want)
	}
}

func TestDeployPublishesNothingAfterARefusal(t *testing.T) {
	d := newDeployRepo(t)
	d.write("hooked.txt", "x\n")
	d.hook("pre-commit", "git add hooked.txt\n")
	head, refs := d.git("rev-parse", "HEAD"), d.remoteRefs()

	for _, run := range []string{"first run", "rerun"} {
		out, err := d.deploy("9.9.9", "--no-confirm")
		if err == nil || !strings.Contains(out, strayMessage+"hooked.txt\n") {
			t.Errorf("%s: want a refusal that names hooked.txt, err=%v\n%s", run, err, out)
		}
		if got := d.remoteRefs(); got != refs {
			t.Errorf("%s: remote refs = %q, want unchanged %q", run, got, refs)
		}
		if got := d.git("rev-parse", "HEAD"); got != head {
			t.Errorf("%s: HEAD = %s, want %s", run, got, head)
		}
		if tags := d.git("tag"); tags != "" {
			t.Errorf("%s: local tags = %q, want none", run, tags)
		}
	}
}

func TestDeployDocsOnlyCommitsStagedDocs(t *testing.T) {
	d := newDeployRepo(t)
	d.write("docs/guide.md", "2\n")
	d.write("docs/new.md", "new\n")
	d.write("README.md", "readme\n")
	d.write("other.txt", "2\n")
	d.git("add", "docs", "README.md", "other.txt")
	d.git("rm", "-q", "docs/old.md")
	d.write("docs/unstaged.md", "not staged\n")
	other := d.git("ls-files", "-s", "--", "other.txt")

	out, err := d.deploy("--docs-only", "--no-confirm")
	if err != nil {
		t.Fatalf("deploy failed: %v\n%s", err, out)
	}
	if got, want := d.headFiles(), "A\tREADME.md\nM\tdocs/guide.md\nA\tdocs/new.md\nD\tdocs/old.md"; got != want {
		t.Errorf("docs commit files = %q, want %q", got, want)
	}
	if got := d.git("log", "-1", "--format=%s"); !strings.HasPrefix(got, "docs: ") {
		t.Errorf("subject = %q, want a docs: message", got)
	}
	if !strings.Contains(out, "Staged and not committed:\nother.txt\n") {
		t.Errorf("output does not name the file left behind:\n%s", out)
	}
	if got := d.git("ls-files", "-s", "--", "other.txt"); got != other {
		t.Errorf("other.txt index entry = %q, want %q", got, other)
	}
	if got, want := d.remoteRefs(), d.git("rev-parse", "HEAD")+"\trefs/heads/main"; !strings.Contains(got, want) || strings.Contains(got, "refs/tags") {
		t.Errorf("remote refs = %q, want main at HEAD and no tag", got)
	}
}

func TestDeployDocsOnlyWithoutStagedDocsCommitsNothing(t *testing.T) {
	d := newDeployRepo(t)
	d.write("other.txt", "2\n")
	d.git("add", "other.txt")
	head := d.git("rev-parse", "HEAD")

	out, err := d.deploy("--docs-only", "--no-confirm")
	if err != nil {
		t.Fatalf("deploy failed: %v\n%s", err, out)
	}
	if got := d.git("rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD = %s, want no commit", got)
	}
	if got, want := d.git("diff", "--cached", "--name-only"), "other.txt"; got != want {
		t.Errorf("still staged = %q, want %q", got, want)
	}
}

// commitBeforePublish puts a git wrapper first on PATH. Just before the script's
// first tag or push it commits late.txt, as another process could.
func (d deployRepo) commitBeforePublish() {
	d.t.Helper()
	d.wrapGit(`case "$1" in tag|push)
  if [ ! -e .git/late ]; then
    : > .git/late
    echo x > late.txt
    "$realGit" add late.txt && "$realGit" commit -q -m theirs -- late.txt
  fi ;;
esac
`)
}

func TestDeployPublishesOnlyTheCheckedCommit(t *testing.T) {
	for _, tc := range []struct {
		name, stage string
		args        []string
		tag         bool
	}{
		{"release", "", []string{"9.9.9", "--no-confirm"}, true},
		{"docs only", "docs/guide.md", []string{"--docs-only", "--no-confirm"}, false},
		{"docs only, nothing to commit", "", []string{"--docs-only", "--no-confirm"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDeployRepo(t)
			if tc.stage != "" {
				d.write(tc.stage, "2\n")
				d.git("add", tc.stage)
			}
			d.commitBeforePublish()

			if out, err := d.deploy(tc.args...); err != nil {
				t.Fatalf("deploy failed: %v\n%s", err, out)
			}
			if got := d.git("log", "-1", "--format=%s"); got != "theirs" {
				t.Fatalf("local tip = %q, want the late commit", got)
			}
			checked := d.git("rev-parse", "HEAD^")
			want := checked + "\trefs/heads/main"
			if tc.tag {
				want += "\n" + checked + "\trefs/tags/v9.9.9"
			}
			if got := d.remoteRefs(); !strings.HasSuffix(got, want) {
				t.Errorf("remote refs = %q, want %q", got, want)
			}
		})
	}
}

// git reads [id] as a wildcard unless the pathspec is literal.
func TestDeployDocsOnlyReadsStagedNamesLiterally(t *testing.T) {
	d := newDeployRepo(t)
	d.write("docs/[id].md", "route\n")
	d.git("add", "docs")
	d.write("docs/i.md", "not staged\n")

	if out, err := d.deploy("--docs-only", "--no-confirm"); err != nil {
		t.Fatalf("deploy failed: %v\n%s", err, out)
	}
	if got, want := d.headFiles(), "A\tdocs/[id].md"; got != want {
		t.Errorf("docs commit files = %q, want %q", got, want)
	}
	if got, want := d.git("status", "--porcelain", "--", "docs"), "?? docs/i.md"; got != want {
		t.Errorf("docs status = %q, want %q", got, want)
	}
}

// A push from another branch would publish that branch's commits to main.
func TestDeployRefusesToPushOffMain(t *testing.T) {
	for _, tc := range []struct {
		name, checkout, says, stdin string
		args                        []string
	}{
		{"release", "-qb feature", "branch feature", "", []string{"9.9.9", "--no-confirm"}},
		{"docs only", "-qb feature", "branch feature", "", []string{"--docs-only", "--no-confirm"}},
		{"yes at the prompt", "-qb feature", "branch feature", "yyy", []string{"9.9.9"}},
		{"detached HEAD", "-q --detach", "a detached HEAD", "", []string{"9.9.9", "--no-confirm"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDeployRepo(t)
			d.git(append([]string{"checkout"}, strings.Fields(tc.checkout)...)...)
			d.write("docs/guide.md", "2\n")
			d.git("add", "docs/guide.md")
			d.git("commit", "-q", "-m", "branch work")
			d.write("docs/guide.md", "3\n")
			d.git("add", "docs/guide.md")
			head, refs := d.git("rev-parse", "HEAD"), d.remoteRefs()

			out, err := d.deployWithInput(tc.stdin, tc.args...)
			if err == nil || !strings.Contains(out, "Pushes run from main only, and this is "+tc.says) {
				t.Errorf("want a refusal that names %s, err=%v\n%s", tc.says, err, out)
			}
			if got := d.remoteRefs(); got != refs {
				t.Errorf("remote refs = %q, want unchanged %q", got, refs)
			}
			if got := d.git("rev-parse", "HEAD"); got != head {
				t.Errorf("HEAD = %s, want %s", got, head)
			}
			versions := []string{"CHANGELOG.md", "plugin", "packages", ".claude-plugin"}
			if got := d.git(append([]string{"status", "--porcelain", "--"}, versions...)...); got != "" {
				t.Errorf("version files changed: %q", got)
			}
		})
	}
}

func TestDeployRunsOffMainWithoutPushing(t *testing.T) {
	for _, args := range [][]string{{"9.9.9", "--dry-run"}, {"--build-only"}} {
		d := newDeployRepo(t)
		d.git("checkout", "-qb", "feature")

		out, err := d.deploy(args...)
		if err != nil || !strings.Contains(out, "Not on main branch (on: feature)") {
			t.Errorf("%v: want a run with a warning, err=%v\n%s", args, err, out)
		}
	}
}

func (d deployRepo) wrapGit(body string) {
	d.t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		d.t.Fatal(err)
	}
	stubs := strings.Split(strings.TrimPrefix(d.env[0], "PATH="), ":")[0]
	writeStub(d.t, stubs, "git", `realGit="`+realGit+`"`+"\n"+body+"\n"+`exec "$realGit" "$@"`)
}

func TestDeployRejectedMainLeavesNoTag(t *testing.T) {
	d := newDeployRepo(t)
	ahead := d.git("commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "remote change")
	d.git("push", "origin", ahead+":refs/heads/main")
	refs := d.remoteRefs()
	if out, err := d.deploy("9.9.9", "--no-confirm"); err == nil {
		t.Fatalf("expected main to be rejected:\n%s", out)
	}
	if got := d.remoteRefs(); got != refs || strings.Contains(got, "refs/tags/") {
		t.Errorf("expected unchanged main and no tag, got:\n%s", got)
	}
}

func TestDeployIgnoresMovedLocalTag(t *testing.T) {
	d := newDeployRepo(t)
	d.wrapGit(`if [ "$1" = push ]; then
  "$realGit" tag -f v9.9.9 HEAD^ || exit 1
fi`)
	if out, err := d.deploy("9.9.9", "--no-confirm"); err != nil {
		t.Fatalf("deploy failed: %v\n%s", err, out)
	}
	if got, want := d.remoteRefs(), d.git("rev-parse", "HEAD")+"\trefs/tags/v9.9.9"; !strings.Contains(got, want) {
		t.Errorf("expected %q, got:\n%s", want, got)
	}
}

func TestDeployDisablesFollowTags(t *testing.T) {
	for _, arg := range []string{"9.9.9", "--docs-only"} {
		t.Run(arg, func(t *testing.T) {
			d := newDeployRepo(t)
			d.git("config", "push.followTags", "true")
			d.git("tag", "-a", "unrelated", "-m", "unrelated")
			if arg == "--docs-only" {
				d.write("docs/guide.md", "2\n")
				d.git("add", "docs")
			}
			if out, err := d.deploy(arg, "--no-confirm"); err != nil {
				t.Fatalf("deploy failed: %v\n%s", err, out)
			}
			if got := d.remoteRefs(); strings.Contains(got, "refs/tags/unrelated") {
				t.Errorf("published unrelated tag:\n%s", got)
			}
		})
	}
}

func TestDeployDocsOnlyStopsOnDiffFailure(t *testing.T) {
	d := newDeployRepo(t)
	refs := d.remoteRefs()
	d.git("commit", "--allow-empty", "-m", "unpushed")
	d.write("docs/guide.md", "2\n")
	d.git("add", "docs")
	d.wrapGit(`if [ "$1" = diff ] && [ "$2" = --cached ]; then exit 2; fi`)
	if out, err := d.deploy("--docs-only", "--no-confirm"); err == nil || !strings.Contains(out, "docs commit failed") {
		t.Errorf("expected docs commit failure, err=%v\n%s", err, out)
	}
	if got := d.remoteRefs(); got != refs {
		t.Errorf("remote refs = %q, want unchanged %q", got, refs)
	}
}
