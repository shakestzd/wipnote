// Package claudesettings is the one place that knows which settings files
// Claude Code reads for a project, and how a permission rule in them is written.
package claudesettings

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/shakestzd/wipnote/core/paths"
)

// The settings files below a project. File is also the name of the user's own
// settings file below the home folder.
const (
	File      = ".claude/settings.json"
	LocalFile = ".claude/settings.local.json"
)

// ConfigDir is the folder that CLAUDE_CONFIG_DIR names in place of ~/.claude,
// or "" when it is not set.
func ConfigDir() string { return os.Getenv("CLAUDE_CONFIG_DIR") }

// LaunchDir is the project that Claude Code was started in, or "" outside a
// session.
func LaunchDir() string { return os.Getenv("CLAUDE_PROJECT_DIR") }

// ManagedPath is where Claude Code reads admin-managed settings on this OS. A
// variable so tests can point it away from the machine's own.
var ManagedPath = func() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/ClaudeCode/managed-settings.json"
	case "windows":
		return `C:\Program Files\ClaudeCode\managed-settings.json`
	default:
		return "/etc/claude-code/managed-settings.json"
	}
}()

// Files are the settings files for sessions that start in one of the folders
// starts, lowest precedence first, each one once. A file need not exist, and an
// empty folder counts for nothing. An error means that files can be missing.
func Files(starts ...string) ([]string, error) {
	files := []string{userFile()}
	var errs []error
	for i, start := range starts {
		if start != "" && !slices.Contains(starts[:i], start) { // each one runs git
			more, err := projectFiles(start)
			files, errs = append(files, more...), append(errs, err)
		}
	}
	managed, err := managedFiles()
	return unique(files, managed), errors.Join(append(errs, err)...)
}

func userFile() string {
	if dir := ConfigDir(); dir != "" {
		return filepath.Join(dir, filepath.Base(File))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, File)
}

// projectFiles follows where Claude Code looks for each file. It reads the shared
// file in the folder where a session starts, which can also be the root of the
// checkout. It reads the local file at the root of the main checkout, and one that
// an older version left in a folder where a session started.
func projectFiles(start string) ([]string, error) {
	root, main, err := paths.Checkout(start)
	var files []string
	for _, dir := range []string{root, start} {
		if dir != "" {
			files = append(files, filepath.Join(dir, File))
		}
	}
	for _, dir := range []string{main, root, start} {
		if dir != "" {
			files = append(files, filepath.Join(dir, LocalFile))
		}
	}
	return files, err
}

// Read is the content of file, one of Files. It follows a link, as Claude Code
// does, and takes only a regular file. It does not wait for a writer of a pipe.
func Read(file string) ([]byte, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("is not a regular file")
	}
	return io.ReadAll(f)
}

// managedFiles are the managed file and the ones in the folder beside it, which
// Claude Code merges in alphabetical order.
func managedFiles() ([]string, error) {
	if ManagedPath == "" {
		return nil, nil
	}
	files := []string{ManagedPath}
	items, err := os.ReadDir(managedDir())
	if errors.Is(err, fs.ErrNotExist) {
		return files, nil
	}
	if err != nil {
		return files, fmt.Errorf("read the managed settings: %w", err)
	}
	for _, item := range items {
		if name := item.Name(); !strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".json") {
			files = append(files, filepath.Join(managedDir(), name))
		}
	}
	return files, nil
}

func managedDir() string { return strings.TrimSuffix(ManagedPath, ".json") + ".d" }

// Managed reports whether an administrator sets file, one of Files.
func Managed(file string) bool { return file == ManagedPath || filepath.Dir(file) == managedDir() }

// Shared reports whether file, one of Files, is the shared file of a project,
// which counts only for the sessions that start in its folder.
func Shared(file string) bool {
	return strings.HasSuffix(filepath.ToSlash(file), "/"+File) && file != userFile() && !Managed(file)
}

// unique drops a file that comes again, also by another path. The managed ones
// come last, and a file that is also managed counts as managed only.
func unique(files, managed []string) []string {
	seen := map[string]bool{"": true} // no home folder, no file
	again := func(file string) bool {
		real, err := filepath.EvalSymlinks(file)
		if err != nil {
			real = file
		}
		known := seen[real]
		seen[real] = true
		return known
	}
	managed = slices.DeleteFunc(managed, again)
	return append(slices.DeleteFunc(files, again), managed...)
}
