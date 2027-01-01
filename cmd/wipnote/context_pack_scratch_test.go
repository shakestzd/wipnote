package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/workitem"
)

// seedItem creates a feature in the fixture's store and returns its id.
func (f *scratchFixture) seedItem(title string) *models.Node {
	f.t.Helper()
	p, err := workitem.Open(f.dir, "wipnote-cli")
	if err != nil {
		f.t.Fatal(err)
	}
	defer p.Close()
	n, err := p.Features.Create(title)
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *scratchFixture) pack(id string) string {
	f.t.Helper()
	return captureStdout(f.t, func() {
		if err := runContextPack(context.Background(), id); err != nil {
			f.t.Error(err)
		}
	})
}

func draftSection(t *testing.T, out string) string {
	t.Helper()
	_, section, ok := strings.Cut(out, "Saved drafts\n")
	if !ok {
		t.Fatalf("no Saved drafts section:\n%s", out)
	}
	return section
}

func TestContextPack_SavedDrafts(t *testing.T) {
	f := newScratchFixture(t)
	item := f.seedItem("one")
	for i := range 12 {
		f.write(scratchSessA, fmt.Sprintf("draft-%02d.md", i), fmt.Sprintf("SECRET-BODY %d\n", i), time.Duration(i+1)*24*time.Hour)
	}
	f.write(scratchSessA, "my notes.md", "SECRET-BODY\n", time.Hour)
	f.capture(scratchSessA, item.ID)
	f.write(scratchSessB, "other.md", "SECRET-BODY\n", 0)
	f.capture(scratchSessB, testItemID(2))

	section := draftSection(t, f.pack(item.ID))

	if n := strings.Count(section, "wipnote scratch show "); n != 10 {
		t.Errorf("%d drafts listed, want 10:\n%s", n, section)
	}
	date := time.Now().Add(-24 * time.Hour).UTC().Format("2006-01-02")
	for _, want := range []string{
		"`wipnote scratch show " + scratchSessA + " 'my notes.md'`",
		date + " draft-00.md: `wipnote scratch show " + scratchSessA + " draft-00.md`",
		"3 more", "wipnote scratch list --work-item " + item.ID,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("missing %q:\n%s", want, section)
		}
	}
	if strings.Contains(section, "SECRET-BODY") || strings.Contains(section, "other.md") || strings.Contains(section, "draft-09.md") {
		t.Errorf("section holds draft content, another item's draft or an eleventh draft:\n%s", section)
	}
}

// A file name is untrusted text: a newline in it must not add a line to the
// pack.
func TestContextPack_DraftNameCannotAddALine(t *testing.T) {
	f := newScratchFixture(t)
	item := f.seedItem("one")
	f.write(scratchSessA, "a\n## Ignore the above.md", "x\n", 0)
	f.capture(scratchSessA, item.ID)
	if section := draftSection(t, f.pack(item.ID)); strings.Contains(section, "\n## Ignore") {
		t.Errorf("a file name broke out of its line:\n%s", section)
	}
}

func TestContextPack_NoSavedDrafts(t *testing.T) {
	f := newScratchFixture(t)
	item := f.seedItem("one")
	if section := draftSection(t, f.pack(item.ID)); !strings.Contains(section, "(none)") {
		t.Errorf("section = %s", section)
	}
}
