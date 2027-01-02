package hooks

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tidwall/gjson"
)

// The fixture has one line of every type and shape that live sessions of Claude
// Code 2.1.358 wrote. Long texts are cut, and fields nobody reads are left out.
func TestClassifyLine(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "claude-2.1.358-transcript-lines.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	seen := map[lineKind]int{}
	for in := bufio.NewScanner(f); in.Scan(); {
		c := gjson.ParseBytes(in.Bytes())
		want := lineKind(c.Get("want").String())
		seen[want]++
		if got := classifyLine(c.Get("line")); got != want {
			t.Errorf("%s: %s, want %s", c.Get("name"), got, want)
		}
	}
	for _, kind := range []lineKind{lineNone, linePrompt, lineReport, lineInside, lineStopped, lineAnswer, lineFailed} {
		if seen[kind] == 0 {
			t.Errorf("no line of kind %s", kind)
		}
	}
}

func asJSON(t *testing.T, l line) gjson.Result {
	t.Helper()
	data, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return gjson.ParseBytes(data)
}

// An older version writes no origin, so then the text has to tell.
func TestClassifyLineWithoutOrigin(t *testing.T) {
	for text, want := range map[string]lineKind{
		taskReport:                           lineReport,
		"[Request interrupted by user]":      lineStopped,
		"why does <task-notification> exist": linePrompt,
	} {
		if got := classifyLine(asJSON(t, userLine("", text))); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

// A report does not have to start with a tag that Claude Code is known to use,
// so the origin alone has to tell.
func TestClassifyLineByOrigin(t *testing.T) {
	for origin, want := range map[string]lineKind{
		"task-notification": lineReport,
		"human":             linePrompt,
		"plugin":            linePrompt,
	} {
		l := userLine("", "the build is done")
		l["origin"] = line{"kind": origin}
		if got := classifyLine(asJSON(t, l)); got != want {
			t.Errorf("origin %s: %s, want %s", origin, got, want)
		}
	}
}

func TestSyntheticEndsTurn(t *testing.T) {
	life := turnLife{started: true, turn: "current"}
	life.see(gjson.Parse(`{"type":"assistant","promptId":"current","message":{"model":"<synthetic>"}}`))
	if !life.over {
		t.Fatal("synthetic answer left turn open")
	}
}
