package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"sa/server/internal/world"
)

const (
	claudeMessagesURL = "https://api.anthropic.com/v1/messages"
	claudeAPIVersion  = "2026-10-21"
	defaultLocalAIURL = "http://127.0.0.1:11434/v1"
	aiReplyTokenLimit = 768
)

func aiLoopbackListener(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && (host == "localhost" || net.ParseIP(host).IsLoopback())
}

func readAIScope(value, addr string) (residentOnly bool, err error) {
	switch value {
	case "":
		return false, nil
	case "resident":
		if !aiLoopbackListener(addr) {
			return false, errors.New("STONEAGE_AI_SCOPE=resident 要求服务仅监听回环地址")
		}
		return true, nil
	default:
		return false, errors.New("STONEAGE_AI_SCOPE 只允许 resident 或未设置")
	}
}

func readAIProvider() (world.DialogueModel, error) {
	mode, model := strings.ToLower(strings.TrimSpace(os.Getenv("STONEAGE_AI_PROVIDER"))), strings.TrimSpace(os.Getenv("STONEAGE_AI_MODEL"))
	switch mode {
	case "", "chatgpt":
		p, err := chatGPTProvider()
		if p == nil {
			return nil, err
		}
		return p, err
	case "off":
		return nil, nil
	case "claude", "local":
		if model == "" {
			return nil, errors.New("AI provider needs STONEAGE_AI_MODEL")
		}
	default:
		return nil, errors.New("STONEAGE_AI_PROVIDER must be chatgpt, claude, local or off")
	}

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if mode == "claude" {
		key := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
		if key == "" {
			return nil, errors.New("Claude needs ANTHROPIC_API_KEY")
		}
		return &claudeDialogue{model: model, key: key, client: client}, nil
	}
	localURL, err := localCompletionURL(os.Getenv("STONEAGE_AI_LOCAL_URL"))
	if err != nil {
		return nil, err
	}
	// Local inference requests should stay local even if HTTP_PROXY is set.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client.Transport = transport
	return &localDialogue{model: model, url: localURL, client: client}, nil
}

func localCompletionURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		raw = defaultLocalAIURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https") || !net.ParseIP(u.Hostname()).IsLoopback() {
		return "", errors.New("STONEAGE_AI_LOCAL_URL must be an HTTP(S) loopback IP URL such as http://127.0.0.1:11434/v1")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/chat/completions"
	return u.String(), nil
}

type modelMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type claudeDialogue struct {
	model, key string
	client     *http.Client
}

func (p *claudeDialogue) Reply(ctx context.Context, instructions, question string) (string, error) {
	var result struct {
		Content []struct{ Type, Text string }
		Stop    string          `json:"stop_reason"`
		Usage   json.RawMessage `json:"usage"`
	}
	err := requestModelJSON(ctx, p.client, claudeMessagesURL, "Claude", map[string]string{
		"Authorization": "Bearer " + p.key, "anthropic-version": claudeAPIVersion,
	}, map[string]any{
		"model": p.model, "max_tokens": aiReplyTokenLimit,
		"system":   []map[string]string{{"type": "text", "text": instructions}},
		"messages": []modelMessage{{Role: "user", Content: question}},
	}, &result)
	if err != nil {
		return "", err
	}
	reportProviderTokenUsage(ctx, result.Usage)
	if result.Stop != "end_turn" && result.Stop != "stop_sequence" {
		return "", errors.New("Claude returned an incomplete or non-dialogue response")
	}
	var answer strings.Builder
	for _, block := range result.Content {
		if block.Type == "text" {
			answer.WriteString(block.Text)
		}
	}
	return checkedAIText(answer.String())
}

type localDialogue struct {
	model, url string
	client     *http.Client
}

func (p *localDialogue) Reply(ctx context.Context, instructions, question string) (string, error) {
	var result struct {
		Choices []struct {
			Message modelMessage
			Finish  string `json:"finish_reason"`
		}
		Usage json.RawMessage `json:"usage"`
	}
	err := requestModelJSON(ctx, p.client, p.url, "Local model", nil, map[string]any{
		"model": p.model, "max_tokens": aiReplyTokenLimit, "stream": false,
		"messages": []modelMessage{
			{Role: "system", Content: instructions},
			{Role: "user", Content: question},
		},
	}, &result)
	if err != nil {
		return "", err
	}
	reportProviderTokenUsage(ctx, result.Usage)
	if len(result.Choices) != 1 || result.Choices[0].Finish != "stop" {
		return "", errors.New("local model returned an incomplete or non-dialogue response")
	}
	return checkedAIText(result.Choices[0].Message.Content)
}

func reportProviderTokenUsage(ctx context.Context, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var usage struct {
		Input         *uint64 `json:"input_tokens"`
		Output        *uint64 `json:"output_tokens"`
		Prompt        *uint64 `json:"prompt_tokens"`
		Completion    *uint64 `json:"completion_tokens"`
		CacheCreation uint64  `json:"cache_creation_input_tokens"`
		CacheRead     uint64  `json:"cache_read_input_tokens"`
		InputDetails  struct {
			Cached uint64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		PromptDetails struct {
			Cached uint64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	}
	if json.Unmarshal(raw, &usage) != nil {
		return
	}
	switch {
	case usage.Input != nil && usage.Output != nil:
		// Claude reports cached input separately. OpenAI includes it in input_tokens.
		world.ReportDialogueTokenUsage(ctx, *usage.Input+usage.CacheCreation+usage.CacheRead, *usage.Output)
		world.ReportDialogueCachedTokens(ctx, usage.CacheRead+usage.InputDetails.Cached)
	case usage.Prompt != nil && usage.Completion != nil:
		world.ReportDialogueTokenUsage(ctx, *usage.Prompt, *usage.Completion)
		world.ReportDialogueCachedTokens(ctx, usage.PromptDetails.Cached)
	}
}

func requestModelJSON(ctx context.Context, client *http.Client, endpoint, provider string, headers map[string]string, payload, result any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s request failed: %w", provider, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s HTTP %d", provider, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 256*1024)).Decode(result); err != nil {
		return fmt.Errorf("%s returned invalid JSON", provider)
	}
	return nil
}

func checkedAIText(reply string) (string, error) {
	reply = strings.TrimSpace(reply)
	if len(reply) == 0 || len(reply) > 8192 {
		return "", errors.New("model text was empty or too long")
	}
	return reply, nil
}
