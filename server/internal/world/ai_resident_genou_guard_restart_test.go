package world

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/store"
)

func TestGenouGuardWoundedPairRestart2703(t *testing.T) {
	for _, tc := range []genouGuardRestartCase2703{
		{name: "heal_native_first"},
		{name: "heal_shared_first", split: true, shared: true},
		{name: "growth_native_first", growth: true},
		{name: "growth_shared_first", split: true, growth: true, shared: true},
		{name: "one_tick_before_checkout_basis_expiry", boundary: -time.Nanosecond},
		{name: "at_checkout_basis_expiry", expiry: true},
		{name: "other_rebirth_does_not_inherit_loss", rebirth: true},
		{name: "substitute_same_stats_is_not_original_mount", replaceMount: true},
		{name: "legacy_guard_record_does_not_guess_a_pair", legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paidCase := "same_battle_wounds_ration_heals_fighter"
			if tc.split {
				paidCase = "mount_first_wounds_ration_heals_fighter"
			}
			checkGenouTwoPetFareWithRestart2703(t, 11208, false, false, false, false, paidCase, &tc)
		})
	}
}

func TestGenouGuardPaidSaveEdges2703(t *testing.T) {
	for _, tc := range []genouGuardRestartCase2703{
		{name: "main_only_after_loss", single: "fighter"},
		{name: "rider_only_after_loss", single: "rider", shared: true},
		{name: "native_payment_before_first_loss", preLoss: true},
		{name: "shared_payment_before_first_loss_same_tick", preLoss: true, shared: true},
		{name: "two_restarts_then_switch_slots_before_expiry", repeat: true, swap: true, boundary: -time.Nanosecond},
		{name: "real_growth_one_charge_then_another_loss_with_room", growth: true, growthRecheck: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paidCase := "same_battle_wounds_ration_heals_fighter"
			switch tc.single {
			case "fighter":
				paidCase = "injured_main_native_checkout"
			case "rider":
				paidCase = "injured_mount_shared_checkout"
			}
			if tc.preLoss && tc.shared {
				paidCase = "mount_first_wounds_ration_heals_fighter"
			}
			checkGenouTwoPetFareWithRestart2703(t, 11208, false, false, false, false, paidCase, &tc)
		})
	}
}

type genouGuardRestartCase2703 struct {
	name                                 string
	split, shared, growth, expiry        bool
	rebirth, replaceMount, legacy        bool
	boundary                             time.Duration
	preLoss, repeat, swap, growthRecheck bool
	single                               string
}

type genouGuardRestartSnapshot2703 struct {
	key                                 string
	loss                                genouGuardLoss
	paidAt, hold                        time.Time
	restored, paidBuild                 residentTrainingLoadout
	paidFighterHP, paidBattle, paidRide int
	gold, floor, x, y                   int
}

