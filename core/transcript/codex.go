package transcript

import "github.com/tidwall/gjson"

type codex struct {
	totals    *Totals
	snapshots models
	model     string
	previous  Tokens
}

func codexTokens(u gjson.Result) Tokens {
	cached := u.Get("cached_input_tokens").Int()
	return Tokens{
		Input:         u.Get("input_tokens").Int() - cached,
		CacheRead:     cached,
		CacheCreation: u.Get("cache_write_input_tokens").Int(),
		Output:        u.Get("output_tokens").Int(),
	}
}

func (c *codex) read(r gjson.Result) {
	p := r.Get("payload")
	switch r.Get("type").String() {
	case "turn_context":
		c.model = p.Get("model").String()
	case "token_usage_record":
		models(c.totals.ByModel).add(p.Get("model").String(), codexTokens(p.Get("usage")))
	case "response_item":
		switch p.Get("type").String() {
		case "custom_tool_call", "function_call":
			c.totals.ToolCalls++
		}
	case "event_msg":
		switch p.Get("type").String() {
		case "item_completed":
			if p.Get("item.type").String() == "CommandExecution" && (p.Get("item.status").String() == "failed" || p.Get("item.exit_code").Int() != 0) {
				c.totals.FailedToolCalls++
			}
		case "token_count":
			if u := p.Get("info.total_token_usage"); u.IsObject() {
				c.snapshot(codexTokens(u))
			}
		}
	}
}

// Older rollouts only have cumulative counters. Attribute each delta to the active turn.
func (c *codex) snapshot(n Tokens) {
	prev := c.previous
	c.previous = n
	c.snapshots.add(c.model, Tokens{
		Input: n.Input - prev.Input, Output: n.Output - prev.Output,
		CacheRead: n.CacheRead - prev.CacheRead, CacheCreation: n.CacheCreation - prev.CacheCreation,
	})
}
