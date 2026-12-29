package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// undoRecord lies beside a backup and says which write the backup belongs to.
type undoRecord struct {
	Root, Scope, Rel string
	Backup           string // the file with the content before the write, "" when there was none
	Before, After    string // the hash of the content, "" when there was no file
	Tracked          bool
	Mode             fs.FileMode // of the file before the write
}

const undoExt = ".undo"

var undoName = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func contentHash(data []byte) string {
	if data == nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// backup keeps the whole file, secrets included, and the record for Undo, in
// a folder and in files that only this user can read.
func (c Config) backup(e Entry, live, next []byte) (id, file string, err error) {
	id = rand.Text()
	p := c.home.place()
	record := undoRecord{Root: c.root(e.Scope).real, Scope: e.Scope, Rel: e.rel, Before: contentHash(live), After: contentHash(next), Tracked: e.Tracked}
	if live != nil {
		record.Backup = id + path.Ext(e.rel)
		if record.Mode, err = c.root(e.Scope).place().mode(e.rel); err != nil {
			return "", "", err
		}
		if err := p.create(backupDir+"/"+record.Backup, live, privateMode); err != nil {
			return "", "", err
		}
		file = c.home.given + "/" + backupDir + "/" + record.Backup
	}
	data, err := json.Marshal(record)
	if err == nil {
		err = p.create(backupDir+"/"+id+undoExt, data, privateMode)
	}
	return id, file, err
}

// Undo takes back one write, named by Change.Undo. It is a write like every
// other, and only possible while the file is as the first write left it.
func (c Config) Undo(id string) (Change, error) {
	unlock, err := c.lock()
	if err != nil {
		return Change{}, err
	}
	defer unlock()
	record, err := c.undoRecord(id)
	if err != nil {
		return Change{}, err
	}
	e, live, err := c.undoTarget(record)
	if err != nil {
		return Change{}, err
	}
	if contentHash(live) != record.After {
		return Change{}, e.wrap(errors.New("the file changed since that write, so nothing was undone"))
	}
	var before []byte
	if record.Backup != "" {
		if before, err = c.home.place().read(backupDir + "/" + record.Backup); err != nil {
			return Change{}, err
		}
	}
	if contentHash(before) != record.Before {
		return Change{}, errors.New("the backup of this change is damaged")
	}
	return c.change(e, "undo "+c.storedName(e.src, e.rel), live, before, false)
}

func (c Config) undoRecord(id string) (undoRecord, error) {
	var record undoRecord
	if !undoName.MatchString(id) {
		return record, errors.New("give the name that the change printed after \"config undo\"")
	}
	data, err := c.home.place().read(backupDir + "/" + id + undoExt)
	if missing(err) {
		return record, errors.New("no change with this name")
	}
	if err != nil {
		return record, err
	}
	err = json.Unmarshal(data, &record)
	if backup := record.Backup; err != nil || backup != "" && (!strings.HasPrefix(backup, id+".") || strings.Contains(backup, "/")) {
		return record, errors.New("the record of this change is damaged")
	}
	return record, nil
}

// undoTarget is the file of the record and its content now, nil when it is gone.
func (c Config) undoTarget(record undoRecord) (Entry, []byte, error) {
	root := c.root(record.Scope)
	if root.real != record.Root {
		return Entry{}, nil, errors.New("this change belongs to another project; name that project with --project-dir")
	}
	src, rel, err := c.locate(root.given + "/" + record.Rel)
	if err != nil {
		return Entry{}, nil, err
	}
	one := []Entry{c.entry(src, rel)}
	if err := markTracked(one); err != nil {
		return Entry{}, nil, err
	}
	e := one[0]
	e.mode = record.Mode.Perm()
	live, err := c.read(e)
	if err != nil && !missing(err) {
		return e, nil, e.wrap(err)
	}
	return e, live, e.refuseTracked(record.Tracked)
}
