package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/oneshot"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// queuePauseNote is the one sentence that says when a waiting start runs.
const queuePauseNote = "A waiting start pauses while no wipnote process runs. In a herdr pane or hc terminal of this project, delegate wait and delegate watch retry it about every 20 seconds while they run, and spawn, run, send, stop, list, tree, result, questions and answer retry it once when they end."

// delegateQueueCmd is `wipnote delegate queue`: the worker starts that wait
// for room, and cancel for one of them.
func delegateQueueCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "queue [--json]",
		Short: "List the worker starts that wait for room, or cancel one",
		Long: `Lists the starts that delegate spawn --queue saved because the load guard or
the worker limit refused them: id, worker, state, failed starts and reason.
waiting has no worker yet. started has its start line typed and waits for the
worker's boot. stopped is never started again and stays listed with its reason
until you cancel it.

` + queuePauseNote + `
Nothing runs in the background. This command only reads; it starts nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			q, _, err := projectSpawnQueue()
			if err != nil {
				return err
			}
			entries, err := q.List()
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), queuedStarts(entries))
			}
			for _, line := range queueLines(entries) {
				fmt.Fprintln(cmd.OutOrStdout(), line)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the list as JSON")
	cmd.AddCommand(delegateQueueCancelCmd())
	return cmd
}

func delegateQueueCancelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cancel ID|NAME",
		Short: "Remove a waiting worker start from the queue",
		Long: `Removes the start with that exact queue id; else the waiting start of that
worker name, as delegate queue shows it; else a stopped one. A run of it whose
worker never booted is closed first, so its start line can no longer start a
worker. When the worker already booted, the request is removed and the command
says so: stop that worker with delegate stop.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q, wipnoteDir, err := projectSpawnQueue()
			if err != nil {
				return err
			}
			st, err := newQueueStarter(cmd.ErrOrStderr(), wipnoteDir)
			if err != nil {
				return err
			}
			r, started, err := q.Cancel(cmd.Context(), args[0], st)
			if err != nil {
				return err
			}
			if started {
				fmt.Fprintf(cmd.OutOrStdout(), "%s (%s) already started as run %s; stop it with wipnote delegate stop\n", r.ID, r.Spec.Label(), r.RunID)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "cancelled %s (%s)\n", r.ID, r.Spec.Label())
			return nil
		},
	}
}

// projectSpawnQueue is the spawn queue of the project the command runs in.
func projectSpawnQueue() (*spawnqueue.Queue, string, error) {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return nil, "", err
	}
	q, err := spawnQueueOf(filepath.Dir(wipnoteDir))
	return q, wipnoteDir, err
}

func spawnQueueOf(projectDir string) (*spawnqueue.Queue, error) {
	store, err := runstore.New(projectDir)
	if err != nil {
		return nil, err
	}
	return spawnqueue.New(store.Root()), nil
}

