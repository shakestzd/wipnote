package render

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPaneAttach(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "raw.log", startedVet)
	var term paneTerminal
	term.cols.Store(80)
	done := make(chan error, 1)
	go func() { done <- View(context.Background(), rf, &term, ViewOptions{Poll: 10 * time.Millisecond}) }()
	waitFor(t, "attached", func() bool { return strings.Contains(term.String(), "◐") })
	time.Sleep(75 * time.Millisecond)
	write(t, rf, "raw.log", startedVet+execution("go vet ./...", "", 0))
	finishRun(t, rf, "done", "")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(term.String(), "\n") {
		if _, after, ok := strings.Cut(line, "$ go vet ./..."); ok && strings.TrimSpace(after) != "" {
			t.Errorf("invented time %q", line)
		}
	}
}
