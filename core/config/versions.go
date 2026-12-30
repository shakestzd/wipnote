package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// state is what the history should hold now for this user and project. A nil
// content is a file that is gone. Skipped names what could not be stored; its
// earlier version stays, because unreadable is not deleted.
type state struct {
	files   map[string][]byte
	skipped []string
}

// state reads the files that git does not track, and with tracked also those
// that stored holds.
func (c Config) state(stored map[string]string, tracked bool) (state, error) {
	entries, err := c.discover()
	if err != nil {
		return state{}, err
	}
	s := state{files: map[string][]byte{}}
	var keep []string
	for _, e := range entries {
		if e.Kind == hookKind {
			continue // never stored
		}
		name := c.storedName(e.src, e.src.path)
		if e.Tracked && (!tracked || stored[name] == "") { // its own repository has the versions
			keep = append(keep, name)
			continue
		}
		data, err := c.readSafe(e)
		if why := c.lens(e.Scope).unsafe(e.src.path); err == nil && why != "" && e.Kind != importKind {
			err = fileError{e.Path, 0, "the file name " + why}
		}
		if err == nil {
			s.files[name] = data
			continue
		}
		s.skipped = append(s.skipped, err.Error())
		keep = append(keep, name)
		if e.Error != "" && (e.src.path == memoryFile || e.Kind == importKind) {
			keep = append(keep, strings.TrimSuffix(importsName, "/")) // its imports are unknown now
		}
	}
	for name := range stored {
		_, live := s.files[name]
		mine := strings.HasPrefix(name, "user/") || c.project.real != "" && strings.HasPrefix(name, c.projectName())
		if mine && !live && !slices.ContainsFunc(keep, func(k string) bool { return name == k || strings.HasPrefix(name, k+"/") }) {
			s.files[name] = nil
		}
	}
	return s, nil
}

// Saved is the result of Save. Skipped names each file that was not stored.
type Saved struct {
	Changed bool
	Skipped []string
}

// Save adds a version of all untracked settings files, when one changed.
func (c Config) Save() (Saved, error) {
	unlock, err := c.lock()
	if err != nil {
		return Saved{}, err
	}
	defer unlock()
	h, err := c.openHistory(true)
	if err != nil {
		return Saved{}, err
	}
	tip, err := h.tip()
	if err != nil {
		return Saved{}, err
	}
	stored, err := h.files(tip)
	if err != nil {
		return Saved{}, err
	}
	now, err := c.state(stored, false)
	if err != nil {
		return Saved{}, err
	}
	source := "external"
	if tip == "" {
		source = "wipnote"
	}
	changed, err := h.commit(now.files, "Save configuration", source, false)
	return Saved{changed, now.skipped}, err
}

// Log lists the versions, newest first, of one file or of all.
func (c Config) Log(arg string) ([]Version, error) {
	h, err := c.openHistory(false)
	if errors.Is(err, errNoHistory) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	name, err := c.storedArg(arg)
	if err != nil {
		return nil, err
	}
	return h.log(name)
}

func (c Config) storedArg(arg string) (string, error) {
	if arg == "" {
		return "", nil
	}
	src, rel, err := c.locate(arg)
	if err != nil {
		return "", err
	}
	return c.storedName(src, rel), nil
}

// Diff compares version with a second version, or with the live files. The
// arguments after version are [version] [path]; a single one is taken for a
// version first.
func (c Config) Diff(version string, rest ...string) (string, error) {
	h, err := c.openHistory(false)
	if err != nil {
		return "", err
	}
	from, err := h.resolve(version)
	if err != nil {
		return "", err
	}
	to, arg := "", ""
	if len(rest) > 0 {
		if to, err = h.resolve(rest[0]); err != nil && len(rest) > 1 {
			return "", err
		}
		if err != nil {
			arg = rest[0]
		}
	}
	if len(rest) > 1 {
		arg = rest[1]
	}
	name, nameErr := c.storedArg(arg)
	if nameErr != nil {
		return "", fmt.Errorf("unknown version or path %q: %w", arg, nameErr)
	}
	if to == "" {
		return c.diffLive(h, from, name)
	}
	args := []string{"diff", "--no-ext-diff", "--no-textconv", from, to, "--"}
	if name != "" {
		args = append(args, name)
	}
	return h.git("", args...)
}

func (c Config) diffLive(h history, version, only string) (string, error) {
	stored, err := h.files(version)
	if err != nil {
		return "", err
	}
	now, err := c.state(stored, true)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(now.files)) {
		live := now.files[name]
		if only != "" && name != only || live == nil && stored[name] == "" || live != nil && stored[name] == blobID(live) {
			continue
		}
		var old []byte
		if stored[name] != "" {
			if old, err = h.get(version, name); err != nil {
				return "", err
			}
		}
		out.WriteString(lineDiff(name, old, live))
	}
	for _, reason := range now.skipped {
		out.WriteString("Not compared: " + reason + "\n")
	}
	return out.String(), nil
}
