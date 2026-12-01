package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// repoPayload mirrors the REST repository object. Decoding through its own type
// keeps Repo flat: the API nests the owner login, which the app does not need.
type repoPayload struct {
	NodeID   string `json:"node_id"`
	FullName string `json:"full_name"`
	Owner    struct {
		Login string `json:"login"`
	} `json:"owner"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	Language      string    `json:"language"`
	HTMLURL       string    `json:"html_url"`
	CloneURL      string    `json:"clone_url"`
	SSHURL        string    `json:"ssh_url"`
	DefaultBranch string    `json:"default_branch"`
	Stars         int       `json:"stargazers_count"`
	Forks         int       `json:"forks_count"`
	Issues        int       `json:"open_issues_count"`
	Private       bool      `json:"private"`
	Archived      bool      `json:"archived"`
	Fork          bool      `json:"fork"`
	UpdatedAt     time.Time `json:"updated_at"`
	PushedAt      time.Time `json:"pushed_at"`
}

// repo maps the wire object to the app's type.
func (p repoPayload) repo() Repo {
	return Repo{
		NodeID:        p.NodeID,
		FullName:      p.FullName,
		Owner:         p.Owner.Login,
		Name:          p.Name,
		Description:   p.Description,
		Language:      p.Language,
		HTMLURL:       p.HTMLURL,
		CloneURL:      p.CloneURL,
		SSHURL:        p.SSHURL,
		DefaultBranch: p.DefaultBranch,
		Stars:         p.Stars,
		Forks:         p.Forks,
		Issues:        p.Issues,
		Private:       p.Private,
		Archived:      p.Archived,
		Fork:          p.Fork,
		UpdatedAt:     p.UpdatedAt,
		PushedAt:      p.PushedAt,
	}
}

// Account returns the user the token belongs to. The browser shows it beside
// the token field so a user can tell which account is connected.
func (c *Client) Account(ctx context.Context) (Account, error) {
	endpoint := c.endpoint("/user", nil)
	current, err := c.get(ctx, endpoint)
	if err != nil {
		return Account{}, err
	}
	var payload struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err := json.Unmarshal(current.body, &payload); err != nil {
		return Account{}, fmt.Errorf("github: GET %s: decode response: %w", endpoint, err)
	}
	return Account{
		Login: strings.TrimSpace(payload.Login),
		Name:  strings.TrimSpace(payload.Name),
	}, nil
}

// RepoPage is one page of a repository list as a read left it: the address to
// revalidate, the validator the server issued, the page it pointed at next, and
// the repositories themselves, so a page that did not change needs no body.
type RepoPage struct {
	URL   string `json:"url"`
	ETag  string `json:"etag"`
	Next  string `json:"next"`
	Repos []Repo `json:"repos"`
}

// FlattenPages joins the pages of a list in order. The result is never nil, so
// callers can range over it without a guard.
func FlattenPages(pages []RepoPage) []Repo {
	total := 0
	for _, page := range pages {
		total += len(page.Repos)
	}
	repos := make([]Repo, 0, total)
	for _, page := range pages {
		repos = append(repos, page.Repos...)
	}
	return repos
}

// Starred returns every repository the user has starred, newest star first, so
// the list needs no client-side sorting.
func (c *Client) Starred(ctx context.Context) ([]Repo, error) {
	pages, err := c.StarredPages(ctx, nil)
	if err != nil {
		return nil, err
	}
	return FlattenPages(pages), nil
}

// StarredPages reads the starred list page by page, revalidating the pages in
// cached instead of downloading them again.
func (c *Client) StarredPages(ctx context.Context, cached []RepoPage) ([]RepoPage, error) {
	query := url.Values{}
	query.Set("per_page", strconv.Itoa(perPage))
	query.Set("sort", "created")
	query.Set("direction", "desc")
	return c.repoPages(ctx, "/user/starred", query, cached)
}

// Owned returns the repositories the user owns, sorted by last push: those are
// the ones a worktree-centred client is most likely to want next.
func (c *Client) Owned(ctx context.Context) ([]Repo, error) {
	pages, err := c.OwnedPages(ctx, nil)
	if err != nil {
		return nil, err
	}
	return FlattenPages(pages), nil
}

// OwnedPages is StarredPages for the repositories the user owns.
func (c *Client) OwnedPages(ctx context.Context, cached []RepoPage) ([]RepoPage, error) {
	query := url.Values{}
	query.Set("affiliation", "owner")
	query.Set("per_page", strconv.Itoa(perPage))
	query.Set("sort", "pushed")
	query.Set("direction", "desc")
	return c.repoPages(ctx, "/user/repos", query, cached)
}

// repoPageWorkers bounds how many pages one refresh asks about at once: enough
// to hide the round trip, few enough to stay clear of GitHub's concurrency
// limits. A page response costs about the same whether it is a body or a 304, so
// the wall time is the number of pages divided by this, not their size.
const repoPageWorkers = 4

// repoPages returns the list page by page. When cached holds the pages of the
// same query they are all revalidated at once and reused where GitHub answers
// 304, so a refresh only downloads the pages that actually moved. Anything the
// cache had never seen — pages a grown list added — is walked from the end.
func (c *Client) repoPages(ctx context.Context, route string, query url.Values, cached []RepoPage) ([]RepoPage, error) {
	first := c.endpoint(route, query)
	if len(cached) > 0 && cached[0].URL != first {
		// The cache describes another query; its validators would be answered
		// with a body anyway, or worse, with a 304 for a different ordering.
		cached = nil
	}
	pages := cached
	if len(pages) > 0 {
		revalidated, err := c.revalidateRepoPages(ctx, pages)
		if err != nil {
			return nil, err
		}
		pages = revalidated
	}

	seen := make(map[string]struct{}, len(pages))
	endpoint := first
	for _, page := range pages {
		seen[page.URL] = struct{}{}
	}
	if len(pages) > 0 {
		endpoint = pages[len(pages)-1].Next
	}
	for endpoint != "" {
		if _, repeat := seen[endpoint]; repeat {
			// A repeated link would be fetched forever; stop with what we have.
			break
		}
		seen[endpoint] = struct{}{}
		current, err := c.getIfNoneMatch(ctx, endpoint, "")
		if err != nil {
			return nil, err
		}
		page, err := c.pageFromFetch(endpoint, RepoPage{}, current)
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
		endpoint = page.Next
	}

	// A list that shrank leaves empty pages behind; dropping them keeps the
	// cache from asking about pages that no longer exist on every refresh.
	for len(pages) > 0 && len(pages[len(pages)-1].Repos) == 0 {
		pages = pages[:len(pages)-1]
	}
	return pages, nil
}

// revalidateRepoPages asks about every known page at once, which is what makes a
// refresh feel like one round trip instead of one per page.
func (c *Client) revalidateRepoPages(ctx context.Context, cached []RepoPage) ([]RepoPage, error) {
	pages := make([]RepoPage, len(cached))
	errs := make([]error, len(cached))
	slots := make(chan struct{}, repoPageWorkers)
	var wg sync.WaitGroup
	for index, before := range cached {
		wg.Add(1)
		slots <- struct{}{}
		go func(index int, before RepoPage) {
			defer wg.Done()
			defer func() { <-slots }()
			current, err := c.getIfNoneMatch(ctx, before.URL, before.ETag)
			if err != nil {
				errs[index] = err
				return
			}
			if pages[index], err = c.pageFromFetch(before.URL, before, current); err != nil {
				errs[index] = err
			}
		}(index, before)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return pages, nil
}

// pageFromFetch turns one response into a RepoPage, reusing the cached items and
// the link they pointed at when the server said the page had not changed.
func (c *Client) pageFromFetch(endpoint string, before RepoPage, current page) (RepoPage, error) {
	if current.notModified {
		next, err := c.nextEndpoint(endpoint, before.Next)
		if err != nil {
			return RepoPage{}, err
		}
		return RepoPage{URL: endpoint, ETag: current.etag, Next: next, Repos: before.Repos}, nil
	}
	var payloads []repoPayload
	if err := json.Unmarshal(current.body, &payloads); err != nil {
		return RepoPage{}, fmt.Errorf("github: GET %s: decode response: %w", endpoint, err)
	}
	repos := make([]Repo, 0, len(payloads))
	for _, payload := range payloads {
		repos = append(repos, payload.repo())
	}
	next, err := c.nextEndpoint(endpoint, current.next)
	if err != nil {
		return RepoPage{}, err
	}
	return RepoPage{URL: endpoint, ETag: current.etag, Next: next, Repos: repos}, nil
}
