package main

import (
	"cmp"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/propen"
)

// Connect the shared host login check here when one exists.
var spawnLogin = func(string) session.LoginState { return session.LoginUnknown }

func warnHarnessOrder(w io.Writer, cfg session.DelegateConfig) {
	if cfg.InvalidHarnessOrder {
		fmt.Fprintf(w, "wipnote: warning: delegate.harnessOrder must be a list of strings. Using the default order: %s\n", strings.Join(session.DefaultHarnessOrder(), ", "))
		return
	}
	seen := map[string]bool{}
	for _, name := range cfg.HarnessOrder {
		name = strings.TrimSpace(name)
		if !session.ValidHarness(name) && !seen[name] {
			fmt.Fprintf(w, "wipnote: warning: ignoring unknown harness %q in delegate.harnessOrder\n", name)
			seen[name] = true
		}
	}
}

func routeSpawn(o *session.SpawnOptions, resume string, order []string, profileGiven bool) (string, error) {
	var claudeReason string
	switch {
	case o.Harness != "":
		return "explicit --harness", nil
	case resume != "":
		return "--resume keeps the recorded harness", nil
	case len(o.Plugins)+len(o.MCP) > 0:
		return "", fmt.Errorf("delegate spawn: specify --harness for --plugin or --mcp")
	case o.RequiresClaude():
		claudeReason = "profile or flags require Claude"
	case len(o.Extra) > 0:
		return "", fmt.Errorf("delegate spawn: specify --harness for flags after --")
	case o.Model != "":
		if !session.ClaudeModel(o.Model) {
			return "", fmt.Errorf("delegate spawn: specify --harness for --model %q", o.Model)
		}
		claudeReason = "--model selects Claude"
	}
	// Only Claude and Codex support containers. When Claude is the only
	// possible worker, the image supplies it independently of the host.
	if o.Container && (claudeReason != "" || o.CheckContainerHarness(session.HarnessCodex) != nil) {
		o.Harness = session.HarnessClaude
		return cmp.Or(claudeReason, "container setup requires Claude"), nil
	}
	candidates, err := spawnCandidates(o, claudeReason != "", profileGiven)
	if err != nil {
		return "", err
	}
	now := time.Now()
	var weekly *session.WeeklyQuota
	for i, c := range candidates {
		if c.Name == session.HarnessClaude && c.Login != session.SignedOut {
			weekly = spawnWeeklyQuota(o, now)
			candidates[i].Weekly = weekly
		}
	}
	name, reason := session.RouteHarness(o.Profile == session.ProfileReview, candidates, agent.DetectEnvHarness(), order, now)
	if name == "" {
		return "", fmt.Errorf("delegate spawn: %s", reason)
	}
	o.Harness = name
	if claudeReason != "" && weekly == nil {
		return claudeReason, nil
	}
	return cmp.Or(claudeReason, reason) + ". " + quotaReason(weekly, now), nil
}

func spawnCandidates(o *session.SpawnOptions, claudeOnly, profileGiven bool) ([]session.Candidate, error) {
	programs, err := propen.Reviewers("", "", exec.LookPath)
	if err != nil && !o.Container {
		if o.Profile != session.ProfileReview {
			return nil, fmt.Errorf("delegate spawn: no worker is installed: codex, claude or agy")
		}
		return nil, fmt.Errorf("delegate spawn: %w", err)
	}
	if o.Container && !slices.Contains(programs, session.HarnessClaude) {
		programs = append(programs, session.HarnessClaude)
	}
	var candidates []session.Candidate
	for _, name := range programs {
		if name == "agy" {
			if profileGiven {
				continue
			}
			name = session.HarnessAntigravity
		}
		if claudeOnly && name != session.HarnessClaude {
			continue
		}
		if o.CheckContainerHarness(name) != nil {
			continue
		}
		candidates = append(candidates, session.Candidate{Name: name, Login: spawnLogin(name)})
	}
	return candidates, nil
}
