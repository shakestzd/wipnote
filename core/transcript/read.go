// Package transcript reads session totals from local harness JSONL files.
package transcript

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
	"github.com/tidwall/gjson"
)

// Tokens separates uncached input from cache reads. Missing counters remain zero.
type Tokens struct {
	Input, Output, CacheRead, CacheCreation int64
}

// Totals counts only explicit failures. Antigravity omits cache creation.
type Totals struct {
	Available                  bool
	ByModel                    map[string]Tokens
	First, Last                time.Time
	ToolCalls, FailedToolCalls int
}

type models map[string]Tokens

func (m models) add(model string, n Tokens) {
	v := m[model]
	v.Input += n.Input
	v.Output += n.Output
	v.CacheRead += n.CacheRead
	v.CacheCreation += n.CacheCreation
	m[model] = v
}

// Read accepts claude, codex or antigravity. A missing file returns zero Totals and nil.
func Read(harness, path string) (Totals, error) {
	t := Totals{Available: true, ByModel: make(models)}
	var consume func(gjson.Result)
	var c codex
	switch harness {
	case "claude":
		consume = t.claude()
	case "codex":
		c = codex{totals: &t, snapshots: make(models)}
		consume = c.read
	case "antigravity":
		consume = t.antigravity
	default:
		return Totals{}, fmt.Errorf("unsupported harness %q", harness)
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Totals{}, nil
	}
	if err != nil {
		return Totals{}, err
	}
	defer f.Close()
	err = readLines(bufio.NewReader(f), func(r gjson.Result) {
		ts := r.Get("timestamp")
		if harness == "antigravity" {
			ts = r.Get("created_at")
		}
		if at := ts.Time(); !at.IsZero() {
			if t.First.IsZero() || at.Before(t.First) {
				t.First = at
			}
			if at.After(t.Last) {
				t.Last = at
			}
		}
		consume(r)
	})
	if err != nil {
		return Totals{}, err
	}
	if harness == "codex" && len(t.ByModel) == 0 {
		t.ByModel = c.snapshots
	}
	return t, nil
}

func (t *Totals) claude() func(gjson.Result) {
	seen := map[string]bool{}
	return func(r gjson.Result) {
		// Split assistant blocks repeat usage but carry distinct tool calls.
		for _, block := range r.Get("message.content").Array() {
			switch block.Get("type").String() {
			case "tool_use":
				t.ToolCalls++
			case "tool_result":
				if block.Get("is_error").Bool() {
					t.FailedToolCalls++
				}
			}
		}
		if r.Get("type").String() != "assistant" {
			return
		}
		c, ok := usage.ParseCall([]byte(r.Raw))
		if !ok || seen[c.ID] {
			return
		}
		if c.ID != "" {
			seen[c.ID] = true
		}
		models(t.ByModel).add(r.Get("message.model").String(), Tokens{c.Input, c.Output, c.CacheRead, c.CacheWrite()})
	}
}

func (t *Totals) antigravity(r gjson.Result) {
	switch r.Get("type").String() {
	case "PLANNER_RESPONSE":
		models(t.ByModel).add(r.Get("model").String(), Tokens{
			Input: r.Get("input_tokens").Int(), Output: r.Get("output_tokens").Int(), CacheRead: r.Get("cache_read_tokens").Int(),
		})
		t.ToolCalls += len(r.Get("tool_calls").Array())
	case "GENERIC":
		if r.Get("status").String() == "ERROR" || r.Get("exit_code").Int() != 0 {
			t.FailedToolCalls++
		}
	}
}

func readLines(reader *bufio.Reader, consume func(gjson.Result)) error {
	const limit = 64 << 20
	var line []byte
	for {
		fragment, more, err := reader.ReadLine()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if len(line) <= limit {
			line = append(line, fragment...)
		}
		if more {
			continue
		}
		if len(line) <= limit && gjson.ValidBytes(line) {
			consume(gjson.ParseBytes(line))
		}
		line = line[:0]
	}
}
