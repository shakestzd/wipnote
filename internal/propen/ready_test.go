package propen

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// raceGH is a gh whose pull request changes to head and base just after it is
// marked ready. fail names a call that gh refuses.
type raceGH struct {
	head, base string
	fail       string
	person     bool   // someone else marks it ready during the refused call
	stuck      bool   // the mark has no effect
	state      string // OPEN when empty
	draft      bool
}

func (g *raceGH) Run(ctx context.Context, _ string, args ...string) ([]byte, []byte, int, error) {
	call := strings.Join(args, " ")
	if ctx.Err() != nil {
		return nil, nil, -1, ctx.Err()
	}
	switch {
	case g.fail != "" && strings.Contains(call, g.fail):
		g.draft = g.draft && !g.person
		return nil, []byte("refused"), 1, nil
	case strings.HasPrefix(call, "pr ready 7 --undo --repo=r"):
		g.draft = true
	case strings.HasPrefix(call, "pr ready 7 --repo=r"):
		g.draft = g.stuck
	case strings.HasPrefix(call, "pr view 7 --repo=r"):
		return fmt.Appendf(nil, `{"number":7,"state":%q,"isDraft":%v,"headRefOid":%q,"baseRefName":%q}`, cmp.Or(g.state, "OPEN"), g.draft, g.head, g.base), nil, 0, nil
	default:
		return nil, []byte("unexpected call " + call), 9, nil
	}
	return nil, nil, 0, nil
}

func TestMarkReady(t *testing.T) {
	for name, tc := range map[string]struct {
		gh    raceGH
		draft bool
		want  string // in the error, or "" for none
	}{
		"nothing changed":            {raceGH{head: "c1", base: "main"}, false, ""},
		"another push":               {raceGH{head: "c2", base: "main"}, true, "became commit c2 into main"},
		"another base":               {raceGH{head: "c1", base: "release"}, true, "became commit c1 into release"},
		"the second read fails":      {raceGH{head: "c1", base: "main", fail: "pr view"}, false, "could not be read again"},
		"it cannot be set back":      {raceGH{head: "c2", base: "main", fail: "--undo"}, false, "may be ready now"},
		"it stays a draft":           {raceGH{head: "c1", base: "main", stuck: true}, true, "is a draft (open) at commit c1"},
		"merged meanwhile":           {raceGH{head: "c2", base: "main", state: "MERGED"}, false, "is ready (merged) at commit c2"},
		"gh refuses":                 {raceGH{head: "c1", base: "main", fail: "pr ready 7 --repo"}, true, "refused\npull request #7 is a draft (open) at commit c1 into main, and wipnote changed nothing more"},
		"a person was first":         {raceGH{head: "c2", base: "main", fail: "pr ready 7 --repo", person: true}, false, "is ready (open) at commit c2 into main"},
		"gh refuses and cannot read": {raceGH{fail: "pr "}, true, "refused"},
	} {
		tc.gh.draft = true
		err := MarkReady(context.Background(), &tc.gh, "r", &gitwatch.OpenPR{Number: 7, HeadSHA: "c1", Base: "main", Draft: true})
		if tc.gh.draft != tc.draft || (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: draft %v err %v, want draft %v and %q", name, tc.gh.draft, err, tc.draft, tc.want)
		}
	}
}
