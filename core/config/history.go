package config

import (
	"cmp"
	"crypto/sha1" //nolint:gosec // git's own name for a file's content
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	historyDir = ".wipnote/config-history"
	backupDir  = ".wipnote/config-backups"
	branch     = "refs/heads/main"
)

// history is a bare git repository of what safe returned, one file for each
// settings file. It has no working tree and never uses the index, so nothing
// that another process writes or stages there can enter a version.
type history struct {
	c   Config
	dir string
}

// openHistory checks the repository on every use. With create it makes one in
// an empty folder; without, a missing one is errNoHistory.
func (c Config) openHistory(create bool) (history, error) {
	h := history{c, filepath.Join(c.home.real, historyDir)}
	items, err := c.home.place().folder(historyDir, create)
	if missing(err) || err == nil && len(items) == 0 && !create {
		return h, errNoHistory
	}
	if err != nil {
		return h, fmt.Errorf("config history: %w", err)
	}
	if len(items) == 0 {
		_, err := runGit("", "init", "-q", "--bare", "--object-format=sha1", "--initial-branch=main", h.dir)
		return h, err
	}
	if !slices.ContainsFunc(items, func(d fs.DirEntry) bool { return d.Name() == "HEAD" }) {
		return h, fmt.Errorf("%s holds something else than the config history", h.dir)
	}
	return h, c.checkNoLinks(historyDir, items)
}

var errNoHistory = errors.New("no saved version yet (see wipnote config save)")

// checkNoLinks covers the files that git opens itself.
func (c Config) checkNoLinks(dir string, items []fs.DirEntry) error {
	for _, item := range items {
		name := dir + "/" + item.Name()
		if item.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("config history: %s %w", name, errLink)
		}
		if !item.IsDir() {
			continue
		}
		below, err := c.home.place().list(name)
		if missing(err) {
			continue // git removed an empty folder meanwhile
		}
		if err == nil {
			err = c.checkNoLinks(name, below)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (h history) git(input string, args ...string) (string, error) {
	out, err := runGit(input, append([]string{"--git-dir=" + h.dir, "--literal-pathspecs", "-c", "core.hooksPath=/dev/null"}, args...)...)
	if err != nil {
		return "", fmt.Errorf("config history: git %s: %w", args[0], err)
	}
	return out, nil
}

// commit adds one version that holds the given files and no other change. A
// nil content removes the file. With always, a version without a visible
// change is added too. It reports whether it added a version.
func (h history) commit(files map[string][]byte, message, source string, always bool) (bool, error) {
	if clean, why := h.c.lens(userScope).text(message); why != "" || clean != message {
		return false, fmt.Errorf("the version message %s", cmp.Or(why, "names a private path or a full URL"))
	}
	tip, err := h.tip()
	if err != nil {
		return false, err
	}
	stored, err := h.files(tip)
	if err != nil {
		return false, err
	}
	var changes strings.Builder
	for name, content := range files {
		if err := h.check(name, content); err != nil {
			return false, err
		}
		switch old, exists := stored[name]; {
		case content == nil && exists:
			changes.WriteString("D " + quotePath(name) + "\n")
		case content != nil && old != blobID(content):
			fmt.Fprintf(&changes, "M 100644 inline %s\ndata %d\n%s\n", quotePath(name), len(content), content)
		}
	}
	if changes.Len() == 0 && !always {
		return false, nil
	}
	message = strings.TrimSpace(message) + "\n\n" + sourceLine + source + "\n"
	head := fmt.Sprintf("commit %s\ncommitter wipnote <wipnote@localhost> %d +0000\ndata %d\n%s\n", branch, time.Now().Unix(), len(message), message)
	if tip != "" {
		head += "from " + tip + "\n"
	}
	// fast-import takes the files from its input and moves the branch only
	// when the branch still is at tip.
	_, err = h.git(head+changes.String()+"\ndone\n", "fast-import", "--quiet", "--done", "--date-format=raw")
	return err == nil, err
}

// check refuses a name or a content that safe would not return as it is.
func (h history) check(name string, content []byte) error {
	if content == nil {
		return nil // a removal stores nothing
	}
	src, err := h.c.sourceOf(name)
	if err != nil {
		return err
	}
	l := h.c.lens(src.scope)
	if why := l.unsafe(src.path); why != "" || strings.ContainsAny(name, "\x00\n\r") {
		return fmt.Errorf("the file name %s", cmp.Or(why, "holds a line break"))
	}
	if out, err := l.safe(src, content); err != nil || string(out) != string(content) {
		return errors.New("refusing to store content that was not filtered")
	}
	return nil
}

func quotePath(name string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
}

func blobID(content []byte) string {
	sum := sha1.New() //nolint:gosec // git's own name for a file's content
	fmt.Fprintf(sum, "blob %d\x00%s", len(content), content)
	return hex.EncodeToString(sum.Sum(nil))
}

// tip is the newest version, or "" before the first.
func (h history) tip() (string, error) {
	out, err := h.git("", "for-each-ref", "--format=%(objectname)", branch)
	return strings.TrimSpace(out), err
}

// files maps each file name in version to the id of its content.
func (h history) files(version string) (map[string]string, error) {
	files := map[string]string{}
	if version == "" {
		return files, nil
	}
	out, err := h.git("", "ls-tree", "-r", "-z", version)
	if err != nil {
		return nil, err
	}
	for row := range strings.SplitSeq(out, "\x00") {
		if meta, name, ok := strings.Cut(row, "\t"); ok {
			files[name] = meta[strings.LastIndexByte(meta, ' ')+1:]
		}
	}
	return files, nil
}

// resolve is the commit that version names. A version is an id, HEAD, HEAD~1
// or a tag, never an option.
func (h history) resolve(version string) (string, error) {
	out, err := h.git("", "rev-parse", "--verify", "--quiet", "--end-of-options", version+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("unknown version %q", version)
	}
	return strings.TrimSpace(out), nil
}

func (h history) get(version, name string) ([]byte, error) {
	commit, err := h.resolve(version)
	if err != nil {
		return nil, err
	}
	out, err := h.git("", "cat-file", "blob", commit+":"+name)
	if err != nil {
		return nil, fmt.Errorf("version %s does not hold this file", version)
	}
	return []byte(out), nil
}

const sourceLine = "Source: "

// Version is one saved state. Source is "wipnote" for a change that a config
// command made, "external" for one that a save found.
type Version struct {
	ID, Message, Source string
	Time                time.Time
}

func (h history) log(name string) ([]Version, error) {
	args := []string{"log", "--all", "-z", "--format=%H%x00%ct%x00%B"}
	if name != "" {
		args = append(args, "--", name)
	}
	out, err := h.git("", args...)
	if err != nil {
		return nil, err
	}
	var versions []Version
	for fields := strings.Split(out, "\x00"); len(fields) >= 3; fields = fields[3:] {
		seconds, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return nil, err
		}
		message, source, _ := strings.Cut(strings.TrimSpace(fields[2]), "\n\n"+sourceLine)
		versions = append(versions, Version{fields[0], message, source, time.Unix(seconds, 0)})
	}
	return versions, nil
}
