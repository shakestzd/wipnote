package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
	"github.com/shakestzd/wipnote/internal/cloudenv/target"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/spf13/cobra"
)

type cloudSetup struct {
	id, hash, path string
	definition     definition.Definition
}
type probeReport struct {
	Hash    string `json:"hash"`
	Passed  bool   `json:"passed"`
	Failure string `json:"failure,omitempty"`
}

var environmentID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

func readSetup(dir, harness string) (cloudSetup, error) {
	var setup cloudSetup
	data, err := os.ReadFile(filepath.Join(dir, cloudEnvFile))
	if err != nil {
		return setup, fmt.Errorf("run wipnote cloud env write: %w", err)
	}
	f, err := definition.Parse(data)
	if err != nil {
		return setup, err
	}
	if err = f.Validate(); err != nil {
		return setup, err
	}
	id := f.CodexEnvironment
	if harness == "claude" {
		id = f.ClaudeEnvironment
	}
	if !environmentID.MatchString(id) || cloud.CheckText(id) != nil {
		return setup, fmt.Errorf("set a valid %s_environment in %s", harness, cloudEnvFile)
	}
	return cloudSetup{id, fmt.Sprintf("%x", sha256.Sum256(data)), filepath.Join(dir, "cloud-proof-"+harness+".json"), f.Definition}, nil
}

func cloudEnvironment(dir, harness string) (string, error) {
	setup, err := readSetup(dir, harness)
	if err == nil {
		data, readErr := os.ReadFile(setup.path)
		var report probeReport
		switch {
		case readErr != nil || json.Unmarshal(data, &report) != nil || !report.Passed || report.Failure != "":
			err = errors.New("cloud environment is unproved")
		case report.Hash != setup.hash:
			err = errors.New("cloud environment proof is stale")
		default:
			return setup.id, nil
		}
	}
	return "", fmt.Errorf("%w. Run wipnote cloud probe --harness %s", err, harness)
}

func cloudProbeCmd() *cobra.Command {
	var harness, base string
	cmd := &cobra.Command{Use: "probe", Short: "Run setup checks in a vendor cloud session and record proof for this definition", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			d, _, err := delegateSessionDeps(dir)
			if err != nil {
				return err
			}
			selected, err := chooseCloud(d, harness)
			if err != nil {
				return err
			}
			setup, err := readSetup(dir, selected)
			if err != nil {
				return err
			}
			if err = setup.probe(cmd.Context(), cloudService{d}, selected, base); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Cloud checks passed for", selected, setup.hash)
			return nil
		}}
	cmd.Flags().StringVar(&harness, "harness", "", "codex or claude")
	cmd.Flags().StringVar(&base, "base", "", "pushed base branch")
	return cmd
}

func (e cloudSetup) probe(ctx context.Context, svc cloudService, harness, base string) error {
	id := delegationledger.NewRunID()
	row := delegationledger.Record{ID: id, Name: "probe-" + id[4:], Mode: delegationledger.ModeCloud, Harness: harness}
	prompt := fmt.Sprintf("Cloud probe. Run all checks below. Do not change the project. Return only JSON with hash %q, boolean passed and optional failure naming the failed check and output line. Pass only when every check and setup step succeeds.\n%s", e.hash, target.CheckStep(e.definition))
	req, err := cloudRequest(ctx, base, id, prompt, e.id, false)
	if err != nil {
		return err
	}
	if err = filelock.WriteFileAtomic(e.path, []byte("{}"), 0600); err != nil {
		return err
	}
	if _, err = svc.start(ctx, row, req); err != nil {
		return err
	}
	body, err := svc.await(ctx, row)
	if err != nil {
		return errors.Join(err, svc.end(id, 1))
	}
	var report probeReport
	if json.Unmarshal([]byte(strings.TrimSpace(body)), &report) != nil || report.Hash != e.hash || !report.Passed || report.Failure != "" {
		return errors.Join(fmt.Errorf("cloud probe failed or returned invalid proof: %s", report.Failure), svc.end(id, 1))
	}
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return errors.Join(filelock.WriteFileAtomic(e.path, data, 0600), svc.end(id, 0))
}
