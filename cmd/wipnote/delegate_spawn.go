package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/shakestzd/wipnote/internal/delegate/codex"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/oneshot"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/gate"
)

// delegateSpawnCmd is `wipnote delegate spawn NAME [--harness claude|codex|antigravity]`
// (plan-28b4a7f6 slice 10): an interactive worker in the caller's workers
// tab. It returns within seconds with status starting.
func delegateSpawnCmd() *cobra.Command {
	var harness, workItem, brief, briefFile, resumeFrom, model, effort string
	var remote bool
	var inContainer, userRules, projectRules, inWorktree, queue bool
	var base string
	var profile, cacheTTL string
	var tools, mcp, plugins []string
	cmd := &cobra.Command{
		Use:   "spawn [NAME] [--harness claude|codex|antigravity] [--resume OLD] [--work-item ID] [--brief TEXT | --brief-file PATH] [--model M] [--effort E] [--profile P] [--tool T] [--mcp S] [--plugin P] [--user-rules] [--cache-ttl 5m|1h] [--container | --worktree [--base REF]] [--queue] [-- HARNESS_FLAGS]",
		Short: "Start an interactive worker in the caller's herdr workers tab",
		Long:  delegateSpawnLong,
		Args: func(cmd *cobra.Command, args []string) error {
			return cobra.MaximumNArgs(1)(cmd, spawnNameArgs(cmd, args))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, name := range []string{"harness", "resume"} {
				if flag := cmd.Flags().Lookup(name); flag.Changed && flag.Value.String() == "" {
					return fmt.Errorf("delegate spawn: --%s cannot be empty", name)
				}
			}
			text, err := readWorkerBrief(cmd, brief, briefFile, remote)
			if err != nil {
				return err
			}
			name := ""
			names := spawnNameArgs(cmd, args)
			if len(names) == 1 {
				name = names[0]
			}
			if remote {
				if inContainer || inWorktree || queue || resumeFrom != "" || model != "" || effort != "" || cmd.Flags().Changed("profile") || len(args) > len(names) || len(tools)+len(mcp)+len(plugins) > 0 || userRules || projectRules || cmd.Flags().Changed("cache-ttl") {
					return errors.New("--cloud accepts NAME, --base, --work-item, --brief, --brief-file and --harness")
				}
				return startCloud(cmd, cloud.WorkerRequest{Name: name, Harness: harness, WorkItem: workItem, Base: base}, text)
			}
			if cloud.NamesCloud(harness, args[len(names):]) {
				return errors.New("delegate spawn: a flag after -- would send work to the cloud unchecked. Use delegate spawn NAME --cloud")
			}
			return runDelegateSpawn(cmd, spawnArgs{name: name, harness: harness, workItem: workItem, profileGiven: cmd.Flags().Changed("profile"),
				brief: text, container: inContainer, resume: resumeFrom, model: model, effort: effort, profile: profile, tools: tools, mcp: mcp, plugins: plugins, userRules: userRules, projectRules: projectRules, cacheTTL: cacheTTL, extra: args[len(names):], worktree: inWorktree, base: base, queue: queue})
		},
	}
	registerLoadFlag(cmd)
	cmd.Flags().BoolVar(&remote, "cloud", false, "send the brief to Codex Cloud or Claude cloud (Claude needs Herdr)")
	cmd.Flags().BoolVar(&queue, "queue", false, "save the start when there is no room, and start it once there is")
	registerSpawnFlags(cmd, &spawnFlagVars{harness: &harness, workItem: &workItem, brief: &brief, briefFile: &briefFile, inContainer: &inContainer, model: &model, profile: &profile, tools: &tools, mcp: &mcp, plugins: &plugins, userRules: &userRules, projectRules: &projectRules, cacheTTL: &cacheTTL, effort: &effort, resumeFrom: &resumeFrom, inWorktree: &inWorktree, base: &base})
	return cmd
}

