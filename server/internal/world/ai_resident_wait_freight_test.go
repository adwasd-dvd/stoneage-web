package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Two carriers have loaded. The resident starts walking from the gate while
// a third carrier is already at the counter and can take the final slot.
func withWaitFreight(t *testing.T, level int, script, encounters bool, run func(*World, *entity, *entity, *time.Time)) {
	t.Helper()
	w, _, game := setup(t)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(151, 19))
		if err := w.LoadAIActors(t.Context(), 1, 4); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		w.aiActors.residentRescue = true
		w.aiActors.scripts = map[string]*activities.Script{residentFreightScript.ID: &residentFreightScript}
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.decisionPoint = encounters
		now := time.Unix(saEra+3800, 0)
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		w.Rules.EncounterRate = 0
		if encounters {
			w.Rules.EncounterRate, w.Rules.DropRate = 12, 1
		}
		clerk := w.freightClerk(&fishingFreight)
		profiles := w.aiActors.profiles[aiCompanionProfiles : aiCompanionProfiles+4]
		for i, p := range profiles {
			r := p.resident
			r.circuit = &fishingCircuit
			e := w.placeAIActor(p, clerk.floor, clerk.x-1, clerk.y)
			e.inv = &inventory{}
			e.setEventDone(4)
			e.char.Level, e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 25, 55, 55, 55, 40
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.char.Gold = 300
			r.nextGearSupply, r.nextEnergySupply = now.Add(time.Hour), now.Add(time.Hour)
			if i == 1 || i == 2 {
				if ok, why := w.tryResidentFreightPickup(e, true); !ok || !residentHasFreight(e) {
					t.Errorf("initial load: %s", why)
					return
				}
			}
		}
		e := profiles[0].entity
		r := e.aiActor.resident
		door := fishingCircuit.returnVillage[0]
		w.placeOnFloor(e, fishingOutskirts, door.x+4, door.y, 0)
		r.doorOffset = 0
		r.training.gateLayover = true
		r.training.gateRecheck = now.Add(residentGateRecheck)
		if !script {
			r.nextScriptTrial = now.Add(time.Hour)
		}
		reward := w.newItem(game.Items[1612])
		reward.QuestReward = true
		e.inv[data.EquipSlots] = reward
		e.char.Level = level
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
		w.observeResidentWorkLedger(e)
		e.stepTokens = StepBurst
		if _, waiting := w.observeResidentWait(e, now); !waiting {
			t.Error("missing gate wait")
			return
		}
		r.waitCap.since = now.Add(-residentWaitAlternativeAfter)
		if !w.stepResidentWaitCap(e) || r.intent.Goal != "freight" || (r.script != nil) != script || residentHasFreight(e) {
			t.Errorf("expected empty freight approach, got %q", r.intent.Goal)
			return
		}
		w.observeResidentWorkLedger(e)
		run(w, e, profiles[3].entity, &now)
		if !slices.Contains(e.pets.Pets[:], pet) || pet == nil || !slices.ContainsFunc(e.inv[:], func(it *Item) bool { return it != nil && it.QuestReward && it.ID == 1612 }) {
			t.Error("original pet or reward lost")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

func stepWaitFreight(w *World, e *entity, now *time.Time) {
	*now = now.Add(time.Second)
	e.stepTokens = StepBurst
	if e.fight != nil {
		w.aiBattleCommands(e)
		w.tryResolve(e.fight.room)
		return
	}
	w.stepAIResident(e)
	w.observeResidentWorkLedger(e)
}

func TestResidentWaitFreightProgress(t *testing.T) {
	for _, tc := range []struct {
		name  string
		level int
	}{
		{"idle hunt", 8}, {"route available", 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withWaitFreight(t, tc.level, false, true, func(w *World, e, other *entity, now *time.Time) {
				r := e.aiActor.resident
				if ok, _ := w.tryResidentFreightPickup(other, true); !ok || !residentHasFreight(other) || r.decision.active == nil {
					t.Error("missing competitor or measured decision")
					return
				}
				original := r.decision.active
				hunt, train := 0, 0
				for step := 1; step <= 1800; step++ {
					before, level, activity, fighting := e.char.Exp, e.char.Level, r.activity, e.fight != nil
					stepWaitFreight(w, e, now)
					if step == 1 && !r.waitCap.freightFull {
						t.Error("missing capacity rejection")
						return
					}
					if step == 10 && (original == r.decision.active || r.intent.Goal == "freight") {
						t.Error("still measuring the rejected walk")
						return
					}
					if residentHasFreight(e) {
						t.Error("overbooked")
						return
					}
					if fighting && (e.char.Exp > before || e.char.Level > level) {
						if activity == activityForage && hunt == 0 {
							hunt = step
						}
						if activity == activityTraining {
							train = step
							break
						}
					}
				}
				t.Logf("first hunt and training XP at %d and %d", hunt, train)
				if train == 0 || tc.level == 8 && (hunt == 0 || hunt >= 120 || hunt >= train) || tc.level == 25 && hunt != 0 {
					t.Error("missing productive fallback or training return")
				}
			})
		})
	}
}

