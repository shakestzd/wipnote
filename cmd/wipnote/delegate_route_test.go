package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/limits"
)

func TestSpawnRouteHelp(t *testing.T) {
	cmd := delegateSpawnCmd()
	for _, want := range []string{"stored Claude", "delegate.harnessOrder", "Codex, Antigravity, Claude", "harness_reason", "--profile review", "claude-*", "unknown names", "flags after --", "opted-in hosts", "host PATH", "--profile standard"} {
		if !strings.Contains(cmd.Long, want) {
			t.Errorf("help lacks %q", want)
		}
	}
	if !strings.Contains(cmd.Use, "[--harness") {
		t.Error("harness still required")
	}
}

func installSpawnHarnesses(t *testing.T, names ...string) {
	t.Helper()
	dir := t.TempDir()
	if len(names) == 0 {
		names = []string{"claude", "codex", "agy"}
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

func TestSpawnRouting(t *testing.T) {
	installSpawnHarnesses(t)
	t.Setenv("WIPNOTE_HARNESS", "codex")
	for _, tt := range []struct {
		name         string
		opts         session.SpawnOptions
		resume       string
		order        []string
		want, reason string
	}{
		{"standard", session.SpawnOptions{Profile: "standard"}, "", nil, "codex", "order"},
		{"full", session.SpawnOptions{Profile: "full"}, "", nil, "codex", "order"},
		{"Claude first", session.SpawnOptions{Profile: "standard"}, "", []string{"claude"}, "claude", "order"},
		{"full skips agy", session.SpawnOptions{Profile: "full"}, "", []string{"antigravity"}, "codex", "order"},
		{"standard skips agy", session.SpawnOptions{Profile: "standard"}, "", []string{"antigravity"}, "codex", "order"},
		{"resume plugin", session.SpawnOptions{Plugins: []string{"private"}}, "old", nil, "", "--resume"},
		{"container full", session.SpawnOptions{Profile: "full", Container: true, CodexOptIn: true}, "", nil, "codex", "order"},
		{"alias", session.SpawnOptions{Model: "opus"}, "", nil, "claude", "--model"},
		{"model id", session.SpawnOptions{Model: "claude-sonnet-4-6"}, "", nil, "claude", "--model"},
		{"container", session.SpawnOptions{Container: true}, "", nil, "claude", "container"},
		{"opt in", session.SpawnOptions{Container: true, CodexOptIn: true}, "", []string{"antigravity"}, "codex", "order"},
		{"resume extra", session.SpawnOptions{Extra: []string{"--flag"}}, "old", nil, "", "--resume"},
		{"Claude extra", session.SpawnOptions{Profile: "deep", Extra: []string{"--flag"}}, "", nil, "claude", "Claude"},
		{"explicit standard", session.SpawnOptions{Harness: "codex", Profile: "standard"}, "", nil, "codex", "--harness"},
		{"explicit extra", session.SpawnOptions{Harness: "codex", Model: "custom", Extra: []string{"--flag"}}, "", nil, "codex", "--harness"},
		{"unknown order", session.SpawnOptions{}, "", []string{"typo", "claude"}, "claude", "order"},
		{"automatic", session.SpawnOptions{}, "", nil, "codex", "order"},
		{"installed agy", session.SpawnOptions{}, "", []string{"antigravity"}, "antigravity", "order"},
		{"explicit", session.SpawnOptions{Harness: "antigravity", Profile: "deep"}, "", nil, "antigravity", "--harness"},
		{"resume", session.SpawnOptions{}, "old", nil, "", "--resume"},
		{"profile", session.SpawnOptions{Profile: "deep"}, "", nil, "claude", "Claude"},
		{"tool", session.SpawnOptions{Tools: []string{"Read"}}, "", nil, "claude", "Claude"},
		{"review", session.SpawnOptions{Profile: "review"}, "", nil, "claude", "review"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			why, err := routeSpawn(&tt.opts, tt.resume, tt.order, tt.opts.Profile != "")
			if err != nil || tt.opts.Harness != tt.want || !strings.Contains(why, tt.reason) {
				t.Errorf("got %q (%q), %v, want %q (%q)", tt.opts.Harness, why, err, tt.want, tt.reason)
			}
		})
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := routeSpawn(&session.SpawnOptions{}, "", nil, false); err == nil {
		t.Error("accepted empty PATH")
	}
}

func TestSpawnOrderConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"delegate":{"harnessOrder":["claude"],"claude":{"defaultProfile":"deep"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := session.LoadDelegateConfig(path)
	if strings.Join(cfg.HarnessOrder, ",") != "claude" || cfg.Claude.DefaultProfile != "deep" {
		t.Fatalf("got %+v", cfg)
	}
}

func TestSpawnRouteRefusesAmbiguousOptions(t *testing.T) {
	dir := delegateSessionProject(t)
	installSpawnHarnesses(t)
	for _, args := range [][]string{{"--plugin", "private"}, {"--mcp", "local"}, {"--container", "--plugin", "private"}, {"--model", "custom"}, {"--", "--flag"}, {"--model", "haiku", "--", "--flag"}} {
		_, err := execDelegate(t, append([]string{"spawn", "worker"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "--harness") {
			t.Errorf("%v: want --harness request, got %v", args, err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".wipnote", "delegate")); !os.IsNotExist(err) {
			t.Fatalf("unexpected delegate store: %v", err)
		}
	}
}

func TestSpawnRouteWarnsOnce(t *testing.T) {
	delegateSessionProject(t)
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".wipnote"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	installSpawnHarnesses(t)
	const fallback = "codex, antigravity, claude"
	for _, tt := range []struct{ name, config, want string }{
		{"missing", `{}`, ""},
		{"empty list", `{"harnessOrder":[]}`, ""},
		{"unknown", `{"harnessOrder":["typo","typo","claude"]}`, "typo"},
		{"string", `{"harnessOrder":"claude"}`, fallback},
		{"null", `{"harnessOrder":null}`, fallback},
		{"mixed", `{"harnessOrder":["claude",42]}`, fallback},
		{"null element", `{"harnessOrder":["claude",null]}`, fallback},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(home, ".wipnote", "config.json")
			if err := os.WriteFile(path, []byte(`{"delegate":`+tt.config+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			out, _ := execDelegate(t, "spawn", "worker")
			warning, _, _ := strings.Cut(out, "Error:")
			if tt.want == "" {
				if strings.Contains(warning, "warning") {
					t.Errorf("unexpected warning %q", warning)
				}
				return
			}
			if strings.Count(warning, "warning") != 1 || !strings.Contains(warning, "delegate.harnessOrder") || !strings.Contains(warning, tt.want) {
				t.Errorf("want one warning with %q, got %q", tt.want, warning)
			}
			if tt.want == fallback && len(session.LoadDelegateConfig(path).HarnessOrder) != 0 {
				t.Error("malformed order retained a partial preference")
			}
		})
	}
}

func TestSpawnRouteContainerReviewAndClaudeOnly(t *testing.T) {
	t.Setenv("WIPNOTE_HARNESS", "claude")
	t.Setenv("PATH", t.TempDir())
	for _, o := range []session.SpawnOptions{
		{Container: true, CodexOptIn: true, Profile: "review"},
		{Container: true, CodexOptIn: true, Profile: "deep"},
		{Container: true, CodexOptIn: true, Model: "sonnet"},
		{Container: true},
	} {
		_, err := routeSpawn(&o, "", nil, o.Profile != "")
		if err != nil || o.Harness != "claude" {
			t.Errorf("profile=%q model=%q optIn=%v: want image Claude, got %q, %v", o.Profile, o.Model, o.CodexOptIn, o.Harness, err)
		}
	}
}

func TestSpawnRouteClaudeEligibility(t *testing.T) {
	old := spawnLogin
	t.Cleanup(func() { spawnLogin = old })
	for _, state := range []string{"missing", "signed out"} {
		if state == "missing" {
			installSpawnHarnesses(t, "codex")
		} else {
			installSpawnHarnesses(t)
			spawnLogin = func(name string) session.LoginState {
				if name == "claude" {
					return session.SignedOut
				}
				return session.SignedIn
			}
		}
		for _, o := range []session.SpawnOptions{{Profile: "deep"}, {Model: "sonnet"}, {Tools: []string{"Read"}}} {
			if _, err := routeSpawn(&o, "", nil, o.Profile != ""); err == nil || o.Harness != "" {
				t.Errorf("Claude %s, profile %q model %q tools %v: want refusal, got %q, %v", state, o.Profile, o.Model, o.Tools, o.Harness, err)
			}
		}
	}
}

func TestDelegateSpawnExamples(t *testing.T) {
	doc, err := os.ReadFile("../../docs/design/delegate.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "delegate.harnessOrder") || !strings.Contains(string(doc), "preference") || !strings.Contains(string(doc), "unlisted") {
		t.Error("document harnessOrder preference and unlisted fallbacks")
	}
	if !strings.Contains(string(doc), "a harness other than claude, codex or antigravity") {
		t.Error("refusal list must allow Antigravity")
	}
	inventory, err := os.ReadFile("../../docs/design/orch-inventory.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(inventory), "spawn NAME --harness claude") {
		t.Error("inventory still prescribes Claude")
	}
	for source, body := range map[string]string{"help": delegateCmd().Long, "design": string(doc)} {
		_, after, found := strings.Cut(body, "wipnote delegate spawn ")
		line, rest, _ := strings.Cut(after, "\n")
		if !found || strings.Contains(line, "--harness") || !strings.Contains(rest, "--harness") || !strings.Contains(rest, "override") {
			t.Errorf("%s: show automatic routing then describe the override, got %q", source, line)
		}
	}
}

func TestDelegateSpawnEmptyFlags(t *testing.T) {
	for _, flag := range []string{"--harness", "--resume"} {
		t.Run(flag, func(t *testing.T) {
			dir, id := labelTestFeature(t, "Refuse empty flag")
			log := installSpawnTerminal(t)
			_, err := execDelegate(t, "spawn", "worker", "--work-item", id, flag, "")
			if err == nil || !strings.Contains(err.Error(), flag) || !strings.Contains(err.Error(), "empty") {
				t.Errorf("want empty %s refusal, got %v", flag, err)
			}
			if calls := herdrCalls(t, log); len(calls) != 0 {
				t.Errorf("unexpected Herdr calls: %v", calls)
			}
			if _, err := os.Stat(filepath.Join(dir, ".wipnote", "delegate")); !os.IsNotExist(err) {
				t.Errorf("unexpected delegate store: %v", err)
			}
		})
	}
}

type weeklyQuotaCase struct {
	name, model, want, reading string
	percent                    float64
	days                       int
	age                        time.Duration
	scope                      string
}

// snapshots gives the account's week, a full five hour window that routing
// ignores, and the week of one model.
func (tt weeklyQuotaCase) snapshots(now time.Time) []limits.Snapshot {
	week := limits.Snapshot{Provider: "claude", Kind: "weekly_all", Percent: tt.percent, TakenAt: now.Add(-tt.age), ResetsAt: now.Add(time.Duration(tt.days) * 24 * time.Hour)}
	hours, scoped := week, week
	hours.Kind, hours.Percent = "five_hour", 100
	scoped.Kind, scoped.Scope, scoped.Percent = "weekly_scoped", tt.scope, 95
	if tt.name == "earlier pace limit" {
		scoped.Percent, scoped.ResetsAt = 40, now.Add(120*time.Hour)
	}
	return []limits.Snapshot{week, hours, scoped}
}

func TestSpawnRouteWeeklyQuota(t *testing.T) {
	for _, tt := range []weeklyQuotaCase{
		{"on pace", "", "claude", "14% of its week (10m ago)", 14, 2, 10 * time.Minute, ""},
		{"ahead", "", "codex", "90% of its week (10m ago)", 90, 5, 10 * time.Minute, ""},
		{"current boundary", "", "codex", "90% of its week (1.0h ago)", 90, 5, time.Hour, ""},
		{"lower bound", "", "codex", "at least 90% of its week (2.0h ago)", 90, 5, 2 * time.Hour, ""},
		{"reset", "", "claude", "Claude weekly usage unknown", 90, 0, time.Hour, ""},
		{"before window", "", "claude", "Claude weekly usage unknown", 90, 5, 49 * time.Hour, ""},
		{"earlier pace limit", "", "codex", "40% of its Sonnet week", 60, 2, time.Minute, "Sonnet"},
		{"default model", "", "codex", "95% of its Sonnet week", 14, 5, time.Minute, "Sonnet"},
		{"explicit model", "opus", "claude", "95% of its Opus week", 14, 5, time.Minute, "Opus"},
		{"extended context", "opus[1m]", "codex", "95% of its Opus week", 14, 5, time.Minute, "Opus"},
		{"versioned model", "claude-opus-4-6", "codex", "95% of its Opus week", 14, 5, time.Minute, "Opus"},
		{"different model", "haiku", "claude", "14% of its week", 14, 5, time.Minute, "Sonnet"},
		{"unknown model", "full", "claude", "14% of its week", 14, 5, time.Minute, "Sonnet"},
		{"all binds", "opus", "codex", "99% of its week", 99, 5, time.Minute, "Opus"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				installSpawnHarnesses(t, "claude", "codex", "agy")
				if err := limits.DefaultStore().Append(tt.snapshots(time.Now())...); err != nil {
					t.Fatal(err)
				}
				var o session.SpawnOptions
				if tt.name == "explicit model" {
					o.Model = tt.model
				} else if tt.model == "full" {
					o.Config.DefaultProfile = "full"
				} else if tt.model != "" {
					o.Config.Profiles = map[string]session.Profile{"standard": {Model: tt.model}}
				}
				why, err := routeSpawn(&o, "", []string{"claude"}, false)
				if err != nil || o.Harness != tt.want || !strings.Contains(why, tt.reading) || !strings.Contains(why, "Codex and Antigravity weekly usage unknown") {
					t.Errorf("got %s (%s), %v", o.Harness, why, err)
				}
			})
		})
	}
}

// A reading that its own week rules out must not lend its percentage or its
// reset to a valid one.
func TestSpawnRouteIgnoresImpossibleReadings(t *testing.T) {
	for name, tt := range map[string]struct{ taken, reset time.Duration }{
		"taken before its week": {-49 * time.Hour, 120 * time.Hour},
		"reset too far away":    {-time.Hour, 200 * time.Hour},
		"taken in the future":   {time.Hour, 120 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				now := time.Now()
				week := func(percent float64, taken, reset time.Duration) limits.Snapshot {
					return limits.Snapshot{Provider: "claude", Kind: "weekly_all", Percent: percent, TakenAt: now.Add(taken), ResetsAt: now.Add(reset)}
				}
				if err := limits.DefaultStore().Append(week(99, tt.taken, tt.reset), week(10, 0, 120*time.Hour)); err != nil {
					t.Fatal(err)
				}
				q := spawnWeeklyQuota(&session.SpawnOptions{}, now)
				if q == nil || q.Percent != 10 || !q.TakenAt.Equal(now) {
					t.Errorf("want the valid 10%% reading, got %+v", q)
				}
			})
		})
	}
}

