package usage

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

var testLimits = ClipLimits{Head: 3, Tail: 2, MaxLines: 10, MaxBytes: 4000, LineBytes: 600}

func clipText_(t *testing.T, lim ClipLimits, text string) (string, ClipResult, string) {
	t.Helper()
	dir := t.TempDir()
	c, err := NewClipper(dir, lim)
	if err != nil {
		t.Fatal(err)
	}
	// Write in odd-sized pieces so line assembly across writes is exercised.
	for i := 0; i < len(text); i += 7 {
		_, _ = c.Write([]byte(text[i:min(i+7, len(text))]))
	}
	var out bytes.Buffer
	res := c.Finish(&out)
	return out.String(), res, dir
}

func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

func TestClipper_SmallOutputPassesThroughUntouched(t *testing.T) {
	in := numbered(10)
	out, res, dir := clipText_(t, testLimits, in)
	if out != in {
		t.Errorf("small output changed:\n%q\nwant\n%q", out, in)
	}
	if res.Clipped {
		t.Error("small output reported as clipped")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("small output left %d file(s) behind", len(entries))
	}
}

func TestClipper_UnterminatedLastLineKept(t *testing.T) {
	out, _, _ := clipText_(t, testLimits, "a\nb")
	if out != "a\nb\n" {
		t.Errorf("got %q", out)
	}
}

func TestClipper_BigOutputKeepsHeadTailAndRecoversFromFile(t *testing.T) {
	in := numbered(500)
	out, res, _ := clipText_(t, testLimits, in)
	if !res.Clipped || res.Omitted != 495 || res.Lines != 500 {
		t.Fatalf("result = %+v", res)
	}
	for _, want := range []string{"line 1\n", "line 3\n", "line 499\n", "line 500\n", "495 of 500 lines omitted"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "line 4\n") || strings.Contains(out, "line 498\n") {
		t.Errorf("output kept an omitted line:\n%s", out)
	}
	m := regexp.MustCompile(`full output: (\S+\.log)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("footer names no file:\n%s", out)
	}
	full, err := os.ReadFile(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if string(full) != in {
		t.Error("the saved file does not hold the full output")
	}
}

func TestClipper_OneHugeLineIsCut(t *testing.T) {
	in := strings.Repeat("x", 10_000)
	out, res, _ := clipText_(t, testLimits, in)
	if !res.Clipped || res.SavedBytes < 9000 {
		t.Fatalf("result = %+v", res)
	}
	if len(out) > 1500 {
		t.Errorf("output is %d bytes; the long line was not cut", len(out))
	}
}
