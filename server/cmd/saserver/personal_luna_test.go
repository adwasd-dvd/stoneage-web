//go:build resident_replay

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/world"
)

// Opt-in stdin bridge. Credentials stay on the machine running this test.
// Accept only public, typed observations produced by the isolated world.
func TestPersonalLunaBridge(t *testing.T) {
	if os.Getenv("STONEAGE_PERSONAL_LUNA") != "1" {
		t.Skip("explicit opt-in only")
	}
	t.Setenv("STONEAGE_AI_MODEL", "gpt-6-luna")
	model, err := chatGPTProvider()
	if err != nil || model == nil {
		t.Fatal("Luna unavailable")
	}
	scanner := bufio.NewScanner(os.Stdin)
	for n := 0; scanner.Scan(); n++ {
		var q world.PersonalObservation
		if n >= 40 || len(scanner.Bytes()) > 4096 || json.Unmarshal(scanner.Bytes(), &q) != nil || !q.Valid() {
			t.Fatal("invalid personal observation or request budget exceeded")
		}
		raw, _ := json.Marshal(q)
		ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
		ctx, usage := world.WithDialogueTokenUsage(ctx)
		reply, err := model.Reply(world.WithLedgerChoices(ctx, q.Options), world.PersonalInstructions, string(raw))
		cancel()
		var choice struct {
			Goal string `json:"goal"`
		}
		if err != nil || json.Unmarshal([]byte(reply), &choice) != nil || !slices.Contains(q.Options, choice.Goal) {
			fmt.Printf("REPLY invalid %d %d %d %t\n", usage.Input, usage.Cached, usage.Output, usage.Reported)
			continue
		}
		fmt.Printf("REPLY %s %d %d %d %t\n", choice.Goal, usage.Input, usage.Cached, usage.Output, usage.Reported)
	}
	if scanner.Err() != nil {
		t.Fatal("read failure")
	}
}
