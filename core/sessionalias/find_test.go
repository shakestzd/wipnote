package sessionalias

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A name moves from one session to another under one lock. A lookup in between
// would find both sessions or neither.
func TestFindWaitsForANamingInProgress(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Set(sidA, "review"); err != nil {
		t.Fatal(err)
	}
	release, err := s.lockNames()
	if err != nil {
		t.Fatal(err)
	}
	if ids, err := s.Bounded(20 * time.Millisecond).Find("review"); err == nil {
		t.Errorf("a lookup during a naming found %v", ids)
	}
	release()
	if ids, err := s.Find("review"); err != nil || !slices.Equal(ids, []string{sidA}) {
		t.Errorf("found %v, %v", ids, err)
	}
}

func TestFindCreatesNothing(t *testing.T) {
	s, dir := newStore(t)
	if ids, err := s.Find("review"); err != nil || len(ids) != 0 {
		t.Errorf("found %v, %v", ids, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, DirName)); !os.IsNotExist(err) {
		t.Errorf("a lookup made the alias folder: %v", err)
	}
}
