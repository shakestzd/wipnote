package session

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// flagValue is the word after flag in argv, or "".
func flagValue(argv []string, flag string) string {
	for i, a := range argv {
		if a == flag && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}

// The review profile is read-only (feat-8f910039): a Claude worker has no
// edit, write or notebook tool, even when --tool asks for one.
func TestReviewProfile_NoWriteTools(t *testing.T) {
	o := SpawnOptions{Harness: HarnessClaude, Profile: "review", Tools: []string{"Edit", "NotebookEdit"}}
	if err := harnessFlags(ctxBG, &o); err != nil {
		t.Fatal(err)
	}
	tools := strings.Split(flagValue(o.Flags, "--tools"), ",")
	for _, banned := range []string{"Bash", "Edit", "Write", "NotebookEdit"} {
		for _, got := range tools {
			if got == banned {
				t.Errorf("--tools %v still has %s", tools, banned)
			}
		}
	}
	if len(tools) == 0 || tools[0] == "" {
		t.Fatalf("review worker has no tools at all: %v", o.Flags)
	}
	if got, want := flagValue(o.Flags, "--disallowedTools"), "Bash,Edit,Write,NotebookEdit"; got != want {
		t.Errorf("--disallowedTools = %q, want %q", got, want)
	}
}

// A Codex review worker runs in the read-only sandbox.
func TestReviewProfile_CodexReadOnly(t *testing.T) {
	o := SpawnOptions{Harness: HarnessCodex, Profile: "review"}
	if err := harnessFlags(ctxBG, &o); err != nil {
		t.Fatal(err)
	}
	if want := []string{"--sandbox", "read-only"}; !reflect.DeepEqual(o.Flags, want) {
		t.Errorf("codex review flags = %q, want %q", o.Flags, want)
	}
}

// bug-9f3b580f: a review worker must not hold a shell or take a flag that
// widens its tools, because Bash can write any file.
func TestReviewProfile_RefusesWideningFlags(t *testing.T) {
	claude := [][]string{
		{"--tools", "Bash,Read"}, {"--tools=Bash"}, {"--allowedTools", "Bash"},
		{"--disallowedTools", "Edit"}, {"--permission-mode", "bypassPermissions"},
		{"--dangerously-skip-permissions"},
	}
	for _, extra := range claude {
		o := SpawnOptions{Harness: HarnessClaude, Profile: "review", Extra: extra}
		if err := harnessFlags(ctxBG, &o); !errors.Is(err, ErrBadSetup) || !strings.Contains(err.Error(), "review") {
			t.Errorf("claude %q: err = %v, want ErrBadSetup naming review", extra, err)
		}
	}
	for _, extra := range [][]string{{"--sandbox", "danger-full-access"}, {"-s", "workspace-write"}, {"--sandbox=workspace-write"}} {
		o := SpawnOptions{Harness: HarnessCodex, Profile: "review", Extra: extra}
		if err := harnessFlags(ctxBG, &o); !errors.Is(err, ErrBadSetup) || !strings.Contains(err.Error(), "review") {
			t.Errorf("codex %q: err = %v, want ErrBadSetup naming review", extra, err)
		}
	}
	// Other profiles still take these flags.
	o := SpawnOptions{Harness: HarnessClaude, Profile: "standard", Extra: []string{"--tools", "Bash"}}
	if err := harnessFlags(ctxBG, &o); err != nil {
		t.Errorf("standard profile refused --tools: %v", err)
	}
}

func TestReviewProfile_UserOverrideKeepsExclusions(t *testing.T) {
	for _, tt := range []struct {
		name            string
		profile         Profile
		tools, excluded string
	}{
		{"model only", Profile{Model: "opus"}, "Read,Grep,Glob", "Bash,Edit,Write,NotebookEdit"},
		{"extra exclusions", Profile{Model: "opus", Tools: []string{"NotebookEdit"}, Disallowed: []string{"Edit", "Glob"}}, "Read,Grep", "Bash,Edit,Write,NotebookEdit,Glob"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := SpawnOptions{Harness: HarnessClaude, Profile: "review", Config: ClaudeConfig{Profiles: map[string]Profile{"review": tt.profile}}}
			if err := harnessFlags(ctxBG, &o); err != nil {
				t.Fatal(err)
			}
			for flag, want := range map[string]string{"--model": "opus", "--tools": tt.tools, "--disallowedTools": tt.excluded} {
				if got := flagValue(o.Flags, flag); got != want {
					t.Errorf("%s = %q, want %q", flag, got, want)
				}
			}
		})
	}
}
