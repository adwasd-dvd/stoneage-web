package world

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const scope2670Canary = "synthetic-private-2670"

type scope2670Model struct {
	calls   atomic.Int32
	seen    chan scope2670Call
	illegal bool
}

type scope2670Call struct {
	prompt, body string
	choices      []string
}

func (m *scope2670Model) Reply(ctx context.Context, prompt, body string) (string, error) {
	m.calls.Add(1)
	choices := LedgerChoices(ctx)
	m.seen <- scope2670Call{prompt, body, choices}
	if m.illegal {
		return `{"goal":"action/team//"}`, nil // old/default ID is not a scoped reply
	}
	var facts scopedResidentFacts
	if err := json.Unmarshal([]byte(body), &facts); err != nil {
		return "", err
	}
	for _, option := range facts.Options {
		if option.Kind == "team" {
			return fmt.Sprintf(`{"goal":%q}`, option.ID), nil
		}
	}
	return `{"goal":"option-1"}`, nil
}

func TestResidentAIScopeProjection2670(t *testing.T) {
	m := &scope2670Model{seen: make(chan scope2670Call, 4)}
	brain := NewResidentOnlyActorBrain(m)
	if _, err := brain.model.Reply(t.Context(), "raw prompt", scope2670Canary); err == nil || m.calls.Load() != 0 {
		t.Fatal("generic model entry was not fail closed")
	}
	secret := "action/team/" + scope2670Canary
	in := actorObservation{
		Name: scope2670Canary, Mount: scope2670Canary, Pet: scope2670Canary, Message: scope2670Canary,
		Speaker: scope2670Canary, Previous: [2]string{scope2670Canary}, Reason: scope2670Canary,
		Options: []string{"keep", secret}, LedgerPlanFailure: scope2670Canary,
		Ledger: &residentWorkLedgerBrief{Lesson: scope2670Canary, Interrupted: scope2670Canary,
			Lines: []residentWorkLineBrief{{Title: scope2670Canary, Pause: scope2670Canary}}},
		LedgerPlanGaps: []residentLedgerPlanGapBrief{{Goal: scope2670Canary, Item: scope2670Canary}},
	}
	ctx := WithLedgerChoices(t.Context(), in.Options)
	// A positive canary control: the legacy shape would expose both saved
	// free text and the original IDs in the provider context.
	legacy := make(chan scope2670Call, 1)
	legacyModel := captureScopeHelp2670(func(ctx context.Context, prompt, body string) (string, error) {
		legacy <- scope2670Call{prompt, body, LedgerChoices(ctx)}
		return `{"goal":"keep"}`, nil
	})
	askActorModel(ctx, (&AIDialogue{model: legacyModel}).NewActorBrain(), "legacy fixture", in)
	control := <-legacy
	if !strings.Contains(control.body, scope2670Canary) || !slices.Contains(control.choices, secret) {
		t.Fatal("old-shape canary control did not reach the local fake provider")
	}
	if got := askScopedResident(ctx, brain, in); got.Goal != secret {
		t.Fatal("scope alias did not recover the exact local choice")
	}
	checkScopedLedgerCall2670(t, <-m.seen)
	if in.Ledger.Lesson != scope2670Canary || LedgerChoices(ctx)[1] != secret {
		t.Fatal("outbound filtering must not rewrite stored data or original local choices")
	}
}

func TestResidentAIScopeHelpProjection2670(t *testing.T) {
	callCount := 0
	model := captureScopeHelp2670(func(_ context.Context, prompt, body string) (string, error) {
		callCount++
		if strings.Contains(prompt, scope2670Canary) || strings.Contains(body, scope2670Canary) || strings.Contains(body, "checkpoint") {
			t.Error("an old note, option ID, or checkpoint reached the resident help model")
		}
		if !strings.Contains(body, `"pathReachableNow":true`) || !strings.Contains(body, `"retry"`) {
			t.Error("native retry facts did not survive projection")
		}
		return `{"goal":"retry"}`, nil
	})
	brain := NewResidentOnlyActorBrain(model)
	plan := assistHelpPlan{assistHelpFacts: assistHelpFacts{
		Options: []string{"keep", "retry", scope2670Canary}, PriorFeatherFlight: scope2670Canary,
		ForumFeatherUse: scope2670Canary, PathReachableNow: true,
	}}
	if got := askScopedResidentHelp(t.Context(), brain, plan); got.Goal != "retry" || callCount != 1 {
		t.Fatal("resident help did not preserve an offered choice")
	}
	plan.Options = []string{scope2670Canary}
	if got := askScopedResidentHelp(t.Context(), brain, plan); got.Goal != "" || callCount != 1 {
		t.Fatal("no native options should not call the provider")
	}
}

type captureScopeHelp2670 func(context.Context, string, string) (string, error)

func (f captureScopeHelp2670) Reply(ctx context.Context, prompt, body string) (string, error) {
	return f(ctx, prompt, body)
}

func checkScopedLedgerCall2670(t *testing.T, c scope2670Call) {
	t.Helper()
	if strings.Contains(c.prompt, scope2670Canary) || strings.Contains(c.body, scope2670Canary) {
		t.Fatal("private fixture reached the provider")
	}
	var facts scopedResidentFacts
	if err := json.Unmarshal([]byte(c.body), &facts); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(facts.Options))
	for _, option := range facts.Options {
		ids = append(ids, option.ID)
		if !strings.HasPrefix(option.ID, "option-") {
			t.Fatal("raw rule ID reached the provider")
		}
	}
	if len(ids) == 0 || !slices.Equal(c.choices, ids) {
		t.Fatal("provider schema did not use the same scoped offers")
	}
}

