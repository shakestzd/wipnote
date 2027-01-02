package usage

import (
	"slices"
	"sort"
	"time"
)

// Aggregate accumulates a scan; Report turns it into what `wipnote usage`
// prints.
type Aggregate struct {
	tokens   TokenUnits
	subUnits float64
	contexts []int64
	sessions map[string]*sessionAgg
	tools    map[string]*ToolRow
	biggest  []OutputRow
	rebuilds int
	rebUnits float64
	calls    int
	images   map[string]*ImageRow
	// The fresh-start figures, see freshstart.go.
	heads      map[string]*sessionHead
	ownCalls   []sessionCall
	unreadable []Unreadable
}

// TokenUnits is units by token type.
type TokenUnits struct {
	Input, CacheRead, Cache5m, Cache1h, Output float64
}

// Total is the sum over token types.
func (t TokenUnits) Total() float64 { return t.Input + t.CacheRead + t.Cache5m + t.Cache1h + t.Output }

type sessionAgg struct {
	project      string
	units        float64
	calls        int
	peak         int64
	first, last  time.Time
	rebuilds     int
	rebuildUnits float64
}

// ToolRow is how much tool output one tool put into context.
type ToolRow struct {
	Tool  string  `json:"tool"`
	Chars int64   `json:"chars"`
	Count int     `json:"count"`
	Share float64 `json:"share"`
}

// ImageRow is the images one tool put into context. Their size is that of the
// encoded data in the transcript, which says nothing about their tokens.
type ImageRow struct {
	Tool         string `json:"tool"`
	Images       int    `json:"images"`
	EncodedChars int64  `json:"encoded_chars"`
}

// OutputRow is one large tool result.
type OutputRow struct {
	Tool    string    `json:"tool"`
	Chars   int64     `json:"chars"`
	Session string    `json:"session"`
	Time    time.Time `json:"time"`
}

func newAggregate() *Aggregate {
	return &Aggregate{sessions: map[string]*sessionAgg{}, tools: map[string]*ToolRow{},
		images: map[string]*ImageRow{}, heads: map[string]*sessionHead{}}
}

func (a *Aggregate) addCall(fs *fileScan, c Call) {
	a.calls++
	a.tokens.Input += float64(c.Input) * WeightInput
	a.tokens.CacheRead += float64(c.CacheRead) * WeightCacheRd
	a.tokens.Cache5m += float64(c.Cache5m) * WeightCache5m
	a.tokens.Cache1h += float64(c.Cache1h) * WeightCache1h
	a.tokens.Output += float64(c.Output) * WeightOutput
	a.contexts = append(a.contexts, c.Context())
	s := a.session(fs.meta)
	u := c.Units()
	s.units += u
	if fs.meta.subagent {
		a.subUnits += u
		return
	}
	s.calls++
	s.peak = max(s.peak, c.Context())
	if s.first.IsZero() || c.Time.Before(s.first) {
		s.first = c.Time
	}
	if c.Time.After(s.last) {
		s.last = c.Time
	}
	if fs.hasPrev && isIdleRebuild(fs.prev, c, fs.oneHour) {
		ru := float64(c.Cache5m)*WeightCache5m + float64(c.Cache1h)*WeightCache1h
		s.rebuilds++
		s.rebuildUnits += ru
		a.rebuilds++
		a.rebUnits += ru
	}
}

// isIdleRebuild reports whether c rewrote the context because the cache
// expired in the gap since prev: the gap passed the TTL and most of the
// prompt was written, not read.
func isIdleRebuild(prev, c Call, oneHour bool) bool {
	if c.Time.IsZero() || prev.Time.IsZero() || c.Context() < 20_000 {
		return false
	}
	return ColdAfter(c.Time.Sub(prev.Time), oneHour) && c.CacheWrite()*2 >= c.Context()
}

func (a *Aggregate) session(m fileMeta) *sessionAgg {
	s, ok := a.sessions[m.session]
	if !ok {
		s = &sessionAgg{project: m.project}
		a.sessions[m.session] = s
	}
	return s
}

// head returns the head of a top-level transcript.
func (a *Aggregate) head(m fileMeta) *sessionHead {
	h, ok := a.heads[m.session]
	if !ok {
		h = &sessionHead{files: map[string]time.Time{}}
		a.heads[m.session] = h
	}
	return h
}

func (a *Aggregate) addImages(tool string, n int, encoded int64) {
	r, ok := a.images[tool]
	if !ok {
		r = &ImageRow{Tool: tool}
		a.images[tool] = r
	}
	r.Images += n
	r.EncodedChars += encoded
}

const biggestKept = 10

