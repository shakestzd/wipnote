package cloud

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// briefAdapter keeps the whole brief of a start and refuses the start.
type briefAdapter struct {
	slowAdapter
	report bool
	brief  *string
}

func (a briefAdapter) Start(_ context.Context, r StartRequest) (Session, error) {
	*a.brief = r.prompt("c0", a.report)
	return Session{}, errors.New("not started")
}

// Each kind of run gets its own instructions, and none that oppose them.
func TestBrief_FitsTheKindOfRun(t *testing.T) {
	ctx := context.Background()
	q := WorkerRequest{Harness: "codex", Base: "main", Brief: "Check the parser"}
	probe := func(harness string) func(*Service) error {
		return func(svc *Service) error { _, _, err := svc.Probe(ctx, harness, "", "main"); return err }
	}
	for name, tc := range map[string]struct {
		harness   string
		start     func(*Service) error
		want, not []string
	}{
		"worker": {"codex", func(svc *Service) error { _, _, err := svc.Start(ctx, q); return err },
			[]string{"Check the parser\n", "Write failing tests first", "Push work only to delegate/dlg-", "Cloud-Run: dlg-"}, []string{"Review only", "result.md"}},
		"review": {"codex", func(svc *Service) error { _, err := svc.Review(ctx, q); return err },
			[]string{"Check the parser\n", "Review only", "Do not change files"}, []string{"failing tests", "Report changes", "Push work", "Cloud-Run"}},
		"Codex probe": {"codex", probe("codex"),
			[]string{"Cloud probe", "Return only JSON", "Do not change the project"}, []string{"failing tests", "Test your changes", "Push work", "summary", "result.md"}},
		"Claude probe": {"claude", probe("claude"),
			[]string{"Cloud probe", "Return only JSON", "commit only that JSON as result.md"}, []string{"failing tests", "Test your changes", "Push work", "summary"}},
	} {
		svc, _ := newService(t, newEnv(t, ""))
		var brief string
		svc.Adapter = func(string) Adapter { return briefAdapter{report: tc.harness == "claude", brief: &brief} }
		if err := tc.start(svc); err == nil || brief == "" {
			t.Errorf("%s: no start: %v", name, err)
		}
		for _, text := range tc.want {
			if !strings.Contains(brief, text) {
				t.Errorf("%s: no %q in\n%s", name, text, brief)
			}
		}
		for _, text := range tc.not {
			if strings.Contains(brief, text) {
				t.Errorf("%s: %q in\n%s", name, text, brief)
			}
		}
	}
}
