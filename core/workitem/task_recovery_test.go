package workitem

import (
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/models"
)

func draftTask(t *testing.T, s TaskStore) Task {
	t.Helper()
	subject := "draft"
	task, err := s.Create(TaskInput{Subject: &subject})
	requireTaskOK(t, err)
	return task
}

func TestTaskInterruptedMove(t *testing.T) {
	for _, op := range []string{"start", "list", "create", "update"} {
		t.Run(op, func(t *testing.T) {
			p := taskProject(t)
			a, err := p.Features.Create("A")
			requireTaskOK(t, err)
			b, err := p.Features.Create("B")
			requireTaskOK(t, err)
			family := p.Tasks("f", "")
			task := draftTask(t, family)
			path := p.Features.nodePath(a.ID)
			requireTaskOK(t, os.Rename(path, path+".away"))
			if err := p.Tasks("f", a.ID).MoveUnfinished(); err == nil {
				t.Fatal("missing item")
			}
			requireTaskOK(t, os.Rename(path+".away", path))
			switch op {
			case "start":
				err = p.Tasks("f", b.ID).MoveUnfinished()
			case "list":
				_, err = family.List()
			case "create":
				checkCreateAfterMove(t, family)
			case "update":
				checkUpdateAfterMove(t, family, task.ID)
			}
			requireTaskOK(t, err)
			a, err = p.Features.Get(a.ID)
			if err != nil || len(a.Steps) != 1 || a.Steps[0].StepID != task.ID || a.Steps[0].TaskStatus() != "pending" {
				t.Fatal("original destination missing task", err)
			}
			b, err = p.Features.Get(b.ID)
			if err != nil || len(b.Steps) != 0 {
				t.Fatal("second destination received task", err)
			}
		})
	}
}

func checkUpdateAfterMove(t *testing.T, family TaskStore, id string) {
	t.Helper()
	result, err := family.Update(TaskInput{TaskID: id, Status: "completed"})
	if err != nil || result.Success || result.Error != "task not found" {
		t.Fatal(result, err)
	}
}

func TestTaskMoveReceiptSurvivesDelete(t *testing.T) {
	p := taskProject(t)
	a, err := p.Features.Create("A")
	requireTaskOK(t, err)
	f := p.Tasks("f", "")
	task := draftTask(t, f)
	// Simulate the family file left behind after the item write.
	n, err := f.read()
	requireTaskOK(t, err)
	n.Properties = map[string]any{"task-destination": a.ID, "task-transfer": "transfer1"}
	if _, err := WriteNodeHTML(f.family.Dir(), n); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(f.family.nodePath(f.root))
	requireTaskOK(t, err)
	item := p.Tasks("f", a.ID)
	requireTaskOK(t, item.MoveUnfinished())
	if r, err := item.Update(TaskInput{TaskID: task.ID, Status: "deleted"}); err != nil || !r.Success {
		t.Fatal(r, err)
	}
	requireTaskOK(t, os.WriteFile(f.family.nodePath(f.root), data, 0600))
	requireTaskOK(t, item.MoveUnfinished())
	if got, err := item.List(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestTaskLateCreate(t *testing.T) {
	for _, op := range []string{"list", "create", "update"} {
		t.Run(op, func(t *testing.T) {
			p := taskProject(t)
			a, err := p.Features.Create("A")
			requireTaskOK(t, err)
			stale := p.Tasks("f", "")
			item := p.Tasks("f", a.ID)
			requireTaskOK(t, item.MoveUnfinished())
			task := draftTask(t, stale)
			switch op {
			case "list":
				_, err = item.List()
			case "create":
				draftTask(t, item)
			case "update":
				_, err = item.Update(TaskInput{TaskID: task.ID, Status: "completed"})
			}
			requireTaskOK(t, err)
			a, err = p.Features.Get(a.ID)
			if err != nil || len(a.Steps) == 0 || a.Steps[0].StepID != task.ID || a.Steps[0].Completed != (op == "update") {
				t.Fatal("late task missing", err)
			}
		})
	}
}

func TestTaskRepeatedIDs(t *testing.T) {
	for _, id := range []string{"legacy", "t1234567890123456"} {
		p := taskProject(t)
		n, err := p.Features.Create("A")
		requireTaskOK(t, err)
		n.Steps = []models.Step{{StepID: id, Description: "first"}, {StepID: id, Description: "second"}}
		if _, err := WriteNodeHTML(p.Features.Dir(), n); err != nil {
			t.Fatal(err)
		}
		s := p.Tasks("f", n.ID)
		rows, err := s.List()
		if err != nil || len(rows) != 2 {
			t.Fatal(rows, err)
		}
		if rows[0].ID == rows[1].ID {
			t.Error("same ID", id)
		}
		if _, err := s.Update(TaskInput{TaskID: rows[1].ID, Status: "deleted"}); err != nil {
			t.Fatal(err)
		}
		if got, err := s.List(); err != nil || len(got) != 1 || got[0].Subject != "first" {
			t.Error(got, err)
		}
	}
}

func TestTaskSanitizeText(t *testing.T) {
	s := taskProject(t).Tasks("f", "")
	v := "/home/alice/private"
	created, err := s.Create(TaskInput{Subject: &v, Description: &v, Owner: &v, ActiveForm: &v})
	requireTaskOK(t, err)
	got, err := s.List()
	if err != nil || len(got) != 1 || !reflect.DeepEqual(created, got[0]) {
		t.Error(created, got, err)
	}
	n, err := s.read()
	requireTaskOK(t, err)
	step := n.Steps[0]
	for _, got := range []string{step.Description, step.Details, step.Owner, step.ActiveForm} {
		if got != "[host-path]/private" {
			t.Error(got)
		}
	}
}

func checkCreateAfterMove(t *testing.T, family TaskStore) {
	t.Helper()
	fresh := draftTask(t, family)
	got, err := family.read()
	if err != nil || len(got.Steps) != 1 || got.Steps[0].StepID != fresh.ID || got.Properties["task-destination"] != nil {
		t.Fatal("new task inherited interrupted move", err)
	}
}

func TestTaskFirstWrite(t *testing.T) {
	p := taskProject(t)
	a, err := p.Features.Create("A")
	requireTaskOK(t, err)
	locked, release := make(chan struct{}), make(chan struct{})
	family := p.Tasks("s", "").RecheckFamily(func() (string, error) { close(locked); <-release; return "", nil })
	created, moved := make(chan error, 1), make(chan error, 1)
	go func() { subject := "draft"; _, err := family.Create(TaskInput{Subject: &subject}); created <- err }()
	select {
	case <-locked:
	case err := <-created:
		t.Fatal(err)
	}
	go func() { moved <- p.Tasks("s", a.ID).MoveUnfinished() }()
	select {
	case err := <-moved:
		close(release)
		<-created
		t.Fatal("start skipped first write", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	requireTaskOK(t, <-created)
	requireTaskOK(t, <-moved)
	n, err := p.Features.Get(a.ID)
	if err != nil || len(n.Steps) != 1 {
		t.Fatal(n, err)
	}
}
