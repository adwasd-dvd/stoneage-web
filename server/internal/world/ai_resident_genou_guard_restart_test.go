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

type genouGuardRestartCase2703 struct {
	name                          string
	split, shared, growth, expiry bool
	rebirth, replaceMount, legacy bool
	boundary                      time.Duration
}

type genouGuardRestartSnapshot2703 struct {
	key               string
	loss              genouGuardLoss
	paidAt, hold      time.Time
	restored          residentTrainingLoadout
	gold, floor, x, y int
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
	if !written.At.Equal(snap.loss.At) || written.Build != snap.loss.Build || written.PaidBuild != nil ||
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
		if main == nil || mount == nil || main.HP != 1 || mount.HP != 1 ||
			!loss.At.Equal(snap.loss.At) || loss.Build != snap.loss.Build ||
			!r.nativeRouteFees[genouDeathHoldKey].Equal(snap.hold) || w.genouPaidRetryBlock(e) == "" {
			t.Fatal("new World must start with the same guard loss, injuries and unexpired hold")
		}
		for _, slot := range []int{1, 3, 4} {
			if pet := w.petAt(e, slot); pet != nil && pet.HP != w.petMaxHP(pet) {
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
		w.healPets(e)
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
	data, err = json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
