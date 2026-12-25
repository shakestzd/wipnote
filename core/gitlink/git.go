package gitlink

import (
	"os/exec"
	"slices"
	"strings"
)

func git(dir string, args ...string) (string, error) { return gitIn(dir, "", args...) }

func gitIn(dir, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func holds(repoRoot, sha string) bool {
	_, err := git(repoRoot, "cat-file", "-e", sha+"^{commit}")
	return err == nil
}

// tipOf is the branch's newest commit: local, else on a remote, else the last
// one recorded.
func tipOf(repoRoot string, b Branch) string {
	// A pattern without a wildcard also matches the branches below it, such as
	// feature/login/oauth for feature/login, so ask for that one ref by name.
	if sha := localTip(repoRoot, b.Name); sha != "" {
		return sha
	}
	out, _ := git(repoRoot, "for-each-ref", "--format=%(objectname)", "refs/remotes/*/"+b.Name)
	if shas := strings.Fields(out); len(shas) > 0 {
		return shas[0]
	}
	if b.Tip != "" && holds(repoRoot, b.Tip) {
		return b.Tip
	}
	return ""
}

func localTip(repoRoot, branch string) string {
	sha, _ := git(repoRoot, "rev-parse", "--verify", "-q", "refs/heads/"+branch+"^{commit}")
	return sha
}

// defaultRefs lists the default branch as each remote and this clone have it.
func defaultRefs(repoRoot, not string) []string {
	heads, _ := git(repoRoot, "for-each-ref", "--format=%(symref:short)", "refs/remotes/*/HEAD")
	names := strings.Fields(heads)
	remotes, _ := git(repoRoot, "remote")
	for _, r := range strings.Fields(remotes) {
		names = append(names, r+"/main", r+"/master")
	}
	for _, ref := range names {
		if _, local, ok := strings.Cut(ref, "/"); ok {
			names = append(names, local)
		}
	}
	var refs []string
	for _, ref := range append(names, "main", "master") {
		if ref == not || slices.Contains(refs, ref) {
			continue
		}
		if _, err := git(repoRoot, "rev-parse", "--verify", "-q", ref+"^{commit}"); err == nil {
			refs = append(refs, ref)
		}
	}
	return refs
}

// refExists reports a local branch or any remote's branch of that name.
func refExists(repoRoot, branch string) bool {
	out, err := git(repoRoot, "for-each-ref", "--format=%(refname)", "refs/heads/"+branch, "refs/remotes/*/"+branch)
	return err == nil && out != ""
}
