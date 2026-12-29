package session

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// resumedFrom records a stopped worker with old's flags and returns what a
// resume that asks for next would start with.
func resumedFrom(t *testing.T, old, next SpawnOptions) SpawnOptions {
	t.Helper()
	got, err := tryResume(t, old, next)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	return got
}

func tryResume(t *testing.T, old, next SpawnOptions) (SpawnOptions, error) {
	t.Helper()
	if err := harnessFlags(ctxBG, &old); err != nil {
		t.Fatalf("old worker: %v", err)
	}
	return resumeRun(t, runInfo(old), next)
}

// runInfo is what a run records of the options it started with.
func runInfo(o SpawnOptions) Info {
	return Info{Harness: o.Harness, Model: o.Model, Flags: o.Flags, Lean: o.Lean, Setup: o.setup()}
}

// resumeRun resumes a stopped run that recorded info.
func resumeRun(t *testing.T, info Info, next SpawnOptions) (SpawnOptions, error) {
	t.Helper()
	e := newEnv(t)
	row, err := e.deps.Ledger.Open(delegationledger.Record{Mode: delegationledger.ModeInteractive, Harness: info.Harness,
		Name: "w1", WorkItem: "feat-0a1b2c3d", WorkerSessions: []string{"sid-1"}})
	if err != nil {
		t.Fatal(err)
	}
	rf, err := e.deps.Store.CreateRun(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	info.Run, info.Name, info.Cwd, info.ResumeSession = row.ID, "w1", e.dir, "sid-1"
	if err := WriteInfo(rf, info); err != nil {
		t.Fatal(err)
	}
	if err := e.deps.Ledger.Close(row.ID, delegationledger.CloseInfo{Reason: delegationledger.EndStop}); err != nil {
		t.Fatal(err)
	}
	if err := resumeOptions(e.deps, &next, "w1"); err != nil {
		return next, err
	}
	return next, harnessFlags(ctxBG, &next)
}

// A resume changes only what it was given. Dropping the old run's access
// flags would give a read-only worker write access that nobody chose
// (bug-9ebfb576 review).
func TestResume_CodexAndAgyKeepAccessFlags(t *testing.T) {
	for _, tt := range []struct {
		name        string
		old, next   SpawnOptions
		want        []string
		wantProfile string
	}{
		{"codex review, --model", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview}, SpawnOptions{Model: "m2"},
			[]string{"--sandbox", "read-only", "--model", "m2"}, ProfileReview},
		{"codex review, --effort", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview}, SpawnOptions{Effort: "low"},
			[]string{"--sandbox", "read-only", "-c", `model_reasoning_effort="low"`}, ProfileReview},
		{"codex review, -m after --", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview, Model: "m1"}, SpawnOptions{Extra: []string{"-m", "m2"}},
			[]string{"--sandbox", "read-only", "-m", "m2"}, ProfileReview},
		{"codex review, a flag that is no access choice", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview}, SpawnOptions{Extra: []string{"--search"}},
			[]string{"--sandbox", "read-only", "--search"}, ProfileReview},
		{"codex review, a new sandbox wins", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview, Model: "m1"}, SpawnOptions{Extra: []string{"-s", "workspace-write"}},
			[]string{"--model", "m1", "-s", "workspace-write"}, ""},
		{"codex review, a new preset wins", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview}, SpawnOptions{Extra: []string{"--approve-for-me"}},
			[]string{"--approve-for-me"}, ""},
		{"codex review, the same sandbox again", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview}, SpawnOptions{Extra: []string{"--sandbox=read-only"}},
			[]string{"--sandbox=read-only"}, ProfileReview},
		{"codex review, an approval policy leaves the sandbox", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview}, SpawnOptions{Extra: []string{"-a", "never"}},
			[]string{"--sandbox", "read-only", "-a", "never"}, ProfileReview},
		{"codex own sandbox, new model and effort", SpawnOptions{Harness: HarnessCodex, Model: "m1", Effort: "low", Extra: []string{"--sandbox", "read-only", "-c", "x=1"}},
			SpawnOptions{Model: "m2", Effort: "high"},
			[]string{"--sandbox", "read-only", "-c", "x=1", "--model", "m2", "-c", `model_reasoning_effort="high"`}, ""},
		{"codex sandbox override, a new sandbox flag wins", SpawnOptions{Harness: HarnessCodex, Extra: []string{"-c=sandbox_mode=read-only", "-a", "never"}},
			SpawnOptions{Extra: []string{"--sandbox", "workspace-write"}}, []string{"-a", "never", "--sandbox", "workspace-write"}, ""},
		{"codex nothing chosen", SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview, Model: "m1"}, SpawnOptions{},
			[]string{"--model", "m1", "--sandbox", "read-only"}, ProfileReview},
		{"codex added folders add up", SpawnOptions{Harness: HarnessCodex, Extra: []string{"--add-dir", "/a"}}, SpawnOptions{Extra: []string{"--add-dir", "/b"}},
			[]string{"--add-dir", "/a", "--add-dir", "/b"}, ""},
		{"agy plan, --model", SpawnOptions{Harness: HarnessAntigravity, Model: "m1", Extra: []string{"--mode", "plan"}}, SpawnOptions{Model: "m2"},
			[]string{"--mode", "plan", "--model", "m2"}, ""},
		{"agy sandbox, --effort", SpawnOptions{Harness: HarnessAntigravity, Extra: []string{"--sandbox"}}, SpawnOptions{Effort: "low"},
			[]string{"--sandbox", "--effort", "low"}, ""},
		{"agy plan, a new mode wins", SpawnOptions{Harness: HarnessAntigravity, Extra: []string{"-mode=plan", "--sandbox"}}, SpawnOptions{Extra: []string{"--mode", "accept-edits"}},
			[]string{"--sandbox", "--mode", "accept-edits"}, ""},
		{"agy skip-permissions, a new mode wins", SpawnOptions{Harness: HarnessAntigravity, Extra: []string{"--dangerously-skip-permissions"}}, SpawnOptions{Extra: []string{"--mode", "plan"}},
			[]string{"--mode", "plan"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := resumedFrom(t, tt.old, tt.next)
			if !slices.Equal(got.Flags, tt.want) || got.Profile != tt.wantProfile {
				t.Fatalf("flags %q profile %q, want %q %q", got.Flags, got.Profile, tt.want, tt.wantProfile)
			}
		})
	}
}

