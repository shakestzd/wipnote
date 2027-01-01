package sessionmove

import (
	"os"
	"testing"
	"time"
)

func TestReviewBadRoutes(t *testing.T) {
	for _, data := range []string{"null", "{broken", `{"a":{"From":"a","To":"b"}}`, `{"a":{"From":"a","To":"b","ID":"x"}}`} {
		t.Run(data, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(path(dir), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Read(dir); err == nil {
				t.Error("missing damage report")
			}
			if err := Save(dir, Move{From: "a", To: "b", ID: "first", At: time.Now()}); err == nil {
				t.Fatal("overwrote damaged index")
			}
			if b, err := os.ReadFile(path(dir) + ".corrupt"); err != nil || string(b) != data {
				t.Fatal(string(b), err)
			}
			if err := Save(dir, Move{From: "a", To: "b", ID: "first", At: time.Now()}); err == nil {
				t.Fatal("unresolved damage allowed another write")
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
	m := Move{From: "a", To: "b", ID: "first", At: time.Now()}
	if err := Save(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, Move{From: "a", To: "c", ID: "second", At: time.Now()}); err == nil {
		t.Fatal("replaced first route")
	}
	routes, err := Read(dir)
	if err != nil || routes["a"].To != "b" {
		t.Fatalf("lost first route %v %v", routes, err)
	}
}

func TestRejectIncompleteRoute(t *testing.T) {
	for _, m := range []Move{{From: "a", To: "b", ID: "id"}, {From: "a", To: "b", At: time.Now()}} {
		if err := Save(t.TempDir(), m); err == nil {
			t.Error("accepted incomplete route", m)
		}
	}
}

func TestDamagedIndexCopySurvivesRepair(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(path(dir), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("no warning")
	}
	if err := os.WriteFile(path(dir), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, Move{From: "a", To: "b", At: time.Now(), ID: "round"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path(dir) + ".corrupt")
	if err != nil || string(b) != "bad" {
		t.Fatal(string(b), err)
	}
}
