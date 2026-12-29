package hooks

import (
	"reflect"
	"testing"
)

func TestShellCalls(t *testing.T) {
	call := func(tool, sub, dir string, operands []string, options ...shellOption) shellCall {
		return shellCall{tool: tool, sub: sub, dir: dir, operands: operands, options: options}
	}
	cases := []struct {
		cmd  string
		want []shellCall
	}{
		{"echo -C", nil},
		{"git -C", nil},
		{"cd sub && git -C ../b -c a.b=c status", []shellCall{call("git", "status", "/r/b", nil)}},
		{"git commit -am 'a b' -- x", []shellCall{call("git", "commit", "/r", []string{"x"}, shellOption{"-a", ""}, shellOption{"-m", "a b"})}},
		{`git commit -m"a" --file=f`, []shellCall{call("git", "commit", "/r", nil, shellOption{"-m", "a"}, shellOption{"--file", "f"})}},
		{`git commit -m "--file=f"`, []shellCall{call("git", "commit", "/r", nil, shellOption{"-m", "--file=f"})}},
		{"gh -R o/r pr review 4 -a -b ok", []shellCall{call("gh", "pr review", "/r", []string{"4"}, shellOption{"-R", "o/r"}, shellOption{"-a", ""}, shellOption{"-b", "ok"})}},
		{"git commit -m ok 2>/dev/null > out &", []shellCall{call("git", "commit", "/r", nil, shellOption{"-m", "ok"})}},
		{"gh pr -R o/r create --title x", []shellCall{call("gh", "pr create", "/r", nil, shellOption{"-R", "o/r"}, shellOption{"--title", "x"})}},
		{"bash -c 'git status' && sudo -u me git fetch", []shellCall{call("git", "status", "/r", nil), call("git", "fetch", "/r", nil)}},
		{"# it's old \\\ngit status", []shellCall{call("git", "status", "/r", nil)}},
	}
	for _, c := range cases {
		got := shellCalls(c.cmd, "/r")
		for i := range got {
			got[i].sources, got[i].texts, got[i].globals = nil, nil, nil
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.cmd, got, c.want)
		}
	}
}
