package hooks

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// credentialWords splits text where a credential can start or end.
func credentialWords(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("=:,;/@\"'`()<>", r)
	})
}

// assigned finds what a prompt calls a password, key or the like, on either
// side: "the pin is 1234 5678" and "hunter as the password". A mark inside a
// word, as in "password=hunter.blue", does not end it.
var (
	assignedAfter = regexp.MustCompile(secretWord.String() +
		`["'` + "`" + `]?\s*(?:=|:|\b(?:is|are|was|be|to|as)\b)((?:[^\n.,;]|[.,;]\S)*)`)
	assignedBefore = regexp.MustCompile(`(?i)(\S+)\s+(?:is|as|for)\s+(?:(?:the|my|our|a|your|its)\s+)?(?:\w+\s+){0,2}?` +
		strings.TrimPrefix(secretWord.String(), "(?i)"))
	// "rotate password hunter": the word right after it.
	namedAfter    = regexp.MustCompile(secretWord.String() + `[ \t]+(\S+)`)
	urlLoginParts = regexp.MustCompile(`://([^\s@]*)@`)
)

// fillerWords stand near a credential and give nothing away.
var fillerWords = []string{"a", "an", "and", "as", "for", "in", "is", "it", "my", "of", "on",
	"or", "our", "the", "this", "to", "use", "with", "your"}

// secretTopics often follow a word like "password" and name the work on it.
var secretTopics = []string{"bug", "budget", "check", "count", "expiry", "field", "file", "flow",
	"form", "handling", "leak", "limit", "limits", "manager", "page", "policy", "refresh", "reset",
	"rotation", "storage", "test", "tests", "usage", "validation"}

// possibleCredentials are the words of a prompt that may be the credential it
// holds: those it calls one, those in a URL's login and those that mix letters
// with digits. It names too many rather than too few.
func possibleCredentials(prompt string) []string {
	var found []string
	add := func(text string) {
		for _, w := range credentialWords(text) {
			if w = lettersOnly(w); w != "" && !slices.Contains(fillerWords, w) && !secretWord.MatchString(w) {
				found = append(found, w)
			}
		}
	}
	for _, find := range []*regexp.Regexp{assignedAfter, assignedBefore, urlLoginParts} {
		for _, m := range find.FindAllStringSubmatch(prompt, -1) {
			add(m[1])
		}
	}
	for _, m := range namedAfter.FindAllStringSubmatch(prompt, -1) {
		if !slices.Contains(secretTopics, lettersOnly(m[1])) {
			add(m[1])
		}
	}
	for _, w := range credentialWords(prompt) {
		if strings.ContainsFunc(w, unicode.IsDigit) && strings.ContainsFunc(w, unicode.IsLetter) {
			add(w)
		}
	}
	return found
}

// repeatsCredential reports a title that gives away a credential from a prompt:
// it holds a word that may be one, or it copies a run of the prompt that itself
// reads like one. A cut word counts from four letters on.
func repeatsCredential(title string, prompts ...string) bool {
	if title == "" {
		return false
	}
	words := credentialWords(title)
	for _, prompt := range prompts {
		if !holdsCredential(prompt) {
			continue
		}
		if holdsCredential(title) && strings.Contains(lettersOnly(prompt), lettersOnly(title)) {
			return true
		}
		secrets := possibleCredentials(prompt)
		for _, w := range words {
			w = lettersOnly(w)
			if slices.ContainsFunc(secrets, func(s string) bool {
				return w == s || (len(w) >= 4 && strings.HasPrefix(s, w))
			}) {
				return true
			}
		}
	}
	return false
}