// Reproduce the real save/load boundary, not an in-memory snapshot round trip
// that leaves session-only pet pointers in place. New World gets only the
// committed profile bytes in a fresh test DB; no shared game saves are used.
func checkGenouGuardRestart2703(t *testing.T, old *World, snap genouGuardRestartSnapshot2703, tc genouGuardRestartCase2703) {
	t.Helper()
	if snap.key == "" || !old.Flush(8*time.Second) {
		t.Fatal("guard snapshot not written")
	}
	raw, err := old.db.GetKV(t.Context(), snap.key)
	if err != nil {
		t.Fatal(err)
	}
	var saved aiActorSave
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatal(err)
	}
	written := saved.GenouGuardLosses[snap.floor]
	if tc.preLoss {
		if len(saved.GenouGuardLosses) != 0 || !saved.NativeRouteFees[genouDeathHoldKey].IsZero() || saved.Gold != snap.gold ||
			len(saved.GenouPaid) == 0 {
			t.Fatal("first payment must already be in the committed snapshot, with no invented guard loss or hold")
		}
	} else if !written.At.Equal(snap.loss.At) || written.Build != snap.loss.Build || written.PaidBuild != nil ||
		written.Life != snap.loss.Life || written.Rebirth != snap.loss.Rebirth || saved.Gold != snap.gold ||
		!saved.NativeRouteFees[genouDeathHoldKey].Equal(snap.hold) {
		t.Fatal("committed profile does not contain the actual loss and pre-treatment holdings")
	}
	if tc.legacy {
		raw = genouGuardLegacyLoss2703(t, raw, snap.floor)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "restart.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.PutKV(t.Context(), snap.key, raw); err != nil {
		t.Fatal(err)
	}

	clock := snap.loss.At.Add(time.Second) // restart before death protection expires
	if tc.preLoss {
		clock = snap.paidAt // both checkouts and real defeat can share the same tick
	}
	w := New(old.game, db, old.log, 1)
	t.Cleanup(func() { close(w.saves) })
	w.now = func() time.Time { return clock }
	w.UseAIDialogue(t.Context())
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	if err := w.EnableResidentWorkLedger("on"); err != nil {
		t.Fatal(err)
	}
	w.aiActors.nextTick = snap.paidAt.Add(2 * residentScriptFailMemory)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })

	complete := false
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		if p.key != snap.key {
			t.Fatal("loaded a different resident")
		}
		// Place the fixture back at the counter to isolate payment from the
		// clinic walk; healing and formation below use the production helpers.
		e := w.placeAIActor(p, fishingVillage, snap.x, snap.y)
		const ticket = "feather:1400"
		count := func() int { return w.residentQuestFeatherCount(e, ticket) }
		if e == nil || e.char.Gold != snap.gold || count() != 1 {
			t.Fatal("reloaded money or tickets differ from the settled profile")
		}
		r := e.aiActor.resident
		loss := r.genouGuardLosses[snap.floor]
		main, mount := w.petAt(e, 0), w.petAt(e, 2)
		if tc.preLoss {
			if main == nil || mount == nil || main.HP != snap.paidFighterHP || mount.HP != 1 || len(r.genouGuardLosses) != 0 ||
				!r.nativeRouteFees[genouDeathHoldKey].IsZero() || w.genouPaidRetryBlock(e) != "" ||
				r.genouPaid == nil || r.genouPaid.serial != 1 || !r.genouPaid.at.Equal(snap.paidAt) || r.genouPaid.build != snap.paidBuild ||
				r.genouPaid.restoredPair(e, main, mount, clock).build != snap.restored {
				t.Fatal("first checkout must bind to the actual reloaded pets, without treating payment/reload as defeat")
			}
			if e.pets.Battle != snap.paidBattle || e.pets.Ride != snap.paidRide || w.residentTrainingLoadout(e) != snap.paidBuild {
				t.Fatal("first-loss arm must begin with the actual substitute lineup")
			}
			if spent := buyGenouSavedFare2703(t, w, e, !tc.shared); spent != 7500 || count() != 2 || r.genouPaid.serial != 2 ||
				r.genouPaid.restoredPair(e, main, mount, clock).order != 1 {
				t.Fatalf("same-tick second ticket: debit=%d tickets=%d; new debit must retain the original witness source", spent, count())
			}
			snap.gold = e.char.Gold
			loss = settleGenouSavedFare2703(t, w, e, snap.floor, snap.gold)
			snap.loss, snap.hold = loss, r.nativeRouteFees[genouDeathHoldKey]
			if !loss.At.Equal(snap.paidAt) || !loss.At.Equal(clock) || !snap.hold.Equal(clock.Add(residentScriptDeathHold)) ||
				!r.genouPaid.beforeLoss(0, 1, snap.paidAt, loss.At) || !r.genouPaid.beforeLoss(0, 2, snap.paidAt, loss.At) ||
				r.genouPaid.beforeLoss(0, 3, snap.paidAt, loss.At) {
				t.Fatal("real defeat must distinguish purchases before it from one after it at the same time")
			}
			w.placeOnFloor(e, fishingVillage, snap.x, snap.y, 0)
		}
		if tc.single != "" {
			if r.genouPaid == nil || main == nil ||
				(tc.single == "fighter" && (main.HP != 1 || mount != nil || r.genouPaid.injuredPet(e, main, clock).build != snap.restored)) ||
				(tc.single == "rider" && (mount == nil || mount.HP != 1 || r.genouPaid.injuredMount(e, mount, clock).build != snap.restored)) ||
				!loss.At.Equal(snap.loss.At) || loss.Build != snap.loss.Build || w.genouPaidRetryBlock(e) == "" {
				t.Fatal("the single original wounded individual must bind independently of a restored pair")
			}
		} else if main == nil || mount == nil || main.HP != 1 || mount.HP != 1 ||
			!loss.At.Equal(snap.loss.At) || loss.Build != snap.loss.Build ||
			!r.nativeRouteFees[genouDeathHoldKey].Equal(snap.hold) || w.genouPaidRetryBlock(e) == "" {
			t.Fatal("new World must start with the same guard loss, injuries and unexpired hold")
		}
		if tc.repeat {
			// Place/save has already used the final instances. Re-read those bytes
			// in yet another World; the original payment timestamp must survive.
			if entry := r.genouPaid.restoredPair(e, main, mount, clock); !entry.at.Equal(snap.paidAt) {
				t.Fatal("first restore renewed or lost the actual checkout deadline")
			}
			complete = true
			return
		}
		for _, slot := range []int{1, 3, 4} {
			if pet := w.petAt(e, slot); tc.single == "" && pet != nil && pet.HP != w.petMaxHP(pet) {
				t.Fatalf("slot %d would also be treated; this case must heal only the original pair", slot)
			}
		}
		clock = snap.hold
		if tc.expiry || tc.boundary != 0 {
			clock = snap.paidAt.Add(residentScriptFailMemory).Add(tc.boundary)
			if !loss.recent(e.char.ID, e.char.Trans, clock) {
				t.Fatal("boundary must expire the checkout basis, not the later guard loss")
			}
		}
		// A synthetic alternate-life control, not a rebirth execution.
		if tc.rebirth {
			e.char.Trans++
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if tc.single == "fighter" {
			main.HP = w.petMaxHP(main) // the defeated reserve is intentionally left wounded
		} else {
			w.healPets(e)
		}
		r.returning, r.nextPetQuest = false, time.Time{}
		if tc.replaceMount {
			// Keep the original distinct and present, but no longer carried.
			// A different animal in the same slot with the same opening stats
			// cannot inherit the old pair's comparison.
			w.dismount(e)
			fresh := *mount
			fresh.FreeName = "restart alternate mount"
			e.pets.Pool = append(e.pets.Pool, mount)
			e.pets.Pets[2], mount = &fresh, &fresh
		}
		if tc.swap {
			w.dismount(e)
			e.pets.Pets[0], e.pets.Pets[2] = e.pets.Pets[2], e.pets.Pets[0]
			e.pets.Battle = 2 // the same individual now occupies a different carried slot
			w.saveAIActor(e)
		}
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		current := w.residentTrainingLoadout(e)
		if w.petAt(e, e.pets.Battle) != main || w.petAt(e, e.pets.Ride) != mount ||
			!current.saferForPaidRetry(snap.loss.Build) || !tc.rebirth && current != snap.restored {
			t.Fatal("recovery must restore the expected battle and ride roles and clear the weaker-loss bar")
		}
		if tc.growth {
			mount.Str += 15000
			mount.Tgh += 15000
			mount.Vital += 15000
			w.healPets(e)
			current = w.residentTrainingLoadout(e)
			if !current.saferForPaidRetry(snap.restored) {
				t.Fatal("growth must cross the original healthy pair's bar")
			}
		}
		plan := activityPlanByID(t, genouQuestID)
		offer := w.residentFeatherOffer(e, e.floor, ticket, e.char.Gold)
		if offer.shop == nil || offer.good.price != 7500 || !residentCounter(offer.shop).reached(e.x, e.y) {
			t.Fatal("no real 7500-feather counter at the reloaded position")
		}
		buy := func(shared bool) int {
			gold := e.char.Gold
			if shared {
				task := &playerAssistTask{goldRemaining: 7500, care: &playerAssistCare{kind: careSupply, circuit: r.circuit,
					supply: &playerAssistSupply{lines: []supplyLine{{category: supplyItem, shop: offer.shop, good: offer.good,
						count: 1, item: activities.ContractItem{Name: ticket}, need: 2, genouRetryFare: true}}}}}
				e.assistTask = task
				w.stepCareSupply(e, task)
				e.assistTask = nil
				if task.care.supply.spent != gold-e.char.Gold {
					t.Fatal("shared counter spent disagrees with the real gold delta")
				}
			} else {
				w.stepResidentQuestTravel(e, plan)
			}
			return gold - e.char.Gold
		}
		allow := tc.growth || tc.expiry || tc.rebirth || tc.replaceMount || tc.legacy
		why := w.genouPaidRetryBlock(e)
		spent := buy(tc.shared)
		if allow {
			if why != "" || spent != 7500 || e.char.Gold != snap.gold-7500 || count() != 2 {
				t.Fatalf("qualified checkout: reason=%q debit=%d tickets=%d; want empty reason, 7500, 2", why, spent, count())
			}
			if again := buy(true); again != 0 || e.char.Gold != snap.gold-7500 || count() != 2 {
				t.Fatalf("filled two-ticket budget re-charged %d", again)
			}
			if tc.growth {
				updated := r.genouGuardLosses[snap.floor]
				if updated.PaidBuild == nil || *updated.PaidBuild != current || !updated.At.Equal(loss.At) || updated.Build != loss.Build {
					t.Fatal("real growth did not record one retry payment without replacing the historical loss or its deadline")
				}
				if tc.growthRecheck {
					clock = clock.Add(time.Second)
					settleGenouSavedFare2703(t, w, e, snap.floor, snap.gold-7500)
					clock = clock.Add(residentScriptDeathHold)
					w.placeOnFloor(e, fishingVillage, snap.x, snap.y, 0)
					e.char.HP, e.char.MP = w.maxHPMP(e)
					w.healPets(e)
					r.returning, r.nextPetQuest = false, time.Time{}
					w.maintainAIActorMount(e)
					w.improveResidentBattlePet(e)
					if count() != 1 || w.residentTrainingLoadout(e) != current || w.genouPaidRetryBlock(e) == "" ||
						buy(false) != 0 || buy(true) != 0 || count() != 1 || e.char.Gold != snap.gold-7500 {
						t.Fatal("unchanged grown lineup must not pay again after another real loss with room for one more ticket")
					}
				}
			}
		} else {
			if why == "" || spent != 0 || e.char.Gold != snap.gold || count() != 1 {
				t.Fatalf("first counter (shared=%t) after restart: reason=%q debit=%d tickets=%d; want refusal, 0, 1", tc.shared, why, spent, count())
			}
			if again := buy(!tc.shared); again != 0 || e.char.Gold != snap.gold || count() != 1 ||
				r.genouGuardLosses[snap.floor].PaidBuild != nil {
				t.Fatalf("second counter after refusal changed holdings or marked a fare: debit=%d tickets=%d", again, count())
			}
		}
		complete = true
	})
	if !complete || w.Panics() != 0 {
		t.Fatalf("new World did not finish the checkout comparison: panics=%d", w.Panics())
	}
	if tc.repeat {
		tc.repeat = false
		checkGenouGuardRestart2703(t, w, snap, tc)
	}
}

