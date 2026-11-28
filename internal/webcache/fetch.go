package webcache

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// MaxBytes is the most of one body the cache keeps. A longer body is cut and
// its entry says so.
const MaxBytes = 10 << 20

// acceptHeader asks for Markdown first: a server that can send it (RFC 9110
// content negotiation, as Cloudflare's Markdown for Agents does) saves the
// conversion and loses nothing to it.
const acceptHeader = "text/markdown, text/html;q=0.9, text/plain;q=0.8, */*;q=0.1"

// userAgent names the tool and nothing about the person or the project.
const userAgent = "wipnote-web (page reader)"

// response is what one request to a page's server came to.
type response struct {
	notModified  bool
	body         []byte
	truncated    bool
	contentType  string
	etag         string
	lastModified string
	finalURL     string
}

// NewClient is the HTTP client the cache uses when the caller gives none.
func NewClient() *http.Client { return &http.Client{Timeout: 45 * time.Second} }

// fetch asks the server for address. With prev set it sends prev's validators,
// and the server may answer 304 Not Modified with no body.
func fetch(ctx context.Context, client *http.Client, address string, prev *Entry) (*response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", acceptHeader)
	req.Header.Set("User-Agent", userAgent)
	if prev != nil && prev.ETag != "" {
		req.Header.Set("If-None-Match", prev.ETag)
	}
	if prev != nil && prev.LastModified != "" {
		req.Header.Set("If-Modified-Since", prev.LastModified)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return &response{notModified: true}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	out := &response{
		contentType:  resp.Header.Get("Content-Type"),
		etag:         resp.Header.Get("ETag"),
		lastModified: resp.Header.Get("Last-Modified"),
		finalURL:     resp.Request.URL.String(),
	}
	if !isText(out.contentType) {
		return nil, fmt.Errorf("%s is %q, which is not text", address, out.contentType)
	}
	out.body, out.truncated, err = readBody(resp.Body, out.contentType)
	return out, err
}

// readBody reads up to MaxBytes of a body and converts it to UTF-8.
func readBody(body io.Reader, contentType string) (data []byte, truncated bool, err error) {
	utf8Body, err := charset.NewReader(body, contentType)
	if err != nil {
		utf8Body = body
	}
	data, err = io.ReadAll(io.LimitReader(utf8Body, MaxBytes+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > MaxBytes {
		return data[:MaxBytes], true, nil
	}
	return data, false, nil
}

// mediaType is the type and subtype of a Content-Type header, lower-case.
func mediaType(contentType string) string {
	base, _, _ := strings.Cut(contentType, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

// isText reports whether a body of this type can be read as text. A server
// that names no type gets the benefit of the doubt.
func isText(contentType string) bool {
	media := mediaType(contentType)
	if media == "" || strings.HasPrefix(media, "text/") {
		return true
	}
	for _, suffix := range []string{"json", "xml", "javascript", "yaml", "x-sh"} {
		if strings.HasSuffix(media, suffix) {
			return true
		}
	}
	return false
}

// formatOf names how a body of this type becomes the stored Markdown.
func formatOf(contentType string) string {
	switch media := mediaType(contentType); {
	case media == "text/markdown" || media == "text/x-markdown":
		return FormatMarkdown
	case media == "text/html" || media == "application/xhtml+xml":
		return FormatHTML
	default:
		return FormatText
	}
}
