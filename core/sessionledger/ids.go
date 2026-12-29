package sessionledger

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/shakestzd/wipnote/core/graph"
	"github.com/shakestzd/wipnote/core/htmlledger"
)

// SessionIDs returns the id of every session the ledger names, also when the
// rest of its row does not parse. ReadAll skips such a row, and a caller that
// deletes what the ledger lacks would then delete a recorded session. An id or
// a file that cannot be read in full is an error. A missing file has no ids.
func (s *Store) SessionIDs() (map[string]bool, error) {
	ids := map[string]bool{}
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return ids, nil
	} else if err != nil {
		return nil, err
	}
	rows, err := tableRows(s.path, data)
	if err != nil {
		return nil, err
	}
	if !bytes.HasSuffix(data, []byte(ledgerFooter)) {
		return nil, fmt.Errorf("sessionledger: %s is damaged: its end is missing", s.path)
	}
	for i := range rows.Length() {
		row := rows.Eq(i)
		id := strings.TrimSpace(htmlledger.Attr(row, "data-session-id"))
		if id == "" {
			id = strings.TrimSpace(htmlledger.Attr(row, "data-run-of"))
		}
		if !graph.IsSessionShapedID(id) {
			return nil, fmt.Errorf("sessionledger: row %d of %s has no readable session id", i+1, s.path)
		}
		ids[id] = true
	}
	return ids, nil
}
