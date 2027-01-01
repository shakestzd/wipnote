package workitem

import (
	"encoding/json"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"os"
	"strings"
	"testing"
)

func TestTaskStepHTML(t *testing.T) {
	for _, status := range []string{"", "pending", "in_progress", "completed"} {
		t.Run("status_"+status, func(t *testing.T) {
			n := &models.Node{ID: "example", Type: "feature", Title: "Example"}
			step := models.Step{Description: "Read", Completed: status == "" || status == "completed"}
			if status != "" {
				requireTaskOK(t, json.Unmarshal([]byte(`{"status":"`+status+`","details":"a\n\"b\"","owner":"Jo","active_form":"Reading","depends_on":["abc"]}`), &step))
			}
			n.Steps = []models.Step{step}
			raw, err := renderNodeHTML(n)
			requireTaskOK(t, err)
			got, err := htmlparse.ParseString(raw)
			requireTaskOK(t, err)
			if len(got.Steps) != 1 || got.Steps[0].Completed != step.Completed {
				t.Fatal(got.Steps)
			}
			if status == "" {
				if !strings.Contains(raw, `<li data-completed="true">`) {
					t.Fatal(raw)
				}
				return
			}
			b, err := json.Marshal(got.Steps[0])
			requireTaskOK(t, err)
			for _, want := range []string{`"status":"` + status + `"`, `"owner":"Jo"`, `"details":"a\n\"b\""`, `"active_form":"Reading"`, `"depends_on":["abc"]`} {
				if !strings.Contains(string(b), want) {
					t.Errorf("missing %s in %s", want, b)
				}
			}
		})
	}
}

func TestTaskScope(t *testing.T) {
	p := taskProject(t)
	a, err := p.Features.Create("A")
	requireTaskOK(t, err)
	b, err := p.Features.Create("B")
	requireTaskOK(t, err)
	for _, n := range []*models.Node{a, b} {
		requireTaskOK(t, p.Features.Edit(n.ID).AddStep("manual").Save())
	}
	first := p.Tasks("family", a.ID)
	other := p.Tasks("family", b.ID)
	path := p.Features.nodePath(a.ID)
	before, err := os.Stat(path)
	requireTaskOK(t, err)
	list, err := first.List()
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	id := list[0].ID
	again, err := first.List()
	if err != nil || id == "" || len(id) > 20 || again[0].ID != id {
		t.Fatal(again, err)
	}
	after, err := os.Stat(path)
	if err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("list wrote file", err)
	}
	result, err := other.Update(TaskInput{TaskID: id, Status: "completed"})
	if err != nil || result.Success || result.Error == "" {
		t.Fatal(result, err)
	}
	if _, err := first.Update(TaskInput{TaskID: id, Status: "deleted"}); err != nil {
		t.Fatal(err)
	}
	requireTaskOK(t, p.Features.Edit(a.ID).AddStep("manual").Save())
	again, err = first.List()
	if err != nil || again[0].ID == id {
		t.Fatal("reused deleted id", err)
	}
}

func TestTaskConcurrentWriters(t *testing.T) {
	p := taskProject(t)
	n, err := p.Features.Create("A")
	requireTaskOK(t, err)
	done := make(chan error, 2)
	for _, s := range []string{"one", "two"} {
		go func() { _, err := p.Tasks(s, n.ID).Create(TaskInput{Subject: &s}); done <- err }()
	}
	for range 2 {
		requireTaskOK(t, <-done)
	}
	list, err := p.Tasks("one", n.ID).List()
	if err != nil || len(list) != 2 || list[0].ID == list[1].ID {
		t.Fatal(list, err)
	}
}

func TestTaskFamilyMoveRetry(t *testing.T) {
	p := taskProject(t)
	n, err := p.Features.Create("Item")
	requireTaskOK(t, err)
	family := p.Tasks("shared", "")
	a, b := draftTask(t, family), draftTask(t, family)
	if _, err := family.Update(TaskInput{TaskID: a.ID, AddBlocks: []string{b.ID}}); err != nil {
		t.Fatal(err)
	}
	c := draftTask(t, family)
	if _, err := family.Update(TaskInput{TaskID: c.ID, Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Tasks("other", "").List(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	n.Steps = []models.Step{{StepID: a.ID, Description: "winner"}}
	if _, err := WriteNodeHTML(p.Features.Dir(), n); err != nil {
		t.Fatal(err)
	}
	item := p.Tasks("shared", n.ID)
	requireTaskOK(t, item.MoveUnfinished())
	if got, err := item.List(); err != nil || len(got) != 3 || got[0].Subject != "winner" || got[1].Subject != "draft" || got[1].ID == a.ID || got[2].ID != b.ID || len(got[2].BlockedBy) != 1 || got[2].BlockedBy[0] != got[1].ID {
		t.Fatal(got, err)
	}
	if got, err := family.List(); err != nil || len(got) != 1 || got[0].ID != c.ID {
		t.Fatal(got, err)
	}
}

func requireTaskOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func taskProject(t *testing.T) *Project {
	t.Helper()
	p, err := Open(t.TempDir(), "test")
	requireTaskOK(t, err)
	return p
}

func TestTaskLegacyIDs(t *testing.T) {
	p := taskProject(t)
	n, err := p.Features.Create("old")
	requireTaskOK(t, err)
	n.Steps = []models.Step{{Description: "first", Completed: true}, {StepID: "old", Description: "second", Status: "in_progress"}}
	if _, err := WriteNodeHTML(p.Features.Dir(), n); err != nil {
		t.Fatal(err)
	}
	store := p.Tasks("family", n.ID)
	steps, err := store.List()
	if err != nil || len(steps) != 2 || steps[0].ID == "" || steps[0].Status != "completed" {
		t.Fatal(steps, err)
	}
	requireTaskOK(t, p.Features.CompleteStep(n.ID, 2))
	again, err := store.List()
	if err != nil || again[1].ID != steps[1].ID || again[1].Status != "completed" {
		t.Fatal(again, err)
	}
}
