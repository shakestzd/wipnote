package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPermissionRulePrivacy(t *testing.T) {
	w := testWriter(t)
	const rule = `"Bash(curl -H \"Authorization: Bearer CANARY\" *)"`
	body := `{"permissions":{"allow":[` + rule + `],"deny":[` + rule + `]}}`
	p := fixture(t, w.Project, ".claude/settings.local.json", body)
	why, err := Why(w.Home, w.Project, "Bash")
	if err != nil || len(why.Matches) != 2 {
		t.Fatal("missing rules", err)
	}
	for _, match := range why.Matches {
		if strings.Contains(match.Rule, "CANARY") || !strings.HasPrefix(match.Rule, "Bash(") || !strings.Contains(match.Rule, "<redacted>") {
			t.Error("unsafe or unrecognizable match")
		}
	}
	if strings.Contains(why.Restore, "CANARY") {
		t.Error("restore leaked")
	}
	w.DryRun = true
	change, err := w.Unset(p, "permissions")
	if err != nil || strings.Contains(change.Diff, "CANARY") || !strings.Contains(change.Diff, "Bash(") {
		t.Error("unsafe or unrecognizable diff", err)
	}
	w.DryRun = false
	if _, err := w.Remove(p, "permissions.allow", rule); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	var settings struct {
		Permissions struct{ Allow, Deny []string }
	}
	if err != nil || json.Unmarshal(b, &settings) != nil || len(settings.Permissions.Allow) != 0 || len(settings.Permissions.Deny) != 1 {
		t.Fatal("did not match real rule")
	}
	objects := fixtureGit(t, w.root, "cat-file", "--batch-all-objects", "--batch")
	if strings.Contains(string(objects), "CANARY") || !strings.Contains(string(objects), "Bash(") {
		t.Error("unsafe or unrecognizable history")
	}
}

func TestPermissionRuleArguments(t *testing.T) {
	b, err := Filter([]byte(`{"permissions":{"ask":["Bash(curl --token CANARY *)","Bash(env TOKEN=CANARY *)","Bash(curl https://u:CANARY@example.org *)","Bash(git status)"]}}`))
	if err != nil || strings.Contains(string(b), "CANARY") || strings.Count(string(b), "Bash(") != 4 || !strings.Contains(string(b), "Bash(git status)") {
		t.Fatal("permission arguments leaked or lost")
	}
}

func TestTrackingEnvironment(t *testing.T) {
	w := testWriter(t)
	p := fixture(t, w.Project, ".claude/settings.json", `{"theme":"initial"}`)
	fixtureGit(t, w.Project, "init", "-q")
	fixtureGit(t, w.Project, "update-index", "--add", ".claude/settings.json")
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "empty-index"))
	if _, err := w.Set(p, "theme", `"oops"`); err == nil || !strings.Contains(err.Error(), "--tracked") {
		t.Error("alternate index hid tracked path", err)
	}
	expectFile(t, p, `{"theme":"initial"}`)
}

func TestRollbackRelativeAfterDirectorySwap(t *testing.T) {
	w := testWriter(t)
	const path = ".claude/settings.json"
	fixture(t, w.Project, path, `{"theme":"initial"}`)
	if _, err := w.Snapshot("initial"); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	p := fixture(t, outside, "settings.json", `{"theme":"outside"}`)
	dir := filepath.Join(w.Project, ".claude")
	if err := os.Rename(dir, dir+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Rollback("HEAD", path); err == nil {
		t.Fatal("relative rollback followed symlink")
	}
	expectFile(t, p, `{"theme":"outside"}`)
}

func TestFixtureIsolatesHome(t *testing.T) {
	inherited := t.TempDir()
	t.Setenv("HOME", inherited)
	fixture(t, t.TempDir(), "file", "")
	if os.Getenv("HOME") == inherited {
		t.Fatal("fixture retained inherited HOME")
	}
}

func TestRawPermissionStoreRefusal(t *testing.T) {
	s, _ := storeFixture(t)
	data := []byte(`{"permissions":{"deny":["Bash(curl -H \"Authorization: Bearer CANARY\" *)"]}}`)
	if _, err := s.Save([]StoreEntry{{"user/settings.json", data}}, "raw", "external"); err == nil {
		t.Fatal("store accepted raw credentials")
	}
}
func TestRuleRollbackMismatch(t *testing.T) {
	old := []byte(`{"permissions":{"allow":["Bash(<redacted>)"]}}`)
	live := []byte(`{"permissions":{"allow":["Read(*)"]}}`)
	if _, err := restoreJSON(old, live, false); err == nil {
		t.Fatal("used unrelated permission for masked rule")
	}
}

func TestFixtureRootGuard(t *testing.T) {
	real := t.TempDir()
	child := filepath.Join(real, "projects")
	temp := filepath.Join(real, "temporary")
	for _, dir := range []string{child, temp} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(child, link); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{real, child, link} {
		if err := fixtureRootError(root, real, temp); err == nil || !strings.Contains(err.Error(), "real home") {
			t.Errorf("allowed %s: %v", root, err)
		}
	}
	if err := fixtureRootError(temp, real, temp); err != nil {
		t.Fatal(err)
	}
}
