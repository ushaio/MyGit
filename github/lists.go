package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

type UserList struct {
	ID          string
	Name        string
	Description string
	IsPrivate   bool
	Repos       []Repo
}

type graphPage struct {
	EndCursor   string
	HasNextPage bool
}

type graphRepository struct {
	ID, Name, NameWithOwner, Description, URL, SSHURL string
	Owner                                             struct{ Login string }
	PrimaryLanguage                                   *struct{ Name string }
	DefaultBranchRef                                  *struct{ Name string }
	StargazerCount, ForkCount                         int
	IsPrivate, IsArchived, IsFork, ViewerHasStarred   bool
	UpdatedAt                                         time.Time
	PushedAt                                          *time.Time
}

const graphRepoFields = `id name nameWithOwner description url sshUrl owner { login } primaryLanguage { name } defaultBranchRef { name } stargazerCount forkCount isPrivate isArchived isFork viewerHasStarred updatedAt pushedAt`

func (r graphRepository) repo() Repo {
	repo := Repo{NodeID: r.ID, Name: r.Name, FullName: r.NameWithOwner, Description: r.Description, HTMLURL: r.URL, CloneURL: r.URL + ".git", SSHURL: r.SSHURL, Owner: r.Owner.Login, Stars: r.StargazerCount, Forks: r.ForkCount, Private: r.IsPrivate, Archived: r.IsArchived, Fork: r.IsFork, ViewerHasStarred: r.ViewerHasStarred, UpdatedAt: r.UpdatedAt}
	if r.PrimaryLanguage != nil {
		repo.Language = r.PrimaryLanguage.Name
	}
	if r.DefaultBranchRef != nil {
		repo.DefaultBranch = r.DefaultBranchRef.Name
	}
	if r.PushedAt != nil {
		repo.PushedAt = *r.PushedAt
	}
	return repo
}

func (c *Client) graphql(ctx context.Context, query string, variables any, out any) error {
	ctx, cancel := withTimeout(ctx)
	defer cancel()
	body, err := json.Marshal(struct {
		Query     string `json:"query"`
		Variables any    `json:"variables"`
	}{query, variables})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("/graphql", nil), bytes.NewReader(body))
	if err != nil {
		return err
	}
	c.setHeaders(request)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.doer().Do(request)
	if err != nil {
		return fmt.Errorf("github: GraphQL request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return errorFor(request, response)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxPageBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxPageBytes {
		return errors.New("github: GraphQL response too large")
	}
	var envelope struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	if err = json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("github: decode GraphQL response: %w", err)
	}
	if len(envelope.Errors) > 0 {
		messages := make([]string, 0, len(envelope.Errors))
		for _, problem := range envelope.Errors {
			messages = append(messages, problem.Message)
		}
		return fmt.Errorf("github: %s", strings.Join(messages, "; "))
	}
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return errors.New("github: GraphQL returned no data")
	}
	return json.Unmarshal(envelope.Data, out)
}

func advanceGraphPage(page graphPage, seen map[string]bool) (*string, error) {
	if !page.HasNextPage {
		return nil, nil
	}
	if page.EndCursor == "" || seen[page.EndCursor] {
		return nil, errors.New("github: invalid GraphQL pagination cursor")
	}
	seen[page.EndCursor] = true
	return &page.EndCursor, nil
}

func (c *Client) Repository(ctx context.Context, owner, name string) (Repo, error) {
	var result struct{ Repository *graphRepository }
	err := c.graphql(ctx, `query Repository($owner:String!,$name:String!){repository(owner:$owner,name:$name){`+graphRepoFields+`}}`, map[string]any{"owner": owner, "name": name}, &result)
	if err != nil {
		return Repo{}, err
	}
	if result.Repository == nil || result.Repository.ID == "" {
		return Repo{}, errors.New("github: repository not found or token cannot access it")
	}
	return result.Repository.repo(), nil
}

func (c *Client) UserLists(ctx context.Context) ([]UserList, error) {
	lists := []UserList{}
	var after *string
	seen := map[string]bool{}
	for {
		var result struct {
			Viewer *struct {
				Lists struct {
					Nodes    []UserList
					PageInfo graphPage
				}
			}
		}
		if err := c.graphql(ctx, `query UserLists($after:String){viewer{lists(first:100,after:$after){nodes{id name description isPrivate} pageInfo{endCursor hasNextPage}}}}`, map[string]any{"after": after}, &result); err != nil {
			return nil, err
		}
		if result.Viewer == nil {
			return nil, errors.New("github: missing authenticated user")
		}
		lists = append(lists, result.Viewer.Lists.Nodes...)
		var err error
		after, err = advanceGraphPage(result.Viewer.Lists.PageInfo, seen)
		if err != nil {
			return nil, err
		}
		if after == nil {
			break
		}
	}
	errorsByList := make([]error, len(lists))
	var workers sync.WaitGroup
	slots := make(chan struct{}, repoPageWorkers)
	for i := range lists {
		slots <- struct{}{}
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			defer func() { <-slots }()
			lists[index].Repos, errorsByList[index] = c.ListRepositories(ctx, lists[index].ID)
		}(i)
	}
	workers.Wait()
	for _, err := range errorsByList {
		if err != nil {
			return nil, err
		}
	}
	return lists, nil
}

