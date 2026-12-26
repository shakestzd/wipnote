package arch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStore_KeepsAFileWrittenDuringItsRemoval: an editor takes no lock, so it can
// put a new card file in place at any moment.
func TestStore_KeepsAFileWrittenDuringItsRemoval(t *testing.T) {
	const original = "name: card-one\nkind: decision\nbody: Old.\ncreated_by: test\n"
	store, err := NewStore(filepath.Join(t.TempDir(), ".wipnote"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.Dir(), "card-one.yaml")
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	card, err := store.Get("card-one")
	if err != nil {
		t.Fatal(err)
	}
	beforeCardRemoval = func() {
		if err := os.WriteFile(path, []byte("newer"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { beforeCardRemoval = func() {} })
	if err := store.Update(card); !errors.Is(err, errCardFileKept) {
		t.Errorf("Update error = %v, want the file reported as kept", err)
	}
	if data, err := os.ReadFile(path); string(data) != "newer" {
		t.Errorf("the new file is lost: %q, %v", data, err)
	}
}

// TestStore_KeepsLegacyFileEditedSinceRead: a write removes the old card file only
// while it holds the bytes that went into the ledger. A later edit stays on disk,
// and the caller hears about it.
func TestStore_KeepsLegacyFileEditedSinceRead(t *testing.T) {
	const original = "name: card-one\nkind: decision\nbody: Old.\ncreated_by: test\n"
	for name, tc := range map[string]struct {
		edit string
		kept bool
	}{
		"edited":    {strings.Replace(original, "Old.", "Edited by someone.", 1), true},
		"unchanged": {original, false},
	} {
		t.Run(name, func(t *testing.T) {
			store, err := NewStore(filepath.Join(t.TempDir(), ".wipnote"))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(store.Dir(), "card-one.yaml")
			writeFile := func(content string) {
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var announced []string
			OnCommit = func(_ string, rels []string, _ string) { announced = rels }
			t.Cleanup(func() { OnCommit = nil })
			writeFile(original)
			card, err := store.Get("card-one")
			if err != nil {
				t.Fatal(err)
			}
			writeFile(tc.edit)
			err = store.Update(card)

			if (err != nil) != tc.kept {
				t.Errorf("Update error = %v, want one only for an edited file", err)
			}
			data, readErr := os.ReadFile(path)
			if tc.kept && string(data) != tc.edit {
				t.Errorf("the edit is lost: %q, %v", data, readErr)
			}
			if !tc.kept && !os.IsNotExist(readErr) {
				t.Errorf("the migrated file should be gone, read error = %v", readErr)
			}
			if want := map[bool]int{true: 1, false: 2}[tc.kept]; len(announced) != want {
				t.Errorf("announced %v", announced)
			}
			if _, ok, err := store.getLedgerCard("card-one"); !ok || err != nil {
				t.Errorf("the card is not in the ledger: %v", err)
			}
		})
	}
}
