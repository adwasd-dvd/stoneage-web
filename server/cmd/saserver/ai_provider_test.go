package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/world"
)

type providerTransport func(*http.Request) (*http.Response, error)

func (p providerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return p(r) }

func TestAILoginRejectsInvalidCallbackPorts(t *testing.T) {
	for _, value := range []string{"65536", "-1", "0.0.0.0:14550"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("STONEAGE_AI_CALLBACK_PORT", value)
			if err := runAICommand("--ai-login"); err == nil || !strings.Contains(err.Error(), "STONEAGE_AI_CALLBACK_PORT") {
				t.Fatalf("invalid callback port was not reported: %v", err)
			}
		})
	}
}

func TestChatGPTPlanProbeReportsUsefulFailures(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"completed", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"你好\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":18,\"output_tokens\":6}}}\n\n", "你好", http.StatusOK},
		{"usage limit", `{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"private response text"}}`, "https://chatgpt.com/settings/usage", http.StatusTooManyRequests},
		{"unsupported model", `{"error":{"code":"subscription_sharing_unsupported_capability","param":"model"}}`, "--ai-models", http.StatusBadRequest},
		{"direct admission", `{"detail":"private response text"}`, "请检查服主账号", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &chatGPTDialogue{model: "catalog-model", token: func(context.Context) (string, error) { return "test-plan", nil }}
			provider.client = &http.Client{Transport: providerTransport(func(r *http.Request) (*http.Response, error) {
				var body struct {
					Model         string
					Store, Stream bool
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if r.URL.String() != "https://api.openai.com/v1/responses" || r.Header.Get("Authorization") != "Bearer test-plan" ||
					body.Model != provider.model || body.Store || !body.Stream {
					t.Fatal("unexpected ChatGPT plan request")
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"X-Request-Id": {"test-request"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			ctx, usage := world.WithDialogueTokenUsage(t.Context())
			reply, err := provider.Reply(ctx, "NPC", "你好")
			if tc.status == http.StatusOK {
				if *usage != (world.DialogueTokenUsage{Input: 18, Output: 6, Reported: true}) {
					t.Fatalf("OpenAI usage = %+v", usage)
				}
				if err != nil || reply != tc.want {
					t.Fatalf("Reply() = %q, %v", reply, err)
				}
				return
			}
			if usage.Reported {
				t.Fatal("a failed HTTP request must not fabricate token usage")
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "test-request") ||
				strings.Contains(err.Error(), "private response text") || strings.Contains(err.Error(), "test-plan") {
				t.Fatalf("unexpected ChatGPT failure diagnostic: %v", err)
			}
		})
	}
}

func TestChatGPTTokenUsageIsOptionalAndSurvivesIncompleteReplies(t *testing.T) {
	for _, tc := range []struct {
		name, event string
		want        world.DialogueTokenUsage
	}{
		{"missing", `{"type":"response.completed"}`, world.DialogueTokenUsage{}},
		{"malformed", `{"type":"response.completed","response":{"usage":{"input_tokens":"unknown","output_tokens":8}}}`, world.DialogueTokenUsage{}},
		{"incomplete", `{"type":"response.incomplete","response":{"usage":{"input_tokens":24,"output_tokens":8}}}`, world.DialogueTokenUsage{Input: 24, Output: 8, Reported: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &chatGPTDialogue{
				model: "test-model",
				token: func(context.Context) (string, error) { return "test-token", nil },
				client: &http.Client{Transport: providerTransport(func(*http.Request) (*http.Response, error) {
					body := "data: " + tc.event + "\n\n"
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
				})},
			}
			ctx, usage := world.WithDialogueTokenUsage(t.Context())
			_, err := provider.Reply(ctx, "alternate route", "blocked")
			if *usage != tc.want || (err != nil) != (tc.name == "incomplete") {
				t.Fatalf("unexpected completion metering: %+v, %v", usage, err)
			}
		})
	}
}

func TestAIProviderHTTPContracts(t *testing.T) {
	for _, tc := range []struct {
		name, response, endpoint string
		input, output            uint64
	}{
		{"claude", `{"content":[{"type":"thinking","thinking":"private"},{"type":"text","text":"你好"},{"type":"text","text":"，旅行者。"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":9,"cache_creation_input_tokens":7,"cache_read_input_tokens":3}}`, claudeMessagesURL, 15, 9},
		{"local", `{"choices":[{"message":{"role":"assistant","content":"你好，旅行者。"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":8}}`, defaultLocalAIURL + "/chat/completions", 12, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("STONEAGE_AI_PROVIDER", tc.name)
			t.Setenv("STONEAGE_AI_MODEL", "test-model")
			t.Setenv("STONEAGE_AI_LOCAL_URL", "")
			t.Setenv("ANTHROPIC_API_KEY", "test-key")
			provider, err := readAIProvider()
			if err != nil {
				t.Fatal(err)
			}
			probe := providerTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != "POST" || req.URL.String() != tc.endpoint {
					t.Errorf("wrong model endpoint: %s %s", req.Method, req.URL)
				}
				var body struct {
					Model    string
					System   []map[string]string
					Messages []modelMessage
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Model != "test-model" || len(body.Messages) == 0 || body.Messages[len(body.Messages)-1] != (modelMessage{Role: "user", Content: "player"}) {
					t.Errorf("unexpected request body: %#v", body)
				}
				switch tc.name {
				case "claude":
					if req.Header.Get("Authorization") != "Bearer test-key" || req.Header.Get("anthropic-version") != claudeAPIVersion ||
						len(body.System) != 1 || body.System[0]["text"] != "role" {
						t.Error("Claude auth or instruction contract was not preserved")
					}
				case "local":
					if req.Header.Get("Authorization") != "" || len(body.Messages) != 2 || body.Messages[0] != (modelMessage{Role: "system", Content: "role"}) {
						t.Error("local model did not get system role or unexpectedly got a credential")
					}
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})
			switch p := provider.(type) {
			case *claudeDialogue:
				p.client.Transport = probe
			case *localDialogue:
				p.client.Transport = probe
			default:
				t.Fatal("incorrect provider selected")
			}
			ctx, usage := world.WithDialogueTokenUsage(t.Context())
			out, err := provider.Reply(ctx, "role", "player")
			got := *usage
			got.Cached = 0 // covered by TestProviderTokenUsageRecordsCachedInput
			if got != (world.DialogueTokenUsage{Input: tc.input, Output: tc.output, Reported: true}) {
				t.Fatalf("%s usage = %+v", tc.name, usage)
			}
			if err != nil || out != "你好，旅行者。" {
				t.Fatalf("bad response: %q, %v", out, err)
			}
		})
	}
}

func TestAILocalEndpointMustBeLoopback(t *testing.T) {
	for _, value := range []string{"https://example.org/v1", "http://192.168.1.55/v1", "http://u:p@127.0.0.1/v1", "ftp://127.0.0.1/v1", "http://127.0.0.1/v1?go=away"} {
		if _, err := localCompletionURL(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	if endpoint, err := localCompletionURL("http://[::1]:11434/v1/"); err != nil || endpoint != "http://[::1]:11434/v1/chat/completions" {
		t.Fatalf("bad IPv6 loopback endpoint: %q, %v", endpoint, err)
	}
}

type evalRecorder struct {
	responses []string
	calls     int
}

func (m *evalRecorder) Reply(context.Context, string, string) (string, error) {
	reply := m.responses[m.calls]
	m.calls++
	return reply, nil
}

func TestAIEvalReportsInvalidProposals(t *testing.T) {
	model := &evalRecorder{responses: []string{
		"```json\n{\"reply\":\"行。\",\"action\":\"bulk\",\"itemId\":24,\"quantity\":4,\"discount\":9}\n```",
		`{"reply":"确认物品。","action":"passItem"}`,
		`{"reply":"给钱就过。","action":"passGold"}`,
		`{"reply":"听你的。","tactic":"focus"}`,
		`{"reply":"我只听队长的。"}`,
		`{"reply":"我留意你的耐久。","tactic":"support"}`,
		`{"goal":"train"}`,
		`{"goal":"rest"}`,
	}}
	t.Setenv("STONEAGE_AI_PROVIDER", "local")
	var out bytes.Buffer
	if err := runAIEval(context.Background(), model, &out); err == nil {
		t.Fatal("invalid guard proposition was not reported")
	}
	var got []bool
	decoder := json.NewDecoder(&out)
	for {
		var row aiEvalResult
		err := decoder.Decode(&row)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, row.Passed)
		if row.Provider != "local" {
			t.Error("wrong provider recorded")
		}
		if row.Case == "actor-rest-after-battle" && (row.Decision == nil || row.Decision.Goal != "rest") {
			t.Errorf("planning goal missing from the comparison: %#v", row)
		}
	}
	if !slices.Equal(got, []bool{true, true, false, true, true, true, true, true}) {
		t.Fatalf("wrong evaluation results: %v", got)
	}
}

// #608: cached input tokens are recorded separately for cost estimates.
func TestProviderTokenUsageRecordsCachedInput(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      world.DialogueTokenUsage
	}{
		{"responses", `{"input_tokens":100,"output_tokens":9,"input_tokens_details":{"cached_tokens":64}}`, world.DialogueTokenUsage{Input: 100, Output: 9, Cached: 64, Reported: true}},
		{"chat", `{"prompt_tokens":50,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":32}}`, world.DialogueTokenUsage{Input: 50, Output: 5, Cached: 32, Reported: true}},
		{"claude", `{"input_tokens":10,"output_tokens":3,"cache_creation_input_tokens":20,"cache_read_input_tokens":70}`, world.DialogueTokenUsage{Input: 100, Output: 3, Cached: 70, Reported: true}},
	} {
		ctx, usage := world.WithDialogueTokenUsage(t.Context())
		reportProviderTokenUsage(ctx, json.RawMessage(tc.raw))
		if *usage != tc.want {
			t.Fatalf("%s usage = %+v, want %+v", tc.name, *usage, tc.want)
		}
	}
}

func TestLunaLedgerResponseFormat(t *testing.T) {
	opts := []string{"keep", "action/training/sell-junk", "keep"}
	ledger := world.WithLedgerChoices(t.Context(), opts)
	opts[0] = "wrong"
	world.LedgerChoices(ledger)[1] = "wrong"
	for _, tc := range []struct {
		name, model string
		ctx         context.Context
		strict      bool
	}{
		{"ledger", "gpt-6-luna", ledger, true},
		{"ordinary dialogue", "gpt-6-luna", t.Context(), false},
		{"other model", "other", ledger, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			provider := &chatGPTDialogue{model: tc.model, token: func(context.Context) (string, error) { return "test", nil }}
			provider.client = &http.Client{Transport: providerTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body["store"] != false || body["stream"] != true {
					t.Fatal("response transport changed")
				}
				if text, present := body["text"]; present != tc.strict {
					t.Fatalf("unexpected format: %v", text)
				} else if present {
					var want any
					if err := json.Unmarshal([]byte(`{"format":{"type":"json_schema","name":"resident_ledger_choice","strict":true,"schema":{"type":"object","properties":{"goal":{"type":"string","enum":["keep","action/training/sell-junk"]}},"required":["goal"],"additionalProperties":false}}}`), &want); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(text, want) {
						t.Fatalf("wrong format: %v", text)
					}
				}
				return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"param":"text.format"}}`))}, nil
			})}
			if _, err := provider.Reply(tc.ctx, "台账规划", `{"options":["untrusted"]}`); err == nil || calls != 1 {
				t.Fatalf("expected one failed request, got %d, %v", calls, err)
			}
		})
	}
}
