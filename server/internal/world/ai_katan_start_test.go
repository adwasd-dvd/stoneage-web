package world

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/store"
)

func TestKatanFishStart(t *testing.T) {
	testKatanFishStart(t, false, false, false, false)
}

func TestKatanSamAfterFirstCatch(t *testing.T) {
	testKatanFishStart(t, true, false, false, false)
}

func TestKatanSamWithStoredCompanion(t *testing.T) {
	testKatanFishStart(t, true, true, false, false)
}

func TestKatanSamFirstFieldCare(t *testing.T) {
	t.Run("pending", func(t *testing.T) { testKatanFishStart(t, true, false, true, false) })
	t.Run("noGift", func(t *testing.T) { testKatanFishStart(t, true, false, true, true) })
}

func testKatanFishStart(t *testing.T, pair, stored, observeCare, noGift bool) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	g := testWorldGame(t)
	synctest.Test(t, func(t *testing.T) {
		db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "start.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		w := New(g, db, slog.Default(), 1)
		defer close(w.fam.saves)
		defer close(w.saves)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := w.LoadAIResidentScripts(lib); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()

		w.Rules.EncounterRate = 1
		w.rnd = rand.New(rand.NewPCG(88, 224))
		a := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(a, 3400, 63, 48)
		if e == nil {
			t.Fatal("missing resident")
		}
		prepareSharedAssistResident(w, e)
		e.noenemy = 0 // Allow native encounters throughout the walk.
		e.char.Level, e.char.Charm, e.char.Gold = 80, 90, 100000
		e.char.Str, e.char.Vital, e.char.Dex, e.char.Tgh = 25, 70, 90, 60
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets.Pets[0] = nil
		e.pets.Pets[1] = nil
		if stored {
			// A personal fish of the requested species must neither satisfy
			// the hunt nor be withdrawn for the later exchange.
			e.pets.Pool = append(e.pets.Pool, &Pet{TempNo: 224, HP: 100, Name: "邦恩吉", Level: 25, Owner: e.char.ID, FreeName: "旧伙伴"})
		}
		// Otherwise the higher-ranked Jan errand also buys this feather.
		for _, bit := range []int{20, 21, 22} {
			e.setEventDone(bit)
		}
		e.setEventNow(35)
		if w.countItem(e, 13066) != 0 {
			t.Fatal("unexpected feather")
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		var hunt *residentScriptRun
		purchased, finished := false, false
		for range 4000 {
			time.Sleep(300 * time.Millisecond)
			w.Do(func() {
				if run := a.resident.script; hunt == nil && run != nil && run.entryID == airlineFishPrepared {
					hunt = run
					if e.floor == 3400 && e.char.Gold == 98000 && w.countItem(e, 13066) == 1 {
						purchased = true
					}
				}
				finished = hunt != nil && e.fight == nil && (hunt.huntCaught && !pair || a.resident.script != hunt)
			})
			if finished {
				break
			}
		}
		var sam *residentScriptRun
		if pair && finished {
			w.Do(func() {
				// Isolate the second walk from transfer, cooldown and bid selection.
				if !hunt.huntCaught {
					return
				}
				w.warpTo(e, 1000, 92, 99)
				a.resident.nextScriptTrial = time.Time{}
				a.resident.returning = false
				if a.resident.script != nil || !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: airlineFishSam}) {
					t.Errorf("cannot start Sam: active=%v", a.resident.script != nil)
					return
				}
				sam = a.resident.script
			})
			for i := 0; sam != nil && i < 4000; i++ {
				time.Sleep(300 * time.Millisecond)
				stop := false
				w.Do(func() { stop = e.fight == nil && (sam.huntCaught || a.resident.script != sam) })
				if stop {
					break
				}
			}
		}
		cancel()
		<-done
		if hunt != nil {
			t.Logf("travel battles=%d target battles=%d sightings=%d attempts=%d caught=%t", hunt.huntTravelBattles, hunt.huntBattles, hunt.huntSightings, hunt.huntAttempts, hunt.huntCaught)
		}
		if w.Panics() != 0 || !purchased || !finished || !hunt.huntCaught || hunt.huntAttempts < 1 {
			t.Fatalf("floor=%d goal=%s intent=%s gold=%d purchased=%v hunt=%v finished=%v panics=%d", e.floor, a.goal, a.resident.intent.Goal, e.char.Gold, purchased, hunt != nil, finished, w.Panics())
		}
		if pair {
			if sam == nil || sam.entryID != airlineFishSam {
				t.Fatal("missing Sam run")
			}
			t.Logf("Sam elapsed=%v floor=%d travel=%d battles=%d sightings=%d attempts=%d caught=%t", w.now().Sub(sam.entryAt), e.floor, sam.huntTravelBattles, sam.huntBattles, sam.huntSightings, sam.huntAttempts, sam.huntCaught)
			if !sam.huntCaught || sam.huntAttempts < 1 || sam.huntBattles < 1 || e.fight != nil || e.floor != 10201 {
				t.Logf("pos=%d,%d pc=%d duration=%v elapsed=%v active=%t", e.x, e.y, sam.pc, sam.expires.Sub(sam.entryAt), w.now().Sub(sam.entryAt), a.resident.script == sam)
				t.Fatal("second catch incomplete")
			}
		}
		next := New(g, db, slog.Default(), 1)
		defer close(next.fam.saves)
		defer close(next.saves)
		defer next.Flush(8 * time.Second)
		if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		p := next.aiActors.profiles[aiCompanionProfiles]
		e = next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		want := []int{224}
		if pair {
			want = append(want, 223)
		}
		if e == nil || !e.eventNow(35) || next.hasItem(e, 2607) || e.pets.freeCount() != PetSlots-len(want) {
			t.Fatal("invalid stage after reload")
		}
		if stored {
			checkStoredFish(t, e, 224)
		}
		for _, temp := range want {
			found := false
			for _, fish := range e.pets.Pets {
				if fish != nil && fish.TempNo == temp && fish.KatanCatch && fish.Owner == e.char.ID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("missing marked fish %d after reload", temp)
			}
		}
		if pair {
			first, second := next.petAt(e, 0), next.petAt(e, 1)
			if first == nil || second == nil || first.TempNo != 224 || second.TempNo != 223 || e.pets.Battle != 0 {
				t.Fatal("expected first catch active and second catch in reserve")
			}
			// Move to Abu and supply medicine as in the single-catch cases.
			// Keep the actual roster, health, loyalty and earned experience.
			level, xp := second.Level, second.Exp
			checkKatanPractice(t, next, e, first, lib, next.now())
			if next.petAt(e, 1) != second || second.Level != level || second.Exp != xp || !second.KatanCatch || second.Owner != e.char.ID {
				t.Fatal("reserve fish changed during first practice")
			}
			t.Logf("reserve level=%d hp=%d/%d loyalty=%d", level, second.HP, next.petMaxHP(second), next.petLoyalty(e, second))
			if next.katanRelaySlot(e) != 1 {
				t.Fatal("missing second trainee")
			}
			if slot, _ := next.katanRelay(e); slot != -1 {
				t.Fatal("injured reserve was ready for practice")
			}
			if observeCare {
				// Follow the same post-battle tick as checkKatanPractice, without
				// healing the reserve or requesting a change of fighter.
				other := next.petAt(e, 2)
				if other == nil || next.petLoyalty(e, second) != 60 || second.HP*4 >= 3*next.petMaxHP(second) {
					t.Fatal("missing injured relay fixture")
				}
				hp, reserveHP, meds := other.HP, second.HP, next.countItem(e, 1501)
				now := next.now().Add(time.Second)
				next.now = func() time.Time { return now }
				e.stepTokens = StepBurst
				next.maintainAIActorMount(e)
				next.improveResidentBattlePet(e)
				slots := next.residentRecoveryPetSlots(e)
				next.stepAIResident(e)
				left := next.countItem(e, 1501)
				t.Logf("care: candidates=%v battle=%d slot2=%d->%d reserve=%d->%d medicine=%d->%d", slots, e.pets.Battle, hp, other.HP, reserveHP, second.HP, meds, left)
				if slots[0] != 2 || slots[1] == 1 || e.pets.Battle != 2 || next.petAt(e, 2) != other ||
					other.HP <= hp || next.petAt(e, 1) != second || second.HP != reserveHP || left != meds-1 {
					t.Fatal("first field care no longer reproduces the injured relay gap")
				}
				// Continue the resident loop without moving, treating or
				// switching the reserve. Its first fight need not be at Abu.
				healed, settled := false, false
				switched, practiced, outside := false, false, false
				for step := 0; step < 8500; step++ {
					now = now.Add(time.Second)
					if ft := e.fight; ft != nil {
						if switched && !practiced && e.floor == 10001 && ft.room.practiceArea != nil &&
							ft.room.practiceArea.Index == 72 && ft.pet == 1 {
							if next.petAt(e, 1) != second || !second.KatanCatch || second.Owner != e.char.ID ||
								second.Level >= 25 || !ft.b.F[ft.slot+5].Alive() || p.resident.nativeRouteID != "" {
								t.Fatal("unexpected trainee or unfinished route at Abu")
							}
							practiced = true
							t.Logf("Abu area 72 step=%d level=%d", step, second.Level)
						}
						if ft.pet == 1 && !settled {
							if !healed || next.petAt(e, 1) != second || second.Owner != e.char.ID || !second.KatanCatch || !ft.b.F[ft.slot+5].Alive() {
								t.Fatal("reserve entered battle without verified clinic recovery and ownership")
							}
							t.Logf("relay step=%d floor=%d hp=%d practice=%t", step, e.floor, second.HP, ft.room.practiceArea != nil)
							level, xp := second.Level, second.Exp
							for turn := 0; turn < 80 && e.fight == ft; turn++ {
								next.aiBattleCommands(e)
								next.resolveTurn(ft.room)
								now = now.Add(time.Second)
							}
							if e.fight != nil || next.petAt(e, 1) != second || second.Owner != e.char.ID || !second.KatanCatch {
								t.Fatal("reserve battle did not settle with the same marked catch")
							}
							if second.Level < level || second.Level == level && second.Exp <= xp {
								t.Fatalf("no reserve gain: level/exp %d/%d -> %d/%d", level, xp, second.Level, second.Exp)
							}
							t.Logf("settled level/exp %d/%d -> %d/%d hp=%d", level, xp, second.Level, second.Exp, second.HP)
							settled = true
							continue
						}
						next.aiBattleCommands(e)
						next.resolveTurn(ft.room)
						continue
					}
					floor, before := e.floor, second.HP
					e.stepTokens = StepBurst
					next.maintainAIActorMount(e)
					next.improveResidentBattlePet(e)
					// Separate the ordinary pet picker from the sea departure
					// inside stepAIResident. Only the latter sets seaPetPrepUntil.
					if outside && (next.petAt(e, 0) != first || next.petAt(e, 1) != second || next.hasItem(e, 2607)) {
						t.Fatal("delivery pair or receipt changed before resident interaction")
					}
					active, prep := e.pets.Battle, p.resident.seaPetPrepUntil
					next.stepAIResident(e)
					if !outside && practiced && floor == 10001 && e.floor == fishingOutskirts &&
						next.petAt(e, 0) == first && next.petAt(e, 1) == second &&
						katanAtTarget(&e.char, first) && katanAtTarget(&e.char, second) {
						outside = true
						t.Logf("left Abu with both marked catches at level 25 step=%d", step)
					}
					if outside && next.hasItem(e, 2607) {
						t.Logf("receipt step=%d floor=%d", step, e.floor)
						if floor != 100 || e.floor != 100 || next.countItem(e, 2607) != 1 ||
							next.petAt(e, 0) != nil || next.petAt(e, 1) != nil ||
							next.petAt(e, 2) != other || !next.Flush(8*time.Second) {
							t.Fatal("unexpected delivery or flush failure")
						}
						checkKatanReceipt(t, next, e, false, lib, noGift)
						return
					}
					if !switched && settled && active == 1 && e.pets.Battle == 2 {
						if floor != fishingOutskirts || e.floor != floor || e.fight != nil ||
							next.petAt(e, 2) != other || next.petAt(e, 1) != second ||
							!second.KatanCatch || second.Owner != e.char.ID || second.HP <= 0 ||
							next.petLoyalty(e, second) < residentSeaMinPetLoyalty ||
							second.HP*4 >= 3*next.petMaxHP(second) || !next.residentSeaPetReady(e, other) ||
							!p.resident.seaPetPrepUntil.After(prep) || !p.resident.seaPetPrepUntil.After(now) {
							t.Fatal("unexpected switch away from the marked catch")
						}
						t.Logf("sea departure step=%d floor=%d reserve=%d/%d loyalty=%d route=%s", step, floor, second.HP, next.petMaxHP(second), next.petLoyalty(e, second), p.resident.nativeRouteID)
						switched = true
					}
					if !healed && second.HP != reserveHP {
						if floor != 2005 || before != reserveHP || second.HP != next.petMaxHP(second) || next.countItem(e, 1501) != left {
							t.Fatalf("unexpected reserve recovery on floor %d: %d -> %d", floor, before, second.HP)
						}
						healed = true
						t.Logf("clinic step=%d reserve=%d->%d", step, before, second.HP)
					}
				}
				t.Fatalf("missing delivery: outside=%t healed=%t settled=%t switched=%t practiced=%t floor=%d levels=%d/%d", outside, healed, settled, switched, practiced, e.floor, first.Level, second.Level)
			}
			// Restore only HP. Leave loyalty at the wild catch value.
			loyalty := next.petLoyalty(e, second)
			second.HP = next.petMaxHP(second)
			if slot, _ := next.katanRelay(e); slot != 1 || next.petLoyalty(e, second) != loyalty {
				t.Fatal("HP recovery alone did not enable the relay")
			}
			if !next.stepKatanReturn(e) || e.pets.Battle != 1 || p.goal != residentAbuPetPracticeGoal {
				t.Fatalf("relay after care: slot=%d goal=%q", e.pets.Battle, p.goal)
			}
			checkKatanPractice(t, next, e, second, lib, next.now())
			if next.petAt(e, 0) != first || first.Level != 25 || !first.KatanCatch || first.Owner != e.char.ID ||
				next.petAt(e, 1) != second || second.Owner != e.char.ID || !second.KatanCatch || !e.eventNow(35) {
				t.Fatal("lost a marked fish or quest stage during second practice")
			}
			checkCaughtKatanReturn(t, next, e, lib, stored)
		}
	})
}

