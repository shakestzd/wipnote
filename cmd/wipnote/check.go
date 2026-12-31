package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/shakestzd/wipnote/core/paths"
	"os"
	"path/filepath"
	"strings"

	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/guardprofile"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/slug"
	"github.com/shakestzd/wipnote/internal/gate"
	"github.com/spf13/cobra"
)

// gateResult holds the outcome of a single quality gate.
type gateResult struct {
	name   string
	passed bool
	err    error
}

func checkCmd() *cobra.Command {
	var goOnly, pythonOnly, skipTests, gateOnly bool
	var gateWorkItem string
	var gateResearchWaiver string

	cmd := &cobra.Command{
		Use:   "check",
		Short: "Run automated quality gate checks",
		Long: `Run quality gate checks for the project.

Detects which languages are present and runs the appropriate gates:
  Go:     go build ./...  |  go vet ./...  |  go test -short ./...
  Python: uv run ruff check --fix  |  uv run ruff format  |  uv run mypy src/  |  uv run pytest

Launch-readiness contention gate (plan-ae0c37b2, feat-156e0a1a):

  The SQLITE_BUSY contention stress fixture is a launch gate, not a
  routine quality gate — it is heavy (20 producers × 30 seconds × 3
  consecutive runs) and is skipped by default to keep iteration fast.
  Run it explicitly before tagging a release:

      go test -run TestSQLiteContentionStress -count=3 ./cmd/wipnote/

  Pass criterion: ZERO SQLITE_BUSY from first-party producers
  (hook_writer / indexer / cli_mutation / writer_service) across all
  three runs. External producers (MCP, user-installed tools) are not
  gated — see the boundary inventory in cmd/wipnote/sqlite_write_boundary_test.go.

  This complements the always-on writable-open boundary
  (TestWritableDBOpenBoundary) which fails CI if any direct writable
  open is added in hook/indexer/receiver/event-capture paths.

With --gate, changed code over a size review trigger (module 500 lines,
function 50) fails unless a "wipnote:size-ok: <reason>" comment records why it
stays whole. Legacy code already over a trigger at base is only noted.
It also prints evidence, never a failure: removed tests, added skips and edits
to CI, lint and guard config.

Returns exit code 0 if all gates pass, 1 if any fail.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			projectRoot, err := resolveProjectRoot()
			if err != nil {
				return err
			}
			if gateOnly {
				if goOnly || pythonOnly || skipTests {
					return fmt.Errorf("--gate runs the full project gate and cannot be combined with --go-only, --python-only, or --skip-tests")
				}
				sessionID := hooks.EnvSessionID("")
				agentID := dbpkg.NormaliseAgentID(os.Getenv("WIPNOTE_AGENT_ID"))
				workItemID := resolveGateWorkItem(projectRoot, sessionID, agentID, gateWorkItem, os.Stderr)
				// Scoped to the resolved work item (bug-a5a846bc, #150): only
				// THIS item's own unresolved deferred artifact-commit intents
				// block the gate. Unrelated queue backlog from other,
				// previously-completed items is reported as a non-blocking
				// advisory below, not a hard failure.
				if err := failIfPendingDeferredArtifactCommits(projectRoot, workItemID, os.Stderr); err != nil {
					return err
				}
				// Research-first gate: cheap, so it runs before the full gate.
				if workItemID == "" && strings.TrimSpace(gateResearchWaiver) != "" {
					return fmt.Errorf("--research-waiver needs a work item: pass --work-item <id>")
				}
				if workItemID != "" {
					if err := checkResearchGateForWorkItem(os.Stderr, projectRoot, workItemID, gateResearchWaiver); err != nil {
						return err
					}
				}
				// Size review triggers on changed code only (GitHub #312).
				if err := checkChangedCodeSize(os.Stdout, gate.CodeRoot(projectRoot)); err != nil {
					return err
				}
				// Evidence only (feat-a1daeef8): removed tests, added skips and
				// config edits print here and never change the exit code.
				writeGateEvidence(os.Stdout, gate.CodeRoot(projectRoot))
				result, err := runSessionGate(projectRoot, sessionID, workItemID, "check", guardprofile.PhaseQuality, os.Stdout, os.Stderr)
				if err != nil {
					return err
				}
				if result.Record != nil {
					fmt.Printf("\nRecorded gate result for session %s", result.Record.SessionID)
					if result.Record.WorkItemID != "" {
						fmt.Printf(" (work item %s)", result.Record.WorkItemID)
					}
					fmt.Printf(" with signature %s\n", slug.Truncate(result.Record.Signature, 12))
				}
				// Warn only (feat-f3b00ab5): a red, conflicted or threaded linked
				// PR adds one line and never changes the gate's exit code.
				writeGatePRWarning(os.Stdout, linkRunner, workItemID)
				if !result.Passed {
					if result.Skipped {
						return fmt.Errorf("quality gate skipped — no supported project manifest detected; see WARN above (this is not a pass)")
					}
					return fmt.Errorf("quality gates failed — no passing session-local gate record was written")
				}
				// bug-b3d49476 (#154): wipnote's own internal launch-readiness
				// roster must never leak into an unrelated user project's gate
				// output — only surface it when the gate is running inside
				// wipnote's own repository (dogfooding). bug-bdc71067 (#163):
				// it is also repo-wide, not about the current work item, so a
				// --work-item-scoped gate run skips it entirely rather than
				// mixing it into per-item output.
				if showLaunchReadinessReminder(isWipnoteSelfRepo(paths.CodeRoot(projectRoot)), workItemID) {
					defer printContentionGateReminder()
				}
				return nil
			}

			ctx, stop := gateSignalContext()
			defer stop()

			var results []gateResult
			ranAny := false

			// Code gates run on the source repo; gate state above stays with the store.
			projectRoot = paths.CodeRoot(projectRoot)
			if !pythonOnly && hasGoProject(projectRoot) {
				ranAny = true
				results = append(results, runGoGates(ctx, projectRoot, skipTests)...)
				if err := plainGateStop(ctx, results); err != nil {
					return err
				}
			}

			if !pythonOnly && hasNodeProject(projectRoot) {
				ranAny = true
			}

			if !goOnly && hasPythonProject(projectRoot) {
				ranAny = true
				results = append(results, runPythonGates(ctx, projectRoot, skipTests)...)
				if err := plainGateStop(ctx, results); err != nil {
					return err
				}
			}

			if !ranAny {
				fmt.Println("No supported project detected (Go: look for go.mod at project root or subdirectories; Python: src/python; Node: package.json).")
				return nil
			}

			// Slice-10 reminder: even when `wipnote check` passes the
			// routine gates, the contention stress fixture must be run
			// before a release. We surface this as a soft reminder
			// rather than a hard failure so iteration speed stays high.
			// bug-b3d49476 (#154): only wipnote's own repo cares about its
			// internal launch-readiness roster — never leak it into an
			// unrelated user project's `wipnote check` output.
			if isWipnoteSelfRepo(projectRoot) {
				defer printContentionGateReminder()
			}

			return printResults(results)
		},
	}

	cmd.Flags().BoolVar(&goOnly, "go-only", false, "Run Go quality gates only")
	cmd.Flags().BoolVar(&pythonOnly, "python-only", false, "Run Python quality gates only")
	cmd.Flags().BoolVar(&skipTests, "skip-tests", false, "Skip test execution (run lint/build only)")
	cmd.Flags().BoolVar(&gateOnly, "gate", false, "Run the full project quality gate and write a session-local gate record")
	cmd.Flags().StringVar(&gateWorkItem, "work-item", "", "Work item ID to attribute this gate run to (overrides session-resolved active work item)")
	cmd.Flags().StringVar(&gateResearchWaiver, "research-waiver", "", "waive the research-first gate for the work item; records the rationale on the artifact")

	cmd.AddCommand(checkOrphansCmd())
	cmd.AddCommand(checkIncompleteCmd())
	cmd.AddCommand(checkCrossProjectCmd())
	cmd.AddCommand(checkHostPathsCmd())
	cmd.AddCommand(checkDupsCmd())
	cmd.AddCommand(checkAcceptedAdvisoryCmd())
	return cmd
}

// resolveProjectRoot finds the project root from the .wipnote directory.
func resolveProjectRoot() (string, error) {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		// Fall back to CWD if not in an wipnote project.
		cwd, cwdErr := os.Getwd()
		if cwdErr != nil {
			return "", fmt.Errorf("get working directory: %w", cwdErr)
		}
		return cwd, nil
	}
	return filepath.Dir(wipnoteDir), nil
}

// resolveCodeRoot is the source repo of the project: the dir a launcher runs
// its harness in and git questions about the project's code are put to. It
// equals resolveProjectRoot except under an external store.
func resolveCodeRoot() (string, error) {
	root, err := resolveProjectRoot()
	if err != nil {
		return "", err
	}
	return paths.CodeRoot(root), nil
}

func hasGoProject(root string) bool {
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
		return true
	}
	_, err := os.Stat(filepath.Join(root, "packages", "go", "go.mod"))
	return err == nil
}

func hasNodeProject(root string) bool {
	_, err := os.Stat(filepath.Join(root, "package.json"))
	return err == nil
}

func hasPythonProject(root string) bool {
	_, err := os.Stat(filepath.Join(root, "src", "python"))
	return err == nil
}

// runGate executes a command, capturing its combined output, and returns a
// gateResult. Like runGateCommand it runs in an exec-capable temp dir
// (bug-58205bf3) and in its own process group with a context watchdog
// (bug-c3c9278a) so an interrupt kills the whole subtree instead of orphaning
// the `go test`/`go build` child.
func runGate(ctx context.Context, name, dir string, args ...string) gateResult {
	env, _, _ := gate.GateExecEnv(dir)
	output, err := gate.RunManagedGate(ctx, name, dir, env, os.Stdout, os.Stderr, args...)
	if err != nil && gate.IsLikelyNoexecFailure(output) {
		fmt.Fprintf(os.Stderr, "\nhint: this looks like a noexec temp-dir failure. Retry with an exec-capable temp dir:\n  %s\n", gate.GateTmpRemediation(dir))
	}
	return gateResult{name: name, passed: err == nil, err: err}
}

func plainGateStop(ctx context.Context, results []gateResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if n := len(results); n > 0 && errors.Is(results[n-1].err, gate.ErrCheckLock) {
		return results[n-1].err
	}
	return nil
}

func runPlainGates(ctx context.Context, dir string, commands []gate.Command) []gateResult {
	var results []gateResult
	for _, command := range commands {
		if plainGateStop(ctx, results) != nil {
			break
		}
		results = append(results, runGate(ctx, command.Name, dir, command.Args...))
	}
	return results
}

func runGoGates(ctx context.Context, root string, skipTests bool) []gateResult {
	commands := []gate.Command{
		{Name: "go build", Args: []string{"go", "build", "-buildvcs=false", "./..."}},
		{Name: "go vet", Args: []string{"go", "vet", "./..."}},
	}
	if !skipTests {
		commands = append(commands, gate.Command{Name: "go test", Args: []string{"go", "test", "-buildvcs=false", "-short", gate.GoTestTimeoutArg, "./..."}})
	}
	return runPlainGates(ctx, filepath.Join(root, "packages", "go"), commands)
}

func runPythonGates(ctx context.Context, root string, skipTests bool) []gateResult {
	commands := []gate.Command{
		{Name: "ruff check", Args: []string{"uv", "run", "ruff", "check", "--fix"}},
		{Name: "ruff format", Args: []string{"uv", "run", "ruff", "format"}},
		{Name: "mypy", Args: []string{"uv", "run", "mypy", "src/"}},
	}
	if !skipTests {
		commands = append(commands, gate.Command{Name: "pytest", Args: []string{"uv", "run", "pytest"}})
	}
	return runPlainGates(ctx, root, commands)
}

// printContentionGateReminder prints the slice-10 launch readiness
// reminder after every `wipnote check` run. The contention stress
// fixture is too heavy to run by default (~90 seconds for 3 passes) so
// we surface it as a soft notice rather than wiring it into the gate
// table. The full release flow (./scripts/deploy-all.sh) is expected to
// invoke the stress test explicitly before tagging.
func printContentionGateReminder() {
	fmt.Println()
	fmt.Println("Launch readiness (plan-ae0c37b2):")
	fmt.Println("  Run the SQLITE_BUSY contention stress fixture before tagging a release:")
	fmt.Println("    go test -run TestSQLiteContentionStress -count=3 ./cmd/wipnote/")
	fmt.Println("  Pass criterion: zero first-party SQLITE_BUSY across 3 consecutive runs.")
}

// printResults displays a summary table and returns an error if any gate failed.
func printResults(results []gateResult) error {
	fmt.Println()
	fmt.Println("Quality Gate Results")
	fmt.Println("--------------------")

	allPassed := true
	for _, r := range results {
		status := "\033[32mPASS\033[0m"
		if !r.passed {
			status = "\033[31mFAIL\033[0m"
			allPassed = false
		}
		fmt.Printf("  [%s]  %s\n", status, r.name)
	}

	fmt.Println()
	if allPassed {
		fmt.Println("\033[32mAll quality gates passed.\033[0m")
		return nil
	}
	fmt.Println("\033[31mOne or more quality gates failed.\033[0m")
	return fmt.Errorf("quality gates failed — see details above\nRun individual checks with 'wipnote check --go-only' to isolate failures.")
}