// delegateSpawnLong is the long help text of delegate spawn.
var delegateSpawnLong = `Starts an interactive worker under Claude, Codex or Antigravity in a split of
the project's workers tab (one tab per project, at most 6 workers). In the Herdr app
the tab shows in the tab bar and each worker is a child of its caller. The wipnote-main
layout (delegate install-layout) lists a worker once, nested under its caller; Herdr's
own main layout also gives each worker a row of its own. Click the tab, or a worker
(terminal.peek), to see them; hc read works too. spawn types one
short boot line into the new pane and returns {run, name, pane, harness, harness_reason, status}
with status "starting"; the worker's hooks bind its session, and the next
delegate list renames and pins its herdr agent.

Without --harness, spawn tries installed workers in this order: Codex, Antigravity, Claude.
Set delegate.harnessOrder in ~/.wipnote/config.json to move your choices first
(for example, ["claude", "codex"]). Unknown sign-in and quota stay eligible.
Spawn skips known sign-outs and workers ahead of their weekly pace. If all
run ahead, it picks the worker with the most quota left. Spawn reads stored Claude
weekly limits without refreshing them. Host sign-in and other harness quotas
remain unknown. --profile review prefers a different
harness from the caller and supports Codex and Claude. A resume keeps the original harness.
Claude profiles such as deep, --tool, --user-rules, --project-rules and --cache-ttl select Claude.
Without those choices, specify --harness for flags after -- or an unfamiliar
model. Built-in Claude aliases and claude-* names select Claude with --model.
Automatic container routing allows Claude and, on opted-in hosts, Codex.
Container reviews require Claude because Codex needs full access there.
When only Claude can run, spawn uses the image's Claude installation.
Other automatic choices check the host PATH for installed harnesses.
Spawn warns about unknown names in delegate.harnessOrder and skips them.

The brief goes by file (the run folder's brief.md), never on the typed line, with
a preamble that tells the worker where to write its result. NAME is [a-z0-9-],
1 to 32 characters, starting with a letter, and unique among live workers.
Without NAME the worker is named <item-id>-<slug of its title>, cut to 32. That
name is its address (mailbox and herdr agent). Its Claude session is named for a
person to read: "<parent> › <item title>", then " · NAME" if you gave one. The
work item defaults to the caller's active claim; spawn refuses without one.

--queue saves the start when the load guard or the worker limit refuses it, and
wipnote starts the worker exactly once when there is room, also after your
session ended. Nothing runs in the background, so a waiting start pauses while
no wipnote process runs: in a herdr pane or hc terminal of this project,
delegate wait and delegate watch retry it about every 20 seconds while they
run, and spawn, run, send, stop, list, tree, result, questions and answer retry
it once when they end. One worker starts at a time: the next waits for its
boot. delegate wait NAME and delegate watch NAME follow a queued start into its
worker. A start whose work item closed, or whose folder changed branch, stops
with that reason. It prints
{queue, name, status, run, reason}: status is
started when there was room at once, else waiting. wipnote delegate queue and
wipnote status list the waiting starts, and delegate queue cancel removes one.
A start that fails 3 times stops with its reason and stays listed. A live worker
on the name or the item ends it with that reason. The worker goes to the
project's workers tab, in the workspace of the process that starts it. --queue
refuses --force-load and --resume, a call outside herdr or inside a worker, and a brief or a flag
after -- that looks like a secret, because both are saved until the worker starts.

--worktree gives the worker its own git worktree at
<root>/.claude/worktrees/<name> on a new branch delegate/<name>, cut from --base
(default HEAD), and runs it there; hooks and the ledger stay on the project root.
Because each worker has its own checkout, several workers may share one work item
(without --worktree there is one live worker per item). The cap of 6 still holds.
Use it when workers edit overlapping files; each branch is merged on its own.
A taken name or branch refuses the spawn. It refuses --container and --resume, and a Codex -C or --cd. delegate stop removes the worktree and branch when they
have no changes, no untracked files and no commits; otherwise it keeps them and
reports {worktree, branch, kept}. A resume of a stopped worktree worker runs in its
worktree while that folder still exists. A worker spawned from a linked worktree
runs in that worktree.

A Codex worker in a worktree may also write the project's store and, so it can
commit, git's objects, refs and logs folders and the worktree's own git dir, never
git's config, hooks or info. It can therefore move other local branches. A
read-only sandbox choice grants none of this, and a reftable repository gets no
git folder.

--container starts the worker in the project's own devcontainer: the boot in
the pane runs devcontainer up, then devcontainer exec --workspace-folder <root>
wipnote claude|codex. spawn still returns at once. It refuses without
.devcontainer/devcontainer.json or the devcontainer CLI, and a Codex worker
unless this host is in delegate.codex.dangerFullAccessHosts.

--resume OLD starts NAME on OLD's last harness session (wipnote claude
--resume <id>, wipnote codex --resume <id>) in OLD's recorded folder and place
(host or devcontainer), with the harness and work item of OLD's run unless
given. NAME is required with --resume. The new run's ledger row has
resumed_from set. It refuses while OLD is live, when OLD's run folder was swept,
when no session id was recorded, when another run already continues that
session, and a Codex resume with a brief.

--model picks the worker's model, so small work can go to a cheaper one, and
--effort its reasoning effort. Other harness flags go after --, such as
--mcp-config m.json --strict-mcp-config --allowedTools mcp__x__y. A flag that
ends the interactive session or sets its identity (-p, --resume, --session-id,
--name) is refused. A resume keeps the old run's setup and changes only what you
give: --model on a review worker leaves it read-only. A new access flag after --
replaces the old one, and --profile starts a new setup. The model
is recorded on the run's ledger row.

A Codex worker starts with --approve-for-me and an Antigravity worker with
--mode auto, on a spawn and on a resume, because nobody watches the pane to answer
an approval prompt. An action that still needs a person can still stop it. Your own choice after -- wins (Codex --sandbox, -a or a -c
override; agy --mode, --sandbox or --dangerously-skip-permissions), and so does
one in your Codex or agy settings. A Codex or agy too old for the flag starts
without it. --profile review and a Codex worker in the devcontainer keep their
own sandbox.

` + codexWorkerHelp + `

A Claude worker starts lean, and YOU choose its setup per task:
--profile simple (haiku, low effort: small, well-defined work), standard (sonnet,
medium; the default), deep (opus, high) or full (Claude's own start: your model
and effort, ~/.claude/CLAUDE.md, MCP, skills, orchestrator prompt). Lean drops
~/.claude/CLAUDE.md, MCP servers, auto memory, skills, subagents, Chrome, git
status in the prompt and the orchestrator prompt, and gives only Bash, Read, Edit,
Write, Grep and Glob: about a fifth of the usual first-request prompt. --model and --effort
override the profile. Add only what the task needs: --tool T (WebFetch,
Agent...), --mcp NAME (a local server, a "claude.ai Notion" connector or a
plugin:x:y server; ToolSearch is added), --plugin NAME (Skill is added),
--user-rules (keep ~/.claude/CLAUDE.md; otherwise put the rules in the brief),
--project-rules (keep the project CLAUDE.md and rules, which simple and standard
leave out: the worker is told, and can read them if the task needs them).
The prompt cache lives 5m by default, which suits short workers; use --cache-ttl 1h
for a worker that will sit idle between tasks.
An unknown profile, server or plugin refuses the spawn and lists the valid ones.
Your own profiles go in ~/.wipnote/config.json under delegate.claude.profiles
(model, effort, tools, mcp, plugins, userRules, projectRules, cacheTTL), and delegate.claude.defaultProfile
picks the default. A --tools, --chrome, --settings or --strict-mcp-config after
-- replaces its default (your --settings replaces the whole overlay). The result shows profile,
model, effort, tools, mcp, plugins and cacheTTL. Delegate run is unchanged.

Claim rules. The worker co-claims your work item and you keep your claim: the two
count as one family, so the claim gate refuses neither. There is one live worker
per item, unless each has its own --worktree. Stop the worker (delegate stop)
before you complete the item, because completing it closes every open claim on
it. A stopped worker's claim ends as abandoned, and a lost pane's as expired.

Worker questions. Tell the worker in its brief to raise each question with
delegate reply --ask "Q" --option "A" --option "B" (2 to 4 options) and not to
list questions in its report: questions in report prose are not filed. delegate
result files each --ask question as a question record on the work item.

Outside requests. Put this in every brief: the worker must never put the user's
email address or another personal identifier into a request to an outside
service (web fetch, search, API call, User-Agent). When a source needs one to be
read, the worker reports the source as unreadable instead.`

