// Package webcache reads web pages whole and keeps a dated copy of each one.
//
// A page is fetched once, converted to Markdown, and stored with its address,
// the dates it was fetched and last checked, and the validators its server
// sent. A later request for the same address reads the copy while it is fresh
// and asks the server whether it changed once it is not. Nothing here sends a
// page's address anywhere but to the page's own server.
package webcache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Page formats: what the server sent, and so how the Markdown was made.
const (
	FormatMarkdown = "markdown" // the server sent Markdown, kept as sent
	FormatHTML     = "html"     // converted from HTML
	FormatText     = "text"     // any other text, kept as sent
)

// Entry is one cached page: where it came from, when, and what was kept.
type Entry struct {
	ID  string `json:"id"`
	URL string `json:"url"`
	// FinalURL is the address after redirects, when it differs from URL.
	FinalURL string `json:"final_url,omitempty"`
	Title    string `json:"title,omitempty"`
	// FirstFetched is when the page first entered the cache. FetchedAt is when
	// the kept content was downloaded. CheckedAt is the last time the server
	// was asked, whether or not the content had changed.
	FirstFetched time.Time `json:"first_fetched"`
	FetchedAt    time.Time `json:"fetched_at"`
	CheckedAt    time.Time `json:"checked_at"`
	ContentType  string    `json:"content_type,omitempty"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
	// SHA256 is the hash of the body as the server sent it.
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
	Words  int    `json:"words"`
	Lines  int    `json:"lines"`
	Format string `json:"format"`
	// Whole is true when the Markdown holds the whole body, menus included.
	Whole bool `json:"whole,omitempty"`
	// Truncated is true when the body was longer than MaxBytes and was cut.
	Truncated bool `json:"truncated,omitempty"`
	// Changes counts the times a later fetch found different content.
	Changes int `json:"changes,omitempty"`
	// Queries are the searches that led to this page, as the caller gave them.
	Queries []string `json:"queries,omitempty"`
}

// Store is a folder of cached pages, one sub-folder per address.
type Store struct{ Dir string }

// Normalize is the form of an address the cache keys on: http or https, a
// lower-case host, no fragment, and "/" for an empty path.
func Normalize(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("parse %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%q: only http and https addresses can be fetched", raw)
	}
	if u.Host == "" {
		return "", fmt.Errorf("%q: the address has no host", raw)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

// ID is the folder name for a normalized address.
func ID(normalized string) string {
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:8])
}

func (s Store) pageDir(id string) string { return filepath.Join(s.Dir, "pages", id) }

// PagePath is the file that holds an entry's Markdown.
func (s Store) PagePath(e *Entry) string { return filepath.Join(s.pageDir(e.ID), "page.md") }

// RawPath is the file that holds an entry's body as the server sent it.
func (s Store) RawPath(e *Entry) string { return filepath.Join(s.pageDir(e.ID), "raw") }

// Load reads the entry for an address. ok is false when the cache has none.
func (s Store) Load(normalized string) (entry *Entry, ok bool) {
	return s.loadID(ID(normalized))
}

func (s Store) loadID(id string) (*Entry, bool) {
	data, err := os.ReadFile(filepath.Join(s.pageDir(id), "meta.json"))
	if err != nil {
		return nil, false
	}
	var e Entry
	if json.Unmarshal(data, &e) != nil || e.ID != id {
		return nil, false
	}
	return &e, true
}

// Lookup finds an entry by address or by id.
func (s Store) Lookup(ref string) (*Entry, bool) {
	if normalized, err := Normalize(ref); err == nil {
		return s.Load(normalized)
	}
	return s.loadID(strings.TrimSpace(ref))
}

// Save writes an entry with its raw body and its Markdown. A nil raw or text
// leaves that file as it is, which is what a revalidation needs.
func (s Store) Save(e *Entry, raw, text []byte) error {
	dir := s.pageDir(e.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	meta, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	files := []struct {
		name string
		data []byte
	}{{"raw", raw}, {"page.md", text}, {"meta.json", append(meta, '\n')}}
	for _, f := range files {
		if f.data == nil {
			continue
		}
		if err := writeAtomic(filepath.Join(dir, f.name), f.data); err != nil {
			return err
		}
	}
	return nil
}

// writeAtomic writes data beside path and renames it into place, so a reader
// never sees half a file.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// List returns every entry, the most recently fetched first.
func (s Store) List() ([]Entry, error) {
	dirs, err := os.ReadDir(filepath.Join(s.Dir, "pages"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, d := range dirs {
		if e, ok := s.loadID(d.Name()); ok {
			entries = append(entries, *e)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].FetchedAt.After(entries[j].FetchedAt) })
	return entries, nil
}

// Remove deletes one cached page.
func (s Store) Remove(e *Entry) error { return os.RemoveAll(s.pageDir(e.ID)) }
