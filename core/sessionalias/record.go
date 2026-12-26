// Package sessionalias keeps the one name wipnote owns for each session, in
// .wipnote/session-aliases/<session-id>.json. It sits beside history: it never
// edits a transcript, the ledger, an event log, a session folder or the
// session family index.
package sessionalias

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/slug"
)

const (
	// DirName is the folder inside .wipnote/ that holds the records.
	DirName = "session-aliases"
	// MaxAliasRunes is the width of a session title and a herdr pane label.
	MaxAliasRunes = slug.TitleWidth

	// SourceAuto marks an alias wipnote generated, SourceManual one a person set.
	SourceAuto   = "auto"
	SourceManual = "manual"
)

// Record is the alias of one session. Locked keeps automatic writes out.
type Record struct {
	SessionID string    `json:"session_id"`
	Alias     string    `json:"alias"`
	Source    string    `json:"source"`
	Locked    bool      `json:"locked"`
	Revision  int       `json:"revision"`
	UpdatedAt time.Time `json:"updated_at"`
	WorkItem  string    `json:"work_item"`
	Track     string    `json:"track"`
	Family    string    `json:"family"`
	Worker    string    `json:"worker"`
	// SourceAt is when the transcript title behind the alias was current.
	SourceAt time.Time `json:"source_at,omitzero"`
	// SourceLen is how much of that transcript was read, in bytes. A title line
	// has no time, so the longer of two reads with one SourceAt is the newer.
	SourceLen int64 `json:"source_len,omitzero"`
	// Stale marks a name from a work item that was deleted. Any topic replaces it.
	Stale bool `json:"stale,omitzero"`
}

// validate rejects a decoded file that is not a record, such as null or {}.
func (r Record) validate() error {
	if r.SessionID == "" {
		return errors.New("record has no session id")
	}
	return ValidateAlias(r.Alias)
}

// ValidateAlias accepts one non-blank line of at most MaxAliasRunes runes with
// no control characters.
func ValidateAlias(alias string) error {
	switch {
	case strings.TrimSpace(alias) == "":
		return errors.New("alias is empty")
	case !utf8.ValidString(alias):
		return errors.New("alias is not valid UTF-8")
	case utf8.RuneCountInString(alias) > MaxAliasRunes:
		return fmt.Errorf("alias is longer than %d characters", MaxAliasRunes)
	case strings.IndexFunc(alias, breaksLine) >= 0:
		return errors.New("alias must be one line with no control characters")
	}
	return nil
}

func breaksLine(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp)
}

// validateSessionID rejects anything that is not a plain file name, so an id
// cannot walk out of the alias folder.
func validateSessionID(id string) error {
	if id == "" || id == "." || id == ".." || id != filepath.Base(id) || strings.ContainsAny(id, "/\\\x00") {
		return fmt.Errorf("invalid session id %q", id)
	}
	return nil
}
