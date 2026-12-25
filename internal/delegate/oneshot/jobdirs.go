package oneshot

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// JobDirs is every folder a one-shot run may work in: the job's own folder and
// those its argv names. A job that Execute could not run is an error. So is one
// without an absolute folder: Execute runs it in the caller's own folder, which
// the job does not record.
func JobDirs(rf *runstore.RunFolder) ([]string, error) {
	job, err := readJob(rf)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(job.Cwd) {
		return nil, fmt.Errorf("%s records no absolute folder (cwd %q)", runstore.FileJob, job.Cwd)
	}
	return append(ArgvDirs(job.Argv, job.Cwd), job.Cwd), nil
}

// dirFlags send a tool to a folder other than its own. Only --add-dir takes
// more than one value, and only for claude (claudeVariadicFlags).
var dirFlags = []string{"-C", "--cd", "--add-dir"}

// ArgvDirs is the folders argv sends a tool to. It is for a caller that keeps
// what a worker may use, so where tools read a word differently it returns
// each reading. A first value is returned even when no such folder exists. A
// later word may be the prompt, so it counts only when it is a folder.
func ArgvDirs(argv []string, cwd string) []string {
	var dirs []string
	for i, arg := range argv {
		flag, value, inline := strings.Cut(arg, "=")
		if short, ok := strings.CutPrefix(flag, "-C"); ok && short != "" { // -CDIR
			value, inline = strings.TrimPrefix(arg, "-C"), true
			flag = "-C"
		}
		if !slices.Contains(dirFlags, flag) {
			continue
		}
		if inline {
			dirs = append(dirs, readings(value, cwd)...)
			continue
		}
		for n, word := range argv[i+1:] {
			if n > 0 && (flag != "--add-dir" || strings.HasPrefix(word, "-")) {
				break
			}
			if n == 0 || mayBeDir(against(word, cwd)) {
				dirs = append(dirs, readings(word, cwd)...)
			}
		}
	}
	return dirs
}

// readings is the folders dir can name. The system follows a link before a
// "..", and some tools drop the two as text first.
func readings(dir, cwd string) []string {
	if dir == "" {
		return nil
	}
	followed := against(dir, cwd)
	if cleaned := filepath.Clean(followed); cleaned != followed && mayBeDir(cleaned) {
		return []string{followed, cleaned}
	}
	return []string{followed}
}

// against makes dir absolute without filepath.Join, which would drop "..".
func against(dir, cwd string) string {
	if filepath.IsAbs(dir) {
		return dir
	}
	return cwd + string(filepath.Separator) + dir
}

func mayBeDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir() || errors.Is(err, fs.ErrPermission)
}
