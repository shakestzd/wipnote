// Package main is the entry point for the wipnote CLI.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/cmd/wipnote/launchtui"
	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/provenance"
	"github.com/shakestzd/wipnote/core/worktree"
	cliinternal "github.com/shakestzd/wipnote/internal/cli"
	"github.com/shakestzd/wipnote/internal/registry"
	versionpkg "github.com/shakestzd/wipnote/internal/version"
	"github.com/spf13/cobra"

	// Side-effect import: registers the otel-backed core/eventsink factory so
	// lifecycle hooks emit telemetry without importing otel directly (feat-f87e93a6).
	_ "github.com/shakestzd/wipnote/observe/otel/eventsink"
	// Side-effect import: registers the otel/pluginbuild-backed lifecycle hook
	// implementations (retention, materialize, port-drift) so core hooks invoke
	// them without importing otel/pluginbuild directly (feat-331927fb).
	_ "github.com/shakestzd/wipnote/observe/register"
)

// selfHealGitdirIfStale runs a best-effort repair on the current directory's
// linked-worktree gitdir pointer. Git worktrees created on one host (macOS
// /Users/<user>/…) and reopened on another (Linux Codespace /workspaces/…)
// leave stale absolute paths that break every subsequent git command. If
// WIPNOTE_PROJECT_DIR points at the main repo, we can rewrite the .git
// pointer in place so the user doesn't hit cryptic "not a git repository"
// errors before wipnote even starts.
func selfHealGitdirIfStale() {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	mainRoot := os.Getenv("WIPNOTE_PROJECT_DIR")
	if mainRoot == "" {
		return // no reliable anchor; skip silently
	}
	// The worktree's git metadata is in the source repo. An external store's
	// shadow root is a valid repo too, and repairing against it would rewrite
	// the pointer to somewhere the worktree never was.
	mainRoot = paths.CodeRoot(mainRoot)
	if cwd == mainRoot {
		return // not a linked worktree
	}
	if repaired, err := worktree.RepairGitdirIfStale(cwd, mainRoot); err == nil && repaired {
		fmt.Fprintf(os.Stderr, "wipnote: repaired stale worktree gitdir at %s\n", filepath.Join(cwd, ".git"))
	}
}

// version is set at build time via ldflags.
var version = "dev"

// projectDirFlag holds the value of the --project-dir persistent flag.
var projectDirFlag string

// getGitRemoteURLFn is a package-level indirection for paths.GetGitRemoteURL
// so tests can stub it and count invocations. Production code calls the real
// implementation.
var getGitRemoteURLFn = paths.GetGitRemoteURL

func main() {
	// Propagate the compiled CLI version into the provenance package so every
	// session/work item written from this process records the binary identity.
	// (Set early so any code path — including direct subcommand handlers that
	// bypass persistentPreRunE — sees the right version.)
	provenance.SetCLIVersion(version)

	root := startRoot(os.Args[1:])
	if err := root.Execute(); err != nil {
		msg := err.Error()
		// Cobra's "unknown command" error doesn't tell the agent what to do
		// next when no close-match suggestion exists. Append a recovery hint.
		if strings.HasPrefix(msg, "unknown command") && !strings.Contains(msg, "Did you mean") {
			msg += "\nRun 'wipnote help --compact' to see all commands."
		}
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(1)
	}
}

// buildRootFor is buildRoot with argv set as the command line, after the
// launcher rewrite that forwards harness flags (forwardHarnessFlags).
// startRoot is the command tree for argv, after the repair of a moved worktree.
// A command that promises to change nothing gets no repair.
func startRoot(argv []string) *cobra.Command {
	root := buildRootFor(argv)
	if cmd, rest, err := root.Find(argv); err != nil || !readOnlyStartup(cmd, rest) {
		selfHealGitdirIfStale()
	}
	return root
}

// Find leaves flags unparsed before worktree repair. By pre-run Cobra has
// parsed them, so both stages can consult the same flag.
func readOnlyStartup(cmd *cobra.Command, rest []string) bool {
	// Task commands must never promote .active-session into a caller identity.
	if parent := cmd.Parent(); parent != nil && parent.Name() == "task" && parent.Parent() == cmd.Root() {
		return true
	}
	if cmd.Name() != "doctor" || cmd.Parent() != cmd.Root() {
		return readsConfig(cmd) || isUsageRecord(cmd)
	}
	if !cmd.Flags().Parsed() {
		cmd.InitDefaultHelpFlag() // Cobra adds it later, and an unknown flag ends the parse.
		if cmd.ParseFlags(rest) != nil {
			return false
		}
	}
	thread, err := cmd.Flags().GetBool("project-thread")
	return err == nil && thread
}

