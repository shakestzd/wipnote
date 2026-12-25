package pluginbuild

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// promptByteLimits caps each file under cmd/wipnote/prompts, same rule.
var promptByteLimits = map[string]int{
	"gemini-system.md":    4323,
	"research-routing.md": 755,
	"system-prompt.md":    3500,
	"worker-rules.md":     3072,
	"yolo-prompt.md":      5149,
}

// checkGuidanceSizes compares each prompt under root with its limit and
// returns one message per file that is over, or has no limit at all. It also
// returns one message for every file left under plugin/skills, because no
// skill ships (feat-9796e97f).
func checkGuidanceSizes(root string, prompts map[string]int) []string {
	var out []string
	skills, err := skillFilesUnder(filepath.Join(root, "plugin", "skills"))
	if err != nil {
		out = append(out, fmt.Sprintf("cannot read plugin/skills: %v", err))
	}
	for _, f := range skills {
		out = append(out, fmt.Sprintf("%s is a skill file, but no skill ships", f))
	}
	promptsDir := filepath.Join(root, "cmd", "wipnote", "prompts")
	files, err := os.ReadDir(promptsDir)
	if err != nil {
		return append(out, fmt.Sprintf("cannot read %s: %v", promptsDir, err))
	}
	seen := map[string]bool{}
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		seen[f.Name()] = true
		out = append(out, checkOne(filepath.Join(promptsDir, f.Name()), f.Name(), prompts)...)
	}
	for name := range prompts {
		if !seen[name] {
			out = append(out, fmt.Sprintf("%s is named in the limit table but is absent from %s", name, promptsDir))
		}
	}
	sort.Strings(out)
	return out
}

func checkOne(path, key string, limits map[string]int) []string {
	info, err := os.Stat(path)
	if err != nil {
		return []string{fmt.Sprintf("cannot stat %s: %v", path, err)}
	}
	limit, ok := limits[key]
	if !ok {
		return []string{fmt.Sprintf("%s has no byte limit: add one to the table", path)}
	}
	if int(info.Size()) > limit {
		return []string{fmt.Sprintf("%s is %d bytes, over its limit of %d", path, info.Size(), limit)}
	}
	return nil
}

func TestGuidanceSize_RealTreeWithinLimits(t *testing.T) {
	manifestPath, err := FindManifest(".")
	if err != nil {
		t.Skipf("no live manifest: %v", err)
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(manifestPath)))
	for _, msg := range checkGuidanceSizes(root, promptByteLimits) {
		t.Error(msg)
	}
}
