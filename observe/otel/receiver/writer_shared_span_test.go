package receiver_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/observe/otel"
)

// sharedSpanSignals builds the shape that bug-0fc17d53 destroyed: several
// distinct signals correlated to ONE span. This is ordinary OTel — a span_id
// identifies a span, and every log record emitted inside it carries that id.
// Claude Code does exactly this, hanging hook, api_request, tool_result and
// assistant_response logs off a single interaction span.
func sharedSpanSignals(session, span string) []otel.UnifiedSignal {
	natives := []string{
		"hook_execution_start",
		"hook_execution_complete",
		"api_request",
		"tool_result",
		"assistant_response",
	}
	out := make([]otel.UnifiedSignal, 0, len(natives)+1)

	// The span itself.
	out = append(out, otel.UnifiedSignal{
		Harness:       otel.HarnessClaude,
		SignalID:      "sig-span-" + span,
		Kind:          otel.KindSpan,
		CanonicalName: otel.CanonicalInteraction,
		NativeName:    "claude_code.interaction",
		Timestamp:     time.Unix(0, 1735000000000000000),
		SessionID:     session,
		SpanID:        span,
		RawAttrs:      map[string]any{"n": 0},
	})

	// Log records correlated to it.
	for i, native := range natives {
		out = append(out, otel.UnifiedSignal{
			Harness:       otel.HarnessClaude,
			SignalID:      fmt.Sprintf("sig-%s-%d", span, i),
			Kind:          otel.KindLog,
			CanonicalName: otel.CanonicalUnknown,
			NativeName:    native,
			Timestamp:     time.Unix(0, 1735000000000000000+int64(i+1)*1_000_000),
			SessionID:     session,
			SpanID:        span,
			RawAttrs:      map[string]any{"n": i + 1},
		})
	}
	return out
}

// TestSignalsSharingOneSpanAllPersist is the regression test for bug-0fc17d53.
//
// NON-VACUITY: this test only means something because the fixture's signals
// share a span_id. Confirmed to FAIL against the pre-fix schema by recreating
// the UNIQUE index the migration drops. A fixture whose signals each
// had their own span would pass either way, which is precisely how a
// 56%-data-loss defect survived in this write path unnoticed.
func TestSignalsSharingOneSpanAllPersist(t *testing.T) {
	w, dbPath := newWriter(t)
	signals := sharedSpanSignals("sess-shared", "span-abc")

	if _, err := w.WriteBatch(context.Background(), otel.HarnessClaude, nil, signals); err != nil {
		t.Fatalf("WriteBatch: %v", err)
	}

	read, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()

	var got int
	if err := read.QueryRow(`SELECT COUNT(*) FROM otel_signals WHERE span_id = ?`, "span-abc").Scan(&got); err != nil {
		t.Fatalf("count: %v", err)
	}
	if got != len(signals) {
		t.Errorf("rows for span-abc = %d, want %d — signals sharing a span_id are being dropped", got, len(signals))
	}

	// Every native name must survive, not just the count. A count-only
	// assertion would pass if the writer stored the same row repeatedly.
	rows, err := read.Query(`SELECT native FROM otel_signals WHERE span_id = ? ORDER BY native`, "span-abc")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var native string
		if err := rows.Scan(&native); err != nil {
			t.Fatal(err)
		}
		seen[native] = true
	}
	for _, s := range signals {
		if !seen[s.NativeName] {
			t.Errorf("signal %q (span %s) is missing from otel_signals", s.NativeName, s.SpanID)
		}
	}
}