func TestResidentWaitFreightRelease(t *testing.T) {
	for _, tc := range []struct {
		name    string
		script  bool
		release int
	}{
		{"reserved", true, 0}, {"at gate", false, 4}, {"after gate", false, 35}, {"unavailable", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withWaitFreight(t, 25, tc.script, false, func(w *World, e, other *entity, now *time.Time) {
				ok, why := w.tryResidentFreightPickup(other, true)
				if tc.script && (ok || why != residentFreightFull) || !tc.script && (!ok || !residentHasFreight(other)) {
					t.Error("wrong slot owner")
					return
				}
				initial := e.char.Gold
				for step := 1; step <= 1050; step++ {
					if step == tc.release {
						dest := w.freightClerk(&samugirFreight)
						w.placeOnFloor(other, dest.floor, dest.x-1, dest.y, 0)
						if !w.residentDeliveryStep(other) || residentHasFreight(other) {
							t.Error("release failed")
							return
						}
					}
					stepWaitFreight(w, e, now)
					if !tc.script && (tc.release == 0 || step < tc.release) && (residentHasFreight(e) || e.char.Gold != initial) {
						t.Error("charged while full")
						return
					}
					if e.char.Gold > initial {
						break
					}
				}
				pickups, paid := 0, 0
				for _, h := range e.aiActor.history {
					switch h.Kind {
					case "揽货":
						pickups++
					case "货运结算":
						paid++
					}
				}
				if !tc.script && tc.release == 0 {
					if pickups != 0 || paid != 0 {
						t.Error("phantom order")
					}
				} else if pickups != 1 || paid != 1 || e.char.Gold <= initial || residentHasFreight(e) {
					t.Errorf("pickup=%d paid=%d net=%d", pickups, paid, e.char.Gold-initial)
				}
			})
		})
	}
}

