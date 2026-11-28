package webcache

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

const page = `<!doctype html><html><head><title>Retry guide</title><style>p{color:red}</style></head>
<body><nav><a href="/home">Home menu</a></nav>
<main><h1>Retry guide</h1>
<p>Use <strong>exponential</strong> backoff with <a href="/docs/jitter">jitter</a> and <code>maxRetries</code>.</p>
<ul><li>First item</li><li>Second item</li></ul>
<pre><code class="language-go">for i := 0; i &lt; 3; i++ {
	retry()
}</code></pre>
<table><tr><th>Code</th><th>Meaning</th></tr><tr><td>429</td><td>Slow down</td></tr></table>
<script>alert("never shown")</script>
</main><footer>Footer words</footer></body></html>`

func convert(t *testing.T, src string, whole bool) (string, string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse("https://example.com/docs/retry")
	return Markdown(doc, base, whole)
}

func TestMarkdownKeepsMainContentWhole(t *testing.T) {
	title, md := convert(t, page, false)
	if title != "Retry guide" {
		t.Errorf("title = %q", title)
	}
	for _, want := range []string{
		"# Retry guide", "**exponential**", "[jitter](https://example.com/docs/jitter)", "`maxRetries`",
		"- First item", "- Second item", "```go", "for i := 0; i < 3; i++ {", "| Code | Meaning |", "| 429 | Slow down |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown lacks %q:\n%s", want, md)
		}
	}
	for _, not := range []string{"Home menu", "Footer words", "never shown", "color:red"} {
		if strings.Contains(md, not) {
			t.Errorf("Markdown holds %q, which is outside the main content", not)
		}
	}
}

func TestMarkdownWholeKeepsMenusButNeverScripts(t *testing.T) {
	_, md := convert(t, page, true)
	for _, want := range []string{"Home menu", "Footer words", "# Retry guide"} {
		if !strings.Contains(md, want) {
			t.Errorf("whole Markdown lacks %q", want)
		}
	}
	if strings.Contains(md, "never shown") || strings.Contains(md, "color:red") {
		t.Errorf("whole Markdown holds script or style text:\n%s", md)
	}
}

func TestNormalize(t *testing.T) {
	got, err := Normalize(" HTTPS://Example.COM#top ")
	if err != nil || got != "https://example.com/" {
		t.Errorf("Normalize = %q, %v", got, err)
	}
	for _, bad := range []string{"ftp://example.com/x", "file:///etc/passwd", "example.com/x", "https://"} {
		if _, err := Normalize(bad); err == nil {
			t.Errorf("Normalize(%q) gave no error", bad)
		}
	}
}

// site is a test server that counts requests and honours If-None-Match.
type site struct {
	*httptest.Server
	hits, conditional int
	body, etag        string
	contentType       string
	fail              bool
	accept, agent     string
}