// queuedStart is one queued start as the commands print it.
type queuedStart struct {
	Queue    string `json:"queue"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Run      string `json:"run,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

func queuedStarts(entries []spawnqueue.Entry) []queuedStart {
	out := make([]queuedStart, 0, len(entries))
	for _, e := range entries {
		q := queuedStart{Queue: e.ID, Name: e.Spec.Label(), Status: string(e.State), Run: e.RunID, Attempts: e.Attempts, Reason: e.Reason}
		if e.Unknown {
			q.Status = "unknown"
			q.Reason = fmt.Sprintf("version %d is not read by this wipnote; left as it is", e.Version)
		}
		out = append(out, q)
	}
	return out
}

// queueLines is the list for a person: one line per start, then the note.
func queueLines(entries []spawnqueue.Entry) []string {
	if len(entries) == 0 {
		return []string{"no worker starts wait"}
	}
	var lines []string
	for _, s := range queuedStarts(entries) {
		line := fmt.Sprintf("%s  %s  %s", s.Queue, s.Name, s.Status)
		if s.Attempts > 0 {
			line += fmt.Sprintf("  failed starts: %d", s.Attempts)
		}
		if s.Reason != "" {
			line += "  " + s.Reason
		}
		lines = append(lines, line)
	}
	return append(lines, queuePauseNote, "Cancel one with: wipnote delegate queue cancel ID")
}

// spawnQueueLines is what wipnote status prints: nothing with an empty queue.
func spawnQueueLines(projectDir string) []string {
	q, err := spawnQueueOf(projectDir)
	if err != nil || !q.Pending() {
		return nil
	}
	entries, err := q.List()
	if err != nil || len(entries) == 0 {
		return nil
	}
	return append([]string{fmt.Sprintf("Queued worker starts (%d):", len(entries))}, queueLines(entries)...)
}

// newQueueStarter builds the queue's starter; tests replace it.
var newQueueStarter = func(errOut io.Writer, wipnoteDir string) (spawnqueue.Starter, error) {
	return queueStarter(errOut, wipnoteDir)
}

// queueStarter starts queued workers as delegate spawn does: the same
// routing, the same options and the same load guard, with the saved caller.
func queueStarter(errOut io.Writer, wipnoteDir string) (session.QueueStarter, error) {
	d, _, err := delegateSessionDeps(wipnoteDir)
	if err != nil {
		return session.QueueStarter{}, err
	}
	d.PreseedTrust = oneshot.PreseedTrust
	d.PreseedAgyTrust = oneshot.PreseedAntigravityTrust
	return session.QueueStarter{D: d,
		Options: func(r spawnqueue.Request) (session.SpawnOptions, error) {
			return queuedSpawnOptions(wipnoteDir, r.Spec)
		},
		Load: func() string {
			return delegateLoadRefusal(errOut, oneshot.LoadSettings(filepath.Dir(wipnoteDir), errOut))
		},
	}, nil
}

// drainQueue is spawn --queue's own drain. It waits for the queue lock.
func drainQueue(cmd *cobra.Command, q *spawnqueue.Queue, wipnoteDir string) ([]spawnqueue.Event, error) {
	st, err := newQueueStarter(cmd.ErrOrStderr(), wipnoteDir)
	if err != nil {
		return nil, err
	}
	return q.Drain(cmd.Context(), st)
}

// queueDelegateSpawn is delegate spawn --queue: it saves the start, then
// drains the queue, so the worker starts now when there is room and the
// queue's order holds.
func queueDelegateSpawn(cmd *cobra.Command, a spawnArgs) error {
	spec, wipnoteDir, err := queuedSpec(cmd, a)
	if err != nil {
		return err
	}
	q, err := spawnQueueOf(filepath.Dir(wipnoteDir))
	if err != nil {
		return err
	}
	req, err := q.Add(spec)
	if err != nil {
		return err
	}
	// It waits for the lock: the start it saved is tried before it answers.
	events, err := drainQueue(cmd, q, wipnoteDir)
	result := queuedStart{Queue: req.ID, Name: spec.Label(), Status: string(spawnqueue.StateWaiting)}
	var others []spawnqueue.Event
	for _, e := range events {
		if e.ID != req.ID {
			others = append(others, e)
			continue
		}
		result.Status, result.Run, result.Reason, result.Attempts = e.Outcome, e.Run, e.Reason, e.Attempts
		if e.Outcome == spawnqueue.OutcomeFailed {
			result.Status = string(spawnqueue.StateWaiting) // it is tried again
		}
	}
	reportDrain(cmd.ErrOrStderr(), others)
	warnDrain(cmd.ErrOrStderr(), err)
	if result.Status == spawnqueue.OutcomeStarted {
		// An unnamed worker got its name from the work item's title.
		if row, ok, _ := delegationledger.NewStore(wipnoteDir).Get(result.Run); ok {
			result.Name = row.Name
		}
		fmt.Fprintln(cmd.ErrOrStderr(), spawnNextHint(result.Name))
		fmt.Fprintln(cmd.ErrOrStderr(), spawnWatchHint)
	} else {
		fmt.Fprintln(cmd.ErrOrStderr(), "wipnote: "+queuePauseNote+" List with wipnote delegate queue.")
	}
	return writeJSON(cmd.OutOrStdout(), result)
}

// queuedSpec checks a spawn --queue before anything is saved and returns
// what to save. The checks are the ones that need no worker: the flags, a
// terminal to start in, a work item, a name, and no secret in the saved text.
func queuedSpec(cmd *cobra.Command, a spawnArgs) (spawnqueue.Spec, string, error) {
	none := spawnqueue.Spec{}
	if force, _ := cmd.Flags().GetBool("force-load"); force {
		return none, "", errors.New("delegate spawn: --queue never passes the load guard; leave out --force-load")
	}
	if a.resume != "" {
		return none, "", errors.New("delegate spawn: --queue does not take --resume")
	}
	if a.name != "" && !session.ValidName(a.name) {
		return none, "", fmt.Errorf("%w %q: use [a-z0-9-], 1 to 32 characters, starting with a letter", session.ErrBadName, a.name)
	}
	if err := checkQueuedText(a); err != nil {
		return none, "", err
	}
	if err := checkQueuedRoute(a); err != nil {
		return none, "", err
	}
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return none, "", err
	}
	if _, env, err := delegateSessionDeps(wipnoteDir); err != nil {
		return none, "", err
	} else if !env.InHerdr {
		return none, "", session.ErrNotInHerdr
	}
	caller := hooks.EnvSessionID("")
	item, err := resolveSpawnWorkItem(wipnoteDir, callerWorkItem(a.workItem, filepath.Dir(wipnoteDir), caller))
	if err != nil {
		return none, "", err
	}
	if item == "" {
		return none, "", fmt.Errorf("%w: pass --work-item or claim one first", session.ErrNoWorkItem)
	}
	cwd, _ := os.Getwd()
	spec := specOf(a, item, cwd, caller)
	spec.Branch = gitBranchIn(cwd)
	if a.worktree {
		// The worker's checkout is cut from what the base names now, not from
		// where that name points when there is room.
		if spec.Base, err = baseCommit(paths.CodeRoot(filepath.Dir(wipnoteDir)), a.base); err != nil {
			return none, "", err
		}
	}
	return spec, wipnoteDir, nil
}

