package paths

import (
	"crypto/sha256"
	"fmt"
)

// FamilyTaskID is the file stem shared by the task store and read-only hooks.
func FamilyTaskID(family string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(family)))
}
