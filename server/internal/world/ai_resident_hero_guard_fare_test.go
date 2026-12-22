package world

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentGuardFare(t *testing.T) {
	for _, mode := range []string{"same", "small", "strong", "early", "reload", "held", "gate", "other", "cancel", "complete", "stale", "win", "escape", "otherGuard", "house", "poor"} {
		t.Run(mode, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				w.rnd = rand.New(rand.NewPCG(32, 99))
				plan := activityPlanByID(t, "hero-island-entry")
				r := e.aiActor.resident
				r.circuit = w.fishingResidentCircuit()
				w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: &residentHeroIslandEntryScript}
				w.aiActors.scripts[residentHeroIslandEntryScript.ID] = &residentHeroIslandEntryScript
				e.inv = &inventory{}
				shell := w.newItem(g.Items[2414])
				w.addItem(e.inv, shell)
				e.setEventNow(2)
				e.setEventDone(4)
				e.setEventNow(63)
				e.char.Level, e.char.Gold, e.noenemy = 125, 100000, 1
				e.char.HP, e.char.MP = w.maxHPMP(e)
				low := w.petAt(e, e.pets.Battle)
				low.VariableAI = 10000
				veteran := *low
				for veteran.Level < 125 {
					w.petLevelUp(&veteran)
					veteran.Level++
				}
				veteran.HP = w.petMaxHP(&veteran)
				e.pets.Pets[2] = &veteran
				offer := w.residentFeatherOffer(e, fishingVillage, "feather:1000", e.char.Gold)
				if offer.shop == nil {
					t.Error("missing counter")
					return
				}
				c := residentCounter(offer.shop)
				w.placeOnFloor(e, fishingVillage, c.x, c.y, 0)
				if quote, ok := w.residentQuestTravelQuote(e, plan); !ok || quote.cost != 7500 {
					t.Error("missing pre-loss quote")
					return
				}
				var guard *entity
				for _, n := range w.floors[5510] {
					if heroRescueGuard(n) {
						guard = n
						break
					}
				}
				if guard == nil {
					t.Error("missing guardian")
					return
				}
				if mode == "small" && !w.requestPetState(e, 2, "battle") {
					t.Error("missing initial escort")
					return
				}
				build := w.residentTrainingLoadout(e)
				ft := &fight{room: &battleRoom{npc: guard, members: []*entity{e}}, initialTrainingLoadout: &build}
				if mode == "otherGuard" {
					ft.room.npc = offer.shop
				}
				if mode == "escape" {
					w.noteHeroGuardOutcome(e, ft, "escape")
				} else {
					w.noteHeroGuardOutcome(e, ft, "lose")
				}
				if mode == "win" {
					w.noteHeroGuardOutcome(e, ft, "win")
				}
				*now = now.Add(residentScriptDeathHold)
				switch mode {
				case "reload":
					raw, err := json.Marshal(w.aiActorSnapshot(e, e.char))
					var saved aiActorSave
					if err != nil || json.Unmarshal(raw, &saved) != nil || saved.HeroGuard == nil {
						t.Error("lost guard record")
						return
					}
					r.heroGuard = nil
					r.restoreTravelFees(&saved, *now)
				case "small":
					// A gain that passes the single-stat check without a meaningful overall gain.
					r.heroGuard.Build.Attack -= max(8, build.Attack/8)
					if !build.improvesOn(r.heroGuard.Build) || build.clearlyStrongerThan(r.heroGuard.Build) {
						t.Error("invalid small improvement")
						return
					}
				case "strong", "early", "poor":
					if !w.requestPetState(e, 2, "battle") || !w.residentTrainingLoadout(e).clearlyStrongerThan(build) {
						t.Error("missing escort upgrade")
						return
					}
					if mode == "early" {
						*now = now.Add(-time.Second)
					}
					if mode == "poor" {
						e.char.Gold = 7500
					}
				case "held":
					w.addItem(e.inv, w.newItem(offer.good.def))
					if !w.pursueResidentActivity(e, plan.ID) || e.floor != 1000 || e.char.Gold != 100000 || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
						t.Errorf("held ticket blocked: %s", e.aiActor.goal)
					}
					return
				case "gate":
					w.placeOnFloor(e, 1000, 70, 48, 0)
					started := w.startResidentActivityScript(e, &residentHeroIslandEntryScript, plan.ID)
					if !started || e.floor != 500 || e.char.Gold != 100000 || !w.hasItem(e, 2414) {
						t.Errorf("free gate blocked: %s", e.aiActor.goal)
					}
					return
				case "other":
					// Same route and prerequisites, change only the task identity.
					plan.ID = "test-other-feather-quest"
				case "cancel":
					e.clearEventNow(63)
				case "complete":
					e.setEventDone(63)
				case "stale":
					*now = now.Add(residentScriptFailMemory - residentScriptDeathHold)
				case "house":
					w.placeOnFloor(e, 2006, 20, 16, 0)
					step, ok := w.residentActivityStep(e, plan)
					remedies, gap := w.residentActivityStartCheck(e, plan, step)
					if !ok || gap == nil || gap.Kind != shortfallGate || len(remedies) != 0 {
						t.Error("preparation bypassed hold")
					}
					return
				}
				blocked := mode == "same" || mode == "small" || mode == "reload" || mode == "early" || mode == "poor"
				gold, roster := e.char.Gold, e.pets.Pets
				started := w.stepResidentQuestTravel(e, plan)
				count := w.residentQuestFeatherCount(e, "feather:1000")
				if blocked && (started || e.char.Gold != gold || count != 0) || !blocked && (!started || e.char.Gold != gold-7500 || count != 1) {
					t.Errorf("started=%t debit=%d count=%d goal=%s", started, gold-e.char.Gold, count, e.aiActor.goal)
				}
				if e.pets.Pets != roster || e.inv[data.EquipSlots] != shell {
					t.Error("protected assets moved")
				}
			})
		})
	}
}
