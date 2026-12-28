package herdr

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var freshSpec = TabSpec{Name: "fresh-start", Key: "s1-7", Cwd: "/repo dir", Argv: []string{"/bin/wipnote", "claude", "--handoff-from", "s1"}}

func coreEnv() Env { return Env{InHerdr: true, Core: true, CallerPane: "t1"} }

func TestOpenTab_AppMakesAndShowsTheTab(t *testing.T) {
	_, log := installHC(t, runReply)
	app := installApp(t, log, `echo '{"pane":"p9","terminal":"t9"}'`)
	got, err := OpenTab(bg, coreEnv(), freshSpec)
	if err != nil || got != "t9" {
		t.Fatalf("OpenTab = %q, %v, want t9", got, err)
	}
	made := calls(t, app)
	if len(made) != 1 || !strings.HasPrefix(made[0], "do tab.new ") {
		t.Fatalf("app calls = %q, want one tab.new", made)
	}
	var args struct {
		Name, Space, Folder string
		Argv                []string
		Focus               bool
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(made[0], "do tab.new ")), &args); err != nil {
		t.Fatal(err)
	}
	if args.Name != "fresh-start" || args.Space != "s3" || args.Folder != "/repo dir" || !args.Focus ||
		strings.Join(args.Argv, "|") != "/bin/wipnote|claude|--handoff-from|s1" {
		t.Errorf("tab.new args = %+v", args)
	}
	for _, l := range calls(t, log) {
		if strings.HasPrefix(l, "run") {
			t.Errorf("hc opened a second terminal: %q", l)
		}
	}
}

// An app that failed or timed out may still have made the tab, so hc is never
// tried after it: one press must not open two tabs.
func TestOpenTab_AppFailureOpensNothingElse(t *testing.T) {
	old := tabNewCall
	tabNewCall = 300 * time.Millisecond
	t.Cleanup(func() { tabNewCall = old })
	for name, tc := range map[string]struct {
		script    string
		uncertain bool
	}{
		"refused":       {`echo '{"error":"no window is open"}'; exit 1`, false},
		"error 0":       {`echo '{"error":"no window is open"}'`, false},
		"no reply":      {`exec /bin/sleep 5`, true},
		"silent exit 1": {`exit 1`, true},
		"unreadable":    {`echo 'made it'`, true},
		"no terminal":   {`echo '{"pane":"p9"}'`, true},
	} {
		t.Run(name, func(t *testing.T) {
			_, log := installHC(t, runReply)
			installApp(t, log, tc.script)
			got, err := OpenTab(bg, coreEnv(), freshSpec)
			if err == nil || got != "" {
				t.Fatalf("OpenTab = %q, %v, want an error", got, err)
			}
			if errors.Is(err, ErrTabUncertain) != tc.uncertain {
				t.Errorf("err = %v, want uncertain %v", err, tc.uncertain)
			}
			if !tc.uncertain && !strings.Contains(err.Error(), "no window is open") {
				t.Errorf("err = %v, want the app's reason", err)
			}
			for _, l := range calls(t, log) {
				if strings.HasPrefix(l, "run") {
					t.Errorf("hc tried after the app: %q", l)
				}
			}
		})
	}
}

