package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/codex"
	"os"
	"slices"
	"strings"
)

// ErrBadFlag refuses a harness flag that would break the worker's lifecycle.
var ErrBadFlag = errors.New("delegate: harness flag not allowed")

// reservedFlags are the flags wipnote sets itself or that end the interactive
// session a worker depends on: a print run has no input line, and another
// session id would break the claim and the resume record.
var reservedFlags = map[string]map[string]string{
	HarnessClaude: {
		"-p": "print", "--print": "print", "-r": "resume", "--resume": "resume", "-c": "continue", "--continue": "continue",
		"--session-id": "session id", "-n": "name", "--name": "name", "--fork-session": "resume",
	},
	HarnessCodex: {"exec": "print", "e": "print", "review": "print", "resume": "resume", "--last": "resume"},
	HarnessAntigravity: {
		"-p": "print", "--print": "print", "--prompt": "print", "-i": "first prompt", "--prompt-interactive": "first prompt",
		"-r": "resume", "--resume": "resume", "--conversation": "resume", "-c": "continue", "--continue": "continue",
		"--settings": "session settings", // boot passes its own, with the trusted folder
	},
}

func checkCodexFlags(flags []string, saved bool) error {
	overrides, err := workerFeatureFlags(flags)
	if err != nil {
		return err
	}
	if key := disabledWorkerFeature(overrides.Features); key != "" {
		return fmt.Errorf("%w: Codex workers require %s", ErrBadFlag, key)
	}
	for _, u := range flagUnits(HarnessCodex, flags) {
		key, _, _ := strings.Cut(u.name, ".")
		switch key {
		case "profile":
			// The worker generates --profile, never a raw profile override.
			if saved {
				continue
			}
		case "c:profile", "c:profiles", "c:plugins", "c:mcp_servers", "dangerously-bypass-hook-trust":
			if saved {
				return fmt.Errorf("%w: saved %s conflicts with worker settings. Start a new worker with wipnote delegate spawn without --resume", ErrBadFlag, key)
			}
		default:
			continue
		}
		return fmt.Errorf("%w: %s conflicts with the worker setup", ErrBadFlag, key)
	}
	return nil
}

// checkExtra refuses a reserved flag after -- and a model given twice.
func checkExtra(o SpawnOptions) error {
	if o.Harness == HarnessCodex {
		if err := checkCodexFlags(o.Extra, false); err != nil {
			return err
		}
		for _, saved := range [][]string{o.Flags, o.oldFlags} {
			if err := checkCodexFlags(saved, true); err != nil {
				return err
			}
		}
	}
	for _, f := range o.Extra {
		name, _, _ := strings.Cut(f, "=")
		if why, ok := reservedFlags[o.Harness][name]; ok {
			return fmt.Errorf("%w: %s (%s): wipnote runs this worker interactively and tracks its session; use delegate run or delegate spawn --resume", ErrBadFlag, name, why)
		}
	}
	if inExtra := FlagValue(o.Extra); o.Model != "" && inExtra != "" {
		return fmt.Errorf("%w: the model is given twice: --model %s and %s after --", ErrBadFlag, o.Model, inExtra)
	}
	return nil
}

// harnessFlags turns a spawn's choices into the flags boot passes. A resume
// keeps the flags inheritSetup made from the old run's, so a worker on a cheap
// model or a read-only sandbox does not come back on the default one. A Claude
// worker gets its profile (the user's choice, else the default) and the lean
// flags unless the profile is full.
func harnessFlags(ctx context.Context, o *SpawnOptions) error {
	if err := checkSetup(*o); err != nil {
		return err
	}
	if err := checkExtra(*o); err != nil {
		return err
	}
	if o.inherited || (len(o.Flags) > 0 && o.Effort == "" && len(o.Extra) == 0) {
		return nil
	}
	inExtra := FlagValue(o.Extra)
	if o.Harness == HarnessClaude {
		name, p, err := o.Config.Resolve(o.Profile)
		if err != nil {
			return err
		}
		if err := checkCacheTTL(o.CacheTTL); err != nil {
			return err
		}
		applyProfile(o, name, p)
		if err := checkCacheTTL(o.CacheTTL); err != nil {
			return err
		}
	}
	if err := checkReviewExtra(*o); err != nil {
		return err
	}
	o.Extra = append(o.carriedFlags(), o.Extra...)
	flags := modelEffortFlags(o)
	o.Flags = append(flags, o.Extra...)
	if o.Harness == HarnessCodex && o.Profile == ProfileReview {
		o.Flags = codexSandboxFlags(o.Flags, false, "")
	}
	if o.Harness == HarnessClaude && hasFlag(o.Extra, "--settings") {
		o.settings = settingsCaller
	}
	if o.Harness == HarnessClaude && !o.Full {
		if err := o.addLeanFlags(ctx); err != nil {
			return err
		}
	}
	if o.Model == "" {
		o.Model = inExtra
	}
	return nil
}

