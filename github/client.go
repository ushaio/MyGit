package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// defaultBaseURL is the public REST v3 endpoint.
	defaultBaseURL = "https://api.github.com"
	// apiVersion pins the REST version: GitHub changes field shapes between
	// versions, and the repository fields below are documented for this one.
	apiVersion = "2022-11-28"
	// perPage is GitHub's maximum page size, so a whole list costs the fewest
	// round trips.
	perPage = 100
	// requestTimeout bounds one request when the caller set no deadline. The UI
	// awaits these calls, so a hung connection must not hang the pane.
	requestTimeout = 20 * time.Second
	// maxPageBytes caps a page body. Eight MiB is far above 100 repositories; a
	// larger body means something else answered, and truncating it would turn
	// the confusion into a JSON parse error.
	maxPageBytes = 8 << 20
	// maxErrorBytes bounds the body read to decode GitHub's message.
	maxErrorBytes = 1 << 20
	userAgent     = "MyGit"
)

// Client is a GitHub REST v3 client for one token. Its read methods are safe
// for concurrent use: they never write to the client, so one client can serve
// several panes at once.
type Client struct {
	token   string
	baseURL string       // REST base, no trailing slash
	http    *http.Client // nil means http.DefaultClient, so the zero value works
}

// NewClient returns a client authenticating with token against
// https://api.github.com.
func NewClient(token string) *Client {
	return &Client{token: strings.TrimSpace(token), baseURL: defaultBaseURL}
}

// WithBaseURL returns a copy of the client pointed at another REST base, no
// trailing slash, so tests can point it at an httptest server. The receiver is
// left untouched, so a test client and a production one can coexist.
func (c *Client) WithBaseURL(base string) *Client {
	clone := *c
	clone.baseURL = strings.TrimRight(strings.TrimSpace(base), "/")
	return &clone
}

// doer resolves the HTTP client late so a zero Client still works.
func (c *Client) doer() *http.Client {
	if c.http != nil {
		return c.http
	}
	return http.DefaultClient
}

// endpoint joins the base with a route and its query. Routes start with a slash
// and the base never ends with one, so this is plain concatenation.
func (c *Client) endpoint(route string, query url.Values) string {
	target := c.baseURL + route
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	return target
}

// setHeaders applies the headers GitHub requires for the pinned API version.
func (c *Client) setHeaders(request *http.Request) {
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", apiVersion)
	request.Header.Set("User-Agent", userAgent)
	// A Link header could point anywhere; the token only ever goes to the
	// configured API host.
	if c.token != "" && c.onAPIHost(request.URL) {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
}

// onAPIHost reports whether target belongs to the configured REST base.
func (c *Client) onAPIHost(target *url.URL) bool {
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return false
	}
	return strings.EqualFold(base.Host, target.Host)
}

// page is one decoded response: its body, the next page the server advertised,
// and the validator the next read can send back to ask whether it changed.
type page struct {
	body []byte
	next string
	etag string
	// notModified reports a 304: the caller's copy is still current and the
	// body holds nothing.
	notModified bool
}

// get performs one GET and returns its body. Non-2xx responses become an
// *APIError; transport failures are wrapped with the endpoint for context.
func (c *Client) get(ctx context.Context, endpoint string) (page, error) {
	return c.getIfNoneMatch(ctx, endpoint, "")
}

// getIfNoneMatch performs one GET, asking the server to answer 304 when the
// resource still matches etag. That makes re-reading an unchanged list nearly
// free: a 304 carries no body and GitHub does not count it against the rate
// limit, so a refresh costs round trips only, not quota.
func (c *Client) getIfNoneMatch(ctx context.Context, endpoint, etag string) (page, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return page{}, fmt.Errorf("github: build request for %s: %w", endpoint, err)
	}
	c.setHeaders(request)
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}

	response, err := c.doer().Do(request)
	if err != nil {
		return page{}, fmt.Errorf("github: GET %s: %w", endpoint, err)
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusNotModified {
		current := response.Header.Get("ETag")
		if current == "" {
			// A 304 without a validator still means "unchanged"; keep the one
			// that produced it so the next read can ask again.
			current = etag
		}
		return page{next: nextLink(response.Header.Get("Link")), etag: current, notModified: true}, nil
	}

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return page{}, errorFor(request, response)
	}

	// Read one byte past the cap so an oversized body is detected instead of
	// being cut into a shorter, valid-looking document.
	body, err := io.ReadAll(io.LimitReader(response.Body, maxPageBytes+1))
	if err != nil {
		return page{}, fmt.Errorf("github: GET %s: read response: %w", endpoint, err)
	}
	if len(body) > maxPageBytes {
		return page{}, fmt.Errorf("github: GET %s: response exceeds %d bytes", endpoint, maxPageBytes)
	}
	return page{body: body, next: nextLink(response.Header.Get("Link")), etag: response.Header.Get("ETag")}, nil
}

// withTimeout applies the request timeout unless the caller already set a
// deadline: a caller's shorter budget must not be widened to 20s.
func withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, requestTimeout)
}