// spawnFlagVars points at the variables the spawn flags fill.
type spawnFlagVars struct {
	harness, workItem, brief, briefFile, model, profile, cacheTTL, effort, resumeFrom, base *string
	inContainer, userRules, projectRules, inWorktree                                        *bool
	tools, mcp, plugins                                                                     *[]string
}

// registerSpawnFlags registers the delegate spawn flags on cmd.
func registerSpawnFlags(cmd *cobra.Command, v *spawnFlagVars) {
	f := cmd.Flags()
	f.StringVar(v.harness, "harness", "", "claude, codex or antigravity")
	f.StringVar(v.workItem, "work-item", "", "work item id (default: the caller's active claim)")
	f.StringVar(v.brief, "brief", "", "the worker's first task")
	f.StringVar(v.briefFile, "brief-file", "", "read the first task from a file (- for stdin)")
	f.BoolVar(v.inContainer, "container", false, "start the worker in the project's own devcontainer")
	f.StringVar(v.model, "model", "", "the worker's model, such as haiku")
	f.StringVar(v.profile, "profile", "", "worker profile: "+session.CodexProfileNames()+" (standard by default), or for Claude, simple, deep or a custom profile")
	f.StringArrayVar(v.tools, "tool", nil, "add a built-in Claude tool to Bash,Read,Edit,Write,Grep,Glob (repeatable), such as WebFetch")
	f.StringArrayVar(v.mcp, "mcp", nil, "turn on this MCP server (repeatable, Codex standard only), claude.ai connectors and plugin servers by their `claude mcp list` name")
	f.StringArrayVar(v.plugins, "plugin", nil, "turn on this plugin (repeatable, Codex standard only), name or name@marketplace")
	f.BoolVar(v.userRules, "user-rules", false, "keep ~/.claude/CLAUDE.md for the worker")
	f.BoolVar(v.projectRules, "project-rules", false, "keep the project CLAUDE.md and rules (off in simple and standard)")
	f.StringVar(v.cacheTTL, "cache-ttl", "", "prompt cache lifetime, 5m (default) or 1h; 1h for a worker that sits idle between tasks")
	f.StringVar(v.effort, "effort", "", "the worker's reasoning effort, such as low")
	f.BoolVar(v.inWorktree, "worktree", false, "give the worker its own git worktree and branch delegate/NAME, so workers can share a work item")
	f.StringVar(v.base, "base", "", "with --worktree: the ref the branch is cut from (default HEAD)")
	f.StringVar(v.resumeFrom, "resume", "", "continue the stopped worker OLD's last session, in its folder and place")
}