// Preserve just the loss fields written by the old implementation. No pet
// references or healed roster are fabricated in the legacy profile.
func genouGuardLegacyLoss2703(t *testing.T, raw string, floor int) string {
	t.Helper()
	var profile map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &profile); err != nil {
		t.Fatal(err)
	}
	var losses map[string]map[string]json.RawMessage
	if err := json.Unmarshal(profile["aiGenouGuardLosses"], &losses); err != nil {
		t.Fatal(err)
	}
	id := strconv.Itoa(floor)
	old := make(map[string]json.RawMessage, 8)
	for _, key := range []string{"life", "rebirth", "at", "build", "paidBuild", "skill", "tacticFarePaid", "tacticSpent"} {
		if value := losses[id][key]; value != nil {
			old[key] = value
		}
	}
	if old["life"] == nil || old["at"] == nil || old["build"] == nil {
		t.Fatal("legacy fixture is missing the original loss")
	}
	losses[id] = old
	data, err := json.Marshal(losses)
	if err != nil {
		t.Fatal(err)
	}
	profile["aiGenouGuardLosses"] = data
	delete(profile, "aiGenouPaid") // old writer never stored independent paid evidence
	data, err = json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func buyGenouSavedFare2703(t *testing.T, w *World, e *entity, shared bool) int {
	t.Helper()
	plan := activityPlanByID(t, genouQuestID)
	const ticket = "feather:1400"
	gold := e.char.Gold
	offer := w.residentFeatherOffer(e, e.floor, ticket, gold)
	if offer.shop == nil || offer.good.price != 7500 || !residentCounter(offer.shop).reached(e.x, e.y) {
		t.Fatal("no native fare at the saved counter")
	}
	if !shared {
		w.stepResidentQuestTravel(e, plan)
		return gold - e.char.Gold
	}
	r := e.aiActor.resident
	task := &playerAssistTask{goldRemaining: 7500, care: &playerAssistCare{kind: careSupply, circuit: r.circuit,
		supply: &playerAssistSupply{lines: []supplyLine{{category: supplyItem, shop: offer.shop, good: offer.good,
			count: 1, item: activities.ContractItem{Name: ticket}, need: 2, genouRetryFare: true}}}}}
	e.assistTask = task
	w.stepCareSupply(e, task)
	e.assistTask = nil
	if task.care.supply.spent != gold-e.char.Gold {
		t.Fatal("shared counter settlement and gold delta differ")
	}
	return gold - e.char.Gold
}

