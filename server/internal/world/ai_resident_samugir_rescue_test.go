package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

const samugirEntry = "hero-island-entry"

// A synthetic resident with the shell, the accepted rescue and a full party.
// Do not inject a rejected bid, a cooldown or a successful script outcome.
func samugirRescueResident(t *testing.T, w *World, full bool) (*entity, *time.Time) {
	t.Helper()
	t.Cleanup(func() {
		if w.Panics() != 0 {
			t.Error("world panic")
		}
	})
	e, now, _ := ledgerResident(t, w, "on")
	*now = time.Unix(saEra+3700, 0)
	w.rnd = rand.New(rand.NewPCG(32, 99))
	w.EnableResidentPacing()
	w.Rules.EncounterRate = 0
	w.aiActors.adaptiveTraining = true
	w.aiActors.activityScripts = map[string]*activities.Script{samugirEntry: &residentHeroIslandEntryScript, heroIslandRescuePlan: &residentHeroIslandRescueScript}
	for _, p := range w.aiActors.activityScripts {
		w.aiActors.scripts[p.ID] = p
	}
	r := e.aiActor.resident
	r.circuit = &samugirCircuit
	// A veteran task-oriented resident with prior training earnings.
	r.disposition = residentDisposition{Style: "做任务", Risk: 0, Personality: residentPersonality{MBTI: "ISTJ"}}
	r.training.points = 100
	r.ledger.GiftStage = nil
	r.nextGearSupply = now.Add(time.Hour)
	e.inv = &inventory{}
	w.addItem(e.inv, w.newItem(w.game.Items[2414]))
	for range 4 {
		w.addItem(e.inv, w.newItem(w.game.Items[1612]))
	}
	for i := len(e.inv) - w.freeBagSlots(e); i < len(e.inv)-1; i++ {
		reward := w.newItem(w.game.Items[2414])
		reward.QuestReward = true
		e.inv[i] = reward
	}
	e.setEventNow(2)
	e.setEventDone(4)
	e.setEventNow(63)
	e.char.Hometown, e.char.Elder = 0, -1
	e.char.Gold, e.noenemy = 100000, 1
	growHeroHunter(w, e)
	e.char.HP, e.char.MP = w.maxHPMP(e)
	escort := w.petAt(e, e.pets.Battle)
	escort.VariableAI = 10000
	escort.HP = w.petMaxHP(escort)
	spare := func() *Pet {
		p := w.petFromEnemy(w.game.Battle.Enemies[95])
		p.Owner, p.Level, p.HP = e.char.ID, 1, 20
		p.TempNo, p.Rare, p.LimitLevel = 95, 0, 0
		return p
	}
	for i, p := range e.pets.Pets {
		if p == nil {
			p = spare()
			if !full {
				if i == 4 {
					p.AutoSwap = true
				} else if i < 3 {
					p.Rare = 1
				} else {
					p.Level = e.char.Level
				}
			}
			e.pets.Pets[i] = p
		}
	}
	for len(e.pets.Pool) < poolLimit(e)-2 || full && poolFree(e) >= 0 {
		e.pets.Pool = append(e.pets.Pool, spare())
	}
	w.placeOnFloor(e, 1000, 70, 48, 0)
	return e, now
}

func samugirEntryBid(w *World, e *entity) residentBid {
	for _, b := range w.rankResidentActions(e, w.residentDecisionState(e)) {
		if b.Quest == samugirEntry {
			return b
		}
	}
	return residentBid{}
}

func TestSamugirRescueReselection(t *testing.T) {
	for _, mode := range []string{"double-full", "protected"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now := samugirRescueResident(t, w, mode == "double-full")
				if poolFree(e) >= 0 && w.residentRewardStorageSlot(e) >= 0 {
					t.Error("unsafe fixture")
					return
				}
				before := samugirEntryBid(w, e)
				if before.Goal != "quest" {
					t.Errorf("first discovery unavailable")
					return
				}
				bag, party, gold := *e.inv, e.pets.Pets, e.char.Gold
				if !w.pursueResidentActivity(e, samugirEntry) || e.floor != 500 {
					t.Errorf("first gate failed floor=%d", e.floor)
					return
				}
				*now = now.Add(50 * time.Second)
				w.returnResidentForTraining(e)
				if e.floor != 1006 {
					t.Errorf("recall failed floor=%d", e.floor)
					return
				}
				*now = now.Add(20 * time.Second)
				for _, floor := range []int{1006, 1000} {
					if floor == 1000 {
						w.placeOnFloor(e, floor, 70, 48, 0)
					}
					if b := samugirEntryBid(w, e); b.Goal != "" {
						t.Errorf("repeat ranked at %d: %.3f", floor, b.Rate)
					}
				}
				if w.runResidentScoredAction(e, before) || e.floor != 1000 || e.aiActor.resident.script != nil {
					t.Error("stale selection crossed the gate")
				}
				if *e.inv != bag || e.pets.Pets != party || e.char.Gold != gold || !e.eventNow(63) {
					t.Error("changed protected assets or task")
					return
				}
			})
		})
	}
}

