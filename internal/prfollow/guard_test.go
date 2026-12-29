package prfollow

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// Every way a worker is likely to push fails, and the real remote stays as it is.
func TestAWorkersPushesFail(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.git("remote", "add", "two", r.origin)
	r.git("config", "remote.two.pushurl", "file://"+r.origin)
	r.git("config", "url."+filepath.Dir(r.origin)+"/.pushInsteadOf", "alias:")
	r.git("remote", "add", "three", "alias:origin.git")
	r.commit("one.txt", "changed")
	_, remotes, err := Destination(context.Background(), &Gate{Reads: gitwatch.ExecRunner{Dir: r.work}}, r.origin)
	if err != nil {
		t.Fatal(err)
	}
	before := r.in(r.origin, "for-each-ref")
	push := func(env []string, to string) (string, error) {
		cmd := exec.Command("git", "push", "--force", to, "HEAD:refs/heads/fix/one")
		cmd.Dir, cmd.Env = r.work, env
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	env := WorkerEnv(exec.Command("git").Environ(), remotes, "/no/login")
	for _, to := range []string{"origin", "two", "three", r.origin, "file://" + r.origin} {
		if out, err := push(env, to); err == nil || !strings.Contains(out, "wipnote-no-push") {
			t.Errorf("push to %s: %v\n%s", to, err, out)
		}
	}
	if after := r.in(r.origin, "for-each-ref"); after != before {
		t.Errorf("the remote changed:\n%s", after)
	}
	fetch := exec.Command("git", "fetch", "origin")
	fetch.Dir, fetch.Env = r.work, env
	if out, err := fetch.CombinedOutput(); err != nil {
		t.Errorf("a fetch still works: %v\n%s", err, out)
	}
	// Without the guard the same push arrives, so the test proves the guard.
	if out, err := push(exec.Command("git").Environ(), "two"); err != nil || r.remote() != r.git("rev-parse", "HEAD") {
		t.Errorf("an unguarded push: %v\n%s", err, out)
	}
}

func TestAWorkerGetsNoGitHubLogin(t *testing.T) {
	t.Parallel()
	env := WorkerEnv([]string{"PATH=/bin", "GH_TOKEN=a", "GITHUB_TOKEN=b", "GH_ENTERPRISE_TOKEN=c", "GITHUB_ENTERPRISE_TOKEN=d", "GIT_ASKPASS=e",
		"GH_CONFIG_DIR=/etc/gh", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=Me"}, RemoteURLs{}, "/no/login")
	want := []string{"PATH=/bin", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=Me",
		"GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=", "GIT_CONFIG_KEY_2=" + noPush + ".pushInsteadOf", "GIT_CONFIG_VALUE_2=",
		"GIT_CONFIG_COUNT=3", "GH_CONFIG_DIR=/no/login", "GIT_TERMINAL_PROMPT=0"}
	if !slices.Equal(env, want) {
		t.Errorf("env %q", env)
	}
}
