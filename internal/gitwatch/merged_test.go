package gitwatch

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestMergedPulls(t *testing.T) {
	const answer = `[
		{"number":3,"merged_at":"2026-01-02T03:04:05Z","head":{"sha":"aaa"},"base":{"ref":"main"}},
		{"number":4,"merged_at":null,"head":{"sha":"bbb"},"base":{"ref":"main"}},
		{"number":5,"merged_at":"2026-01-02T03:04:05Z","head":{"sha":"ccc"},"base":{"ref":"release"}}]`
	const argv = "gh api repos/acme/widgets/commits/abc/pulls?per_page=100"
	read := func(repo, argv string, a FakeResult) ([]MergedPull, error) {
		return MergedPulls(context.Background(), &FakeRunner{Results: map[string]FakeResult{argv: a}}, repo, "main", "abc")
	}
	want := []MergedPull{{Number: 3, Head: "aaa"}}
	if got, err := read("github.com/acme/widgets", argv, FakeResult{Stdout: answer}); err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v, %v, want only the one merged into main", got, err)
	}
	if got, err := read("ghe.example.test/acme/widgets", argv+" --hostname ghe.example.test", FakeResult{Stdout: answer}); err != nil || !slices.Equal(got, want) {
		t.Errorf("another host: %+v, %v", got, err)
	}
	if _, err := read("github.com/acme/widgets", argv, FakeResult{Stdout: `{"message":"No commit found"}`, Stderr: "gh: No commit found (HTTP 422)", Exit: 1}); err == nil {
		t.Error("a commit that GitHub does not have is an error")
	}
	if _, err := read("github.com/acme/widgets", argv, FakeResult{Stderr: "run gh auth login", Exit: 4}); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("signed out: %v", err)
	}
}
