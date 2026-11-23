package workitem

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/oplog"
)

// Records that are not work item nodes sync as files (feat-f789689a). Their log
// is caught up when a sync runs, with the file's modification time as the
// clock, because their writers do not go through WriteNodeHTML.
//
//   - A whole file (a plan page, a plan's YAML, a track) is one value: the
//     later write wins.
//   - A ledger is a set of row lines. Each row is its own value, keyed by a hash
//     of the line, so two copies that append different rows keep them all. A
//     changed row is the removal of one line and the addition of another.

const (
	fileIDPrefix = "file~" // log id of a file record: the prefix and the path with ~ for /
	kindWhole    = "file"
	kindRows     = "rows"
	noRowsYet    = "it has no rows yet"
)

// syncFilePatterns lists the store files that sync, by path relative to the
// store, and how each merges. An incoming record must match one: a sync folder
// must never be able to write anywhere else.
var syncFilePatterns = []struct{ pattern, kind string }{
	{"plans/*.html", kindWhole},
	{"plans/*.yaml", kindWhole},
	{"tracks/*.html", kindWhole},
	{"sessions-ledger.html", kindRows},
	{"gate-ledger.html", kindRows},
	{"delegations-ledger.html", kindRows},
	{"claims/*.html", kindRows},
	{"runs/*.html", kindRows},
}