func buildRootFor(argv []string) *cobra.Command {
	root := buildRoot()
	root.SetArgs(forwardHarnessFlags(root, argv))
	return root
}

// buildRoot constructs and returns a fully-registered root cobra command,
// but does NOT call Execute(). It is the single source of truth for all
// command registration — both main() and tests use this function so the
// command tree cannot drift. The command lists live in root_commands.go.
func buildRoot() *cobra.Command {
	initLedgerCommitSeams()
	spike := researchItemCmd("spike", "spikes", spikeResetCmd())
	bug := researchItemCmd("bug", "bugs", bugResetCmd())
	return cliinternal.BuildRoot(cliinternal.RootOptions{
		ProjectDirFlag:    &projectDirFlag,
		PersistentPreRunE: persistentPreRunE,
		WorkItems:         workItemCommands(spike, bug),
		Query:             queryCommands(),
		Quality:           qualityCommands(),
		Data:              dataCommands(),
		Dev:               devCommands(),
		Ungrouped:         ungroupedCommands(),
	})
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Long: "Print version information.\n\n" +
			"To report a wipnote bug, file it with 'gh issue create --repo shakestzd/wipnote'.\n" +
			"Include this version, the OS (uname -s -r), the harness version, and the repro,\n" +
			"expected and actual behavior with error text. Scan the draft for keys, tokens,\n" +
			"passwords and home paths before you submit, and show the user the final draft.",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Printf("wipnote %s (go)\n", version)
			if latest, newer, _ := versionpkg.CheckForUpdate(version); newer {
				fmt.Printf("Update available: v%s → run `wipnote build` or check https://github.com/shakestzd/wipnote/releases\n", latest)
			}
		},
	}
}

// ensureSessionPreRunTimeout bounds the best-effort session-row write done in
// persistentPreRunE. It must be short enough that a contended SQLite write lock
// (held by serve / a per-session otel collector / a concurrent session) cannot
// stall an interactive command — notably the `wipnote claude` launch chooser —
// for the full 5s busy_timeout. The write is idempotent and self-healing, so a
// fast skip on contention is safe. See bug-504095f2.
const ensureSessionPreRunTimeout = 500 * time.Millisecond