// Observe the same resolved turn as the client. A queued command does not
// prove that an item was consumed or that the intended pet was healed.
type samugirHealingClient struct {
	Client
	heals []proto.BattleEvent
}

func (c *samugirHealingClient) Send(msg proto.Message) {
	if turn, ok := msg.(*proto.BattleTurn); ok {
		for _, ev := range turn.Events {
			if ev.Result == string(battle.MagicHeal) && ev.Target == ev.Actor+5 && ev.Damage > 0 {
				c.heals = append(c.heals, ev)
			}
		}
	}
	c.Client.Send(msg)
}

func TestSamugirRescueRestored(t *testing.T) {
	t.Run("reserve", func(t *testing.T) { checkSamugirDelivery(t, true, false) })
	t.Run("ration-treatment", func(t *testing.T) { checkSamugirDelivery(t, false, false) })
}

func TestSamugirRescueAfterPractice(t *testing.T) {
	t.Run("reserve", func(t *testing.T) { checkSamugirDelivery(t, true, true) })
	t.Run("ration-treatment", func(t *testing.T) { checkSamugirDelivery(t, false, true) })
}

// Restore capacity through the native clerk after the only spare stops
// being reserved for auto-switch. Both residents take the same guard fight.
func checkSamugirDelivery(t *testing.T, spirit, normalEncounters bool) {
	t.Helper()
	followSamugirDelivery(t, spirit, normalEncounters, nil)
}

