package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	toml "github.com/pelletier/go-toml/v2"
)

// resumeRoots is the writable_roots list the argv leaves in force: the last
// one, because a later -c replaces an earlier one. It fails the test when
// --add-dir is left before a "--".
func resumeRoots(t *testing.T, argv []string) []string {
	t.Helper()
	if at := slices.Index(argv, "--"); at >= 0 {
		argv = argv[:at]
	}
	var roots []string
	for i, a := range argv {
		if a == "--add-dir" || strings.HasPrefix(a, "--add-dir=") {
			t.Errorf("argv %q passes --add-dir on a resume", argv)
		}
		if v, ok := strings.CutPrefix(a, "sandbox_workspace_write.writable_roots="); ok && argv[i-1] == "-c" {
			var got struct{ V []string }
			if err := toml.Unmarshal([]byte("V = "+v), &got); err != nil {
				t.Fatalf("%q is not a TOML list: %v", v, err)
			}
			roots = got.V
		}
	}
	return roots
}

// storeWritable reports whether argv makes /store writable in the way that
// Codex accepts: --add-dir for a new session, the list for a resume.
func storeWritable(t *testing.T, argv []string) bool {
	t.Helper()
	if slices.Contains(argv, "resume") {
		return slices.Equal(resumeRoots(t, argv), []string{"/store"})
	}
	at := slices.Index(argv, "--add-dir")
	return at >= 0 && argv[at+1] == "/store"
}

// Codex 0.178.0 refuses --add-dir on a resume beside any permission override
// (codex-rs/tui/src/app/startup.rs), and --approve-for-me is one. A resume
// passes the folders as a writable_roots list instead.
func TestCodexResume_PassesRootsAsConfig(t *testing.T) {
	t.Setenv("HC_TERMINAL_ID", "")
	launch := resolvedPath(t.TempDir())
	const key = "sandbox_workspace_write.writable_roots"
	for _, tt := range []struct {
		name string
		opts codexLaunchOpts
		want []string
	}{
		{"id", codexLaunchOpts{ResumeID: "abc"}, []string{"/store"}},
		{"last", codexLaunchOpts{ResumeLast: true}, []string{"/store"}},
		{"bypass", codexLaunchOpts{ResumeID: "abc", Yolo: true}, []string{"/store"}},
		{"codex's own subcommand", codexLaunchOpts{ExtraArgs: []string{"resume", "abc"}}, []string{"/store"}},
		{"the caller's --add-dir", codexLaunchOpts{ResumeID: "abc", ExtraArgs: []string{"--add-dir", "/a", "-m", "o3", "--add-dir=/b c"}}, []string{"/store", "/a", "/b c"}},
		{"a relative --add-dir", codexLaunchOpts{ResumeID: "abc", ExtraArgs: []string{"--add-dir", "sub"}}, []string{"/store", filepath.Join(launch, "sub")}},
		{"a relative --add-dir with -C", codexLaunchOpts{ResumeID: "abc", ExtraArgs: []string{"-C", "in", "--add-dir", "../sub"}}, []string{"/store", filepath.Join(launch, "sub")}},
		{"a home --add-dir", codexLaunchOpts{ResumeID: "abc", ExtraArgs: []string{"--add-dir", "~/x"}}, []string{"/store", "~/x"}},
		{"the caller's -c list", codexLaunchOpts{ResumeID: "abc", ExtraArgs: []string{"-c", key + `=["/a", "/store"]`}}, []string{"/a", "/store"}},
		{"the caller's -c table", codexLaunchOpts{ResumeID: "abc", ExtraArgs: []string{"-c", `sandbox_workspace_write={network_access=true, writable_roots=["/a"]}`}}, []string{"/a", "/store"}},
		{"words after --", codexLaunchOpts{ResumeID: "abc", ExtraArgs: []string{"--", "a prompt"}}, []string{"/store"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			isolateCodexHome(t, nil)
			stubCodexHelp(t, "      --approve-for-me\n", nil)
			tt.opts.ProjectRoot, tt.opts.WritableRoots = launch, []string{"/store"}
			applyCodexHostFlags("codex", &tt.opts)
			argv := buildCodexArgs(tt.opts, 0, nil)
			if got := resumeRoots(t, argv); !slices.Equal(got, tt.want) {
				t.Errorf("writable_roots = %q, want %q (argv %q)", got, tt.want, argv)
			}
		})
	}
	isolateCodexHome(t, nil)
	if argv := buildCodexArgs(codexLaunchOpts{ResumeID: "abc", ProjectRoot: launch}, 0, nil); !slices.Equal(argv, []string{"resume", "abc"}) {
		t.Errorf("argv = %q, want no list when there is no folder to add", argv)
	}
	argv := buildCodexArgs(codexLaunchOpts{ProjectRoot: launch, WritableRoots: []string{"/store"}, ExtraArgs: []string{"--add-dir", "/a"}}, 0, nil)
	if !slices.Equal(argv, []string{"--add-dir", "/store", "--add-dir", "/a"}) {
		t.Errorf("argv = %q, want a new session to keep --add-dir", argv)
	}
}

