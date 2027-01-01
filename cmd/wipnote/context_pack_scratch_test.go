package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/models"
)

func packFor(t *testing.T, id string) string {
	t.Helper()
	return captureStdout(t, func() {
		if err := runContextPack(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	})
}

func TestContextPackSavedDrafts(t *testing.T) {
	e := newScratchEnv(t)
	item := e.item(1, models.StatusInProgress, time.Now())
	for i := range 12 {
		e.write("sess-a", fmt.Sprintf("draft %02d.md", i), "SECRET BODY\n", time.Duration(i+1)*time.Hour)
	}
	e.write("sess-a", "probe.py", "print()\n", 0)
	e.capture("sess-a", item)
	e.write("sess-b", "other.md", "other\n", 0)
	e.capture("sess-b", "")

	out := packFor(t, item)

	_, section, ok := strings.Cut(out, "## Saved drafts")
	if !ok {
		t.Fatalf("no Saved drafts section:\n%s", out)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	wantAll(t, section, "wipnote scratch show sess-a 'draft 00.md'", "draft 09.md",
		time.Now().Add(-time.Hour).UTC().Format("2006-01-02"), "2 more", "wipnote scratch list --work-item "+item)
	wantNone(t, section, "draft 10.md", "draft 11.md", "probe.py", "other.md")
	wantNone(t, out, "SECRET BODY")
}

func TestContextPackNoDraftsNoSection(t *testing.T) {
	e := newScratchEnv(t)
	wantNone(t, packFor(t, e.item(1, models.StatusInProgress, time.Now())), "Saved drafts")
}
