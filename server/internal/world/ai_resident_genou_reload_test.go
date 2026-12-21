package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// One ticket is already held. Exercise the purchase and both cold
// boundaries with the ordinary resident loop, including optional gear.
func TestGenouReload(t *testing.T) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("requires resident scripts")
	}
	for _, mode := range []string{"before", "after", "both"} {
		for _, steps := range []int{8, 12} {
			for _, cash := range []int{733, 30733} {
				t.Run(fmt.Sprintf("%s_%d_%d", mode, steps, cash), func(t *testing.T) { runGenouReload(t, steps, cash, mode) })
			}
		}
	}
	for _, mode := range []string{"expired", "reward", "reserve", "death", "full", "cancel", "redirect", "wrongProgram", "onwardReward"} {
		t.Run(mode, func(t *testing.T) { runGenouReload(t, 8, 30733, mode) })
	}
}

func runGenouReload(t *testing.T, steps, finalCash int, mode string) {
	t.Helper()

	w, _, g := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "on")
		*now = time.Unix(saEra+3700, 0)
		w.rnd = rand.New(rand.NewPCG(32, 99))
		w.EnableResidentPacing()
		if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Error("catalog missing")
			return
		}
		const id = "genou-cave"
		const ticket = "feather:1400"
		p := w.aiActors.activityScripts[id]
		if p == nil {
			t.Error("missing program")
			return
		}
		plan := activityPlanByID(t, id)
		w.aiActors.activityScripts = map[string]*activities.Script{id: p}
		w.aiActors.scripts = map[string]*activities.Script{p.ID: p, residentFreightScript.ID: &residentFreightScript}
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		r.nextGearSupply = now.Add(time.Hour)
		e.inv = &inventory{}
		reward := w.newItem(g.Items[2414])
		reward.QuestReward = true
		w.addItem(e.inv, reward)
		e.setEventDone(4)
		e.char.Hometown, e.char.Elder = 1, -1
		e.char.Level, e.noenemy = 104, 1
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 104, 10000
		pet.HP = w.petMaxHP(pet)
		pet.FreeName = "genou-test"
		offer := w.residentFeatherOffer(e, e.floor, ticket, maxGold(e.char.Trans))
		if offer.shop == nil || offer.good.price != 7500 {
			t.Error("quote missing")
			return
		}
		w.addItem(e.inv, w.newItem(offer.good.def))
		e.char.Gold = finalCash + offer.good.price
		fare, ok := w.residentQuestTravelQuote(e, plan)
		if !ok || fare.cost != offer.good.price {
			t.Errorf("quote=%d ok=%t record=%t cash=%d", fare.cost, ok, w.residentQuestRecordInVillage(e), w.residentProtectedGold(e))
			return
		}
		goal := residentCounter(offer.shop)
		path := w.aiResidentPath(e, goal)
		x, y := e.x, e.y
		for _, dir := range path[:max(0, len(path)-steps)] {
			x += MOVE[dir][0]
			y += MOVE[dir][1]
		}
		w.placeOnFloor(e, fishingVillage, x, y, 0)
		w.aiActors.activeScriptTrials = 6
		w.observeResidentWorkLedger(e)
		bid := residentBid{Goal: "quest", Quest: id, Script: p.ID}
		w.setResidentIntentRanking(e, bid.Goal, "test", &[13]residentBid{bid}, nil)

		until := r.intent.Until
		reload := func(stage string) bool {
			old, prev := w, e
			if !old.Flush(8 * time.Second) {
				t.Error("flush timeout")
				return false
			}
			raw, err := old.db.GetKV(t.Context(), e.aiActor.key)
			var state aiActorSave
			if err != nil || json.Unmarshal([]byte(raw), &state) != nil {
				t.Error("bad save")
				return false
			}
			if state.Intent != nil || (state.ScriptCheckpoint != nil) != (stage == "walk") || (state.GenouTrip != nil) != (stage != "walk") {
				t.Errorf("%s: wrong checkpoint or purchase bid persisted", stage)
				return false
			}
			if trip := state.GenouTrip; trip != nil && (!trip.Until.Equal(until) || trip.Script != p.ID || (trip.DepartureItem != 0) != (stage == "paid")) {
				t.Error("wrong trip stage or deadline")
				return false
			}
			if mode == "expired" {
				*now = until
			}
			next := New(old.game, old.db, old.log, 1)
			t.Cleanup(func() {
				if !next.Flush(8 * time.Second) {
					t.Error("reload save timeout")
				}
				close(next.saves)
			})
			w = next
			w.now = func() time.Time { return *now }
			w.UseAIDialogue(t.Context())
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error("load failed")
				return false
			}
			w.EnableAIResidentExpeditions()
			w.EnableResidentPacing()
			w.RecordAIHistory = true
			w.Rules.EncounterRate, w.Rules.DropRate = old.Rules.EncounterRate, old.Rules.DropRate
			w.rnd = old.rnd
			w.aiActors.workLedger = residentLedgerOn
			w.aiActors.activityScripts = old.aiActors.activityScripts
			w.aiActors.scripts = old.aiActors.scripts
			w.aiActors.activeScriptTrials = old.aiActors.activeScriptTrials
			if stage == "walk" {
				w.aiActors.activeScriptTrials-- // The saved resident no longer occupies a slot.
			}
			a := w.aiActors.profiles[aiCompanionProfiles]
			w.startAIResident(a)
			e = a.entity
			if e == nil || e.floor != prev.floor || e.inv.String() != prev.inv.String() || e.char.Gold != prev.char.Gold {
				t.Errorf("%s assets differ", stage)
				return false
			}
			r = a.resident
			trip := r.intent.genouReload
			if (trip != nil) != (stage != "walk" && mode != "expired") || r.intent != (residentIntent{genouReload: trip}) {
				t.Errorf("%s: restored an order or lost the free step", stage)
				return false
			}
			return true
		}
		// Controlled guard probes do not let an unrelated fresh ranking act.
		guard := mode != "after" && mode != "before" && mode != "both" && mode != "full"
		purchase, land, start, continued := -1, -1, -1, -1
		for sec := 0; sec <= 95; sec++ {
			if sec > 0 {
				*now = now.Add(time.Second)
			}
			if sec == 30 && mode != "full" {
				w.aiActors.activeScriptTrials = 5
			}
			old, x0, y0, cash := e.floor, e.x, e.y, e.char.Gold
			e.stepTokens = 2
			w.stepAIActors(*now, true, false, false)
			count := w.residentQuestFeatherCount(e, ticket)
			if e.char.Gold != cash {
				if purchase >= 0 || e.char.Gold != finalCash || count != 2 {
					t.Errorf("unexpected payment at %d delta=%d", sec, e.char.Gold-cash)
					return
				}
				purchase = sec
				if mode != "after" && !reload("paid") {
					return
				}
				if guard {
					switch mode {
					case "expired": // Checked during login.
					case "cancel":
						r.intent = residentIntent{}
					case "redirect":
						r.intent = residentIntent{Goal: "explore", Until: until}
					case "death":
						r.nativeRouteFees = map[string]time.Time{genouDeathHoldKey: until.Add(time.Minute)}
					case "reward", "onwardReward":
						slot, f := w.residentScriptNamedItem(e, ticket)
						if mode == "onwardReward" {
							for i, it := range e.inv {
								if i != slot && it != nil && it.ID == f.ID {
									f = it
									break
								}
							}
						}
						f.QuestReward = true
					case "reserve":
						e.char.Gold = w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) - 1
					case "wrongProgram":
						r.intent.genouReload.Script = "changed"
					}
					cash, bag, floor := e.char.Gold, e.inv.String(), e.floor
					*now = e.aiActor.nextStep
					e.stepTokens = 2
					w.stepAIActors(*now, true, false, false)
					if e.char.Gold != cash || e.inv.String() != bag || e.floor != floor || r.intent.genouReload != nil || r.script != nil && r.script.activityID == id {
						t.Error("ineligible departure or changed assets")
					}
					return
				}
			}
			if land < 0 && e.floor == plan.StartFeather {
				land = sec
				if mode != "before" && !reload("landing") {
					return
				}
			}
			if land >= 0 && count != 1 {
				t.Error("lost onward ticket")
				return
			}
			if r.script != nil && r.script.activityID == id && (old != e.floor || x0 != e.x || y0 != e.y) {
				if start < 0 {
					start = sec
					w.saveAIActor(e)
					if !reload("walk") {
						return
					}
				} else {
					continued = sec
					break
				}
			}
			if land >= 0 && e.floor == w.elderPos(e).Floor {
				break
			}
		}
		t.Logf("mode=%s steps=%d balance=%d paid=%d land=%d start=%d continued=%d", mode, steps, finalCash, purchase, land, start, continued)
		// Two successive four-second login waits can put the first walk
		// after the original 30-second deadline. Do not extend it.
		timedOut := mode == "both" && steps == 12 || mode == "full"
		if guard || purchase < 0 || land <= purchase || e.char.Gold != finalCash || r.intent.genouReload != nil ||
			timedOut && (start >= 0 || e.floor != w.elderPos(e).Floor) || !timedOut && (start != 30 || continued != 34) {
			t.Error("wrong trip outcome")
		}
		keptPet, keptReward := false, false
		for _, q := range e.pets.Pets {
			keptPet = keptPet || q != nil && q.TempNo == pet.TempNo && q.Owner == pet.Owner && q.FreeName == pet.FreeName
		}
		for _, it := range e.inv {
			keptReward = keptReward || it != nil && it.ID == reward.ID && it.QuestReward
		}
		if !keptPet || !keptReward {
			t.Error("lost battle pet or reward")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
