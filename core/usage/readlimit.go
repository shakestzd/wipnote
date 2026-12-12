package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Read tool inputs the limit leaves alone: images, PDFs and notebooks have
// their own paging, and a bounded read already says what it wants.
var readSkipExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true,
	".pdf": true, ".ipynb": true,
}

// ReadLimit returns the Read tool input with a line limit added when the
// file is over the size threshold and the call gave no offset or limit, plus
// the one line that tells the model how to read further. ok is false when the
// call is left as it is.
func ReadLimit(input map[string]any, cfg Config) (map[string]any, string, bool) {
	if !cfg.ReadLimit || input == nil {
		return nil, "", false
	}
	if _, has := input["offset"]; has {
		return nil, "", false
	}
	if _, has := input["limit"]; has {
		return nil, "", false
	}
	path, _ := input["file_path"].(string)
	if path == "" || readSkipExt[strings.ToLower(filepath.Ext(path))] {
		return nil, "", false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= int64(cfg.ReadLimitBytes) {
		return nil, "", false
	}
	updated := make(map[string]any, len(input)+1)
	for k, v := range input {
		updated[k] = v // updatedInput replaces the whole input: carry every field
	}
	updated["limit"] = cfg.ReadLimitLines
	note := fmt.Sprintf("wipnote: %s is %s, so reads of it return at most %d lines; pass offset/limit to read further (switch off: usage.read_limit=false).",
		filepath.Base(path), humanBytes(info.Size()), cfg.ReadLimitLines)
	return updated, note, true
}
