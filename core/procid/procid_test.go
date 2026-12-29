package procid

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseStat(t *testing.T) {
	const tail = " S 4200 1 1 0 -1 4194304 1 0 0 0 0 0 0 0 20 0 1 0 987654 0 0"
	for name, want := range map[string]string{"claude": "claude", "tmux: server": "tmux: server", "a) b (c": "a) b (c"} {
		p, ok := parseStat("77 (" + name + ")" + tail)
		if !ok || p.name != want || p.parent != 4200 || p.start != "987654" {
			t.Errorf("%q: %+v %v", name, p, ok)
		}
	}
	for _, bad := range []string{"", "77 claude S 1", "77 (claude) S 1", "77 (claude) S x" + tail[7:]} {
		if p, ok := parseStat(bad); ok {
			t.Errorf("%q parsed as %+v", bad, p)
		}
	}
}

// The nearest ancestor that is no shell is the harness, through any number of
// shells, and it is alive until it exits.
func TestHarness_SkipsShells(t *testing.T) {
	if os.Getenv("PROCID_TEST_CHILD") == "1" {
		id, _ := Harness()
		os.Stdout.WriteString("id=" + id + "\n")
		return
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no process table reader")
	}
	self := os.Args[0] + " -test.run=^TestHarness_SkipsShells$"
	for _, script := range []string{self, "sh -c '" + self + "; true'; true"} {
		cmd := exec.Command("sh", "-c", script+"; true")
		cmd.Env = append(os.Environ(), "PROCID_TEST_CHILD=1")
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		_, rest, _ := strings.Cut(string(out), "id=")
		id, _, _ := strings.Cut(rest, "\n")
		if !strings.HasPrefix(id, strconv.Itoa(os.Getpid())+"@") || !Alive(id) {
			t.Errorf("%s: harness %q, want this process %d, alive", script, id, os.Getpid())
		}
	}
}

func TestAlive_GoneReusedOrBad(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "x", "1@0", strconv.Itoa(cmd.Process.Pid) + "@1", strconv.Itoa(os.Getpid()) + "@1"} {
		if Alive(id) {
			t.Errorf("%q counts as alive", id)
		}
	}
}

// A process that exited but was not reaped yet is gone. Taken for alive, a
// dead worker would keep its place, and its replacement would count as nested.
func TestAlive_UnreapedChildIsGone(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no process table reader")
	}
	cmd := exec.Command("cat") // runs until its input closes
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }() // reaps it only after the checks
	p, ok := lookup(cmd.Process.Pid)
	id := format(cmd.Process.Pid, p)
	if !ok || !Alive(id) {
		t.Fatalf("%s must be alive while it runs", id)
	}
	in.Close()
	for deadline := time.Now().Add(5 * time.Second); Alive(id); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s exited and is not reaped, but counts as alive", id)
		}
	}
}

func TestParseStat_ExitedIsGone(t *testing.T) {
	const tail = " 4200 1 1 0 -1 4194304 1 0 0 0 0 0 0 0 20 0 1 0 987654 0 0"
	for state, want := range map[string]bool{"S": true, "R": true, "D": true, "T": true, "Z": false, "X": false, "x": false} {
		if _, ok := parseStat("77 (claude) " + state + tail); ok != want {
			t.Errorf("state %s: found %v, want %v", state, ok, want)
		}
	}
}
