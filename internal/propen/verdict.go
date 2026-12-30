package propen

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Verdict is a reviewer's answer in short.
type Verdict struct {
	Result   string `json:"verdict"`  // merge, merge after changes, shrink or do not merge
	Blocking int    `json:"blocking"` // findings marked blocking
}

// Pass is the one verdict that lets a pull request be marked ready.
func (v Verdict) Pass() bool { return v.Result == "merge" && v.Blocking == 0 }

func (v Verdict) String() string {
	return fmt.Sprintf("%s, blocking findings: %d", v.Result, v.Blocking)
}

const results = `merge after changes|do not merge|shrink|merge`

var (
	verdictLine  = regexp.MustCompile(`^VERDICT: (` + results + `)$`)
	blockingLine = regexp.MustCompile(`^BLOCKING FINDINGS: (0|[1-9][0-9]{0,3})$`)

	// The report also states its verdict in words, in any markup.
	statedVerdict = regexp.MustCompile(`(?i)\bverdict\W+(` + results + `)\b`)
	marked        = regexp.MustCompile(`(?i)\[blocking\]`)
	notBlocking   = regexp.MustCompile(`(?i)\[not blocking\]`)
	blockWord     = regexp.MustCompile(`(?i)block(ing|er)`)
)

// ReadVerdict reads the two fixed lines that end an answer. An answer that
// lacks them, or whose report says something else, has no verdict: guessing
// which half is right could pass a change that the reviewer refused.
func ReadVerdict(answer string) (Verdict, error) {
	lines := strings.Split(strings.TrimRight(answer, " \t\r\n"), "\n")
	if len(lines) < 2 {
		return Verdict{}, errors.New("no verdict: the answer does not end with the two fixed lines")
	}
	end := len(lines) - 2
	result := verdictLine.FindStringSubmatch(strings.TrimRight(lines[end], " \t\r"))
	number := blockingLine.FindStringSubmatch(strings.TrimRight(lines[end+1], " \t\r"))
	if result == nil || number == nil {
		return Verdict{}, errors.New("no verdict: the answer does not end with the two fixed lines")
	}
	v := Verdict{Result: result[1]}
	v.Blocking, _ = strconv.Atoi(number[1]) // the pattern matched digits
	report := strings.Join(lines[:end], "\n")
	for _, m := range statedVerdict.FindAllStringSubmatch(report, -1) {
		if !strings.EqualFold(m[1], v.Result) {
			return Verdict{}, fmt.Errorf("no verdict: the report says %q and the last lines say %q", strings.ToLower(m[1]), v.Result)
		}
	}
	if n := len(marked.FindAllString(report, -1)); n != v.Blocking {
		return Verdict{}, fmt.Errorf("no verdict: the report marks %d findings as blocking and the last line counts %d", n, v.Blocking)
	}
	if v.Result == "merge" && v.Blocking > 0 {
		return Verdict{}, errors.New("no verdict: merge with a blocking finding")
	}
	// A finding marked in another way must not hide behind a count of 0.
	if v.Pass() && blockWord.MatchString(notBlocking.ReplaceAllString(report, "")) {
		return Verdict{}, errors.New(`no verdict: merge, but the report uses the word "blocking" or "blocker" outside the marks [blocking] and [not blocking]`)
	}
	return v, nil
}
