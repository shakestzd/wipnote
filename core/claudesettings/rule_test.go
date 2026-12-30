package claudesettings

import (
	"strings"
	"testing"
)

func TestParseRule(t *testing.T) {
	for text, want := range map[string][2]string{
		"Bash": {"Bash", ""}, " Bash ": {"Bash", ""}, "Bash()": {"Bash", ""}, "Bash(*)": {"Bash", "*"}, "Bash(:*)": {"Bash", ":*"},
		"Bash(git push *)": {"Bash", "git push *"}, "Bash(a (b) c)": {"Bash", "a (b) c"}, "mcp__a__*": {"mcp__a__*", ""}, "*": {"*", ""},
	} {
		got, err := ParseRule(text)
		if err != nil || got.Tool != want[0] || got.Arguments != want[1] {
			t.Errorf("%q: %+v %v", text, got, err)
		}
	}
	for text, want := range map[string]string{
		"Bash": "whole", "Bash()": "whole", "Bash(*)": "whole", "Read": "whole", "Read(*)": "", "Bash(:*)": "", "Bash(git *)": "",
		"Read(!sample.env)": "exception", "Edit( !a)": "exception", "Bash(! grep *)": "",
		"PowerShell(*)": "whole", "PowerShell(:*)": "", "PowerShell(! x)": "", "WebFetch(domain:*)": "whole", "WebFetch(domain:*.example.org)": "", "Edit(*)": "",
		"WebFetch(!x)": "", "Write(!x)": "", "Grep(!x)": "", "Cd(!x)": "", "mcp__a__b(!x)": "",
	} {
		if rule, err := ParseRule(text); err != nil || rule.whole() != (want == "whole") || rule.exception() != (want == "exception") {
			t.Errorf("%s: whole %t, exception %t, %v", text, rule.whole(), rule.exception(), err)
		}
	}
	for _, text := range []string{"", " ", "Read(", "Bash(CANARY", "Bash(CANARY) b", "Bash)", "(CANARY)", "Bash (CANARY)", "a CANARY", "CANARY[", "mcp__a__[(x)"} {
		if got, err := ParseRule(text); err == nil || strings.Contains(err.Error(), "CANARY") {
			t.Errorf("%q: %+v %v", text, got, err)
		}
	}
}