func followSamugirDelivery(t *testing.T, spirit, normalEncounters bool, after func(*World, *entity, *time.Time, *Pet)) {
	t.Helper()
	w, _, _ := setup(t)
	w.Do(func() {
		e, now := samugirRescueResident(t, w, false)
		if normalEncounters {
			// StarterPetBag rolls outside w.rnd. Reproduce the level-one
			// mount just as growHeroHunter reproduces the escort, without
			// consuming any of the world's encounter stream.
			i := e.pets.Ride
			source := w.petAt(e, i)
			if source == nil || i == e.pets.Battle || source.Level != 1 || source.EnemyID != 308 || w.petLoyalty(e, source) != 100 {
				t.Error("expected the original loyal level-one mount")
				return
			}
			d := w.game.Battle
			spec := battle.EnemySpec{Enemy: d.Enemies[source.EnemyID], Temp: d.Temps[source.TempNo], Level: 1}
			mount := petFromFighter(battle.NewEnemy(spec, battle.EnemySlot(0), d.Skills, rand.New(rand.NewPCG(3, 2178))), source.Owner)
			mount.addVariableAI((100 - w.petLoyalty(e, mount)) * 100)
			e.pets.Pets[i] = mount
			e.noenemy, w.Rules.EncounterRate = 0, 1
		}
		r := e.aiActor.resident
		w.residentPace.hostLimit = ResidentMaxIdleSpeed
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 500, 950, 500, 400
		if spirit {
			// Native Lv3 other-target recovery. The MP cost and the actual
			// restoration must be visible, even with all four rations intact.
			armor := w.game.Items[1058]
			slot := residentGearSlot(e, armor, w.residentItemValue)
			if slot < 0 || e.inv[slot] != nil {
				t.Error("no recovery armor slot")
				return
			}
			e.inv[slot] = w.newItem(armor)
		}
		receipt := &samugirHealingClient{Client: e.client}
		e.client = receipt
		defer func() { e.client = receipt.Client }()
		e.char.HP, e.char.MP = w.maxHPMP(e)
		original, bag, roster := e.char.Gold, *e.inv, e.pets.Pets
		mp := e.char.MP
		escort := w.petAt(e, e.pets.Battle)
		if w.countItem(e, 1612) != 4 || escort.HP != w.petMaxHP(escort) {
			t.Error("expected four rations and a healthy escort before departure")
			return
		}
		if !w.pursueResidentActivity(e, samugirEntry) || e.floor != 500 {
			t.Error("first gate")
			return
		}
		*now = now.Add(time.Minute)
		w.returnResidentForTraining(e)
		if e.floor != 1006 || samugirEntryBid(w, e).Goal != "" {
			t.Error("missing repeat guard")
			return
		}
		e.pets.Pets[4].AutoSwap = false
		if w.residentRewardStorageSlot(e) != 4 {
			t.Error("no safe deposit after release")
			return
		}
		clerk := w.residentPetStorageClerk(e)
		if clerk == nil {
			t.Error("missing pet clerk")
			return
		}
		at := residentCounter(clerk)
		w.placeOnFloor(e, r.circuit.petShopFloor, at.x, at.y, 0)
		fee := petPoolCost(e)
		if stored, reason := w.residentPetPoolStep(e, 4); !stored || e.pets.freeCount() != 1 || !slices.Contains(e.pets.Pool, roster[4]) || e.char.Gold != original-fee {
			t.Errorf("native deposit: %s", reason)
			return
		}
		w.placeOnFloor(e, 1006, 15, 22, 0)

		if *e.inv != bag || w.countItem(e, 1612) != 4 {
			t.Error("gate, recall or storage spent the rations")
			return
		}
		if samugirEntryBid(w, e).Goal != "quest" {
			t.Error("reselection did not recover")
			return
		}
		if w.residentIdleSpeed(*now) != ResidentMaxIdleSpeed {
			t.Error("missing accelerated schedule")
			return
		}
		if normalEncounters {
			checkSamugirPracticeReturn(t, w, e, now, escort, original, fee)
			if after != nil && !t.Failed() {
				after(w, e, now, escort)
			}
			return
		}
		start := *now
		entries, climbs, guards := 0, 0, 0
		for now.Sub(start) < 3*time.Minute && !e.eventDone(63) {
			*now = now.Add(residentPulse)
			floor := e.floor

			w.stepAIActors(*now, true, true, false)
			if floor == 1000 && e.floor == 500 {
				entries++
			}
			if floor == 500 && e.floor == 5501 {
				climbs++
			}
			if floor == 5510 && e.floor == 5511 {
				guards++
			}
			if e.char.Gold < w.residentProtectedGold(e) {
				t.Error("spent reserve")
				return
			}
		}
		t.Logf("speed=%d elapsed=%s entries=%d climbs=%d guards=%d delivered=%v floor=%d goal=%s goldDelta=%d", ResidentMaxIdleSpeed, now.Sub(start), entries, climbs, guards, e.eventDone(63), e.floor, e.aiActor.goal, e.char.Gold-original)
		if entries != 1 || climbs != 1 || guards != 1 || !e.eventDone(63) || e.pets.Pets[4] == nil || e.pets.Pets[4].EnemyID != 352 {
			t.Error("did not reach the original reward exactly once")
		}
		for i, p := range roster[:4] {
			if e.pets.Pets[i] != p {
				t.Error("lost protected pet")
			}
		}
		var recovered int
		for _, ev := range receipt.heals {
			if ev.Actor != 0 || ev.HP > w.petMaxHP(escort) || ev.HP <= ev.Damage {
				t.Error("unexpected recovery target or HP")
			}
			recovered += ev.Damage
		}
		t.Logf("escort heals=%d restored=%d MP spent=%d food=%d", len(receipt.heals), recovered, mp-e.char.MP, w.countItem(e, 1612))
		if !spirit {
			for _, ev := range receipt.heals {
				if ev.Kind != string(battle.UseItem) || ev.Skill != w.game.Items[1612].Name || ev.Damage < 9 || ev.Damage > 11 {
					t.Error("expected effective native meat recovery")
				}
			}
			expected := bag
			for slot, it := range expected {
				if it != nil && it.ID == 1612 {
					expected[slot] = nil
				}
			}
			if len(receipt.heals) != 4 || *e.inv != expected || e.char.MP != mp || !slices.Contains(e.pets.Pool, roster[4]) || e.char.Gold != original-fee {
				t.Error("expected four effective pet heals and only the storage fee")
			}
			return
		}
		if len(receipt.heals) != 1 || receipt.heals[0].Kind != string(battle.Magic) || escort.HP <= receipt.heals[0].HP || mp-e.char.MP != 2*w.game.Items[1058].MagicMP {
			t.Error("expected one guard heal and one follow-up field heal")
		}
		if !slices.Contains(e.pets.Pool, roster[4]) || e.char.Gold != original-fee || *e.inv != bag || w.countItem(e, 1612) != 4 {
			t.Errorf("unexpected fee, consumption or asset change stored=%v fee=%d food=%d", slices.Contains(e.pets.Pool, roster[4]), fee, w.countItem(e, 1612))
		}
	})
}

