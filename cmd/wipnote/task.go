package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/agent"
	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/sessionledger"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/spf13/cobra"
)

func taskCmd() *cobra.Command {
	root := &cobra.Command{Use: "task", Short: "Read and change steps on the active item or session family"}
	for _, op := range []string{"create", "update", "get", "list"} {
		var stdin, asJSON bool
		c := &cobra.Command{Use: op, Short: op + " tasks", Args: cobra.NoArgs}
		if op == "get" {
			c.Use += " <id>"
			c.Args = cobra.ExactArgs(1)
		}
		if op == "create" || op == "update" {
			c.Flags().BoolVar(&stdin, "stdin-json", false, "Read task input as JSON from stdin")
		}
		c.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
		c.RunE = func(cmd *cobra.Command, args []string) error {
			result, err := runTask(cmd.InOrStdin(), op, args, stdin)
			if err != nil {
				return fmt.Errorf("task %s: %w", op, err)
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			if !asJSON {
				enc.SetIndent("", "  ")
			}
			return enc.Encode(result)
		}
		root.AddCommand(c)
	}
	return root
}

func taskScope() (workitem.TaskStore, error) {
	dir, err := findExistingWipnoteDir()
	if err != nil {
		return workitem.TaskStore{}, err
	}
	session, _ := agent.CallerSessionID(os.Getenv("WIPNOTE_TASK_SESSION_ID"))
	if session == "" {
		return workitem.TaskStore{}, errors.New("no task session")
	}
	agentID := os.Getenv("WIPNOTE_AGENT_ID")
	family, identity, err := resolveItemScope(dir, session, agentID)
	if err != nil {
		return workitem.TaskStore{}, fmt.Errorf("%w. Run wipnote who to check your session, then start the item again", err)
	}
	p, err := workitem.Open(dir, resolveWhoHarness(identity))
	if err != nil {
		return workitem.TaskStore{}, err
	}
	id, err := taskDestination(p, family, identity)
	if err != nil {
		return workitem.TaskStore{}, err
	}
	return p.Tasks(family, id).RecheckFamily(func() (string, error) {
		current, claim, err := resolveItemScope(dir, session, agentID)
		if err != nil {
			return "", err
		}
		if current != family {
			return "", errors.New("session family changed, retry the task")
		}
		return taskDestination(p, family, claim)
	}), nil
}

// An inherited claim does not start a family task transfer. An explicit
// start still uses moveSessionTasks and its existing transfer receipts.
func taskDestination(p *workitem.Project, family string, claim *dbpkg.ClaimIdentity) (string, error) {
	if claim == nil {
		return "", nil
	}
	if claim.SwitchID != "" {
		open, err := p.Tasks(family, "").HasUnfinishedFamilyTasks()
		if err != nil || open {
			return "", err
		}
	}
	return claim.WorkItemID, nil
}

func moveSessionTasks(p *workitem.Project, session, agentID, id string) error {
	caller, _ := agent.CallerSessionID("")
	if caller == "" || caller != session || caller == adoptedSessionID {
		return nil
	}
	family, claim, err := resolveItemScope(p.ProjectDir, session, agentID)
	if family == "" {
		return err
	}
	tasks := p.Tasks(family, id)
	if present, checkErr := tasks.HasFamilyTasks(); checkErr != nil || !present {
		return checkErr
	}
	if err != nil {
		return err
	}
	if claim == nil || claim.WorkItemID != id {
		return fmt.Errorf("no recorded current claim for %s", id)
	}
	return tasks.MoveUnfinished()
}

// Resolve against canonical records. Tracks and deleted items can both be
// absent from the claims projection, even with an open episode.
func resolveItemScope(dir, session, agentID string) (string, *dbpkg.ClaimIdentity, error) {
	if session == "" {
		return "", nil, nil
	}
	family, err := agent.LookupSessionFamily(filepath.Dir(dir), session)
	if err != nil {
		return "", nil, fmt.Errorf("read session family: %w", err)
	}
	if family == "" {
		family = session
	}
	store := claimLedgerStore(dir)
	rows, err := store.ReadActiveShards()
	if err != nil {
		return family, nil, fmt.Errorf("read session claims: %w", err)
	}
	e := dbpkg.CurrentClaim(rows, session, agentID)
	if e.ID == "" {
		// The session's claim can be in a holder the read had to skip.
		if err := errors.Join(store.Damaged()...); err != nil {
			return family, nil, fmt.Errorf("read session claims: %w", err)
		}
		return family, nil, nil
	}
	row, ok, err := sessionledger.NewStore(dir).Get(session)
	if err != nil {
		return family, nil, fmt.Errorf("read claim session: %w", err)
	}
	if !ok {
		return family, nil, fmt.Errorf("claim for %s is missing from the session index", e.WorkItemID)
	}
	if workitem.NodePath(dir, e.WorkItemID) == "" {
		return family, nil, fmt.Errorf("current claim item %s is missing", e.WorkItemID)
	}
	return family, &dbpkg.ClaimIdentity{
		SwitchID: e.SwitchID, ClaimID: dbpkg.LedgerClaimIDPrefix + e.ID, WorkItemID: e.WorkItemID, OwnerSessionID: session,
		AgentID: e.AgentID, Harness: row.Harness, ClaimStatus: models.ClaimInProgress, LeasedAt: e.StartedAt,
		SessionFamilyID: family, ExecutionRoot: e.RootSessionID, IsSubagent: e.RootSessionID != session,
	}, nil
}

func runTask(reader io.Reader, op string, args []string, stdin bool) (any, error) {
	var in workitem.TaskInput
	if op == "create" || op == "update" {
		if !stdin {
			return nil, errors.New("provide --stdin-json")
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			return nil, fmt.Errorf("read stdin: %w", err)
		}

		if err := json.Unmarshal(data, &in); err != nil {
			return nil, fmt.Errorf("decode task: %w", err)
		}
	}
	store, err := taskScope()
	if errors.Is(err, paths.ErrNoStore) && os.Getenv("WIPNOTE_TASK_SESSION_ID") != "" {
		return map[string]bool{"noProject": true}, nil
	}
	if err != nil {
		return nil, err
	}
	if op == "list" || op == "get" {
		list, err := store.List()
		if err != nil {
			return nil, err
		}
		if op == "list" {
			return map[string]any{"tasks": list}, nil
		}
		for _, task := range list {
			if task.ID == args[0] {
				return map[string]any{"task": task}, nil
			}
		}
		return map[string]any{"task": nil}, nil
	}
	if op == "update" {
		return store.Update(in)
	}
	task, err := store.Create(in)
	return map[string]any{"task": task}, err
}
