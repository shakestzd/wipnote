package hooks

import (
	"crypto/sha256"
	"path/filepath"
	"testing"
	"time"
)

func TestModelMayHold(t *testing.T) {
	now := time.Now()
	for name, c := range map[string]struct {
		d    delivery
		want bool
	}{
		"nothing happened":                  {delivery{}, false},
		"automatic start, without the text": {delivery{Automatic: true, Written: true}, false},
		"start response written":            {delivery{Attached: true, Written: true}, true},
		"start response lost":               {delivery{Attached: true}, true},
		"sent after a written start":        {delivery{Automatic: true, Written: true, Sent: now}, true},
		"sent":                              {delivery{Sent: now}, true},
	} {
		if got := c.d.modelMayHold(); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
		c.d.State, c.d.Destination = returned, "fresh"
		if got := c.d.needsRecall("fresh"); got != c.want {
			t.Errorf("%s, returned: %v", name, got)
		}
	}
}

func TestTurnLife(t *testing.T) {
	sent := time.Now()
	failure := answerLine("API error")
	failure["isApiErrorMessage"] = true
	meta := userLine("", "a reminder")
	meta["isMeta"] = true
	result := userLine("mine", []line{{"type": "tool_result", "tool_use_id": "a", "content": "x"}})
	at := func(l line, by time.Duration) line { return stamped(l, sent.Add(by)) }
	for name, c := range map[string]struct {
		turn          string
		lines         []line
		started, over bool
	}{
		"not there yet":           {"mine", []line{userLine("other", "x")}, false, false},
		"runs":                    {"mine", []line{userLine("other", "x"), userLine("mine", "y"), answerLine("a"), result}, true, false},
		"another prompt came":     {"mine", []line{userLine("mine", "y"), userLine("other", "x")}, true, true},
		"failed":                  {"mine", []line{userLine("mine", "y"), failure}, true, true},
		"interrupted":             {"mine", []line{userLine("mine", "y"), userLine("mine", "[Request interrupted by user]")}, true, true},
		"no id, runs":             {"", []line{at(userLine("", "old"), -time.Minute), at(userLine("", "y"), 0), answerLine("a"), at(result, 1), at(meta, 2)}, true, false},
		"no id, next prompt came": {"", []line{at(userLine("", "y"), 0), at(userLine("", "x"), time.Minute)}, true, true},
		"no id, only older lines": {"", []line{at(userLine("", "old"), -time.Minute), userLine("", "undated")}, false, false},
	} {
		path := filepath.Join(t.TempDir(), "t.jsonl")
		record(t, path, c.lines...)
		life := turnLife{turn: c.turn, sent: sent}
		eachTranscriptLine(path, life.see)
		if life.started != c.started || life.over != c.over {
			t.Errorf("%s: %+v", name, life)
		}
	}
}

// The decision is in the record alone: the same facts, with and without a turn
// that goes on.
func TestExpiryWaitsForTheTurn(t *testing.T) {
	now := time.Now()
	d := delivery{State: owned, Text: "x", Digest: sha256.Sum256([]byte("x")), Created: now.Add(-time.Hour), Sent: now.Add(-time.Hour), Turn: "mine", Destination: "fresh"}
	for name, c := range map[string]struct {
		f        deliveryFacts
		state    string
		recalled bool
	}{
		"runs":                 {f: deliveryFacts{Running: true}, state: owned},
		"runs, and taken back": {f: deliveryFacts{Running: true, Cancel: true}, state: returned},
		"no trace of its turn": {f: deliveryFacts{}, state: returned},
		"its turn stopped":     {f: deliveryFacts{Stopped: true, Turn: "mine"}, state: returned, recalled: true},
		"stopped and kept":     {f: deliveryFacts{Stopped: true, Turn: "mine", Cancel: true}, state: returned},
	} {
		c.f.Now = now
		if got := reconcile(d, c.f); got.State != c.state || got.Recalled != c.recalled {
			t.Errorf("%s: %s recalled=%v", name, got.State, got.Recalled)
		}
	}
}