func TestResidentWaitFreightGuards(t *testing.T) {
	for _, mode := range []string{"cancel", "replace", "new freight", "expired", "stake", "shuttle", "low HP", "cooldown", "no deposit", "injured later", "reload rejected", "reload loaded"} {
		t.Run(mode, func(t *testing.T) {
			withWaitFreight(t, 8, false, true, func(w *World, e, other *entity, now *time.Time) {
				r := e.aiActor.resident
				switch mode {
				case "low HP", "cooldown", "no deposit":
					switch mode {
					case "low HP":
						e.char.HP = 1
					case "cooldown":
						r.nextFreight = now.Add(time.Hour)
					case "no deposit":
						e.char.Gold = w.residentCashReserve(e)
					}
					_, _, _, why := w.residentPickupOffer(e, true)
					gold := e.char.Gold
					if why == "" || why == residentFreightFull || w.stepResidentSelectedSkill(e) || r.waitCap.freightFull || e.char.Gold != gold {
						t.Errorf("other rejection treated as capacity: %s", why)
					}
					return
				case "reload loaded":
					for range 60 {
						stepWaitFreight(w, e, now)
						if residentHasFreight(e) {
							break
						}
					}
					if !residentHasFreight(e) || r.freightAccount.Deposit <= 0 || r.waitCap.awaitingFreight(e) {
						t.Error("expected paid load")
						return
					}
					checkWaitFreightReload(t, w, e, true)
					return
				}
				if ok, _ := w.tryResidentFreightPickup(other, true); !ok || !residentHasFreight(other) {
					t.Error("competitor did not load")
					return
				}
				for range 10 {
					stepWaitFreight(w, e, now)
					if e.floor == fishingVillage {
						break
					}
				}
				if !r.waitCap.freightFull || e.floor != fishingVillage || !r.training.gateLayover {
					t.Error("missing rejection at gate")
					return
				}
				switch mode {
				case "cancel":
					r.intent = residentIntent{}
				case "replace":
					r.intent = residentIntent{Goal: "rest", Until: now.Add(time.Minute)}
				case "new freight":
					ranking := *r.intent.Ranking
					r.intent.Ranking = &ranking
				case "expired":
					r.intent.Until = *now
				case "stake":
					r.credit.FreightStake = 64
				case "shuttle":
					r.freightAccount.ShuttleLegs = 1
				case "injured later":
					e.char.HP = 1
				case "reload rejected":
					checkWaitFreightReload(t, w, e, false)
					return
				}
				intent, account, stake, gold := r.intent, r.freightAccount, r.credit.FreightStake, e.char.Gold
				if w.reconsiderWaitFreight(e, &r.waitCap, *now) || r.intent != intent || r.freightAccount != account || r.credit.FreightStake != stake || e.char.Gold != gold {
					t.Error("superseded or protected work changed")
				}
			})
		})
	}
}

func checkWaitFreightReload(t *testing.T, old *World, e *entity, loaded bool) {
	t.Helper()
	account, gold, bag := e.aiActor.resident.freightAccount, e.char.Gold, e.inv.String()
	now := old.now()
	// Wares are lost on logout. A paid carrier must stay online and
	// recover from its last durable snapshot, not a forced logout.
	if loaded {
		if old.residentCanPause(e.aiActor) {
			t.Error("allowed logout with wares")
			return
		}
		old.saveAIActor(e)
	} else {
		old.removeAIActor(e.aiActor)
	}
	if !old.Flush(8 * time.Second) {
		t.Error("save timeout")
		return
	}
	w := New(old.game, old.db, old.log, 1)
	defer func() {
		if !w.Flush(8 * time.Second) {
			t.Error("reload timeout")
		}
		close(w.saves)
	}()
	w.now = func() time.Time { return now }
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return
	}
	w.EnableAIResidentExpeditions()
	w.aiActors.residentRescue = true
	w.Rules.EncounterRate = 0
	w.RecordAIHistory = true
	p := w.aiActors.profiles[aiCompanionProfiles]
	w.startAIResident(p)
	after, r := p.entity, p.resident
	if after == nil || after.char.Gold != gold || after.inv.String() != bag || r.freightAccount != account || residentHasFreight(after) != loaded || r.waitCap.freightWalk != nil {
		t.Error("reload changed cargo, receipt, balance or wait")
		return
	}
	if !loaded {
		if r.intent.Goal != "" || w.stepResidentSelectedSkill(after) || after.char.Gold != gold {
			t.Error("replayed rejected bid after reload")
		}
		return
	}
	_, good, margin := w.residentFreightQuote(w.freightClerk(&fishingFreight), &samugirFreight)
	if margin <= 0 || account.Units*good.price != account.Deposit || w.residentCanPause(p) {
		t.Error("invalid restored deposit or pause")
		return
	}
	for range 1050 {
		stepWaitFreight(w, after, &now)
		if !residentHasFreight(after) {
			if after.floor != samugirFreight.floor || after.char.Gold != gold+account.Units*(good.price+margin) || r.freightAccount.Cargo != 0 {
				t.Error("missing exact payment at destination")
			}
			return
		}
		if after.char.Gold != gold || r.freightAccount != account {
			t.Error("changed paid order in transit")
			return
		}
	}
	t.Error("no delivery after reload")
}
