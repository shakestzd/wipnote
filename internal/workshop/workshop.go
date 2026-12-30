// Package workshop keeps each project's drafts, documents and small tools in one
// lasting place, <root>/<project>/<name>/, and searches all of them. A session
// that needs a tool finds the one an earlier session made. The caller names the
// project; the package knows no store and no git.
package workshop

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// metaName is the file in an entry's folder that holds its Entry.
const metaName = "workshop.json"

// Reasons New refuses an entry, and Get finds none.
var (
	ErrName     = errors.New("workshop: a name is 1 to 64 letters, digits, '.', '_' or '-', and starts with a letter or digit")
	ErrPurpose  = errors.New("workshop: a purpose is one line that says what the entry is for")
	ErrNotFound = errors.New("workshop: no such entry")
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Entry is one draft or tool.
type Entry struct {
	Name      string    `json:"name"`
	Purpose   string    `json:"purpose"`
	Project   string    `json:"project"` // the code root of the project that made it
	WorkItem  string    `json:"work_item,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Path      string    `json:"path,omitempty"` // the folder; set on reading, never stored
}

// PurposeText is the purpose, or words that say none was recorded.
func (e Entry) PurposeText() string {
	if e.Purpose == "" {
		return "(no purpose recorded)"
	}
	return e.Purpose
}

// TakenError refuses a name that is in use, and carries the entry that has it.
type TakenError struct{ Entry Entry }

func (e *TakenError) Error() string {
	return fmt.Sprintf("workshop: %q exists already: %s\n  purpose: %s\nExtend that one, or choose another name.",
		e.Entry.Name, e.Entry.Path, e.Entry.PurposeText())
}

// Store is the workshop folder that holds one folder per project.
type Store struct{ Dir string }

// New makes the folder for e in the project's folder and records e in it.
func (s Store) New(project string, e Entry) (Entry, error) {
	e.Purpose = strings.TrimSpace(e.Purpose)
	if !safeName.MatchString(e.Name) {
		return Entry{}, fmt.Errorf("%w: got %q", ErrName, e.Name)
	}
	if e.Purpose == "" || strings.ContainsAny(e.Purpose, "\r\n") {
		return Entry{}, ErrPurpose
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, project), 0o700); err != nil {
		return Entry{}, fmt.Errorf("workshop: make the project folder: %w", err)
	}
	dir := filepath.Join(s.Dir, project, e.Name)
	// Mkdir and not a look first: of two sessions at once, one gets the name.
	if err := os.Mkdir(dir, 0o700); errors.Is(err, os.ErrExist) {
		old, readErr := s.Get(project, e.Name)
		return Entry{}, errors.Join(&TakenError{Entry: old}, readErr)
	} else if err != nil {
		return Entry{}, fmt.Errorf("workshop: make the entry folder: %w", err)
	}
	e.Path = ""
	if err := writeMeta(dir, e); err != nil {
		return Entry{}, errors.Join(err, os.Remove(dir))
	}
	e.Path = dir
	return e, nil
}

func writeMeta(dir string, e Entry) error {
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return fmt.Errorf("workshop: encode the record: %w", err)
	}
	if err := filelock.WriteFileAtomic(filepath.Join(dir, metaName), append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("workshop: write the record: %w", err)
	}
	return nil
}

// Get reads one entry. A folder without a record is an entry with no purpose. A
// record that cannot be read is an error, beside an entry with name and path.
func (s Store) Get(project, name string) (Entry, error) {
	if !safeName.MatchString(name) {
		return Entry{}, fmt.Errorf("%w: got %q", ErrName, name)
	}
	bare := Entry{Name: name, Path: filepath.Join(s.Dir, project, name)}
	if _, err := os.Stat(bare.Path); errors.Is(err, os.ErrNotExist) {
		return Entry{}, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	file := filepath.Join(bare.Path, metaName)
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return bare, nil
	}
	if err != nil {
		return bare, fmt.Errorf("workshop: read the record: %w", err)
	}
	e := bare
	if err := json.Unmarshal(data, &e); err != nil {
		return bare, fmt.Errorf("workshop: parse %s: %w", file, err)
	}
	e.Name, e.Path = bare.Name, bare.Path // the folder decides, not its record
	return e, nil
}

// ListProject reads the entries of one project, by name. The error names each
// record that could not be read; every entry is returned beside it.
func (s Store) ListProject(project string) ([]Entry, error) {
	names, err := folders(filepath.Join(s.Dir, project))
	if err != nil {
		return nil, err
	}
	var entries []Entry
	var problems []error
	for _, name := range names {
		if !safeName.MatchString(name) {
			continue // made by hand, and no command could name it
		}
		e, err := s.Get(project, name)
		if err != nil {
			problems = append(problems, err)
		}
		if e.Path != "" {
			entries = append(entries, e)
		}
	}
	return entries, errors.Join(problems...)
}

// List reads the entries of every project, as ListProject reads one.
func (s Store) List() ([]Entry, error) {
	projects, err := folders(s.Dir)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	var problems []error
	for _, project := range projects {
		found, err := s.ListProject(project)
		entries, problems = append(entries, found...), append(problems, err)
	}
	return entries, errors.Join(problems...)
}

// folders names the folders in dir, in order. A missing dir holds none.
func folders(dir string) ([]string, error) {
	items, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("workshop: list %s: %w", dir, err)
	}
	var names []string
	for _, item := range items {
		if item.IsDir() {
			names = append(names, item.Name())
		}
	}
	return names, nil
}
