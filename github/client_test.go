package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// recordedServer is an httptest server that remembers every request URI, so a
// test can prove each page was fetched exactly once and in order.
type recordedServer struct {
	*httptest.Server

	mu       sync.Mutex
	requests []string
}

func newRecordedServer(t *testing.T, handler http.HandlerFunc) *recordedServer {
	t.Helper()
	recorder := &recordedServer{}
	recorder.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.mu.Lock()
		recorder.requests = append(recorder.requests, r.URL.RequestURI())
		recorder.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(recorder.Close)
	return recorder
}

// requested returns a copy of the URIs seen so far.
func (r *recordedServer) requested() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.requests...)
}

func newTestClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	return NewClient("test-token").WithBaseURL(server.URL)
}

// TestStarredFollowsLinkPagination walks three pages linked only by the Link
// header. A page counter implementation would pass the count check but could
// revisit a page; the exact request log catches that.
func TestStarredFollowsLinkPagination(t *testing.T) {
	pages := []string{
		`[{"full_name":"octo/one","name":"one","owner":{"login":"octo"},"stargazers_count":1}]`,
		`[{"full_name":"octo/two","name":"two","owner":{"login":"octo"},"stargazers_count":2}]`,
		`[{"full_name":"octo/three","name":"three","owner":{"login":"octo"},"stargazers_count":3}]`,
	}
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		index := 0
		if page := r.URL.Query().Get("page"); page != "" {
			parsed, err := strconv.Atoi(page)
			if err != nil {
				http.Error(w, "bad page", http.StatusBadRequest)
				return
			}
			index = parsed - 1
		}
		if index < 0 || index >= len(pages) {
			http.Error(w, fmt.Sprintf("page %d not served", index+1), http.StatusNotFound)
			return
		}
		if index+1 < len(pages) {
			// Building the link from the request keeps the handler free of
			// state shared with the test goroutine.
			next := fmt.Sprintf("http://%s/user/starred?per_page=100&page=%d", r.Host, index+2)
			last := fmt.Sprintf("http://%s/user/starred?per_page=100&page=%d", r.Host, len(pages))
			w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="next", <%s>; rel="last"`, next, last))
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, pages[index])
	})

	repos, err := newTestClient(t, recorder.Server).Starred(context.Background())
	if err != nil {
		t.Fatalf("Starred: %v", err)
	}

	wantRequests := []string{
		"/user/starred?direction=desc&per_page=100&sort=created",
		"/user/starred?per_page=100&page=2",
		"/user/starred?per_page=100&page=3",
	}
	if got := recorder.requested(); !slices.Equal(got, wantRequests) {
		t.Fatalf("requests = %q, want %q (each page exactly once, in order)", got, wantRequests)
	}

	wantNames := []string{"octo/one", "octo/two", "octo/three"}
	names := make([]string, 0, len(repos))
	for _, repo := range repos {
		names = append(names, repo.FullName)
	}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("repos = %q, want %q", names, wantNames)
	}
	if repos[1].Stars != 2 {
		t.Fatalf("repos[1].Stars = %d, want 2", repos[1].Stars)
	}
}

// TestOwnedQueryAndDecoding pins the filter the owned list asks for and checks
// that every REST field lands in the matching Repo field.
func TestOwnedQueryAndDecoding(t *testing.T) {
	const body = `[
		{
			"full_name": "octo/hello",
			"owner": {"login": "octo"},
			"name": "hello",
			"description": "greets people",
			"language": "Go",
			"html_url": "https://github.com/octo/hello",
			"clone_url": "https://github.com/octo/hello.git",
			"ssh_url": "git@github.com:octo/hello.git",
			"default_branch": "main",
			"stargazers_count": 12,
			"forks_count": 3,
			"open_issues_count": 4,
			"private": true,
			"archived": true,
			"fork": true,
			"updated_at": "2026-01-02T03:04:05Z",
			"pushed_at": "2026-01-03T04:05:06Z"
		},
		{"full_name": "octo/empty", "owner": {"login": "octo"}, "name": "empty", "pushed_at": null}
	]`
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	})

	repos, err := newTestClient(t, recorder.Server).Owned(context.Background())
	if err != nil {
		t.Fatalf("Owned: %v", err)
	}

	wantRequest := "/user/repos?affiliation=owner&direction=desc&per_page=100&sort=pushed"
	if got := recorder.requested(); !slices.Equal(got, []string{wantRequest}) {
		t.Fatalf("requests = %q, want [%q]", got, wantRequest)
	}
	if len(repos) != 2 {
		t.Fatalf("len(repos) = %d, want 2", len(repos))
	}

	got := repos[0]
	want := Repo{
		FullName:      "octo/hello",
		Owner:         "octo",
		Name:          "hello",
		Description:   "greets people",
		Language:      "Go",
		HTMLURL:       "https://github.com/octo/hello",
		CloneURL:      "https://github.com/octo/hello.git",
		SSHURL:        "git@github.com:octo/hello.git",
		DefaultBranch: "main",
		Stars:         12,
		Forks:         3,
		Issues:        4,
		Private:       true,
		Archived:      true,
		Fork:          true,
		UpdatedAt:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		PushedAt:      time.Date(2026, 1, 3, 4, 5, 6, 0, time.UTC),
	}
	if got != want {
		t.Fatalf("repos[0] = %+v, want %+v", got, want)
	}
	// GitHub sends pushed_at: null for a repository that was never pushed to.
	if !repos[1].PushedAt.IsZero() {
		t.Fatalf("repos[1].PushedAt = %v, want the zero time", repos[1].PushedAt)
	}
}

// TestRequestHeaders covers the headers GitHub needs to pin the API version and
// authenticate at all.
func TestRequestHeaders(t *testing.T) {
	want := map[string]string{
		"Authorization":        "Bearer test-token",
		"Accept":               "application/vnd.github+json",
		"X-GitHub-Api-Version": "2022-11-28",
		"User-Agent":           "MyGit",
	}
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		for key, value := range want {
			if got := r.Header.Get(key); got != value {
				t.Errorf("%s = %q, want %q", key, got, value)
			}
		}
		io.WriteString(w, `{"login":"octo","name":"Octo Cat"}`)
	})

	if _, err := newTestClient(t, recorder.Server).Account(context.Background()); err != nil {
		t.Fatalf("Account: %v", err)
	}
}

func TestAccountDecodes(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"login":" octo ","name":"Octo Cat"}`)
	})

	account, err := newTestClient(t, recorder.Server).Account(context.Background())
	if err != nil {
		t.Fatalf("Account: %v", err)
	}
	if account.Login != "octo" || account.Name != "Octo Cat" {
		t.Fatalf("account = %+v, want {octo Octo Cat}", account)
	}
	if got := recorder.requested(); !slices.Equal(got, []string{"/user"}) {
		t.Fatalf("requests = %q, want [/user]", got)
	}
}

