package githubauth

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zalando/go-keyring"
)

// KeyringService is the OS keychain service the app stores GitHub tokens under.
const KeyringService = "mygit.workflows"

// Account is the keychain account name for a platform/host pair, e.g.
// "github|github.com". It must match the name the workflows panel stores under.
func Account(platform, host string) string {
	return platform + "|" + host
}

// StoredToken reads the token saved under Account. An absent entry is not an
// error: the caller treats an empty token as "nothing configured yet".
func StoredToken(platform, host string) (string, error) {
	token, err := keyring.Get(KeyringService, Account(platform, host))
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("githubauth: could not read the saved token: %w", err)
	}
	return strings.TrimSpace(token), nil
}

// SaveToken writes the token to the keychain. The trimmed token is stored, so a
// token pasted with a trailing newline still compares equal on read.
func SaveToken(platform, host, token string) error {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return errors.New("githubauth: refusing to save an empty token")
	}
	if err := keyring.Set(KeyringService, Account(platform, host), trimmed); err != nil {
		return fmt.Errorf("githubauth: could not save the token: %w", err)
	}
	return nil
}

// DeleteToken removes the keychain entry. Deleting an entry that is already
// gone is a success, so the caller can offer a plain "disconnect".
func DeleteToken(platform, host string) error {
	if err := keyring.Delete(KeyringService, Account(platform, host)); err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("githubauth: could not delete the saved token: %w", err)
	}
	return nil
}