// Keep the original 180s checkpoint, then let the resident finish training
// without forcing a new bid, changing the battle pet or skipping encounters.
func checkSamugirPracticeReturn(t *testing.T, w *World, e *entity, now *time.Time, escort *Pet, original, fee int) {
	t.Helper()
	r := e.aiActor.resident
	party, pool := e.pets.Pets, slices.Clone(e.pets.Pool)
	fare := r.nativeRouteFees[heroEntryFareKey]
	shells := w.countItem(e, 2414)
	start := *now
	var trainee *Pet
	var level, entries, climbs, guards int
	var trained, released, resumed, rescue time.Duration
	for now.Sub(start) < 30*time.Minute && !e.eventDone(63) {
		floor := e.floor
		*now = now.Add(residentPulse)
		w.stepAIActors(*now, true, true, false)
		elapsed := now.Sub(start)
		active := w.petAt(e, e.pets.Battle)
		if trainee == nil && active != nil && active != escort && active == r.practicePet && r.previousBattlePet == escort {
			trainee, level, trained = active, active.Level, elapsed
		}
		if trainee != nil && r.practicePet == nil && trainee.Level > level {
			if released == 0 {
				released = elapsed
			}
			if active == escort && resumed == 0 {
				resumed = elapsed
			}
		}
		if rescue == 0 && r.script != nil && r.script.activityID == heroIslandRescuePlan {
			rescue = elapsed
		}
		if floor == 1000 && e.floor == 500 {
			entries++
		}
		if floor == 500 && e.floor == 5501 {
			climbs++
		}
		if floor == 5510 && e.floor == 5511 {
			guards++
		}
		if !slices.Equal(e.pets.Pool, pool) || !slices.Equal(e.pets.Pets[:4], party[:4]) ||
			w.countItem(e, 2414) < shells || !r.nativeRouteFees[heroEntryFareKey].Equal(fare) || e.char.Gold < w.residentProtectedGold(e) {
			t.Errorf("protected pet, shell, entry fee or reserve changed at %s", elapsed)
			return
		}
		if elapsed == 3*time.Minute || e.eventDone(63) || elapsed >= 30*time.Minute {
			gain := 0
			if trainee != nil {
				gain = trainee.Level - level
			}
			t.Logf("elapsed=%s training=%s levels=+%d released=%s escort=%s rescue=%s entries=%d climbs=%d guards=%d delivered=%v deposit=%d net=%d food=%d",
				elapsed, trained, gain, released, resumed, rescue, entries, climbs, guards, e.eventDone(63), fee, e.char.Gold-original, w.countItem(e, 1612))
		}
	}
	switch {
	case trainee == nil:
		t.Error("did not observe the initial practice handoff")
	case released == 0:
		t.Error("no natural end of productive practice observed")
	case resumed == 0:
		t.Error("original escort did not return after practice")
	case rescue < resumed:
		t.Error("no autonomous rescue start following escort return")
	case entries != 1 || climbs != 1 || guards != 1 || !e.eventDone(63) || e.pets.Pets[4] == nil || e.pets.Pets[4].EnemyID != 352:
		t.Error("expected one crossing, climb, guard passage and rescue reward")
	}
}

