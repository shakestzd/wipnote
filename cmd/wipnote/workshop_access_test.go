package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// Claude Code loads skills, commands and subagents from a folder passed with
// --add-dir, and a session may write the workshop. The settings entry grants
// file access and loads none of them.
func TestWorkshopAccess_ClaudeGetsFilesOnly(t *testing.T) {
	const access = `"permissions":{"additionalDirectories":["/ws"]}`
	for name, c := range map[string]struct {
		cfg   string
		env   func(string) string
		extra []string
		want  string
	}{
		"no config":        {`{}`, noEnv, nil, `{` + access + `}`},
		"beside startup":   {startupCfg, noEnv, nil, strings.Replace(startupSettings, `"skill`, access+`,"skill`, 1)},
		"full startup":     {startupCfg, envWith(fullStartupEnv), nil, `{` + access + `}`},
		"before a prompt":  {`{}`, noEnv, []string{"do it"}, `{` + access + `}`},
		"unreadable value": {`{"launch":{"claude":{"startup":null}}}`, noEnv, nil, `{` + access + `}`},
	} {
		got := withStartupLoad(c.extra, c.env, writeCfg(t, c.cfg), &bytes.Buffer{}, "/ws")
		at := slices.Index(got, "--settings")
		if at < 0 || got[at+1] != c.want {
			t.Errorf("%s: args %q, want --settings %s", name, got, c.want)
		}
		if strings.Contains(strings.Join(got, " "), "--add-dir") {
			t.Errorf("%s: the workshop was passed with --add-dir: %q", name, got)
		}
	}
	own := []string{"--settings", "{}"}
	if got := withStartupLoad(own, noEnv, writeCfg(t, `{}`), &bytes.Buffer{}, "/ws"); !slices.Equal(got, own) {
		t.Errorf("a caller's own settings changed: %q", got)
	}
}

// The workshop never decides the Codex sandbox. It joins the writable folders
// of a session that can already write, new or resumed.
func TestWorkshopAccess_CodexWritableRoot(t *testing.T) {
	t.Setenv("HC_TERMINAL_ID", "")
	stubCodexHelp(t, "an older Codex with no approval preset", nil)
	project := t.TempDir()
	writable := map[string]string{"config.toml": `sandbox_mode = "workspace-write"`}
	for _, tt := range []struct {
		name  string
		opts  codexLaunchOpts
		roots []string
		home  map[string]string
		want  string // "" for no writable folder and no sandbox flag
	}{
		{"store and workshop", codexLaunchOpts{}, []string{"/store"}, nil, "--sandbox workspace-write --add-dir /store --add-dir /ws"},
		{"resume", codexLaunchOpts{ResumeID: "abc"}, []string{"/store"}, nil, `resume abc -c sandbox_workspace_write.writable_roots=["/store", "/ws"]`},
		{"resume last", codexLaunchOpts{ResumeLast: true}, []string{"/store"}, nil, `resume --last -c sandbox_workspace_write.writable_roots=["/store", "/ws"]`},
		{"store in the repo, user writes", codexLaunchOpts{}, nil, writable, "--add-dir /ws"},
		{"store in the repo, no choice", codexLaunchOpts{}, nil, nil, ""},
		{"read-only", codexLaunchOpts{}, []string{"/store"}, map[string]string{"config.toml": `sandbox_mode = "read-only"`}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			isolateCodexHome(t, tt.home)
			opts := tt.opts
			opts.ProjectRoot, opts.WritableRoots, opts.WorkshopDir = project, tt.roots, "/ws"
			applyCodexHostFlags("codex", &opts)
			got := strings.Join(buildCodexArgs(opts, 0, nil), " ")
			if !strings.Contains(got, tt.want) || (tt.want == "" && (strings.Contains(got, "/ws") || strings.Contains(got, "--sandbox"))) {
				t.Errorf("argv = %q, want %q", got, tt.want)
			}
		})
	}
}
