package session

import "testing"

func TestDelegateProfileCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name   string
		opts   SpawnOptions
		claude bool
	}{
		{"standard", SpawnOptions{Profile: "standard"}, false},
		{"review", SpawnOptions{Profile: "review"}, false},
		{"full", SpawnOptions{Profile: "full"}, false},
		{"plugin", SpawnOptions{Plugins: []string{"toolkit"}}, false},
		{"server", SpawnOptions{MCP: []string{"local"}}, false},
		{"deep", SpawnOptions{Profile: "deep"}, true},
		{"simple", SpawnOptions{Profile: "simple"}, true},
		{"custom", SpawnOptions{Profile: "custom"}, true},
		{"tools", SpawnOptions{Tools: []string{"Read"}}, true},
		{"user", SpawnOptions{UserRules: true}, true},
		{"project", SpawnOptions{ProjectRules: true}, true},
		{"cache", SpawnOptions{CacheTTL: "5m"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.opts.RequiresClaude() != tc.claude {
				t.Errorf("want RequiresClaude %v", tc.claude)
			}
			for _, name := range []string{"codex", "claude"} {
				o := tc.opts
				o.Harness = name
				if err := checkSetup(o); (err != nil) != (name == "codex" && tc.claude) {
					t.Errorf("%s unexpected validation: %v", name, err)
				}
			}
		})
	}
}
