package github

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"sync"
	"testing"
)

// pageFixture is one page of a list endpoint: what it returns, the validator it
// issues and the next page it advertises.
type pageFixture struct {
	body string
	etag string
	next string
}

// fixturePages serves pages keyed by their "page" query parameter, honouring
// If-None-Match: a matching validator answers 304, which is what lets the tests
// prove a page was revalidated instead of downloaded.
func fixturePages(pages map[int]pageFixture) (http.HandlerFunc, func() int) {
	var (
		mu          sync.Mutex
		notModified int
	)
	return func(w http.ResponseWriter, r *http.Request) {
			index, err := strconv.Atoi(r.URL.Query().Get("page"))
			if err != nil {
				index = 1
			}
			fixture, ok := pages[index]
			if !ok {
				http.NotFound(w, r)
				return
			}
			if match := r.Header.Get("If-None-Match"); match != "" && match == fixture.etag {
				mu.Lock()
				notModified++
				mu.Unlock()
				w.Header().Set("ETag", fixture.etag)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", fixture.etag)
			if fixture.next != "" {
				w.Header().Set("Link", "<"+fixture.next+`>; rel="next"`)
			}
			_, _ = io.WriteString(w, fixture.body)
		}, func() int {
			mu.Lock()
			defer mu.Unlock()
			return notModified
		}
}

func repoJSON(names ...string) string {
	body := "["
	for index, name := range names {
		if index > 0 {
			body += ","
		}
		body += `{"full_name":"octo/` + name + `","owner":{"login":"octo"},"name":"` + name + `"}`
	}
	return body + "]"
}

func repoNames(repos []Repo) []string {
	names := make([]string, 0, len(repos))
	for _, repo := range repos {
		names = append(names, repo.Name)
	}
	return names
}

// TestRepoPagesRevalidatesUnchangedPages reads a two-page list twice: the second
// read must send each page's validator and take the 304 without a body, which is
// the whole point of the cache — a refresh that changes nothing costs no quota
// and downloads no repositories.
func TestRepoPagesRevalidatesUnchangedPages(t *testing.T) {
	handler, notModified := fixturePages(map[int]pageFixture{
		1: {body: repoJSON("one", "two"), etag: `"page-1"`, next: "?page=2"},
		2: {body: repoJSON("three"), etag: `"page-2"`},
	})
	server := newRecordedServer(t, handler)
	client := newTestClient(t, server.Server)

	first, err := client.StarredPages(context.Background(), nil)
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if got, want := repoNames(FlattenPages(first)), []string{"one", "two", "three"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first read repos = %v, want %v", got, want)
	}
	if first[0].ETag != `"page-1"` || first[1].ETag != `"page-2"` {
		t.Fatalf("etags = %q, %q; want the ones the server issued", first[0].ETag, first[1].ETag)
	}
	if want := server.URL + "/user/starred?page=2"; first[0].Next != want {
		t.Fatalf("next = %q, want %q", first[0].Next, want)
	}

	second, err := client.StarredPages(context.Background(), first)
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if got := notModified(); got != 2 {
		t.Fatalf("304 responses = %d, want 2 (both pages revalidated, none downloaded)", got)
	}
	if len(server.requested()) != 4 {
		t.Fatalf("requests = %v, want two per read", server.requested())
	}
	if !reflect.DeepEqual(second, first) {
		t.Fatalf("second read = %+v, want the cached pages unchanged", second)
	}
}

// TestRepoPagesDownloadsOnlyChangedPage keeps the first page from the cache and
// replaces the second one, proving the walk mixes revalidated and fresh pages
// instead of giving up on the cache when one page moves.
func TestRepoPagesDownloadsOnlyChangedPage(t *testing.T) {
	pages := map[int]pageFixture{
		1: {body: repoJSON("one"), etag: `"page-1"`, next: "?page=2"},
		2: {body: repoJSON("two", "three"), etag: `"page-2"`},
	}
	handler, notModified := fixturePages(pages)
	server := newRecordedServer(t, handler)
	client := newTestClient(t, server.Server)

	first, err := client.StarredPages(context.Background(), nil)
	if err != nil {
		t.Fatalf("first read: %v", err)
	}

	// Someone unstarred a repository on the second page.
	pages[2] = pageFixture{body: repoJSON("three"), etag: `"page-2-new"`}
	second, err := client.StarredPages(context.Background(), first)
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if got, want := repoNames(FlattenPages(second)), []string{"one", "three"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("repos = %v, want %v", got, want)
	}
	if got := notModified(); got != 1 {
		t.Fatalf("304 responses = %d, want 1 (only the unchanged page)", got)
	}
	if second[1].ETag != `"page-2-new"` {
		t.Fatalf("second page etag = %q, want the new one", second[1].ETag)
	}
}

// TestRepoPagesStopsOnRepeatedLink guards the walk against a server that keeps
// advertising the page it just served: following it would fetch forever.
func TestRepoPagesStopsOnRepeatedLink(t *testing.T) {
	server := newRecordedServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"same"`)
		w.Header().Set("Link", `<`+r.URL.RequestURI()+`>; rel="next"`)
		_, _ = io.WriteString(w, repoJSON("one"))
	})
	pages, err := newTestClient(t, server.Server).StarredPages(context.Background(), nil)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(pages) != 1 {
		t.Fatalf("pages = %d, want 1", len(pages))
	}
	if got := len(server.requested()); got != 1 {
		t.Fatalf("requests = %d, want the repeated link to be followed no further", got)
	}
}

// TestFlattenPagesIsNeverNil keeps the sidebar's range loops free of guards.
func TestFlattenPagesIsNeverNil(t *testing.T) {
	if repos := FlattenPages(nil); repos == nil || len(repos) != 0 {
		t.Fatalf("FlattenPages(nil) = %v, want an empty, non-nil slice", repos)
	}
}
