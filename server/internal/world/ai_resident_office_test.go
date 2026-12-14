package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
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
		if !slices.Equal(w.playerAssistSpendItems(e, plan), []int{20214}) {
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
		// The return trip is a separate route.
		w.placeOnFloor(e, 2000, 46, 72, 0)
		if !slices.Equal(w.playerAssistSpendItems(e, plan), []int{20198}) {
			t.Error("incorrect last hand-in")
		}
		now = now.Add(time.Minute)
		w.pursueResidentActivity(e, plan.ID)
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

	for _, mode := range []string{"ready", "missing", "unaccepted"} {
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
				p := w.aiActors.scripts[officeWalkID]
				if p == nil {
					t.Error("no program")
					return
				}
				w.chooseResidentIntent(e)
				r := e.aiActor.resident
				b := residentSelectedBid(r.intent)
				offer, score := w.residentScriptOffer(e, w.residentDecisionState(e))
				t.Logf("offer=%t score=%.2f chosen=%s office=%t shortfalls=%d", offer == p, score, b.Goal, b.Script == p.ID, len(w.scriptShortfalls(e, p)))
				if mode != "ready" {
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
