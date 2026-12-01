package main

import (
	"fmt"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/paths"
)

// moveItemLane moves the item's lane entry, or its lane pending marker, to
// trackID's lane before the item's track changes. A failure stops the track
// change, so the item and its entry stay in the old track together; a track
// change that left the entry behind is the defect this fixes (feat-7e33d2ab
// tenth review). The lane moves first: if the track write then fails, the
// next start of the item moves the entry back to the track it is still in.
// Kinds that never get a lane are left alone.
func moveItemLane(dir, typeName, id, trackID string) error {
	switch typeName {
	case "feature", "bug", "spike":
	default:
		return nil
	}
	if _, err := lane.MoveItem(paths.CodeRoot(filepath.Dir(dir)), dir, id, trackID); err != nil {
		return fmt.Errorf("move %s to track %s: its lane entry did not move, so the track is unchanged: %w", id, trackID, err)
	}
	return nil
}