// persistentPreRunE is attached to rootCmd and runs before every command. It
// performs two side-effects: (1) ensures a session row exists for the current
// agent attribution chain, and (2) upserts the current project into the
// cross-project registry at ~/.local/share/wipnote/projects.json. Both
// operations degrade gracefully — registration failures never block a CLI
// command from running.
func persistentPreRunE(cmd *cobra.Command, args []string) error {
	// Skip commands that must work without .wipnote/.
	switch cmd.Name() {
	case "version", "help", "init", "build", "install-hooks", "setup", "setup-cli", "projects", "upgrade", "update":
		return nil
	// `wipnote mcp` is a strictly read-only stdio server: it must not register
	// a session, upsert the project registry, or print anything to stdout
	// (stdout is the JSON-RPC channel).
	case "mcp":
		return nil
	// `wipnote clip` wraps the agent's Bash commands: it must add no startup
	// cost and no output of its own. `wipnote usage` only reads.
	case "clip", "usage":
		return nil
	// `wipnote report <tool>` (overview|sessions|session_trace|work_items|cost)
	// is the read-only MCP tool snapshot: same rules as `mcp`, stdout must stay
	// clean JSON. `report [session-id]` keeps its original behaviour.
	case "report":
		if len(args) > 0 && (isMCPToolName(args[0]) || args[0] == reportSnapshotArg) {
			return nil
		}
	// Internal process commands: otel-collect and _serve-child are spawned as
	// detached child processes (by the launchers and core/daemon). They must not open the SQLite DB
	// in persistentPreRunE because:
	//   1. otel-collect must print its handshake line within 3s of being spawned.
	//      Opening the DB (and applying pragmas) can block for up to busy_timeout
	//      (5s) when stale wipnote processes hold the write lock, causing all
	//      3 spawn retries to time out and the launcher to exit FATAL.
	//   2. _serve-child (the writer daemon) builds its own projection in runWriterOnly.
	// Neither command participates in agent session tracking or the project registry.
	case "otel-collect", "_serve-child":
		return nil
	// `wipnote delegate run-pane` is the pane worker a delegate run types
	// into its herdr pane; the caller's run already did the session work.
	case "run-pane":
		return nil
	// `wipnote store trust` edits Claude Code's config only. Its dry run promises to
	// change nothing, so it writes no session row and no registry entry.
	case "trust":
		if p := cmd.Parent(); p != nil && p.Name() == "store" {
			return nil
		}
	}
	if readOnlyStartup(cmd, nil) {
		return nil
	}
	// `wipnote status --all` reads every registered project and must write
	// nothing: no session row, no registry upsert (feat-715f1d4f).
	if isStatusAll(cmd) {
		return nil
	}
	// Skip hook subtree — hooks manage their own session lifecycle.
	for p := cmd; p != nil; p = p.Parent() {
		if p.Name() == "hook" {
			return nil
		}
	}
	// Skip the `launcher` diagnostic subtree (e.g. `wipnote launcher doctor`).
	// These commands are advertised as non-destructive: they must NOT trigger
	// the legacy-DB clean, opportunistic cache prune, session-row write, or
	// registry upsert that persistentPreRunE performs for normal commands.
	if isLauncherDiagnosticSubtree(cmd) {
		return nil
	}
	if launcherMayCreateStore(cmd) {
		if err := ensureLauncherStore(); err != nil {
			return err
		}
	}
	paths.CleanupGlobalHint() // Remove stale global hint from older versions
	// Degrade gracefully: commands must not fail because session
	// registration is unavailable.
	hgDir, err := findExistingWipnoteDir()
	if err != nil {
		return nil
	}
	projectDir := filepath.Dir(hgDir)
	launchTiming("persistentPreRunE: before openDB+EnsureSession")

	// For harness launcher commands, wrap the session init in a styled spinner step
	// instead of plain stderr output (feat-caa02f9a Fix 4a). RunWithSpinner handles
	// TTY detection internally: on TTY it animates and resolves to a checkmark; off TTY
	// it degrades gracefully with no animation (passes through to fn).
	if isHarnessLauncherCmd(cmd) {
		_ = launchtui.RunWithSpinner(os.Stderr, "Initializing", func(_ io.Writer) error {
			return initSessionWithDB(hgDir, projectDir, cmd)
		})
	} else {
		// Non-launcher commands run session init without spinner.
		_ = initSessionWithDB(hgDir, projectDir, cmd)
	}

	launchTiming("persistentPreRunE: after openDB+EnsureSession")
	// Registry upsert — silent, cached git remote lookup.
	if reg, regErr := registry.Load(defaultRegistryPath()); regErr == nil {
		var cachedRemote string
		for _, e := range reg.List() {
			if filepath.Clean(e.ProjectDir) == filepath.Clean(projectDir) {
				cachedRemote = e.GitRemoteURL
				break
			}
		}
		// The entry keys on the store owner; its name and remote are the source
		// repo's, which is what they mean under an external store too.
		codeRoot := paths.CodeRoot(projectDir)
		remoteURL := cachedRemote
		if remoteURL == "" {
			remoteURL = getGitRemoteURLFn(codeRoot)
		}
		reg.Upsert(projectDir, filepath.Base(codeRoot), remoteURL)
		// Opportunistic worktree cleanup: registry entries created by
		// older binaries (before findWipnoteDir started resolving
		// linked worktrees to their main repo) persist as duplicate
		// project cards in the doorway. Drop any entry whose path is
		// inside a linked worktree of a registered main repo.
		reg.DropLinkedWorktrees(paths.ResolveViaGitCommonDir)
		_ = reg.Save()
	}
	return nil
}

// An adopted session can own a CLI claim, but cannot authorize task transfers.
var adoptedSessionID string

// initSessionWithDB records the current session before nearly every command. It
// is factored out of persistentPreRunE so it can be wrapped in a spinner for
// harness launcher commands (bug-b48c354f).
//
// It opens NO database, despite the name. agent.EnsureSessionWithTimeout writes
// the canonical sessions ledger and .active-session; its first parameter is
// declared `_ any` and is never read (core/agent/ensure.go:32). Passing a
// hydrated projection meant paying a full non-incremental project parse — every
// work-item HTML, every ledger, every plan and gate record, plus the whole edge
// rebuild — on the pre-run path of nearly every command, and then discarding
// the result. That is the same full-reindex-on-the-hot-path cost class as
// bug-1f338b5b and bug-4e5816f4, so no projection is built here.
//
// The two leading parameters are retained for the persistentPreRunE call sites;
// neither is needed now that no handle is opened.
func initSessionWithDB(_, projectDir string, _ *cobra.Command) error {
	caller, _ := agent.CallerSessionID("")
	session, _ := agent.EnsureSessionWithTimeout(nil, projectDir, ensureSessionPreRunTimeout)
	adoptedSessionID = ""
	if caller == "" {
		adoptedSessionID = session
	}
	return nil
}