func TestOpenTab_WithoutTheAppUsesHC(t *testing.T) {
	_, log := installHC(t, `case "$1" in
get) echo '{"address":"t1","state":"live","labels":{"herdr.space":"s3"}}';;
run) echo '{"address":"t8","state":"live"}';;
*) echo '{}';;
esac`)
	got, err := OpenTab(bg, coreEnv(), freshSpec)
	if err != nil || got != "t8" {
		t.Fatalf("OpenTab = %q, %v, want t8", got, err)
	}
	all := strings.Join(calls(t, log), "\n")
	for _, want := range []string{"--outlive-parent", "--cwd /repo dir", "--label herdr.space=s3",
		"--label herdr.tab=wipnote-fresh-start-s1-7", "send t8 '/bin/wipnote' 'claude' '--handoff-from' 's1'"} {
		if !strings.Contains(all, want) {
			t.Errorf("hc calls miss %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "wipnote-workers") {
		t.Errorf("used the workers tab:\n%s", all)
	}
}

// Without the app: what is known about the tab after each hc failure.
func TestOpenTab_HCFailures(t *testing.T) {
	const get = `get) echo '{"address":"t1","state":"live","labels":{"herdr.space":"s3"}}';;`
	const run = `run) echo '{"address":"t8","state":"live"}';;`
	const noSend = `send) echo '{"error":{"kind":"blocked","message":"no"}}' >&2; exit 9;;`
	for name, tc := range map[string]struct {
		cases     string
		uncertain bool
		killed    bool
	}{
		"start refused":         {get + `run) echo '{"error":{"kind":"spawn_failed","message":"no"}}' >&2; exit 1;;`, false, false},
		"start unclear":         {get + `run) exit 1;;`, true, false},
		"start unreadable":      {get + `run) echo hello;;`, true, false},
		"maybe typed, closed":   {get + run + `send) exit 1;;`, true, true},
		"not typed, closed":     {get + run + noSend, false, true},
		"not typed, gone":       {get + run + noSend + `kill) echo '{"error":{"kind":"not_found","message":"no"}}' >&2; exit 3;;`, false, true},
		"not typed, not closed": {get + run + noSend + `kill) exit 1;;`, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			_, log := installHC(t, "case \"$1\" in\n"+tc.cases+"\n*) echo '{}';;\nesac")
			got, err := OpenTab(bg, coreEnv(), freshSpec)
			if err == nil || got != "" {
				t.Fatalf("OpenTab = %q, %v, want an error", got, err)
			}
			if errors.Is(err, ErrTabUncertain) != tc.uncertain {
				t.Errorf("err = %v, want uncertain %v", err, tc.uncertain)
			}
			if killed := strings.Contains(strings.Join(calls(t, log), "\n"), "kill t8"); killed != tc.killed {
				t.Errorf("killed = %v, want %v", killed, tc.killed)
			}
		})
	}
}

func TestOpenTab_NowhereToOpen(t *testing.T) {
	_, log := installHC(t, `echo '{"address":"t1","state":"live","labels":{}}'`)
	if got, err := OpenTab(bg, Env{}, freshSpec); !errors.Is(err, ErrNotInHerdr) || errors.Is(err, ErrTabUncertain) || got != "" {
		t.Errorf("outside herdr: %q, %v", got, err)
	}
	// Bare hc: a terminal with no space would run where nobody sees it.
	if got, err := OpenTab(bg, coreEnv(), freshSpec); err == nil || errors.Is(err, ErrTabUncertain) || got != "" {
		t.Errorf("no space: %q, %v", got, err)
	}
	for _, l := range calls(t, log) {
		if strings.HasPrefix(l, "run") {
			t.Errorf("a terminal was started: %q", l)
		}
	}
}

func TestOpenTab_TUIPane(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$*\" >> " + log + `
case "$1 $2" in
"pane get") echo '{"id":"1","result":{"pane":{"pane_id":"w1:p2","workspace_id":"w1"}}}';;
"tab create") echo '{"id":"1","result":{"tab":{"tab_id":"w1:t4"},"root_pane":{"pane_id":"w1:p7"}}}';;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "herdr"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	got, err := OpenTab(bg, Env{InHerdr: true, CallerPane: "w1:p2"}, freshSpec)
	if err != nil || got != "w1:p7" {
		t.Fatalf("OpenTab = %q, %v, want w1:p7", got, err)
	}
	all := strings.Join(calls(t, log), "\n")
	for _, want := range []string{"tab create --workspace w1 --label fresh-start --cwd /repo dir",
		"pane run w1:p7 '/bin/wipnote' 'claude' '--handoff-from' 's1'", "tab focus w1:t4"} {
		if !strings.Contains(all, want) {
			t.Errorf("herdr calls miss %q:\n%s", want, all)
		}
	}
}

// A tab is named after a work item, so its name can hold anything a title can.
const quotedName = `Fix the "login" page's $HOME; a=b, c`

var quotedSpec = TabSpec{Name: quotedName, Key: "s1-7", Cwd: "/repo", Argv: []string{"/bin/wipnote", "claude", "--name", quotedName}}

func TestOpenTab_QuotedNameThroughTheApp(t *testing.T) {
	_, log := installHC(t, runReply)
	app := installApp(t, log, `echo '{"pane":"p9","terminal":"t9"}'`)
	if _, err := OpenTab(bg, coreEnv(), quotedSpec); err != nil {
		t.Fatal(err)
	}
	var args struct {
		Name string
		Argv []string
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(calls(t, app)[0], "do tab.new ")), &args); err != nil {
		t.Fatal(err)
	}
	if args.Name != quotedName || args.Argv[3] != quotedName {
		t.Errorf("tab.new args = %+v", args)
	}
}

func TestOpenTab_QuotedNameThroughTheShell(t *testing.T) {
	_, log := installHC(t, `case "$1" in
get) echo '{"address":"t1","state":"live","labels":{"herdr.space":"s3"}}';;
run) echo '{"address":"t8","state":"live"}';;
*) echo '{}';;
esac`)
	if _, err := OpenTab(bg, coreEnv(), quotedSpec); err != nil {
		t.Fatal(err)
	}
	line := ""
	for _, l := range calls(t, log) {
		if rest, ok := strings.CutPrefix(l, "send t8 "); ok {
			line = strings.TrimSuffix(rest, " --json") // hc's own flag
		}
		// The label's value is an id: a title in it could end the value early.
		if strings.HasPrefix(l, "run") && !strings.Contains(l, "--label herdr.tab=wipnote-fix-the-login-page-s-home-a-b-c-s1-7") {
			t.Errorf("tab id in %q", l)
		}
	}
	out, err := exec.Command("/bin/sh", "-c", `printf '%s\n' `+line).Output()
	if want := "/bin/wipnote\nclaude\n--name\n" + quotedName + "\n"; err != nil || string(out) != want {
		t.Errorf("the shell reads %q, %v, want %q", out, err, want)
	}
}