// paginate walks a list endpoint, following rel="next" links and appending each
// page in order. A server that repeats a link would otherwise be fetched
// forever, so every endpoint is remembered and a repeat ends the walk with the
// pages read so far.
func paginate[T any](ctx context.Context, c *Client, endpoint string) ([]T, error) {
	var items []T
	seen := make(map[string]struct{})
	for endpoint != "" {
		if _, repeat := seen[endpoint]; repeat {
			break
		}
		seen[endpoint] = struct{}{}

		current, err := c.get(ctx, endpoint)
		if err != nil {
			return nil, err
		}
		var batch []T
		if err := json.Unmarshal(current.body, &batch); err != nil {
			return nil, fmt.Errorf("github: GET %s: decode response: %w", endpoint, err)
		}
		items = append(items, batch...)

		endpoint, err = c.nextEndpoint(endpoint, current.next)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

// nextEndpoint resolves a Link target against the page that carried it. RFC 8288
// allows relative references, and resolving against the page is also what keeps
// pagination consistent. An unparsable link is an error: quietly stopping would
// return a truncated list that looks complete.
func (c *Client) nextEndpoint(current, next string) (string, error) {
	if strings.TrimSpace(next) == "" {
		return "", nil
	}
	base, err := url.Parse(current)
	if err != nil {
		return "", fmt.Errorf("github: parse %s: %w", current, err)
	}
	target, err := base.Parse(next)
	if err != nil {
		return "", fmt.Errorf("github: parse Link %q from %s: %w", next, current, err)
	}
	return target.String(), nil
}

// nextLink returns the rel="next" target from a Link header, or "" when the
// server did not advertise a following page.
func nextLink(header string) string {
	for _, entry := range splitLinks(header) {
		parts := strings.Split(entry, ";")
		target := strings.TrimSpace(parts[0])
		if len(target) < 2 || target[0] != '<' || target[len(target)-1] != '>' {
			continue
		}
		for _, param := range parts[1:] {
			key, value, ok := strings.Cut(param, "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "rel") {
				continue
			}
			for _, rel := range strings.Fields(strings.Trim(strings.TrimSpace(value), `"`)) {
				if strings.EqualFold(rel, "next") {
					return target[1 : len(target)-1]
				}
			}
		}
	}
	return ""
}

// splitLinks splits a Link header on the commas that separate entries. URLs may
// contain commas of their own, but only outside the angle brackets.
func splitLinks(header string) []string {
	var (
		entries []string
		depth   int
		start   int
	)
	for index, char := range header {
		switch char {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				entries = append(entries, header[start:index])
				start = index + 1
			}
		}
	}
	return append(entries, header[start:])
}

// APIError is a non-2xx response.
//
// rateLimited is captured while the response headers are still available; a
// caller only ever sees the error, and whether the 403 was a throttle or a
// permission failure is exactly what the UI needs to say.
type APIError struct {
	Status  int
	Message string
	Method  string
	URL     string

	rateLimited bool
}

// Error renders the failure the way a log line reads, e.g.
// "github: GET https://api.github.com/user/starred: 401 Bad credentials".
func (e *APIError) Error() string {
	message := strings.TrimSpace(e.Message)
	if message == "" {
		message = http.StatusText(e.Status)
	}
	return fmt.Sprintf("github: %s %s: %d %s", e.Method, e.URL, e.Status, message)
}

// IsUnauthorized reports whether err is a 401: the token is missing, expired or
// revoked, so the app can prompt for another one instead of retrying.
func IsUnauthorized(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}

// IsNotFound reports whether err is a 404, as for a path that does not exist or
// a repository without a README.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

func IsEmptyRepository(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict && apiErr.Message == "Git Repository is empty."
}

// IsRateLimited reports whether err is a 403/429 that GitHub attributes to
// throttling. A plain 403 (no remaining quota, no reset header) is a permission
// problem, and telling the user to wait would be wrong.
func IsRateLimited(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.Status != http.StatusForbidden && apiErr.Status != http.StatusTooManyRequests {
		return false
	}
	return apiErr.rateLimited
}

// errorFor builds the APIError for a non-2xx response, reading at most
// maxErrorBytes of the body for GitHub's message.
func errorFor(request *http.Request, response *http.Response) *APIError {
	// A failed read still leaves whatever arrived, which is often enough to
	// name the problem; the status is the fallback either way.
	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxErrorBytes))
	apiErr := &APIError{
		Status:  response.StatusCode,
		Method:  request.Method,
		URL:     request.URL.String(),
		Message: errorMessage(body, readErr),
	}
	apiErr.rateLimited = throttled(response.Header)
	return apiErr
}

// errorMessage decodes GitHub's {"message": "..."} body. The
// documentation_url is dropped on purpose: the message already names the
// problem and a link is not actionable in a toast.
func errorMessage(body []byte, readErr error) string {
	if readErr != nil {
		return ""
	}
	var payload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		if message := strings.TrimSpace(payload.Message); message != "" {
			return message
		}
	}
	// Proxies and gateways answer with HTML or plain text; keeping a one-line
	// excerpt is better than reporting only the status.
	return snippet(body)
}

// throttled reports whether the response headers prove throttling: GitHub sends
// either a drained quota or a reset time, and neither accompanies a plain
// permission failure.
func throttled(header http.Header) bool {
	if header.Get("X-RateLimit-Remaining") == "0" {
		return true
	}
	return header.Get("RateLimit-Reset") != ""
}

// snippet flattens a body to one short line for an error message.
func snippet(body []byte) string {
	text := strings.Join(strings.Fields(string(body)), " ")
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > 240 {
		text = string(runes[:240]) + "…"
	}
	return text
}