// spawnNameArgs is the positional words before --; those after it are harness
// flags.
func spawnNameArgs(cmd *cobra.Command, args []string) []string {
	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		return args[:dash]
	}
	return args
}

func readBrief(text, file string, stdin io.Reader) (string, error) {
	switch {
	case text != "" && file != "":
		return "", fmt.Errorf("delegate spawn: pass --brief or --brief-file, not both")
	case file == "-":
		data, err := io.ReadAll(stdin)
		return string(data), err
	case file != "":
		data, err := os.ReadFile(file)
		return string(data), err
	}
	return text, nil
}

// spawnArgs is one spawn command's flags.
type spawnArgs struct {
	name, harness, workItem, brief, resume string
	model, effort                          string
	profile                                string
	profileGiven                           bool
	tools, mcp, plugins                    []string
	userRules                              bool
	projectRules                           bool
	cacheTTL                               string
	extra                                  []string
	container                              bool
	worktree                               bool
	base                                   string
	queue                                  bool
}

func runDelegateSpawn(cmd *cobra.Command, a spawnArgs) error {
	if a.queue {
		if inWorker() {
			return errors.New("delegate spawn: --queue is refused inside a worker; queue the start from the session that delegates")
		}
		return queueDelegateSpawn(cmd, a)
	}
	// Resolve ambiguous options before findWipnoteDir can create a store.
	cfg := session.LoadDelegateConfig(paths.UserConfigPath())
	warnHarnessOrder(cmd.ErrOrStderr(), cfg)
	o := spawnOptionsOf(a, cfg)
	reason, err := routeSpawn(&o, a.resume, cfg.HarnessOrder, a.profileGiven)
	if err != nil {
		return err
	}
	return prepareDelegateSpawn(cmd, o, a.resume, reason)
}

