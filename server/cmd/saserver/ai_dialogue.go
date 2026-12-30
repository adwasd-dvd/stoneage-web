package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"sa/server/internal/data"
	"sa/server/internal/siwc"
	"sa/server/internal/world"
)

//go:embed ai_profiles.json
var defaultAIProfiles []byte

type chatGPTDialogue struct {
	model  string
	token  func(context.Context) (string, error)
	client *http.Client
}

func aiSession() (*siwc.Session, error) {
	if path := os.Getenv("STONEAGE_AI_SESSION_FILE"); path != "" {
		return siwc.New(path), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return siwc.New(filepath.Join(dir, "stoneage-ai", "chatgpt-session.json")), nil
}

func chatGPTProvider() (*chatGPTDialogue, error) {
	tokenFile := os.Getenv("STONEAGE_AI_TOKEN_FILE")
	model := strings.TrimSpace(os.Getenv("STONEAGE_AI_MODEL"))
	if model == "" && tokenFile == "" && os.Getenv("STONEAGE_AI_SESSION_FILE") == "" {
		return nil, nil
	}
	if model == "" {
		return nil, errors.New("AI needs STONEAGE_AI_MODEL")
	}
	p := &chatGPTDialogue{model: model, client: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if tokenFile != "" {
		p.token = func(context.Context) (string, error) {
			raw, err := os.ReadFile(tokenFile)
			if err != nil {
				return "", errors.New("cannot read the AI authorization file")
			}
			return strings.TrimSpace(string(raw)), nil
		}
	} else {
		s, err := aiSession()
		if err != nil {
			return nil, err
		}
		p.token = s.AccessToken
	}
	return p, nil
}

// Scope changes wiring, not the existing provider/AI-player switches.
func wireAIModels(game *data.Game, provider world.DialogueModel, addr string, residentOnly, enableAIPlayers bool) ([]*world.AIDialogue, *world.AIActorBrain, error) {
	if residentOnly {
		if provider == nil || !enableAIPlayers {
			return nil, nil, nil
		}
		return nil, world.NewResidentOnlyActorBrain(provider), nil
	}
	dialogues, err := readAIDialogue(game, provider)
	if err != nil || len(dialogues) == 0 {
		return dialogues, nil, err
	}
	if _, subscription := provider.(*chatGPTDialogue); subscription && !aiLoopbackListener(addr) {
		return nil, nil, errors.New("ChatGPT 订阅模式需要仅监听本机回环地址")
	}
	return dialogues, dialogues[0].NewActorBrain(), nil
}

func readAIDialogue(game *data.Game, provider world.DialogueModel) ([]*world.AIDialogue, error) {
	if provider == nil {
		return nil, nil
	}
	name := strings.TrimSpace(os.Getenv("STONEAGE_AI_NPC_NAME"))
	if path := os.Getenv("STONEAGE_AI_PROFILES_FILE"); path != "" || name == "" {
		raw := defaultAIProfiles
		if path != "" {
			var err error
			raw, err = os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("read AI profiles: %w", err)
			}
		}
		return decodeAIProfiles(provider, game, raw)
	}
	floor, err := strconv.Atoi(os.Getenv("STONEAGE_AI_NPC_FLOOR"))
	factsFile := os.Getenv("STONEAGE_AI_FACTS_FILE")
	if err != nil || factsFile == "" {
		return nil, errors.New("single AI NPC mode needs STONEAGE_AI_NPC_FLOOR and STONEAGE_AI_FACTS_FILE")
	}
	facts, err := os.ReadFile(factsFile)
	if err != nil {
		return nil, fmt.Errorf("read AI facts: %w", err)
	}
	if len(facts) > 12000 || len(bytes.TrimSpace(facts)) == 0 {
		return nil, errors.New("AI facts must contain 1–12000 bytes")
	}
	dialogue := world.NewAIDialogue(provider, floor, name, string(facts))
	if path := os.Getenv("STONEAGE_AI_OFFERS_FILE"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read AI offer policy: %w", err)
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		var policy world.AIOfferPolicy
		if err := decoder.Decode(&policy); err != nil || !json.Valid(raw) {
			return nil, errors.New("invalid AI offer policy JSON")
		}
		if err := dialogue.SetOfferPolicy(policy); err != nil {
			return nil, err
		}
	}
	return []*world.AIDialogue{dialogue}, nil
}

func decodeAIProfiles(provider world.DialogueModel, game *data.Game, raw []byte) ([]*world.AIDialogue, error) {
	if len(raw) > 512*1024 || !json.Valid(raw) {
		return nil, errors.New("invalid AI profile catalog JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var profiles []world.AINPCProfile
	if err := decoder.Decode(&profiles); err != nil {
		return nil, fmt.Errorf("read AI profile catalog: %w", err)
	}
	return world.NewAICatalog(provider, game, profiles)
}

func (c *chatGPTDialogue) Reply(ctx context.Context, instructions, question string) (string, error) {
	token, err := c.token(ctx)
	if err != nil {
		return "", err
	}
	if token == "" {
		return "", errors.New("the AI authorization file is empty")
	}
	payload := map[string]any{
		"model": c.model, "instructions": instructions, "store": false, "stream": true,
		"input": []map[string]string{{"role": "user", "content": question}},
	}
	if c.model == "gpt-6-luna" {
		if choices := world.LedgerChoices(ctx); len(choices) > 0 {
			// Repeated bids may name the same action. JSON Schema enums
			// must be unique. Preserve the first occurrence and keep.
			ids := make([]string, 0, len(choices))
			seen := make(map[string]bool, len(choices))
			for _, id := range choices {
				if !seen[id] {
					ids = append(ids, id)
					seen[id] = true
				}
			}
			payload["text"] = map[string]any{"format": map[string]any{
				"type": "json_schema", "name": "resident_ledger_choice", "strict": true,
				"schema": map[string]any{
					"type": "object", "additionalProperties": false, "required": []string{"goal"},
					"properties": map[string]any{"goal": map[string]any{"type": "string", "enum": ids}},
				},
			}}
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/responses", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", chatGPTResponseError(res)
	}
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	var reply strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var event struct {
			Type     string `json:"type"`
			Delta    string `json:"delta"`
			Response struct {
				Usage json.RawMessage `json:"usage"`
			} `json:"response"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &event); err != nil {
			return "", errors.New("invalid Responses stream event")
		}
		switch event.Type {
		case "response.output_text.delta":
			if reply.Len()+len(event.Delta) > 8192 {
				return "", errors.New("AI dialogue exceeded size limit")
			}
			reply.WriteString(event.Delta)
		case "response.completed":
			reportProviderTokenUsage(ctx, event.Response.Usage)
			return reply.String(), nil
		case "response.failed", "response.incomplete", "error":
			reportProviderTokenUsage(ctx, event.Response.Usage)
			return "", fmt.Errorf("Responses API event %s", event.Type)
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", errors.New("Responses stream finished without a completion event")
}

func chatGPTResponseError(res *http.Response) error {
	var body struct {
		Error struct{ Code, Param string }
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 32*1024)).Decode(&body)
	var diagnostic strings.Builder
	fmt.Fprintf(&diagnostic, "ChatGPT Responses API HTTP %d", res.StatusCode)
	if code := body.Error.Code; code != "" && len(code) <= 96 {
		fmt.Fprintf(&diagnostic, " (%q)", code)
	}
	if id := res.Header.Get("x-request-id"); id != "" && len(id) <= 128 {
		fmt.Fprintf(&diagnostic, " request %q", id)
	}
	switch body.Error.Code {
	case "subscription_sharing_user_not_eligible":
		diagnostic.WriteString("。当前 ChatGPT 账号或工作区无法使用订阅推理")
	case "subscription_sharing_usage_limit_exceeded":
		diagnostic.WriteString("。订阅用量达到限制，请查看 https://chatgpt.com/settings/usage")
	case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
		diagnostic.WriteString("。订阅服务暂时不可用，请稍后重试")
	case "subscription_sharing_unsupported_capability":
		if param := body.Error.Param; param != "" && len(param) <= 96 {
			fmt.Fprintf(&diagnostic, "。当前订阅不支持参数 %q", param)
		}
		if body.Error.Param == "model" {
			diagnostic.WriteString("，请通过 --ai-models 重新选择模型")
		}
	default:
		if res.StatusCode == http.StatusUnauthorized {
			diagnostic.WriteString("。请检查服主账号的 ChatGPT 授权")
		}
	}
	return errors.New(diagnostic.String())
}