// CheckLocal refuses a spawn whose words for the harness may send the work to a
// vendor cloud. A resume has no harness before its old run was read, and is
// checked with the old run's flags then.
func (o SpawnOptions) CheckLocal() error {
	if !ValidHarness(o.Harness) {
		return nil
	}
	words := o.Flags
	if len(words) == 0 {
		words = o.Extra
	}
	if err := cloudgate.Check(cloudgate.Worker(o.Harness, words)); err != nil {
		return fmt.Errorf("delegate spawn: %w", err)
	}
	return nil
}

// A container owns the sandbox and puts its brief immediately after it.
// A host review replaces any sandbox inherited from the original run.
func codexSandboxFlags(flags []string, container bool, brief string) []string {
	if !container {
		return changeFlags(HarnessCodex, flags, []string{"--sandbox", string(codex.ReadOnly)}, nil)
	}
	out := []string{"--sandbox", string(codex.DangerFullAccess)}
	if brief != "" {
		out = append(out, brief)
	}
	for _, u := range flagUnits(HarnessCodex, flags) {
		if !slices.Contains(reviewWideningFlags[HarnessCodex], u.name) {
			out = append(out, u.words...)
		}
	}
	return append(out, flags[len(ownFlags(flags)):]...)
}

// modelEffortFlags are --model and the effort flag the harness takes.
func modelEffortFlags(o *SpawnOptions) []string {
	var flags []string
	if o.Model != "" {
		flags = append(flags, "--model", o.Model)
	}
	if o.Effort != "" {
		switch o.Harness {
		case HarnessClaude, HarnessAntigravity:
			flags = append(flags, "--effort", o.Effort)
		case HarnessCodex:
			flags = append(flags, "-c", fmt.Sprintf("model_reasoning_effort=%q", o.Effort))
		}
	}
	return flags
}

// addLeanFlags resolves the MCP servers and plugins asked for and appends the
// lean flags. The MCP config itself is held until the run folder exists.
func (o *SpawnOptions) addLeanFlags(ctx context.Context) error {
	o.Lean = true
	root := paths.CodeRoot(o.Root) // .mcp.json is in the source repo
	if root == "" {
		root = o.Cwd
	}
	plan, err := resolveMCP(ctx, o.MCP, root)
	if err != nil {
		return err
	}
	plugins, err := resolvePlugins(o.Plugins)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	if o.Container {
		home = "" // the container has its own home
	}
	var roots []string
	if !o.ProjectRules && !o.Container {
		roots = []string{root, o.Cwd}
	}
	spec := LeanSpec{Home: home, UserRules: o.UserRules, RulesRoots: roots, Tools: o.Tools, Disallowed: o.Disallowed, Plugins: plugins,
		Deny: unionNames(plan.Deny, o.oldDenied), Open: plan.Open, MCP: len(o.MCP) > 0, CacheTTL: o.CacheTTL}
	o.Flags = append(o.Flags, LeanFlags(o.Extra, spec)...)
	if o.settings == "" {
		o.settings = settingsWipnote
	}
	if len(plan.Servers) > 0 {
		o.mcpConfig, err = json.Marshal(map[string]any{"mcpServers": plan.Servers})
	}
	return err
}

// FlagValue returns the model a harness argv asks for, or "": --model, Codex's
// -m, or either with =.
func FlagValue(args []string) string {
	for i, a := range args {
		switch {
		case (a == "--model" || a == "-m") && i+1 < len(args):
			return args[i+1]
		case strings.HasPrefix(a, "--model="):
			return strings.TrimPrefix(a, "--model=")
		case strings.HasPrefix(a, "-m="):
			return strings.TrimPrefix(a, "-m=")
		}
	}
	return ""
}
