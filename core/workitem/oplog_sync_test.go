package workitem

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/oplog"
)

// syncStores returns two stores and the folder they sync through.
func syncStores(t *testing.T) (a, b, folder string) {
	t.Helper()
	base := t.TempDir()
	return filepath.Join(base, "a"), filepath.Join(base, "b"), filepath.Join(base, "exchange")
}

func mustSync(t *testing.T, store, folder string) SyncReport {
	t.Helper()
	r, err := SyncOpLog(store, folder)
	if err != nil {
		t.Fatalf("sync %s: %v", store, err)
	}
	return r
}

func readNode(t *testing.T, store, id string) *models.Node {
	t.Helper()
	n, err := htmlparse.ParseFile(filepath.Join(store, "features", id+".html"))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSyncOpLog_TwoStoresMergeTheirChanges(t *testing.T) {
	a, b, folder := syncStores(t)
	id := "feat-aaaa1111"
	node := opLogNode(id)
	if _, err := WriteNodeHTML(filepath.Join(a, "features"), node); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, folder)
	if r := mustSync(t, b, folder); len(r.Updated) != 1 || r.Received == 0 {
		t.Fatalf("b's first sync = %+v", r)
	}

	// Each copy changes a different part of the item.
	na := readNode(t, a, id)
	na.Status = models.StatusInProgress
	if _, err := WriteNodeHTML(filepath.Join(a, "features"), na); err != nil {
		t.Fatal(err)
	}
	nb := readNode(t, b, id)
	nb.AddEdge(models.Edge{TargetID: "abc123", Relationship: "committed_in", Title: "a commit"})
	if _, err := WriteNodeHTML(filepath.Join(b, "features"), nb); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, folder)
	mustSync(t, b, folder)
	mustSync(t, a, folder)

	for name, store := range map[string]string{"a": a, "b": b} {
		n := readNode(t, store, id)
		if n.Status != models.StatusInProgress {
			t.Errorf("%s: status = %s", name, n.Status)
		}
		if e := n.Edges["committed_in"]; len(e) != 1 || e[0].TargetID != "abc123" {
			t.Errorf("%s: edges = %+v", name, n.Edges)
		}
		if r, err := VerifyOpLog(store, false); err != nil || len(r.Behind) != 0 {
			t.Errorf("%s: verify = %+v, err=%v", name, r, err)
		}
	}
	sa, _ := oplog.State(readNode(t, a, id))
	sb, _ := oplog.State(readNode(t, b, id))
	if len(oplog.Diff(sa, sb)) != 0 {
		t.Errorf("the two copies differ: %+v", oplog.Diff(sa, sb))
	}
	if r := mustSync(t, a, folder); r.Received != 0 || r.Sent != 0 || len(r.Updated) != 0 {
		t.Errorf("a sync with nothing new did work: %+v", r)
	}
}

func TestSyncOpLog_ItemWithNoLogIsSent(t *testing.T) {
	a, b, folder := syncStores(t)
	t.Setenv(opLogOffEnv, "off")
	if _, err := WriteNodeHTML(filepath.Join(a, "features"), opLogNode("feat-aaaa1111")); err != nil {
		t.Fatal(err)
	}
	t.Setenv(opLogOffEnv, "")
	if r := mustSync(t, a, folder); r.Sent != 1 {
		t.Fatalf("a = %+v", r)
	}
	mustSync(t, b, folder)
	if readNode(t, b, "feat-aaaa1111").Title != "Log me" {
		t.Error("b did not get the item")
	}
}

func TestSyncOpLog_DeleteWinsOverAnEdit(t *testing.T) {
	a, b, folder := syncStores(t)
	id := "feat-aaaa1111"
	if _, err := WriteNodeHTML(filepath.Join(a, "features"), opLogNode(id)); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, folder)
	mustSync(t, b, folder)

	if err := os.Remove(filepath.Join(a, "features", id+".html")); err != nil {
		t.Fatal(err)
	}
	recordNodeDelete(filepath.Join(a, "features"), id)
	nb := readNode(t, b, id)
	nb.Status = models.StatusDone
	if _, err := WriteNodeHTML(filepath.Join(b, "features"), nb); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, folder)
	if r := mustSync(t, b, folder); len(r.Removed) != 1 {
		t.Fatalf("b = %+v", r)
	}
	mustSync(t, a, folder)
	for name, store := range map[string]string{"a": a, "b": b} {
		if _, err := os.Stat(filepath.Join(store, "features", id+".html")); !os.IsNotExist(err) {
			t.Errorf("%s still has the deleted item (err=%v)", name, err)
		}
	}
}

func TestSyncOpLog_RejectsBadFilesAndSkipsOtherTypes(t *testing.T) {
	a, _, folder := syncStores(t)
	id := "feat-aaaa1111"
	if _, err := WriteNodeHTML(filepath.Join(a, "features"), opLogNode(id)); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, folder)
	entries, err := os.ReadDir(filepath.Join(folder, id))
	if err != nil || len(entries) != 1 {
		t.Fatalf("exchange folder: %v, %d file(s)", err, len(entries))
	}
	good := entries[0].Name()
	data, _ := os.ReadFile(filepath.Join(folder, id, good))
	bad := map[string][]byte{
		// Same name shape, changed content.
		"1700000000000-0000-deadbeef-000000000000.json": data,
		// A clock far in the future, with a hash that matches nothing.
		"9999999999999-0000-deadbeef-111111111111.json": data,
		"notes.json": []byte("{}"),
	}
	for name, content := range bad {
		if err := os.WriteFile(filepath.Join(folder, id, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(folder, "plan-cccc3333"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := mustSync(t, a, folder)
	if r.Received != 0 || len(r.Rejected) != len(bad) || r.Skipped != 1 || len(r.Updated) != 0 {
		t.Fatalf("sync = %+v", r)
	}
	if n := readNode(t, a, id); n.Title != "Log me" {
		t.Errorf("a rejected file changed the item: %+v", n)
	}
}

func TestSyncOpLog_RefusesAFolderInsideAStore(t *testing.T) {
	a, b, _ := syncStores(t)
	_, err := SyncOpLog(a, filepath.Join(b, ".wipnote", "ops"))
	if err == nil || !strings.Contains(err.Error(), "inside a wipnote store") {
		t.Fatalf("err = %v", err)
	}
}

func TestSyncOpLog_SupplementalSectionsTravel(t *testing.T) {
	a, b, folder := syncStores(t)
	id := "feat-aaaa1111"
	dir := filepath.Join(a, "features")
	if _, err := WriteNodeHTML(dir, opLogNode(id)); err != nil {
		t.Fatal(err)
	}
	// A writer outside WriteNodeHTML adds a spec section, as `spec generate` does.
	path := filepath.Join(dir, id+".html")
	html, _ := os.ReadFile(path)
	section := `<section class="spec"><h2>Spec</h2><p>It must sync.</p></section>`
	withSpec := strings.Replace(string(html), "</body>", section+"\n</body>", 1)
	if err := os.WriteFile(path, []byte(withSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, _ := VerifyOpLog(a, false); len(r.Behind) != 1 {
		t.Fatalf("verify did not see the new section: %+v", r)
	}
	mustSync(t, a, folder)
	mustSync(t, b, folder)
	got, err := os.ReadFile(filepath.Join(b, "features", id+".html"))
	if err != nil || !strings.Contains(string(got), section) {
		t.Fatalf("b lacks the spec section (err=%v)", err)
	}
	if r, _ := VerifyOpLog(b, false); len(r.Behind) != 0 {
		t.Errorf("b verify = %+v", r)
	}
}
