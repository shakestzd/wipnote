package hooks

import (
	"fmt"
	"testing"
)

// Each case lists the commands the shell would run, as words and the files
// their redirects write.
func TestParseShellCommands(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"quotes and escapes", `git commit -m "a \"b\"; c" 'd e' f\ g`, `[{["git" "commit" "-m" "a \"b\"; c" "d e" "f g"] []}]`},
		{"operators", "a && b || c; d | e & f\ng", `[{["a"] []} {["b"] []} {["c"] []} {["d"] []} {["e"] []} {["f"] []} {["g"] []}]`},
		{"continuation", "git add \\\n  x", `[{["git" "add" "x"] []}]`},
		{"comment", "# don't; stop\nls a#b", `[{["ls" "a#b"] []}]`},
		{"redirects, a descriptor listed like a file", "echo a >b 2>>c 2>&1 <d", `[{["echo" "a"] ["b" "c" "1"]}]`},
		{"quoted heredoc", "cat <<'E' >n\nit's $(rm x)\nE\nls", `[{["cat"] ["n"]} {["ls"] []}]`},
		{"group", "(cd x; ls) >o", `[{["cd" "x"] []} {["ls"] []} {[] ["o"]}]`},
		{"substitution", "echo $(rm x)", `[{["rm" "x"] []} {["echo" "$()"] []}]`},
		{"arithmetic", "echo $((1<<n))\nls", `[{["echo" "$()"] []} {["ls"] []}]`},
		{"array assignment", "args=(rm .wipnote/x)", `[{["args="] []}]`},
		{"array append assignment", "cmd+=(git add .wipnote/x)", `[{["cmd+="] []}]`},
		{"array substitution", "args=($(rm .wipnote/x))", `[{["rm" ".wipnote/x"] []} {["args=$()"] []}]`},
		{"array comment", "args=(\n  # don't\n  x\n)\ngit add .wipnote/", `[{["args="] []} {["git" "add" ".wipnote/"] []}]`},
		{"array process substitution", "args=(<(rm .wipnote/x))", `[{["rm" ".wipnote/x"] []} {["args=$()"] []}]`},
		{"array after a heredoc with an apostrophe", "cat <<'E'\ndon't (\nE\nargs=(\nrm .wipnote/x)", `[{["cat"] []} {["args="] []}]`},
		{"array with an escaped ANSI quote", "args=(\n$'it\\'s'\nrm .wipnote/x)", `[{["args="] []}]`},
		{"array with an escaped dollar before a quote", `args=(rm .wipnote/x \$'x\')`, `[{["args="] []}]`},
		{"array with a parenthesis in an expansion", "args=(${x:-)} rm .wipnote/x)", `[{["args="] []}]`},
		{"array with a pattern group", "args=(*.@(a|b) rm .wipnote/x)\nls", `[{["args="] []} {["ls"] []}]`},
		{"command after an array", `args=($'it\'s' "a)"); rm .wipnote/x`, `[{["args="] []} {["rm" ".wipnote/x"] []}]`},
		{"nested unclosed arrays", "a=(b=(\nrm .wipnote/x", `[{["a="] []} {["b="] []} {["rm" ".wipnote/x"] []}]`},
		{"unclosed array", "args=(\nrm .wipnote/x", `[{["args="] []} {["rm" ".wipnote/x"] []}]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			type written struct{ words, writes []string }
			var cmds []written
			for _, cmd := range parseShellCommands(c.src) {
				cmds = append(cmds, written{cmd.words, cmd.writes})
			}
			if got := fmt.Sprintf("%q", cmds); got != c.want {
				t.Errorf("parseShellCommands(%q)\n got %s\nwant %s", c.src, got, c.want)
			}
		})
	}
}

func TestResolveShellCommand(t *testing.T) {
	cases := []struct{ src, want string }{
		{"A=1 B=2 git add x", `git ["add" "x"]`},
		{"env -u A B=1 /usr/bin/git add x", `git ["add" "x"]`},
		{"if ! sudo -u me rm x", `rm ["x"]`},
		{"A=1", ` []`},
	}
	for _, c := range cases {
		name, args := resolveShellCommand(parseShellCommands(c.src)[0].words)
		if got := fmt.Sprintf("%s %q", name, args); got != c.want {
			t.Errorf("resolveShellCommand(%q) = %s, want %s", c.src, got, c.want)
		}
	}
}
