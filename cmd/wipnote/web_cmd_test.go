package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func runWeb(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := webCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestWebFetchFindShowForget(t *testing.T) {
	t.Setenv(webDirEnv, t.TempDir())
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head><title>Guide</title></head><body><main><h1>Guide</h1><p>"+strings.Repeat("tokens flow steadily ", 30)+"</p></main></body></html>")
	}))
	defer srv.Close()
	address := srv.URL + "/guide"

	out, err := runWeb(t, "fetch", address, "--query", "token guide")
	if err != nil || !strings.Contains(out, "outcome:  fetched") || !strings.Contains(out, "page.md") || !strings.Contains(out, "title:    Guide") {
		t.Fatalf("fetch: %v\n%s", err, out)
	}
	out, err = runWeb(t, "fetch", address, "--print")
	if err != nil || !strings.Contains(out, "outcome:  cached") || !strings.Contains(out, "tokens flow steadily") || hits != 1 {
		t.Fatalf("second fetch (%d requests): %v\n%s", hits, err, out)
	}
	if out, err = runWeb(t, "find", "steadily"); err != nil || !strings.Contains(out, address) {
		t.Fatalf("find: %v\n%s", err, out)
	}
	if out, err = runWeb(t, "list"); err != nil || !strings.Contains(out, address) {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if out, err = runWeb(t, "show", address, "--json"); err != nil || !strings.Contains(out, `"fetched_at"`) || !strings.Contains(out, `"path"`) {
		t.Fatalf("show: %v\n%s", err, out)
	}
	if _, err = runWeb(t, "forget", address); err != nil {
		t.Fatal(err)
	}
	if _, err = runWeb(t, "show", address); err == nil {
		t.Error("show found a forgotten page")
	}
	if _, err = runWeb(t, "fetch", "ftp://example.com/x"); err == nil {
		t.Error("fetch accepted an ftp address")
	}
}

func TestParseAge(t *testing.T) {
	for text, want := range map[string]time.Duration{"7d": 7 * 24 * time.Hour, "12h": 12 * time.Hour, "0": 0, "0.5d": 12 * time.Hour} {
		if got, err := parseAge(text); err != nil || got != want {
			t.Errorf("parseAge(%q) = %v, %v", text, got, err)
		}
	}
	for _, bad := range []string{"soon", "-1h", "xd"} {
		if _, err := parseAge(bad); err == nil {
			t.Errorf("parseAge(%q) gave no error", bad)
		}
	}
}
