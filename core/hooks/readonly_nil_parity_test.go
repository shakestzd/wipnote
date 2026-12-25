package hooks

import (
	"path/filepath"
	"testing"
)

// isolateParityEnv points every home, cache and project variable a hook reads
// at a temp folder or empty, so a test never touches the real project.
func isolateParityEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "XDG_CACHE_HOME": filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":       filepath.Join(home, ".local", "share"),
		"WIPNOTE_PROJECT_DIR": "", "CLAUDE_PROJECT_DIR": "", "CLAUDE_ENV_FILE": "",
		"WIPNOTE_YOLO": "", "WIPNOTE_GUARDS_OFF": "", "WIPNOTE_AGENT_ID": "",
		"WIPNOTE_PARENT_EVENT": "", "WIPNOTE_PARENT_PROMPT_EVENT": "",
	} {
		t.Setenv(k, v)
	}
}
