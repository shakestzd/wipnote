package config

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// ruleForms has a row for each form of a rule on the permissions page of Claude
// Code (https://code.claude.com/docs/en/permissions), in the order of the page,
// and what why says about tool when the rule is in the deny, ask or allow list:
//
//	an effect  of the only match
//	-          the rule does not count for the tool
//	malformed  an error with the file, the list and the position
var ruleForms = []struct{ rule, tool, deny, ask, allow string }{
	// Manage permissions
	{"Bash", "Bash", "denies every use", "asks", "allows"},
	{"Bash(rm *)", "Bash", "denies some uses", "asks", "allows"},
	{"EndConversation", "EndConversation", "denies some uses", "-", "allows"},
	// Match all uses of a tool
	{"WebFetch", "WebFetch", "denies every use", "asks", "allows"},
	{"Read", "Read", "denies every use", "asks", "allows"},
	{"Read", "Agent", "-", "-", "-"},
	{"Bash(*)", "Bash", "denies every use", "asks", "allows"},
	{"Bash(**)", "Bash", "denies every use", "asks", "allows"},
	{"Stop Task", "TaskStop", "-", "-", "-"}, // a label matches nothing
	{"Edit(*)", "Edit", "denies some uses", "asks", "allows"},
	{"Write(*)", "Write", "denies some uses", "asks", "allows"},
	{"NotebookEdit(*)", "NotebookEdit", "denies some uses", "asks", "allows"},
	{"Read(*)", "Read", "denies some uses", "asks", "allows"},
	// Use specifiers
	{"Bash(npm run build)", "Bash", "denies some uses", "asks", "allows"},
	{"Read(./.env)", "Read", "denies some uses", "asks", "allows"},
	{"WebFetch(domain:example.com)", "WebFetch", "denies some uses", "asks", "allows"},
	// Match by input parameter
	{"Agent(model:opus)", "Agent", "denies some uses", "asks", "allows"},
	{"Agent(isolation:*)", "Agent", "denies some uses", "asks", "allows"},
	{"Agent(model : opus)", "Agent", "denies some uses", "asks", "allows"},
	{"Bash(run_in_background:true)", "Bash", "denies some uses", "asks", "allows"},
	{"Skill(skill:deploy)", "Skill", "denies some uses", "asks", "allows"},
	{"Bash(command:rm *)", "Bash", "-", "-", "allows"},
	{"Bash(command : rm *)", "Bash", "-", "-", "allows"},
	{"PowerShell(command:rm *)", "PowerShell", "-", "-", "allows"},
	{"Read(file_path:a)", "Read", "-", "-", "allows"},
	{"Edit(file_path:a)", "Edit", "-", "-", "allows"},
	{"Write(file_path:a)", "Write", "-", "-", "-"},
	{"Grep(path:a)", "Grep", "-", "-", "-"},
	{"Glob(path:a)", "Glob", "-", "-", "-"},
	{"NotebookEdit(notebook_path:a)", "NotebookEdit", "-", "-", "-"},
	{"WebFetch(url:a)", "WebFetch", "-", "-", "allows"},
	// Match a parameter on an MCP tool
	{"mcp__github__create(repo:acme*)", "mcp__github__create", "denies some uses", "asks", "-"},
	{"mcp__github__create(repo:acme*)", "mcp__github__create__x", "-", "-", "-"},
	{"mcp__github(repo:x)", "mcp__github__create", "-", "-", "-"},
	{"mcp__github__*(repo:x)", "mcp__github__create", "-", "-", "-"},
	{"mcp__github__create(x)", "mcp__github__create", "-", "-", "-"},
	// Wildcard patterns
	{"Bash(* --version)", "Bash", "denies some uses", "asks", "allows"},
	{"Bash(ls*)", "Bash", "denies some uses", "asks", "allows"},
	{"Bash(ls:*)", "Bash", "denies some uses", "asks", "allows"},
	{"Bash(command:*)", "Bash", "denies some uses", "asks", "allows"}, // the same as Bash(command *)
	{"Bash(git:* push)", "Bash", "denies some uses", "asks", "allows"},
	// Tool name wildcards
	{"*", "Bash", "denies every use", "asks", "-"},
	{"*", "mcp__github__create", "denies every use", "asks", "-"},
	{"*", "EndConversation", "denies some uses", "-", "-"},
	{"B*", "Bash", "denies every use", "asks", "-"},
	{"B*", "Read", "-", "-", "-"},
	{"mcp__*", "mcp__github__create", "denies every use", "asks", "-"},
	{"mcp__*", "Bash", "-", "-", "-"},
	{"mcp__git*__create", "mcp__github__create", "denies every use", "asks", "-"},
	{"mcp__puppeteer__*", "mcp__puppeteer__go", "denies every use", "asks", "allows"},
	{"mcp__github__get_*", "mcp__github__get_x", "denies every use", "asks", "allows"},
	{"mcp__github__get_*", "mcp__github__put_x", "-", "-", "-"},
	{"Bash[", "Bash", "malformed", "malformed", "malformed"},
	{"mcp__github__[", "Bash", "malformed", "malformed", "malformed"},
	// PowerShell
	{"PowerShell", "PowerShell", "denies every use", "asks", "allows"},
	{"PowerShell(*)", "PowerShell", "denies every use", "asks", "allows"},
	{"PowerShell(Remove-Item *)", "PowerShell", "denies some uses", "asks", "allows"},
	// Read and Edit
	{"mcp__*__read_file", "mcp__disk__read_file", "denies every use", "asks", "-"},
	{"ReadMcpResourceTool", "ReadMcpResourceTool", "denies every use", "asks", "allows"},
	{"Write(docs/**)", "Write", "-", "-", "-"},
	{"NotebookEdit(docs/**)", "NotebookEdit", "-", "-", "-"},
	{"MultiEdit(docs/**)", "MultiEdit", "-", "-", "-"},
	{"Glob(docs/**)", "Glob", "-", "-", "-"},
	{"Grep(docs/**)", "Grep", "-", "-", "-"},
	{"mcp__search__lookup(q:private)", "mcp__search__lookup", "denies some uses", "asks", "-"},
	{"mcp__search__lookup(q:/docs/*)", "mcp__search__lookup", "denies some uses", "asks", "-"},
	{"mcp__search__lookup(q: /docs/*)", "mcp__search__lookup", "denies some uses", "asks", "-"},
	{"Grep(C:\\docs)", "Grep", "-", "-", "-"},
	{"Grep(C:/docs/**)", "Grep", "-", "-", "-"},        // a drive is no parameter
	{"Grep(./docs:archive/**)", "Grep", "-", "-", "-"}, // nor is a path
	{"Grep(*)", "Grep", "denies some uses", "asks", "allows"},
	{"Grep(output_mode:content)", "Grep", "denies some uses", "asks", "-"},
	{"Read(//etc/**)", "Read", "denies some uses", "asks", "allows"},
	{"Read(~/.zshrc)", "Read", "denies some uses", "asks", "allows"},
	{"Edit(/src/**)", "Edit", "denies some uses", "asks", "allows"},
	{"Edit(./Finance (2024)/**)", "Edit", "denies some uses", "asks", "allows"},
	{"Read(!sample.env)", "Read", "exempts paths", "exempts paths", "allows"},
	{"Edit(!sample.env)", "Edit", "exempts paths", "exempts paths", "allows"},
	{"Write(!sample.env)", "Write", "-", "-", "-"},
	{"Bash(! grep *)", "Bash", "denies some uses", "asks", "allows"},
	// A rule that covers a tool without its name: why names it for its own tool
	{"Edit(docs/**)", "Write", "-", "-", "-"},
	{"Read(docs/**)", "Grep", "-", "-", "-"},
	{"WebFetch(domain:claude.ai)", "Artifact", "-", "-", "-"},
	{"Bash", "mcp__workspace__bash", "-", "-", "-"},
	// WebFetch
	{"WebFetch(domain:*.example.com)", "WebFetch", "denies some uses", "asks", "allows"},
	{"WebFetch(domain:*)", "WebFetch", "denies every use", "asks", "allows"},
	// MCP
	{"mcp__puppeteer", "mcp__puppeteer__go", "denies every use", "asks", "allows"},
	{"mcp__puppeteer", "mcp__puppeteers__go", "-", "-", "-"},
	{"mcp__puppeteer__go", "mcp__puppeteer__go", "denies every use", "asks", "allows"},
	{"mcp__my_server__*", "mcp__my_server__go", "denies every use", "asks", "allows"},
	{"mcp__plugin_my-plugin_db__*", "mcp__plugin_my-plugin_db__go", "denies every use", "asks", "allows"},
	{"mcp__reports__v2__*", "mcp__reports__v2__get", "denies every use", "asks", "allows"},
	{"mcp__reports__v2", "mcp__reports__v2__get", "denies every use", "asks", "-"},
	{"mcp__reports", "mcp__reports__v2__get", "denies every use", "asks", "allows"}, // the tool can be v2__get of reports
	{"mcp__reports_", "mcp__reports___get", "denies every use", "asks", "-"},
	{"mcp__puppeteer()", "mcp__puppeteer__go", "-", "-", "-"},
	{"mcp__puppeteer__go()", "mcp__puppeteer__go", "-", "-", "-"},
	// Agent and Cd
	{"Task(Explore)", "Agent", "denies some uses", "asks", "allows"}, // the name before version 2.1.63
	{"Task", "Agent", "denies every use", "asks", "allows"},
	{"Agent", "Task", "denies every use", "asks", "allows"},
	{"Task", "TaskStop", "-", "-", "-"},
	{"Agent(Explore)", "Agent", "denies some uses", "asks", "allows"},
	{"Cd", "Cd", "denies every use", "asks", "allows"},
	{"Cd(~/code/*)", "Cd", "denies some uses", "asks", "allows"},
	{"Cd(!~/code)", "Cd", "denies some uses", "asks", "allows"},
}

