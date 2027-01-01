package target

import (
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
)

func stepsOf(t *testing.T, name string, d definition.Definition) string {
	t.Helper()
	for _, target := range Targets {
		if target.Name == name {
			return strings.Join(target.Steps(d), "\n")
		}
	}
	t.Fatalf("no target %q", name)
	return ""
}

// inOrder fails unless text holds the parts one after the other.
func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	rest := text
	for _, part := range parts {
		_, after, found := strings.Cut(rest, part)
		if !found {
			t.Fatalf("missing %q, or out of order, in:\n%s", part, text)
		}
		rest = after
	}
}

func sample() definition.Definition {
	return definition.Definition{
		Name: "app", Network: definition.NetworkLimited, Hosts: []string{"npm.acme.dev"},
		Variables: map[string]string{"MODE": "test"},
		Checks:    []definition.Command{{Name: "go", Dir: "core", Run: "go version"}, {Name: "wipnote", Run: "wipnote version"}},
	}
}

func TestClaudeSteps(t *testing.T) {
	inOrder(t, stepsOf(t, "Claude", sample()), "wipnote cloud env export", "Settings > Code > Cloud environments > Add", "https://claude.ai/code", "app", "Repositories",
		"Network access", "Limited", "Allow package managers", "Allowed domains", "npm.acme.dev",
		"Setup script", "Choose file", SetupFile, "Environment variables", VariablesFile, "MODE=test", "Add environment",
		"/var/tmp/wipnote-cloud-setup.txt", "(cd core && go version)", "wipnote version")
}

func TestCodexSteps(t *testing.T) {
	inOrder(t, stepsOf(t, "Codex", sample()), "wipnote cloud env export", "Settings > Codex Cloud > Environments", "Create environment", "https://chatgpt.com/settings/codex-cloud",
		"search", "Get started", "Allow unrestricted internet access", "Allow package manager domains",
		"Additional allowed domains", "npm.acme.dev", "Environment variables", VariablesFile, "MODE=test",
		"Install script", SetupFile, "Publish",
		"/var/tmp/wipnote-cloud-setup.txt", "(cd core && go version)")
}

func TestStepsFollowTheNetworkLevel(t *testing.T) {
	d := sample()
	for _, tc := range []struct{ level, claude, codex string }{
		{definition.NetworkFull, "select Full", "turn on Allow unrestricted internet access"},
		{definition.NetworkNone, "select None", "turn off Allow package manager domains"},
	} {
		d.Network = tc.level
		for name, want := range map[string]string{"Claude": tc.claude, "Codex": tc.codex} {
			if got := stepsOf(t, name, d); !strings.Contains(got, want) || strings.Contains(got, "npm.acme.dev") {
				t.Errorf("%s, %s: want %q and no host list in:\n%s", tc.level, name, want, got)
			}
		}
	}
}

func TestStepsLeaveOutWhatTheDefinitionLacks(t *testing.T) {
	d := definition.Definition{Name: "app", Network: definition.NetworkLimited}
	for _, name := range []string{"Claude", "Codex"} {
		if got := stepsOf(t, name, d); strings.Contains(got, VariablesFile) || strings.Contains(got, "llowed domains") {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

func TestCloudCodexPublish(t *testing.T) {
	got := stepsOf(t, "Codex", sample())
	if strings.Contains(got, "for a name") {
		t.Error(got)
	}
	inOrder(t, got, ".env", "setup conversation", "Install script", "Publish", "new tasks")
}

func TestCloudShowHandoffs(t *testing.T) {
	for _, kind := range Targets {
		got := stepsOf(t, kind.Name, sample())
		if strings.Contains(got, "#!/usr/bin/env bash") {
			t.Errorf("%s embeds the script", kind.Name)
		}
		for _, part := range []string{"wipnote cloud env export", "wipnote-cloud-setup.sh", "Every step in the report must say rc=0", "MODE=test", "cat /var/tmp/wipnote-cloud-setup.txt", "(cd core && go version)"} {
			if !strings.Contains(got, part) {
				t.Errorf("%s missing %q", kind.Name, part)
			}
		}
	}
}

func TestCloudShortDirections(t *testing.T) {
	for _, kind := range Targets {
		for _, step := range kind.Directions(sample()) {
			line, _, _ := strings.Cut(step.Sentence, "\n")
			if strings.Contains(line, ". ") || len(strings.Fields(line)) > 20 {
				t.Errorf("%s: %s", kind.Name, line)
			}
		}
	}
}
