package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Agents write drafts and tools in ~/.wipnote/workshop with their normal
// tools, so both guards let it through and still hold the stores beside it.
func TestWorkshopWrites(t *testing.T) {
	t.Setenv("HOME", "/u")
	const entry = "/u/.wipnote/workshop/-u-repo/tool"
	for path, blocked := range map[string]bool{
		entry:                     false,
		entry + "/a.py":           false,
		entry + "/sub/../b.py":    false,
		"/u/.wipnote/workshop":    true, // the root and a whole project are not one entry
		"/u/.wipnote/workshop/":   true,
		"/u/.wipnote/workshop/-p": true,
		entry + "/../../../projects/-u-repo/.wipnote/bugs/b.html": true,
		entry + "/../../../config.json":                           true,
		"/u/.wipnote/workshop-old/p/n/a":                          true,
		"/repo/.wipnote/workshop/p/n/a":                           true,
		".wipnote/workshop/p/n/a":                                 true,
		"../.wipnote/workshop/p/n/a":                              true,
		"/u/.wipnote/projects/-u-repo/.wipnote/workshop/p/n/a":    true,
		"/u/.wipnote/projects/-u-repo/project.json":               true,
	} {
		for _, tool := range []string{"Write", "Edit", "MultiEdit"} {
			ev := &CloudEvent{ToolName: tool, ToolInput: map[string]any{"file_path": path}}
			if got := iswipnoteWrite(ev); got != blocked {
				t.Errorf("%s %s: blocked = %v, want %v", tool, path, got, blocked)
			}
		}
		for _, cmd := range []string{"rm -rf " + path, "echo x > " + path, "cp a " + path, "mkdir -p '" + path + "'", "sed -i 's/a/b/' " + path} {
			if got := bashCommandWritesWipnoteStore(cmd); got != blocked {
				t.Errorf("%s: blocked = %v, want %v", cmd, got, blocked)
			}
		}
	}
}

func TestWorkshopWrites_ShellForms(t *testing.T) {
	t.Setenv("HOME", "/u")
	for cmd, blocked := range map[string]bool{
		"echo x > ~/.wipnote/workshop/p/n/a":                                               false,
		`echo x > "$HOME/.wipnote/workshop/p/n/a"`:                                         false,
		"echo x > ${HOME}/.wipnote/workshop/p/n/a":                                         false,
		"(mkdir -p ~/.wipnote/workshop/p/n/sub)":                                           false,
		"cp --target-directory=/u/.wipnote/workshop/p/n a":                                 false,
		"git -C /u/.wipnote/workshop/p/n add a.py":                                         false,
		`python3 -c "open('/u/.wipnote/workshop/p/n/a','w')"`:                              false,
		`python3 -c "open('/u/.wipnote/workshop/p/n/../../../projects/x','w')"`:            true,
		`python3 -c "open('/u/.wipnote/workshop/p/n/a').read(); open('.wipnote/x','w')"`:   true,
		"cp ~/.wipnote/workshop/p/n/a ~/.wipnote/projects/x/.wipnote/bugs/b.html":          true,
		"mv ~/.wipnote/workshop/p/n/a .wipnote/bugs/b.html":                                true,
		"echo x > ~/.wipnote/workshop/p/{n,../../projects/x}/a":                            true,
		"X=../../../projects; rm -rf ~/.wipnote/workshop/p/n/$X":                           true,
		"rm -rf ~/.wipnote/workshop/p/n/`echo ../../../projects`":                          true,
		"git -C /u/.wipnote/workshop/p/n add ../../../projects/x/.wipnote/bugs/bug-1.html": true,
	} {
		if got := bashCommandWritesWipnoteStore(cmd); got != blocked {
			t.Errorf("%s: blocked = %v, want %v", cmd, got, blocked)
		}
	}
}

func TestWorkshopWrites_ApplyPatch(t *testing.T) {
	t.Setenv("HOME", "/u")
	const ok = "*** Add File: /u/.wipnote/workshop/p/n/a.py\n+x = 1\n"
	for name, c := range map[string]struct {
		body    string
		blocked bool
	}{
		"workshop":             {ok, false},
		"workshop and a store": {ok + "*** Update File: /repo/.wipnote/bugs/b.html\n+x\n", true},
		"moved into a store":   {ok + "*** Move to: /u/.wipnote/projects/p/project.json\n", true},
		"climbs out":           {"*** Add File: /u/.wipnote/workshop/p/n/../../../projects/x\n+x\n", true},
		"a repo's own":         {"*** Add File: .wipnote/workshop/p/n/a\n+x\n", true},
	} {
		ev := &CloudEvent{ToolName: "apply_patch", ToolInput: map[string]any{"patch": "*** Begin Patch\n" + c.body + "*** End Patch\n"}}
		if got := iswipnoteWrite(ev); got != c.blocked {
			t.Errorf("%s: blocked = %v, want %v\n%s", name, got, c.blocked, strings.TrimSpace(c.body))
		}
	}
}

// A link inside an entry can lead to a store, so where the path really ends
// decides, for a file that exists and for one a write would make.
func TestWorkshopWrites_LinksOutOfTheEntry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	entry := filepath.Join(home, ".wipnote", "workshop", "p", "n")
	other := filepath.Join(home, ".wipnote", "workshop", "p", "other")
	store := filepath.Join(home, ".wipnote", "projects", "x", ".wipnote", "bugs")
	for _, dir := range []string{filepath.Join(entry, "sub"), other, store} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{
		filepath.Join(entry, "store"):              store,
		filepath.Join(entry, "newfile"):            filepath.Join(store, "bug-new.html"), // does not exist yet
		filepath.Join(entry, "inside"):             "sub",
		filepath.Join(entry, "loop"):               "loop",
		filepath.Join(entry, "sibling"):            other,
		filepath.Join(filepath.Dir(entry), "fake"): store,
	} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	for path, blocked := range map[string]bool{
		entry + "/a.py":                          false,
		entry + "/new/deep/a.py":                 false,
		entry + "/inside/a.py":                   false,
		entry + "/store":                         true,
		entry + "/store/bug-1.html":              true,
		entry + "/store/new/x.html":              true,
		entry + "/store/../features":             true, // the shell follows the link before the ..
		entry + "/newfile":                       true,
		entry + "/loop/a":                        true,
		entry + "/sibling/a":                     true,
		filepath.Dir(entry) + "/fake/bug-1.html": true,
	} {
		if got := iswipnoteWrite(&CloudEvent{ToolName: "Write", ToolInput: map[string]any{"file_path": path}}); got != blocked {
			t.Errorf("Write %s: blocked = %v, want %v", path, got, blocked)
		}
		if got := bashCommandWritesWipnoteStore("echo x > " + path); got != blocked {
			t.Errorf("redirect to %s: blocked = %v, want %v", path, got, blocked)
		}
	}
}
