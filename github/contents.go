package github

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Entry is one item in a repository directory.
type Entry struct {
	Name string
	Path string
	Type string // "file", "dir", "symlink" or "submodule"
	Size int
}

// File is a file's bytes at one revision. Content is nil when GitHub returned no
// body — a file above the contents API's one-megabyte limit, or a directory
// path — so the caller can say so instead of showing an empty file.
type File struct {
	Name    string
	Path    string
	Size    int
	Content []byte
}

// contentPayload mirrors the REST "contents" object, which is returned both for
// one file and, as an array, for a directory.
type contentPayload struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Type     string `json:"type"`
	Size     int    `json:"size"`
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

func (p contentPayload) entry() Entry {
	return Entry{Name: p.Name, Path: p.Path, Type: p.Type, Size: p.Size}
}

func (p contentPayload) file() (File, error) {
	file := File{Name: p.Name, Path: p.Path, Size: p.Size}
	if strings.TrimSpace(p.Content) == "" {
		if p.Type == "file" && p.Size == 0 && p.Encoding == "base64" {
			file.Content = []byte{}
		}
		return file, nil
	}
	if p.Encoding != "" && p.Encoding != "base64" {
		return File{}, fmt.Errorf("github: %s: unsupported content encoding %q", p.Path, p.Encoding)
	}
	// The API wraps base64 at 60 characters; the decoder skips the newlines.
	decoded, err := base64.StdEncoding.DecodeString(p.Content)
	if err != nil {
		return File{}, fmt.Errorf("github: %s: decode base64 content: %w", p.Path, err)
	}
	file.Content = decoded
	return file, nil
}

func (c *Client) DownloadFile(ctx context.Context, owner, repo, path, ref string) ([]byte, error) {
	ctx, cancel := withTimeout(ctx)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint(contentsRoute(owner, repo, path), contentsQuery(ref)), nil)
	if err != nil {
		return nil, err
	}
	c.setHeaders(request)
	request.Header.Set("Accept", "application/vnd.github.raw+json")
	client := *c.doer()
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("github: too many download redirects")
		}
		next.Header.Del("Authorization")
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errorFor(request, response)
	}
	const maxDownloadBytes = 100 << 20
	if response.ContentLength > maxDownloadBytes {
		return nil, errors.New("github: file exceeds the 100 MiB download limit")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxDownloadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownloadBytes {
		return nil, errors.New("github: file exceeds the 100 MiB download limit")
	}
	return data, nil
}

// contentsRoute builds /repos/{owner}/{repo}/contents[/path], escaping each path
// segment so names with spaces or '#' still address the right file.
func contentsRoute(owner, repo, path string) string {
	route := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/contents"
	if trimmed := strings.Trim(path, "/"); trimmed != "" {
		segments := strings.Split(trimmed, "/")
		for i, segment := range segments {
			segments[i] = url.PathEscape(segment)
		}
		route += "/" + strings.Join(segments, "/")
	}
	return route
}

// contentsQuery adds the optional revision.
func contentsQuery(ref string) url.Values {
	if strings.TrimSpace(ref) == "" {
		return nil
	}
	return url.Values{"ref": {ref}}
}

// List returns a directory's entries: subdirectories, files, symlinks and
// submodules, in GitHub's order.
func (c *Client) List(ctx context.Context, owner, repo, path, ref string) ([]Entry, error) {
	endpoint := c.endpoint(contentsRoute(owner, repo, path), contentsQuery(ref))
	current, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var payloads []contentPayload
	if err := json.Unmarshal(current.body, &payloads); err != nil {
		// A single object here means the path is a file, not a directory.
		return nil, fmt.Errorf("github: GET %s: not a directory: %w", endpoint, err)
	}
	entries := make([]Entry, 0, len(payloads))
	for _, payload := range payloads {
		entries = append(entries, payload.entry())
	}
	return entries, nil
}

// File reads one file's bytes.
func (c *Client) File(ctx context.Context, owner, repo, path, ref string) (File, error) {
	endpoint := c.endpoint(contentsRoute(owner, repo, path), contentsQuery(ref))
	current, err := c.get(ctx, endpoint)
	if err != nil {
		return File{}, err
	}
	var payload contentPayload
	if err := json.Unmarshal(current.body, &payload); err != nil {
		return File{}, fmt.Errorf("github: GET %s: decode response: %w", endpoint, err)
	}
	return payload.file()
}

// Readme reads the repository's README, whichever name and extension it uses.
func (c *Client) Readme(ctx context.Context, owner, repo, ref string) (File, error) {
	route := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/readme"
	endpoint := c.endpoint(route, contentsQuery(ref))
	current, err := c.get(ctx, endpoint)
	if err != nil {
		return File{}, err
	}
	var payload contentPayload
	if err := json.Unmarshal(current.body, &payload); err != nil {
		return File{}, fmt.Errorf("github: GET %s: decode response: %w", endpoint, err)
	}
	return payload.file()
}
