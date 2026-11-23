package oplog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// MaxClockAhead bounds how far past this machine's clock an incoming change may
// be. A change dated far in the future would win every later comparison.
const MaxClockAhead = 24 * time.Hour

// changeNameRe is <clock ms>-<counter>-<replica>-<content hash>.json.
var changeNameRe = regexp.MustCompile(`^(\d{13})-[0-9a-f]{4}-[0-9a-f]{8}-([0-9a-f]{12})\.json$`)

// OpsDir is the folder holding every record's changes in a store.
func OpsDir(storeDir string) string { return filepath.Join(storeDir, dirName) }

// ItemIDs lists the records that have a change folder in opsDir.
func ItemIDs(opsDir string) ([]string, error) {
	entries, err := os.ReadDir(opsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			ids = append(ids, e.Name())
		}
	}
	return ids, nil
}

// CopyChanges copies into toDir each change file of fromDir that toDir lacks,
// for the record itemID. Both are one record's change folders. A file is
// rejected, and reported, when its name is not a change name, its content does
// not match the hash in its name, it names another record, or its clock is more
// than MaxClockAhead past now. Change files are immutable, so a name present on
// both sides is never compared or replaced.
func CopyChanges(fromDir, toDir, itemID string, now time.Time) (copied int, rejected []string, err error) {
	entries, err := os.ReadDir(fromDir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, changeExt) || strings.HasPrefix(name, ".") {
			continue
		}
		dst := filepath.Join(toDir, name)
		if _, serr := os.Lstat(dst); serr == nil {
			continue
		}
		data, rerr := os.ReadFile(filepath.Join(fromDir, name))
		if rerr != nil {
			return copied, rejected, rerr
		}
		if why := invalidChange(name, data, itemID, now); why != "" {
			rejected = append(rejected, fmt.Sprintf("%s/%s: %s", itemID, name, why))
			continue
		}
		if err := os.MkdirAll(toDir, 0o755); err != nil {
			return copied, rejected, err
		}
		if err := filelock.WriteFileAtomic(dst, data, 0o644); err != nil {
			return copied, rejected, err
		}
		copied++
	}
	return copied, rejected, nil
}

// invalidChange says why a change file must not be taken in, or "".
func invalidChange(name string, data []byte, itemID string, now time.Time) string {
	m := changeNameRe.FindStringSubmatch(name)
	if m == nil {
		return "not a change file name"
	}
	sum := sha256.Sum256([]byte(strings.TrimSuffix(string(data), "\n")))
	if hex.EncodeToString(sum[:6]) != m[2] {
		return "content does not match the hash in its name"
	}
	var c Change
	if err := json.Unmarshal(data, &c); err != nil {
		return "not valid JSON"
	}
	if c.Item != itemID {
		return "names another item"
	}
	if !strings.HasPrefix(name, c.Clock+"-"+c.Replica+"-") {
		return "name does not match its clock and replica"
	}
	if wall, _ := strconv.ParseInt(m[1], 10, 64); wall > now.Add(MaxClockAhead).UnixMilli() {
		return "clock is too far in the future"
	}
	return ""
}
