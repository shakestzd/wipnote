package main

// Register in main.go: rootCmd.AddCommand(orchestratorCmd())

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
)

// orchestratorConfig is the canonical config type, owned by core/hooks so the
// PreToolUse guard that enforces it and this CLI cannot drift apart
// (feat-567c0211).
type orchestratorConfig = hooks.OrchestratorConfig

func orchestratorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "orchestrator",
		Short: "Manage orchestrator mode",
	}
	cmd.AddCommand(orchestratorStatusCmd())
	cmd.AddCommand(orchestratorEnableCmd())
	cmd.AddCommand(orchestratorDisableCmd())
	return cmd
}

func orchestratorStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show orchestrator mode status",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runOrchestratorStatus()
		},
	}
}

func orchestratorEnableCmd() *cobra.Command {
	var strict bool
	cmd := &cobra.Command{
		Use:   "enable",
		Short: "Enable orchestrator mode",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runOrchestratorEnable(strict)
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", false, "Use strict enforcement mode")
	return cmd
}

func orchestratorDisableCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "disable",
		Short: "Disable orchestrator mode",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runOrchestratorDisable()
		},
	}
}

func runOrchestratorStatus() error {
	cfg, err := loadOrchestratorConfig()
	if err != nil {
		fmt.Println("Orchestrator: disabled (no config)")
		return nil
	}
	status := "disabled"
	if cfg.Enabled {
		status = "enabled"
	}
	fmt.Printf("Orchestrator: %s\n", status)
	if cfg.Mode != "" {
		fmt.Printf("  Mode:       %s\n", cfg.Mode)
	}
	fmt.Printf("  Violations: %d", cfg.Violations)
	if cfg.MaxViolations > 0 {
		fmt.Printf(" / %d", cfg.MaxViolations)
	}
	fmt.Println()
	return nil
}

func runOrchestratorEnable(strict bool) error {
	mode := hooks.OrchestratorModeGuidance
	if strict {
		mode = hooks.OrchestratorModeStrict
	}
	// Violations reset to 0 here: enabling is the documented way to clear an
	// escalation that has reached max_violations.
	cfg := orchestratorConfig{
		Enabled:       true,
		Mode:          mode,
		Violations:    0,
		MaxViolations: hooks.OrchestratorDefaultMaxViolations,
	}
	if err := saveOrchestratorConfig(cfg); err != nil {
		return err
	}
	fmt.Printf("Orchestrator enabled (mode: %s)\n", mode)
	return nil
}

func runOrchestratorDisable() error {
	cfg := orchestratorConfig{Enabled: false}
	if err := saveOrchestratorConfig(cfg); err != nil {
		return err
	}
	fmt.Println("Orchestrator disabled")
	return nil
}

func loadOrchestratorConfig() (orchestratorConfig, error) {
	dir, err := findWipnoteDir()
	if err != nil {
		return orchestratorConfig{}, err
	}
	cfg, ok := hooks.LoadOrchestratorConfig(dir)
	if !ok {
		return orchestratorConfig{}, fmt.Errorf("read config: %s not present or unreadable",
			hooks.OrchestratorConfigPath(dir))
	}
	return cfg, nil
}

func saveOrchestratorConfig(cfg orchestratorConfig) error {
	dir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	return hooks.SaveOrchestratorConfig(dir, cfg)
}

// beforeGuidanceWrite is a test seam: it runs right before the config is
// created, where another launch or `disable` can get in first.
var beforeGuidanceWrite = func() {}

// enableGuidanceAtLaunch turns orchestrator guidance mode on for a project
// that has no orchestrator.json. An existing config is never touched, so
// `disable` and `enable --strict` persist. Lean launches, delegate workers and
// subagents execute the work themselves, so they write nothing. No store is
// made, and a failed write is ignored: it must never stop a launch.
func enableGuidanceAtLaunch(dir string, lean bool) {
	if lean || os.Getenv(hooks.DelegateRunEnv) != "" || hooks.LaunchedInSubagent() {
		return
	}
	// The store that serves dir, as the hooks resolve it: in the repo, in the
	// main checkout of a linked worktree, or under the app home.
	owner := paths.StoreOwnerFor(dir)
	if owner == "" {
		return
	}
	beforeGuidanceWrite()
	_ = createOrchestratorConfig(filepath.Join(owner, ".wipnote"), hooks.OrchestratorConfig{
		Enabled: true, Mode: hooks.OrchestratorModeGuidance,
	})
}

// beforeConfigPublish is a test seam: it runs when the temp file is written and
// the final name has not been linked yet.
var beforeConfigPublish = func(tmp string) {}

// createOrchestratorConfig writes cfg only when no config exists. The file is
// written under a temp name and then linked, so a hook never reads part of it.
// Link fails when the name exists, so a concurrent writer is never overwritten.
func createOrchestratorConfig(wipnoteDir string, cfg hooks.OrchestratorConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	f, err := os.CreateTemp(wipnoteDir, "orchestrator-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	defer os.Remove(f.Name()) //nolint:errcheck // only ever the temp name
	_, err = f.Write(append(data, '\n'))
	if err = errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	beforeConfigPublish(f.Name())
	err = os.Link(f.Name(), hooks.OrchestratorConfigPath(wipnoteDir))
	if err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("publish config: %w", err)
	}
	return nil
}
