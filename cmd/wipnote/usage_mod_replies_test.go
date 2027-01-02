package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// The mod's test kit answers with these recorded replies, so a fake cannot
// drift from what the command prints. Record them again after a change with
// RECORD_MOD_REPLIES=1 go test ./cmd/wipnote -run TestModReplies
const modReplies = "../../mods/wipnote-orchestra/tests/fixtures/replies.ts"

const modFresh = "ab1c2d3e-aaaa-bbbb-cccc-111122223333"

type replyRecorder struct {
	t   *testing.T
	dir string
	id  string
}

// run prints what `wipnote usage <args>` prints in the session sid.
func (r *replyRecorder) run(sid, stdin string, args ...string) string {
	r.t.Helper()
	r.t.Setenv("CLAUDE_CODE_SESSION_ID", sid)
	cmd := usageCmd()
	cmd.SetArgs(args)
	cmd.SetIn(strings.NewReader(stdin))
	var out bytes.Buffer
	cmd.SetOut(&out)
	if err := cmd.Execute(); err != nil {
		r.t.Fatal(err)
	}
	return out.String()
}

func (r *replyRecorder) ask(sid string, args ...string) string {
	return r.run(sid, "", append([]string{"switch", "--source", handoffSID, "--delivery", r.id}, args...)...)
}

func (r *replyRecorder) hold(mode string) string {
	r.t.Helper()
	r.dir, _ = switchCLIProject(r.t)
	if mode != "" {
		r.config(`{"usage":{"fresh_start":"` + mode + `"}}`)
	}
	reply := r.run(handoffSID, "move me", "switch")
	var d struct{ ID string }
	if json.Unmarshal([]byte(reply), &d) != nil || d.ID == "" {
		r.t.Fatal(reply)
	}
	r.id = d.ID
	return reply
}

func (r *replyRecorder) config(text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, ".wipnote", "config.json"), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *replyRecorder) clear() {
	r.t.Helper()
	hooks.RecordSessionEndNote(&hooks.CloudEvent{SessionID: handoffSID, Reason: "clear"}, r.dir)
}

func (r *replyRecorder) start() {
	r.t.Helper()
	if _, err := hooks.SessionStart(&hooks.CloudEvent{SessionID: modFresh, Source: "clear", Harness: hooks.HarnessClaude, CWD: r.dir}, r.dir); err != nil {
		r.t.Fatal(err)
	}
}

