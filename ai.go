package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"mygit/gitview"
)

// The AI helpers talk to an OpenAI-compatible endpoint configured in Settings.
// They list the endpoint's model catalogue and write a commit message from the
// worktree's staged changes. This is the MyGit "AI 提交信息" feature, ported
// from the Wails build onto the native UI.

const (
	aiTimeout      = 20 * time.Second
	aiChatTimeout  = 2 * time.Minute
	aiBodyLimit    = 4 << 20
	aiChatBodySize = 16 << 20
)

// defaultCommitPrompt is what MyGit asks for when the user has not written a
// prompt of their own.
const defaultCommitPrompt = `You write commit messages for a Git repository.
The user message describes one staged change set: the staged file stat, the per-file statuses, and a unified diff.
Reply with a single commit message written in English, in the Conventional Commits style:
<type>(<scope>): <summary>
Use feat, fix, refactor, perf, docs, test, build, chore or style as the type, add a scope only when the affected area is obvious, and keep the summary an imperative sentence of at most 72 characters.
When the change needs explanation, add a blank line and then two to four bullet points that say what changed and why.
Reply with the message only: no code fences, no quotes, no preamble.`

// aiModel is one entry of a service's model catalogue.
type aiModel struct{ ID, Owner string }

func (s *settings) aiGit() gitview.Git { return gitview.Git{Env: gitEnv()} }

// aiCommitMessage writes a commit message for the staged changes of the
// worktree at path, using the prompt and model saved in Settings.
func (s *settings) aiCommitMessage(path string) (string, error) {
	prefs := s.values
	endpoint, err := chatEndpoint(prefs.AIURL)
	if err != nil {
		return "", err
	}
	model := strings.TrimSpace(prefs.AIModel)
	if model == "" {
		return "", errors.New("先在「设置 → AI」中选择要使用的模型")
	}
	input, err := stagedInput(s.aiGit(), path)
	if err != nil {
		return "", err
	}
	prompt := strings.TrimSpace(prefs.AICommitPrompt)
	if prompt == "" {
		prompt = defaultCommitPrompt
	}
	reply, err := aiChat(endpoint, prefs.AIKey, model, prompt, input)
	if err != nil {
		return "", err
	}
	return cleanCommitMessage(reply)
}

// aiModelList lists the models advertised by the endpoint at its /models route.
func (s *settings) aiModelList(address, key string) ([]aiModel, error) {
	endpoint, err := modelsEndpoint(address)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiTimeout)
	defer cancel()
	body, err := aiGet(ctx, endpoint, key, "模型列表")
	if err != nil {
		return nil, err
	}
	return parseModels(body)
}

// stagedInput builds the user message from the worktree's staged changes.
func stagedInput(g gitview.Git, path string) (string, error) {
	top, err := g.Top(path)
	if err != nil {
		return "", err
	}
	stat, err := g.Run(top, "diff", "--cached", "--stat")
	if err != nil {
		return "", fmt.Errorf("无法读取暂存改动：%w", err)
	}
	names, err := g.Run(top, "diff", "--cached", "--name-status")
	if err != nil {
		return "", fmt.Errorf("无法读取暂存改动：%w", err)
	}
	diff, err := g.Run(top, "diff", "--cached", "--no-color", "--no-ext-diff")
	if err != nil {
		return "", fmt.Errorf("无法读取暂存改动：%w", err)
	}
	if strings.TrimSpace(diff) == "" {
		return "", errors.New("请先暂存要描述的改动")
	}
	return fmt.Sprintf("Staged file stat:\n%s\n\nStatuses:\n%s\n\nDiff:\n%s", stat, names, diff), nil
}

