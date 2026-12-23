package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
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

// Keep serial. Set the catalogue recommendation below the native gate
// to distinguish the guard from an ordinary quest-level check.
func TestGenouPaidGuardReload(t *testing.T) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("requires resident scripts")
	}
	saved := residentActivities
	defer func() { residentActivities = saved }()
	residentActivities = slices.Clone(saved)
	for i := range residentActivities {
		if residentActivities[i].ID == "genou-cave" {
			residentActivities[i].Level = 69
		}
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + "genou-cave")
	if !ok || plan.Level != 69 || plan.EntryEvent != 4 || plan.StartFeather != 1400 {
		t.Fatal("unexpected Genou plan")
	}
	for _, mode := range []string{"eligible", "lostLevel", "lostRite"} {
		for _, cash := range []int{733, 30733} {
			t.Run(fmt.Sprintf("%s_%d", mode, cash), func(t *testing.T) { runGenouReload(t, 8, cash, mode) })
		}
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
		checkGuard := mode == "eligible" || mode == "lostLevel" || mode == "lostRite"
		e.char.Level, e.noenemy = 104, 1
		if checkGuard {
			e.char.Level = 70
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = e.char.Level, 10000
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
				if checkGuard {
					// Persist the changed eligibility along with the original paid trip.
					if mode == "lostLevel" {
						e.char.Level = 69
					}
					if mode == "lostRite" {
						e.clearEvent(4)
					}
					w.saveAIActor(e)
				}
				if mode != "after" && !reload("paid") {
					return
				}
				if checkGuard {
					checkGenouPaidLogin(t, w, e, now, mode, bid, plan, finalCash)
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

// Let the ordinary login tick consume or reject the saved trip. Only a
// fresh quest selection is allowed for the recovery probe after rejection.
func checkGenouPaidLogin(t *testing.T, w *World, e *entity, now *time.Time, mode string, bid residentBid, plan activities.Plan, cash int) {
	t.Helper()
	r := e.aiActor.resident
	trip := r.intent.genouReload
	count := func() int { return w.residentQuestFeatherCount(e, genouPreflightTicket) }
	untouched := func() bool {
		return e.char.Gold == cash && !e.eventNow(41) && !e.eventDone(41) && !e.eventNow(42) && !e.eventDone(42)
	}
	level := 70
	if mode == "lostLevel" {
		level = 69
	}
	if e.floor != fishingVillage || count() != 2 || !untouched() || e.char.Level != level || e.eventDone(4) != (mode != "lostRite") || trip == nil || trip.DepartureItem == 0 || !e.aiActor.nextStep.Before(trip.Until) {
		t.Error("incorrect paid checkpoint, eligibility or deadline")
		return
	}
	eligible := mode == "eligible"
	reason := w.genouDepartureBlock(e, plan)
	quote, ready := w.residentQuestTravelQuote(e, plan)
	if ready != eligible || quote.cost != 0 || quote.offer.shop != nil || eligible && reason != "" || !eligible && !genouGuardExplained(reason) {
		t.Errorf("reload quote ready=%t cost=%d", ready, quote.cost)
		return
	}
	bag := e.inv.String()
	*now = e.aiActor.nextStep
	e.stepTokens = 2
	w.stepAIActors(*now, true, false, false)
	if eligible {
		arrival := r.intent.genouReload
		if arrival == nil || arrival.DepartureItem != 0 || !arrival.Until.Equal(trip.Until) || e.floor != plan.StartFeather || count() != 1 || !untouched() {
			t.Error("eligible login failed to use the paid trip")
			return
		}
		t.Logf("paid login reached Katan, balance=%d tickets=%d", cash, count())
		return
	}
	if e.floor != fishingVillage || e.inv.String() != bag || count() != 2 || !untouched() || r.intent.genouReload != nil || r.intent.genou != nil || r.script != nil && r.script.activityID == plan.ID {
		t.Errorf("blocked login village=%t tickets=%d balance=%d savedTrip=%t", e.floor == fishingVillage, count(), e.char.Gold, r.intent.genouReload != nil)
		return
	}
	t.Logf("blocked login cleared old trip, balance=%d tickets=%d", cash, count())
	if mode == "lostLevel" {
		e.char.Level = 70
	} else {
		e.setEventDone(4)
	}
	*now = now.Add(residentStepGap)
	q, ok := w.residentQuestTravelQuote(e, plan)
	if !ok || q.cost != 0 || q.offer.shop != nil || !w.setResidentIntentRanking(e, bid.Goal, "test", &[13]residentBid{bid}, nil) {
		t.Errorf("restored eligibility ready=%t cost=%d returning=%t", ok, q.cost, r.returning)
		return
	}
	e.stepTokens = 2
	acted := w.stepResidentSelectedSkill(e)
	if !acted || e.floor != plan.StartFeather || !untouched() || count() != 1 {
		t.Errorf("fresh selection acted=%t landed=%t tickets=%d balance=%d", acted, e.floor == plan.StartFeather, count(), e.char.Gold)
		return
	}
	t.Logf("fresh selection reached Katan, balance=%d tickets=%d", cash, count())
}