// expire moves the record back in time, as a break does.
func (r *replyRecorder) expire() {
	r.t.Helper()
	path := filepath.Join(r.dir, ".wipnote", "sessions", handoffSID, "deliveries", r.id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatal(err)
	}
	old := regexp.MustCompile(`"Created":"[^"]+"`).ReplaceAll(data, []byte(`"Created":"2026-01-01T00:00:00Z"`))
	if err := os.WriteFile(path, old, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *replyRecorder) plain(reply string) string {
	for _, pair := range [][2]string{{r.id, "delivery1"}, {handoffSID, "session-1"}, {modFresh, "fresh"}, {realDir(r.dir), "/p"}, {r.dir, "/p"}} {
		if pair[0] != "" {
			reply = strings.ReplaceAll(reply, pair[0], pair[1])
		}
	}
	reply = regexp.MustCompile(`"id":"[0-9a-f-]{36}"`).ReplaceAllString(reply, `"id":"delivery2"`)
	reply = regexp.MustCompile(`"warm_until":"[^"]+"`).ReplaceAllString(reply, `"warm_until":"2026-12-26T12:00:00Z"`)
	return strings.TrimSpace(regexp.MustCompile(`draft-prompt\.[0-9a-f-]+\.md`).ReplaceAllString(reply, "draft-prompt.1.md"))
}

func recordSwitch(t *testing.T, add func(name, reply string, r *replyRecorder)) {
	r := &replyRecorder{t: t}
	source, fresh := handoffSID, modFresh
	add("switch", r.hold(""), r)
	add("attachment", r.run(source, "look", "switch", "--attachment"), r)
	add("queued", r.run(source, "another", "switch"), r)
	r.hold("")
	add("may", r.ask(source, "--may-switch"), r)
	add("waiting", r.ask(source, "--pending"), r)
	r.clear()
	r.start()
	add("claimed", r.ask(fresh, "--pending"), r)
	add("elsewhere", r.ask("other", "--pending"), r)
	add("cancel", r.ask(source, "--cancel"), r)
	add("returned", r.ask(fresh, "--pending"), r)
	r.hold("")
	add("manual", r.ask(source, "--manual"), r)
	add("heldHere", r.ask(source, "--pending"), r)
	r.clear()
	r.start()
	add("movedManual", r.ask(fresh, "--pending"), r)
	r.hold("")
	add("mayCancel", r.ask(source, "--may-switch", "--cancel"), r)
	r.hold("")
	r.run(source, "", "keep")
	add("vetoed", r.ask(source, "--may-switch"), r)
	add("explicitVetoed", r.ask(source, "--may-switch", "--explicit"), r)
	r.hold("")
	add("explicit", r.ask(source, "--may-switch", "--explicit"), r)
	add("ask", r.hold("ask"), r)
	r.expire()
	add("expiredAsk", r.run(source, "new request", "switch"), r)
	r.hold("")
	r.expire()
	add("expiredSwitch", r.run(source, "new request", "switch"), r)
	r.hold("")
	r.expire()
	r.config(`{"usage":{"fresh_start":"off"}}`)
	add("expiredLeave", r.run(source, "new request", "switch"), r)
	r.dir, _ = switchCLIProject(t)
	r.config(`{"usage":{"fresh_start":"off"}}`)
	add("leave", r.run(source, "new request", "switch"), r)
}

func recordFresh(t *testing.T, add func(name, reply string, r *replyRecorder)) {
	fresh := func(draft string, prepare func(dir string), open func() (string, error)) (string, *replyRecorder) {
		dir, transcript := handoffProject(t, "keep going")
		t.Setenv("WIPNOTE_DELEGATE_RUN", "")
		t.Setenv("WIPNOTE_PROJECT_DIR", dir)
		t.Chdir(dir)
		prepare(dir)
		replaceOpenTab(t, func(herdr.TabSpec) (string, error) { return open() })
		var out bytes.Buffer
		o := usageColdOpts{session: handoffSID, transcript: transcript, fresh: true, newSession: true, jsonOut: true,
			draftStdin: draft != "", stdin: strings.NewReader(draft)}
		if err := runUsageCold(&out, o, time.Now()); err != nil {
			t.Fatal(err)
		}
		return out.String(), &replyRecorder{t: t, dir: dir}
	}
	ready := func(string) {}
	opened := func() (string, error) { return "t9", nil }
	refused := func() (string, error) { return "", errors.New("not inside a herdr pane") }
	unsure := func() (string, error) { return "", fmt.Errorf("%w: herdr-app tab.new", herdr.ErrTabUncertain) }
	for _, c := range []struct {
		name, draft string
		prepare     func(string)
		open        func() (string, error)
	}{
		{"opened", "", ready, opened},
		{"openedDraft", "a draft", ready, opened},
		{"notOpened", "", ready, refused},
		{"unsure", "", ready, unsure},
		{"unsureDraft", "a draft", ready, unsure},
		{"noHandoff", "", func(dir string) { (&replyRecorder{t: t, dir: dir}).config(`{"usage":{"handoff":false}}`) }, opened},
		{"refused", "", func(dir string) {
			if err := hooks.KeepSession(dir, handoffSID); err != nil {
				t.Fatal(err)
			}
		}, opened},
	} {
		reply, r := fresh(c.draft, c.prepare, c.open)
		add(c.name, reply, r)
	}
}

func TestModReplies(t *testing.T) {
	var out strings.Builder
	out.WriteString("// Recorded from the Go commands by TestModReplies in cmd/wipnote. Do not edit.\n")
	section := func(name string, record func(*testing.T, func(string, string, *replyRecorder))) {
		out.WriteString("\n/** What `wipnote usage " + name + "` prints, by case. */\nexport const GO_" + strings.ToUpper(name) + " = {\n")
		record(t, func(key, reply string, r *replyRecorder) {
			quoted := strings.ReplaceAll(strings.ReplaceAll(r.plain(reply), `\`, `\\`), "'", `\'`)
			out.WriteString("  " + key + ": '" + quoted + "',\n")
		})
		out.WriteString("} as const\n")
	}
	section("switch", recordSwitch)
	section("cold", recordFresh)
	if os.Getenv("RECORD_MOD_REPLIES") != "" {
		if err := os.WriteFile(replyFile, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(replyFile)
	if err != nil || string(data) != out.String() {
		t.Fatalf("the mod's recorded replies are stale (%v). Record them again with RECORD_MOD_REPLIES=1.\n%s", err, out.String())
	}
}

var replyFile = func() string { p, _ := filepath.Abs(modReplies); return p }()

func realDir(dir string) string {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	return real
}
