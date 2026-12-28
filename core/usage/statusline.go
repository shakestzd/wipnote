package usage

import (
	"fmt"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// LiveState is the session's context and cache state for the status line.
// It comes from the JSON Claude Code pipes to the status line command
// (https://code.claude.com/docs/en/statusline, checked 2026-12-12:
// context_window.current_usage and prompt_cache, v2.1.251+), with the
// transcript tail as the fallback for older versions.
type LiveState struct {
	SessionID  string
	Transcript string
	Context    int64
	Known      bool // Context is known
	CacheKnown bool
	Warm       bool
	ExpiresAt  time.Time
	OneHour    bool
}

// ParseStatusInput reads the status line JSON.
func ParseStatusInput(data []byte) LiveState {
	r := gjson.ParseBytes(data)
	st := LiveState{SessionID: r.Get("session_id").String(), Transcript: r.Get("transcript_path").String()}
	if u := r.Get("context_window.current_usage"); u.IsObject() {
		st.Context = u.Get("input_tokens").Int() + u.Get("cache_creation_input_tokens").Int() + u.Get("cache_read_input_tokens").Int()
		st.Known = st.Context > 0
	}
	if pc := r.Get("prompt_cache"); pc.IsObject() && pc.Get("warm").Exists() {
		st.CacheKnown = true
		st.Warm = pc.Get("warm").Bool()
		st.OneHour = pc.Get("ttl").String() == "1h"
		if exp := pc.Get("expires_at").Int(); exp > 0 {
			st.ExpiresAt = time.Unix(exp, 0)
		}
	}
	return st
}

// FillFromTail fills what the status JSON did not carry from the
// transcript's last call.
func (st *LiveState) FillFromTail(t TailState, now time.Time) {
	if !t.Found {
		return
	}
	if !st.Known {
		st.Context = t.Context()
		st.Known = st.Context > 0 // unknown after a compaction without a size
	}
	if !st.CacheKnown && !t.Last.Time.IsZero() {
		st.CacheKnown, st.OneHour = true, t.OneHour
		st.ExpiresAt = t.Last.Time.Add(CacheTTL(t.OneHour))
		st.Warm = now.Before(st.ExpiresAt)
	}
}

// ANSI colours for the context segment.
const (
	ansiAmber = "\033[33m"
	ansiRed   = "\033[31m"
	ansiReset = "\033[0m"
)

// Segment renders `ctx 312k · ~31k/call · cache 41m · 4.2M this session`,
// amber at cfg.StatuslineAmber tokens and red at cfg.StatuslineRed. units < 0
// leaves the session total out; partial marks it as still counting.
func Segment(cfg Config, st LiveState, units float64, partial bool, now time.Time) string {
	if !cfg.Statusline || !st.Known {
		return ""
	}
	parts := []string{"ctx " + HumanTokens(float64(st.Context))}
	if st.cold(now) {
		parts = append(parts, fmt.Sprintf("~%s next call (cold)", HumanTokens(RewriteUnits(st.Context, st.OneHour))))
	} else {
		parts = append(parts, fmt.Sprintf("~%s/call", HumanTokens(WarmCallUnits(st.Context))))
	}
	parts = append(parts, cacheLabel(st, now))
	if units >= 0 {
		more := ""
		if partial {
			more = "+"
		}
		parts = append(parts, HumanTokens(units)+more+" this session")
	}
	line := strings.Join(parts, " · ")
	switch {
	case st.Context >= int64(cfg.StatuslineRed):
		return ansiRed + line + ansiReset
	case st.Context >= int64(cfg.StatuslineAmber):
		return ansiAmber + line + ansiReset
	}
	return line
}

// cold reports whether the next call will find the cache expired.
func (st LiveState) cold(now time.Time) bool {
	return st.CacheKnown && (!st.Warm || (!st.ExpiresAt.IsZero() && !now.Before(st.ExpiresAt)))
}

func cacheLabel(st LiveState, now time.Time) string {
	if !st.CacheKnown {
		return "cache ?"
	}
	if st.cold(now) {
		return "cache cold"
	}
	if st.ExpiresAt.IsZero() {
		return "cache warm"
	}
	return fmt.Sprintf("cache %dm", int(st.ExpiresAt.Sub(now).Minutes()+0.5))
}
