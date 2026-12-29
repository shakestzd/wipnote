package retention

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ExtractArchive joins the archive parts of a session back into
// .wipnote/sessions/<sid>/events.ndjson so the indexer can pick it up on next
// replay. The live file changes only after every part was read.
func ExtractArchive(wipnoteDir, sessionID string) error {
	if err := ValidateSessionID(sessionID); err != nil {
		return err
	}
	parts, err := archiveParts(filepath.Join(wipnoteDir, "archive"), sessionID)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		return fmt.Errorf("archive not found for session %s", sessionID)
	}
	sessDir := filepath.Join(wipnoteDir, "sessions", sessionID)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		return fmt.Errorf("create session dir: %w", err)
	}
	tmp, err := os.CreateTemp(sessDir, ".restore-*")
	if err != nil {
		return fmt.Errorf("create restore file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		_ = os.Remove(sessDir) // only when the restore failed and left it empty
	}()
	for _, part := range parts {
		if err := addPart(tmp, part, sessionID); err != nil {
			return err
		}
	}
	return overwrite(filepath.Join(sessDir, "events.ndjson"), tmp)
}

// overwrite copies src into path. It keeps the file itself, because a running
// collector holds it open and would go on writing to a replaced one.
func overwrite(path string, src *os.File) error {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open events file: %w", err)
	}
	if _, err := io.Copy(out, src); err != nil {
		_ = out.Close()
		return fmt.Errorf("restore events file: %w", err)
	}
	return out.Close()
}

// addPart appends the events of one part to dst. A session that was restored
// and archived again has its earlier events in front of the later part, so only
// what dst lacks is added.
func addPart(dst *os.File, part, sessionID string) error {
	repeats := false
	err := readEvents(part, sessionID, func(events io.Reader) (err error) {
		if repeats, err = startsWith(events, dst); err != nil || !repeats {
			return err
		}
		_, err = io.Copy(dst, events)
		return err
	})
	if err != nil || repeats {
		return err
	}
	return readEvents(part, sessionID, func(events io.Reader) error {
		if _, err := dst.Seek(0, io.SeekEnd); err != nil {
			return err
		}
		_, err := io.Copy(dst, events)
		return err
	})
}

// startsWith reports whether events begins with all of have. When it does, both
// readers stand right after that beginning.
func startsWith(events io.Reader, have *os.File) (bool, error) {
	if _, err := have.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	want, got := make([]byte, 32<<10), make([]byte, 32<<10)
	for {
		n, err := io.ReadFull(have, want)
		if n == 0 {
			if err == io.EOF {
				return true, nil
			}
			return false, err
		}
		m, err := io.ReadFull(events, got[:n])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return false, err
		}
		if !bytes.Equal(want[:n], got[:m]) {
			return false, nil
		}
	}
}

// readEvents passes the events entry of one archive part to use.
func readEvents(part, sessionID string, use func(io.Reader) error) error {
	f, err := os.Open(part)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("gzip reader: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	found := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}
		if hdr.Name != sessionID+"/events.ndjson" {
			continue
		}
		found = true
		if err := use(tr); err != nil {
			return fmt.Errorf("extract %s: %w", hdr.Name, err)
		}
	}
	if !found {
		return fmt.Errorf("archive %s holds no events for session %s", filepath.Base(part), sessionID)
	}
	return nil
}

// archiveParts lists the archive files of one session, oldest month first.
func archiveParts(root, id string) ([]string, error) {
	months, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var parts []string
	for _, month := range months {
		if !month.IsDir() {
			continue
		}
		dir := filepath.Join(root, month.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(filepath.Join(dir, id+".tar.gz")); err == nil {
			parts = append(parts, filepath.Join(dir, id+".tar.gz"))
		}
		for _, file := range files {
			if isLaterPart(file.Name(), id) {
				parts = append(parts, filepath.Join(dir, file.Name()))
			}
		}
	}
	return parts, nil
}

// isLaterPart reports whether name is <id>.part-NNNNNN.tar.gz, as writeArchivePart names it.
func isLaterPart(name, id string) bool {
	digits, ok := strings.CutPrefix(name, id+".part-")
	n, err := strconv.Atoi(strings.TrimSuffix(digits, ".tar.gz"))
	return ok && err == nil && n > 0 && name == fmt.Sprintf("%s.part-%06d.tar.gz", id, n)
}
