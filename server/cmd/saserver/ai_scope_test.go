package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"sa/server/internal/world"
)

type scopeTestProvider struct{}

func (scopeTestProvider) Reply(context.Context, string, string) (string, error) { return "", nil }

func TestResidentAIScopeStartup2670(t *testing.T) {
	for _, tc := range []struct {
		name, value, addr string
		resident, bad     bool
	}{
		{"unset_compatible", "", "0.0.0.0:7640", false, false},
		{"resident_ipv4", "resident", "127.0.0.1:7640", true, false},
		{"resident_ipv6", "resident", "[::1]:7640", true, false},
		{"resident_localhost", "resident", "localhost:7640", true, false},
		{"resident_wildcard", "resident", ":7640", false, true},
		{"resident_public", "resident", "192.0.2.1:7640", false, true},
		{"resident_bad_address", "resident", "localhost", false, true},
		{"invalid_mode", "both", "127.0.0.1:7640", false, true},
		{"not_absent", " ", "127.0.0.1:7640", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readAIScope(tc.value, tc.addr)
			if got != tc.resident || (err != nil) != tc.bad {
				t.Fatalf("readAIScope = %t, %v", got, err)
			}
		})
	}
	facts := filepath.Join(t.TempDir(), "facts.txt")
	if err := os.WriteFile(facts, []byte("synthetic NPC facts"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STONEAGE_AI_PROFILES_FILE", "")
	t.Setenv("STONEAGE_AI_NPC_NAME", "test-npc")
	t.Setenv("STONEAGE_AI_NPC_FLOOR", "2000")
	t.Setenv("STONEAGE_AI_FACTS_FILE", facts)
	t.Setenv("STONEAGE_AI_OFFERS_FILE", "")
	for _, tc := range []struct {
		name                string
		provider            world.DialogueModel
		resident, aiPlayers bool
		dialogues           int
		brain, bad          bool
	}{
		{"unset_retains_npc", scopeTestProvider{}, false, true, 1, true, false},
		{"resident_keeps_only_brain", scopeTestProvider{}, true, true, 0, true, false},
		{"resident_does_not_enable_actors", scopeTestProvider{}, true, false, 0, false, false},
		{"resident_does_not_override_off", nil, true, true, 0, false, false},
		{"legacy_subscription_still_rejects_nonloopback", &chatGPTDialogue{}, false, true, 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := "0.0.0.0:7640"
			if tc.resident {
				addr = "127.0.0.1:7640"
			}
			dialogues, brain, err := wireAIModels(nil, tc.provider, addr, tc.resident, tc.aiPlayers)
			if len(dialogues) != tc.dialogues || (brain != nil) != tc.brain || (err != nil) != tc.bad {
				t.Fatalf("wiring dialogues=%d brain=%t err=%v", len(dialogues), brain != nil, err)
			}
		})
	}
}
