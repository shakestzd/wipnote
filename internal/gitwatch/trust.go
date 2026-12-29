package gitwatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// reviewBot is the login of the Codex review bot, the one bot that may start
// a fix.
const reviewBot = "chatgpt-codex-connector"

// loginPattern is what a GitHub user login can be, so a login never adds a
// path segment or a flag to a gh call.
var loginPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// trust decides whose review comments may start a fix. It asks GitHub once
// per person and lives for one read of a pull request, so what it could not read does too.
type trust struct {
	r       Runner
	repo    repoRef
	writers map[string]bool // login -> has write access
	unread  []string        // permissions that could not be read, with the reason
}

func newTrust(r Runner, repo repoRef) *trust {
	return &trust{r: r, repo: repo, writers: map[string]bool{}}
}

// trusts reports whether a owns the repository, can write to it, or is the
// review bot. The account type is part of each rule: a person can take a
// bot's name, and a bot can have a person's.
func (t *trust) trusts(ctx context.Context, a *rawAuthor) bool {
	switch {
	case a == nil:
		return false
	case a.TypeName == "Bot":
		return a.Login == reviewBot
	case a.TypeName != "User" || !loginPattern.MatchString(a.Login):
		return false
	case strings.EqualFold(a.Login, t.repo.Owner):
		return true
	}
	can, known := t.writers[a.Login]
	if !known {
		var err error
		if can, err = canWrite(ctx, t.r, t.repo, a.Login); err != nil {
			t.unread = append(t.unread, fmt.Sprintf("permission of %s not read: %v", a.Login, err))
		}
		t.writers[a.Login] = can
	}
	return can
}

// canWrite reads login's permission on repo. GitHub reports the maintain
// role as write and the triage role as read.
func canWrite(ctx context.Context, r Runner, repo repoRef, login string) (bool, error) {
	var got struct {
		Permission string `json:"permission"`
		Message    string `json:"message"` // set instead of Permission on an HTTP error
	}
	if err := ghJSON(ctx, r, &got, permissionArgs(repo, login)...); err != nil {
		return false, err
	}
	if got.Permission == "" {
		return false, errors.New("GitHub answered " + got.Message)
	}
	return got.Permission == "admin" || got.Permission == "write", nil
}

func permissionArgs(repo repoRef, login string) []string {
	endpoint := fmt.Sprintf("repos/%s/%s/collaborators/%s/permission", repo.Owner, repo.Name, login)
	return append(ghAPIArgs(repo, endpoint), "--method", "GET")
}