// spawnOptionsOf turns a spawn's flags into options, before routing.
func spawnOptionsOf(a spawnArgs, cfg session.DelegateConfig) session.SpawnOptions {
	return session.SpawnOptions{
		Name: a.name, Harness: a.harness, WorkItem: a.workItem, Brief: a.brief, Container: a.container, Model: a.model, Effort: a.effort, Profile: a.profile,
		Tools: a.tools, MCP: a.mcp, Plugins: a.plugins, UserRules: a.userRules, ProjectRules: a.projectRules, CacheTTL: a.cacheTTL,
		Config: cfg.Claude, Extra: a.extra, Worktree: a.worktree, Base: a.base, BriefWait: session.BriefWait,
		CheckCodexPlugin: checkWorkerPlugin, CodexProjectDirs: workerProjectDirs, CodexSystemConfig: codexSystemConfigPath,
		ReadCodexConfig: session.CodexConfigReader(codexConfigPath()),
		CodexOptIn:      (a.container || a.resume != "") && hostOptedIn(),
	}
}

func prepareDelegateSpawn(cmd *cobra.Command, o session.SpawnOptions, resume, reason string) error {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	if err := checkDelegateLoad(cmd, oneshot.LoadSettings(filepath.Dir(wipnoteDir), cmd.ErrOrStderr())); err != nil {
		return fmt.Errorf("%w, or add --queue to start the worker once there is room. Use --cloud to send the brief to the vendor", err)
	}
	d, env, err := delegateSessionDeps(wipnoteDir)
	if err != nil {
		return err
	}
	d.PreseedTrust = oneshot.PreseedTrust
	d.PreseedAgyTrust = oneshot.PreseedAntigravityTrust
	caller := hooks.EnvSessionID("")
	if resume == "" { // a resume defaults to the old run's item
		o.WorkItem = callerWorkItem(o.WorkItem, filepath.Dir(wipnoteDir), caller)
	}
	if resume != "" && o.Name == "" {
		return fmt.Errorf("delegate spawn: --resume needs NAME for the new worker")
	}
	cwd, _ := os.Getwd()
	if err := fillSpawnOptions(&o, wipnoteDir, spawnCaller{session: caller, label: callerLabel(caller), pane: env.CallerPane, cwd: cwd}); err != nil {
		return err
	}
	return launchDelegateSpawn(cmd, d, o, resume, reason)
}

// callerWorkItem is the given work item, or the caller's active claim.
func callerWorkItem(item, projectDir, caller string) string {
	if item != "" {
		return item
	}
	return gate.ActiveWorkItemForGate(projectDir, caller, db.NormaliseAgentID(os.Getenv("WIPNOTE_AGENT_ID")))
}

// spawnCaller is who asked for a worker and from where.
type spawnCaller struct {
	session, label, cwd string
	pane                herdr.PaneID
}

// fillSpawnOptions adds what a spawn takes from its project and its caller:
// the item's title, the root, the caller and the start line.
func fillSpawnOptions(o *session.SpawnOptions, wipnoteDir string, who spawnCaller) error {
	// projectDir is the store owner: the run store, the ledgers and the
	// workers' --project-dir. Worktrees go in the source repo, which the session
	// package gets from paths.CodeRoot(Root).
	projectDir := filepath.Dir(wipnoteDir)
	if o.Container && paths.IsExternalStore(projectDir) {
		return errContainerExternalStore
	}
	// The title also goes into the terminal name, so a named worker needs it too.
	if o.Name == "" {
		o.WorkItem, o.WorkTitle = workItemTitle(wipnoteDir, o.WorkItem)
	} else if o.WorkItem != "" {
		_, o.WorkTitle = workItemTitle(wipnoteDir, o.WorkItem)
	}
	if o.Base != "" && !o.Worktree {
		return fmt.Errorf("delegate spawn: --base needs --worktree")
	}
	o.Root = projectDir
	o.CallerSession, o.CallerLabel, o.CallerPane = who.session, who.label, who.pane
	o.Cwd = who.cwd
	exe, err := os.Executable()
	if err != nil {
		exe = "wipnote"
	}
	o.BootLine = func(run string) string { return session.BootLine(exe, projectDir, run, who.session) }
	return nil
}

