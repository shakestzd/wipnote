package session

import (
	"slices"
	"strings"
	"testing"
)

// The container boot puts its own flags behind the same "--": a second one
// would turn its --sandbox into prompt text.
func TestContainerArgv_CodexUpdateCheck(t *testing.T) {
	for _, tt := range []struct{ flags, want []string }{
		{[]string{"--model", "o3"}, []string{"-c", "check_for_update_on_startup=false", "--sandbox", "danger-full-access", "the brief", "--model", "o3"}},
		{[]string{"-c", "check_for_update_on_startup=true"}, []string{"--sandbox", "danger-full-access", "the brief", "-c", "check_for_update_on_startup=true"}},
	} {
		want := append([]string{"wipnote", "codex", "--in-place", "--"}, tt.want...)
		if got := containerArgv(Info{Harness: HarnessCodex, Flags: tt.flags}, "the brief"); !slices.Equal(got, want) {
			t.Errorf("argv = %q, want %q", got, want)
		}
	}
}

// Codex asks about an update before the first prompt. Nobody watches a
// worker's pane, so boot turns the check off unless the caller set the key
// (bug-784a3444).
func TestBootArgv_CodexUpdateCheck(t *testing.T) {
	const off = "check_for_update_on_startup=false"
	for _, tt := range []struct {
		name string
		info Info
		want bool
	}{
		{"spawn", Info{Harness: HarnessCodex}, true},
		{"resume with flags", Info{Harness: HarnessCodex, ResumeSession: "s1", Flags: []string{"--model", "o3"}}, true},
		{"the caller set the key", Info{Harness: HarnessCodex, Flags: []string{"-c", "check_for_update_on_startup=true"}}, false},
		{"the caller set the key, long form", Info{Harness: HarnessCodex, Flags: []string{"--config=check_for_update_on_startup=true"}}, false},
		{"claude", Info{Harness: HarnessClaude}, false},
		{"agy", Info{Harness: HarnessAntigravity}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.info.Name = "w1"
			argv := BootArgv("wipnote", tt.info, "the brief")
			at := slices.Index(argv, off)
			if got := at > 0 && argv[at-1] == "-c" && slices.Index(argv, "--") < at; got != tt.want {
				t.Errorf("update check off = %v, want %v (argv %q)", got, tt.want, argv)
			}
			if !tt.want && strings.Contains(strings.Join(argv, " "), off) {
				t.Errorf("argv = %q, want no %s", argv, off)
			}
		})
	}
}
