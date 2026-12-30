package workshop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/scratch"
)

// MaxFileBytes is the largest file a search reads, the same as the largest
// scratch file capture saves.
const MaxFileBytes = scratch.MaxFileBytes

// skippedFolders hold installed packages and git's own data, not authored text.
var skippedFolders = map[string]bool{"node_modules": true, ".git": true}

// textFile is one file a search reads.
type textFile struct{ path, text string }

// readTexts reads the text files under root, in path order. It skips an entry's
// record, links, binaries, skippedFolders and files over MaxFileBytes. A
// missing root holds none. The error names what could not be read.
func readTexts(root string) ([]textFile, error) {
	var files []textFile
	var problems []error
	note := func(err error) {
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // gone since the listing: nothing to search
			problems = append(problems, fmt.Errorf("workshop: search: %w", err))
		}
	}
	note(filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			note(err)
			return nil
		case d.IsDir() && skippedFolders[d.Name()]:
			return filepath.SkipDir
		case !d.Type().IsRegular() || path == filepath.Join(root, metaName):
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > MaxFileBytes {
			note(err)
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || scratch.IsBinary(data) {
			note(err)
			return nil
		}
		files = append(files, textFile{path: path, text: string(data)})
		return nil
	}))
	return files, errors.Join(problems...)
}

// joinTexts is every file's text as one text, each file starting a new line.
func joinTexts(files []textFile) string {
	texts := make([]string, len(files))
	for i, f := range files {
		texts[i] = f.text
	}
	return strings.Join(texts, "\n")
}

// locate turns a line of joinTexts(files) into the file and its own line. Line
// 0, which stands for no line, gives no file.
func locate(files []textFile, line int) (string, int) {
	if line == 0 {
		return "", 0
	}
	for _, f := range files {
		n := strings.Count(f.text, "\n") + 1
		if line <= n {
			return f.path, line
		}
		line -= n
	}
	return "", 0
}
