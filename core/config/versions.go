package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Versions maps live inventory paths to one user's history and the current project.
type Versions struct {
	*Store
	Home, Project string
}

func (v Versions) name(path, scope string) string {
	root, prefix := v.Project, ProjectScope(v.Project)
	if scope == "user" {
		root, prefix = v.Home, "user"
	}
	rel, _ := filepath.Rel(root, path)
	if !filepath.IsLocal(rel) {
		rel = filepath.Join("imports", path)
	}
	return prefix + "/" + filepath.ToSlash(rel)
}

func (v Versions) absolute(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(v.Project, path)
}

func (v Versions) Path(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "user/") || strings.HasPrefix(path, "projects/") {
		return path
	}
	full := v.absolute(path)
	if rel, err := filepath.Rel(v.Project, full); err == nil && filepath.IsLocal(rel) {
		return v.name(full, "project")
	}
	return v.name(full, "user")
}

func (v Versions) Snapshot(message string) (bool, error) {
	log, err := v.Log("", 1)
	if err != nil {
		return false, err
	}
	source := "wipnote"
	if len(log) > 0 {
		source = "external"
	}
	return v.snapshot(message, source, nil)
}

func (v Versions) snapshot(message, source string, cached map[string][]byte) (bool, error) {
	entries, err := inventory(v.Home, v.Project)
	if err != nil {
		return false, err
	}
	var files []StoreEntry
	empty := map[string]bool{"user": true, ProjectScope(v.Project): true}
	for _, e := range entries {
		if e.Tracked {
			continue
		}
		var data []byte
		if b, ok := cached[e.Path]; ok {
			data, err = e.filtered(b)
		} else {
			data, err = e.read()
		}
		if err != nil {
			return false, fmt.Errorf("%s: %w", e.Path, err)
		}
		name := v.name(e.Path, e.Scope)
		scope, err := storeScope(name)
		if err != nil {
			return false, err
		}
		delete(empty, scope)
		files = append(files, StoreEntry{name, data})
	}
	changed, err := v.Save(files, message, source)
	if err != nil {
		return false, err
	}
	for scope := range empty {
		saved, err := v.SaveScope(scope, nil, message, source)
		if err != nil {
			return changed, err
		}
		changed = changed || saved
	}
	return changed, nil
}

func (v Versions) Rollback(version, path string) (string, error) {
	return v.rollback(version, path, false)
}

// PreviewRollback reads existing history without initializing or configuring Git.
func (v Versions) PreviewRollback(version, path string) (string, error) {
	v.Store = &Store{root: filepath.Join(v.Home, ".wipnote", "config")}
	return v.rollback(version, path, true)
}

func (v Versions) rollback(version, path string, preview bool) (string, error) {
	entries, err := inventory(v.Home, v.Project)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		name := v.name(e.Path, e.Scope)
		if e.Tracked || (name != path && e.Path != v.absolute(path)) {
			continue
		}
		old, err := v.Get(version, name)
		if err != nil {
			return "", err
		}
		live, err := e.raw()
		if err != nil {
			return "", err
		}
		if e.Format == "json" {
			old, err = restoreJSON(old, live, e.Kind == "state")
		} else {
			old, err = restoreText(old, live)
		}
		if err != nil {
			return "", err
		}
		if hasMarker(string(old)) {
			return "", fmt.Errorf("refusing to write unresolved marker in %s", e.Path)
		}
		if preview {
			before, err := e.filtered(live)
			if err != nil {
				return "", err
			}
			after, err := e.filtered(old)
			if err != nil {
				return "", err
			}
			return writeDiff(e.Path, before, after), nil
		}
		return v.applyRollback(e, name, live, old)
	}
	return "", fmt.Errorf("path outside untracked config inventory")
}

func (v Versions) applyRollback(e Entry, name string, live, old []byte) (string, error) {
	if _, err := v.snapshot("Before rollback", "external", map[string][]byte{e.Path: live}); err != nil {
		return "", err
	}
	backup, err := v.backup(live)
	if err != nil {
		return backup, err
	}
	if err = e.apply("rollback", live, old); err != nil {
		return backup, err
	}
	_, err = v.snapshot("Rollback "+name, "wipnote", nil)
	return backup, err
}

func (v Versions) backup(data []byte) (string, error) {
	dir := v.root + "-backups"
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "config-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	return f.Name(), closeErr
}

func restoreJSON(old, live []byte, state bool) ([]byte, error) {
	var a, b any
	for dest, data := range map[*any][]byte{&a: old, &b: live} {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		if !utf8.Valid(data) || !json.Valid(data) || d.Decode(dest) != nil {
			return nil, fmt.Errorf("invalid JSON")
		}
	}
	filtered, err := filter(live, state)
	if err != nil {
		return nil, err
	}
	safe, err := jsonInput(string(filtered))
	if err != nil {
		return nil, err
	}
	if err = guardSecrets(a, safe, b, "$"); err != nil {
		return nil, err
	}
	restored, err := mergeMarkers(a, b, "$")
	if err != nil {
		return nil, err
	}
	if state {
		current, ok := b.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("invalid JSON state")
		}
		delete(current, "mcpServers")
		if fields, ok := restored.(map[string]any); ok {
			if servers, ok := fields["mcpServers"]; ok {
				current["mcpServers"] = servers
			}
		}
		restored = current
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err = enc.Encode(restored)
	return out.Bytes(), err
}

func mergeMarkers(old, live any, path string) (any, error) {
	switch obj := old.(type) {
	case map[string]any:
		current, _ := live.(map[string]any)
		for k, x := range obj {
			value, ok := current[k]
			if x == SecretMarker && !ok {
				delete(obj, k)
				continue
			}
			merged, err := mergeMarkers(x, value, path+"."+k)
			if err != nil {
				return nil, err
			}
			obj[k] = merged
		}
	case []any:
		current, _ := live.([]any)
		for i, x := range obj {
			var value any
			if i < len(current) {
				value = current[i]
			}
			merged, err := mergeMarkers(x, value, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			obj[i] = merged
		}
	case string:
		if hasMarker(obj) {
			if live == nil {
				return nil, fmt.Errorf("missing live value at %s", path)
			}
			return live, nil
		}
	}
	return old, nil
}

func hasMarker(s string) bool {
	return strings.Contains(s, SecretMarker) || strings.Contains(s, url.QueryEscape(SecretMarker))
}

func restoreText(old, live []byte) ([]byte, error) {
	values := map[string]string{}
	for _, line := range strings.Split(string(live), "\n") {
		if m := assignment.FindStringSubmatch(line); m != nil {
			values[m[1]] = line
		}
	}
	lines := strings.Split(string(old), "\n")
	for i, line := range lines {
		if !hasMarker(line) {
			continue
		}
		m := assignment.FindStringSubmatch(line)
		if m == nil || values[m[1]] == "" {
			return nil, fmt.Errorf("no live assignment for marker on line %d", i+1)
		}
		lines[i] = values[m[1]]
		delete(values, m[1])
	}
	for key := range values {
		if sensitive.MatchString(key) {
			return nil, fmt.Errorf("unmatched live secret %s", key)
		}
	}
	return []byte(strings.Join(lines, "\n")), nil
}
