// Package guides holds the guides that a command prints, so that an agent can
// read them in any repository.
package guides

import _ "embed"

// PullRequests is what wipnote pr guide prints.
//
//go:embed pull-requests.md
var PullRequests string