// rowTimeRe finds the first timestamp in a ledger row, which orders new rows.
var rowTimeRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[0-9.]*Z`)

func fileLogID(rel string) string { return fileIDPrefix + strings.ReplaceAll(rel, "/", "~") }

// syncFileKind returns how the store file rel merges, or "" when it does not
// sync.
func syncFileKind(rel string) string {
	if rel != filepath.ToSlash(filepath.Clean(rel)) || strings.Contains(rel, "..") || strings.HasPrefix(rel, "/") {
		return ""
	}
	for _, p := range syncFilePatterns {
		if ok, _ := filepath.Match(p.pattern, rel); ok {
			return p.kind
		}
	}
	return ""
}

// syncFileRels lists the store files to sync: every local one, and every one
// with changes in the store's log or in the folder. It also counts the
// folder's file records that this store does not sync.
func syncFileRels(storeDir, exchangeDir string) (rels []string, skipped int, err error) {
	seen := map[string]bool{}
	for _, p := range syncFilePatterns {
		files, gerr := filepath.Glob(filepath.Join(storeDir, filepath.FromSlash(p.pattern)))
		if gerr != nil {
			return nil, 0, gerr
		}
		for _, f := range files {
			rel, _ := filepath.Rel(storeDir, f)
			seen[filepath.ToSlash(rel)] = true
		}
	}
	for i, dir := range []string{oplog.OpsDir(storeDir), exchangeDir} {
		ids, lerr := oplog.ItemIDs(dir)
		if lerr != nil {
			return nil, 0, lerr
		}
		for _, id := range ids {
			if !strings.HasPrefix(id, fileIDPrefix) {
				continue
			}
			rel := strings.ReplaceAll(strings.TrimPrefix(id, fileIDPrefix), "~", "/")
			if syncFileKind(rel) == "" || fileLogID(rel) != id {
				if i == 1 {
					skipped++
				}
				continue
			}
			seen[rel] = true
		}
	}
	for rel := range seen {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	return rels, skipped, nil
}

// syncFile merges one store file with the folder, in the same four steps as a
// work item: log the local file, take changes in, write the file, send changes.
func syncFile(storeDir, exchangeDir, rel string, r *SyncReport) error {
	kind, id := syncFileKind(rel), fileLogID(rel)
	path := filepath.Join(storeDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// The sidecar lock both the ledger writers and the plan writers take.
	defer filelock.Guard(path)()

	data, rerr := os.ReadFile(path)
	exists := rerr == nil
	if rerr != nil && !os.IsNotExist(rerr) {
		return rerr
	}
	if exists {
		if ok, err := logLocalFile(storeDir, rel, path, data, r); err != nil || !ok {
			return err
		}
	}
	local, remote := oplog.Dir(storeDir, id), filepath.Join(exchangeDir, id)
	got, rejected, err := oplog.CopyChanges(remote, local, id, time.Now())
	r.Rejected = append(r.Rejected, rejected...)
	if err != nil {
		return err
	}
	r.Received += got
	if got > 0 {
		changes, err := oplog.Load(storeDir, id)
		if err != nil {
			return err
		}
		out, why := renderFile(kind, oplog.Replay(changes), data, exists)
		if why != "" {
			return fmt.Errorf("the merged log of %s is unusable: %s", rel, why)
		}
		if !exists || string(out) != string(data) {
			if err := filelock.WriteFileAtomic(path, out, 0o644); err != nil {
				return err
			}
			r.Updated = append(r.Updated, rel)
		}
	}
	sent, _, err := oplog.CopyChanges(local, remote, id, time.Now())
	r.Sent += sent
	return err
}

// logLocalFile catches the file's log up with its bytes, dated by the file's
// modification time. It reports false when the file cannot sync this time.
func logLocalFile(storeDir, rel, path string, data []byte, r *SyncReport) (bool, error) {
	id := fileLogID(rel)
	state, why := fileState(syncFileKind(rel), data, storeDir, id)
	if why == noRowsYet {
		return false, nil // nothing to merge into until the ledger has a row
	}
	if why != "" {
		r.Rejected = append(r.Rejected, fmt.Sprintf("%s: not synced: %s", rel, why))
		return false, nil
	}
	at := time.Now()
	if fi, err := os.Stat(path); err == nil {
		at = fi.ModTime()
	}
	_, err := oplog.RecordAt(storeDir, id, state, at)
	return err == nil, err
}

// fileState turns a file's bytes into the state its log holds, or says why the
// file cannot sync.
func fileState(kind string, data []byte, storeDir, id string) (map[string]any, string) {
	if !utf8.Valid(data) {
		return nil, "it is not text"
	}
	if kind == kindWhole {
		return map[string]any{"kind": kindWhole, "content": string(data)}, ""
	}
	header, rows, footer, why := splitLedger(string(data))
	if why != "" {
		return nil, why
	}
	// The header and footer are logged once. Each copy keeps its own after that:
	// the ledger writers match the footer byte for byte.
	var prev map[string]any
	if changes, err := oplog.Load(storeDir, id); err == nil {
		if prev = oplog.Replay(changes); prev != nil {
			if h, ok := prev["header"].(string); ok {
				header = h
			}
			if f, ok := prev["footer"].(string); ok {
				footer = f
			}
		}
	}
	set := map[string]any{}
	var order []any
	for _, row := range rows {
		set[rowKey(row)] = row
		order = append(order, rowKey(row))
	}
	// The row order is logged once too, so a new copy starts with the rows in
	// the order the first copy had. Logging it on every sync would make two
	// copies with different orders trade changes for ever.
	if prev != nil && prev["order"] != nil {
		order, _ = prev["order"].([]any)
	}
	state := map[string]any{"kind": kindRows, "header": header, "footer": footer, "order": order}
	if len(set) > 0 {
		state["rows"] = set
	}
	return state, ""
}

// renderFile builds the file's bytes from its merged state. current is the
// file as it is now, when exists.
func renderFile(kind string, state map[string]any, current []byte, exists bool) ([]byte, string) {
	if state == nil || state["kind"] != kind {
		return nil, "it holds no state of the expected kind"
	}
	if kind == kindWhole {
		content, ok := state["content"].(string)
		if !ok {
			return nil, "it holds no content"
		}
		return []byte(content), ""
	}
	return renderLedger(state, current, exists)
}

// renderLedger builds a ledger from its merged rows. An existing ledger keeps
// its own header, footer and row order. A new one takes the logged ones.
func renderLedger(state map[string]any, current []byte, exists bool) ([]byte, string) {
	header, _ := state["header"].(string)
	footer, _ := state["footer"].(string)
	merged, _ := state["rows"].(map[string]any)
	var kept []string
	if exists {
		h, rows, f, why := splitLedger(string(current))
		if why != "" {
			return nil, why
		}
		header, footer, kept = h, f, rows
	} else {
		order, _ := state["order"].([]any)
		for _, k := range order {
			key, _ := k.(string)
			if row, ok := merged[key].(string); ok && isLedgerRow(row) {
				kept = append(kept, row)
			}
		}
	}
	var out []string
	have := map[string]bool{}
	for _, row := range kept {
		if k := rowKey(row); merged[k] != nil && !have[k] {
			have[k] = true
			out = append(out, row)
		}
	}
	var b strings.Builder
	b.WriteString(header)
	for _, row := range append(out, newLedgerRows(merged, have)...) {
		b.WriteString(row)
		b.WriteString("\n")
	}
	b.WriteString(footer)
	return []byte(b.String()), ""
}

// newLedgerRows returns the merged rows not in have. They go after the kept
// rows, oldest first by the first timestamp in the row, so a run's start row
// stays before its end row.
func newLedgerRows(merged map[string]any, have map[string]bool) []string {
	var added []string
	for k, v := range merged {
		if row, ok := v.(string); ok && !have[k] && isLedgerRow(row) && rowKey(row) == k {
			added = append(added, row)
		}
	}
	sort.Slice(added, func(i, j int) bool {
		ti, tj := rowTimeRe.FindString(added[i]), rowTimeRe.FindString(added[j])
		if ti != tj {
			return ti < tj
		}
		return added[i] < added[j]
	})
	return added
}

// splitLedger splits a ledger document into its header, its row lines (without
// the newline) and its footer. It refuses a document with a torn row or with
// other content between rows, so a sync never rewrites a ledger it cannot read
// back exactly.
func splitLedger(doc string) (header string, rows []string, footer string, why string) {
	lines := strings.SplitAfter(doc, "\n")
	first, last := -1, -1
	for i, line := range lines {
		if strings.HasPrefix(line, "<tr ") {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return "", nil, "", noRowsYet
	}
	for _, line := range lines[first : last+1] {
		if !strings.HasSuffix(line, "\n") || !isLedgerRow(strings.TrimSuffix(line, "\n")) {
			return "", nil, "", "it has a torn row or other content between rows"
		}
		rows = append(rows, strings.TrimSuffix(line, "\n"))
	}
	return strings.Join(lines[:first], ""), rows, strings.Join(lines[last+1:], ""), ""
}

func isLedgerRow(line string) bool {
	return strings.HasPrefix(line, "<tr ") && strings.HasSuffix(line, "</tr>") && !strings.Contains(line, "\n")
}

func rowKey(row string) string {
	sum := sha256.Sum256([]byte(row))
	return hex.EncodeToString(sum[:8])
}
