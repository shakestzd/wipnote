package gitlink

import "github.com/shakestzd/wipnote/core/paths"

// rules is what an agent in a repo that keeps ids out of git is told.
const rules = `## Keep wipnote out of this repo's git history

This repo is shared with people who do not use wipnote. This section overrides any other rule about naming the item.
- Never put a work item id (feat-, bug-, spk-, trk-) in a branch name, commit message, pull request, code or comment.
- Start the item before you commit. wipnote links each commit to it in its own store.
- If a commit is missing from an item, run ` + "`wipnote feature link-commit <id> <sha>`" + ` (or bug, spike).
- After a squash or rebase merge, pull the default branch and run ` + "`wipnote link commits`" + `.`

// RulesFor is the rules when dir's project keeps ids out of git, else "".
func RulesFor(dir string) string {
	owner, _ := paths.Roots(dir)
	if !paths.IsStoreOwner(owner) || IDsAllowed(owner) {
		return ""
	}
	return rules
}
