package propen

import (
	"strings"
	"testing"
)

func TestReadVerdict(t *testing.T) {
	const pass = "\nVERDICT: merge\nBLOCKING FINDINGS: 0"
	for name, tc := range map[string]struct {
		answer string
		want   string // the verdict, or "" for none
		pass   bool
	}{
		"merge":                     {"1. **Verdict**: merge, it is small.\n[not blocking] a.go:3 a typo\n" + pass + "\n", "merge", true},
		"merge with nothing above":  {"VERDICT: merge\nBLOCKING FINDINGS: 0", "merge", true},
		"windows line ends":         {"fine\r\nVERDICT: merge\r\nBLOCKING FINDINGS: 0\r\n", "merge", true},
		"merge after changes":       {"[blocking] a\n[Blocking] b\nVERDICT: merge after changes\nBLOCKING FINDINGS: 2", "merge after changes", false},
		"changes that do not block": {"[not blocking] a\nVERDICT: merge after changes\nBLOCKING FINDINGS: 0", "merge after changes", false},
		"shrink":                    {"VERDICT: shrink\nBLOCKING FINDINGS: 0", "shrink", false},
		"do not merge":              {"### Verdict\n\n**Do not merge.** No caller.\nVERDICT: do not merge\nBLOCKING FINDINGS: 0", "do not merge", false},

		"empty":                           {"", "", false},
		"one line":                        {"VERDICT: merge", "", false},
		"no count":                        {"fine\nVERDICT: merge", "", false},
		"text after the lines":            {"fine" + pass + "\nGood work.", "", false},
		"lines the other way round":       {"BLOCKING FINDINGS: 0\nVERDICT: merge", "", false},
		"another word":                    {"VERDICT: approve\nBLOCKING FINDINGS: 0", "", false},
		"in markup":                       {"**VERDICT: merge**\nBLOCKING FINDINGS: 0", "", false},
		"a hedge":                         {"VERDICT: merge, I think\nBLOCKING FINDINGS: 0", "", false},
		"the old form":                    {"fine\nREADY", "", false},
		"a finding that is not counted":   {"[blocking] a.go:3 loses data" + pass, "", false},
		"a count with no finding":         {"fine\nVERDICT: do not merge\nBLOCKING FINDINGS: 1", "", false},
		"merge with a counted finding":    {"[blocking] a.go:3\nVERDICT: merge\nBLOCKING FINDINGS: 1", "", false},
		"a finding in another form":       {"1) BLOCKER a.go:3 loses data" + pass, "", false},
		"marked in a table":               {"| a.go:3 | Blocking: yes |" + pass, "", false},
		"the report says another verdict": {"1. **Verdict**: do not merge, it loses data." + pass, "", false},
		"a second verdict above":          {"VERDICT: merge after changes\nBLOCKING FINDINGS: 0" + pass, "", false},
	} {
		v, err := ReadVerdict(tc.answer)
		if v.Result != tc.want || (err == nil) != (tc.want != "") || (err == nil && v.Pass()) != tc.pass {
			t.Errorf("%s: %+v (%v), want %q pass %v", name, v, err, tc.want, tc.pass)
		}
		if err != nil && !strings.HasPrefix(err.Error(), "no verdict") {
			t.Errorf("%s: err %v", name, err)
		}
	}
}
