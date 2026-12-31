package config

import (
	"os"
	"testing"
)

// Between a preview and the yes, another program can write the file.
func TestAWriteNamesThePreviewItIsFor(t *testing.T) {
	c, _ := newHistory(t)
	rule := fixture(t, c.home.given, ".claude/rules/a.md", "one\n")
	state := fixture(t, c.home.given, ".claude.json", `{"numStartups":1,"mcpServers":{"a":{"command":"x"}}}`)
	for _, tc := range []struct {
		edit    Edit
		outside string
		refused bool
	}{
		{Edit{Verb: "replace", Path: rule, Value: "two\n"}, "three\n", true},
		{Edit{Verb: "delete", Path: rule}, "four\n", true},
		{Edit{Verb: "unset", Path: state, Key: "mcpServers.a"}, `{"numStartups":2,"mcpServers":{"a":{"type":"http"}}}`, true},
		{Edit{Verb: "add", Path: state, Key: "mcpServers.a.args", Value: `"b"`}, `{"numStartups":3,"mcpServers":{"a":{"type":"http"}}}`, false},
	} {
		tc.edit.Act = Act{DryRun: true}
		seen, err := c.Write(tc.edit)
		if err != nil || seen.Preview == "" {
			t.Fatalf("%+v: preview %q, err %v", tc.edit, seen.Preview, err)
		}
		if err := os.WriteFile(tc.edit.Path, []byte(tc.outside), 0o600); err != nil {
			t.Fatal(err)
		}
		tc.edit.Act = Act{Preview: seen.Preview}
		_, err = c.Write(tc.edit)
		if refused := err != nil; refused != tc.refused || refused && readFile(t, tc.edit.Path) != tc.outside {
			t.Errorf("%+v: err %v, file %s", tc.edit, err, readFile(t, tc.edit.Path))
		}
	}
}
