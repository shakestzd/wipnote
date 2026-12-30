package scratch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/secretscan"
)

// draft handles one authored document or script: it copies the file when it is
// new or changed and passes every check.
func (p *pass) draft(path, rel, kind string, info fs.FileInfo) {
	old := p.rows[rel]
	if old != nil && unchanged(old, info) {
		return
	}
	if info.Size() > p.lim.maxFile {
		p.skip(rel, kind, info, SkipOversize)
		return
	}
	if !p.fits(kind, info.Size()-savedSize(old)) {
		p.skip(rel, kind, info, SkipSessionCap)
		return
	}
	data, ok := readRegular(path, info, p.lim.maxFile)
	if !ok {
		return // unreadable or swapped under us: make no claim about it
	}
	switch {
	case int64(len(data)) > p.lim.maxFile:
		p.skip(rel, kind, info, SkipOversize)
	case IsBinary(data):
		p.skip(rel, kind, info, SkipBinary)
	case secretscan.Match(data):
		p.skip(rel, kind, info, SkipSecret)
	default:
		p.keep(rel, kind, info, data)
	}
}

// fits reports whether the session may hold grow more bytes of kind. Scripts may
// fill half of the cap and no more, so a pile of them always leaves room for a
// later document.
func (p *pass) fits(kind string, grow int64) bool {
	if kind == KindScript && p.usedBy[KindScript]+grow > p.lim.maxSession/2 {
		return false
	}
	return p.used+grow <= p.lim.maxSession
}

// keep saves data as the copy of rel, unless that copy already holds the same
// content or retention dropped it.
func (p *pass) keep(rel, kind string, info fs.FileInfo, data []byte) {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	old := p.rows[rel]
	if p.expired[hash] {
		p.listExpired(rel, kind, info, hash)
		return
	}
	if old != nil && old.Saved && old.SHA256 == hash {
		// Same content as the saved copy: only the file's time moved.
		old.MTime, old.State, old.SkipReason = stamp(info.ModTime()), StatePresent, ""
		return
	}
	if !p.dryRun {
		if err := p.write(rel, data); err != nil {
			p.failed = append(p.failed, fmt.Errorf("%s: %w", rel, err))
			return
		}
	}
	grow := int64(len(data)) - savedSize(old)
	p.used += grow
	p.usedBy[kind] += grow
	p.saved++
	row := Row{
		Path: rel, Kind: kind, Size: int64(len(data)), MTime: stamp(info.ModTime()),
		SHA256: hash, Saved: true, State: StatePresent, WorkItems: p.workItems(old),
	}
	if old != nil {
		row.Pinned = old.Pinned
	}
	p.rows[rel] = &row
}

// write stores data as the copy of rel.
func (p *pass) write(rel string, data []byte) error {
	dst := filepath.Join(p.sessionDir, "files", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return filelock.WriteFileAtomic(dst, data, 0o600)
}

// workItems is old's list plus the active item, each item once.
func (p *pass) workItems(old *Row) []string {
	items := []string{}
	if old != nil {
		items = append(items, old.WorkItems...)
	}
	if p.item == "" {
		return items
	}
	for _, it := range items {
		if it == p.item {
			return items
		}
	}
	return append(items, p.item)
}

// skip lists rel as not copied. A row with a saved copy keeps that copy's
// size, time and hash, and gains the reason the newer file was not copied:
// an older draft is worth more than none. An expired row is left alone.
func (p *pass) skip(rel, kind string, info fs.FileInfo, reason string) {
	old := p.rows[rel]
	if old != nil && old.State == StateExpired {
		return
	}
	if old != nil && old.Saved {
		old.SkipReason, old.State = reason, StatePresent
		return
	}
	row := Row{Path: rel, Kind: kind, MTime: stamp(info.ModTime()), SkipReason: reason, State: StatePresent, WorkItems: []string{}}
	if !info.IsDir() {
		row.Size = info.Size()
	}
	if old != nil {
		row.Pinned = old.Pinned
		row.WorkItems = append(row.WorkItems, old.WorkItems...)
	}
	p.rows[rel] = &row
}

// listExpired records that rel holds content retention already dropped. The
// row carries the hash so the next pass can tell without reading the file.
func (p *pass) listExpired(rel, kind string, info fs.FileInfo, hash string) {
	if old := p.rows[rel]; old != nil && old.State == StateExpired {
		return
	}
	p.rows[rel] = &Row{
		Path: rel, Kind: kind, Size: info.Size(), MTime: stamp(info.ModTime()),
		SHA256: hash, State: StateExpired, WorkItems: []string{},
	}
}

// listUnreached lists the entry the walk stopped at, when it has no row yet,
// so the manifest shows where the pass ended.
func (p *pass) listUnreached(rel string, d fs.DirEntry) {
	if p.rows[rel] != nil {
		return
	}
	row := Row{Path: rel, Kind: kindOf(rel), SkipReason: SkipBudget, State: StatePresent, WorkItems: []string{}}
	if d.IsDir() {
		row.Kind = KindOther
	}
	if info, err := d.Info(); err == nil {
		row.MTime = stamp(info.ModTime())
		if !info.IsDir() {
			row.Size = info.Size()
		}
	}
	p.rows[rel] = &row
}

// unchanged reports whether the file still matches its row, so the pass need
// not read it. A row skipped for budget or the session cap is tried again, and
// so is a script an older release listed as not authored.
func unchanged(old *Row, info fs.FileInfo) bool {
	if old.Size != info.Size() || old.MTime != stamp(info.ModTime()) {
		return false
	}
	if old.State == StateExpired {
		return true
	}
	switch old.SkipReason {
	case SkipBudget, SkipSessionCap:
		return false
	case SkipNotAuthored:
		return old.State == StatePresent && old.Kind != KindScript
	}
	return old.State == StatePresent
}

// savedSize is the bytes row's saved copy holds in the store.
func savedSize(r *Row) int64 {
	if r == nil || !r.Saved || r.State == StateExpired {
		return 0
	}
	return r.Size
}

// readRegular reads at most max+1 bytes of the regular file that info
// describes. It refuses a path that became a link or another file since the
// walk listed it, so the pass never follows a link.
func readRegular(path string, info fs.FileInfo, max int64) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, false
	}
	return data, true
}
