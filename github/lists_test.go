package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

type graphTestRequest struct {
	Query     string
	Variables map[string]any
}

func graphTestClient(t *testing.T, handle func(graphTestRequest) string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("wrong GraphQL request: %s %s", r.Method, r.URL.Path)
		}
		var request graphTestRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, handle(request))
	}))
	t.Cleanup(server.Close)
	return newTestClient(t, server)
}

func TestListsReadEveryPageAndRepository(t *testing.T) {
	client := graphTestClient(t, func(r graphTestRequest) string {
		if strings.HasPrefix(r.Query, "query UserLists") {
			if r.Variables["after"] == nil {
				return `{"data":{"viewer":{"lists":{"nodes":[{"id":"L1","name":"Tools","isPrivate":true}],"pageInfo":{"hasNextPage":true,"endCursor":"next-list"}}}}}`
			}
			if r.Variables["after"] != "next-list" {
				t.Errorf("list cursor: %v", r.Variables)
			}
			return `{"data":{"viewer":{"lists":{"nodes":[{"id":"L2","name":"Empty"}],"pageInfo":{"hasNextPage":false}}}}}`
		}
		if r.Variables["id"] == "L2" {
			return `{"data":{"node":{"id":"L2","items":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`
		}
		if r.Variables["after"] == nil {
			return `{"data":{"node":{"id":"L1","items":{"nodes":[{"id":"R1","name":"one","nameWithOwner":"o/one","owner":{"login":"o"},"url":"https://github.com/o/one"}],"pageInfo":{"hasNextPage":true,"endCursor":"next-repo"}}}}}`
		}
		if r.Variables["after"] != "next-repo" {
			t.Errorf("repository cursor: %v", r.Variables)
		}
		return `{"data":{"node":{"id":"L1","items":{"nodes":[{"id":"R2","name":"two","nameWithOwner":"o/two"}],"pageInfo":{"hasNextPage":false}}}}}`
	})
	lists, err := client.UserLists(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(lists) != 2 || !lists[0].IsPrivate || len(lists[0].Repos) != 2 || len(lists[1].Repos) != 0 {
		t.Fatalf("lists: %+v", lists)
	}
	if lists[0].Repos[0].CloneURL != "https://github.com/o/one.git" {
		t.Fatalf("repo mapping: %+v", lists[0].Repos[0])
	}
}

func TestListAssignmentPreservesExistingLists(t *testing.T) {
	mutations := 0
	client := graphTestClient(t, func(r graphTestRequest) string {
		switch {
		case strings.HasPrefix(r.Query, "query UserLists"):
			return `{"data":{"viewer":{"lists":{"nodes":[{"id":"old","name":"Existing"},{"id":"new","name":"New"}],"pageInfo":{}}}}}`
		case strings.HasPrefix(r.Query, "query ListRepositories"):
			if r.Variables["id"] == "old" {
				return `{"data":{"node":{"id":"old","items":{"nodes":[{"id":"R","nameWithOwner":"o/r"}],"pageInfo":{}}}}}`
			}
			return `{"data":{"node":{"id":"new","items":{"nodes":[],"pageInfo":{}}}}}`
		case strings.HasPrefix(r.Query, "mutation AddToLists"):
			mutations++
			if !reflect.DeepEqual(r.Variables["lists"], []any{"old", "new"}) {
				t.Errorf("existing membership dropped: %v", r.Variables)
			}
			return `{"data":{"updateUserListsForItem":{"item":{"id":"R"},"lists":[{"id":"old"},{"id":"new"}]}}}`
		}
		t.Errorf("unexpected query %s", r.Query)
		return `{"errors":[{"message":"unexpected"}]}`
	})
	lists, err := client.AddToLists(context.Background(), Repo{NodeID: "R", FullName: "o/r"}, []string{"new"})
	if err != nil {
		t.Fatal(err)
	}
	if mutations != 1 || len(lists) != 2 || len(lists[1].Repos) != 1 {
		t.Fatalf("assignment: %d %+v", mutations, lists)
	}
	if _, err = client.AddToLists(context.Background(), Repo{NodeID: "R"}, []string{"deleted"}); err == nil {
		t.Fatal("deleted List was silently submitted")
	}
	if mutations != 1 {
		t.Fatal("invalid list changed membership")
	}
}

func TestRepositoryLookupAndStar(t *testing.T) {
	client := graphTestClient(t, func(r graphTestRequest) string {
		if strings.HasPrefix(r.Query, "query Repository") {
			if r.Variables["owner"] != "o" || r.Variables["name"] != "r" {
				t.Errorf("repo variables: %v", r.Variables)
			}
			return `{"data":{"repository":{"id":"R","name":"r","nameWithOwner":"o/r","owner":{"login":"o"},"primaryLanguage":{"name":"Go"},"defaultBranchRef":{"name":"main"},"url":"https://github.com/o/r","viewerHasStarred":false}}}`
		}
		if r.Variables["id"] != "R" {
			t.Errorf("star ID: %v", r.Variables)
		}
		return `{"data":{"addStar":{"starrable":{"id":"R","viewerHasStarred":true,"stargazerCount":8}}}}`
	})
	repo, err := client.AddStar(context.Background(), Repo{Owner: "o", Name: "r"})
	if err != nil || !repo.ViewerHasStarred || repo.Stars != 8 || repo.Language != "Go" {
		t.Fatalf("star: %+v %v", repo, err)
	}
}

func TestCreateListSendsExplicitPrivacy(t *testing.T) {
	client := graphTestClient(t, func(r graphTestRequest) string {
		if r.Variables["name"] != "Tools" || r.Variables["description"] != "My tools" || r.Variables["private"] != true {
			t.Errorf("create variables: %v", r.Variables)
		}
		return `{"data":{"createUserList":{"list":{"id":"L","name":"Tools","isPrivate":true}}}}`
	})
	list, err := client.CreateList(context.Background(), " Tools ", "My tools", true)
	if err != nil || list.ID != "L" || !list.IsPrivate {
		t.Fatalf("create: %+v %v", list, err)
	}
}

func TestGraphQLErrorsAndBadPaginationAreNotSuccess(t *testing.T) {
	for _, body := range []string{`{"data":{"viewer":{"lists":{"nodes":[]}}},"errors":[{"message":"Resource not accessible by token"}]}`, `{"data":null}`, `{"data":{"viewer":{"lists":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":""}}}}}`, `{"data":{"viewer":{"lists":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"repeat"}}}}}`} {
		client := graphTestClient(t, func(graphTestRequest) string { return body })
		if _, err := client.UserLists(context.Background()); err == nil {
			t.Errorf("accepted incomplete GraphQL response: %s", body)
		}
	}
}

func TestParseRepositoryAddress(t *testing.T) {
	for _, value := range []string{"https://github.com/o/r", "github.com/o/r.git", "https://github.com/o/r/tree/main/docs?tab=readme#usage", "git@github.com:o/r.git"} {
		owner, name, address, err := ParseRepositoryAddress(value)
		if err != nil || !address || owner != "o" || name != "r" {
			t.Errorf("%q => %s/%s %v %v", value, owner, name, address, err)
		}
	}
	for _, value := range []string{"https://github.com/o", "https://evil.example/o/r", "https://github.com.evil.example/o/r", "https://secret@github.com/o/r", "https://github.com/o/.."} {
		if _, _, address, err := ParseRepositoryAddress(value); !address || err == nil {
			t.Errorf("invalid address accepted: %s", value)
		}
	}
	if _, _, address, _ := ParseRepositoryAddress("native Go"); address {
		t.Fatal("plain text treated as URL")
	}
}