// A Claude worker loses the review profile the same way, and with it gets back
// a shell and the tools that write files.
func TestResume_ClaudeKeepsAccess(t *testing.T) {
	review := SpawnOptions{Harness: HarnessClaude, Profile: ProfileReview}
	const denied = "Bash,Edit,Write,NotebookEdit"
	for _, tt := range []struct {
		name                         string
		old, next                    SpawnOptions
		tools, disallowed, mode      string
		wantModel, wantEffort, wantP string
	}{
		{"review, --model", review, SpawnOptions{Model: "opus"}, "Read,Grep,Glob", denied, "", "opus", "medium", ProfileReview},
		{"review, --effort", review, SpawnOptions{Effort: "high"}, "Read,Grep,Glob", denied, "", "sonnet", "high", ProfileReview},
		{"review, --model after --", review, SpawnOptions{Extra: []string{"--model", "opus"}}, "Read,Grep,Glob", denied, "", "opus", "medium", ProfileReview},
		{"review, a mode leaves the tools", review, SpawnOptions{Extra: []string{"--permission-mode", "plan"}}, "Read,Grep,Glob", denied, "plan", "sonnet", "medium", ProfileReview},
		{"--allow-... leaves the mode", SpawnOptions{Harness: HarnessClaude, Extra: []string{"--permission-mode", "plan"}}, SpawnOptions{Extra: []string{"--allow-dangerously-skip-permissions"}},
			"Bash,Read,Edit,Write,Grep,Glob", "", "plan", "sonnet", "medium", "standard"},
		{"a bypass replaces the mode", SpawnOptions{Harness: HarnessClaude, Extra: []string{"--permission-mode", "plan"}}, SpawnOptions{Extra: []string{"--dangerously-skip-permissions"}},
			"Bash,Read,Edit,Write,Grep,Glob", "", "", "sonnet", "medium", "standard"},
		{"review, --tool adds one", review, SpawnOptions{Tools: []string{"WebFetch"}}, "Read,Grep,Glob,WebFetch", denied, "", "sonnet", "medium", ProfileReview},
		{"review, new --tools win", review, SpawnOptions{Extra: []string{"--tools", "Bash,Read"}}, "Bash,Read", "Edit,Write,NotebookEdit", "", "sonnet", "medium", ""},
		{"review, --tools default gives every tool back", review, SpawnOptions{Extra: []string{"--tools", "default"}}, "default", "", "", "sonnet", "medium", ""},
		{"review, a new profile wins", review, SpawnOptions{Profile: "standard"}, "Bash,Read,Edit,Write,Grep,Glob", "", "", "sonnet", "medium", "standard"},
		{"own mode, --model", SpawnOptions{Harness: HarnessClaude, Extra: []string{"--permission-mode", "plan"}}, SpawnOptions{Model: "opus"},
			"Bash,Read,Edit,Write,Grep,Glob", "", "plan", "opus", "medium", "standard"},
		{"own mode, --tool", SpawnOptions{Harness: HarnessClaude, Extra: []string{"--permission-mode", "plan"}}, SpawnOptions{Tools: []string{"WebFetch"}},
			"Bash,Read,Edit,Write,Grep,Glob,WebFetch", "", "plan", "sonnet", "medium", "standard"},
		{"own tools, --tool", SpawnOptions{Harness: HarnessClaude, Extra: []string{"--tools", "Read", "Grep", "--disallowedTools", "Bash"}}, SpawnOptions{Tools: []string{"WebFetch"}},
			"Read,Grep,WebFetch", "Bash", "", "sonnet", "medium", "standard"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := resumedFrom(t, tt.old, tt.next)
			for flag, want := range map[string]string{"--tools": tt.tools, "--disallowedTools": tt.disallowed, "--permission-mode": tt.mode, "--model": tt.wantModel, "--effort": tt.wantEffort} {
				if v := argAfter(got.Flags, flag); v != want {
					t.Errorf("%s = %q, want %q (flags %q)", flag, v, want, got.Flags)
				}
				if n := strings.Count(" "+strings.Join(got.Flags, " ")+" ", " "+flag+" "); n > 1 {
					t.Errorf("%s passed %d times: %q", flag, n, got.Flags)
				}
			}
			if got.Profile != tt.wantP || got.Model != tt.wantModel || !got.Lean {
				t.Errorf("profile %q model %q lean %v, want %q %q true", got.Profile, got.Model, got.Lean, tt.wantP, tt.wantModel)
			}
		})
	}
}

