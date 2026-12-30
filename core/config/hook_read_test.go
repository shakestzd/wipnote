package config

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
)

// No command shows a hook script, so none reads one.
func TestNoHookScriptIsRead(t *testing.T) {
	const size = 64 << 20
	c := newConfig(t)
	path := fixture(t, c.home.given, ".claude/hooks/big.md", "")
	fixture(t, c.home.given, ".claude/CLAUDE.md", "@hooks/big.md")
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	var before, listed, shown runtime.MemStats
	runtime.ReadMemStats(&before)
	entries, err := c.List()
	runtime.ReadMemStats(&listed)
	if err != nil || len(entries) != 2 || entries[0].Error+entries[1].Error != "" {
		t.Errorf("%+v %v", entries, err)
	}
	if _, err := c.Show(path); !strings.Contains(fmt.Sprint(err), "hook script") {
		t.Error(err)
	}
	runtime.ReadMemStats(&shown)
	for name, used := range map[string]uint64{"list": listed.TotalAlloc - before.TotalAlloc, "show": shown.TotalAlloc - listed.TotalAlloc} {
		if used > size/2 {
			t.Errorf("%s took %d bytes of memory for a hook of %d", name, used, size)
		}
	}
}