func launchDelegateSpawn(cmd *cobra.Command, d session.Deps, o session.SpawnOptions, resume, reason string) error {
	var err error
	var s session.Spawned
	if resume != "" {
		s, err = session.Resume(cmd.Context(), d, o, resume)
	} else {
		s, err = session.Spawn(cmd.Context(), d, o)
	}
	if err != nil {
		return err
	}
	if s.Harness == session.HarnessCodex && spawnedInContainer(d, s.Run) {
		fmt.Fprintln(cmd.ErrOrStderr(), "wipnote: warning: the Codex worker runs with --sandbox danger-full-access inside the devcontainer (bwrap does not work there; this host opted in through delegate.codex.dangerFullAccessHosts)")
	}
	if s.Harness != session.HarnessClaude {
		// Only Claude asks about the store folder.
	} else {
		printStoreTrustLine(cmd.ErrOrStderr(), o.Root)
	}
	fmt.Fprintln(cmd.ErrOrStderr(), spawnNextHint(s.Name))
	fmt.Fprintln(cmd.ErrOrStderr(), spawnWatchHint)
	s.HarnessReason = reason
	return writeJSON(cmd.OutOrStdout(), s)
}

// spawnNextHint names the commands that follow a spawn, so the caller needs no
// guide (feat-8f910039). The worker raises questions with delegate reply --ask:
// a question written in report prose is never filed.
func spawnNextHint(name string) string {
	return "wipnote: next: wipnote delegate send " + name + " TASK, then wipnote delegate wait " + name +
		" --timeout 20m, then wipnote delegate result " + name + ". Stop it with wipnote delegate stop " + name +
		" before you complete its work item. Tell the worker in its brief to raise questions with wipnote delegate reply --ask."
}

// spawnWatchHint tells the caller to arm the one watch over all its workers.
const spawnWatchHint = "wipnote: arm one watch over all your workers now (workers spawned later join it): Claude Code, run `wipnote delegate watch` under the Monitor tool; other harnesses, run it with run_in_background. Re-arm it when it prints the timeout line."

// spawnedInContainer reports that run's ledger row is a container worker.
func spawnedInContainer(d session.Deps, run string) bool {
	r, ok, err := d.Ledger.Get(run)
	return err == nil && ok && r.Host == session.PlaceContainer
}

// hostOptedIn: this host is in delegate.codex.dangerFullAccessHosts (the
// user config only), which a Codex worker inside the devcontainer needs.
func hostOptedIn() bool {
	s := codexSandboxOptions("", false)
	return codex.OptedIn(s.Host, s.OptIn)
}

// delegateSessionDeps builds the session verbs' stores, with a herdr client
// only inside herdr.
func delegateSessionDeps(wipnoteDir string) (session.Deps, herdr.Env, error) {
	store, err := runstore.New(filepath.Dir(wipnoteDir))
	if err != nil {
		return session.Deps{}, herdr.Env{}, err
	}
	d := session.Deps{Store: store, Ledger: delegationledger.NewStore(wipnoteDir),
		Claims: claimLedgerStore(wipnoteDir), CloseClaims: closeDelegateWorkerClaims(wipnoteDir),
		ResolveWorkItem: func(id string) (string, error) { return resolveSpawnWorkItem(wipnoteDir, id) }}
	env := herdr.EnvFrom(os.Getenv)
	if env.InHerdr {
		d.Herdr = herdr.NewClient(env, 0)
	}
	d.CloudLook = newCloudService(d).Look
	return d, env, nil
}

// resolveSpawnWorkItem turns a work-item id or unambiguous prefix into its
// canonical id, so the one-worker-per-item check compares like with like. An
// unknown or ambiguous id is refused; an empty one is left for Spawn to refuse.
// It is Spawn's Deps.ResolveWorkItem, so it also sees the item a resume
// defaults to the old run's.
func resolveSpawnWorkItem(wipnoteDir, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	full, err := workitem.ResolvePartialID(wipnoteDir, id)
	if err != nil {
		return "", fmt.Errorf("delegate spawn: work item %s: %w", id, err)
	}
	return full, nil
}