func TestSamugirRescueIndependentTrip(t *testing.T) {
	for _, scenario := range []string{"battle-xp", "pet-xp", "training", "expired-training", "danger", "other-task", "completed", "cancelled", "expired", "native-gate"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now := samugirRescueResident(t, w, false)
				r := e.aiActor.resident
				gold, bag, pets := e.char.Gold, *e.inv, e.pets.Pets
				if !w.pursueResidentActivity(e, samugirEntry) || e.floor != 500 {
					t.Error("first crossing failed")
					return
				}
				x, y := e.x, e.y
				*now = now.Add(time.Minute)
				switch scenario {
				case "battle-xp":
					r.lastXPAt, r.lastBattleXP = *now, 150
				case "pet-xp":
					w.petAt(e, e.pets.Battle).Exp++
				}
				w.returnResidentForTraining(e)
				if e.floor != 1006 {
					t.Error("missing training recall")
					return
				}
				*now = now.Add(time.Minute)
				w.placeOnFloor(e, 1000, 70, 48, 0)
				want := true
				switch scenario {
				case "training", "expired-training", "danger":
					s := residentTrainingSample{Floor: 500, Level: e.char.Level, MeasuredAt: *now, Until: now.Add(time.Hour),
						Spot: &residentPracticeSpot{X: x, Y: y, PartySize: 1, XPPerMinute: 500},
						Base: &residentPracticeBase{Score: 3, Pace: w.residentIdleSpeed(*now)}}
					if scenario == "expired-training" {
						s.Until = *now
						want = false
					}
					if scenario == "danger" {
						s.Avoid = true
						want = false
					}
					r.training.known = map[int]residentTrainingSample{1: s}
				case "completed":
					e.clearEventNow(63)
					e.setEventDone(63)
					for _, ev := range []int{55, 56, 57, 58, 64} {
						e.setEventDone(ev)
					}
				case "other-task":
					e.clearEventNow(63)
					e.setEventDone(63)
					e.setEventNow(64)
				case "cancelled":
					e.clearEventNow(63)
				case "expired":
					*now = now.Add(residentScriptFailMemory)
				case "native-gate":
					want = false
				}
				if scenario == "other-task" {
					if b := w.rankResidentActions(e, w.residentDecisionState(e))[0]; b.Quest != heroWaterStonePlan {
						t.Error("independent water stone bid displaced")
					}
				} else if got := samugirEntryBid(w, e).Goal == "quest"; got != want {
					t.Errorf("ranked=%v want=%v", got, want)
				}
				// An independent route can use the native gate even when the
				// standalone rescue entry was filtered out of the ranking.
				if want || scenario == "native-gate" {
					if !w.pursueResidentActivity(e, samugirEntry) || e.floor != 500 {
						t.Error("independent crossing rejected")
					}
				}
				if e.char.Gold != gold || *e.inv != bag || e.pets.Pets != pets {
					t.Error("unexpected cost or asset change")
				}
			})
		})
	}
}

// Run ordinary decisions beyond the observed 20–21 second reselection.
// Count actual landings, even if the script immediately yields to training.
func TestSamugirRescueAccelerated(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now := samugirRescueResident(t, w, false)
		w.residentPace.hostLimit = ResidentMaxIdleSpeed
		gold, party := e.char.Gold, e.pets.Pets
		if !w.pursueResidentActivity(e, samugirEntry) || e.floor != 500 {
			t.Error("missing first landing")
			return
		}
		*now = now.Add(time.Minute)
		w.returnResidentForTraining(e)
		if e.floor != 1006 || w.residentIdleSpeed(*now) != ResidentMaxIdleSpeed {
			t.Error("missing accelerated recall")
			return
		}
		before := w.residentPace.actions
		repeats := 0
		for end := now.Add(45 * time.Second); now.Before(end); {
			*now = now.Add(residentPulse)
			floor := e.floor
			w.stepAIActors(*now, true, true, false)
			if floor == 1000 && e.floor == 500 {
				repeats++
			}
		}
		t.Logf("speed=%d actions=%d repeat crossings=%d goldDelta=%d", ResidentMaxIdleSpeed, w.residentPace.actions-before, repeats, e.char.Gold-gold)
		if w.residentPace.actions == before || repeats != 0 || e.pets.Pets != party || !e.eventNow(63) || !w.hasItem(e, 2414) || e.char.Gold != gold {
			t.Error("repeated entry, inactive control or changed protected resources")
		}
	})
}

