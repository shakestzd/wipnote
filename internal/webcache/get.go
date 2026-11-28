package webcache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Outcome says where the page a Get returned came from.
type Outcome string

const (
	// Cached: the copy was fresh, and no request was made.
	Cached Outcome = "cached"
	// Unchanged: the server was asked and the content is the same.
	Unchanged Outcome = "unchanged"
	// Fetched: the page was not in the cache and was downloaded.
	Fetched Outcome = "fetched"
	// Changed: the server sent content that differs from the copy.
	Changed Outcome = "changed"
	// Stale: the request failed and the old copy is returned with the error.
	Stale Outcome = "stale"
)

// DefaultMaxAge is how long a copy is used without asking the server.
const DefaultMaxAge = 7 * 24 * time.Hour

// thinWords is the word count under which an HTML page is reported as
// probably drawn by JavaScript.
const thinWords = 40

// Options shape one Get.
type Options struct {
	// MaxAge is how old a copy may be before the server is asked again.
	// Zero means DefaultMaxAge.
	MaxAge time.Duration
	// Refresh asks the server whatever the copy's age.
	Refresh bool
	// Whole keeps the whole body in the Markdown, menus and footers included.
	Whole bool
	// Query is the search that led to this page. It is kept with the entry.
	Query  string
	Client *http.Client
	Now    func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

// Get returns the cached page for an address, fetching or revalidating it as
// its age requires. When the request fails and a copy exists, Get returns the
// copy with outcome Stale and the error.
func (s Store) Get(ctx context.Context, address string, o Options) (*Entry, Outcome, error) {
	normalized, err := Normalize(address)
	if err != nil {
		return nil, "", err
	}
	prev, has := s.Load(normalized)
	maxAge := o.MaxAge
	if maxAge == 0 {
		maxAge = DefaultMaxAge
	}
	if has && !o.Refresh && o.now().Sub(prev.CheckedAt) < maxAge {
		return s.reuse(prev, o, Cached)
	}
	client := o.Client
	if client == nil {
		client = NewClient()
	}
	if !has {
		prev = nil
	}
	resp, err := fetch(ctx, client, normalized, prev)
	if err != nil {
		if has {
			return prev, Stale, err
		}
		return nil, "", err
	}
	if resp.notModified {
		prev.CheckedAt = o.now()
		return s.reuse(prev, o, Unchanged)
	}
	return s.store(normalized, prev, resp, o)
}

// reuse returns a copy already in the cache, after recording the query and
// re-making the Markdown when the caller wants a different cut of the page.
func (s Store) reuse(e *Entry, o Options, outcome Outcome) (*Entry, Outcome, error) {
	addQuery(e, o.Query)
	var text []byte
	if e.Format == FormatHTML && e.Whole != o.Whole {
		raw, err := os.ReadFile(s.RawPath(e))
		if err != nil {
			return nil, "", fmt.Errorf("read the kept body of %s: %w", e.URL, err)
		}
		e.Whole = o.Whole
		text = render(e, raw)
	}
	return e, outcome, s.Save(e, nil, text)
}

// store keeps a downloaded body, as a new entry or over the previous one.
func (s Store) store(normalized string, prev *Entry, resp *response, o Options) (*Entry, Outcome, error) {
	now := o.now()
	sum := sha256.Sum256(resp.body)
	e := &Entry{
		ID: ID(normalized), URL: normalized, FirstFetched: now, FetchedAt: now, CheckedAt: now,
		ContentType: resp.contentType, ETag: resp.etag, LastModified: resp.lastModified,
		SHA256: hex.EncodeToString(sum[:]), Bytes: len(resp.body), Format: formatOf(resp.contentType),
		Whole: o.Whole, Truncated: resp.truncated,
	}
	if resp.finalURL != normalized {
		e.FinalURL = resp.finalURL
	}
	outcome := Fetched
	if prev != nil {
		e.FirstFetched, e.Queries, e.Changes = prev.FirstFetched, prev.Queries, prev.Changes
		outcome = Changed
		if prev.SHA256 == e.SHA256 {
			e.FetchedAt, outcome = prev.FetchedAt, Unchanged
		} else {
			e.Changes++
		}
	}
	addQuery(e, o.Query)
	return e, outcome, s.Save(e, resp.body, render(e, resp.body))
}

// render makes an entry's Markdown from its raw body and fills in the title
// and the counts.
func render(e *Entry, raw []byte) []byte {
	text := strings.TrimSpace(string(raw))
	if e.Format == FormatHTML {
		base, _ := url.Parse(e.URL)
		if e.FinalURL != "" {
			base, _ = url.Parse(e.FinalURL)
		}
		if doc, err := html.Parse(bytes.NewReader(raw)); err == nil {
			e.Title, text = Markdown(doc, base, e.Whole)
		}
	} else if e.Title == "" {
		e.Title = firstHeading(text)
	}
	e.Words = len(strings.Fields(text))
	e.Lines = strings.Count(text, "\n") + 1
	return []byte(text + "\n")
}

// firstHeading is the text of the first Markdown heading in text, or empty.
func firstHeading(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

func addQuery(e *Entry, query string) {
	query = strings.TrimSpace(query)
	if query != "" && !slices.Contains(e.Queries, query) {
		e.Queries = append(e.Queries, query)
	}
}

// Thin reports whether an HTML page gave so little text that it probably
// draws its content with JavaScript, which a plain fetch does not run.
func (e *Entry) Thin() bool { return e.Format == FormatHTML && e.Words < thinWords }