func checkCaughtKatanReturn(t *testing.T, practice *World, trained *entity, lib string, stored bool) {
	t.Helper()
	w := New(practice.game, practice.db, slog.Default(), 1)
	defer close(w.fam.saves)
	defer close(w.saves)
	defer w.Flush(8 * time.Second)
	e := reloadKatanResident(t, practice, trained, stored, w)
	if _, err := w.LoadAIResidentScripts(lib); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.Rules.EncounterRate = 1
	w.Rules.ShareExp = true
	w.rnd = rand.New(rand.NewPCG(234, 224))
	if e.floor != 10001 || e.x != trained.x || e.y != trained.y || w.hasItem(e, 2607) || e.pets.freeCount() != 0 {
		t.Fatalf("unexpected return start %d (%d,%d) trained=(%d,%d) free=%d receipt=%v", e.floor, e.x, e.y, trained.x, trained.y, e.pets.freeCount(), w.hasItem(e, 2607))
	}
	for i, temp := range []int{224, 223} {
		p := w.petAt(e, i)
		if p == nil || p.TempNo != temp || !p.KatanCatch || p.Owner != e.char.ID || p.Level != 25 || p.Exp != practice.petAt(trained, i).Exp {
			t.Fatalf("lost trained catch %d", temp)
		}
	}
	if n := w.katanContact(e, katanDeliveryQuest); n == nil || w.katanOffer(e, n) == nil {
		t.Fatalf("no offer after reload: contact=%t battle=%d eligible=%t,%t commitment=%q", n != nil, e.pets.Battle, w.katanQuestPet(e, 0), w.katanQuestPet(e, 1), w.residentTripCommitment(e))
	}
	t.Logf("companions %d %d %d free bag slots %d", e.pets.Pets[2].TempNo, e.pets.Pets[3].TempNo, e.pets.Pets[4].TempNo, w.freeBagSlots(e))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	outside, near, delivered := false, false, false
	for range 5000 {
		time.Sleep(300 * time.Millisecond)
		w.Do(func() {
			if e.floor == 100 {
				if !outside && (e.x != 191 || e.y != 365) {
					t.Errorf("unexpected landing %d,%d", e.x, e.y)
				}
				outside = true
				if n := w.katanContact(e, katanDeliveryQuest); n != nil && chebyshev(e, n) <= 12 {
					near = true
				}
			}
			delivered = w.countItem(e, 2607) == 1
		})
		if delivered {
			break
		}
	}
	cancel()
	<-done
	if w.Panics() != 0 || !outside || !near || !delivered {
		t.Fatalf("return at %d (%d,%d) goal=%q outside=%v near=%v delivered=%v panics=%d free=%d", e.floor, e.x, e.y, e.aiActor.goal, outside, near, delivered, w.Panics(), w.freeBagSlots(e))
	}
	checkKatanReceipt(t, practice, trained, stored, "", false)
}

