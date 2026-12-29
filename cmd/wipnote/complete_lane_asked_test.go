package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only a person who asks loses the lane, by flag or by project config.
func TestCompleteRemovesLaneOnlyWhenAsked(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		flags  []string
		gone   bool
	}{
		"default":               {"", nil, false},
		"flag":                  {"", []string{"--remove-lane"}, true},
		"config on":             {"true", nil, true},
		"config off":            {"false", nil, false},
		"config is not a bool":  {`"yes"`, nil, false},
		"flag off beats config": {"true", []string{"--remove-lane=false"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			root, hgDir, feat, wt := startedLane(t)
			if tc.config != "" {
				writeGuardFile(t, filepath.Join(hgDir, "config.json"), `{"remove_lane_on_complete":`+tc.config+`}`)
			}
			out := completeWith(t, feat, tc.flags...)
			_, err := os.Stat(wt)
			if gone := os.IsNotExist(err); gone != tc.gone || hasRef(root, "feature/"+feat) == tc.gone {
				t.Errorf("worktree gone = %v, want %v\n%s", gone, tc.gone, out)
			}
			if said := strings.Contains(out, "Lane worktree"); said != tc.gone {
				t.Errorf("output names the lane = %v, want %v:\n%s", said, tc.gone, out)
			}
		})
	}
}
