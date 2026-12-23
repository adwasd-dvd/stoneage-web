//go:build resident_replay

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func relayLimit(s string) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 1 || n > 360 {
		return 0, fmt.Errorf("invalid request budget")
	}
	return n, nil
}

func TestHermesRelayLimit(t *testing.T) {
	for _, s := range []string{"", "0", "-1", "361", "1.0"} {
		if _, err := relayLimit(s); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	for _, s := range []string{"21", "180", "360"} {
		n, err := relayLimit(s)
		if err != nil || strconv.FormatInt(n, 10) != s {
			t.Fatalf("invalid limit %q", s)
		}
	}
}

// Bind only to the controller host. The simulated game never receives the
// session, and Hermes sees just a one-use process credential.
func TestProviderRelay(t *testing.T) {
	key := os.Getenv("TRIAL_KEY")
	if key == "" {
		t.Skip("only via the isolated replay controller")
	}
	if len(key) != 64 {
		t.Fatal("expected a disposable relay key")
	}
	limit, err := relayLimit(os.Getenv("TRIAL_REQUEST_LIMIT"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("STONEAGE_AI_MODEL", "gpt-6-luna")
	c, err := chatGPTProvider()
	if err != nil || c == nil {
		t.Fatal("no provider")
	}

	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var count atomic.Int64
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "denied", 403)
			return
		}
		var q map[string]any
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 400000)).Decode(&q) != nil || q["model"] != "gpt-6-luna" || count.Add(1) > limit {
			fmt.Println("REJECT budget-or-input")
			http.Error(w, "trial limit", 400)
			return
		}
		for k := range q {
			switch k {
			case "instructions", "input", "tools", "tool_choice", "model", "parallel_tool_calls", "reasoning", "include", "store", "stream":
			default:
				delete(q, k)
			}
		}
		if ts, ok := q["tools"].([]any); !ok && q["tools"] != nil {
			http.Error(w, "invalid tools", 400)
			return
		} else {
			for _, raw := range ts {
				d, valid := raw.(map[string]any)
				if !valid || d["type"] != "function" {
					http.Error(w, "no hosted tools", 400)
					return
				}
				switch d["name"] {
				case "memory", "skill_manage", "skill_view", "skills_list", "stoneage":
				default:
					http.Error(w, "tool denied", 400)
					return
				}
			}
		}
		q["store"] = false
		q["stream"] = true
		if q["instructions"] == nil {
			q["instructions"] = "You are a game resident."
		}
		if q["reasoning"] != nil {
			q["reasoning"] = map[string]string{"effort": "low"}
		}
		body, _ := json.Marshal(q)
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		token, err := c.token(ctx)
		if err != nil || token == "" {
			http.Error(w, "session unavailable", 403)
			return
		}
		u, _ := http.NewRequestWithContext(ctx, "POST", "https://api.openai.com/v1/responses", bytes.NewReader(body))
		u.Header.Set("Content-Type", "application/json")
		u.Header.Set("Accept", "text/event-stream")
		u.Header.Set("Authorization", "Bearer "+token)
		t0 := time.Now()
		res, err := c.client.Do(u)
		if err != nil {
			http.Error(w, "offline", 503)
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			fmt.Println("REJECT", res.StatusCode)
			http.Error(w, "provider error", 400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		rd := bufio.NewReader(res.Body)
		for {
			line, err := rd.ReadBytes('\n')
			if err != nil {
				break
			}
			if bytes.HasPrefix(line, []byte("data:")) && bytes.Contains(line, []byte("response.completed")) {
				var v struct {
					Type     string
					Response struct {
						Usage struct {
							I       int `json:"input_tokens"`
							O       int `json:"output_tokens"`
							Details struct {
								Cached int `json:"cached_tokens"`
							} `json:"input_tokens_details"`
						}
					}
				}
				if json.Unmarshal(line[5:], &v) == nil && v.Type == "response.completed" {
					a := v.Response.Usage
					fmt.Println("USAGE", a.I, a.O, a.Details.Cached, len(body), time.Since(t0).Milliseconds())
				}
			}
			if _, err := w.Write(line); err != nil {
				break
			}
			w.(http.Flusher).Flush()
		}
	})
	s := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go s.Serve(l)
	defer s.Close()
	fmt.Println("PORT", l.Addr().(*net.TCPAddr).Port)
	io.Copy(io.Discard, os.Stdin)
}
