package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// readmeAssets caches the images a README refers to, decoded once per session and
// kept on disk so a reopened README does not download them again.
type readmeAssets struct {
	sources map[string]ui.ImageSource
	loading map[string]bool
	failed  map[string]bool
}

// maxImageBytes bounds one image download.
const maxImageBytes = 10 << 20

// readmeImage returns the decoded image for a README reference, starting its
// download on the first call and nil until it arrives.
func (s *settings) readmeImage(dest string) ui.ImageSource {
	if s.assets.sources == nil {
		s.assets.sources = make(map[string]ui.ImageSource)
		s.assets.loading = make(map[string]bool)
		s.assets.failed = make(map[string]bool)
	}
	address := s.readmeImageURL(dest)
	if address == "" {
		return nil
	}
	if source, ok := s.assets.sources[address]; ok {
		return source
	}
	if s.assets.failed[address] {
		return nil
	}
	if !s.assets.loading[address] {
		s.assets.loading[address] = true
		s.fetchReadmeImage(address)
	}
	return nil
}

// readmeImageURL resolves a README reference to a raw URL. Absolute URLs are
// used as they are; repository paths resolve against the README's folder, the
// way GitHub does.
func (s *settings) readmeImageURL(dest string) string {
	b := s.gh.browse
	dest = strings.TrimSpace(dest)
	if b == nil || dest == "" || strings.HasPrefix(dest, "data:") {
		return ""
	}
	u, err := url.Parse(dest)
	if err != nil || u.User != nil {
		return ""
	}
	if u.IsAbs() {
		if u.Scheme == "https" || u.Scheme == "http" {
			return u.String()
		}
		return ""
	}
	if u.Host != "" {
		u.Scheme = "https"
		return u.String()
	}
	link := s.readmeLinkURL(dest)
	prefix := fmt.Sprintf("https://github.com/%s/%s/blob/", url.PathEscape(b.repo.Owner), url.PathEscape(b.repo.Name))
	if !strings.HasPrefix(link, prefix) {
		return ""
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/", url.PathEscape(b.repo.Owner), url.PathEscape(b.repo.Name)) + strings.TrimPrefix(link, prefix)
}

// fetchReadmeImage loads one image off the UI thread and publishes it.
func (s *settings) fetchReadmeImage(address string) {
	onMain := s.repositoryDispatch()
	token, configPath := s.gh.token, s.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		data, err := loadReadmeImageBytes(ctx, address, token, configPath)
		var source ui.ImageSource
		if err == nil {
			source, err = ui.DecodeImage(data)
			if err == nil {
				width, height := ui.ImageSize(source)
				if width <= 0 || height <= 0 {
					err = errors.New("image: invalid dimensions")
				}
			}
		}
		onMain(func() {
			delete(s.assets.loading, address)
			if err != nil || source == nil {
				s.assets.failed[address] = true
				s.invalidate()
				return
			}
			s.assets.sources[address] = source
			s.invalidate()
		})
	}()
}

// loadImageBytes reads the on-disk cache, or downloads and stores the image.
func loadReadmeImageBytes(ctx context.Context, address, token, configPath string) ([]byte, error) {
	cacheDir := filepath.Join(filepath.Dir(configPath), "readme-images")
	cachePath := filepath.Join(cacheDir, imageCacheName(address))
	if data, err := os.ReadFile(cachePath); err == nil {
		return data, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "MyGit")
	// The token lets a private repository's raw files load, and never leaves
	// GitHub's own host.
	if parsed, err := url.Parse(address); err == nil && strings.EqualFold(parsed.Host, "raw.githubusercontent.com") && token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image: %s: %s", address, response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes {
		return nil, errors.New("image: too large")
	}
	if err := os.MkdirAll(cacheDir, 0700); err == nil {
		_ = os.WriteFile(cachePath, data, 0600)
	}
	return data, nil
}

// imageCacheName is a file name for one URL, stable across sessions.
func imageCacheName(address string) string {
	sum := sha1.Sum([]byte(address))
	return hex.EncodeToString(sum[:]) + ".img"
}

// escapeRepoPath escapes each segment of a repository path, keeping its slashes.
func escapeRepoPath(repositoryPath string) string {
	segments := strings.Split(strings.Trim(repositoryPath, "/"), "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}