func TestUnauthorized(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"message":"Bad credentials","documentation_url":"https://docs.github.com/rest"}`)
	})

	_, err := newTestClient(t, recorder.Server).Starred(context.Background())
	if err == nil {
		t.Fatal("Starred succeeded, want an error")
	}
	if !IsUnauthorized(err) {
		t.Fatalf("IsUnauthorized(%v) = false, want true", err)
	}
	if IsRateLimited(err) {
		t.Fatalf("IsRateLimited(%v) = true, want false", err)
	}
	for _, want := range []string{"github: GET", recorder.URL + "/user/starred", "401 Bad credentials"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

// TestRateLimitClassification proves a throttled 403 is distinguished from a
// permission 403, since only the former is worth retrying later.
func TestRateLimitClassification(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		headers map[string]string
		want    bool
	}{
		{
			name:    "exhausted quota",
			status:  http.StatusForbidden,
			headers: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1760000000"},
			want:    true,
		},
		{
			name:    "secondary limit with reset only",
			status:  http.StatusForbidden,
			headers: map[string]string{"RateLimit-Reset": "1760000000"},
			want:    true,
		},
		{
			name:    "too many requests",
			status:  http.StatusTooManyRequests,
			headers: map[string]string{"RateLimit-Reset": "1760000000"},
			want:    true,
		},
		{
			name:    "permission denied",
			status:  http.StatusForbidden,
			headers: map[string]string{"X-RateLimit-Remaining": "42"},
			want:    false,
		},
		{
			name:   "no proof at all",
			status: http.StatusForbidden,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
				for key, value := range testCase.headers {
					w.Header().Set(key, value)
				}
				w.WriteHeader(testCase.status)
				io.WriteString(w, `{"message":"forbidden"}`)
			})

			_, err := newTestClient(t, recorder.Server).Owned(context.Background())
			if err == nil {
				t.Fatal("Owned succeeded, want an error")
			}
			if got := IsRateLimited(err); got != testCase.want {
				t.Fatalf("IsRateLimited(%v) = %v, want %v", err, got, testCase.want)
			}
			if IsUnauthorized(err) {
				t.Fatalf("IsUnauthorized(%v) = true, want false", err)
			}
		})
	}
}

func TestMalformedJSONIsAnError(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"message":`)
	})

	if _, err := newTestClient(t, recorder.Server).Starred(context.Background()); err == nil {
		t.Fatal("Starred succeeded, want a decode error")
	} else if !strings.Contains(err.Error(), "decode response") {
		t.Fatalf("error = %v, want it to mention the decode failure", err)
	}
}

// TestOversizedPageIsRejected makes sure a body above the cap fails loudly:
// silently truncating it would produce a confusing JSON error or a short list.
func TestOversizedPageIsRejected(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.CopyN(w, strings.NewReader(strings.Repeat(" ", maxPageBytes+1)), maxPageBytes+1)
	})

	_, err := newTestClient(t, recorder.Server).Owned(context.Background())
	if err == nil {
		t.Fatal("Owned succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want it to mention the size limit", err)
	}
}