// New --tools lift a denial only for the exact tools they name. A pattern such
// as Bash(git push *) limits a tool the worker has, so it always stays.
func TestResume_NewToolsKeepOldDenials(t *testing.T) {
	const push = "Bash(git push *)"
	for _, tt := range []struct {
		name   string
		denied []string
		next   SpawnOptions
		want   string
	}{
		{"a pattern stays", []string{push}, SpawnOptions{Extra: []string{"--tools", "Read,Bash,Grep"}}, push},
		{"a named tool goes", []string{"WebFetch,Edit," + push}, SpawnOptions{Extra: []string{"--tools", "Read,Bash,Edit"}}, "WebFetch," + push},
		{"separate words", []string{"Edit", push}, SpawnOptions{Extra: []string{"--tools", "Read,Edit"}}, push},
		{"spaces in one word", []string{"Edit " + push}, SpawnOptions{Extra: []string{"--tools", "Read,Edit"}}, push},
		{"a comma inside a pattern", []string{"Bash(cp a,Read,b)"}, SpawnOptions{Extra: []string{"--tools", "Read,Bash"}}, "Bash(cp a,Read,b)"},
		{"default names no tool", []string{"WebFetch"}, SpawnOptions{Extra: []string{"--tools", "default"}}, "WebFetch"},
		{"with --tool too", []string{"Edit," + push}, SpawnOptions{Tools: []string{"Grep"}, Extra: []string{"--tools", "Read,Bash,Edit"}}, push},
		{"new denials replace the old", []string{push}, SpawnOptions{Extra: []string{"--tools", "Read,Bash", "--disallowedTools", "Bash(rm *)"}}, "Bash(rm *)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old := SpawnOptions{Harness: HarnessClaude, Extra: append([]string{"--tools", "Read,Bash", "--disallowedTools"}, tt.denied...)}
			got := resumedFrom(t, old, tt.next)
			if v := argAfter(got.Flags, "--disallowedTools"); v != tt.want {
				t.Errorf("--disallowedTools = %q, want %q (flags %q)", v, tt.want, got.Flags)
			}
		})
	}
}

