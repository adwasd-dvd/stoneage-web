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
	kind    string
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
	kind := m.kind
	if kind == "" {
		kind = "team"
	}
	for _, option := range facts.Options {
		if option.Kind == kind {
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
	t.Run("wish_aliases", checkScopeWishProjection2670)
}

func checkScopeWishProjection2670(t *testing.T) {
	// Pin the contract independently of the projector and of template order.
	kinds := map[string]string{
		"wish/rebirth": "wish_reincarnate_and_level", "wish/main_pet": "wish_raise_main_pet",
		"wish/wealth": "wish_save_gold", "wish/quests": "wish_finish_main_quests",
		"wish/helper": "wish_help_others", "wish/crafter": "wish_learn_crafting",
		"wish/collector": "wish_collect_pet_species",
	}
	ids := []string{"keep"}
	for _, template := range residentWishTemplates {
		id := "wish/" + template.ID
		if kinds[id] == "" || slices.Contains(ids, id) {
			t.Fatalf("native wish %q has no unique fixed projection", id)
		}
		ids = append(ids, id)
	}
	if len(ids) != len(kinds)+1 {
		t.Fatal("wish whitelist does not match the seven current templates")
	}
	kinds["keep"] = "keep"
	for _, order := range []string{"original_order", "reversed_order"} {
		t.Run(order, func(t *testing.T) {
			options := slices.Clone(ids)
			if order == "reversed_order" {
				slices.Reverse(options[1:])
			}
			model := &scope2670Model{seen: make(chan scope2670Call, 1), kind: "wish_help_others"}
			ctx := WithLedgerChoices(t.Context(), options)
			input := actorObservation{Options: options, Ledger: &residentWorkLedgerBrief{Lesson: scope2670Canary}}
			decision := askScopedResident(ctx, NewResidentOnlyActorBrain(model), input)
			if decision.Goal != "wish/helper" {
				t.Fatalf("selection by semantic kind resolved to %q", decision.Goal)
			}
			if model.calls.Load() != 1 {
				t.Fatal("expected one provider call")
			}
			call := <-model.seen
			facts := checkScopedLedgerCall2670(t, call)
			if len(facts.Options) != len(options) {
				t.Fatal("missing options")
			}
			for i, got := range facts.Options {
				want := scopedResidentOption{ID: fmt.Sprintf("option-%d", i+1), Kind: kinds[options[i]]}
				if got != want {
					t.Fatalf("option %d = %+v, want %+v", i+1, got, want)
				}
			}
		})
	}
	for _, tc := range []struct {
		name    string
		options []string
	}{
		{"unknown", []string{"keep", "wish/" + scope2670Canary, "wish/helper/" + scope2670Canary}},
		{"ambiguous", []string{"keep", "wish/helper", "wish/helper"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, answer := range []string{"option-1", "option-2", "wish/helper"} {
				calls := 0
				model := captureScopeHelp2670(func(ctx context.Context, prompt, body string) (string, error) {
					calls++
					facts := checkScopedLedgerCall2670(t, scope2670Call{prompt, body, LedgerChoices(ctx)})
					if !slices.Equal(facts.Options, []scopedResidentOption{{ID: "option-1", Kind: "keep"}}) {
						t.Fatalf("blind promotion was offered: %+v", facts.Options)
					}
					return fmt.Sprintf(`{"goal":%q}`, answer), nil
				})
				ctx := WithLedgerChoices(t.Context(), tc.options)
				got := askScopedResident(ctx, NewResidentOnlyActorBrain(model), actorObservation{Options: tc.options})
				want := ""
				if answer == "option-1" {
					want = "keep"
				}
				if calls != 1 || got.Goal != want {
					t.Fatalf("answer %q resolved to %q, want %q and one call; calls=%d", answer, got.Goal, want, calls)
				}
			}
		})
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

func checkScopedLedgerCall2670(t *testing.T, c scope2670Call) scopedResidentFacts {
	t.Helper()
	if strings.Contains(c.prompt, scope2670Canary) || strings.Contains(c.body, scope2670Canary) {
		t.Fatal("private fixture reached the provider")
	}
	if strings.Contains(c.body, "wish/") {
		t.Fatal("raw wish ID reached the provider")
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
	return facts
}

func TestResidentAIScopeWorld2670(t *testing.T) {
	for _, name := range []string{"human_entries_then_legal_ledger", "illegal_choice", "expired_choice", "personal_budget", "ordinary_tell", "ordinary_nearby",
		"wish_original_order", "wish_reversed_order", "wish_expired", "wish_replaced"} {
		t.Run(name, func(t *testing.T) {
			w, db, _ := setup(t)
			checkScopeWorldPanics2670(t, w)
			client := &fakeClient{}
			const playerX, playerY = 633, 493
			c := newChar(t, db, scope2670Canary, fishingOutskirts, playerX, playerY)
			w.Enter(c, client)
			id := int(c.ID)
			m := &scope2670Model{seen: make(chan scope2670Call, 8), illegal: name == "illegal_choice"}
			wish := strings.HasPrefix(name, "wish_")
			if wish {
				m.kind = "wish_help_others"
			}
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
				if name == "wish_reversed_order" {
					slices.Reverse(l.Wishes)
				}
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
			if name == "ordinary_tell" || name == "ordinary_nearby" {
				checkScopeOrdinaryChat2670(t, w, client, id, e, name)
				return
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
				facts := checkScopedLedgerCall2670(t, call)
				if wish {
					var kinds []string
					for _, option := range facts.Options {
						if strings.HasPrefix(option.Kind, "wish_") {
							kinds = append(kinds, option.Kind)
						}
					}
					want := []string{"wish_reincarnate_and_level", "wish_help_others"}
					if name == "wish_reversed_order" {
						slices.Reverse(want)
					}
					if !slices.Equal(kinds, want) {
						t.Fatalf("wrong offered wish semantics/order: %v", kinds)
					}
				}
			case <-time.After(time.Second):
				t.Fatal("no autonomous ledger request")
			}
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			var completed bool
			w.Do(func() {
				if wish {
					checkScopeWishSettlement2670(t, w, e, peer, &now, name)
					completed = true
					return
				}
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
				completed = true
			})
			if !completed {
				t.Fatal("planner checks did not complete in World.Do")
			}
		})
	}
}

func checkScopeWishSettlement2670(t *testing.T, w *World, e, peer *entity, now *time.Time, name string) {
	t.Helper()
	r := e.aiActor.resident
	l := r.workLedger
	q := l.planner.pending
	if q == nil || !q.replied || q.reply != "wish/helper" || q.timedOut || l.wishWeight("helper") != 35 || l.wishWeight("rebirth") != 65 {
		t.Error("expected an unapplied, locally bound helper reply before changing the live fixture")
		return
	}
	intent := r.intent.Goal
	switch name {
	case "wish_expired":
		*now = q.deadline
	case "wish_replaced":
		// Replace the wish at the same position. A request-local alias must
		// never resolve to whatever happens to occupy that position now.
		at := slices.IndexFunc(l.Wishes, func(w residentWish) bool { return w.ID == "helper" })
		l.Wishes[at].ID = "wealth"
	}
	before := slices.Clone(l.Wishes)
	w.stepResidentLedgerPlanner(e)
	stats := w.aiActors.workLedgerStats.Model
	if l.planner.pending != nil || stats.Calls != 1 || e.char.Gold != 10000 {
		t.Error("expected one consumed pending request and no charge")
	}
	if name == "wish_expired" || name == "wish_replaced" {
		if l.planner.wish != "" || !slices.EqualFunc(l.Wishes, before, func(a, b residentWish) bool { return a.ID == b.ID && a.Weight == b.Weight }) ||
			stats.Wishes != 0 || stats.Dispatched != 0 || e.party != nil || r.intent.Goal != intent ||
			name == "wish_expired" && (stats.Timeout != 1 || stats.TimeoutReasons.AfterCallback != 1) ||
			name == "wish_replaced" && (stats.Stale != 1 || stats.StaleAfterCallback.Wish != 1) {
			t.Errorf("old reply changed the live plan or was not rejected for the expected reason: %+v", stats)
		}
		return
	}
	if l.planner.wish != "helper" || l.wishWeight("helper") != 65 || l.wishWeight("rebirth") != 35 ||
		stats.Wishes != 1 || stats.DispatchedFromWish != 1 || stats.Dispatched != 1 || stats.PartiesFormed != 1 ||
		r.intent.Goal != "team" || e.party == nil || peer.party != e.party {
		t.Errorf("wish priority did not lead to the original legal team action: %+v", stats)
	}
}

// World.Do shields the caller from panics in the world goroutine. Assert from
// the test goroutine so a callback that never reached its checks cannot pass.
func checkScopeWorldPanics2670(t *testing.T, w *World) {
	t.Helper()
	t.Cleanup(func() {
		if got := w.Panics(); got != 0 {
			t.Errorf("world swallowed %d panic(s)", got)
		}
	})
}

func checkScopeOrdinaryChat2670(t *testing.T, w *World, client *fakeClient, id int, e *entity, name string) {
	t.Helper()
	const reply = "synthetic-chat-reply-2670"
	var calls atomic.Int32
	seen := make(chan scope2670Call, 2)
	model := captureScopeHelp2670(func(_ context.Context, prompt, body string) (string, error) {
		calls.Add(1)
		seen <- scope2670Call{prompt: prompt, body: body}
		return `{"reply":"` + reply + `"}`, nil
	})
	w.Do(func() {
		w.UseAIActorBrain((&AIDialogue{model: model}).NewActorBrain())
		e.fs |= fsTell
	})
	client.take()
	promptTag := "附近聊天"
	message := e.name + " synthetic-nearby-message-2670?"
	if name == "ordinary_tell" {
		promptTag = AIActorTellPrompt(false)
		message = "synthetic-tell-message-2670"
		w.Chat(id, "near", "/tell "+e.name+" "+message, colorWhite, 1)
	} else {
		w.Chat(id, "near", message, colorWhite, 1)
	}
	select {
	case call := <-seen:
		var input actorObservation
		if err := json.Unmarshal([]byte(call.body), &input); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(call.prompt, promptTag) || input.Message != message {
			t.Fatal("ordinary chat did not call the fake provider with the correct entry and synthetic message")
		}
	case <-time.After(time.Second):
		t.Fatal("ordinary chat did not call the fake provider")
	}
	waitActorCondition(t, w, func() bool { return !e.aiActor.chatting })
	if calls.Load() != 1 || !slices.ContainsFunc(client.take(), func(m proto.Message) bool {
		chat, ok := m.(*proto.ChatMsg)
		return ok && strings.Contains(chat.Text, reply)
	}) {
		t.Fatal("ordinary chat did not deliver exactly one model reply")
	}
}

func TestResidentAIScopeExchange2670(t *testing.T) {
	type settlement struct {
		kind, decider string
		id, box       int
		price, net    float64
	}
	var noModel settlement
	for _, mode := range []string{"no_model", "resident", "ordinary_busy"} {
		t.Run(mode, func(t *testing.T) {
			w, p, e, now := residentExchangeFixture(t)
			checkScopeWorldPanics2670(t, w)
			if p == nil || e == nil {
				t.Fatal("exchange fixture did not place a resident")
			}
			m := &scope2670Model{seen: make(chan scope2670Call, 8)}
			busy := mode == "ordinary_busy"
			var completed bool
			var got settlement
			w.Do(func() {
				w.UseAIDialogue(t.Context())
				switch mode {
				case "resident":
					w.UseAIActorBrain(NewResidentOnlyActorBrain(m))
				case "ordinary_busy":
					brain := (&AIDialogue{model: m}).NewActorBrain()
					brain.decisions <- struct{}{} // a genuinely occupied admission slot
					w.UseAIActorBrain(brain)
				}
				r := p.resident
				stage := 0
				r.ledger.GiftStage, r.ledger.GiftPick = &stage, 0
				if !w.residentAtExchangeCounter(e) || len(w.residentGiftEligible(w.residentPetCatalog(), stage)) == 0 {
					t.Error("fixture needs an exchange counter and an eligible gift")
					return
				}
				free := e.pets.freeCount()
				gift := w.stepResidentGiftPet(e)
				if busy {
					if gift || r.ledger.GiftStage != &stage || e.pets.freeCount() != free || !r.nextGift.Equal(now.Add(residentSpendRetryGap)) {
						t.Error("ordinary busy brain must leave the gift pending for the original retry")
					}
				} else if !gift || r.ledger.GiftStage != nil || e.pets.freeCount() != free-1 || !r.nextGift.IsZero() {
					t.Error("no applicable model must grant one gift immediately without scheduling a retry")
				}
				if r.spendPending || r.ledger.Spent != 0 {
					t.Error("gift must neither hold a model slot nor spend points")
				}

				// Use identical strong battle pets for the spend control: a
				// fix for a missing/weak pet would also pass on the busy path.
				e.pets = parsePets("")
				pet := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[1], e.char.Level, 10), e.char.ID)
				e.pets.Battle, e.pets.Pets[0] = 0, pet
				r.training.points = 2000
				_, kind := w.residentSpendTrigger(e)
				risk := w.residentSpendRisk(e)
				if kind != spendTriggerSurplus || risk.Trigger || w.residentSpendShortfall(e, kind, risk) != "" {
					t.Error("fixture must offer discretionary surplus only, not a shortfall")
					return
				}
				before, freePets, freeBag := r.netPoints(), e.pets.freeCount(), w.freeBagSlots(e)
				spent := w.stepResidentBehaviorSpend(e)
				funnel := w.aiActors.spendFunnel
				if funnel.AskedModel != 0 || r.spendPending || r.spendRoom != nil || funnel.Considered.Surplus != 1 || funnel.Fallback != 1 {
					t.Error("surplus did not complete the local exchange decision")
				}
				if busy {
					if spent || len(r.ledger.Entries) != 0 || r.netPoints() != before || funnel.ModelBusy != 1 || funnel.FallbackNone != 1 ||
						freePets != e.pets.freeCount() || freeBag != w.freeBagSlots(e) || !r.nextBehaviorSpend.Equal(now.Add(residentSpendRetryGap)) {
						t.Error("ordinary busy brain must defer a discretionary purchase")
					}
				} else if !spent || len(r.ledger.Entries) != 1 || funnel.ModelBusy != 0 || funnel.FallbackNone != 0 || funnel.Exchanged != 1 {
					t.Error("no applicable model must settle a discretionary purchase without recording model busy")
				} else {
					last := r.ledger.Entries[0]
					got = settlement{last.Kind, last.Decider, last.ID, last.Box, last.Price, r.netPoints()}
					if last.Price <= 0 || r.ledger.Spent != last.Price || r.netPoints() != before-last.Price || last.Decider != "规则" {
						t.Error("local exchange did not actually debit the expected points")
					}
					if last.Box != 0 {
						if w.countItem(e, last.Box) != 1 || e.pets.freeCount() != freePets {
							t.Error("the charged pet box was not delivered as a box")
						}
					} else if last.Kind == "item" {
						if w.countItem(e, last.ID) != 1 || e.pets.freeCount() != freePets {
							t.Error("the charged item was not delivered")
						}
					} else if e.pets.freeCount() != freePets-1 || !slices.ContainsFunc(e.pets.Pets[:], func(pet *Pet) bool {
						return pet != nil && pet.TempNo == last.ID && pet.Level == 1
					}) {
						t.Error("the charged pet was not delivered")
					}
				}
				completed = true
			})
			if !completed || m.calls.Load() != 0 || w.Panics() != 0 {
				t.Fatal("exchange callback did not complete without a model or world panic")
			}
			if mode == "no_model" {
				noModel = got
			} else if mode == "resident" && (noModel.price <= 0 || got != noModel) {
				t.Errorf("resident settlement %+v differs from no-model settlement %+v", got, noModel)
			}
		})
	}
}
