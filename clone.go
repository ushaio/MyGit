package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var clonePercentPattern = regexp.MustCompile(`(\d{1,3})%`)

// cloneRepository clones url into target and returns the folder git created.
// Progress lines and percentages stream to onProgress from the calling goroutine.
func cloneRepository(ctx context.Context, target, url string, onProgress func(line string, percent int)) (string, error) {
	url = strings.TrimSpace(url)
	target = strings.TrimSpace(target)
	if url == "" {
		return "", errors.New("enter the repository address")
	}
	if target == "" {
		return "", errors.New("choose a target folder")
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("invalid target folder: %w", err)
	}
	destination, err := cloneDestination(absolute, url)
	if err != nil {
		return "", err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if err := runClone(probeCtx, url, destination, onProgress); err != nil {
		return "", err
	}
	return destination, nil
}

// cloneDestination picks where git creates the repository: an existing empty
// folder is filled directly; a non-empty folder gets a subfolder named after
// the repository.
func cloneDestination(target, url string) (string, error) {
	info, err := os.Stat(target)
	switch {
	case err == nil && info.IsDir():
		entries, err := os.ReadDir(target)
		if err != nil {
			return "", fmt.Errorf("cannot read the target folder: %w", err)
		}
		if len(entries) > 0 {
			return filepath.Join(target, repositoryName(url)), nil
		}
		return target, nil
	case err == nil:
		return "", errors.New("the target is not a folder")
	case os.IsNotExist(err):
		return target, nil
	default:
		return "", err
	}
}

// repositoryName derives a folder name from a clone URL.
func repositoryName(url string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(url), "/")
	base := trimmed
	if index := strings.LastIndexAny(trimmed, "/:"); index >= 0 {
		base = trimmed[index+1:]
	}
	base = strings.TrimSuffix(base, ".git")
	if base == "" {
		return "repository"
	}
	return base
}

func runClone(ctx context.Context, url, destination string, onProgress func(line string, percent int)) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return fmt.Errorf("could not prepare the target folder: %w", err)
	}
	cmd := exec.CommandContext(ctx, "git", "clone", "--progress", "--", url, destination)
	cmd.Dir = filepath.Dir(destination)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat")
	hideConsole(cmd)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not run git: %w", err)
	}
	emit := func(line string, percent int) {
		if onProgress != nil {
			onProgress(line, percent)
		}
	}
	emit("Cloning repository…", -1)
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		streamCloneOutput(stderr, func(line string) { lines <- line })
	}()
	go func() { _, _ = io.Copy(io.Discard, stdout) }()
	tail := make([]string, 0, 48)
	for line := range lines {
		tail = append(tail, line)
		if len(tail) > 48 {
			tail = tail[1:]
		}
		emit(line, parseClonePercent(line))
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return errors.New("clone timed out, check the network and try again")
		}
		if detail := lastCloneLine(tail); detail != "" {
			return fmt.Errorf("%s", detail)
		}
		return err
	}
	emit("Done", 100)
	return nil
}

// streamCloneOutput splits progress output on newlines and carriage returns.
func streamCloneOutput(reader io.Reader, emit func(string)) {
	buffered := bufio.NewReader(reader)
	var current strings.Builder
	for {
		b, err := buffered.ReadByte()
		if err != nil {
			break
		}
		if b == '\n' || b == '\r' {
			if current.Len() > 0 {
				emit(current.String())
				current.Reset()
			}
			continue
		}
		current.WriteByte(b)
	}
	if current.Len() > 0 {
		emit(current.String())
	}
}

func parseClonePercent(line string) int {
	match := clonePercentPattern.FindStringSubmatch(line)
	if match == nil {
		return -1
	}
	value := 0
	_, _ = fmt.Sscanf(match[1], "%d", &value)
	if value < 0 {
		value = 0
	}
	if value > 100 {
		value = 100
	}
	return value
}

func lastCloneLine(lines []string) string {
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line == "" || clonePercentPattern.MatchString(line) {
			continue
		}
		return line
	}
	if len(lines) > 0 {
		return strings.TrimSpace(lines[len(lines)-1])
	}
	return ""
}
