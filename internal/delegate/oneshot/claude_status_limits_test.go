package oneshot

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/limits"
)

func TestRecordStatusLineStoresRateLimits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := runstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rf, err := store.CreateRun("dlg-aaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	reset := time.Now().Add(3 * time.Hour).Truncate(time.Minute)
	feed := fmt.Sprintf(`{"session_id":"s1","context_window":{"total_input_tokens":5},"rate_limits":{"five_hour":{"used_percentage":12,"resets_at":%d}}}`, reset.Unix())
	line, err := RecordStatusLine(rf, strings.NewReader(feed))
	if err != nil || line != "5 in / 0 out tokens" {
		t.Fatalf("line %q err %v", line, err)
	}
	got, err := limits.DefaultStore().History()
	if err != nil || len(got) != 1 {
		t.Fatalf("history %+v err %v", got, err)
	}
	if s := got[0]; s.Kind != "five_hour" || s.Percent != 12 || s.Source != "status_line" || s.SessionID != "s1" || !s.ResetsAt.Equal(reset) {
		t.Fatalf("snapshot %+v", s)
	}
}