// TestRepeatedNextLinkStops protects the walk from a server that keeps
// advertising the same next page: without the guard the loop never ends.
func TestRepeatedNextLinkStops(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		// Advertise this very page again: a client that trusts the header
		// blindly would refetch it forever.
		w.Header().Set("Link", fmt.Sprintf(`<http://%s%s>; rel="next"`, r.Host, r.URL.RequestURI()))
		io.WriteString(w, `[{"full_name":"octo/only","owner":{"login":"octo"},"name":"only"}]`)
	})

	repos, err := newTestClient(t, recorder.Server).Owned(context.Background())
	if err != nil {
		t.Fatalf("Owned: %v", err)
	}
	if len(repos) != 1 {
		t.Fatalf("len(repos) = %d, want 1", len(repos))
	}
	if got := recorder.requested(); len(got) != 1 {
		t.Fatalf("requests = %q, want the repeated page fetched once", got)
	}
}

func TestEmptyListIsNotNil(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[]`)
	})

	repos, err := newTestClient(t, recorder.Server).Starred(context.Background())
	if err != nil {
		t.Fatalf("Starred: %v", err)
	}
	if repos == nil {
		t.Fatal("Starred returned a nil slice, want an empty one")
	}
	if len(repos) != 0 {
		t.Fatalf("len(repos) = %d, want 0", len(repos))
	}
}

func TestCallerDeadlineIsHonoured(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		io.WriteString(w, `[]`)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := newTestClient(t, recorder.Server).Starred(ctx)
	if err == nil {
		t.Fatal("Starred succeeded, want a deadline error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Starred took %v, want it to stop at the caller's deadline", elapsed)
	}
}

func TestWithBaseURLTrimsTrailingSlash(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"login":"octo"}`)
	})

	client := NewClient("test-token").WithBaseURL(recorder.URL + "/")
	if _, err := client.Account(context.Background()); err != nil {
		t.Fatalf("Account: %v", err)
	}
	if got := recorder.requested(); !slices.Equal(got, []string{"/user"}) {
		t.Fatalf("requests = %q, want [/user]", got)
	}
}

// TestNextLinkParsing covers the Link header shapes GitHub sends, including a
// URL that itself contains a comma and a rel that is not first in the entry.
func TestNextLinkParsing(t *testing.T) {
	cases := []struct {
		name   string
		header string
		want   string
	}{
		{
			name:   "simple next",
			header: `<https://api.github.com/user/starred?page=2>; rel="next"`,
			want:   "https://api.github.com/user/starred?page=2",
		},
		{
			name:   "comma inside url",
			header: `<https://api.github.com/repos/o/r?labels=a,b&page=2>; rel="next", <https://api.github.com/repos/o/r?labels=a,b&page=9>; rel="last"`,
			want:   "https://api.github.com/repos/o/r?labels=a,b&page=2",
		},
		{
			name:   "unquoted rel",
			header: `<https://api.github.com/user/repos?page=2>; rel=next`,
			want:   "https://api.github.com/user/repos?page=2",
		},
		{
			name:   "result first then next",
			header: `<https://api.github.com/a?page=1>; rel="prev", <https://api.github.com/a?page=3>; rel="next"`,
			want:   "https://api.github.com/a?page=3",
		},
		{
			name:   "extra parameters before rel",
			header: `<https://api.github.com/a?page=2>; type="application/json"; rel="next"`,
			want:   "https://api.github.com/a?page=2",
		},
		{
			name:   "several rel tokens",
			header: `<https://api.github.com/a?page=2>; rel="prev next"`,
			want:   "https://api.github.com/a?page=2",
		},
		{
			name:   "relative target",
			header: `</user/starred?page=2>; rel="next"`,
			want:   "/user/starred?page=2",
		},
		{
			name:   "last only",
			header: `<https://api.github.com/a?page=9>; rel="last"`,
			want:   "",
		},
		{
			name:   "empty header",
			header: "",
			want:   "",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := nextLink(testCase.header); got != testCase.want {
				t.Fatalf("nextLink(%q) = %q, want %q", testCase.header, got, testCase.want)
			}
		})
	}
}

// TestRelativeNextLinkResolves proves a relative Link target is resolved against
// the page that carried it rather than against the base URL's root.
func TestRelativeNextLinkResolves(t *testing.T) {
	recorder := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "" {
			w.Header().Set("Link", `</user/repos?affiliation=owner&page=2>; rel="next"`)
			io.WriteString(w, `[{"full_name":"octo/first"}]`)
			return
		}
		io.WriteString(w, `[{"full_name":"octo/second"}]`)
	})

	repos, err := newTestClient(t, recorder.Server).Owned(context.Background())
	if err != nil {
		t.Fatalf("Owned: %v", err)
	}
	if len(repos) != 2 || repos[0].FullName != "octo/first" || repos[1].FullName != "octo/second" {
		t.Fatalf("repos = %+v, want octo/first then octo/second", repos)
	}
}
