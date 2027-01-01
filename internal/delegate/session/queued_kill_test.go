package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// The kill tests run the real drain and the real Spawn in child processes of
// this test binary, against a herdr whose panes live in a file, and kill a
// child with SIGKILL at one point of the start. No harness runs: a worker
// counts as started when AdmitBoot, the check delegate boot runs, lets its
// typed start line through.

const (
	childEnv     = "WIPNOTE_QUEUE_TEST_CHILD" // enqueue | drain
	childDirEnv  = "WIPNOTE_QUEUE_TEST_DIR"
	childKillEnv = "WIPNOTE_QUEUE_TEST_KILL" // saved | row | pane | typed
)

// diskHerdr is fakeHerdr with its panes in a file, read before and written
// after every call, so several processes share one herdr. killAt names the
// call at which the process kills itself.
type diskHerdr struct {
	*fakeHerdr
	path, killAt string
}

type diskPane struct {
	Tab, Terminal string
	Gone          bool
	ShellPID      int
	Typed         []string
}

type diskState struct {
	N     int
	Tabs  []string
	Panes map[string]diskPane
}

func (h *diskHerdr) load() {
	var s diskState
	if data, err := os.ReadFile(h.path); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	f := newFakeHerdr()
	if s.N > 0 {
		f.n = s.N
	}
	for _, t := range s.Tabs {
		f.tabs[herdr.TabID(t)] = true
	}
	for id, p := range s.Panes {
		fp := &fpane{tab: herdr.TabID(p.Tab), terminal: p.Terminal, gone: p.Gone, shellPID: p.ShellPID, known: true, typed: p.Typed}
		if len(p.Typed) > 0 { // the start line runs the harness, as in fakeHerdr.Run
			fp.fg = []herdr.Proc{{PID: p.ShellPID, Name: "zsh"}, {PID: p.ShellPID + 1000, Name: "claude"}}
		}
		f.panes[herdr.PaneID(id)] = fp
	}
	h.fakeHerdr = f
}

func (h *diskHerdr) save() {
	s := diskState{N: h.n, Panes: map[string]diskPane{}}
	for t := range h.tabs {
		s.Tabs = append(s.Tabs, string(t))
	}
	for id, p := range h.panes {
		s.Panes[string(id)] = diskPane{Tab: string(p.tab), Terminal: p.terminal, Gone: p.gone, ShellPID: p.shellPID, Typed: p.typed}
	}
	data, _ := json.Marshal(s)
	_ = os.WriteFile(h.path, data, 0o600)
}

func (h *diskHerdr) kill(at string) {
	if h.killAt == at {
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		time.Sleep(time.Minute)
	}
}

func (h *diskHerdr) TabCreate(ctx context.Context, ws, label, cwd string) (herdr.TabID, herdr.PaneID, error) {
	h.kill("row") // the ledger row is open and no pane exists yet
	h.load()
	defer h.save()
	return h.fakeHerdr.TabCreate(ctx, ws, label, cwd)
}

func (h *diskHerdr) Split(ctx context.Context, target herdr.PaneID, dir herdr.Direction, cwd string) (herdr.PaneID, error) {
	h.kill("row")
	h.load()
	defer h.save()
	return h.fakeHerdr.Split(ctx, target, dir, cwd)
}

func (h *diskHerdr) Processes(ctx context.Context, pane herdr.PaneID) (herdr.ProcessInfo, error) {
	h.kill("pane") // boot's first look at the new pane: it is placed and recorded
	h.load()
	return h.fakeHerdr.Processes(ctx, pane)
}

func (h *diskHerdr) Run(ctx context.Context, pane herdr.PaneID, line string) error {
	h.load()
	err := h.fakeHerdr.Run(ctx, pane, line)
	h.save()
	h.kill("typed") // the line is typed and the outcome is not saved
	return err
}

func (h *diskHerdr) Get(ctx context.Context, pane herdr.PaneID) (herdr.Pane, error) {
	h.load()
	return h.fakeHerdr.Get(ctx, pane)
}

func (h *diskHerdr) Close(ctx context.Context, pane herdr.PaneID) error {
	h.load()
	defer h.save()
	return h.fakeHerdr.Close(ctx, pane)
}

func (h *diskHerdr) TabClose(ctx context.Context, tab herdr.TabID) error {
	h.load()
	defer h.save()
	return h.fakeHerdr.TabClose(ctx, tab)
}

// queueWorld is one project folder with its queue, stores and file herdr.
type queueWorld struct {
	dir   string
	deps  Deps
	herdr *diskHerdr
	queue *spawnqueue.Queue
}

func openQueueWorld(dir, killAt string) (*queueWorld, error) {
	store, err := runstore.New(dir)
	if err != nil {
		return nil, err
	}
	h := &diskHerdr{path: filepath.Join(dir, "herdr.json"), killAt: killAt}
	h.load()
	w := &queueWorld{dir: dir, herdr: h, queue: spawnqueue.New(store.Root())}
	w.deps = Deps{Herdr: h, Store: store, Ledger: delegationledger.NewStore(filepath.Join(dir, ".wipnote"))}
	return w, nil
}

func (w *queueWorld) starter() QueueStarter {
	return QueueStarter{D: w.deps, Options: func(r spawnqueue.Request) (SpawnOptions, error) {
		return SpawnOptions{
			Name: r.Spec.Name, Harness: HarnessClaude, WorkItem: r.Spec.WorkItem, CallerSession: r.Spec.CallerSession,
			Brief: r.Spec.Brief, Cwd: w.dir, Profile: ProfileFull, ShellWait: time.Second, Poll: 5 * time.Millisecond,
			BootLine: func(run string) string { return BootLine("/bin/wipnote", w.dir, run, r.Spec.CallerSession) },
		}, nil
	}}
}

