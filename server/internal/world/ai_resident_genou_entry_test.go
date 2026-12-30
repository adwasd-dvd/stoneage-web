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

// Start near the feather counter. After the scored assignment the normal
// resident loop controls purchases, landing, reranking and the native fight.
func TestGenouPaidEntry(t *testing.T) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("requires resident scripts")
	}
	for _, tc := range []genouEntryCase{
		{"nearExpiry", 1, 30, false}, {"withoutProof", 1, 30, true},
		{"early", 0, 28, false}, {"accept", 1, 30, false}, {"wait", 0, 30, false},
		{"full", 0, 99, true}, {"cancel", 1, 30, true}, {"redirect", 0, 30, true},
		{"late", 1, 30, true}, {"defeat", 0, 30, true}, {"cooldown", 1, 30, true},
		{"reserve", 0, 30, true}, {"reward", 1, 30, true}, {"unconfirmed", 0, 30, true}, {"reloadIntent", 1, 30, true},
		{"immediate", 0, 30, false}, {"logout", 1, 30, false}, {"offline", 0, 30, false}, {"memory", 1, 30, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGenouEntry(t, tc)
		})
	}
}

type genouEntryCase struct {
	name          string
	held, release int
	reject        bool
}

func runGenouEntry(t *testing.T, tc genouEntryCase) {
	t.Helper()
	held, release := tc.held, tc.release
	death := tc.name == "immediate" || tc.name == "logout" || tc.name == "offline" || tc.name == "memory"
	strong := tc.name == "accept"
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
		if strong {
			e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 320, 280, 260, 110
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 104, 10000
		if strong {
			pet.Str, pet.Tgh, pet.Vital = 13000, 12500, 12000
		}
		pet.HP = w.petMaxHP(pet)
		pet.FreeName = "genou-test"
		offer := w.residentFeatherOffer(e, e.floor, ticket, maxGold(e.char.Trans))
		if offer.shop == nil || offer.good.price != 7500 {
			t.Error("quote missing")
			return
		}
		for range held {
			w.addItem(e.inv, w.newItem(offer.good.def))
		}

		finalCash := 733
		if death {
			finalCash += 10000
		} // Enough to detect an accidental second purchase.
		e.char.Gold = finalCash + (2-held)*offer.good.price
		fare, ok := w.residentQuestTravelQuote(e, plan)
		if !ok || fare.cost != (2-held)*offer.good.price {
			t.Errorf("quote=%d ok=%t record=%t cash=%d", fare.cost, ok, w.residentQuestRecordInVillage(e), w.residentProtectedGold(e))
			return
		}
		goal := residentCounter(offer.shop)
		path := w.aiResidentPath(e, goal)
		x, y := e.x, e.y
		steps := 6
		closeArrival := tc.name == "nearExpiry" || tc.name == "withoutProof"
		if closeArrival {
			steps = 12
		}
		for _, dir := range path[:max(0, len(path)-steps)] {
			x += MOVE[dir][0]
			y += MOVE[dir][1]
		}
		w.placeOnFloor(e, fishingVillage, x, y, 0)
		w.aiActors.activeScriptTrials = 6
		w.observeResidentWorkLedger(e)
		bid := residentBid{Goal: "quest", Quest: id, Script: p.ID}
		w.setResidentIntentRanking(e, bid.Goal, "test", &[13]residentBid{bid}, nil)
		if tc.name == "wait" {
			w.commitResidentWaitIntent(e, bid, *now)
		}

		landedAt, started, moved := -1, false, false
		var run *residentScriptRun
		var onward *Item
		limit := 95
		if death || strong {
			limit = 4500
		}
		for sec := 0; sec <= limit; sec++ {
			if e.fight != nil && tc.name == "immediate" && len(r.scriptExperience) < 24 {
				r.scriptExperience = make(map[string]residentScriptExperience)
				for i := range 24 {
					r.scriptExperience[fmt.Sprintf("occupied-%d", i)] = residentScriptExperience{Until: now.Add(2 * time.Hour)}
				}
			}
			if sec > 0 {
				*now = now.Add(time.Second)
			}
			if sec == release {
				w.aiActors.activeScriptTrials = 5
			}

			if sec == 30 && release == 30 && tc.name != "wait" {
				proof := r.intent.genou
				if proof == nil || proof.ticket != nil {
					t.Error("missing landing proof")
					return
				}
				switch tc.name {
				case "withoutProof":
					// Same trip and release, suppress only the new handoff.
					r.intent.genou = nil
				case "cancel":
					r.intent = residentIntent{}
				case "redirect":
					r.intent.Goal = "train"
				case "late":
					*now = now.Add(residentStepGap)
				case "defeat":
					r.scriptExperience = map[string]residentScriptExperience{p.ID: {Deaths: 1, Until: now.Add(time.Minute)}}
				case "cooldown":
					r.nextPetQuest = now.Add(time.Minute)
				case "reserve":
					finalCash = w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) - 1
					e.char.Gold = finalCash
				case "reward":
					_, it := w.residentScriptNamedItem(e, ticket)
					it.QuestReward = true
				case "unconfirmed":
					_, proof.ticket = w.residentScriptNamedItem(e, ticket)
				case "reloadIntent":
					raw, err := json.Marshal(r.intent)
					var restored residentIntent
					if err != nil || json.Unmarshal(raw, &restored) != nil || restored.genou != nil {
						t.Error("intent round trip")
						return
					}
					r.intent = restored
				}
			}

			old, x0, y0 := e.floor, e.x, e.y
			e.stepTokens = 2
			w.stepAIActors(*now, true, false, false)
			if landedAt < 0 && e.floor == plan.StartFeather {
				landedAt = sec
				_, onward = w.residentScriptNamedItem(e, ticket)
			}
			if landedAt >= 0 {
				_, next := w.residentScriptNamedItem(e, ticket)
				if onward == nil || next != onward || w.residentQuestFeatherCount(e, ticket) != 1 || e.char.Gold != finalCash {
					t.Errorf("cash or onward ticket changed at %ds, gold=%d", sec, e.char.Gold)
					return
				}
			}
			if r.script != nil && r.script.activityID == id {
				if (!started && sec != release) || (started && r.script != run) {
					t.Errorf("unexpected start at %ds", sec)
					return
				}
				started, run = true, r.script
				moved = moved || old != e.floor || x0 != e.x || y0 != e.y
			}
			home := landedAt >= 0 && e.floor == w.elderPos(e).Floor
			if home && !tc.reject && !death {
				t.Errorf("premature return at %ds", sec)
				return
			}
			if e.eventNow(41) || run != nil && run.deaths > 0 || home || sec == 30 && tc.reject {
				break
			}
		}
		if closeArrival && (landedAt < 25 || (e.floor == w.elderPos(e).Floor) != tc.reject) {
			t.Errorf("arrival=%ds home=%t goal=%s", landedAt, e.floor == w.elderPos(e).Floor, r.intent.Goal)
		}
		if landedAt < 0 || r.intent.genou != nil || started == tc.reject || started && !moved || strong != e.eventNow(41) || death != (run != nil && run.deaths == 1) {
			t.Errorf("landedAt=%d started=%t moved=%t accepted=%t", landedAt, started, moved, e.eventNow(41))
			return
		}
		keptPet, keptReward := false, false
		for _, q := range e.pets.Pets {
			keptPet = keptPet || q == pet
		}
		for _, it := range e.inv {
			keptReward = keptReward || it == reward && it.QuestReward
		}
		if !keptPet || !keptReward {
			t.Error("lost battle pet or quest reward")
		}
		if death {
			checkGenouCooldown(t, w, e, now, tc.name, p, plan)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// Read the battle save before a later script tick or logout can repair it.
func checkGenouCooldown(t *testing.T, old *World, before *entity, now *time.Time, mode string, p *activities.Script, plan activities.Plan) {
	t.Helper()
	const ticket = "feather:1400"
	death := *now
	oldP := before.aiActor
	r := oldP.resident
	if r.script == nil || r.script.deaths != 1 || !old.residentActivityCoolingAfterDeath(before, p) {
		t.Error("wrong death boundary")
		return
	}
	originalCash := before.char.Gold
	originalBag := before.inv.String()
	originalFloor := before.floor
	read := func(w *World) aiActorSave {
		if !w.Flush(8 * time.Second) {
			t.Error("flush timeout")
			return aiActorSave{}
		}
		raw, err := w.db.GetKV(t.Context(), oldP.key)
		var s aiActorSave
		if err != nil || json.Unmarshal([]byte(raw), &s) != nil {
			t.Error("missing DB state")
		}
		return s
	}
	native := read(old)
	deadline := death.Add(25 * time.Minute)
	if !native.NativeRouteFees[genouDeathHoldKey].Equal(deadline) || native.ScriptCheckpoint != nil || native.HP != 1 || native.Floor != originalFloor {
		t.Error("battle save missing deadline or retaining defeated checkpoint")
		return
	}

	switch mode {
	case "logout":
		*now = death.Add(30 * time.Second)
		old.removeAIActor(oldP)
	case "offline":
		*now = deadline.Add(time.Second)
	case "memory":
		*now = death.Add(time.Second)
		before.stepTokens = 2
		old.stepAIActors(*now, true, false, false)
		if r.script != nil {
			t.Error("defeated script still active")
			return
		}
	}
	saved := read(old)
	if !saved.NativeRouteFees[genouDeathHoldKey].Equal(deadline) || saved.ScriptCheckpoint != nil {
		t.Error("changed deadline on save")
	}

	if mode == "immediate" && len(saved.ScriptExperience) != 24 {
		t.Error("lost full history")
	}
	if mode == "memory" || mode == "logout" {
		o := saved.ScriptExperience[p.ID]
		if o.Deaths != 1 || !o.Until.Equal(deadline) {
			t.Error("experience restarted or lost the death hold")
		}
	}
	w, e := old, before
	if mode != "memory" {
		w = New(old.game, old.db, old.log, 1)
		defer func() {
			if !w.Flush(8 * time.Second) {
				t.Error("reload save timeout")
			}
			close(w.saves)
		}()
		w.now = func() time.Time { return *now }
		w.UseAIDialogue(t.Context())
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error("reload failed")
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentPacing()
		w.RecordAIHistory = true
		w.Rules.EncounterRate, w.Rules.DropRate = old.Rules.EncounterRate, old.Rules.DropRate
		w.rnd = old.rnd
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p}
		w.aiActors.scripts = map[string]*activities.Script{p.ID: p, residentFreightScript.ID: &residentFreightScript}
		w.aiActors.activeScriptTrials = 5
		a := w.aiActors.profiles[aiCompanionProfiles]
		w.startAIResident(a)
		e = a.entity
		if e == nil {
			t.Error("missing actor")
			return
		}
		r = a.resident
	}
	cold := w.residentActivityCoolingAfterDeath(e, p)
	until := r.nativeRouteFees[genouDeathHoldKey]
	if cold != now.Before(deadline) || !until.Equal(deadline) {
		t.Error("incorrect reload expiry")
		return
	}
	if w.residentActivityCoolingAfterDeath(e, &residentFreightScript) {
		t.Error("unrelated activity blocked")
	}
	if e.inv.String() != originalBag || e.char.Gold != originalCash || w.residentQuestFeatherCount(e, ticket) != 1 {
		t.Error("reload assets changed")
		return
	}
	// Standardized re-offer, separate from the unassisted observation.
	if mode != "offline" {
		*now = death.Add(time.Minute)
	}
	e.char.HP, e.char.MP = w.maxHPMP(e)
	for _, q := range e.pets.Pets {
		if q != nil {
			q.HP = w.petMaxHP(q)
		}
	}
	r.returning = false
	r.nextPetQuest = time.Time{}
	r.circuit = w.fishingResidentCircuit()
	w.placeOnFloor(e, fishingVillage, 91, 90, 0)
	off := w.residentFeatherOffer(e, e.floor, ticket, e.char.Gold)
	if off.shop == nil {
		t.Error("missing flight shop")
		return
	}
	goal := residentCounter(off.shop)
	x, y := e.x, e.y
	for _, dir := range w.aiResidentPath(e, goal) {
		x += MOVE[dir][0]
		y += MOVE[dir][1]
	}
	w.placeOnFloor(e, fishingVillage, x, y, 0)
	cashAtCounter := e.char.Gold
	*now = deadline
	if _, ok := w.residentQuestTravelQuote(e, plan); ok || w.stepResidentQuestTravel(e, plan) ||
		cashAtCounter != e.char.Gold || w.residentQuestFeatherCount(e, ticket) != 1 {
		t.Error("expired clock alone paid for the same failed formation")
		return
	}
	if len(r.genouGuardLosses) == 0 {
		t.Error("private outcome was not recorded or lost on reload")
		return
	}
	// Same fixture and fair price, now with a substantial real improvement.
	// Keep the original positive 7500 and exactly one new ticket assertion.
	e.char.Str += 400
	e.char.Tgh += 400
	e.char.Vital += 400
	e.char.HP, e.char.MP = w.maxHPMP(e)
	*now = deadline
	quote, ok := w.residentQuestTravelQuote(e, plan)
	if !goal.reached(e.x, e.y) || !ok || quote.cost != 7500 || quote.goldGap != nil {
		t.Errorf("unready offer reached=%t quoteOK=%t price=%d pet=%d", goal.reached(e.x, e.y), ok, quote.cost, w.residentQuestTravelPet(e))
		return
	}
	bid := residentBid{Goal: "quest", Quest: plan.ID, Script: p.ID}
	cash := e.char.Gold
	if mode != "offline" {
		for _, at := range []time.Time{death.Add(time.Minute), deadline.Add(-time.Nanosecond)} {
			*now = at
			e.stepTokens = 2
			if !w.residentActivityCoolingAfterDeath(e, p) || w.runResidentScoredAction(e, bid) || r.script != nil || cash != e.char.Gold || w.residentQuestFeatherCount(e, ticket) != 1 {
				t.Errorf("premature retry at %v", at.Sub(death))
				return
			}
		}
		*now = deadline
	}
	e.stepTokens = 2
	acted := w.runResidentScoredAction(e, bid)
	if w.residentActivityCoolingAfterDeath(e, p) || !acted || cash-e.char.Gold != 7500 || w.residentQuestFeatherCount(e, ticket) != 2 {
		t.Error("legitimate new purchase failed")
		return
	}
	e.stepTokens = 2
	w.runResidentScoredAction(e, bid)
	if cash-e.char.Gold != 7500 {
		t.Error("another tick charged again after settlement")
	}
}