func TestSpawnRouteUnavailableHistory(t *testing.T) {
	for _, kind := range []string{"missing", "bad", "locked", "unreadable"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				installSpawnHarnesses(t, "claude", "codex")
				store := limits.DefaultStore()
				path := filepath.Join(store.Dir, "limits.jsonl")
				switch kind {
				case "bad", "locked":
					if err := store.Append(limits.Snapshot{Provider: "claude", Kind: "weekly_all", Percent: 90, TakenAt: time.Now(), ResetsAt: time.Now().Add(120 * time.Hour)}); err != nil {
						t.Fatal(err)
					}
					if kind == "bad" {
						if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
							t.Fatal(err)
						}
					} else {
						release, err := filelock.GuardStrict(path)
						if err != nil {
							t.Fatal(err)
						}
						defer release()
					}
				case "unreadable":
					if err := os.MkdirAll(path, 0700); err != nil {
						t.Fatal(err)
					}
				}
				var o session.SpawnOptions
				why, err := routeSpawn(&o, "", []string{"claude"}, false)
				if err != nil || o.Harness != "claude" || !strings.Contains(why, "Claude weekly usage unknown") {
					t.Errorf("got %s (%s), %v", o.Harness, why, err)
				}
				if kind == "missing" {
					if _, err := os.Stat(store.Dir); !os.IsNotExist(err) {
						t.Error("spawn created usage store")
					}
				}
			})
		})
	}
}

