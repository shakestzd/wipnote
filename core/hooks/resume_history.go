package hooks

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/spawnqueue"
)

type resumeWorker struct{ Name, Item, State string }

type resumeReader struct {
	dir, session string
	state        *resumeState
}

func (r resumeReader) failed(source string, err error) {
	r.state.Incomplete = true
	debugLog(filepath.Dir(r.dir), "[resume] session %s reading %s: %v", r.session, source, err)
}

func (r resumeReader) workers() {
	runs, err := delegationledger.NewStore(r.dir).ReadAll()
	if err != nil {
		r.failed("delegations", err)
	}
	for _, run := range runs {
		if !run.IsOpen() || !slices.Contains(run.Callers(), r.session) {
			continue
		}
		name := run.Name
		if name == "" {
			name = run.Label
		}
		if name == "" {
			name = run.ID
		}
		r.state.Workers = append(r.state.Workers, resumeWorker{name, run.WorkItem, "running"})
	}
	entries, err := spawnqueue.List(filepath.Join(r.dir, "delegate", spawnqueue.FileName))
	if err != nil {
		r.failed(spawnqueue.FileName, err)
	}
	for _, entry := range entries {
		if entry.Unknown {
			r.failed(spawnqueue.FileName, fmt.Errorf("unknown entry %q", entry.ID))
			continue
		}
		if entry.State == spawnqueue.StateWaiting && entry.Spec.CallerSession == r.session {
			r.state.Workers = append(r.state.Workers, resumeWorker{entry.Spec.Label(), entry.Spec.WorkItem, string(entry.State)})
		}
	}
}

func (r resumeReader) history() {
	touched := map[string]time.Time{}
	rows, err := claimledger.NewStore(r.dir).ReadAll()
	if err != nil {
		r.failed("claim episodes", err)
	}
	for _, e := range rows {
		if e.SessionID == r.session && e.StartedAt.After(touched[e.WorkItemID]) {
			touched[e.WorkItemID] = e.StartedAt
		}
	}
	delete(touched, r.state.ID)
	for _, kind := range workItemKinds {
		dir := filepath.Join(r.dir, kind.dir)
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			r.failed(dir, err)
		}
		for _, entry := range entries {
			id, ok := strings.CutSuffix(entry.Name(), ".html")
			if !ok || id == r.state.ID {
				continue
			}
			r.historyItem(filepath.Join(dir, entry.Name()), touched[id])
			delete(touched, id)
		}
	}
	for id := range touched {
		r.failed(id, os.ErrNotExist)
	}
	history := r.state.History
	owners := claimledger.OpenOwners(rows)
	for i, it := range history {
		if owner := owners[it.ID]; owner != r.session {
			history[i].Owner = owner
		}
	}
	sort.Slice(history, func(i, j int) bool {
		if history[i].Done != history[j].Done {
			return !history[i].Done
		}
		if history[i].Touched.Equal(history[j].Touched) {
			return history[i].ID < history[j].ID
		}
		return history[i].Touched.After(history[j].Touched)
	})
}

// Notes live only on their items. Without a claim, look for a session
// reference before decoding the HTML and its progress notes.
func (r resumeReader) historyItem(path string, at time.Time) {
	data, err := os.ReadFile(path)
	if err != nil {
		r.failed(path, err)
		return
	}
	if at.IsZero() && !bytes.Contains(data, []byte(r.session)) {
		return
	}
	node, err := htmlparse.ParseString(string(data))
	if err != nil {
		r.failed(path, err)
		return
	}
	notes, err := node.ProgressNotes()
	if err != nil {
		r.failed(path, err)
	}
	found := !at.IsZero()
	for _, note := range notes {
		if note.SessionID == r.session && (!found || note.Time.After(at)) {
			at, found = note.Time, true
		}
	}
	if !found {
		return
	}
	it := resumeItem{ID: node.ID, Title: node.Title, Done: node.Status == models.StatusDone, Touched: at, Notes: notes}
	if !it.Done {
		it.Steps = openResumeSteps(node)
	}
	r.state.History = append(r.state.History, it)
}

func openResumeSteps(node *models.Node) []resumeStep {
	var open []resumeStep
	for _, step := range node.Steps {
		if !step.Completed {
			open = append(open, resumeStep{Text: oneLine(step.Description)})
		}
	}
	return open
}