func aiGet(ctx context.Context, endpoint, key, what string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("AI 地址不是有效的 URL")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "MyGit")
	if key = strings.TrimSpace(key); key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("无法连接 AI 服务：%w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, aiBodyLimit))
	if err != nil {
		return nil, fmt.Errorf("无法读取%s：%w", what, err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, fmt.Errorf("AI 服务拒绝了请求（%s）：%s", response.Status, aiSnippet(body))
	}
	return body, nil
}

type aiChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func aiChat(endpoint, key, model, prompt, input string) (string, error) {
	payload, err := json.Marshal(struct {
		Model       string          `json:"model"`
		Messages    []aiChatMessage `json:"messages"`
		Temperature float32         `json:"temperature"`
		Stream      bool            `json:"stream"`
	}{
		Model:       model,
		Messages:    []aiChatMessage{{Role: "system", Content: prompt}, {Role: "user", Content: input}},
		Temperature: 0.2,
		Stream:      false,
	})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiChatTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", errors.New("AI 地址不是有效的 URL")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "MyGit")
	if key = strings.TrimSpace(key); key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("无法连接 AI 服务：%w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, aiChatBodySize))
	if err != nil {
		return "", fmt.Errorf("无法读取回复：%w", err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", fmt.Errorf("AI 服务拒绝了请求（%s）：%s", response.Status, aiSnippet(body))
	}
	var reply struct {
		Choices []struct {
			Message aiChatMessage `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &reply); err != nil || len(reply.Choices) == 0 {
		return "", fmt.Errorf("AI 服务没有返回结果；请确认地址是 OpenAI 兼容的 chat 端点：%s", aiSnippet(body))
	}
	return reply.Choices[0].Message.Content, nil
}

// cleanCommitMessage drops wrapping a model still adds sometimes.
func cleanCommitMessage(reply string) (string, error) {
	text := strings.TrimSpace(reply)
	for _, fence := range []string{"```", "~~~"} {
		if strings.HasPrefix(text, fence) {
			text = strings.TrimPrefix(text, fence)
			if line, rest, ok := strings.Cut(text, "\n"); ok && !strings.Contains(line, " ") {
				text = rest
			}
			text = strings.TrimSuffix(strings.TrimSpace(text), fence)
		}
	}
	text = strings.TrimSpace(text)
	for _, quote := range []string{"`", `"`, "“", "”"} {
		if strings.HasPrefix(text, quote) && strings.HasSuffix(text, quote) && len(text) > 2*len(quote) {
			text = strings.TrimSpace(text[len(quote) : len(text)-len(quote)])
		}
	}
	if text == "" {
		return "", errors.New("AI 返回了空的提交信息")
	}
	return text, nil
}

// aiBase normalises the address saved in Settings to the API root.
func aiBase(address string) (string, error) {
	value := strings.TrimSpace(address)
	if value == "" {
		return "", errors.New("请填写 AI 服务地址")
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("请填写 http(s) 开头的 AI 地址")
	}
	value = strings.TrimRight(value, "/")
	value = strings.TrimSuffix(value, "/chat/completions")
	value = strings.TrimSuffix(value, "/models")
	return value, nil
}

func modelsEndpoint(address string) (string, error) {
	base, err := aiBase(address)
	if err != nil {
		return "", err
	}
	return base + "/models", nil
}

func chatEndpoint(address string) (string, error) {
	base, err := aiBase(address)
	if err != nil {
		return "", err
	}
	return base + "/chat/completions", nil
}

type aiModelEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Model   string `json:"model"`
	OwnedBy string `json:"owned_by"`
}

func parseModels(body []byte) ([]aiModel, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, errors.New("AI 服务返回了空的模型列表")
	}
	var entries []aiModelEntry
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil, errUnexpectedModels
		}
	} else {
		var payload struct {
			Data   []aiModelEntry `json:"data"`
			Models []aiModelEntry `json:"models"`
		}
		if err := json.Unmarshal(trimmed, &payload); err != nil {
			return nil, errUnexpectedModels
		}
		entries = append(payload.Data, payload.Models...)
	}
	seen := make(map[string]bool, len(entries))
	models := make([]aiModel, 0, len(entries))
	for _, entry := range entries {
		id := aiFirstNonEmpty(entry.ID, entry.Model, entry.Name)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, aiModel{ID: id, Owner: entry.OwnedBy})
	}
	if len(models) == 0 {
		return nil, errors.New("服务没有列出任何模型；请检查地址与密钥")
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}

var errUnexpectedModels = errors.New("该地址没有返回 OpenAI 兼容的模型列表；请指向 API 根，例如 https://api.example.com/v1")

func aiFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func aiSnippet(body []byte) string {
	text := strings.Join(strings.Fields(string(body)), " ")
	if text == "" {
		return "无详细信息"
	}
	runes := []rune(text)
	if len(runes) > 240 {
		text = string(runes[:240]) + "…"
	}
	return text
}
