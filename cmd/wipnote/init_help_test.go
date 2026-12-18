package main

import (
	"strings"
	"testing"
)

// The help states what makes an in-repo .wipnote/ a store, so an owner can
// tell why a stray folder no longer hides the app-owned one (bug-3b6dcfb8).
func TestInitHelp_StatesWhatMakesAStore(t *testing.T) {
	help := initCmd().Long
	for _, want := range []string{"features/", "styles.css", "runtime files", "guard profile", "is not a store"} {
		if !strings.Contains(help, want) {
			t.Errorf("init --help lacks %q:\n%s", want, help)
		}
	}
}
