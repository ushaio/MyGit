package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// TreeEntry is one path in a repository's tree: a file (a blob), a directory (a
// tree) or a submodule (a commit).
type TreeEntry struct {
	Path string
	Type string
	Size int
}

// Tree lists the whole tree of a revision in one request. truncated reports a
// repository too large for the API to return in full, so the caller can say so
// rather than present a partial tree as complete.
func (c *Client) Tree(ctx context.Context, owner, repo, ref string) ([]TreeEntry, bool, error) {
	if ref == "" {
		ref = "HEAD"
	}
	route := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) +
		"/git/trees/" + url.PathEscape(ref)
	endpoint := c.endpoint(route, url.Values{"recursive": {"1"}})
	current, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, false, err
	}
	var payload struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Size int    `json:"size"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if err := json.Unmarshal(current.body, &payload); err != nil {
		return nil, false, fmt.Errorf("github: GET %s: decode response: %w", endpoint, err)
	}
	entries := make([]TreeEntry, 0, len(payload.Tree))
	for _, item := range payload.Tree {
		entries = append(entries, TreeEntry{Path: item.Path, Type: item.Type, Size: item.Size})
	}
	return entries, payload.Truncated, nil
}

// Branches lists a repository's branches by name, most recently pushed first is
// not guaranteed; GitHub returns them alphabetically.
func (c *Client) Branches(ctx context.Context, owner, repo string) ([]string, error) {
	route := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/branches"
	query := url.Values{"per_page": {strconv.Itoa(perPage)}}
	payloads, err := paginate[struct {
		Name string `json:"name"`
	}](ctx, c, c.endpoint(route, query))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(payloads))
	for _, payload := range payloads {
		if payload.Name != "" {
			names = append(names, payload.Name)
		}
	}
	return names, nil
}
