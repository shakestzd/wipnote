package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/webcache"
	"github.com/spf13/cobra"
)

// webDirEnv moves the page cache, for tests and for a person who wants it elsewhere.
const webDirEnv = "WIPNOTE_WEB_DIR"

// webStore is the page cache: one per person, shared by every project, since
// the same documentation is read from many of them.
func webStore() webcache.Store {
	if dir := os.Getenv(webDirEnv); dir != "" {
		return webcache.Store{Dir: dir}
	}
	return webcache.Store{Dir: filepath.Join(paths.DataDir(), "web")}
}

// webCmd returns `wipnote web`.
func webCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "web",
		Short: "Read web pages whole and keep dated, searchable copies",
		Long: `Read web pages whole and keep dated, searchable copies.

A web search tool returns a summary. 'wipnote web fetch' downloads the page
itself, converts it to Markdown, and stores it with the date. The next fetch of
the same address reads the stored copy while it is fresh, and asks the server
whether the page changed once it is not.

The cache is ` + "`~/.wipnote/web`" + `, shared by every project. A fetch sends the
address to the page's own server and to no one else.

  wipnote web fetch https://example.com/docs/page     # prints where the copy is
  wipnote web find retry backoff                      # search the stored pages
  wipnote web list                                    # every page, with its dates
  wipnote web show https://example.com/docs/page --print`,
	}
	cmd.AddCommand(webFetchCmd(), webFindCmd(), webListCmd(), webShowCmd(), webForgetCmd())
	return cmd
}

type webFetchOpts struct {
	maxAge  string
	query   string
	refresh bool
	whole   bool
	print   bool
	json    bool
}