// The approval policy and the reviewer are separate Codex settings.
func TestResume_CodexPolicyAndReviewerAreSeparate(t *testing.T) {
	old := SpawnOptions{Harness: HarnessCodex, Extra: []string{"-c", "approvals_reviewer=auto_review", "-a", "on-request"}}
	for _, tt := range []struct{ given, want []string }{
		{[]string{"-c", "approval_policy=never"}, []string{"-c", "approvals_reviewer=auto_review", "-c", "approval_policy=never"}},
		{[]string{"-c", "approvals_reviewer=user"}, []string{"-a", "on-request", "-c", "approvals_reviewer=user"}},
	} {
		if got := resumedFrom(t, old, SpawnOptions{Extra: tt.given}); !slices.Equal(got.Flags, tt.want) {
			t.Errorf("given %q: flags %q, want %q", tt.given, got.Flags, tt.want)
		}
	}
}

const callerSettings = `{"permissions":{"deny":["Bash(rm:*)"]}}`

// A resume that adds a tool builds the lean flags again. The flags the caller
// gave the old run stay, and the ones wipnote generated are made anew.
func TestResume_ClaudeAddedToolKeepsCallerFlags(t *testing.T) {
	claude := func(profile string, extra ...string) SpawnOptions {
		return SpawnOptions{Harness: HarnessClaude, Profile: profile, Extra: extra}
	}
	tool := SpawnOptions{Tools: []string{"WebFetch"}}
	for _, tt := range []struct {
		name      string
		old, next SpawnOptions
		flag      string
		want      string // the one value of flag; "" means the flag is absent
	}{
		{"--settings", claude("", "--settings", callerSettings), tool, "--settings", callerSettings},
		{"--settings on a full worker", claude(ProfileFull, "--settings", callerSettings), tool, "--settings", callerSettings},
		{"--mcp-config", claude("", "--mcp-config", "m.json"), tool, "--mcp-config", "m.json"},
		{"--add-dir", claude("", "--add-dir", "/a"), tool, "--add-dir", "/a"},
		{"--setting-sources", claude("", "--setting-sources", "user"), tool, "--setting-sources", "user"},
		{"--effort after --", claude("", "--effort", "high"), tool, "--effort", "high"},
		{"a new --mcp-config replaces it", claude("", "--mcp-config", "m.json"),
			SpawnOptions{Tools: []string{"WebFetch"}, Extra: []string{"--mcp-config", "n.json"}}, "--mcp-config", "n.json"},
		{"a new --settings replaces it", claude("", "--settings", callerSettings),
			SpawnOptions{CacheTTL: "1h", Extra: []string{"--settings", "{}"}}, "--settings", "{}"},
		{"wipnote's own mcp.json is not the caller's", claude("", "--mcp-config", "/p/.wipnote/delegate/runs/dlg-0123456789ab/mcp.json"), tool, "--mcp-config", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := resumedFrom(t, tt.old, tt.next)
			n := 0
			for _, f := range got.Flags {
				if f == tt.flag {
					n++
				}
			}
			if v := argAfter(got.Flags, tt.flag); v != tt.want || (tt.want != "" && n != 1) {
				t.Errorf("%s = %q %d times, want %q once (flags %q)", tt.flag, v, n, tt.want, got.Flags)
			}
		})
	}
	got := resumedFrom(t, claude("", "--chrome"), tool)
	if !hasFlag(got.Flags, "--chrome") || hasFlag(got.Flags, "--no-chrome") {
		t.Errorf("--chrome was dropped: %q", got.Flags)
	}
	got = resumedFrom(t, claude(ProfileFull, "--strict-mcp-config"), tool)
	if !hasFlag(got.Flags, "--strict-mcp-config") {
		t.Errorf("a full worker lost the caller's --strict-mcp-config: %q", got.Flags)
	}
}

