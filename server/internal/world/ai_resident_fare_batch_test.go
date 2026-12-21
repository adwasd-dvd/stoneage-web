package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Start with a load already collected at the village gate. From dispatch
// to landing, only native drops, shop sales and travel change stock or cash.
// Reload controls vary one condition after checking the saved inventory.
func TestResidentFareBatch(t *testing.T) {
	for _, mode := range []string{"multiple", "small", "cancel", "reassign", "expired", "loss", "reserve",
		"reload-ready", "reload-last-tick", "reload-expired", "reload-cancel", "reload-reassigned",
		"reload-busy", "reload-missing", "reload-stale", "reload-wrong-key", "reload-low-reserve",
		"depart-ready", "depart-again", "depart-expired", "depart-cancel", "depart-reassigned",
		"depart-missing", "depart-no-start", "depart-low-reserve", "depart-stale", "depart-wrong-key",
		"depart-reward-start", "depart-reward-onward", "depart-arrival-expired", "depart-arrival-cancel",
		"depart-arrival-reassigned", "depart-arrival-replaced"} {
		t.Run(mode, func(t *testing.T) {
			scenario, reload := strings.CutPrefix(mode, "reload-")
			scenario, depart := strings.CutPrefix(scenario, "depart-")
			w, _, game := setup(t)
			w.Do(func() {
				w.rnd = rand.New(rand.NewPCG(32, 99))
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				w.aiActors.workLedger = residentLedgerOn
				w.Rules.DropRate = 1
				const id = "shinku-cave"
				plan := activityPlanByID(t, id)
				p := &activities.Script{ID: "fare-shinku", Title: plan.Title, Category: "任务", Code: [][]string{{"activity", id}}}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				w.aiActors.activityScripts = map[string]*activities.Script{id: p}
				e.setEventDone(4)
				e.setEventDone(31)
				e.char.Level, e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 85, 180, 180, 180, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := w.petAt(e, e.pets.Battle)
				for pet.Level < 80 {
					pet.Level++
					w.petLevelUp(pet)
				}
				pet.VariableAI = 10000
				pet.HP = w.petMaxHP(pet)
				w.rnd = rand.New(rand.NewPCG(151, 19))
				e.inv = &inventory{}
				reward := w.newItem(game.Items[1612])
				reward.QuestReward = true
				e.inv[data.EquipSlots] = reward
				stock := 10
				if mode == "reserve" {
					stock = 4
				}
				for i := 1; i <= stock; i++ {
					e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
				}
				reserve := w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan)
				target := 23000 + reserve
				gap := 110
				if mode == "small" {
					gap = 10
				}
				initial := target - gap
				e.char.Gold = initial
				w.observeResidentWorkLedger(e)
				bid := residentBid{Goal: "quest", Quest: id, Script: p.ID}
				r.intent = residentIntent{Goal: bid.Goal, Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
				w.runResidentScoredAction(e, bid)
				w.observeResidentWorkLedger(e)
				b := w.residentFareBlock(e)
				if b == nil || b.NeedGold != target || b.Filler == nil || b.Filler.Bid.Goal != "forage" {
					t.Error("missing selected forage filler")
					return
				}
				goal := r.earnGoal
				deadline := goal.Until
				if mode == "loss" || mode == "reserve" {
					if mode == "loss" {
						// Two real treatments cost more than the available six spare rations.
						for _, n := range w.floors[r.circuit.clinicFloor] {
							if n.npc != nil && n.npc.Function == "WindowHealer" {
								for range 2 {
									e.char.HP = 1
									w.healerReply(e, n, healHP, BtnYes, "")
								}
								break
							}
						}
						if initial-e.char.Gold <= 60 {
							t.Error("missing clinic expense")
						}
					}
					if slot := w.residentRecoverySlotFor(e, true, false, 10); slot == data.EquipSlots {
						t.Error("reward used for recovery")
					}
					if w.gateSaleDue(e) {
						t.Error("unprofitable or protected trip")
					}
					return
				}
				e.stepTokens = StepBurst
				if !w.stepResidentGateLayover(e) || r.gateFare == nil || (r.gateBatch != nil) != (mode != "small") {
					t.Errorf("no market trip goal=%s due=%v", r.intent.Goal, w.gateSaleDue(e))
					return
				}
				visits, income, cost, peak := 0, 0, 0, initial
				cancelled := false
				for step := 1; step <= 2000; step++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					floor, gold := e.floor, e.char.Gold
					if e.fight != nil {
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
					} else {
						w.stepAIResident(e)
						w.observeResidentWorkLedger(e)
					}
					if floor == r.circuit.marketFloor && e.floor == fishingVillage && !cancelled && visits == 1 && mode == "multiple" {
						if income != 60 || w.countItem(e, 1612) != residentMeatReserve+1 || r.gateBatch == nil || r.gateBatch.balance != initial+income || r.gateBatch.proceeds != 0 || w.gateSaleDue(e) {
							t.Error("first batch did not retain rations or settle actual proceeds")
							return
						}
					}
					if floor != e.floor && e.floor == r.circuit.marketFloor {
						visits++
						switch mode {
						case "cancel":
							r.earnGoal = nil
							cancelled = true
						case "expired":
							*now = r.gateForageUntil
							cancelled = true
						case "reassign":
							r.intent = residentIntent{Goal: "freight", Until: now.Add(time.Minute)}
							cancelled = true
						}
					}
					if e.char.Gold > gold {
						if e.floor != r.circuit.marketFloor {
							t.Error("non-market receipt")
							return
						}
						income += e.char.Gold - gold
					}
					cost += max(0, gold-e.char.Gold)
					peak = max(peak, e.char.Gold)
					stats := w.aiActors.workLedgerStats
					if peak < target && (stats.ResumeQueued != 0 || stats.Resumed != 0 || cost != 0) {
						t.Error("early dispatch or payment")
						return
					}
					if e.inv[data.EquipSlots] != reward || !reward.QuestReward || w.petAt(e, e.pets.Battle) != pet {
						t.Error("reward or pet changed")
						return
					}
					if cancelled && e.floor == fishingVillage {
						if income != 0 || r.gateBatch != nil || r.gateFare != nil || r.workLedger.Resume != nil {
							t.Errorf("cancelled sale survived income=%d batch=%t fare=%t resume=%t", income, r.gateBatch != nil, r.gateFare != nil, r.workLedger.Resume != nil)
						}
						return
					}
					if !cancelled && peak < target && (r.earnGoal != goal || !goal.Until.Equal(deadline) || w.residentFareBlock(e) == nil) {
						t.Error("lost fare")
						return
					}
					if reload && e.floor == plan.StartFeather || depart && cost == 23000 {
						if visits < 2 || income != gap || cost != 23000 || e.char.Gold != reserve || stats.ResumeQueued != 1 || stats.Resumed != 0 || r.script != nil {
							t.Error("expected a fully paid trip before the script started")
							return
						}
						checkShinkuReload(t, w, e, plan, scenario, depart)
						return
					}
					if r.script != nil && r.script.activityID == id {
						break
					}
				}
				stats := w.aiActors.workLedgerStats
				t.Logf("actual visits=%d receipts=%d cost=%d balance=%d queued=%d resumed=%d", visits, income, cost, e.char.Gold, stats.ResumeQueued, stats.Resumed)
				if reload || depart || cancelled || mode == "small" && (visits != 1 || income != gap) || mode == "multiple" && visits < 2 || income < gap || cost != 23000 || e.char.Gold < reserve || e.floor != plan.StartFeather || r.script == nil || r.script.activityID != id || stats.ResumeQueued != 1 || stats.Resumed != 1 {
					t.Error("expected exactly one funded departure")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

// Run inside the original world's Do callback. Only the save queue of the
// new world runs concurrently. Drive the resident and its clock explicitly.
func checkShinkuReload(t *testing.T, old *World, before *entity, plan activities.Plan, scenario string, depart bool) {
	t.Helper()
	bag, gold, pet := before.inv.String(), before.char.Gold, old.petAt(before, before.pets.Battle)
	now := old.now()
	old.removeAIActor(before.aiActor)
	if !old.Flush(8 * time.Second) {
		t.Error("resident save did not finish")
		return
	}
	w := New(old.game, old.db, old.log, 1)
	defer func() {
		if !w.Flush(8 * time.Second) {
			t.Error("reload save queue")
		}
		close(w.saves)
	}()
	w.now = func() time.Time { return now }
	w.UseAIDialogue(t.Context())
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return
	}
	w.EnableAIResidentExpeditions()
	w.RecordAIHistory = true
	w.Rules.EncounterRate, w.Rules.DropRate = old.Rules.EncounterRate, old.Rules.DropRate
	w.rnd = old.rnd
	w.aiActors.workLedger = residentLedgerOn
	p := old.aiActors.activityScripts[plan.ID]
	w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p}
	w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
	a := w.aiActors.profiles[aiCompanionProfiles]
	w.startAIResident(a)
	e, r := a.entity, a.resident
	floor := plan.StartFeather
	if depart {
		floor = fishingVillage
	}
	if e == nil || e.floor != floor || e.inv.String() != bag || e.char.Gold != gold || r.workLedger == nil || r.intent.Goal != "" || r.shinkuArrival != nil {
		t.Error("incomplete cold reload")
		return
	}
	l := r.workLedger
	res := l.Resume
	if res == nil || res.Bid.Script != p.ID || res.Bid.Quest != plan.ID || res.Tries != 1 || !now.Before(res.NextTry) || !now.Before(res.Deadline) {
		t.Error("missing original dispatch")
		return
	}
	tickets := func() [3]int {
		return [3]int{w.residentQuestFeatherCount(e, "feather:5106"), w.residentQuestFeatherCount(e, "feather:3300"), w.residentQuestFeatherCount(e, "feather:30502")}
	}
	assetsIntact := func() bool {
		reward, current := e.inv[data.EquipSlots], w.petAt(e, e.pets.Battle)
		return reward != nil && reward.QuestReward && reward.ID == 1612 && current != nil && current.Owner == pet.Owner && current.TempNo == pet.TempNo && current.EnemyID == pet.EnemyID
	}
	if depart && tickets() != [3]int{1, 1, 1} {
		t.Error("expected three paid tickets")
		return
	}
	var marked *Item
	var markedSlot int
	switch scenario {
	case "expired":
		res.Deadline = now.Add(time.Second)
	case "last-tick", "arrival-expired":
		res.Deadline = now.Add(2 * time.Second)
	case "cancel":
		l.Resume = nil
	case "wrong-key":
		res.Key = residentLedgerQuestKey + rexID
	case "stale":
		w.aiActors.activityScripts[plan.ID] = nil
	case "reassigned":
		r.intent = residentIntent{Goal: "freight", Until: now.Add(time.Minute)}
	case "low-reserve":
		e.char.Gold--
		gold--
	case "busy":
		if !w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: rexID}) || r.sharedAssist == nil {
			t.Error("expected a competing mine task")
			return
		}
	case "missing", "no-start", "reward-start", "reward-onward":
		name := "feather:3300"
		if scenario == "no-start" || scenario == "reward-start" {
			name = "feather:5106"
		}
		slot, it := w.residentScriptNamedItem(e, name)
		if it == nil || it.QuestReward {
			t.Error("missing ordinary ticket")
			return
		}
		if strings.HasPrefix(scenario, "reward-") {
			it.QuestReward = true
			marked, markedSlot = it, slot
		} else {
			e.inv[slot] = nil
		}
	}

	deadline, retry := res.Deadline, res.NextTry
	authorityIntact := func() bool {
		return res.Tries == 1 && res.Deadline.Equal(deadline) && res.NextTry.Equal(retry) && !res.ticketPaid && res.paidFeatherID == 0 && res.marketFare == nil &&
			res.Bid.fundedDispatch == nil && residentSelectedBid(r.intent).fundedDispatch == nil
	}
	// Only a fully paid departure should move this tick. A second load
	// must reconstruct the landing from the database without the local hint.
	arrival, interrupt := strings.CutPrefix(scenario, "arrival-")
	if depart && (scenario == "ready" || scenario == "again" || interrupt) {
		rations := w.countItem(e, 1612)
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.stepAIResident(e)
		w.observeResidentWorkLedger(e)
		stats := w.aiActors.workLedgerStats
		if e.floor != plan.StartFeather || tickets() != [3]int{0, 1, 1} || e.char.Gold != gold || w.countItem(e, 1612) != rations || !assetsIntact() ||
			r.shinkuArrival != res || l.Resume != res || r.script != nil || r.intent.Goal != "" || !authorityIntact() ||
			stats.ResumeApplied != 0 || stats.Resumed != 0 || stats.ResumeQueued != 0 {
			t.Error("expected one held-ticket flight without a purchase or early resume")
			return
		}
		if scenario == "again" {
			checkShinkuReload(t, w, e, plan, "ready", false)
			return
		}
		switch arrival {
		case "expired":
			scenario = "expired"
		case "cancel":
			l.Resume = nil
		case "reassigned":
			r.intent = residentIntent{Goal: "freight", Until: now.Add(time.Minute)}
		case "replaced":
			other := *res
			l.Resume = &other
		}
	}
	ready := scenario == "ready" || scenario == "last-tick"
	remaining := tickets()
	held := r.sharedAssist
	until := now.Add(3 * time.Second)
	if ready {
		until = now.Add(10 * time.Minute)
	}
	var run *residentScriptRun
	accepted := 0
	for tick := 1; now.Before(until); tick++ {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		wasActive := e.eventNow(plan.Event)
		if e.fight != nil {
			w.aiBattleCommands(e)
			w.tryResolve(e.fight.room)
		} else {
			w.stepAIResident(e)
			if tick == 1 && ready {
				run = r.script
				if run == nil || run.entryID != p.ID || run.activityID != plan.ID || r.sharedAssist != nil || l.Resume != nil || w.aiActors.workLedgerStats.Resumed != 1 {
					t.Error("first decision did not settle the exact landed script")
					return
				}
				if scenario == "last-tick" {
					// Simulate the deadline passing before the first observation.
					now = res.Deadline
				}
			}
			w.observeResidentWorkLedger(e)
		}
		if r.shinkuArrival != nil || !ready && tickets() != remaining {
			t.Error("arrival hint survived or an ineligible trip used a ticket")
			return
		}
		if marked != nil && (e.inv[markedSlot] != marked || !marked.QuestReward) {
			t.Error("reward ticket changed")
			return
		}
		if !wasActive && e.eventNow(plan.Event) {
			accepted++
		}
		if e.char.Gold != gold || !authorityIntact() {
			t.Error("repeated payment, retry or restored authority")
			return
		}
		if !assetsIntact() {
			t.Error("reward or battle pet changed")
			return
		}
		if held != nil && r.sharedAssist != held || r.script != nil && r.script.activityID == plan.ID && r.script != run {
			t.Error("unexpected takeover or repeat start")
			return
		}
	}
	stats := w.aiActors.workLedgerStats
	if stats.ResumeApplied != 0 || stats.ResumeQueued != 0 {
		t.Error("landing dispatched or queued the quest again")
	}
	if scenario == "expired" && stats.ResumeMisses.Deadline != 1 {
		t.Error("expired dispatch was not settled as a timeout")
	}
	if ready {
		if accepted != 1 || stats.Resumed != 1 || stats.ResumeQuests.Tracked != 1 || stats.ResumeFailed != 0 || l.Resume != nil {
			t.Errorf("accepted=%d resumed=%d tracked=%d failed=%d", accepted, stats.Resumed, stats.ResumeQuests.Tracked, stats.ResumeFailed)
		}
	} else if accepted != 0 || stats.Resumed != 0 || stats.ResumeQuests.Tracked != 0 {
		t.Error("ineligible landing started or recorded a resume")
	}
}