func TestWhyKnowsEachDocumentedForm(t *testing.T) {
	c := newConfig(t)
	for _, form := range ruleForms {
		for list, want := range map[string]string{"deny": form.deny, "ask": form.ask, "allow": form.allow} {
			path := fixture(t, c.project.given, ".claude/settings.json", fmt.Sprintf(`{"permissions":{%q:[%q]}}`, list, form.rule))
			got, err := c.Why(form.tool)
			if said := saidOf(got, err, path, list); said != want {
				t.Errorf("%s %q about %s: %s, want %s", list, form.rule, form.tool, said, want)
			}
		}
	}
}

func saidOf(got Explanation, err error, path, list string) string {
	switch {
	case err != nil && strings.Contains(err.Error(), filepath.Base(path)) && strings.Contains(err.Error(), "permissions."+list+" rule 1 is malformed"):
		return "malformed"
	case err != nil:
		return err.Error()
	case len(got.Matches) == 0:
		return "-"
	}
	return string(got.Matches[0].Effect)
}

// One rule that matches nothing takes no other rule away, nor its position.
func TestWhySkipsALabel(t *testing.T) {
	c := newConfig(t)
	fixture(t, c.project.given, ".claude/settings.json", `{"permissions":{"deny":["Stop Task","Bash"]}}`)
	got, err := c.Why("Bash")
	if err != nil || len(got.Matches) != 1 || got.Matches[0].Position != 2 {
		t.Errorf("%+v %v", got.Matches, err)
	}
}
