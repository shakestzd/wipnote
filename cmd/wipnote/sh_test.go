package main

import (
	"testing"
)

func TestDropProgressBars(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{
			name: "no progress bars",
			in:   []string{"line1", "line2"},
			want: []string{"line1", "line2"},
		},
		{
			name: "single carriage return",
			in:   []string{"progress: 50%\rcomplete", "done"},
			want: []string{"complete", "done"},
		},
		{
			name: "multiple carriage returns in one line",
			in:   []string{"0%\r50%\r100%", "finished"},
			want: []string{"100%", "finished"},
		},
		{
			name: "empty line after progress bar",
			in:   []string{"loading\r", "next"},
			want: []string{"next"},
		},
		{
			name: "only carriage return (empty result)",
			in:   []string{"text\r"},
			want: []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := dropProgressBars(tt.in)
			if !slicesEqual(got, tt.want) {
				t.Errorf("dropProgressBars(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestCompressOutput(t *testing.T) {
	tests := []struct {
		name    string
		output  string
		maxLine int
		noDedup bool
		want    string
	}{
		{
			name:    "simple no compression needed",
			output:  "line1\nline2\nline3\n",
			maxLine: 200,
			noDedup: false,
			want:    "line1\nline2\nline3\n",
		},
		{
			name:    "consecutive duplicates",
			output:  "foo\nfoo\nfoo\nbar\n",
			maxLine: 200,
			noDedup: false,
			want:    "foo\nbar\n",
		},
		{
			name:    "no dedup flag",
			output:  "a\na\na\n",
			maxLine: 200,
			noDedup: true,
			want:    "a\na\na\n",
		},
		{
			name:    "ANSI codes stripped",
			output:  "\x1b[31mred\x1b[0m\nred\n",
			maxLine: 200,
			noDedup: false,
			want:    "red\n",
		},
		{
			name:    "truncation at max lines",
			output:  "1\n2\n3\n4\n5\n",
			maxLine: 3,
			noDedup: false,
			want:    "1\n2\n3\n... 2 lines truncated (run with --max-lines 0 or --raw to see all)\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compressOutput(tt.output, tt.maxLine, tt.noDedup)
			if got != tt.want {
				t.Errorf("compressOutput(%q, %d, %v) = %q, want %q",
					tt.output, tt.maxLine, tt.noDedup, got, tt.want)
			}
		})
	}
}

// slicesEqual checks if two string slices are equal.
func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
