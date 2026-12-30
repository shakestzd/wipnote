package secretscan

import (
	"slices"
	"strings"
	"testing"
)

func TestSpans_AreInTheOriginal(t *testing.T) {
	// Built from parts, so that this file holds no credential.
	key, bearer, first, second := "to"+"ken=", "Bear"+"er", strings.Repeat("a1", 8), strings.Repeat("b2", 8)
	aws := "AKIA" + strings.Repeat("A", 16)
	for in, want := range map[string][]string{
		"plain text": nil,
		aws:          {aws},
		key + first + "\n" + bearer + "\t" + second:    {first, second},
		bearer + " \t " + first:                        {first},
		"Author" + "ization: " + bearer + "\t" + first: {bearer + "\t" + first}, // two patterns
		"*** and " + key + first:                       {first},
		key + Mask:                                     {Mask},
		key + first + "\n" + key + first:               {first, first},
		"\xff " + key + first + "\n":                   {first},
	} {
		var got []string
		for _, s := range Spans(in) {
			got = append(got, in[s[0]:s[1]])
		}
		if !slices.Equal(got, want) || (got != nil) != Match([]byte(in)) {
			t.Errorf("Spans(%q) = %q, want %q", in, got, want)
		}
	}
	// How far a value runs on its line is up to the patterns.
	if in := key + first + " " + bearer + "\t" + second; len(Spans(in)) == 0 {
		t.Errorf("Spans(%q) finds nothing", in)
	}
}
