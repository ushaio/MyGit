// Package github reads repositories and manages the authenticated user's stars
// and repository lists through GitHub's REST and GraphQL APIs.
package github

import "time"

// Repo is the repository data the browser renders. The wire type that decodes
// the REST object lives in repos.go, so this type can stay the app's vocabulary
// instead of mirroring GitHub's JSON shape.
type Repo struct {
	NodeID           string
	ViewerHasStarred bool
	FullName         string // "owner/name"
	Owner            string // owner.login
	Name             string
	Description      string
	Language         string
	HTMLURL          string
	CloneURL         string // https clone URL
	SSHURL           string
	DefaultBranch    string
	Stars            int // stargazers_count
	Forks            int // forks_count
	Issues           int // open_issues_count
	Private          bool
	Archived         bool
	Fork             bool
	UpdatedAt        time.Time
	PushedAt         time.Time
}

// Account is the user a token belongs to.
type Account struct {
	Login string
	Name  string
}