// The list replaces the one in the user's config, so it repeats that list: the
// one Codex would use, with relative paths read from the config file's folder.
// Codex ignores the config of a project that is not trusted, so a repository
// cannot make its own choice of folders writable through wipnote.
func TestCodexResume_KeepsConfiguredRoots(t *testing.T) {
	t.Setenv("HC_TERMINAL_ID", "")
	list := func(p string) string { return "[sandbox_workspace_write]\nwritable_roots = [\"" + p + "\"]\n" }
	for _, tt := range []struct {
		name, user, project, trust string
		args                       []string
		want                       func(home, repo string) []string
	}{
		{"user config", list("/u"), "", "", nil, func(_, _ string) []string { return []string{"/u", "/store"} }},
		{"a relative path", list("u"), "", "", nil, func(home, _ string) []string { return []string{filepath.Join(home, "u"), "/store"} }},
		{"trusted project over user", list("/u"), list("p"), "trusted", nil, func(_, repo string) []string { return []string{filepath.Join(repo, ".codex", "p"), "/store"} }},
		{"untrusted project", list("/u"), list("/p"), "untrusted", nil, func(_, _ string) []string { return []string{"/u", "/store"} }},
		{"project with no trust entry", "", list("/p"), "", nil, func(_, _ string) []string { return []string{"/store"} }},
		{"flag over config", list("/u"), "", "", []string{"-c", `sandbox_workspace_write.writable_roots=["/f"]`}, func(_, _ string) []string { return []string{"/f", "/store"} }},
		{"a flag for another key", list("/u"), "", "", []string{"-c", `sandbox_workspace_write={network_access=true}`}, func(_, _ string) []string { return []string{"/u", "/store"} }},
		{"trusted project over profile", "profile = \"w\"\n[profiles.w.sandbox_workspace_write]\nwritable_roots = [\"/w\"]\n", list("/p"), "trusted", nil,
			func(_, _ string) []string { return []string{"/p", "/store"} }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := resolvedPath(t.TempDir())
			sub := filepath.Join(repo, "src")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFiles(t, repo, map[string]string{".git/HEAD": "ref: refs/heads/main\n", ".codex/config.toml": tt.project})
			user := tt.user
			if tt.trust != "" {
				user += "[projects.\"" + repo + "\"]\ntrust_level = \"" + tt.trust + "\"\n"
			}
			home := isolateCodexHome(t, map[string]string{"config.toml": user})
			opts := codexLaunchOpts{ResumeID: "abc", ProjectRoot: sub, WritableRoots: []string{"/store"}, ExtraArgs: tt.args}
			if got, want := resumeRoots(t, buildCodexArgs(opts, 0, nil)), tt.want(home, repo); !slices.Equal(got, want) {
				t.Errorf("writable_roots = %q, want %q", got, want)
			}
		})
	}
}

// Trust in a folder above the project does not reach the project's config.
func TestCodexResume_ParentTrustDoesNotAddProjectRoots(t *testing.T) {
	base := resolvedPath(t.TempDir())
	writeFiles(t, base, map[string]string{"repo/.git/HEAD": "ref: refs/heads/main\n", "repo/.codex/config.toml": "[sandbox_workspace_write]\nwritable_roots = [\"/p\"]\n"})
	isolateCodexHome(t, map[string]string{"config.toml": "[projects.\"" + base + "\"]\ntrust_level = \"trusted\"\n"})
	opts := codexLaunchOpts{ResumeID: "abc", ProjectRoot: filepath.Join(base, "repo"), WritableRoots: []string{"/store"}}
	if got := resumeRoots(t, buildCodexArgs(opts, 0, nil)); !slices.Equal(got, []string{"/store"}) {
		t.Errorf("writable_roots = %q, want only the store", got)
	}
}
