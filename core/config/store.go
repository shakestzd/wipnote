package config

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

type Store struct{ root string }

type StoreEntry struct {
	Path    string // Repository-relative, including user/ or projects/<name>/.
	Content []byte
}

func ProjectScope(project string) string {
	return "projects/" + filepath.Base(paths.ShadowRootFor(project))
}

func Open(root string) (*Store, error) {
	dir, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &Store{dir}
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	if os.IsNotExist(err) {
		if _, err := s.git(nil, "init", "-q"); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else if !info.IsDir() {
		return nil, fmt.Errorf("expected a local .git directory")
	}
	for key, value := range map[string]string{"user.name": "wipnote", "user.email": "wipnote@localhost"} {
		if _, err := s.git(nil, "config", "--local", key, value); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) git(input []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", s.root, "--literal-pathspecs", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("config git %s: %w", args[0], err)
	}
	return out, nil
}

func storeScope(name string) (string, error) {
	parts := strings.Split(name, "/")
	if path.Clean(name) == name && !strings.ContainsRune(name, 0) && !strings.HasSuffix(name, "/") {
		for _, part := range parts {
			if strings.EqualFold(part, ".git") {
				return "", fmt.Errorf("invalid store path %q", name)
			}
		}
		if len(parts) >= 2 && parts[0] == "user" {
			return "user", nil
		}
		if len(parts) >= 3 && parts[0] == "projects" {
			return strings.Join(parts[:2], "/"), nil
		}
	}
	return "", fmt.Errorf("invalid store path %q", name)
}

// Save replaces every scope represented in entries. Use SaveScope to clear a scope.
func (s *Store) Save(entries []StoreEntry, message, source string) (bool, error) {
	return s.save("", entries, message, source)
}

// SaveScope takes repository-relative entries belonging to scope.
func (s *Store) SaveScope(scope string, entries []StoreEntry, message, source string) (bool, error) {
	if got, err := storeScope(scope + "/file"); err != nil || got != scope {
		return false, fmt.Errorf("invalid scope %q", scope)
	}
	return s.save(scope, entries, message, source)
}

func (s *Store) save(scope string, entries []StoreEntry, message, source string) (bool, error) {
	if source != "external" && source != "wipnote" {
		return false, fmt.Errorf("invalid config source")
	}
	scopes := map[string]bool{}
	if scope != "" {
		scopes[scope] = true
	}
	files := map[string][]byte{}
	for _, e := range entries {
		key, err := storeScope(e.Path)
		if err != nil {
			return false, err
		}
		if scope != "" && key != scope {
			return false, fmt.Errorf("%q outside scope", e.Path)
		}
		if err := checkStoreJSON(e); err != nil {
			return false, err
		}
		scopes[key] = true
		files[e.Path] = e.Content
	}
	staged, err := s.git(nil, "diff", "--cached", "--name-only")
	if err != nil {
		return false, err
	}
	if len(staged) > 0 {
		return false, fmt.Errorf("config repo has staged changes")
	}
	names, err := s.writeScopes(scopes, files)
	if err != nil {
		return false, err
	}
	if _, err = s.git(names, "update-index", "--add", "--remove", "-z", "--stdin"); err != nil {
		return false, err
	}
	staged, err = s.git(nil, "diff", "--cached", "--name-only")
	if err != nil || len(staged) == 0 {
		return false, err
	}
	_, err = s.git(nil, "commit", "--no-gpg-sign", "-q", "-m", strings.TrimSpace(message)+"\n\nSource: "+source)
	return err == nil, err
}

func (s *Store) writeScopes(scopes map[string]bool, files map[string][]byte) ([]byte, error) {
	tracked, err := s.git(nil, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	var names bytes.Buffer
	for _, name := range strings.Split(string(tracked), "\x00") {
		scope, err := storeScope(name)
		if err != nil || !scopes[scope] {
			continue
		}
		if _, keep := files[name]; keep {
			continue
		}
		if err := s.checkLinks(name); err != nil {
			return nil, err
		}
		if err := os.Remove(filepath.Join(s.root, name)); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		names.WriteString(name + "\x00")
	}
	for name, data := range files {
		if err := s.checkLinks(name); err != nil {
			return nil, err
		}
		dest := filepath.Join(s.root, name)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, data, 0600); err != nil {
			return nil, err
		}
		names.WriteString(name + "\x00")
	}
	return names.Bytes(), nil
}

func (s *Store) checkLinks(name string) error {
	dir := s.root
	for _, part := range strings.Split(name, "/") {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in %q", name)
		}
	}
	return nil
}