func newSite(t *testing.T) *site {
	s := &site{body: page, etag: `"v1"`, contentType: "text/html; charset=utf-8"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits++
		s.accept, s.agent = r.Header.Get("Accept"), r.Header.Get("User-Agent")
		if s.fail {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		if r.Header.Get("If-None-Match") == s.etag {
			s.conditional++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", s.contentType)
		w.Header().Set("ETag", s.etag)
		fmt.Fprint(w, s.body)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestGetFetchesThenReusesThenRevalidates(t *testing.T) {
	s, store := newSite(t), Store{Dir: t.TempDir()}
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	opts := Options{Now: func() time.Time { return now }, Query: "retry backoff guide"}
	address := s.URL + "/docs/retry"

	e, outcome, err := store.Get(context.Background(), address, opts)
	if err != nil || outcome != Fetched {
		t.Fatalf("first Get = %v, %v", outcome, err)
	}
	if !e.FetchedAt.Equal(now) || e.Title != "Retry guide" || e.Format != FormatHTML || e.Words == 0 {
		t.Errorf("entry = %+v", e)
	}
	if !strings.HasPrefix(s.accept, "text/markdown") || strings.Contains(s.agent, "@") {
		t.Errorf("request headers: Accept %q, User-Agent %q", s.accept, s.agent)
	}
	text, _ := os.ReadFile(store.PagePath(e))
	if !strings.Contains(string(text), "exponential") {
		t.Errorf("page.md lacks the page text: %s", text)
	}
	raw, _ := os.ReadFile(store.RawPath(e))
	if string(raw) != page {
		t.Error("raw is not the body as sent")
	}

	now = now.Add(time.Hour)
	if _, outcome, _ = store.Get(context.Background(), address, opts); outcome != Cached || s.hits != 1 {
		t.Errorf("fresh copy: outcome %v after %d requests, want cached after 1", outcome, s.hits)
	}

	now = now.Add(8 * 24 * time.Hour)
	e, outcome, err = store.Get(context.Background(), address, opts)
	if err != nil || outcome != Unchanged || s.conditional != 1 {
		t.Fatalf("old copy: %v, %v, %d conditional requests", outcome, err, s.conditional)
	}
	if !e.CheckedAt.Equal(now) || e.FetchedAt.Equal(now) {
		t.Errorf("revalidation dates: checked %v, fetched %v", e.CheckedAt, e.FetchedAt)
	}

}

func TestGetRecordsAChangeAndServesTheOldCopyOnFailure(t *testing.T) {
	s, store := newSite(t), Store{Dir: t.TempDir()}
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	address := s.URL + "/docs/retry"
	if _, _, err := store.Get(context.Background(), address, Options{Now: clock, Query: "retry backoff guide"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	s.body, s.etag = strings.Replace(page, "exponential", "linear", 1), `"v2"`
	e, outcome, err := store.Get(context.Background(), address, Options{Now: clock, Refresh: true})
	if err != nil || outcome != Changed || e.Changes != 1 || !e.FetchedAt.Equal(now) {
		t.Fatalf("changed page: %v, %v, %+v", outcome, err, e)
	}
	if len(e.Queries) != 1 {
		t.Errorf("queries = %v, want the one recorded query kept", e.Queries)
	}
	s.fail = true
	e, outcome, err = store.Get(context.Background(), address, Options{Now: clock, Refresh: true})
	if err == nil || outcome != Stale || e == nil {
		t.Fatalf("failed request: %v, %v, %v", e, outcome, err)
	}
}

func TestGetWithNoCopyReturnsTheError(t *testing.T) {
	s, store := newSite(t), Store{Dir: t.TempDir()}
	s.fail = true
	if e, _, err := store.Get(context.Background(), s.URL, Options{}); err == nil || e != nil {
		t.Errorf("Get = %v, %v, want an error and no entry", e, err)
	}
}

func TestGetKeepsServedMarkdownAsSent(t *testing.T) {
	s, store := newSite(t), Store{Dir: t.TempDir()}
	s.body, s.contentType = "# Served title\n\nBody <b>kept</b> as sent.\n", "text/markdown; charset=utf-8"
	e, _, err := store.Get(context.Background(), s.URL, Options{})
	if err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(store.PagePath(e))
	if e.Format != FormatMarkdown || e.Title != "Served title" || !strings.Contains(string(text), "<b>kept</b>") {
		t.Errorf("entry %+v, text %q", e, text)
	}
}

func TestGetRemakesMarkdownForWhole(t *testing.T) {
	s, store := newSite(t), Store{Dir: t.TempDir()}
	if _, _, err := store.Get(context.Background(), s.URL, Options{}); err != nil {
		t.Fatal(err)
	}
	e, outcome, err := store.Get(context.Background(), s.URL, Options{Whole: true})
	if err != nil || outcome != Cached || s.hits != 1 {
		t.Fatalf("whole from the copy: %v, %v, %d requests", outcome, err, s.hits)
	}
	text, _ := os.ReadFile(store.PagePath(e))
	if !strings.Contains(string(text), "Footer words") {
		t.Error("the whole Markdown lacks the footer")
	}
}

func TestGetRefusesBinaryAndFlagsThinPages(t *testing.T) {
	s, store := newSite(t), Store{Dir: t.TempDir()}
	s.contentType = "image/png"
	if _, _, err := store.Get(context.Background(), s.URL+"/a.png", Options{}); err == nil {
		t.Error("a PNG was stored")
	}
	s.contentType, s.body = "text/html", `<html><body><div id="root"></div><script>render()</script></body></html>`
	e, _, err := store.Get(context.Background(), s.URL+"/app", Options{})
	if err != nil || !e.Thin() {
		t.Errorf("JavaScript page: %+v, %v, want Thin", e, err)
	}
}

func TestFindListLookupRemove(t *testing.T) {
	s, store := newSite(t), Store{Dir: t.TempDir()}
	ctx := context.Background()
	if _, _, err := store.Get(ctx, s.URL+"/docs/retry", Options{Query: "resilience patterns"}); err != nil {
		t.Fatal(err)
	}
	s.body = "<html><head><title>Other</title></head><body><main><p>Nothing about that subject here.</p></main></body></html>"
	if _, _, err := store.Get(ctx, s.URL+"/other", Options{}); err != nil {
		t.Fatal(err)
	}
	hits, err := store.Find("Exponential JITTER", 10)
	if err != nil || len(hits) != 1 || !strings.HasSuffix(hits[0].Entry.URL, "/docs/retry") {
		t.Fatalf("Find = %+v, %v", hits, err)
	}
	if hits[0].Line == 0 || !strings.Contains(hits[0].Snippet, "jitter") {
		t.Errorf("hit line %d, snippet %q", hits[0].Line, hits[0].Snippet)
	}
	if hits, _ = store.Find("resilience", 10); len(hits) != 1 {
		t.Errorf("a recorded query did not match: %+v", hits)
	}
	if hits, _ = store.Find("absent-word", 10); len(hits) != 0 {
		t.Errorf("a missing word matched: %+v", hits)
	}
	entries, err := store.List()
	if err != nil || len(entries) != 2 {
		t.Fatalf("List = %d entries, %v", len(entries), err)
	}
	byURL, ok := store.Lookup(s.URL + "/other#frag")
	byID, ok2 := store.Lookup(entries[0].ID)
	if !ok || !ok2 || byURL.Title != "Other" || byID.ID != entries[0].ID {
		t.Fatalf("Lookup by address %v, by id %v", ok, ok2)
	}
	if err := store.Remove(byURL); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Lookup(s.URL + "/other"); ok {
		t.Error("the removed page is still found")
	}
}