// The caller's own --settings replaces the file that holds these choices, so
// the resume can neither apply them nor drop the caller's restrictions.
func TestResume_ClaudeRefusesAChoiceItsSettingsWouldHide(t *testing.T) {
	old := SpawnOptions{Harness: HarnessClaude, Extra: []string{"--settings", callerSettings}}
	for name, next := range map[string]SpawnOptions{
		"--plugin": {Plugins: []string{"p"}}, "--mcp": {MCP: []string{"s"}}, "--cache-ttl": {CacheTTL: "1h"},
		"--user-rules": {UserRules: true}, "--project-rules": {ProjectRules: true},
	} {
		if _, err := tryResume(t, old, next); !errors.Is(err, ErrBadSetup) || !strings.Contains(err.Error(), "--settings") {
			t.Errorf("%s: err = %v, want ErrBadSetup naming --settings", name, err)
		}
	}
	if _, err := tryResume(t, SpawnOptions{Harness: HarnessClaude}, SpawnOptions{CacheTTL: "1h"}); err != nil {
		t.Errorf("a resume over wipnote's own settings was refused: %v", err)
	}
}

// denySettings are a caller's, though wipnote writes both keys too.
const denySettings = `{"syncClaudeAiPlugins":false,"deniedMcpServers":[{"serverName":"deploy"}]}`

// A run records who wrote its --settings, so a caller's is kept even when it
// holds only keys that wipnote writes. The record outlives a second resume.
func TestResume_ClaudeKnowsTheCallersSettings(t *testing.T) {
	plain := SpawnOptions{Harness: HarnessClaude}
	given := SpawnOptions{Harness: HarnessClaude, Extra: []string{"--settings", denySettings}}
	tool := SpawnOptions{Tools: []string{"WebFetch"}}
	for name, run := range map[string]SpawnOptions{
		"given at spawn":              resumedFrom(t, given, SpawnOptions{}),
		"then a new model":            resumedFrom(t, given, SpawnOptions{Model: "opus"}),
		"then a new tool":             resumedFrom(t, given, tool),
		"given on a resume":           resumedFrom(t, plain, SpawnOptions{Extra: []string{"--settings", denySettings}}),
		"given on a resume, new tool": resumedFrom(t, plain, SpawnOptions{Tools: []string{"WebFetch"}, Extra: []string{"--settings", denySettings}}),
	} {
		got, err := resumeRun(t, runInfo(run), tool)
		if v := argAfter(got.Flags, "--settings"); err != nil || v != denySettings {
			t.Errorf("%s: --settings = %q (%v), want the caller's", name, v, err)
		}
		if _, err := resumeRun(t, runInfo(run), SpawnOptions{CacheTTL: "1h"}); !errors.Is(err, ErrBadSetup) {
			t.Errorf("%s: --cache-ttl err = %v, want ErrBadSetup", name, err)
		}
	}
}