func TestResidentAIScopeWorld2670(t *testing.T) {
	for _, name := range []string{"human_entries_then_legal_ledger", "illegal_choice", "expired_choice", "personal_budget"} {
		t.Run(name, func(t *testing.T) {
			w, db, _ := setup(t)
			client := &fakeClient{}
			const playerX, playerY = 633, 493
			c := newChar(t, db, scope2670Canary, fishingOutskirts, playerX, playerY)
			w.Enter(c, client)
			id := int(c.ID)
			m := &scope2670Model{seen: make(chan scope2670Call, 8), illegal: name == "illegal_choice"}
			brain := NewResidentOnlyActorBrain(m)
			var e, peer *entity
			var now time.Time
			w.Do(func() {
				w.UseAIDialogue(t.Context()) // same context-only wiring as resident startup
				if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Error(err)
					return
				}
				now = w.now()
				w.now = func() time.Time { return now }
				w.aiActors.nextTick = now.Add(24 * time.Hour)
				e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 633, 492)
				w.EnableResidentLedgerModel()
				w.UseAIActorBrain(brain)
				e.char.Level, e.char.Gold, e.char.Points = 8, 10000, 0
				p := w.aiActors.profiles[aiCompanionProfiles+1]
				p.char.Level = 8
				peer = w.placeAIActor(p, fishingOutskirts, 634, 492)
				w.setResidentIntent(e, "explore", "rule")
				w.observeResidentWorkLedger(e)
				l := e.aiActor.resident.workLedger
				l.Wishes = []residentWish{{ID: "rebirth", Weight: 65}, {ID: "helper", Weight: 35}}
				l.Lesson = scope2670Canary
				l.planner.recentFailure = scope2670Canary
				if name == "personal_budget" {
					for i := range e.aiActor.modelCalls {
						e.aiActor.modelCalls[i] = now
					}
				}
			})
			if e == nil || peer == nil {
				t.Fatal("fixture did not place both residents")
			}
			if name == "human_entries_then_legal_ledger" {
				const npcID = 7900000
				w.Do(func() {
					w.floors[fishingOutskirts][npcID] = &entity{id: npcID, name: "test-native-npc", kind: "npc",
						floor: fishingOutskirts, x: playerX, y: playerY, npc: &data.NPC{Function: "TownPeople", Text: "native reply"}}
					e.fs |= fsTell
				})
				client.take()
				w.Talk(id, npcID)
				if reply, ok := find[*proto.NpcTalk](client.take()); !ok || reply.Text != "native reply" {
					t.Fatal("native NPC is not reachable or was replaced by a free-chat menu")
				}
				w.Chat(id, "near", "/npc "+scope2670Canary, colorWhite, 1)
				w.Chat(id, "near", "/tell "+e.name+" "+scope2670Canary, colorWhite, 1)
				messages := client.take()
				if !slices.ContainsFunc(messages, func(m proto.Message) bool {
					chat, ok := m.(*proto.ChatMsg)
					return ok && strings.Contains(chat.Text, e.name+"告诉你：")
				}) {
					t.Fatal("private chat did not reach the resident's native fallback")
				}
				w.Chat(id, "near", e.name+" "+scope2670Canary+"?", colorWhite, 1)
				w.Do(func() {
					player := w.players[id]
					if player.aiPending != nil || e.aiActor.chatting || player.residentConversation.actor != e || player.residentConversation.reply == "" || len(brain.chats) != 0 {
						t.Error("interactive entry did not keep native handling without starting the model")
					}
					player.assistTask = &playerAssistTask{state: "paused", reason: assistReasonPath}
					player.assistTask.help.pauseID = "synthetic-pause"
				})
				w.AssistHelp(id, proto.AssistHelp{PauseID: "synthetic-pause"})
				if result, ok := find[*proto.AssistHelpStatus](client.take()); !ok || result.State != "unavailable" {
					t.Fatal("human assist did not retain its native paused state")
				}
				w.Do(func() {
					if w.aiActors.scriptHelp.Routing.PlayerAttempts != 1 || w.players[id].assistTask.help.request != nil ||
						w.aiActors.scriptHelp.Player.Requested != 0 || len(brain.decisions) != 0 || m.calls.Load() != 0 {
						t.Error("a human entry sent a model request or took capacity")
					}
				})
			}
			w.Do(func() { w.stepResidentLedgerPlanner(e) })
			if name == "personal_budget" {
				w.Do(func() {
					if m.calls.Load() != 0 || e.aiActor.resident.workLedger.planner.pending != nil ||
						w.aiActors.workLedgerStats.Model.Calls != 0 {
						t.Error("scope bypassed personal call budget")
					}
				})
				return
			}
			select {
			case call := <-m.seen:
				checkScopedLedgerCall2670(t, call)
			case <-time.After(time.Second):
				t.Fatal("no autonomous ledger request")
			}
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				if name == "expired_choice" {
					now = now.Add(residentLedgerPlanDeadline)
				}
				w.stepResidentLedgerPlanner(e)
				stats := w.aiActors.workLedgerStats.Model
				if m.calls.Load() != 1 || stats.Calls != 1 || e.char.Gold != 10000 {
					t.Error("unexpected calls or gold change")
				}
				if name == "human_entries_then_legal_ledger" {
					if stats.Dispatched != 1 || stats.PartiesFormed != 1 || e.party == nil || peer.party != e.party {
						t.Error("scoped reply did not dispatch the original legal team action")
					}
				} else if stats.Dispatched != 0 || e.party != nil || name == "illegal_choice" && stats.Invalid != 1 || name == "expired_choice" && stats.Timeout != 1 {
					t.Error("unsafe or expired scoped reply was not rejected by the original planner")
				}
			})
		})
	}
}
