package github

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEmptyFileContentsRemainAvailable(t *testing.T) {
	file, err := (contentPayload{Type: "file", Size: 0, Encoding: "base64"}).file()
	if err != nil || file.Content == nil || len(file.Content) != 0 {
		t.Fatalf("empty file: %+v %v", file, err)
	}
	file, err = (contentPayload{Type: "file", Size: 2 << 20, Encoding: "none"}).file()
	if err != nil || file.Content != nil {
		t.Fatalf("unavailable file: %+v %v", file, err)
	}
}

func TestDownloadFileRawBytesAndErrors(t *testing.T) {
	for _, status := range []int{200, 403} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Accept") != "application/vnd.github.raw+json" || r.Header.Get("Authorization") != "Bearer test-token" {
					t.Errorf("raw headers: %v", r.Header)
				}
				if r.URL.EscapedPath() != "/repos/o/r/contents/a%20b.bin" || r.URL.Query().Get("ref") != "feature/a" {
					t.Errorf("raw path: %s", r.URL)
				}
				w.WriteHeader(status)
				if status == 200 {
					w.Write([]byte{0, 1, 255})
				} else {
					w.Write([]byte(`{"message":"Forbidden"}`))
				}
			}))
			defer server.Close()
			data, err := newTestClient(t, server).DownloadFile(context.Background(), "o", "r", "a b.bin", "feature/a")
			if status == 200 {
				if err != nil || !bytes.Equal(data, []byte{0, 1, 255}) {
					t.Fatalf("raw bytes: %v %v", data, err)
				}
			} else if err == nil {
				t.Fatal("HTTP error was saved as file contents")
			}
		})
	}
}

func TestDownloadRedirectDoesNotForwardToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/download" {
			if r.Header.Get("Authorization") != "" {
				t.Error("redirect forwarded token")
			}
			w.Write([]byte("raw"))
			return
		}
		http.Redirect(w, r, "/download", http.StatusFound)
	}))
	defer server.Close()
	data, err := newTestClient(t, server).DownloadFile(context.Background(), "o", "r", "file", "main")
	if err != nil || string(data) != "raw" {
		t.Fatalf("redirect: %q %v", data, err)
	}
}

func contentServer(t *testing.T, routes map[string]string) *Client {
	t.Helper()
	mux := http.NewServeMux()
	for route, body := range routes {
		body := body
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return NewClient("token").WithBaseURL(server.URL)
}

func TestListDirectory(t *testing.T) {
	client := contentServer(t, map[string]string{
		"/repos/o/r/contents/src": `[
			{"name":"main.go","path":"src/main.go","type":"file","size":120},
			{"name":"nested dir","path":"src/nested dir","type":"dir","size":0}
		]`,
	})
	entries, err := client.List(context.Background(), "o", "r", "src", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want 2", entries)
	}
	if entries[0].Name != "main.go" || entries[0].Type != "file" || entries[0].Size != 120 {
		t.Errorf("first entry = %+v", entries[0])
	}
	if entries[1].Path != "src/nested dir" || entries[1].Type != "dir" {
		t.Errorf("second entry = %+v", entries[1])
	}
}

func TestFileDecodesBase64(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("hello\nworld\n"))
	client := contentServer(t, map[string]string{
		"/repos/o/r/contents/README.md": `{"name":"README.md","path":"README.md","type":"file","size":12,"encoding":"base64","content":"` + encoded + `"}`,
	})
	file, err := client.File(context.Background(), "o", "r", "README.md", "main")
	if err != nil {
		t.Fatal(err)
	}
	if string(file.Content) != "hello\nworld\n" {
		t.Errorf("content = %q", file.Content)
	}
}

func TestReadmeMissing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	t.Cleanup(server.Close)
	_, err := NewClient("t").WithBaseURL(server.URL).Readme(context.Background(), "o", "r", "")
	if !IsNotFound(err) {
		t.Fatalf("err = %v, want a 404", err)
	}
}

// TestContentsPathEscaping keeps names with spaces or '#' addressable.
func TestContentsPathEscaping(t *testing.T) {
	got := contentsRoute("o", "r", "docs/a b#c.md")
	want := "/repos/o/r/contents/docs/a%20b%23c.md"
	if got != want {
		t.Errorf("contentsRoute() = %q, want %q", got, want)
	}
}