func webFetchCmd() *cobra.Command {
	var o webFetchOpts
	cmd := &cobra.Command{
		Use:   "fetch <url>...",
		Short: "Fetch pages whole, or reuse fresh copies, and print where each copy is",
		Long: `Fetch each page whole and store it, or reuse a copy that is still fresh.

For each address the command prints the page's dates and the path of its
Markdown file. Read that file to read the page: it holds the complete text.

A copy younger than --max-age is used as it is. An older copy is checked with
the server (ETag or Last-Modified), which costs one small request when the page
did not change. When the request fails and a copy exists, the copy is returned
and marked stale.

A page that draws its content with JavaScript gives little text. The command
says so, and a browser tool is then the way to read that page.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return runWebFetch(cmd, args, o) },
	}
	cmd.Flags().StringVar(&o.maxAge, "max-age", "7d", "use a copy younger than this without asking the server (30m, 12h, 7d)")
	cmd.Flags().BoolVar(&o.refresh, "refresh", false, "ask the server whatever the copy's age")
	cmd.Flags().BoolVar(&o.whole, "whole", false, "keep the whole body, menus and footers included (default: the page's <main> when it has one)")
	cmd.Flags().StringVar(&o.query, "query", "", "the search that led to these pages, stored so 'web find' matches it")
	cmd.Flags().BoolVar(&o.print, "print", false, "print the page text after its dates")
	cmd.Flags().BoolVar(&o.json, "json", false, "print one JSON object per page")
	return cmd
}

func runWebFetch(cmd *cobra.Command, args []string, o webFetchOpts) error {
	maxAge, err := parseAge(o.maxAge)
	if err != nil {
		return err
	}
	store, out := webStore(), cmd.OutOrStdout()
	failed := 0
	for _, address := range args {
		opts := webcache.Options{MaxAge: maxAge, Refresh: o.refresh || maxAge == 0, Whole: o.whole, Query: o.query}
		if maxAge == 0 {
			opts.MaxAge = webcache.DefaultMaxAge
		}
		entry, outcome, err := store.Get(cmd.Context(), address, opts)
		if entry == nil {
			failed++
			fmt.Fprintf(cmd.ErrOrStderr(), "%s: %v\n", address, err)
			continue
		}
		if err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s: the request failed, the stored copy is returned: %v\n", address, err)
		}
		if err := printWebEntry(out, store, entry, string(outcome), o.json, o.print); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d pages could not be fetched", failed, len(args))
	}
	return nil
}

// webEntryJSON is an entry as --json prints it: the stored fields, how this
// call got it, and where its files are.
type webEntryJSON struct {
	webcache.Entry
	Outcome string `json:"outcome,omitempty"`
	Path    string `json:"path"`
	RawPath string `json:"raw_path"`
}

// printWebEntry prints one page's dates and paths, then its text when asked.
func printWebEntry(out io.Writer, store webcache.Store, e *webcache.Entry, outcome string, asJSON, withText bool) error {
	if asJSON {
		data, err := json.Marshal(webEntryJSON{Entry: *e, Outcome: outcome, Path: store.PagePath(e), RawPath: store.RawPath(e)})
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(data))
		return nil
	}
	now := time.Now()
	fmt.Fprintf(out, "url:      %s\n", e.URL)
	if e.FinalURL != "" {
		fmt.Fprintf(out, "final:    %s\n", e.FinalURL)
	}
	if e.Title != "" {
		fmt.Fprintf(out, "title:    %s\n", e.Title)
	}
	if outcome != "" {
		fmt.Fprintf(out, "outcome:  %s\n", outcome)
	}
	fmt.Fprintf(out, "fetched:  %s (%s ago)\n", e.FetchedAt.Format(time.RFC3339), ageText(now.Sub(e.FetchedAt)))
	fmt.Fprintf(out, "checked:  %s (%s ago)\n", e.CheckedAt.Format(time.RFC3339), ageText(now.Sub(e.CheckedAt)))
	fmt.Fprintf(out, "size:     %d words, %d lines, from %s\n", e.Words, e.Lines, e.Format)
	fmt.Fprintf(out, "path:     %s\n", store.PagePath(e))
	for _, note := range webNotes(e) {
		fmt.Fprintf(out, "note:     %s\n", note)
	}
	if withText {
		text, err := os.ReadFile(store.PagePath(e))
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "\n%s", text)
	}
	fmt.Fprintln(out)
	return nil
}

// webNotes are the cautions a reader of this copy needs.
func webNotes(e *webcache.Entry) []string {
	var notes []string
	if e.Thin() {
		notes = append(notes, "very little text: the page may draw its content with JavaScript, so read it with a browser tool")
	}
	if e.Truncated {
		notes = append(notes, fmt.Sprintf("the body was longer than %d MB and was cut", webcache.MaxBytes>>20))
	}
	if e.Format == webcache.FormatHTML && !e.Whole {
		notes = append(notes, "holds the page's main content; --whole keeps menus and footers too")
	}
	return notes
}

func webFindCmd() *cobra.Command {
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "find <words>...",
		Short: "Search the stored pages; a page matches when it holds every word",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store := webStore()
			hits, err := store.Find(strings.Join(args, " "), limit)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return json.NewEncoder(out).Encode(hits)
			}
			if len(hits) == 0 {
				fmt.Fprintln(out, "No stored page holds every word. 'wipnote web fetch <url>' stores a page.")
				return nil
			}
			for _, hit := range hits {
				e := hit.Entry
				fmt.Fprintf(out, "%s  fetched %s (%s ago)\n", e.URL, e.FetchedAt.Format("2006-01-02"), ageText(time.Since(e.FetchedAt)))
				if e.Title != "" {
					fmt.Fprintf(out, "  %s\n", e.Title)
				}
				fmt.Fprintf(out, "  %s:%d: %s\n\n", store.PagePath(&e), hit.Line, hit.Snippet)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 10, "the most pages to print")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the matches as JSON")
	return cmd
}

func webListCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List every stored page with the date it was fetched",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, err := webStore().List()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return json.NewEncoder(out).Encode(entries)
			}
			if len(entries) == 0 {
				fmt.Fprintln(out, "No page is stored yet. 'wipnote web fetch <url>' stores one.")
				return nil
			}
			for _, e := range entries {
				fmt.Fprintf(out, "%s  %-8s %7d words  %s  %s\n", e.FetchedAt.Format("2006-01-02"), ageText(time.Since(e.FetchedAt)), e.Words, e.ID, e.URL)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the entries as JSON")
	return cmd
}

func webShowCmd() *cobra.Command {
	var withText, asJSON bool
	cmd := &cobra.Command{
		Use:   "show <url|id>",
		Short: "Show a stored page's dates and path without asking its server",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store := webStore()
			entry, ok := store.Lookup(args[0])
			if !ok {
				return fmt.Errorf("no stored page for %q: 'wipnote web fetch' stores one, 'wipnote web list' lists them", args[0])
			}
			return printWebEntry(cmd.OutOrStdout(), store, entry, "", asJSON, withText)
		},
	}
	cmd.Flags().BoolVar(&withText, "print", false, "print the page text after its dates")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the entry as JSON")
	return cmd
}

func webForgetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "forget <url|id>",
		Short: "Delete one stored page",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store := webStore()
			entry, ok := store.Lookup(args[0])
			if !ok {
				return fmt.Errorf("no stored page for %q", args[0])
			}
			if err := store.Remove(entry); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Forgot %s\n", entry.URL)
			return nil
		},
	}
}

// parseAge reads a duration that may count days ("7d") as well as Go's units.
func parseAge(text string) (time.Duration, error) {
	text = strings.TrimSpace(text)
	if days, ok := strings.CutSuffix(text, "d"); ok {
		n, err := strconv.ParseFloat(days, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("--max-age %q: want a number of days such as 7d", text)
		}
		return time.Duration(n * 24 * float64(time.Hour)), nil
	}
	age, err := time.ParseDuration(text)
	if err != nil || age < 0 {
		return 0, fmt.Errorf("--max-age %q: want a duration such as 30m, 12h or 7d", text)
	}
	return age, nil
}

// ageText is a duration in its one largest unit.
func ageText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under 1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