// TestQueueChild is the child process. It does nothing in a normal run.
func TestQueueChild(t *testing.T) {
	mode := os.Getenv(childEnv)
	if mode == "" {
		t.Skip("runs only as a child of the kill tests")
	}
	w, err := openQueueWorld(os.Getenv(childDirEnv), os.Getenv(childKillEnv))
	if err != nil {
		t.Fatal(err)
	}
	if mode == "enqueue" {
		if _, err := w.queue.Add(spawnqueue.Spec{Name: "w1", WorkItem: itemFor("w1"), Brief: "Do the thing.", CallerSession: "sess-caller"}); err != nil {
			t.Fatal(err)
		}
		w.herdr.kill("saved")
		return
	}
	if _, err := w.queue.Drain(context.Background(), w.starter()); err != nil {
		t.Fatal(err)
	}
}

// child starts a child in mode and returns its command, not yet waited for.
func child(t *testing.T, dir, mode, killAt string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestQueueChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), childEnv+"="+mode, childDirEnv+"="+dir, childKillEnv+"="+killAt, "HOME="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd
}

// runChild runs a child to its end. A child with a kill point must die of it.
func runChild(t *testing.T, dir, mode, killAt string) {
	t.Helper()
	err := child(t, dir, mode, killAt).Wait()
	var exit *exec.ExitError
	killed := errors.As(err, &exit) && exit.Sys().(syscall.WaitStatus).Signaled()
	if killed != (killAt != "") || (err != nil && !killed) {
		t.Fatalf("child %s kill=%q: err %v, killed %v", mode, killAt, err, killed)
	}
}

func newQueueWorld(t *testing.T) *queueWorld {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	w, err := openQueueWorld(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// bootTyped runs every typed start line not run before, as the panes' shells
// would, and returns how many workers booted. Each typed line is run, also
// one typed twice and one in a closed pane: those are the cases to refuse.
func (w *queueWorld) bootTyped(t *testing.T, ran map[string]bool) int {
	t.Helper()
	w.herdr.load()
	booted := 0
	for id, p := range w.herdr.panes {
		for i, line := range p.typed {
			key := fmt.Sprintf("%s#%d", id, i)
			if ran[key] {
				continue
			}
			ran[key] = true
			run := line[strings.LastIndex(line, "'dlg-")+1 : len(line)-1]
			if _, err := AdmitBoot(w.deps, run); err == nil {
				booted++
			}
		}
	}
	return booted
}

func (w *queueWorld) entries(t *testing.T) []spawnqueue.Entry {
	t.Helper()
	es, err := w.queue.List()
	if err != nil {
		t.Fatal(err)
	}
	return es
}

// A start that is killed at any point ends with exactly one booted worker,
// whether the typed line runs before the next drain or after it.
func TestQueuedStart_KilledAtEachPointBootsExactlyOneWorker(t *testing.T) {
	for _, tc := range []struct{ kill, lateBoot string }{
		{"saved", ""}, {"row", ""}, {"pane", ""}, {"typed", "before the next drain"}, {"typed", "after the next drain"},
	} {
		t.Run(tc.kill+" "+tc.lateBoot, func(t *testing.T) {
			w, ran, booted := newQueueWorld(t), map[string]bool{}, 0
			if tc.kill == "saved" {
				runChild(t, w.dir, "enqueue", "saved")
			} else {
				runChild(t, w.dir, "enqueue", "")
				runChild(t, w.dir, "drain", tc.kill)
			}
			if len(w.entries(t)) != 1 {
				t.Fatalf("the request did not survive the kill: %+v", w.entries(t))
			}
			if tc.lateBoot == "before the next drain" {
				booted += w.bootTyped(t, ran)
			}
			runChild(t, w.dir, "drain", "")
			booted += w.bootTyped(t, ran)
			runChild(t, w.dir, "drain", "")
			booted += w.bootTyped(t, ran)
			if booted != 1 || len(w.entries(t)) != 0 {
				t.Fatalf("%d workers booted, queue %+v", booted, w.entries(t))
			}
			if open, _ := w.deps.Ledger.ReadOpen(); len(open.Interactive()) != 1 {
				t.Fatalf("open rows %+v", open.Interactive())
			}
		})
	}
}

func TestQueuedStart_TwoProcessesDrainingAtOnceTypeOneLine(t *testing.T) {
	w := newQueueWorld(t)
	runChild(t, w.dir, "enqueue", "")
	a, b := child(t, w.dir, "drain", ""), child(t, w.dir, "drain", "")
	if errA, errB := a.Wait(), b.Wait(); errA != nil || errB != nil {
		t.Fatalf("children: %v, %v", errA, errB)
	}
	ran := map[string]bool{}
	if booted := w.bootTyped(t, ran); booted != 1 || len(ran) != 1 {
		t.Fatalf("%d workers booted from %d typed lines", booted, len(ran))
	}
}

// A start line that is typed twice, or run twice, boots one worker.
func TestQueuedStart_TheSameLineTypedTwiceBootsOneWorker(t *testing.T) {
	w := newQueueWorld(t)
	runChild(t, w.dir, "enqueue", "")
	runChild(t, w.dir, "drain", "")
	w.herdr.load()
	for _, p := range w.herdr.panes {
		p.typed = append(p.typed, p.typed...)
	}
	w.herdr.save()
	ran := map[string]bool{}
	if booted := w.bootTyped(t, ran); booted != 1 || len(ran) != 2 {
		t.Fatalf("%d workers booted from %d typed lines", booted, len(ran))
	}
}
