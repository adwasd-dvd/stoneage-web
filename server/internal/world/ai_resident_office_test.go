package world

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestOfficeActivityStages(t *testing.T) {
	w, _, g := setup(t)
	plan, ok := playerAssistPlan("quest:lumberjack-office")
	if !ok {
		t.Fatal("missing office follow-up")
	}
	w.Do(func() {
		e := contractTestResident(t, w, 7024, 16, 4)
		e.char.Level = 100
		e.inv[data.EquipSlots] = w.newItem(g.Items[20214])
		if _, active := w.residentActivityStep(e, plan); active {
			t.Error("unaccepted job")
		}
		e.setEventNow(115)
		for _, ev := range []int{4, 81, 112, 113, 114} {
			e.setEventDone(ev)
		}
		for _, ev := range []int{4, 81, 112, 113, 114} {
			e.clearEvent(ev)
			if _, active := w.residentActivityStep(e, plan); active {
				t.Errorf("office challenge despite missing event %d", ev)
			}
			e.setEventDone(ev)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		if !w.pursueResidentActivity(e, plan.ID) || e.fight == nil {
			t.Error("missing director fight")
			return
		}
		// Exercise the native victory transition without measuring combat strength.
		for _, f := range e.fight.b.F {
			if f != nil && !f.Player {
				f.HP = 0
			}
		}
		w.endBattle(e.fight.room, e.fight.slot/battle.SideOffset)
		if e.floor != 7015 {
			t.Errorf("office victory landed at %d", e.floor)
			return
		}
		if !slices.Equal(w.playerAssistSpendItems(e, plan), []int{20214, 20198}) {
			t.Error("incorrect first hand-in")
		}
		for range 35 {
			now = now.Add(2 * time.Second)
			e.stepTokens = StepBurst
			w.pursueResidentActivity(e, plan.ID)
			if w.hasItem(e, 20198) {
				break
			}
		}
		if w.hasItem(e, 20214) || !w.hasItem(e, 20198) {
			t.Errorf("missing letter after exchange at (%d,%d)", e.x, e.y)
			return
		}
		if step, ok := w.residentActivityStep(e, plan); !ok || step.Blocked == "" || step.Lack == nil || step.Lack.Name != "feather:2000" {
			t.Errorf("missing ticket should block return: %+v", step)
		}
		ticket := officeReturnTicket(w, e)
		if ticket == 0 {
			t.Error("missing return ticket")
			return
		}
		ready, ok := w.residentActivityStep(e, plan)
		if !ok || ready.Blocked != "" || ready.Target.Action != "feather" {
			t.Error("expected ready return")
			return
		}
		e.inv[data.ItemSlots-1] = w.newItem(g.Items[fishingFreight.cargo])
		if step, ok := w.residentActivityStep(e, plan); !ok || step.Blocked != freightFeatherAdvice || step.Lack != nil {
			t.Errorf("cargo mistaken for missing feather: %+v", step)
		}
		if w.executeResidentActivity(e, plan, ready) || e.floor != 7015 || !w.hasItem(e, ticket) || !w.hasItem(e, 20198) || !residentHasFreight(e) {
			t.Error("resident departed with cargo")
		}
		for _, mic := range []int{2609, 2704} {
			e.inv[data.ItemSlots-1] = w.newItem(g.Items[mic])
			if step, ok := w.residentActivityStep(e, plan); !ok || step.Blocked == "" {
				t.Errorf("unsafe return offered with %d", mic)
			}
			if w.executeResidentActivity(e, plan, ready) || e.floor != 7015 || !w.hasItem(e, mic) || !w.hasItem(e, ticket) || !w.hasItem(e, 20198) {
				t.Errorf("unsafe return with %d", mic)
				return
			}
		}
		e.inv[data.ItemSlots-1] = w.newItem(g.Items[20198])
		if step, ok := w.residentActivityStep(e, plan); ok && step.Blocked == "" {
			t.Error("duplicate letter should block departure")
		}
		e.inv[data.ItemSlots-1] = nil
		now = now.Add(time.Minute)
		if !w.pursueResidentActivity(e, plan.ID) || e.floor != 2000 || w.hasItem(e, ticket) || !w.hasItem(e, 20198) {
			t.Errorf("resident return failed floor=%d ticket=%d", e.floor, ticket)
			return
		}
		if !slices.Equal(w.playerAssistSpendItems(e, plan), []int{20214, 20198}) {
			t.Error("incorrect last hand-in")
		}
		original := e.inv[data.EquipSlots+1]
		e.inv[data.EquipSlots+1] = w.newItem(g.Items[20185])
		if _, active := w.residentActivityStep(e, plan); active {
			t.Error("cannot turn in while carrying the reward")
		}
		e.inv[data.EquipSlots+1] = original
		for i := 0; i < 100 && !e.eventDone(115); i++ {
			now = now.Add(2 * time.Second)
			e.stepTokens = StepBurst
			w.pursueResidentActivity(e, plan.ID)
		}
		if w.hasItem(e, 20198) || !w.hasItem(e, 20185) || !e.eventDone(115) {
			t.Error("final hand-in did not complete event 115")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// This exercise uses a generated route library. The native stage tests above
// also run without the external library.
func TestResidentChoosesOfficeWalk(t *testing.T) {
	catalog := os.Getenv("STONEAGE_OFFICE_TEST_CATALOG")
	if catalog == "" {
		t.Skip("requires the generated catalog with the verified office walk")
	}

	for _, mode := range []string{"single", "group", "lost-ticket", "wrong-ticket", "no-ticket", "microphone", "missing", "unaccepted"} {
		t.Run(mode, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.aiActors.workLedger = residentLedgerOn
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 7407, 22, 7)
				e.char.Level = 100
				e.char.Gold = 30000
				e.char.HP = -1
				e.char.MP = 999
				for _, ev := range []int{4, 81, 112, 113, 114} {
					e.setEventDone(ev)
				}
				if mode != "unaccepted" {
					e.setEventNow(115)
				}
				if mode != "missing" {
					e.inv[data.EquipSlots] = w.newItem(g.Items[20214])
				}
				if mode != "no-ticket" {
					from, to := 2000, 2000
					if mode == "group" {
						from = 1000
					}
					if mode == "wrong-ticket" {
						to = 1000
					}
					offer := w.playerFeatherOfferAt(e, from, to)
					if offer.shop == nil {
						t.Error("no return feather sold")
						return
					}
					if mode == "single" && offer.good.def.ID != 13062 || mode == "group" && offer.good.def.ID != 13042 {
						t.Errorf("unexpected merchant ticket %d", offer.good.def.ID)
					}
					e.inv[data.EquipSlots+1] = w.newItem(offer.good.def)
				}
				if mode == "microphone" {
					e.inv[data.EquipSlots+2] = w.newItem(g.Items[2609])
				}
				p := w.aiActors.scripts[officeWalkID]
				if p == nil {
					t.Error("no program")
					return
				}
				if mode == "no-ticket" {
					player := *e
					player.aiActor = nil
					entry := w.playerTrainingEntry(&player, w.importedAssistRoutes[p.ID])
					if entry.Reason != "" || !strings.Contains(entry.Purpose, "返程建议") {
						t.Errorf("expected optional return advice, reason=%q purpose=%q", entry.Reason, entry.Purpose)
					}
				}
				w.chooseResidentIntent(e)
				r := e.aiActor.resident
				b := residentSelectedBid(r.intent)
				offer, score := w.residentScriptOffer(e, w.residentDecisionState(e))
				t.Logf("offer=%t score=%.2f chosen=%s office=%t shortfalls=%d", offer == p, score, b.Goal, b.Script == p.ID, len(w.scriptShortfalls(e, p)))
				if mode == "lost-ticket" {
					e.inv[data.EquipSlots+1] = nil
					if b.Script != p.ID || w.runResidentScoredAction(e, b) || r.sharedAssist != nil || e.floor != 7407 {
						t.Error("stale decision started without ticket")
					}
					return
				}
				if mode != "group" && mode != "single" {
					if b.Script == p.ID || offer == p {
						t.Error("offered before ready")
					}
					return
				}
				if b.Script != p.ID || !w.runResidentScoredAction(e, b) {
					t.Error("office not selected and started")
					return
				}
				if r.sharedAssist == nil {
					t.Error("expected shared assistant")
					return
				}
				for i := 0; i < 4000; i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if r.sharedAssist != nil {
						w.tickPlayerAssistTasks()
						w.stepResidentSharedAssist(e)
					} else if r.script != nil {
						w.stepResidentScript(e)
					} else {
						break
					}
				}
				t.Log(e.floor, e.x, e.y)
				next := residentSelectedBid(r.intent)
				t.Logf("next=%s %s", next.Goal, next.Quest)
				if next.Quest != "lumberjack-office" || !w.runResidentScoredAction(e, next) || e.fight == nil {
					t.Error("missing native battle")
				}
				if _, ticket := w.playerHeldFeather(e, 2000); ticket == nil {
					t.Error("return ticket spent on approach")
				}
				if e.floor != 7024 || e.x != 16 || e.y != 4 || !w.hasItem(e, 20214) {
					t.Error("did not arrive")
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

func TestOfficePlayerConsent(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "office-consent")
	const job = "quest:lumberjack-office"
	var ticket int
	plan, _ := playerAssistPlan(job)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 7024, 16, 4, 0)
		e.char.Level = 100
		for _, ev := range []int{4, 81, 112, 113, 114} {
			e.setEventDone(ev)
		}
		e.setEventNow(115)
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[20214])
	})
	for _, items := range [][]int{nil, {20214}, {20198}} {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: job, Action: "start", ConfirmItems: items})
		w.Do(func() {
			e := w.players[id]
			if e.assistTask != nil || e.fight != nil || !w.hasItem(e, 20214) {
				t.Error("partial consent accepted")
			}
		})
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: job, Action: "start", ConfirmItems: []int{20214, 20198}})
	w.Do(func() {
		e := w.players[id]
		tick := func() { *now = now.Add(2 * time.Second); e.stepTokens = StepBurst; w.tickPlayerAssistTasks() }
		for range 4 {
			if e.fight == nil {
				tick()
			}
		}
		if e.fight == nil {
			t.Error("no player battle")
			return
		}
		for _, f := range e.fight.b.F {
			if f != nil && !f.Player {
				f.HP = 0
			}
		}
		w.endBattle(e.fight.room, e.fight.slot/battle.SideOffset)
		if e.floor != 7015 {
			t.Error("wrong post-fight floor")
			return
		}
		step, ok := w.playerActivityStep(e, plan)
		if !ok || step.DialogueEvent != -1 || step.DialogueType != "exchange" {
			t.Error("unexpected exchange")
		}
		if _, learnable := learnedActivityForStep(plan, step); learnable {
			t.Error("learned exchange bypass")
		}
		e.inv[data.EquipSlots+1] = w.newItem(w.game.Items[20214])
		if dup, ok := w.playerActivityStep(e, plan); ok && dup.Blocked == "" {
			t.Error("duplicate hand-in permitted")
		}
		e.inv[data.EquipSlots+1] = nil
		for range 6 {
			if !w.hasItem(e, 20198) {
				tick()
			}
		}
		if !w.hasItem(e, 20198) || w.hasItem(e, 20214) {
			t.Error("player exchange failed")
		}
		if step, ok := w.playerActivityStep(e, plan); !ok || step.Blocked == "" || step.Lack == nil || step.Lack.Name != "feather:2000" {
			t.Errorf("expected return ticket hint: %+v", step)
		}
		ticket = officeReturnTicket(w, e)
		e.inv[data.ItemSlots-1] = w.newItem(w.game.Items[fishingFreight.cargo])
		if step, ok := w.playerActivityStep(e, plan); !ok || step.Blocked != freightFeatherAdvice || step.Lack != nil {
			t.Errorf("player cargo mistaken for missing feather: %+v", step)
		}
		e.inv[data.ItemSlots-1] = nil
		tick()
		if ticket == 0 || e.assistTask == nil || e.assistTask.state != "paused" || !w.hasItem(e, ticket) || e.floor != 7015 {
			t.Errorf("unconfirmed departure %d ticket=%d", e.floor, ticket)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < 100 && !e.eventDone(115); i++ {
			*now = now.Add(2 * time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.floor != 2000 || w.hasItem(e, ticket) || !e.eventDone(115) || !w.hasItem(e, 20185) || w.hasItem(e, 20198) {
			t.Errorf("player return failed floor=%d pos=%d,%d", e.floor, e.x, e.y)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

func officeReturnTicket(w *World, e *entity) int {
	id := 0
	for i, def := range w.game.Items {
		if playerFeatherFits(e, def, 2000) && (id == 0 || i < id) {
			id = i
		}
	}
	if id != 0 {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
	}
	return id
}
