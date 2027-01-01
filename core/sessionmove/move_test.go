package sessionmove

import (
	"os"
	"testing"
	"time"
)

func TestReviewBadRoutes(t *testing.T) {
	for _, data := range []string{"null", "{broken"} {
		t.Run(data, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(path(dir), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			moves, err := Read(dir)
			if err != nil || moves == nil || len(moves) != 0 {
				t.Errorf("unusable routes %v %v", moves, err)
			}
			if err := Save(dir, Move{From: "a", To: "b", ID: "first", At: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if got, err := Read(dir); err != nil || got["a"].To != "b" {
				t.Fatalf("recovery %v %v", got, err)
			}
		})
	}
}

func TestReviewRouteExpiry(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Move{From: "old", To: "gone", ID: "stale", At: time.Now().Add(-366 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(dir); err != nil || len(got) != 0 {
		t.Fatalf("stale routes %v %v", got, err)
	}
}

func TestReviewRouteIsExclusive(t *testing.T) {
	dir := t.TempDir()
	m := Move{From: "a", To: "b", ID: "first"}
	if err := Save(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, Move{From: "a", To: "c", ID: "second"}); err == nil {
		t.Fatal("replaced first route")
	}
	routes, err := Read(dir)
	if err != nil || routes["a"].To != "b" {
		t.Fatalf("lost first route %v %v", routes, err)
	}
}
