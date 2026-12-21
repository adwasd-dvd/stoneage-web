package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestHeroQuestEscort(t *testing.T) {
	for _, mode := range []string{"escort", "weaker", "practice", "script", "protected", "hurt", "cooldown", "second", "current"} {
		t.Run(mode, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				*now = time.Unix(saEra+3700, 0)
				w.rnd = rand.New(rand.NewPCG(32, 99))
				w.EnableResidentPacing()
				plan := activityPlanByID(t, "hero-island-entry")
				p := &residentHeroIslandEntryScript

				w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p, heroIslandRescuePlan: &residentHeroIslandRescueScript, heroWaterStonePlan: &residentHeroWaterStoneScript}
				for _, program := range w.aiActors.activityScripts {
					w.aiActors.scripts[program.ID] = program
				}
				r := e.aiActor.resident
				r.circuit = w.fishingResidentCircuit()
				r.nextGearSupply = now.Add(time.Hour)
				e.inv = &inventory{}
				e.inv[data.EquipSlots] = w.newItem(g.Items[2414])
				e.setEventNow(2)
				e.setEventDone(4)
				e.char.Hometown = 1
				e.char.Level, e.char.Gold, e.noenemy = 125, 110000, 1
				e.char.HP, e.char.MP = w.maxHPMP(e)
				low := w.petAt(e, e.pets.Battle)
				low.VariableAI = 10000
				// Exercise native growth, not a starter with only its level overwritten.
				veteran := *low
				for veteran.Level < 125 {
					w.petLevelUp(&veteran)
					veteran.Level++
				}
				veteran.HP = w.petMaxHP(&veteran)
				e.pets.Pets[2] = &veteran
				if w.residentQuestTravelPet(e) != 2 || w.petAt(e, e.pets.Battle) != low {
					t.Error("invalid escort fixture")
					return
				}
				offer := w.residentFeatherOffer(e, e.floor, "feather:1000", maxGold(e.char.Trans))
				if offer.shop == nil {
					t.Error("missing ticket counter")
					return
				}
				goal := residentCounter(offer.shop)
				x, y := e.x, e.y
				for _, dir := range w.aiResidentPath(e, goal) {
					x += MOVE[dir][0]
					y += MOVE[dir][1]
				}
				w.placeOnFloor(e, fishingVillage, x, y, 0)
				entry := residentBid{Goal: "quest", Quest: plan.ID, Script: p.ID}
				w.setResidentIntentRanking(e, entry.Goal, "hero", &[13]residentBid{entry}, nil)
				if !w.stepResidentQuestTravel(e, plan) || e.char.Gold != 102500 {
					t.Errorf("purchase failed %d", e.char.Gold)
					return
				}
				if w.petAt(e, e.pets.Battle) != low {
					t.Error("ticket purchase changed the selected pet")
					return
				}
				ride := e.pets.Ride
				switch mode {
				case "second":
					extra := veteran
					extra.KatanCatch = true
					extra.Vital += 10000
					extra.HP = w.petMaxHP(&extra)
					e.pets.Pets[3] = &extra
				case "current":
					low.KatanCatch = true
				case "weaker":
					veteran = *low
					veteran.Level = 125
				case "practice":
					r.practicePet = low
				case "script":
					r.script = &residentScriptRun{battleChosen: true}
				case "protected":
					veteran.KatanCatch = true
				case "hurt":
					veteran.HP = 1
				case "cooldown":
					e.assist.petSwap.last = *now
				}
				step, ok := w.residentActivityStep(e, plan)
				if !ok || step.Target.Action != "feather" || !w.executeResidentActivity(e, plan, step) || e.floor != 1000 {
					t.Errorf("flight failed action=%s floor=%d", step.Target.Action, e.floor)
					return
				}
				want := low
				if mode == "escort" || mode == "second" {
					want = &veteran
				}
				if w.petAt(e, e.pets.Battle) != want || e.pets.Ride != ride || !w.hasItem(e, 2414) || w.residentQuestFeatherCount(e, "feather:1000") != 0 || e.char.Gold != 102500 {
					t.Errorf("wrong escort, balance or supplies after flight, battle slot %d", e.pets.Battle)
					return
				}
				if mode != "escort" {
					return
				}
				e.noenemy = 0
				w.Rules.EncounterRate = 12
				w.rnd = rand.New(rand.NewPCG(3, 99))
				for range 360 {
					*now = now.Add(time.Second)
					w.stepAIActors(*now, true, false, false)
					if e.fight != nil && e.floor == plan.CompletionFloor {
						pf := e.fight.b.F[e.fight.slot+5]
						if pf == nil || pf.PetIndex != 2 || pf.Level != 125 {
							t.Error("first island battle used the wrong pet")
						}
						return
					}
				}
				t.Errorf("no island encounter floor=%d gate=%v", e.floor, e.eventNow(63))
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
