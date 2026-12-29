package retention

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/observe/otel/sink/ndjson"
)

// refuseLink refuses a session folder that is a link. Telemetry goes file by
// file, so a delete through a link would hit the files of another session.
func refuseLink(sessDir string) error {
	info, err := os.Lstat(sessDir)
	if err == nil && !info.IsDir() {
		return fmt.Errorf("session folder %s is not a real folder", filepath.Base(sessDir))
	}
	return nil
}

// RemoveTelemetry removes the events file and its marker, and keeps handoffs and
// other files in the session folder. It holds the lock of the telemetry writer,
// so no event arrives between confirm and the delete. An error from confirm
// stops the delete and comes back unchanged.
func RemoveTelemetry(sessDir string, confirm func() error) error {
	events := filepath.Join(sessDir, "events.ndjson")
	f, err := os.Open(events)
	if err != nil {
		return fmt.Errorf("open telemetry: %w", err)
	}
	defer f.Close()
	unlock, err := ndjson.Lock(f)
	if err != nil {
		return err
	}
	defer unlock()
	if err := confirm(); err != nil {
		return err
	}
	if err := refuseLink(sessDir); err != nil {
		return err
	}
	for _, path := range []string{events, filepath.Join(sessDir, ".index-offset")} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove telemetry: %w", err)
		}
	}
	// Remove only empty directories. Other session files may still be in use.
	_ = os.Remove(sessDir)
	return nil
}

// removeArchived removes the live telemetry that archivePath now holds. When the
// events file changed since before, the archive misses events: it goes instead.
func removeArchived(sessDir, archivePath string, before os.FileInfo) error {
	return RemoveTelemetry(sessDir, func() error {
		now, err := os.Stat(filepath.Join(sessDir, "events.ndjson"))
		if err == nil && os.SameFile(now, before) && now.Size() == before.Size() && now.ModTime().Equal(before.ModTime()) {
			return nil
		}
		_ = os.Remove(archivePath)
		return fmt.Errorf("session %s changed during the archive, so its events stay in place", filepath.Base(sessDir))
	})
}
