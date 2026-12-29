package gitwatch

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const openPRCall = "gh pr list --repo=github.com/acme/widgets --head=topic --state=open --limit=100 --json=" + openPRFields

// Only the pull request with this repository, head and base is the branch's.
func TestFindOpenPR(t *testing.T) {
	for name, tc := range map[string]struct {
		out     string
		number  int
		refusal string // "" with no number: ErrNoPR
	}{
		"none": {`[]`, 0, ""},
		"a fork's branch of the same name": {
			`[{"number":3,"url":"u3","headRefName":"topic","baseRefName":"main","isCrossRepository":true}]`, 0, ""},
		"another head": {
			`[{"number":3,"url":"u3","headRefName":"topic2","baseRefName":"main"}]`, 0, ""},
		"the one for this base": {
			`[{"number":5,"url":"u5","headRefName":"topic","baseRefName":"release"},{"number":4,"url":"u4","headRefName":"topic","baseRefName":"main"}]`, 4, ""},
		"another base": {
			`[{"number":6,"url":"u6","headRefName":"topic","baseRefName":"release"}]`, 0, "#6 of topic merges into release and not into main: u6"},
	} {
		t.Run(name, func(t *testing.T) {
			r := &FakeRunner{Results: map[string]FakeResult{openPRCall: {Stdout: tc.out}}}
			pr, err := FindOpenPR(context.Background(), r, "github.com/acme/widgets", "topic", "main")
			switch {
			case tc.number != 0:
				if err != nil || pr.Number != tc.number {
					t.Fatalf("pr %+v err %v, want #%d", pr, err, tc.number)
				}
			case tc.refusal != "":
				if err == nil || errors.Is(err, ErrNoPR) || !strings.Contains(err.Error(), tc.refusal) {
					t.Fatalf("pr %+v err %v, want a refusal with %q", pr, err, tc.refusal)
				}
			case !errors.Is(err, ErrNoPR):
				t.Fatalf("pr %+v err %v, want ErrNoPR", pr, err)
			}
		})
	}
}

func TestOriginRepo(t *testing.T) {
	const ours = "github.com/acme/widgets"
	for _, tc := range []struct{ fetch, push, want string }{
		{"https://github.com/acme/widgets", "https://github.com/acme/widgets", ours},
		{"https://user:s3cr3t@github.com/acme/widgets.git", "git@github.com:acme/widgets.git", ours},
		{"ssh://git@github.com:22/acme/widgets.git", "git@github.com:Acme/widgets.git", ours},
		{"https://github.com/upstream/widgets", "git@github.com:acme/widgets.git", ""},
		{"/srv/git/acme/widgets.git", "/srv/git/acme/widgets.git", ""},
		{"git@github.com:acme/widgets.git", "https://user:s3cr3t@github.com/acme/widgets\ngit@github.com:acme/widgets.git", ""},
		{"https://user:s3cr3t@github.com/widgets", "https://user:s3cr3t@github.com/widgets", ""},
	} {
		r := &FakeRunner{Results: map[string]FakeResult{
			"git --no-replace-objects remote get-url origin":              {Stdout: tc.fetch + "\n"},
			"git --no-replace-objects remote get-url --push --all origin": {Stdout: tc.push + "\n"},
		}}
		got, address, err := OriginRepo(context.Background(), r)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("fetch %s push %s: %q (%v), want %q", tc.fetch, tc.push, got, err, tc.want)
		}
		if err == nil && address != tc.push {
			t.Errorf("the push goes to %s, want %s", address, tc.push)
		}
		if strings.Contains(tc.push, "\n") && !strings.Contains(err.Error(), "pushes to 2 addresses") {
			t.Errorf("err %v, want the number of addresses", err)
		}
		if err != nil && strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("the error shows the address: %v", err)
		}
	}
}

// GH reports gh's own words on a failure, and a signed-out gh as not available.
func TestGH(t *testing.T) {
	r := &FakeRunner{Results: map[string]FakeResult{
		"gh pr ready 4": {Stderr: "GraphQL: no permission\nmore", Exit: 1},
		"gh pr ready 5": {Stderr: "To get started, run: gh auth login", Exit: 4},
		"gh pr ready 6": {Stdout: "done\n"},
	}}
	if _, err := GH(context.Background(), r, "pr", "ready", "4"); err == nil || err.Error() != "gh pr ready: GraphQL: no permission" {
		t.Errorf("err %v", err)
	}
	if _, err := GH(context.Background(), r, "pr", "ready", "5"); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("err %v, want ErrNotAvailable", err)
	}
	if out, err := GH(context.Background(), r, "pr", "ready", "6"); err != nil || out != "done" {
		t.Errorf("out %q err %v", out, err)
	}
}

func TestIsOrigin(t *testing.T) {
	const enterprise = "github.example.test"
	for _, tc := range []struct {
		origin, named, host string
		want                bool
	}{
		{"git@github.com:acme/widgets.git", "acme/widgets", "", true},
		{"https://github.com/acme/widgets", "Acme/Widgets", "", true},
		{"https://github.com/acme/widgets", "github.com/acme/widgets", "", true},
		{"https://github.com/acme/widgets", "https://github.com/acme/widgets.git", "", true},
		{"https://github.com/acme/widgets", "git@github.com:acme/widgets.git", "", true},
		{"https://github.com/acme/widgets", "fork/widgets", "", false},
		{"https://github.com/acme/widgets", "acme/gadgets", "", false},
		{"https://github.com/acme/widgets", "github.example.test/acme/widgets", "", false},
		{"https://github.com/acme/widgets", "$REPO", "", false},
		{"/srv/widgets.git", "acme/widgets", "", false},
		{"https://github.example.test/acme/widgets", "github.example.test/acme/widgets", "", true},
		{"https://github.example.test/acme/widgets", "acme/widgets", "", false},
		{"https://github.example.test/acme/widgets", "acme/widgets", enterprise, true},
		{"https://github.com/acme/widgets", "acme/widgets", enterprise, false},
		{"https://github.com/acme/widgets", "github.com/acme/widgets", enterprise, true},
		{"/srv/widgets.git", "", "", true},
		{"https://github.com/acme/widgets", "", enterprise, false},
		{"https://github.example.test/acme/widgets", "", enterprise, true},
	} {
		r := &FakeRunner{Results: map[string]FakeResult{"git --no-replace-objects remote get-url origin": {Stdout: tc.origin + "\n"}}}
		if got := IsOrigin(context.Background(), r, tc.named, tc.host); got != tc.want {
			t.Errorf("%q with host %q names %s: %v, want %v", tc.named, tc.host, tc.origin, got, tc.want)
		}
	}
	if IsOrigin(context.Background(), &FakeRunner{}, "acme/widgets", "") {
		t.Error("a clone with no origin has a named repository")
	}
}
