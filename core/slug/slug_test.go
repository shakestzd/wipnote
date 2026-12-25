package slug_test

import (
	"testing"

	"github.com/shakestzd/wipnote/core/slug"
)

func TestMake(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{
			name:   "simple lowercase",
			input:  "hello world",
			maxLen: 0,
			want:   "hello-world",
		},
		{
			name:   "uppercase converted",
			input:  "My Track Title",
			maxLen: 0,
			want:   "my-track-title",
		},
		{
			name:   "punctuation collapsed",
			input:  "Fix: Critical Bug!",
			maxLen: 0,
			want:   "fix-critical-bug",
		},
		{
			name:   "multiple spaces collapsed",
			input:  "foo   bar",
			maxLen: 0,
			want:   "foo-bar",
		},
		{
			name:   "truncate at word boundary",
			input:  "this-is-a-very-long-title-that-exceeds-the-limit",
			maxLen: 20,
			want:   "this-is-a-very-long",
		},
		{
			name:   "no truncation needed",
			input:  "short",
			maxLen: 30,
			want:   "short",
		},
		{
			name:   "exact length",
			input:  "exact",
			maxLen: 5,
			want:   "exact",
		},
		{
			name:   "trailing hyphen stripped",
			input:  "hello!",
			maxLen: 0,
			want:   "hello",
		},
		{
			name:   "empty string",
			input:  "",
			maxLen: 30,
			want:   "",
		},
		{
			name:   "numbers preserved",
			input:  "version 2.0 release",
			maxLen: 0,
			want:   "version-2-0-release",
		},
		{
			name:   "leading separator stripped via no leading hyphen rule",
			input:  "!hello",
			maxLen: 0,
			want:   "hello",
		},
		{
			name:   "project basename with path",
			input:  "wipnote",
			maxLen: 30,
			want:   "wipnote",
		},
		{
			name:   "non-ASCII title stripped to ASCII words only",
			input:  "日本語タイトル foo bar baz",
			maxLen: 20,
			want:   "foo-bar-baz",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := slug.Make(tt.input, tt.maxLen)
			if got != tt.want {
				t.Errorf("Make(%q, %d) = %q, want %q", tt.input, tt.maxLen, got, tt.want)
			}
		})
	}
}

// TestTruncate pins the shared display truncation: fitting strings are
// unchanged, longer ones are cut on a rune boundary to maxLen runes
// including the ellipsis.
func TestTruncate(t *testing.T) {
	cases := []struct {
		s    string
		max  int
		want string
	}{
		{"", 5, ""},
		{"short", 5, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"a longer title", 8, "a longe…"},
		{"héllo wörld", 6, "héllo…"},
		{"日本語のテキスト", 4, "日本語…"},
		{"ab", 1, "…"},
	}
	for _, c := range cases {
		if got := slug.Truncate(c.s, c.max); got != c.want {
			t.Errorf("Truncate(%q, %d) = %q, want %q", c.s, c.max, got, c.want)
		}
	}
}
