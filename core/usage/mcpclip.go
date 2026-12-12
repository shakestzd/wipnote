package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MCPClip is the outcome of clipping one MCP or browser tool result.
type MCPClip struct {
	Output     any    // the replacement, in the same shape as the original
	SavedChars int64  // characters left out
	Path       string // where the full result was kept
	Clipped    bool
	TooBig     bool // over the limit but in a shape wipnote will not rewrite
}

// ClipToolOutput trims a PostToolUse tool_response that is over maxChars of
// text. Claude Code (2.1.346) keeps the original when updatedToolOutput does
// not match the tool's output shape, so the replacement keeps the shape: a
// string stays a string, a content-block list stays a list with every
// non-text block (images) untouched. The full result is saved to dir first.
func ClipToolOutput(raw json.RawMessage, maxChars int, dir string) MCPClip {
	if len(raw) <= maxChars {
		return MCPClip{}
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return MCPClip{TooBig: true}
	}
	total := textChars(v)
	if total <= maxChars {
		return MCPClip{TooBig: total == 0 && len(raw) > maxChars*4}
	}
	path, err := saveFull(dir, raw)
	if err != nil {
		return MCPClip{TooBig: true}
	}
	footer := fmt.Sprintf("\n[wipnote clip: %d of %d characters omitted · full result: %s · switch off: usage.clip_mcp=false]", total-maxChars, total, path)
	out, ok := clipShape(v, maxChars, footer)
	if !ok {
		_ = os.Remove(path)
		return MCPClip{TooBig: true}
	}
	return MCPClip{Output: out, SavedChars: int64(total - maxChars), Path: path, Clipped: true}
}

// clipShape returns v with its text cut to budget characters in all, and
// footer appended to the last text it kept.
func clipShape(v any, budget int, footer string) (any, bool) {
	switch t := v.(type) {
	case string:
		return clipText(t, budget) + footer, true
	case []any:
		return clipBlocks(t, budget, footer)
	case map[string]any:
		blocks, ok := t["content"].([]any)
		if !ok {
			return nil, false
		}
		clipped, ok := clipBlocks(blocks, budget, footer)
		if !ok {
			return nil, false
		}
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = val
		}
		out["content"] = clipped
		return out, true
	}
	return nil, false
}

func clipBlocks(blocks []any, budget int, footer string) ([]any, bool) {
	out := make([]any, 0, len(blocks))
	last := -1
	for _, b := range blocks {
		m, ok := b.(map[string]any)
		text, isText := m["text"].(string)
		if !ok || m["type"] != "text" || !isText {
			out = append(out, b)
			continue
		}
		if budget <= 0 {
			continue // past the budget the block is left out; the file has it
		}
		kept := clipText(text, budget)
		budget -= len(kept)
		nb := make(map[string]any, len(m))
		for k, val := range m {
			nb[k] = val
		}
		nb["text"] = kept
		out = append(out, nb)
		last = len(out) - 1
	}
	if last < 0 {
		return nil, false
	}
	nb := out[last].(map[string]any)
	nb["text"] = nb["text"].(string) + footer
	return out, true
}

// clipText keeps the head and tail of s within n bytes.
func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	head := n * 7 / 10
	tail := n - head
	return strings.ToValidUTF8(s[:head], "") + "\n…\n" + strings.ToValidUTF8(s[len(s)-tail:], "")
}

// textChars counts the text characters a result carries.
func textChars(v any) int {
	switch t := v.(type) {
	case string:
		return len(t)
	case []any:
		n := 0
		for _, b := range t {
			if m, ok := b.(map[string]any); ok && m["type"] == "text" {
				s, _ := m["text"].(string)
				n += len(s)
			}
		}
		return n
	case map[string]any:
		if blocks, ok := t["content"].([]any); ok {
			return textChars(blocks)
		}
	}
	return 0
}

func saveFull(dir string, raw json.RawMessage) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	pruneClips(dir, 7*24*time.Hour)
	name := time.Now().UTC().Format("20060102-150405") + "-mcp-" + strconv.Itoa(os.Getpid()) + ".log"
	path := filepath.Join(dir, name)
	return path, os.WriteFile(path, raw, 0o644)
}