func settleGenouSavedFare2703(t *testing.T, w *World, e *entity, floor, gold int) genouGuardLoss {
	t.Helper()
	plan := activityPlanByID(t, genouQuestID)
	const ticket = "feather:1400"
	count := func() int { return w.residentQuestFeatherCount(e, ticket) }
	if count() != 2 || !w.residentScriptUseItem(e, []string{ticket}) || e.floor != plan.StartFeather || count() != 1 || e.char.Gold != gold {
		t.Fatal("real departure must consume one existing ticket without a new charge")
	}
	for _, stage := range plan.Stage {
		if stage.Target.Floor != floor || stage.Target.Action != "battle" {
			continue
		}
		guard := w.residentActivityGuard(stage.Target, true)
		if genouRetryGuard(guard) != floor {
			continue
		}
		w.placeOnFloor(e, floor, guard.x, guard.y, 0)
		foes := w.npcEnemies(guard.npc.Arg)
		if len(foes) != 10 {
			t.Fatal("need the full native guard")
		}
		w.startBattleEncounter(e, foes, guard, func(string, []*entity) {}, nil)
		ft := e.fight
		if ft == nil || ft.initialTrainingLoadout == nil || !ft.b.F[ft.slot+5].Alive() ||
			*ft.initialTrainingLoadout != w.residentTrainingLoadout(e) {
			t.Fatal("need a living active pet and the real opening comparison")
		}
		ft.b.F[ft.slot].HP, ft.b.F[ft.slot+5].HP = 0, 0
		w.endBattle(ft.room, 1)
		loss := e.aiActor.resident.genouGuardLosses[floor]
		if e.fight != nil || !loss.At.Equal(w.now()) || count() != 1 || e.char.Gold != gold {
			t.Fatal("actual defeat must record the guard at the original price and holdings")
		}
		return loss
	}
	t.Fatal("guard not found")
	return genouGuardLoss{}
}
