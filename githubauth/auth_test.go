package githubauth

import (
	"errors"
	"github.com/zalando/go-keyring"
	"testing"
)

func TestAccount(t *testing.T) {
	cases := []struct {
		platform, host, want string
	}{
		{"github", "github.com", "github|github.com"},
		{"gitee", "gitee.com", "gitee|gitee.com"},
		{"github", "github.example.com", "github|github.example.com"},
	}
	for _, testCase := range cases {
		if got := Account(testCase.platform, testCase.host); got != testCase.want {
			t.Errorf("Account(%q, %q) = %q, want %q", testCase.platform, testCase.host, got, testCase.want)
		}
	}
}

func TestStoredTokenLifecycle(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	if token, err := StoredToken("github", "github.com"); err != nil || token != "" {
		t.Fatalf("missing token: %q, %v", token, err)
	}
	if err := SaveToken("github", "github.com", "  personal-token\n"); err != nil {
		t.Fatal(err)
	}
	if token, err := StoredToken("github", "github.com"); err != nil || token != "personal-token" {
		t.Fatalf("saved token: %q, %v", token, err)
	}
	if token, err := StoredToken("github", "other.example"); err != nil || token != "" {
		t.Fatalf("token leaked across hosts: %q, %v", token, err)
	}
	if err := SaveToken("github", "github.com", " \n"); err == nil {
		t.Fatal("blank token was accepted")
	}
	if err := DeleteToken("github", "github.com"); err != nil {
		t.Fatal(err)
	}
	if token, err := StoredToken("github", "github.com"); err != nil || token != "" {
		t.Fatalf("deleted token: %q, %v", token, err)
	}
}

func TestStoredTokenPropagatesKeyringError(t *testing.T) {
	problem := errors.New("keyring unavailable")
	keyring.MockInitWithError(problem)
	t.Cleanup(keyring.MockInit)
	if _, err := StoredToken("github", "github.com"); !errors.Is(err, problem) {
		t.Fatalf("read error: %v", err)
	}
	if err := SaveToken("github", "github.com", "token"); !errors.Is(err, problem) {
		t.Fatalf("save error: %v", err)
	}
	if err := DeleteToken("github", "github.com"); !errors.Is(err, problem) {
		t.Fatalf("delete error: %v", err)
	}
}