func (c *Client) ListRepositories(ctx context.Context, id string) ([]Repo, error) {
	repos := []Repo{}
	var after *string
	seen := map[string]bool{}
	for {
		var result struct {
			Node *struct {
				ID    string
				Items struct {
					Nodes    []graphRepository
					PageInfo graphPage
				}
			}
		}
		query := `query ListRepositories($id:ID!,$after:String){node(id:$id){... on UserList{id items(first:100,after:$after){nodes{... on Repository{` + graphRepoFields + `}} pageInfo{endCursor hasNextPage}}}}}`
		if err := c.graphql(ctx, query, map[string]any{"id": id, "after": after}, &result); err != nil {
			return nil, err
		}
		if result.Node == nil || result.Node.ID != id {
			return nil, errors.New("github: list not found or token cannot access it")
		}
		for _, repo := range result.Node.Items.Nodes {
			if repo.ID != "" {
				repos = append(repos, repo.repo())
			}
		}
		var err error
		after, err = advanceGraphPage(result.Node.Items.PageInfo, seen)
		if err != nil {
			return nil, err
		}
		if after == nil {
			return repos, nil
		}
	}
}

func (c *Client) AddStar(ctx context.Context, repo Repo) (Repo, error) {
	if repo.NodeID == "" {
		var err error
		repo, err = c.Repository(ctx, repo.Owner, repo.Name)
		if err != nil {
			return Repo{}, err
		}
	}
	var result struct {
		AddStar *struct {
			Starrable *struct {
				ID               string
				ViewerHasStarred bool
				StargazerCount   int
			}
		}
	}
	if err := c.graphql(ctx, `mutation AddStar($id:ID!){addStar(input:{starrableId:$id}){starrable{id viewerHasStarred stargazerCount}}}`, map[string]any{"id": repo.NodeID}, &result); err != nil {
		return Repo{}, err
	}
	if result.AddStar == nil || result.AddStar.Starrable == nil || result.AddStar.Starrable.ID != repo.NodeID || !result.AddStar.Starrable.ViewerHasStarred {
		return Repo{}, errors.New("github: star was not confirmed")
	}
	repo.ViewerHasStarred = true
	repo.Stars = result.AddStar.Starrable.StargazerCount
	return repo, nil
}

func (c *Client) CreateList(ctx context.Context, name, description string, private bool) (UserList, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return UserList{}, errors.New("github: list name is required")
	}
	var result struct{ CreateUserList *struct{ List *UserList } }
	if err := c.graphql(ctx, `mutation CreateList($name:String!,$description:String!,$private:Boolean!){createUserList(input:{name:$name,description:$description,isPrivate:$private}){list{id name description isPrivate}}}`, map[string]any{"name": name, "description": description, "private": private}, &result); err != nil {
		return UserList{}, err
	}
	if result.CreateUserList == nil || result.CreateUserList.List == nil || result.CreateUserList.List.ID == "" {
		return UserList{}, errors.New("github: list creation was not confirmed")
	}
	return *result.CreateUserList.List, nil
}

func (c *Client) AddToLists(ctx context.Context, repo Repo, requested []string) ([]UserList, error) {
	if len(requested) == 0 {
		return nil, errors.New("github: select at least one list")
	}
	if repo.NodeID == "" {
		var err error
		repo, err = c.Repository(ctx, repo.Owner, repo.Name)
		if err != nil {
			return nil, err
		}
	}
	lists, err := c.UserLists(ctx)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	valid := map[string]bool{}
	for _, list := range lists {
		valid[list.ID] = true
		belongs := slices.ContainsFunc(list.Repos, func(item Repo) bool { return item.NodeID == repo.NodeID })
		if belongs || slices.Contains(requested, list.ID) {
			ids = append(ids, list.ID)
		}
	}
	for _, id := range requested {
		if !valid[id] {
			return nil, errors.New("github: selected list is no longer available; refresh and try again")
		}
	}
	var result struct {
		UpdateUserListsForItem *struct {
			Item  *struct{ ID string }
			Lists []UserList
		}
	}
	query := `mutation AddToLists($id:ID!,$lists:[ID!]!){updateUserListsForItem(input:{itemId:$id,listIds:$lists}){item{... on Repository{id}} lists{id name description isPrivate}}}`
	if err = c.graphql(ctx, query, map[string]any{"id": repo.NodeID, "lists": ids}, &result); err != nil {
		return nil, err
	}
	if result.UpdateUserListsForItem == nil || result.UpdateUserListsForItem.Item == nil || result.UpdateUserListsForItem.Item.ID != repo.NodeID {
		return nil, errors.New("github: list assignment was not confirmed")
	}
	for _, id := range ids {
		if !slices.ContainsFunc(result.UpdateUserListsForItem.Lists, func(l UserList) bool { return l.ID == id }) {
			return nil, errors.New("github: list assignment response is incomplete")
		}
	}
	for i := range lists {
		if slices.Contains(ids, lists[i].ID) && !slices.ContainsFunc(lists[i].Repos, func(r Repo) bool { return r.NodeID == repo.NodeID }) {
			lists[i].Repos = append(lists[i].Repos, repo)
		}
	}
	return lists, nil
}

func ParseRepositoryAddress(value string) (owner, name string, address bool, err error) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "git@github.com:") {
		value = "https://github.com/" + strings.TrimPrefix(value, "git@github.com:")
	}
	if strings.HasPrefix(value, "github.com/") || strings.HasPrefix(value, "www.github.com/") {
		value = "https://" + value
	}
	if !strings.Contains(value, "://") {
		return "", "", false, nil
	}
	u, parseErr := url.Parse(value)
	if parseErr != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || (u.Host != "github.com" && u.Host != "www.github.com") {
		return "", "", true, errors.New("请输入 github.com 的仓库地址")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return "", "", true, errors.New("仓库地址需要包含 owner/repo")
	}
	owner, name = parts[0], strings.TrimSuffix(parts[1], ".git")
	for _, part := range []string{owner, name} {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, " \\\n\t") {
			return "", "", true, errors.New("GitHub 仓库地址无效")
		}
	}
	return owner, name, true, nil
}