// Exercise the decision boundary without starting a second trip. The long
// scenarios above cover the real clerk, practice and native gate transitions.
func TestSamugirRescueApproach(t *testing.T) {
	for _, scenario := range []string{"ready", "not-restored", "training", "changed-escort", "full", "expired", "cancelled", "low-cash", "no-slot", "entry-cooldown", "rescue-blocked"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now := samugirRescueResident(t, w, false)
				r := e.aiActor.resident
				if !w.pursueResidentActivity(e, samugirEntry) || e.floor != 500 {
					t.Error("missing initial crossing")
					return
				}
				*now = now.Add(time.Minute)
				w.returnResidentForTraining(e)
				w.placeOnFloor(e, 1000, 70, 48, 0)
				v := r.samugirVisit
				if v == nil || !v.recalled {
					t.Error("missing visit")
					return
				}
				v.escort, v.resumeUntil = w.petAt(e, e.pets.Battle), now.Add(residentLedgerResumeIntent)
				if scenario != "full" {
					e.pets.Pool = append(e.pets.Pool, e.pets.Pets[4])
					e.pets.Pets[4] = nil
				}
				switch scenario {
				case "not-restored":
					v.escort = nil
				case "training":
					r.practicePet = e.pets.Pets[1]
				case "changed-escort":
					v.escort = e.pets.Pets[1]
				case "expired":
					*now = v.resumeUntil
				case "cancelled":
					e.clearEventNow(63)
				case "low-cash":
					e.char.Gold = w.residentProtectedGold(e)
				case "no-slot":
					w.aiActors.activeScriptTrials = 6
				case "entry-cooldown":
					r.scriptExperience = map[string]residentScriptExperience{residentHeroIslandEntryScript.ID: {Until: now.Add(time.Minute)}}
				case "rescue-blocked":
					r.workLedger = &residentWorkLedger{Blocked: []residentWorkBlock{{Key: "quest:" + heroIslandRescuePlan, Reason: residentBlockRoute, RetryAfter: now.Add(time.Minute)}}}
				}
				party, pool, bag, gold := e.pets.Pets, slices.Clone(e.pets.Pool), *e.inv, e.char.Gold
				plan, _ := playerAssistPlan(playerQuestPrefix + heroIslandRescuePlan)
				step, ok := w.residentActivityStep(e, plan)
				if got := ok && step.PlanID == samugirEntry && step.Target.Action == "gate" && step.Target.To == 500; got != (scenario == "ready") {
					t.Errorf("free rescue approach available=%v", got)
				}
				if r.script != nil || e.pets.Pets != party || !slices.Equal(e.pets.Pool, pool) || *e.inv != bag || e.char.Gold != gold {
					t.Error("quote dispatched or changed protected assets")
				}
			})
		})
	}
}

// Reconstruct the first return after event 63. No itinerary, clinic visit
// or combat result is injected once the resident starts making decisions.
func TestSamugirEmptyEscortReturn(t *testing.T) {
	for _, tc := range []struct {
		name string
		hp   int
	}{
		{"below", 475}, {"boundary", 476}, {"observed", 510}, {"half", 595},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, escort := samugirEscortHome(t, w, tc.hp)
				r := e.aiActor.resident
				start, cash, fare := *now, e.char.Gold, r.nativeRouteFees[heroEntryFareKey]
				party, pool, shells := e.pets.Pets, slices.Clone(e.pets.Pool), w.countItem(e, 2414)
				cost, quoted := w.residentHPTreatmentCost(e)
				need := w.residentNeedsTrainingPetClinic(e)
				var clinic, out, accepted time.Duration
				var crossings, falls, defeats, outHP int
				var next string
				for now.Sub(start) < 3*time.Minute {
					floor, down, losses := e.floor, e.assist.petSwap.fallen, r.defeats
					*now = now.Add(residentPulse)
					w.stepAIActors(*now, true, true, false)
					if e.pets.Pets != party || !slices.Equal(e.pets.Pool, pool) || w.countItem(e, 2414) < shells ||
						!e.eventDone(63) || !r.nativeRouteFees[heroEntryFareKey].Equal(fare) || e.char.Gold < w.residentProtectedGold(e) {
						t.Error("changed protected assets or entry fee")
						return
					}
					if r.defeats > losses {
						defeats++
					}
					if e.assist.petSwap.fallen == escort && down != escort {
						falls++
					}
					if clinic == 0 && e.floor == samugirCircuit.clinicFloor {
						clinic = now.Sub(start)
					}
					if floor == 1000 && e.floor == 500 {
						crossings++
					}
					if out == 0 && floor == 1000 && (e.floor == 500 || e.floor == 100) {
						out, outHP, next = now.Sub(start), escort.HP, residentSelectedBid(r.intent).Quest
						if w.petAt(e, e.pets.Battle) != escort || escort.Away {
							t.Error("lost active escort")
						}
					}
					if e.eventNow(64) || e.eventDone(64) {
						accepted = now.Sub(start)
						break
					}
				}
				t.Logf("CHECK initial=%d need=%v clinic=%s out=%s outHP=%d quest=%s crossings=%d progress64=%s falls=%d defeats=%d net=%d food=%d floor=%d", tc.hp, need, clinic, out, outHP, next, crossings, accepted, falls, defeats, e.char.Gold-cash, w.residentRationsOnHand(e), e.floor)
				if !quoted || cash-e.char.Gold != cost || falls != 0 || defeats != 0 {
					t.Error("expected only one clinic fee, no fallen escort or defeat")
				}
				if !need || clinic == 0 || clinic >= out || outHP != 1190 {
					t.Error("empty-handed escort left without clinic recovery")
				}
				if out == 0 || next != heroWaterStonePlan || crossings == 0 || accepted == 0 {
					t.Error("no water stone acceptance")
				}
			})
		})
	}
}

