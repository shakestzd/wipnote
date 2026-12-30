package main

import (
	"context"
	"fmt"
	"os"

	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/internal/gate"
	"github.com/shakestzd/wipnote/internal/prready"
)

// assign records the branch under item, as the person asked, and says which
// item it replaced. A store inside the project commits its record to the
// branch, so the branch is read again.
func (p *prOpen) assign(ctx context.Context, item string) error {
	replaced, err := gitlink.Assign(p.owner, p.branch.Name, item)
	if err != nil {
		return fmt.Errorf("--item: %w", err)
	}
	if now := gitlink.ItemOf(p.owner, p.branch.Name); replaced != "" && replaced != now {
		fmt.Fprintf(p.out, "The branch %s was recorded under %s, and --item replaced it.\n", p.branch.Name, p.named(replaced))
	}
	p.branch, err = prready.Read(ctx, p.r, p.branch.BaseName)
	return err
}

// sayItem prints the work item that the branch belongs to. Its review is kept
// there, and its text is the ticket that the reviewer gets.
func (p *prOpen) sayItem() error {
	item, active := "", ""
	if p.owner != "" {
		var err error
		if item, err = gitlink.Adopt(p.owner, p.branch.Name, ""); err != nil {
			return err
		}
		if active, err = p.activeItem(); err != nil {
			return err
		}
	}
	line := "No work item owns the branch " + p.branch.Name + "."
	switch {
	case item != "" && active != "" && item != active:
		line = fmt.Sprintf("The branch %s belongs to %s, and not to your active item %s.", p.branch.Name, p.named(item), active)
	case item != "":
		line = fmt.Sprintf("The branch %s belongs to %s.", p.branch.Name, p.named(item))
	case active != "":
		line = fmt.Sprintf("The branch %s has no work item yet. wipnote pr open records it under your active item %s.", p.branch.Name, p.named(active))
	}
	_, err := fmt.Fprintln(p.out, line)
	return err
}

func (p *prOpen) activeItem() (string, error) {
	return gate.ActiveWorkItem(p.owner, hooks.EnvSessionID(""), db.NormaliseAgentID(os.Getenv("WIPNOTE_AGENT_ID")))
}

// named is an item's id with its title. It goes to the terminal only.
func (p *prOpen) named(id string) string {
	node, err := htmlparse.ParseFile(gitlink.ItemPath(p.owner, id))
	if err != nil {
		return id + " (its title cannot be read)"
	}
	return fmt.Sprintf("%s %q", id, node.Title)
}