// checkQueuedRoute refuses a start that no harness can take, or whose tool would
// work in a cloud.
func checkQueuedRoute(a spawnArgs) error {
	cfg := session.LoadDelegateConfig(paths.UserConfigPath())
	o := spawnOptionsOf(a, cfg)
	if _, err := routeSpawn(&o, "", cfg.HarnessOrder, a.profileGiven); err != nil {
		return err
	}
	return o.CheckLocal()
}

// checkQueuedText refuses a start whose saved text looks like a secret. The
// message names where it is and never the value.
func checkQueuedText(a spawnArgs) error {
	if secretscan.Match([]byte(a.brief)) {
		return errors.New("delegate spawn: the brief looks like it holds a secret, and --queue saves the brief until the worker starts; remove it or start without --queue")
	}
	if secretscan.Match([]byte(strings.Join(a.extra, "\n"))) {
		return errors.New("delegate spawn: a flag after -- looks like it holds a secret, and --queue saves the flags until the worker starts; remove it or start without --queue")
	}
	return nil
}

// specOf is the saved form of a spawn's flags, and argsOf its inverse.
func specOf(a spawnArgs, item, cwd, caller string) spawnqueue.Spec {
	return spawnqueue.Spec{Name: a.name, Harness: a.harness, WorkItem: item, Brief: a.brief, Model: a.model, Effort: a.effort,
		Profile: a.profile, ProfileGiven: a.profileGiven, Tools: a.tools, MCP: a.mcp, Plugins: a.plugins, Extra: a.extra,
		UserRules: a.userRules, ProjectRules: a.projectRules, CacheTTL: a.cacheTTL, Container: a.container,
		Worktree: a.worktree, Base: a.base, Cwd: cwd, CallerSession: caller, CallerLabel: callerLabel(caller)}
}

func argsOf(s spawnqueue.Spec) spawnArgs {
	return spawnArgs{name: s.Name, harness: s.Harness, workItem: s.WorkItem, brief: s.Brief, model: s.Model, effort: s.Effort,
		profile: s.Profile, profileGiven: s.ProfileGiven, tools: s.Tools, mcp: s.MCP, plugins: s.Plugins, extra: s.Extra,
		userRules: s.UserRules, projectRules: s.ProjectRules, cacheTTL: s.CacheTTL, container: s.Container,
		worktree: s.Worktree, base: s.Base}
}

// queuedSpawnOptions rebuilds the spawn of a saved start: the options and the
// routing of delegate spawn, with the saved caller and folder. The start has
// no caller pane, because the pane that asked may be gone or hold another
// terminal by now: the worker goes to the project's workers tab.
func queuedSpawnOptions(wipnoteDir string, spec spawnqueue.Spec) (session.SpawnOptions, error) {
	if err := queuedStillFits(wipnoteDir, spec); err != nil {
		return session.SpawnOptions{}, err
	}
	a := argsOf(spec)
	cfg := session.LoadDelegateConfig(paths.UserConfigPath())
	o := spawnOptionsOf(a, cfg)
	if _, err := routeSpawn(&o, "", cfg.HarnessOrder, a.profileGiven); err != nil {
		return session.SpawnOptions{}, err
	}
	err := fillSpawnOptions(&o, wipnoteDir, spawnCaller{session: spec.CallerSession, label: spec.CallerLabel, cwd: spec.Cwd})
	return o, err
}

// queuedStillFits refuses a queued start whose work changed while it waited:
// the item is done or gone, or the saved folder is on another branch than
// when the start was queued. The request then stops with this reason.
func queuedStillFits(wipnoteDir string, spec spawnqueue.Spec) error {
	path := workitem.NodePath(wipnoteDir, spec.WorkItem)
	if path == "" {
		return fmt.Errorf("%w: work item %s is no longer open (archived or removed)", session.ErrQueuedChanged, spec.WorkItem)
	}
	if n, err := htmlparse.ParseFile(path); err == nil && n != nil && n.Status == models.StatusDone {
		return fmt.Errorf("%w: work item %s is done", session.ErrQueuedChanged, spec.WorkItem)
	}
	if now := gitBranchIn(spec.Cwd); now != spec.Branch {
		return fmt.Errorf("%w: %s was on branch %q when the start was queued and is on %q now", session.ErrQueuedChanged, spec.Cwd, spec.Branch, now)
	}
	return nil
}

// gitBranchIn is the branch dir is on: "" outside a repository, HEAD when
// detached.
func gitBranchIn(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// baseCommit is the commit that base (HEAD when empty) names in repo now.
func baseCommit(repo, base string) (string, error) {
	if base == "" {
		base = "HEAD"
	}
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", base+"^{commit}").Output()
	if err != nil {
		return "", fmt.Errorf("delegate spawn: --worktree base %s names no commit in %s", base, repo)
	}
	return strings.TrimSpace(string(out)), nil
}