func checkKatanReceipt(t *testing.T, practice *World, trained *entity, stored bool, lib string, noGift bool) {
	t.Helper()
	after := New(practice.game, practice.db, slog.Default(), 1)
	defer close(after.fam.saves)
	defer close(after.saves)
	defer after.Flush(8 * time.Second)
	e := reloadKatanResident(t, practice, trained, stored, after)
	if after.countItem(e, 2607) != 1 || e.pets.freeCount() != 2 {
		t.Fatal("incorrect receipt or roster after delivery")
	}
	if lib != "" {
		checkKatanSecondHunt(t, after, e, lib, noGift)
	}
}

// Follow the field-care resident after reloading the first receipt. Leave
// travel, script selection and the two newly free slots to the resident.
func checkKatanSecondHunt(t *testing.T, w *World, e *entity, lib string, noGift bool) {
	t.Helper()
	if _, err := w.LoadAIResidentScripts(lib); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.Rules.EncounterRate = 1
	w.Rules.ShareExp = true
	w.rnd = rand.New(rand.NewPCG(234, 221))
	prepared, sam := w.aiActors.scripts[airlineFishPrepared], w.aiActors.scripts[airlineFishSam]
	a, b := w.katanTarget(e, prepared), w.katanTarget(e, sam)
	if a == nil || b == nil || a.temp != 221 || b.temp != 222 {
		t.Fatalf("unexpected second targets %v %v", a, b)
	}
	now := w.now()
	w.now = func() time.Time { return now }
	r := e.aiActor.resident
	if noGift {
		if r.ledger.GiftStage == nil {
			t.Fatal("no pending gift")
		}
		// Change only the pending award. The same seed need not produce
		// the same trip once the resident skips the gift decision.
		r.ledger.GiftStage = nil
	}
	var first, caught *Pet
	shellStep, mengStep := -1, -1
	townStep, poolSize := -1, len(e.pets.Pool)
	steps := 600
	var meng *residentSharedAssist
	deepStep, releaseStep := -1, -1
	if noGift {
		steps = 10000
	}
	for step := 0; step < steps; step++ {
		now = now.Add(time.Second)
		if ft := e.fight; ft != nil {
			w.aiBattleCommands(e)
			capture := ft.cmd != nil && ft.cmd.Kind == battle.Capture
			w.resolveTurn(ft.room)
			if noGift && first == nil && w.petAt(e, 0) != nil {
				first = w.petAt(e, 0)
				if releaseStep < 0 || step <= releaseStep || !capture || ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil ||
					e.floor != 100 || r.script != nil || r.sharedAssist != nil || first.TempNo != 1 || first.EnemyID != 140 ||
					first.GetLevel != 1 || first.Owner != e.char.ID || first.KatanCatch {
					t.Fatalf("unexpected first capture step=%d floor=%d species=%d enemy=%d", step, e.floor, first.TempNo, first.EnemyID)
				}
				a, b = w.katanTarget(e, prepared), w.katanTarget(e, sam)
				if a == nil || b == nil || a.temp != 221 || b.temp != 222 {
					t.Fatalf("lost targets with one free slot: %v %v", a, b)
				}
				t.Logf("first wild capture step=%d floor=%d species=%d goal=%q", step, e.floor, first.TempNo, e.aiActor.goal)
			}
			if caught == nil && w.petAt(e, 1) != nil {
				caught = w.petAt(e, 1)
				if first == nil || !capture || ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil || caught.TempNo != 3 || caught.EnemyID != 143 {
					t.Fatalf("unexpected second slot at step=%d capture=%v species=%d enemy=%d", step, capture, caught.TempNo, caught.EnemyID)
				}
				if noGift && (caught.Owner != e.char.ID || caught.KatanCatch || r.script != nil || r.sharedAssist != nil) {
					t.Fatalf("unexpected last capture context step=%d", step)
				}
				t.Logf("wild capture step=%d floor=%d species=%d", step, e.floor, caught.TempNo)
			}
		} else {
			e.stepTokens = StepBurst
			w.maintainAIActorMount(e)
			w.improveResidentBattlePet(e)
			pending := r.ledger.GiftStage != nil
			w.stepAIResident(e)
			if !noGift && first == nil && w.petAt(e, 0) != nil {
				first = w.petAt(e, 0)
				if !pending || r.ledger.GiftStage != nil || first.TempNo != 1241 || first.EnemyID != 2626 || e.pets.freeCount() != 1 {
					t.Fatalf("unexpected first slot at step=%d pending=%v species=%d enemy=%d", step, pending, first.TempNo, first.EnemyID)
				}
				t.Logf("gift step=%d floor=%d species=%d", step, e.floor, first.TempNo)
			}
		}
		if noGift {
			// stepAIResident observes shared tasks. The world actor tick
			// separately advances their executor, including the Meng trip.
			w.tickPlayerAssistTasks()
			if meng != nil {
				if e.floor == prepared.Floor || e.floor == sam.Floor {
					t.Fatalf("returned to a hunt start at step=%d floor=%d", step, e.floor)
				}
				if r.sharedAssist == meng && e.floor == 11107 && deepStep < 0 {
					deepStep = step
				}
				if r.sharedAssist != meng && releaseStep < 0 {
					releaseStep = step
					t.Logf("Meng floor 11107 step=%d handback=%d floor=%d state=%v", deepStep, step, e.floor, meng.lastResult.State)
				}
			}
			if run := r.script; run != nil {
				if w.katanWalks[run.script] {
					t.Fatalf("unexpected fish walk %q at step=%d", run.entryID, step)
				}
				if shellStep < 0 && run.entryID == residentHeroShellScript.ID {
					shellStep = step
				}
			}
			if run := r.sharedAssist; mengStep < 0 && run != nil && run.id == mengID {
				mengStep = step
				meng = run
				a, b = w.katanTarget(e, prepared), w.katanTarget(e, sam)
				t.Logf("shell=%d meng=%d floor=%d starts=%d/%d", shellStep, mengStep, e.floor, prepared.Floor, sam.Floor)
				if shellStep < 0 || shellStep >= mengStep || r.script != nil || e.floor != 2000 || e.floor == prepared.Floor || e.floor == sam.Floor {
					t.Fatal("unexpected script order or departure floor")
				}
				if a == nil || b == nil || a.temp != 221 || b.temp != 222 {
					t.Fatal("unexpected second hunt state at Meng departure")
				}
			}
			if caught == nil {
				wantFree := 2
				if first != nil {
					wantFree--
				}
				if r.ledger.GiftStage != nil || e.pets.freeCount() != wantFree || w.petAt(e, 0) != first || w.petAt(e, 1) != nil ||
					!e.eventNow(35) || e.eventDone(35) || w.countItem(e, 2607) != 1 {
					t.Fatalf("control changed at step=%d free=%d goal=%q", step, e.pets.freeCount(), e.aiActor.goal)
				}
				continue
			}
		}
		if caught == nil {
			continue
		}
		// Distinguish a trip back to town from returning to either hunt
		// start. Check the pool too, so a full bag alone cannot mask storage.
		if noGift {
			if len(e.pets.Pool) != poolSize {
				t.Fatalf("pool changed at step=%d floor=%d size=%d", step, e.floor, len(e.pets.Pool))
			}
			if townStep < 0 && e.floor == 2000 {
				townStep = step
				t.Logf("full roster in town step=%d floor=%d circuit=%d shop=%d", step, e.floor, r.circuit.villageFloor, r.circuit.petShopFloor)
			}
		}
		// Keep scheduling after the first full roster to distinguish transient
		// occupancy from a blocker throughout this bounded observation.
		if r.ledger.GiftStage != nil || e.pets.freeCount() != 0 || w.petAt(e, 0) != first || w.petAt(e, 1) != caught ||
			!e.eventNow(35) || e.eventDone(35) || w.countItem(e, 2607) != 1 ||
			w.katanTarget(e, prepared) != nil || w.katanTarget(e, sam) != nil {
			t.Fatalf("second hunt changed at step=%d free=%d goal=%q", step, e.pets.freeCount(), e.aiActor.goal)
		}
	}
	if noGift && townStep < 0 {
		t.Fatal("no town visit after filling the last slot")
	}
	if noGift && (mengStep < 0 || deepStep <= mengStep || releaseStep <= deepStep || !meng.closed || first == nil) {
		t.Fatalf("incomplete Meng trip or first catch start=%d depth=%d release=%d", mengStep, deepStep, releaseStep)
	}
	if caught == nil || w.Panics() != 0 {
		t.Fatalf("missing full roster or callback failure: free=%d panics=%d", e.pets.freeCount(), w.Panics())
	}
	for i, pet := range []*Pet{first, caught} {
		if pet.KatanCatch || pet.GetLevel != 1 || pet.Owner != e.char.ID {
			t.Fatalf("unexpected second-stage pet in slot %d", i)
		}
	}
}

func reloadKatanResident(t *testing.T, practice *World, trained *entity, stored bool, w *World) *entity {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	a := w.aiActors.profiles[aiCompanionProfiles]
	e := w.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	if e == nil || e.char.ID != trained.char.ID || !e.eventNow(35) || e.eventDone(35) {
		t.Fatal("lost resident or first delivery stage")
	}
	if stored {
		checkStoredFish(t, e, 224)
	}
	// Practice can add unrelated wild catches. Preserve their original slots.
	for i := 2; i < PetSlots; i++ {
		before, got := practice.petAt(trained, i), w.petAt(e, i)
		if before == nil || got == nil || before.TempNo != got.TempNo || before.Owner != got.Owner ||
			before.EnemyID != got.EnemyID || before.GetLevel != got.GetLevel || got.KatanCatch {
			t.Fatalf("unexpected companion in slot %d", i)
		}
	}
	return e
}
