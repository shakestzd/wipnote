// Package gitlink ties work items to git from the store's side. In a repo that
// is shared with people who do not use wipnote, no work item id may reach a
// branch name, a commit message or the code. The store then records which
// branch belongs to which item, and git itself says which commits that is.
package gitlink

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
)

type config struct {
	ItemIDs *bool `json:"itemIds"`
}

// IDsAllowed reports whether work item ids may appear in the git history of
// the project whose store belongs to owner. git.itemIds in the layered config
// decides. Without it, ids stay out of a repo served by an app-owned store,
// whose promise is that the repo shows no trace of wipnote.
func IDsAllowed(owner string) bool {
	owner, _ = paths.Roots(owner)
	var c config
	paths.ReadLayeredConfig(owner, paths.LayeredOptions{Section: "git"}, &c)
	if c.ItemIDs != nil {
		return *c.ItemIDs
	}
	return !paths.IsExternalStore(owner)
}

const idPattern = `(?i)(?:feat|bug|spk|trk|plan|pln|spec)-[0-9a-f]{8}`

var (
	idRe = regexp.MustCompile(idPattern)
	// bracketedRe matches an id with the brackets or colon around it.
	bracketedRe = regexp.MustCompile(`[ \t]*[(\[]?` + idPattern + `[)\]]?:?`)
)

// IDIn returns the first text shaped like an item id, or "". It does not ask
// whether a store holds the item; ItemIDIn does.
func IDIn(text string) string { return idRe.FindString(text) }

// ItemIDIn returns the first id in text that names an item in owner's store,
// or "". A look-alike that names nothing here is not wipnote's.
func ItemIDIn(owner, text string) string {
	for _, id := range idRe.FindAllString(text, -1) {
		if id = strings.ToLower(id); ItemPath(owner, id) != "" {
			return id
		}
	}
	return ""
}

// ItemPath returns the file of id in owner's store, or "". It also finds a
// track that is a folder with an index.html.
func ItemPath(owner, id string) string {
	dir := filepath.Join(owner, ".wipnote")
	if path := workitem.NodePath(dir, id); path != "" {
		return path
	}
	path := filepath.Join(dir, "tracks", id, "index.html")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// StripIDs takes the ids of owner's items out of text, with the brackets
// around them.
func StripIDs(owner, text string) string {
	return bracketedRe.ReplaceAllStringFunc(text, func(m string) string {
		if ItemIDIn(owner, m) != "" {
			return ""
		}
		return m
	})
}
