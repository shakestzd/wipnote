package gitwatch

import (
	"context"
	"errors"
)

// pageInfo is GitHub's cursor to the page that follows.
type pageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

// readPages reads each page of one list, from the one after cursor after ("":
// from the first). args is the gh argv of a query that takes $after. take
// keeps the items of a page and returns its pageInfo, nil when the page has
// no such list. An error means the list is not complete; all that came is kept.
func readPages[T any](ctx context.Context, r Runner, args []string, after string, take func(*T) *pageInfo) error {
	var incomplete error
	for seen := map[string]bool{}; ; {
		page, pageArgs := new(T), args
		if after != "" {
			// -f sends the cursor as plain text; -F would interpret it.
			pageArgs = append(args[:len(args):len(args)], "-f", "after="+after)
		}
		if err := fetchGraphQL(ctx, r, page, pageArgs...); err != nil && incomplete == nil {
			incomplete = err
		}
		next := take(page)
		switch {
		case next == nil && incomplete == nil:
			return errors.New("GitHub answered without this list")
		case next == nil || !next.HasNextPage:
			return incomplete
		case next.EndCursor == "" || seen[next.EndCursor]:
			return errors.New("GitHub sent the same page again")
		}
		after = next.EndCursor
		seen[after] = true
	}
}
