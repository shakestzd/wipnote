package usage

import (
	"bytes"
	"time"

	"github.com/tidwall/gjson"
)

// Weights are API price ratios relative to one uncached input token. Plan
// limits weight usage in a way Anthropic does not publish, so every number
// wipnote reports in units is labelled API-price-weighted.
const (
	WeightInput    = 1.0
	WeightCacheRd  = 0.1
	WeightCache5m  = 1.25
	WeightCache1h  = 2.0
	WeightOutput   = 5.0
	cacheTTL5m     = 5 * time.Minute
	cacheTTL1h     = time.Hour
	WeightsSummary = "units = input×1 + cache read×0.1 + 5-min cache write×1.25 + 1-hour cache write×2 + output×5 (API-price-weighted; plan-limit weighting is not public)"
)

// Call is one API call's token usage, read from an assistant line of a Claude
// Code transcript. Claude Code writes one line per content block with the
// same message id and usage, so callers dedupe on ID.
type Call struct {
	ID        string
	Time      time.Time
	Input     int64
	CacheRead int64
	Cache5m   int64
	Cache1h   int64
	Output    int64
	Sidechain bool
}

// Context is the prompt size the call sent: everything the model read.
func (c Call) Context() int64 { return c.Input + c.CacheRead + c.Cache5m + c.Cache1h }

// CacheWrite is the tokens the call wrote to the prompt cache.
func (c Call) CacheWrite() int64 { return c.Cache5m + c.Cache1h }

// Units is the call's API-price-weighted cost.
func (c Call) Units() float64 {
	return float64(c.Input)*WeightInput + float64(c.CacheRead)*WeightCacheRd +
		float64(c.Cache5m)*WeightCache5m + float64(c.Cache1h)*WeightCache1h +
		float64(c.Output)*WeightOutput
}

// TTL is how long this call's cache writes stay warm.
func (c Call) TTL() time.Duration {
	if c.Cache1h > 0 {
		return cacheTTL1h
	}
	return cacheTTL5m
}

// CacheTTL is the warm window after the last call, given whether any recent
// call wrote to the 1-hour cache.
func CacheTTL(oneHour bool) time.Duration {
	if oneHour {
		return cacheTTL1h
	}
	return cacheTTL5m
}

// ColdAfter reports whether a call made gap after the last one finds the
// cache expired.
func ColdAfter(gap time.Duration, oneHour bool) bool { return gap > CacheTTL(oneHour) }

// RewriteUnits is what re-sending ctx tokens to a cold cache costs.
func RewriteUnits(ctx int64, oneHour bool) float64 {
	if oneHour {
		return float64(ctx) * WeightCache1h
	}
	return float64(ctx) * WeightCache5m
}

// WarmCallUnits is the floor a warm call at ctx tokens costs: the cache read.
func WarmCallUnits(ctx int64) float64 { return float64(ctx) * WeightCacheRd }

var usageMarker = []byte(`"usage"`)

// ParseCall reads a transcript line. ok is false for anything but an
// assistant line carrying usage.
func ParseCall(line []byte) (Call, bool) {
	if !bytes.Contains(line, usageMarker) {
		return Call{}, false
	}
	r := gjson.ParseBytes(line)
	if r.Get("type").String() != "assistant" {
		return Call{}, false
	}
	u := r.Get("message.usage")
	if !u.Exists() {
		return Call{}, false
	}
	c := Call{
		ID:        r.Get("message.id").String(),
		Input:     u.Get("input_tokens").Int(),
		CacheRead: u.Get("cache_read_input_tokens").Int(),
		Output:    u.Get("output_tokens").Int(),
		Sidechain: r.Get("isSidechain").Bool(),
	}
	if c.ID == "" {
		c.ID = r.Get("requestId").String()
	}
	c.Time, _ = time.Parse(time.RFC3339Nano, r.Get("timestamp").String())
	cc := u.Get("cache_creation")
	c.Cache5m = cc.Get("ephemeral_5m_input_tokens").Int()
	c.Cache1h = cc.Get("ephemeral_1h_input_tokens").Int()
	if total := u.Get("cache_creation_input_tokens").Int(); c.Cache5m+c.Cache1h == 0 && total > 0 {
		c.Cache5m = total // older transcripts report only the total, at the 5-min rate
	}
	return c, true
}

// HumanTokens renders n like 312k or 4.2M.
func HumanTokens(n float64) string {
	switch {
	case n >= 9_950_000:
		return trimFloat(n/1_000_000, 0) + "M"
	case n >= 999_500:
		return trimFloat(n/1_000_000, 1) + "M"
	case n >= 1000:
		return trimFloat(n/1000, 0) + "k"
	default:
		return trimFloat(n, 0)
	}
}