// isLauncherDiagnosticSubtree reports whether cmd or any ancestor is the
// `launcher` command. The launcher subtree (currently `launcher doctor`) is a
// read-only diagnostic surface; persistentPreRunE skips its destructive
// side-effects so `wipnote launcher doctor` never mutates the DB, cache, or
// project registry while it is merely reporting health.
func isLauncherDiagnosticSubtree(cmd *cobra.Command) bool {
	for p := cmd; p != nil; p = p.Parent() {
		if p.Name() == "launcher" {
			return true
		}
	}
	return false
}

// isHarnessLauncherCmd reports whether cmd is one of the interactive harness
// launcher commands (yolo, claude, codex, antigravity). These commands
// run the prerun session-route and registry-upsert (they benefit from session
// tracking), but skip the heavyweight OpportunisticPrune and use a short DB
// open timeout so WAL contention from the serve daemon never stalls launch
// (feat-caa02f9a Fix 1 + Fix 2).
func isHarnessLauncherCmd(cmd *cobra.Command) bool {
	switch cmd.Name() {
	case "yolo", "claude", "codex", "antigravity":
		return true
	}
	return false
}

// findWipnoteDir locates the .wipnote directory by delegating to the
// shared paths.ResolveProjectDir resolver (--project-dir flag → CLAUDE_PROJECT_DIR
// env → git worktree detection → CWD walk-up) and appending ".wipnote". When
// no store serves the project it makes and uses the project's app-owned store;
// see autoStore.
func findWipnoteDir() (string, error) { return locateWipnoteDir(true) }

// findExistingWipnoteDir is findWipnoteDir without making a store. It is for
// code that runs in whatever folder a harness or shell is in (the session
// pre-run, the status line, the MCP server, diagnostics), which must not leave a
// store behind in every folder it touches.
func findExistingWipnoteDir() (string, error) { return locateWipnoteDir(false) }

func locateWipnoteDir(create bool) (string, error) {
	root, err := paths.ResolveProjectDir(paths.ProjectDirOptions{
		ExplicitDir: projectDirFlag,
	})
	if err != nil && !(create && missingStoreIsHere(root, err)) {
		return "", err
	}
	// Never hand back a path without a store: it would make .wipnote/ appear in
	// the folder on first write, and in $HOME it would be the app's own home.
	if paths.IsStoreOwner(root) {
		return filepath.Join(root, ".wipnote"), nil
	}
	if create && projectDirFlag == "" {
		if owner := autoStore(); owner != "" {
			return filepath.Join(owner, ".wipnote"), nil
		}
	}
	return "", paths.ErrNoStore
}

// printProjectHeaderIfDifferent prints a one-line "Project: <path>" header
// to stdout when the resolved project root differs from the current working
// directory. Project-level mutation commands (migrate, sweep, ingest) call
// this before touching data so the user can tell at a glance when env-var
// resolution (WIPNOTE_PROJECT_DIR / CLAUDE_PROJECT_DIR) or worktree
// detection is pointing them at a different project than the one they're
// sitting in. No-op when the user is already in the resolved project —
// keeps normal usage silent.
func printProjectHeaderIfDifferent(wipnoteDir string) {
	projectRoot := paths.CodeRoot(filepath.Dir(wipnoteDir))
	wd, err := os.Getwd()
	if err != nil {
		return
	}
	// Resolve symlinks on both sides so /var/... and /private/var/... compare
	// equal on macOS and worktrees that traverse symlinked paths don't
	// trigger a false-positive "outside project" header.
	resolvedProject := resolveForCompare(projectRoot)
	resolvedWD := resolveForCompare(wd)
	if resolvedWD == resolvedProject {
		return
	}
	// Silent when CWD is inside the project (worktrees, subdirs).
	if rel, relErr := filepath.Rel(resolvedProject, resolvedWD); relErr == nil &&
		!strings.HasPrefix(rel, "..") && rel != "." {
		return
	}
	fmt.Fprintf(os.Stderr, "Project: %s  (CWD: %s — use --project-dir to override)\n",
		projectRoot, wd)
}

// resolveForCompare returns the absolute, symlink-resolved, cleaned path for
// directory comparison. Falls back to the absolute path when symlink
// resolution fails (e.g. the path does not exist).
func resolveForCompare(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}
