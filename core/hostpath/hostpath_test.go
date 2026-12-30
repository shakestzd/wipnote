package hostpath

import (
	"reflect"
	"testing"
)

// TestFind_MatchesHostPathsAndSkipsCI pins the scanner contract that
// `wipnote check host-paths` and the ledger writers share: developer home and
// workspace prefixes are violations, the GitHub Actions runner home is not.
func TestFind_MatchesHostPathsAndSkipsCI(t *testing.T) {
	got := Find("see /home/alice/proj and /Users/bob/x and /home/runner/work/y")
	want := []string{"/home/alice/", "/Users/bob/"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Find = %q, want %q", got, want)
	}
	if got := Find("docs/design/orch.md and /tmp/x"); len(got) != 0 {
		t.Fatalf("Find on portable text = %q, want none", got)
	}
}

// TestCheck_RefusesHostPathAndHomeDirectory is the write-time refusal. A bare
// home root (no trailing slash) and the running user's own home are refused as
// well as anything Find reports; relative paths and plain ids pass.
func TestCheck_RefusesHostPathAndHomeDirectory(t *testing.T) {
	t.Setenv("HOME", "/opt/fakehome")
	for _, bad := range []string{
		"/home/alice/proj",
		"/Users/bob",
		"/workspaces/carol",
		"/opt/fakehome",
		"/opt/fakehome/proj",
		"cwd=/private/var/folders/x/",
	} {
		if err := Check("label", bad); err == nil {
			t.Errorf("Check(%q) = nil, want a refusal", bad)
		}
	}
	for _, ok := range []string{
		"", "feat-dd8b0cde", "docs/design/orch.md", "review the parser",
		"/home/runner/work/x", "/opt/fakehomer", "/tmp/x",
	} {
		if err := Check("label", ok); err != nil {
			t.Errorf("Check(%q) = %v, want nil", ok, err)
		}
	}
}

// TestOwn: only the home folder of the user who runs the command is certain,
// with or without a path in it. The rest holds the paths of others.
func TestOwn(t *testing.T) {
	for _, tc := range []struct {
		home, in string
		n        int
		rest     string
	}{
		{"/home/ann", "see /home/ann/x and /home/bob/x", 1, "see ~/x and /home/bob/x"},
		{"/home/ann", "/home/ann:/home/bob/x", 1, "~:/home/bob/x"},
		{"/home/ann", "`/home/ann`, (/home/ann) and /home/ann.", 3, "`~`, (~) and ~."},
		{"/home/ann", "/home/anna/x /home/ann.b/x /home/ann-b", 0, "/home/anna/x /home/ann.b/x /home/ann-b"},
		{"/srv/people/ann/", "cwd=/srv/people/ann", 1, "cwd=~"},
		{"/root", "/root/x", 0, "/root/x"},
		{"/home/runner", "/home/runner/work", 0, "/home/runner/work"},
		{"/", "/x", 0, "/x"},
		{"", "/home/ann/x", 0, "/home/ann/x"},
	} {
		t.Setenv("HOME", tc.home)
		if n, rest := Own(tc.in); n != tc.n || rest != tc.rest {
			t.Errorf("home %q: Own(%q) = %d, %q, want %d, %q", tc.home, tc.in, n, rest, tc.n, tc.rest)
		}
	}
}