func samugirEscortHome(t *testing.T, w *World, value int) (*entity, *time.Time, *Pet) {
	t.Helper()
	e, now := samugirRescueResident(t, w, false)
	w.residentPace.hostLimit = ResidentMaxIdleSpeed
	e.noenemy, w.Rules.EncounterRate = 0, 1
	e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 500, 950, 500, 400
	maxHP, mp := w.maxHPMP(e)
	e.char.HP, e.char.MP = (maxHP*92+99)/100, mp
	escort := w.petAt(e, e.pets.Battle)
	if w.petMaxHP(escort) != 1190 || e.eventNow(64) || e.eventDone(64) {
		t.Error("unexpected precondition")
	}
	escort.HP = value
	for i, it := range e.inv {
		if it != nil && it.ID == 1612 && !it.QuestReward {
			e.inv[i] = nil
		}
	}
	e.clearEventNow(63)
	e.setEventDone(63)
	e.pets.Pool = append(e.pets.Pool, e.pets.Pets[4])
	e.pets.Pets[4] = w.petFromEnemy(w.game.Battle.Enemies[352])
	e.pets.Pets[4].Owner = e.char.ID
	w.placeOnFloor(e, 1006, 15, 22, 0)
	r := e.aiActor.resident
	// A recent rescue, without carrying over any decision or payment authority.
	r.lastScript, r.lastScriptUntil = residentHeroIslandRescueScript.ID, now.Add(19*time.Minute)
	return e, now, escort
}

func TestSamugirEscortClinicBoundaries(t *testing.T) {
	for _, scenario := range []string{"selected", "expired", "unrelated", "training", "practice", "checkpoint", "started", "unaccepted", "riding", "backup", "ready", "reserve", "food", "loan", "spirit", "other", "reward"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, pet := samugirEscortHome(t, w, 510)
				r := e.aiActor.resident
				switch scenario {
				case "selected":
					r.intent = residentIntent{Goal: "quest", Until: now.Add(time.Minute), Ranking: &[13]residentBid{{Goal: "quest", Quest: heroWaterStonePlan}}}
				case "expired":
					r.lastScriptUntil = *now
				case "unrelated":
					r.lastScript = residentHeroIslandEntryScript.ID
				case "training":
					r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
				case "practice":
					r.practicePet = pet
				case "checkpoint":
					r.scriptCheckpoint = &scriptCheckpoint{}
				case "started":
					e.setEventNow(64)
				case "unaccepted":
					setFlag(&e.char.EndEvents, 63, false)
				case "riding":
					p := e.pets.Pets[1]
					p.Level, p.VariableAI = pet.Level, pet.VariableAI
					p.HP = w.petMaxHP(p)
					if e.pets.Ride != 1 || w.residentQuestTravelPet(e) >= 0 {
						t.Error("expected mounted pet to be unavailable")
					}
				case "backup":
					backup := *pet
					backup.HP = w.petMaxHP(&backup)
					e.pets.Pets[2] = &backup
					if w.residentQuestTravelPet(e) != 2 {
						t.Error("no eligible reserve escort")
					}
				case "spirit":
					armor := w.game.Items[1058]
					slot := residentGearSlot(e, armor, w.residentItemValue)
					if slot < 0 || e.inv[slot] != nil {
						t.Error("no healing spirit slot")
						return
					}
					e.inv[slot] = w.newItem(armor)
				case "other":
					r.intent = residentIntent{Goal: "quest", Until: now.Add(time.Minute), Ranking: &[13]residentBid{{Goal: "quest", Quest: heroFireStonePlan}}}
				case "reward":
					reward := w.newItem(w.game.Items[1612])
					reward.QuestReward = true
					w.addItem(e.inv, reward)
				case "ready":
					pet.HP = (w.petMaxHP(pet)*3 + 3) / 4
				case "reserve":
					e.char.Gold = w.residentProtectedGold(e)
				case "food":
					w.addItem(e.inv, w.newItem(w.game.Items[1612]))
				case "loan":
					r.credit.Principal = e.char.Gold - w.residentCashReserve(e)
				}
				party, pool, bag, gold := e.pets.Pets, slices.Clone(e.pets.Pool), *e.inv, e.char.Gold
				if w.residentNeedsTrainingPetClinic(e) != (scenario == "selected" || scenario == "riding" || scenario == "reward") {
					t.Error("unexpected clinic decision")
				}
				if party != e.pets.Pets || !slices.Equal(pool, e.pets.Pool) || bag != *e.inv || gold != e.char.Gold {
					t.Error("clinic quote changed protected resources")
				}
			})
		})
	}
}

