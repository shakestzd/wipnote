package sessionledger

import (
	"bytes"
	"fmt"
	"os"

	"github.com/PuerkitoBio/goquery"
)

// rowTag starts every ledger row. Attribute values and cells are escaped, so it
// never stands inside a row.
const rowTag = "<tr "

// tableRows returns every row of the ledger in data, also a row that is no
// valid record. The result matches the rowTags in data one to one. When a torn
// row hides another one they differ, and the ledger counts as damaged.
func tableRows(path string, data []byte) (*goquery.Selection, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("sessionledger: parse %s: %w", path, err)
	}
	rows := doc.Find("table[data-session-ledger] tbody tr")
	if rows.Length() != bytes.Count(data, []byte(rowTag)) {
		return nil, fmt.Errorf("sessionledger: %s is damaged: a torn row hides another row", path)
	}
	return rows, nil
}

// unreadRows returns the bytes of every row in path that records do not stand
// for: a row or run event that does not parse, and a run event of a session
// that is not in records. Such a row can still name a session, and orphan
// cleanup protects a session only while the ledger names it.
func unreadRows(path string, records []Record) ([][]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	data = dropTornTail(data)
	rows, err := tableRows(path, data)
	if err != nil {
		return nil, err
	}
	var unread [][]byte
	pieces := bytes.Split(data, []byte(rowTag))[1:]
	for i, piece := range pieces {
		var c rowCollector
		c.add(rows.Eq(i))
		if len(c.records) == 1 {
			continue
		}
		if len(c.events) == 1 {
			if _, idx := findRecord(records, c.ids[0]); idx >= 0 {
				continue
			}
		}
		unread = append(unread, append([]byte(rowTag), rowBytes(piece)...))
	}
	return unread, nil
}

// rowBytes cuts what follows the last row off piece, and ends it with a newline
// so that the next row starts on its own line.
func rowBytes(piece []byte) []byte {
	if end := bytes.Index(piece, []byte("</tbody>")); end >= 0 {
		piece = piece[:end]
	} else if nl := bytes.LastIndexByte(piece, '\n'); nl >= 0 {
		piece = piece[:nl+1]
	}
	if !bytes.HasSuffix(piece, []byte("\n")) {
		piece = append(bytes.Clone(piece), '\n')
	}
	return piece
}

// dropTornTail drops an unfinished tag at the end of the file. A crash during an
// append leaves one, and the next append drops it in the same way.
func dropTornTail(data []byte) []byte {
	last := bytes.LastIndex(data, []byte(rowTag))
	if last >= 0 && !bytes.Contains(data[last:], []byte(">")) {
		return data[:last]
	}
	return data
}
