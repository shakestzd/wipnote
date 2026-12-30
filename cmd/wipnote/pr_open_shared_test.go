package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The open pull requests are read once, and only for shared commits.
func TestPROpen_SharedCommits(t *testing.T) {
	for name, tc := range map[string]struct {
		base    string // of the other branch's pull request; "" for a failed read
		refused bool
		want    string
	}{
		"a lower branch with a pull request": {"main", true, "its open pull request #5 brings them"},
		"an upper branch":                    {"topic", false, "notice: [stacked-branch] the branch shares 1 commits with other"},
		"a failed read":                      {"", false, "Not checked whether they are in an open pull request: read the open pull requests: gh pr list: HTTP 502"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPRProject(t)
			p.git("branch", "other")
			p.write("c.go", "package a\n")
			p.git("commit", "-q", "-m", "feat: add c")
			if tc.base != "" {
				open := `[{"number":5,"headRefName":"other","headRefOid":"` + p.git("rev-parse", "other") + `","baseRefName":"` + tc.base + `"}]`
				if err := os.WriteFile(filepath.Join(p.gh, "open"), []byte(open), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out, err := p.open(merge, "--check")
			if (err != nil) != tc.refused || !strings.Contains(out, tc.want) || !strings.Contains(out, "feat: add one") {
				t.Errorf("err %v\n%s", err, out)
			}
			if calls := p.file("calls"); strings.Count(calls, "pr list") != 1 {
				t.Errorf("want one read of the list:\n%s", calls)
			}
		})
	}
}
