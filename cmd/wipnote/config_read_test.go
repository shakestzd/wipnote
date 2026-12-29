package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestConfigReadCLI(t *testing.T) {
	configFixtureDir(t)
	if err := os.WriteFile(".mcp.json", []byte(`{"headers":{"X":"fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if c, _, err := buildRoot().Find([]string{"config", "list"}); err != nil || c.Name() != "list" {
		t.Fatal("missing registration")
	}
	for _, args := range [][]string{{"list"}, {"list", "--json"}, {"show", ".mcp.json"}, {"show", ".mcp.json", "--json"}} {
		guardConfigFixture(t)
		cmd := configCmd()
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if args[len(args)-1] == "--json" && !json.Valid(buf.Bytes()) {
			t.Fatal("invalid json")
		}
		if args[0] == "list" && (!strings.Contains(buf.String(), ".mcp.json") || !strings.Contains(buf.String(), "team")) {
			t.Fatal("missing metadata")
		}
		if args[0] == "show" && (!strings.Contains(buf.String(), "<redacted>") || strings.Contains(buf.String(), "fixture")) {
			t.Fatal("unsafe show")
		}
	}
}