func (a *Aggregate) addToolOutput(tool string, chars int64, session string, ts time.Time) {
	t, ok := a.tools[tool]
	if !ok {
		t = &ToolRow{Tool: tool}
		a.tools[tool] = t
	}
	t.Chars += chars
	t.Count++
	if len(a.biggest) < biggestKept || chars > a.biggest[len(a.biggest)-1].Chars {
		a.biggest = append(a.biggest, OutputRow{Tool: tool, Chars: chars, Session: session, Time: ts})
		sort.Slice(a.biggest, func(i, j int) bool { return a.biggest[i].Chars > a.biggest[j].Chars })
		if len(a.biggest) > biggestKept {
			a.biggest = a.biggest[:biggestKept]
		}
	}
}

// Report is the summary `wipnote usage` prints.
type Report struct {
	Weights          string       `json:"weights"`
	Since            time.Time    `json:"since"`
	TotalUnits       float64      `json:"total_units"`
	ByType           TokenUnits   `json:"units_by_type"`
	Calls            int          `json:"calls"`
	Sessions         int          `json:"sessions"`
	MedianContext    int64        `json:"median_context"`
	P90Context       int64        `json:"p90_context"`
	MedianCalls      int          `json:"median_calls_per_session"`
	Top10Share       float64      `json:"top10_session_share"`
	MultiDayShare    float64      `json:"multi_day_session_share"`
	SubagentShare    float64      `json:"subagent_share"`
	IdleRebuilds     int          `json:"idle_rebuilds"`
	IdleRebuildShare float64      `json:"idle_rebuild_share"`
	OneHourShare     float64      `json:"one_hour_cache_write_share"`
	TopSessions      []SessionRow `json:"top_sessions"`
	Tools            []ToolRow    `json:"tool_output_by_tool"`
	Images           []ImageRow   `json:"image_results_by_tool,omitempty"`
	Biggest          []OutputRow  `json:"biggest_tool_outputs"`
	FreshStart       *FreshReport `json:"fresh_start,omitempty"`
	Unreadable       []Unreadable `json:"unreadable,omitempty"`
}

// SessionRow is one session in the top list.
type SessionRow struct {
	ID           string        `json:"session"`
	Project      string        `json:"project"`
	Units        float64       `json:"units"`
	Share        float64       `json:"share"`
	PeakContext  int64         `json:"peak_context"`
	Span         time.Duration `json:"span_ns"`
	Calls        int           `json:"calls"`
	IdleRebuilds int           `json:"idle_rebuilds"`
}

// Report builds the summary, listing the top n sessions.
func (a *Aggregate) Report(since time.Time, n int) Report {
	total := a.tokens.Total()
	r := Report{Weights: WeightsSummary, Since: since, TotalUnits: total, ByType: a.tokens,
		Calls: a.calls, Sessions: len(a.sessions), IdleRebuilds: a.rebuilds}
	r.MedianContext, r.P90Context = percentile(a.contexts, 50), percentile(a.contexts, 90)
	r.SubagentShare = share(a.subUnits, total)
	r.IdleRebuildShare = share(a.rebUnits, total)
	r.OneHourShare = share(a.tokens.Cache1h/WeightCache1h, a.tokens.Cache1h/WeightCache1h+a.tokens.Cache5m/WeightCache5m)
	rows := a.sessionRows(total)
	r.MedianCalls = medianCalls(rows)
	for i, row := range rows {
		if i < 10 {
			r.Top10Share += row.Share
		}
		if row.Span > 24*time.Hour {
			r.MultiDayShare += row.Share
		}
	}
	r.TopSessions = rows[:min(n, len(rows))]
	r.Tools, r.Images = a.toolRows(), a.imageRows()
	r.Unreadable = a.unreadable
	r.Biggest = a.biggest
	return r
}

func (a *Aggregate) sessionRows(total float64) []SessionRow {
	rows := make([]SessionRow, 0, len(a.sessions))
	for id, s := range a.sessions {
		rows = append(rows, SessionRow{ID: id, Project: s.project, Units: s.units, Share: share(s.units, total),
			PeakContext: s.peak, Span: s.last.Sub(s.first), Calls: s.calls, IdleRebuilds: s.rebuilds})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Units > rows[j].Units })
	return rows
}

func (a *Aggregate) toolRows() []ToolRow {
	var total int64
	rows := make([]ToolRow, 0, len(a.tools))
	for _, t := range a.tools {
		total += t.Chars
		rows = append(rows, *t)
	}
	for i := range rows {
		rows[i].Share = share(float64(rows[i].Chars), float64(total))
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Chars > rows[j].Chars })
	return rows
}

func (a *Aggregate) imageRows() []ImageRow {
	rows := make([]ImageRow, 0, len(a.images))
	for _, r := range a.images {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].EncodedChars > rows[j].EncodedChars || rows[i].EncodedChars == rows[j].EncodedChars && rows[i].Tool < rows[j].Tool
	})
	return rows
}

func medianCalls(rows []SessionRow) int {
	calls := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.Calls > 0 {
			calls = append(calls, int64(r.Calls))
		}
	}
	return int(percentile(calls, 50))
}

func percentile(v []int64, p int) int64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	return s[min(len(s)-1, len(s)*p/100)]
}

func share(part, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return part / total
}
