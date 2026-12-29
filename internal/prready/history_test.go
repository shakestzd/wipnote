package prready

import (
	"strings"
	"testing"
)

// A push sends the whole history, so a credential is found in each of its
// parts.
func TestCheck_ACredentialAnywhereInTheHistory(t *testing.T) {
	for name, tc := range map[string]struct {
		build func(fixture)
		where string
	}{
		"a merge message": {func(f fixture) { f.merge("merge " + leaked) }, "the message of commit"},
		"what a merge adds itself": {func(f fixture) {
			f.merge("merge")
			f.write("b.go", "package a\n\n// "+leaked+"\n")
			f.git("commit", "-q", "-a", "--amend", "--no-edit")
		}, "b.go:3 in commit"},
		"wipnote's store": {func(f fixture) {
			f.write(".wipnote/x.html", "a\n"+leaked+"\n")
			f.commit("store")
		}, ".wipnote/x.html:2 in commit"},
		"the message of a store commit": {func(f fixture) {
			f.write(".wipnote/x.html", "a\n")
			f.commit("store " + leaked)
		}, "the message of commit"},
		"text that a later commit removes": {func(f fixture) {
			f.write("c.go", leaked+"\n")
			f.commit("add c")
			f.git("rm", "-q", "c.go")
			f.git("commit", "-q", "-m", "remove c")
		}, "c.go:1 in commit"},
		"a binary file": {func(f fixture) {
			f.write("x.bin", "\x00\x01\n"+leaked+"\n")
			f.commit("add x")
		}, "x.bin:2 in commit"},
		"a file that git shows as binary": {func(f fixture) {
			f.write(".gitattributes", "*.raw -diff\n")
			f.write("x.raw", leaked+"\n")
			f.commit("add x")
		}, "x.raw:1 in commit"},
		"a file name": {func(f fixture) {
			f.write(leaked+"/x", "x\n")
			f.commit("add x")
		}, "the name of"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write("b.go", "package a\n")
			f.commit("add b")
			tc.build(f)
			only(t, ofRule(Check(f.input()), RuleSecret), RuleSecret, tc.where)
		})
	}
}

// Text that a merge brings from the base is public already.
func TestCheck_AMergeOfTheBaseAddsNothing(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.git("checkout", "-q", "main")
	f.write("base.go", "package a\n\n// "+leaked+"\nfunc a() {\n\tone()\n\ttwo()\n}\n")
	f.commit("old mistake")
	f.git("checkout", "-q", "topic")
	f.git("merge", "-q", "--no-ff", "-m", "merge main", "main")
	in := f.input()
	if got := Check(in); len(got) != 0 {
		t.Fatalf("findings %+v, want none", got)
	}
	in.MaxCommits = 1 // the push publishes the merge too
	if got := Check(in); len(got) != 1 || !strings.Contains(got[0].Fix, "--rebase-merges") {
		t.Errorf("a rebase of a branch with a merge drops the merge: %+v", got)
	}
}

// The store's records hold ids by design. Only a project that lets ids into
// its git history may publish them, and only there.
func TestCheck_ItemIDsInTheStore(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.write(".wipnote/features/"+itemID+".html", itemID+"\n"+itemID+"\n")
	f.commit("wipnote: update " + itemID)
	in := f.input()
	if got := ofRule(Check(in), RuleItemID); len(got) != 3 || !strings.Contains(got[1].Reason, "and so do 1 more lines") {
		t.Errorf("findings %+v, want the message, the lines and the name", got)
	}
	in.StoreIDs = true
	if got := Check(in); len(got) != 0 {
		t.Errorf("findings %+v in a project that allows ids", got)
	}
	f.write("b.go", "package a\n// "+itemID+"\n")
	f.git("add", "-A")
	f.git("commit", "-q", "-m", "note "+itemID)
	in = f.input()
	in.StoreIDs = true
	if got := ofRule(Check(in), RuleItemID); len(got) != 2 {
		t.Errorf("findings %+v outside the store, want the message and the line", got)
	}
}