func TestDelegateSpawnStandardOutput(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		args                   []string
		harness, reason, model string
	}{
		{"omitted", nil, "codex", "first eligible harness in preference order. Claude weekly usage unknown. Codex and Antigravity weekly usage unknown", ""},
		{"standard", []string{"--profile", "standard"}, "codex", "first eligible harness in preference order. Claude weekly usage unknown. Codex and Antigravity weekly usage unknown", ""},
		{"custom", []string{"--profile", "standard", "--harness", "claude"}, "claude", "explicit --harness", "custom-standard"},
		{"named", []string{"--harness", "codex", "--mcp", "local"}, "codex", "explicit --harness", ""},
		{"override", []string{"--profile", "standard", "--harness", "codex"}, "codex", "explicit --harness", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := launchTestWorker(t, tt.args)
			if result["harness"] != tt.harness || result["harness_reason"] != tt.reason || (tt.model != "" && result["model"] != tt.model) {
				t.Errorf("got %v, want %s (%s) model %q", result, tt.harness, tt.reason, tt.model)
			}
		})
	}
}

func launchTestWorker(t *testing.T, args []string) map[string]any {
	t.Helper()
	_, id := labelTestFeature(t, "Choose a worker")
	home := installedWorkerHome(t, "[mcp_servers.local]\ncommand=\"stub\"", workerHooks)
	if err := os.Mkdir(filepath.Join(home, ".wipnote"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".wipnote", "config.json"), []byte(`{"delegate":{"claude":{"profiles":{"standard":{"model":"custom-standard"}}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	installSpawnTerminal(t)
	var out bytes.Buffer
	cmd := delegateSpawnCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(append([]string{"worker", "--work-item", id}, args...))
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSpawnRouteOptedInContainerImageClaude(t *testing.T) {
	for _, host := range []string{"empty", "agy", "codex"} {
		t.Run(host, func(t *testing.T) {
			if host == "empty" {
				t.Setenv("PATH", t.TempDir())
			} else {
				installSpawnHarnesses(t, host)
			}
			o := session.SpawnOptions{Container: true, CodexOptIn: true}
			_, err := routeSpawn(&o, "", []string{"claude"}, false)
			if err != nil || o.Harness != "claude" {
				t.Errorf("want image Claude, got %q, %v", o.Harness, err)
			}
		})
	}
}

func installSpawnTerminal(t *testing.T) string {
	t.Helper()
	installSpawnHarnesses(t)
	log := installLabelFake(t, `{"rules":[
 {"match":["pane","get","*"],"replies":[{"shape":{"as":"pane_info","pane_id":"${argv.2}"}}]},
 {"match":["tab","create","**"],"replies":[{"shape":{"as":"tab_created"}}]},
 {"match":["pane","process-info","**"],"replies":[{"shape":{"as":"process_info"}}]},
 {"match":["pane","run","**"],"replies":[{"shape":{"as":"ok"}}]}
 ]}`)
	inHerdrPane(t, "w1:p1")
	return log
}

func TestDelegateRouteDocs(t *testing.T) {
	check := func(name, body string) {
		for _, want := range []string{"--profile standard", "--profile full", "specify --harness for --plugin or --mcp"} {
			if !strings.Contains(strings.ReplaceAll(body, "`", ""), want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
	check("spawn", delegateSpawnCmd().Long)
	check("profiles", delegateProfilesCmd().Long)
	for _, path := range []string{"../../docs/design/delegate.md", "../../CHANGELOG.md"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		check(path, string(data))
	}
}

func TestRouteMissingHarness(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct{ profile, want string }{{"", "no worker is installed: codex, claude or agy"}, {"review", "no reviewer is installed: codex, claude or agy"}} {
		_, err := routeSpawn(&session.SpawnOptions{Profile: tc.profile}, "", nil, tc.profile != "")
		if err == nil || err.Error() != "delegate spawn: "+tc.want {
			t.Errorf("profile %q: %v", tc.profile, err)
		}
	}
}
