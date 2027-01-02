package cloud

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// fakeHerdr runs each pane's line in a real shell and shows its output as the
// pane's screen. A call it does not define, such as a key press, is a nil
// Client method and panics.
type fakeHerdr struct {
	herdr.Client
	mu     sync.Mutex
	panes  map[herdr.PaneID]*fakePane
	closed []herdr.PaneID
	// onRun runs before a line is typed, afterRun after it.
	onRun, afterRun func() error
	// onRead runs after a screen was read and before the reader gets it.
	// onSettled runs after a look at the pane's processes.
	onRead, onSettled func(id herdr.PaneID)
	width             int   // breaks the screen's lines when set
	closeErr          error // what Close answers
}

type fakePane struct {
	screen lockedBuffer
	reused bool // the id now names another terminal
	stop   func()
	// Both make the shell busy: the typed line, and what the person started.
	running, person atomic.Bool
}

// wrap breaks lines as a pane of that width does.
func wrap(text string, width int) string {
	var b strings.Builder
	for _, line := range strings.SplitAfter(text, "\n") {
		runes := []rune(line)
		for len(strings.TrimSuffix(string(runes), "\n")) > width {
			b.WriteString(string(runes[:width]) + "\n")
			runes = runes[width:]
		}
		b.WriteString(string(runes))
	}
	return b.String()
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (f *fakeHerdr) Split(context.Context, herdr.PaneID, herdr.Direction, string) (herdr.PaneID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := herdr.PaneID(fmt.Sprintf("w1:p%d", len(f.panes)+2))
	f.panes[id] = &fakePane{}
	return id, nil
}

func (f *fakeHerdr) pane(id herdr.PaneID) (*fakePane, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.closed {
		if c == id {
			return nil, &herdr.Error{Exit: 1, Code: "pane_not_found"}
		}
	}
	return f.panes[id], nil
}

func (f *fakeHerdr) Get(_ context.Context, id herdr.PaneID) (herdr.Pane, error) {
	p, err := f.pane(id)
	if err != nil {
		return herdr.Pane{}, err
	}
	if p.reused {
		return herdr.Pane{ID: id, TerminalID: "someone-else"}, nil
	}
	return herdr.Pane{ID: id, TerminalID: "t-" + string(id)}, nil
}

func (f *fakeHerdr) Processes(_ context.Context, id herdr.PaneID) (herdr.ProcessInfo, error) {
	if f.onSettled != nil {
		f.onSettled(id)
	}
	p, err := f.pane(id)
	if err != nil {
		return herdr.ProcessInfo{}, err
	}
	info := herdr.ProcessInfo{Known: true, ShellPID: 9, Foreground: []herdr.Proc{{PID: 9, Name: "zsh"}}}
	if p.running.Load() || p.person.Load() {
		info.Foreground = append(info.Foreground, herdr.Proc{PID: 10, Name: "sh"})
	}
	return info, nil
}

func (f *fakeHerdr) Rename(context.Context, herdr.PaneID, string) error { return nil }

func (f *fakeHerdr) Run(_ context.Context, id herdr.PaneID, line string) error {
	if f.onRun != nil {
		if err := f.onRun(); err != nil {
			return err
		}
	}
	p, err := f.pane(id)
	if err != nil {
		return err
	}
	fmt.Fprintf(&p.screen, "user@host %% %s\n", line)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	p.stop = func() {
		cancel()
		<-done
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", line)
	// End the whole pane, including children that could still write to the run.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.Dir = os.TempDir() // a shell profile may leave the folder the pane was given
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &p.screen, &p.screen, time.Second
	p.running.Store(true)
	go func() {
		defer close(done)
		defer p.running.Store(false)
		_ = cmd.Run()
		fmt.Fprint(&p.screen, "user@host % ")
	}()
	if f.afterRun != nil {
		return f.afterRun()
	}
	return nil
}

func (f *fakeHerdr) PaneRead(_ context.Context, id herdr.PaneID, lines int) (string, error) {
	p, err := f.pane(id)
	if err != nil {
		return "", err
	}
	screen := p.screen.String()
	if f.width > 0 {
		screen = wrap(screen, f.width)
	}
	all := strings.SplitAfter(screen, "\n")
	screen = strings.Join(all[max(0, len(all)-lines):], "")
	if f.onRead != nil {
		f.onRead(id)
	}
	return screen, nil
}

func (f *fakeHerdr) Close(_ context.Context, id herdr.PaneID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closeErr != nil {
		return f.closeErr
	}
	f.closed = append(f.closed, id)
	if p := f.panes[id]; p != nil && p.stop != nil {
		p.stop()
	}
	return nil
}

func (f *fakeHerdr) openPanes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.panes) - len(f.closed)
}

type env struct {
	testRepo
	claude *Claude
	herdr  *fakeHerdr
	bin    string
}

// newEnv is a project, a fake claude whose start runs body, and a fake herdr.
func newEnv(t *testing.T, body string) env {
	t.Helper()
	r := newTestRepo(t)
	e := env{testRepo: r, bin: filepath.Join(shared.claude, r.name), herdr: &fakeHerdr{panes: map[herdr.PaneID]*fakePane{}}}
	if err := os.Mkdir(e.bin, 0o700); err != nil {
		t.Fatal(err)
	}
	e.file("start", body)
	e.file("reply", `printf 'Sent to cloud session.\nSession ID: %s\nView: https://claude.ai/code/%s\n' "$4" "$4"`)
	store, err := runstore.New(e.project)
	if err != nil {
		t.Fatal(err)
	}
	e.claude = &Claude{Store: store, Herdr: e.herdr, StartTimeout: 20 * time.Second, Poll: 10 * time.Millisecond}
	t.Cleanup(func() {
		for _, p := range e.herdr.panes {
			if p.stop != nil {
				p.stop()
			}
		}
		_ = os.RemoveAll(e.bin)
	})
	return e
}

func (e env) file(name, text string) {
	e.t.Helper()
	writeTestFile(e.t, filepath.Join(e.bin, name), text)
}

func (e env) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(e.bin, name))
	return strings.TrimSpace(string(data))
}

const testRun = "dlg-0123456789ab"

func (e env) request() StartRequest {
	return StartRequest{RunID: testRun, ProjectDir: e.project, Branch: "main", Brief: "Fix the flaky test.", Environment: "env-test", Pass: cloudgate.Grant()}
}

func (e env) start() (Session, error) { return e.claude.Start(context.Background(), e.request()) }

func (e env) mustStart(want State) Session {
	e.t.Helper()
	s, err := e.start()
	if err != nil || s.State != want {
		e.t.Fatalf("Start = %+v, %v; want state %s", s, err, want)
	}
	return s
}

// noRun fails when a refused start left a run or a pane.
func (e env) noRun() {
	e.t.Helper()
	if _, err := e.claude.Store.Run(testRun); err == nil || len(e.herdr.panes) != 0 {
		e.t.Fatalf("a refused start left a run (%v) or %d panes", err, len(e.herdr.panes))
	}
}