// Run the real rescue before varying the injury. The next event can be
// accepted on the island, before the first return to the village.
func TestSamugirAcceptedEscortReturn(t *testing.T) {
	followSamugirDelivery(t, false, true, func(w *World, e *entity, now *time.Time, escort *Pet) {
		r := e.aiActor.resident
		start, fare := *now, r.nativeRouteFees[heroEntryFareKey]
		party, pool, shells := e.pets.Pets, slices.Clone(e.pets.Pool), w.countItem(e, 2414)
		for e.floor != samugirCircuit.homeFloor && now.Sub(start) < time.Minute {
			*now = now.Add(residentPulse)
			w.stepAIActors(*now, true, true, false)
		}
		if e.floor != samugirCircuit.homeFloor || !e.eventNow(64) || !e.eventDone(63) || r.lastScript != residentHeroIslandRescueScript.ID || !now.Before(r.lastScriptUntil) || residentSelectedBid(r.intent).Quest != heroWaterStonePlan || w.petAt(e, e.pets.Battle) != escort {
			t.Error("missing water stone handoff at home")
			return
		}
		// Hold food and HP constant across normal encounter outcomes.
		for i, it := range e.inv {
			if it != nil && !it.QuestReward && !it.Merged && residentMeat(w.itemDef(it)) {
				e.inv[i] = nil
			}
		}
		escort.HP = 527
		cost, quoted := w.residentHPTreatmentCost(e)
		if !quoted || w.residentRationsOnHand(e) != 0 || w.residentQuestTravelPet(e) >= 0 || w.petMaxHP(escort) != 1190 {
			t.Error("unexpected escort or supplies")
			return
		}
		gold, visits := e.char.Gold, 0
		for now.Sub(start) < 3*time.Minute {
			floor := e.floor
			*now = now.Add(residentPulse)
			w.stepAIActors(*now, true, true, false)
			if !e.eventDone(63) || !e.eventNow(64) || e.pets.Pets != party || !slices.Equal(e.pets.Pool, pool) || w.countItem(e, 2414) < shells || !r.nativeRouteFees[heroEntryFareKey].Equal(fare) || e.char.Gold < w.residentProtectedGold(e) {
				t.Error("lost quest, pets, fare or protected assets")
				return
			}
			if e.floor == samugirCircuit.clinicFloor && floor != e.floor {
				visits++
			}
			if floor == samugirCircuit.villageFloor && (e.floor == 500 || e.floor == fishingOutskirts) {
				if visits != 1 || escort.HP != 1190 || w.petAt(e, e.pets.Battle) != escort || escort.Away || gold-e.char.Gold != cost || residentSelectedBid(r.intent).Quest != heroWaterStonePlan {
					t.Errorf("visits=%d hp=%d fee=%d want=%d goal=%s", visits, escort.HP, gold-e.char.Gold, cost, residentSelectedBid(r.intent).Quest)
				}
				return
			}
		}
		t.Error("did not depart after the rescue")
	})
}

func TestSamugirAcceptedClinicVeto(t *testing.T) {
	for _, reason := range []string{"loyalty", "level", "expired", "later", "completed", "other", "done", "visited"} {
		t.Run(reason, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, pet := samugirEscortHome(t, w, 527)
				r := e.aiActor.resident
				e.setEventNow(64)
				r.intent = residentIntent{Goal: "quest", Until: now.Add(time.Minute), Ranking: &[13]residentBid{{Goal: "quest", Quest: heroWaterStonePlan}}}
				if !w.samugirEscortNeedsClinic(e, pet) {
					t.Error("missing eligible control")
					return
				}
				switch reason {
				case "loyalty":
					pet.VariableAI = 0
					pet.VariableAI = (44 - w.petLoyalty(e, pet)) * 100
					if w.petLoyalty(e, pet) != 44 {
						t.Error("loyalty control")
					}
				case "level":
					pet.Level = e.char.Level - 13
				case "expired":
					r.intent.Until = *now
				case "later":
					e.setEventNow(55)
				case "completed":
					e.setEventDone(55)
				case "other":
					r.intent.Ranking[0].Quest = heroFireStonePlan
				case "done":
					e.clearEventNow(64)
					e.setEventDone(64)
				case "visited":
					r.clinicVisited = true
				}
				if w.samugirEscortNeedsClinic(e, pet) {
					t.Error("unnecessary clinic detour")
				}
			})
		})
	}
}
