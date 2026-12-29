package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/workitem"
)

func TestNoteWritersRejectUnavailableLockBeforeRead(t *testing.T) {
	p, id := noteFixture(t)
	path := filepath.Join(p.Features.Dir(), id+".html")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".lock"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{p.Features.Dir(), p.Plans.Dir()} {
		if err := os.MkdirAll(filepath.Join(dir, id+".html.lock"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), ".html.lock") {
			t.Errorf("%s: want lock error before read, got %v", name, err)
		}
	}
	check("claim", p.Features.AtomicClaim(id, "session"))
	check("spec", insertSpecIntoFeature(path, &specTemplate{}, true))
	check("compliance", writeComplianceSection(path, nil, ""))
	_, err := p.Plans.AddEdge(id, models.Edge{})
	check("add", err)
	_, _, err = p.Plans.RemoveEdge(id, "", "")
	check("remove", err)
	_, err = p.Plans.Start(id)
	check("start", err)
	_, err = p.Plans.Complete(id)
	check("complete", err)
	_, err = workitem.WriteNodeHTML(p.Features.Dir(), &models.Node{ID: id})
	check("write", err)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected write")
	}
}