// A run from before the record: wipnote rebuilds settings that look like its
// own and keeps the servers they deny. Anything it cannot have written stays.
func TestResume_ClaudeOldRunKeepsDenials(t *testing.T) {
	resume := func(settings string, next SpawnOptions) string {
		t.Helper()
		got, err := resumeRun(t, Info{Harness: HarnessClaude, Model: "sonnet", Lean: true, Setup: Setup{Profile: DefaultProfile},
			Flags: []string{"--model", "sonnet", "--strict-mcp-config", "--tools", "Read", "--no-chrome", "--settings", settings}}, next)
		if err != nil {
			t.Fatalf("resume over %s: %v", settings, err)
		}
		return argAfter(got.Flags, "--settings")
	}
	got := resume(denySettings, SpawnOptions{CacheTTL: "1h"})
	if !strings.Contains(got, `"deniedMcpServers":[{"serverName":"deploy"}]`) || !strings.Contains(got, `"promptCacheTtl":"1h"`) {
		t.Errorf("rebuilt settings lost the denial or the new choice: %s", got)
	}
	for _, own := range []string{
		`{"syncClaudeAiPlugins":false,"deniedMcpServers":[{"serverUrl":"https://x.test/*"}]}`,
		`{"syncClaudeAiPlugins":false,"deniedMcpServers":[{"serverCommand":["npx","x"]}]}`,
		`{"syncClaudeAiPlugins":false,"enabledPlugins":{"p@m":false}}`,
	} {
		if got := resume(own, SpawnOptions{Tools: []string{"WebFetch"}}); got != own {
			t.Errorf("--settings = %s, want the caller's %s", got, own)
		}
	}
}

// The review profile refuses every spelling of a Codex sandbox choice.
func TestCheckReviewExtra_CodexSandboxSpellings(t *testing.T) {
	for _, extra := range [][]string{
		{"-sworkspace-write"}, {"-s=workspace-write"}, {"-c", "sandbox_mode=workspace-write"}, {"-c=sandbox_mode=workspace-write"},
		{"--approve-for-me"}, {"--not-so-yolo"}, {"--yolo"}, {"-csandbox_mode=workspace-write"}, {"--config", `sandbox_mode = "workspace-write"`}, {"--config=default_permissions=x"},
	} {
		o := SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview, Extra: extra}
		if err := harnessFlags(ctxBG, &o); !errors.Is(err, ErrBadSetup) {
			t.Errorf("%q: err = %v, want ErrBadSetup", extra, err)
		}
	}
	for _, extra := range [][]string{{"-c", "x=1"}, {"-a", "never"}, {"--search"}} {
		o := SpawnOptions{Harness: HarnessCodex, Profile: ProfileReview, Extra: extra}
		if err := harnessFlags(ctxBG, &o); err != nil {
			t.Errorf("%q was refused: %v", extra, err)
		}
	}
}

// A resume still refuses what a spawn refuses.
func TestResume_RefusesAReservedFlag(t *testing.T) {
	o := SpawnOptions{Harness: HarnessCodex, Extra: []string{"exec"}, Flags: []string{"--sandbox", "read-only"}, inherited: true}
	if err := harnessFlags(ctxBG, &o); err == nil {
		t.Fatal("a resume took codex exec")
	}
}

// agy takes the next word as a flag's value, whatever it looks like. Read as a
// flag of its own, it cost a resume the read-only choice it was given or kept.
func TestChangeFlags_AgyValueThatLooksLikeAFlag(t *testing.T) {
	for _, c := range []struct{ name, old, given, want string }{
		{"a value in the old flags", "--add-dir --sandbox", "--sandbox", "--add-dir --sandbox --sandbox"},
		{"a value in the new flags", "--mode plan", "--add-dir --mode", "--mode plan --add-dir --mode"},
		{"a real replacement", "--mode plan --model a", "--mode=auto", "--model a --mode=auto"},
		{"a flag agy may learn later", "--brand-new x --model a", "--brand-new y", "--model a --brand-new y"},
	} {
		got := changeFlags(HarnessAntigravity, strings.Fields(c.old), strings.Fields(c.given), nil)
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
