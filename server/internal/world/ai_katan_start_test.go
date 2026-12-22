package world

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/store"
)

func TestKatanFishStart(t *testing.T) {
	testKatanFishStart(t, false, false, nil, false)
}

func TestKatanSamAfterFirstCatch(t *testing.T) {
	testKatanFishStart(t, true, false, nil, false)
}

func TestKatanSamWithStoredCompanion(t *testing.T) {
	testKatanFishStart(t, true, true, nil, false)
}

type katanFieldCare struct {
	keepDrop, woundedDeparture bool
}

func TestKatanSamFirstFieldCare(t *testing.T) {
	t.Run("medicine", func(t *testing.T) { testKatanFishStart(t, true, false, &katanFieldCare{}, false) })
	t.Run("practice drop", func(t *testing.T) { testKatanFishStart(t, true, false, &katanFieldCare{keepDrop: true}, false) })
	t.Run("wounded departure", func(t *testing.T) { testKatanFishStart(t, true, false, &katanFieldCare{woundedDeparture: true}, false) })
	t.Run("wounded drop", func(t *testing.T) {
		testKatanFishStart(t, true, false, &katanFieldCare{keepDrop: true, woundedDeparture: true}, false)
	})
}

func TestKatanSamContinuous(t *testing.T) { testKatanFishStart(t, true, false, nil, true) }

func testKatanFishStart(t *testing.T, pair, stored bool, care *katanFieldCare, continuous bool) {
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
		// Separate the bus timer created in New from Run's actor ticker in
		// every variant, including a stored personal fish. Both consume RNG.
		time.Sleep(time.Nanosecond)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		var hunt *residentScriptRun
		purchased, finished := false, false
		for range 4000 {
			time.Sleep(300 * time.Millisecond)
			synctest.Wait()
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
		savedGift := 0
		if continuous && finished {
			var deadline time.Time
			var giftEnemy int
			seen := map[int]bool{}
			bought, healed, landed := false, false, false
			for i := 0; i < 4800; i++ {
				time.Sleep(300 * time.Millisecond)
				synctest.Wait()
				stop := false
				w.Do(func() {
					r := a.resident
					seen[e.floor] = true
					if i == 0 {
						deadline = r.nextScriptTrial
						if r.katanConnection == nil || r.katanConnection != w.petAt(e, 0) || !deadline.After(w.now()) || w.katanSamTrip(e) == nil {
							t.Error("missing connection")
							stop = true
							return
						}
						// A replacement of the same species must not inherit the connection.
						copyPet := *r.katanConnection
						bag, probe := *e.pets, *e
						bag.Pets[0] = &copyPet
						probe.pets = &bag
						if w.katanSamTrip(&probe) != nil {
							t.Error("substitute accepted")
						}
					}
					if gift := w.petAt(e, 1); giftEnemy == 0 && gift != nil && !gift.KatanCatch && r.ledger.GiftStage == nil {
						giftEnemy = gift.EnemyID
					}
					if e.floor == 2005 && w.petAt(e, 0).HP == w.petMaxHP(w.petAt(e, 0)) {
						healed = true
					}
					if e.floor == 2000 && w.countItem(e, 13041) == 1 && e.char.Gold == 90460 {
						bought = true
					}
					if bought && e.floor == 1000 && !w.hasItem(e, 13041) {
						landed = true
					}
					if run := r.script; sam == nil && run != nil && run.entryID == airlineFishSam {
						sam = run
						if !run.entryAt.Before(deadline) || !deadline.Equal(r.nextScriptTrial) {
							t.Error("lost trial cooldown")
						}
					}
					stop = e.fight == nil && sam != nil && (sam.huntCaught || r.script != sam)
				})
				if stop {
					break
				}
			}
			if !healed || !landed || !seen[2006] || !seen[1100] || giftEnemy == 0 {
				t.Errorf("crossing maps=%v healed=%v bought=%v landed=%v gift=%d", seen, healed, bought, landed, giftEnemy)
			}
			savedGift = giftEnemy
		}
		if pair && finished && !continuous {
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
				synctest.Wait()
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
		free := PetSlots - len(want)
		if continuous {
			free--
		}
		if e == nil || !e.eventNow(35) || next.hasItem(e, 2607) || e.pets.freeCount() != free {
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
		if continuous {
			gift := next.petAt(e, 1)
			if gift == nil || gift.EnemyID != savedGift || gift.KatanCatch || gift.Owner != e.char.ID || e.char.Gold != 90460 || next.hasItem(e, 13041) || next.countItem(e, 13066) != 1 || e.eventNow(4) || e.eventDone(4) {
				t.Fatal("unexpected gift, fare or quest after reload")
			}
			if _, err := next.LoadAIResidentScripts(lib); err != nil {
				t.Fatal(err)
			}
			next.EnableAIResidentExpeditions()
			next.Rules.EncounterRate = 1
			next.rnd = rand.New(rand.NewPCG(88, 223))
			checkKatanApproach(t, next, e, gift)
			return
		}
		if pair {
			first, second := next.petAt(e, 0), next.petAt(e, 1)
			if first == nil || second == nil || first.TempNo != 224 || second.TempNo != 223 || e.pets.Battle != 0 {
				t.Fatal("expected first catch active and second catch in reserve")
			}
			// Move to Abu and supply medicine as in the single-catch cases.
			// Keep the actual roster, health, loyalty and earned experience.
			level, xp := second.Level, second.Exp
			source := checkKatanPractice(t, next, e, first, lib, next.now())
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
			if care != nil {
				// Follow the same post-battle tick as checkKatanPractice, without
				// healing the reserve or requesting a change of fighter.
				other := next.petAt(e, 2)
				if other == nil || next.petLoyalty(e, second) != 60 || second.HP*4 >= 3*next.petMaxHP(second) {
					t.Fatal("missing injured relay fixture")
				}
				// With the ordinary practice drops, 1236 fits the deficit
				// better than a full dose. Also exercise the medicine-only
				// case by leaving that meat on the ground.
				for i, it := range e.inv {
					if !care.keepDrop && it != nil && it.ID == 1236 {
						next.dropItem(e, i)
					}
				}
				hp, reserveHP, meds := other.HP, second.HP, next.countItem(e, 1501)
				meat := next.countItem(e, 1236)
				if meds == 0 || (meat > 0) != care.keepDrop {
					t.Fatal("missing first care supplies")
				}
				now := next.now().Add(time.Second)
				next.now = func() time.Time { return now }
				e.stepTokens = StepBurst
				next.maintainAIActorMount(e)
				next.improveResidentBattlePet(e)
				slots := next.residentRecoveryPetSlots(e)
				next.stepAIResident(e)
				left := next.countItem(e, 1501)
				t.Logf("care: candidates=%v battle=%d slot2=%d->%d reserve=%d->%d medicine=%d->%d meat=%d->%d", slots, e.pets.Battle, hp, other.HP, reserveHP, second.HP, meds, left, meat, next.countItem(e, 1236))
				if slots[0] != 2 || slots[1] == 1 || e.pets.Battle != 2 || next.petAt(e, 2) != other ||
					other.HP <= hp || next.petAt(e, 1) != second || second.HP != reserveHP ||
					!care.keepDrop && (left != meds-1 || next.countItem(e, 1236) != meat) ||
					care.keepDrop && (left != meds || next.countItem(e, 1236) != meat-1) {
					t.Fatal("first field care no longer reproduces the injured relay gap")
				}
				// Continue the resident loop without moving, treating or
				// switching the reserve. Its first fight need not be at Abu.
				healed, settled := false, false
				switched, practiced, outside := false, false, false
				escort := next.petAt(e, 4)
				careRoster := e.pets.String()
				atSea := false
				for step := 0; step < 8500; step++ {
					if !outside && (next.petAt(e, 0) != first || next.petAt(e, 1) != second || next.petAt(e, 2) != other ||
						!first.KatanCatch || !second.KatanCatch || first.Owner != e.char.ID || second.Owner != e.char.ID) {
						t.Fatal("changed a marked fish or companion before delivery")
					}
					if switched && !atSea && e.floor == 31401 {
						if next.petAt(e, e.pets.Battle) != escort || !next.residentSeaPetReady(e, escort) || second.HP*4 >= 3*next.petMaxHP(second) {
							t.Fatal("injured trainee or unfit escort on sea passage")
						}
						t.Logf("entered sea passage step=%d battle=%d", step, e.pets.Battle)
						atSea = true
					}
					now = now.Add(time.Second)
					if ft := e.fight; ft != nil {
						if switched && !practiced && e.floor == 10001 && ft.room.practiceArea != nil &&
							ft.room.practiceArea.Index == 72 && ft.pet == 1 {
							if !atSea || next.petAt(e, 1) != second || !second.KatanCatch || second.Owner != e.char.ID ||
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
					if care.woundedDeparture && settled && !switched && e.floor == fishingOutskirts && e.eventDone(4) {
						next, e = katanWoundedDeparture(t, next, e, careRoster, lib, *source)
						p = e.aiActor
						first, second, other = next.petAt(e, 0), next.petAt(e, 1), next.petAt(e, 2)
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
						checkKatanReceipt(t, next, e, false, lib)
						return
					}
					if !switched && settled && floor == fishingOutskirts && e.eventDone(4) {
						// The rite may have already brought out a fit escort.
						// When the injured fish is still out, the sea departure
						// itself must replace it with the field-care companion.
						if care.woundedDeparture {
							if active != 1 || e.pets.Battle != 2 {
								t.Fatal("missing sea replacement of the injured catch")
							}
							escort = other
						} else if active != 4 || e.pets.Battle != 4 || next.petAt(e, 4) != escort {
							t.Fatal("unexpected change of the rite escort")
						}
						if e.floor != floor || e.fight != nil ||
							next.petAt(e, 2) != other || next.petAt(e, 1) != second ||
							!second.KatanCatch || second.Owner != e.char.ID || second.HP <= 0 ||
							next.petLoyalty(e, second) < residentSeaMinPetLoyalty ||
							second.HP*4 >= 3*next.petMaxHP(second) || !next.residentSeaPetReady(e, escort) ||
							!p.resident.seaPetPrepUntil.After(prep) || !p.resident.seaPetPrepUntil.After(now) ||
							p.resident.nativeRouteID != "giiru-forde-training" {
							t.Fatal("unexpected switch away from the marked catch")
						}
						t.Logf("sea departure step=%d battle=%d->%d reserve=%d/%d loyalty=%d route=%s", step, active, e.pets.Battle, second.HP, next.petMaxHP(second), next.petLoyalty(e, second), p.resident.nativeRouteID)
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

// Replay the sea decision in a separate world with the two current
// quest catches and the three companions as they were after field care.
// Keep the actual wounds, loadout, clock and random stream. Only this
// departure starts with the injured trainee still assigned to battle.
func katanWoundedDeparture(t *testing.T, src *World, actor *entity, careRoster, lib string, stream rand.PCG) (*World, *entity) {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "departure.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := New(src.game, db, slog.Default(), 1)
	t.Cleanup(func() {
		w.Flush(8 * time.Second)
		close(w.fam.saves)
		close(w.saves)
		db.Close()
	})
	w.now = src.now
	w.Rules = src.Rules
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := w.LoadAIResidentScripts(lib); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.aiActors.adaptiveTraining = true
	p := w.aiActors.profiles[aiCompanionProfiles]
	p.char = actor.char
	p.char.Items = actor.inv.String()
	bag := parsePets(careRoster)
	bag.Pets[0], bag.Pets[1] = src.petAt(actor, 0), src.petAt(actor, 1)
	p.char.Pets = bag.String()
	e := w.placeAIActor(p, actor.floor, actor.x, actor.y)
	if e == nil || e.floor != actor.floor || e.x != actor.x || e.y != actor.y ||
		!w.requestPetState(e, 1, "battle") || e.pets.Battle != 1 || !w.katanTrainee(e, 1) ||
		w.petAt(e, 1).HP != src.petAt(actor, 1).HP || !katanAtTarget(&e.char, w.petAt(e, 0)) {
		t.Fatal("invalid wounded departure fixture")
	}
	// Continue the same sequence on a private copy. Neither world shares a source.
	w.rnd = rand.New(&stream)
	return w, e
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
	// Reload starts a new fleet. Apply the same phase separation here,
	// then observe each 300ms tick only once its work is settled.
	time.Sleep(time.Nanosecond)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	outside, near, delivered := false, false, false
	for range 5000 {
		time.Sleep(300 * time.Millisecond)
		synctest.Wait()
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
	checkKatanReceipt(t, practice, trained, stored, "")
}

func checkKatanReceipt(t *testing.T, practice *World, trained *entity, stored bool, lib string) {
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
		checkKatanSecondHunt(t, after, e, lib, true, checkKatanCrossing)
	}
}

// Follow the field-care resident after reloading the first receipt. Leave
// travel, script selection and the two newly free slots to the resident.
func checkKatanSecondHunt(t *testing.T, w *World, e *entity, lib string, pending bool, follow func(*testing.T, *World, *entity, *Pet)) {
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
	r := e.aiActor.resident
	gold := e.char.Gold
	slot := w.katanDepartureSlot(e, katanDeparture)
	if slot < 0 || (r.ledger.GiftStage != nil) != pending || w.countItem(e, 13066) != 1 {
		t.Fatal("missing departure prerequisites")
	}
	if w.takeKatanFlight(e, katanFirstDeparture) || w.countItem(e, 13066) != 1 {
		t.Fatal("stale first trip consumed second ticket")
	}
	receipt, _ := w.katanReceipt(e)
	checkBlocked := func(why string) {
		t.Helper()
		if w.takeKatanFlight(e, katanDeparture) || e.floor != 100 || e.pets.freeCount() < 1 {
			t.Fatalf("unsafe flight: %s", why)
		}
	}
	receipt.QuestReward = false
	checkBlocked("unverified receipt")
	receipt.QuestReward = true
	ticket := e.inv[slot]
	e.inv[slot] = nil
	checkBlocked("no personal ticket")
	e.inv[slot] = ticket
	e.char.Gold = 0
	checkBlocked("no replacement budget")
	e.char.Gold = gold
	hp := e.char.HP
	e.char.HP = 1
	checkBlocked("injured")
	e.char.HP = hp
	e.pets.Pets[0] = e.pets.Pets[2]
	checkBlocked("one slot")
	e.pets.Pets[0] = nil
	now := w.now()
	w.now = func() time.Time { return now }
	var hunt *residentScriptRun
	landed, purchased := false, false
	for step := 0; step < 4000; step++ {
		now = now.Add(time.Second)
		if ft := e.fight; ft != nil {
			w.aiBattleCommands(e)
			w.resolveTurn(ft.room)
		} else {
			e.stepTokens = StepBurst
			w.maintainAIActorMount(e)
			w.improveResidentBattlePet(e)
			if e.assistTask != nil {
				w.advanceAssistTask(e, e.assistTask)
			}
			w.stepAIResident(e)
		}
		if e.floor == 3400 && e.pets.freeCount() == 2 {
			if w.countItem(e, 13066) == 0 && e.char.Gold == gold {
				landed = true
			}
			if landed && w.countItem(e, 13066) == 1 && e.char.Gold == gold-2000 {
				purchased = true
			}
		}
		if run := r.script; hunt == nil && run != nil && run.entryID == airlineFishPrepared {
			hunt = run
		}
		if e.fight == nil && e.pets.freeCount() < 2 {
			break
		}
	}
	got := w.petAt(e, 0)
	if w.Panics() != 0 || !landed || !purchased || hunt == nil || !hunt.huntCaught || hunt.huntAttempts == 0 || got == nil || got.TempNo != 221 || !got.KatanCatch || got.Owner != e.char.ID || (r.ledger.GiftStage != nil) != pending || w.countItem(e, 2607) != 1 || e.pets.freeCount() != 1 {
		t.Fatalf("hunt failed landed=%t bought=%t floor=%d free=%d", landed, purchased, e.floor, e.pets.freeCount())
	}
	w.saveAIActor(e)
	if !w.Flush(8 * time.Second) {
		t.Fatal("save after catch")
	}
	after := New(w.game, w.db, slog.Default(), 1)
	defer close(after.fam.saves)
	defer close(after.saves)
	defer after.Flush(8 * time.Second)
	back := reloadKatanResident(t, w, e, false, after)
	if _, err := after.LoadAIResidentScripts(lib); err != nil {
		t.Fatal(err)
	}
	after.EnableAIResidentExpeditions()
	after.Rules.EncounterRate = 1
	other := after.katanTarget(back, after.aiActors.scripts[airlineFishSam])
	fish := after.petAt(back, 0)
	if fish == nil || fish.TempNo != 221 || !fish.KatanCatch || fish.Owner != back.char.ID || back.pets.freeCount() != 1 || after.countItem(back, 2607) != 1 || (back.aiActor.resident.ledger.GiftStage != nil) != pending || other == nil || other.temp != 222 || after.katanTarget(back, after.aiActors.scripts[airlineFishPrepared]) != nil {
		t.Fatal("second hunt state lost on reload")
	}
	if follow != nil {
		follow(t, after, back, fish)
	}
}

func checkKatanCrossing(t *testing.T, after *World, back *entity, fish *Pet) {
	t.Helper()
	after.Rules.ShareExp = true
	after.rnd = rand.New(rand.NewPCG(234, 222))
	now := after.now()
	after.now = func() time.Time { return now }
	gold := back.char.Gold
	if after.katanSamTrip(back) == nil || after.hasItem(back, 13041) || after.hasItem(back, 13061) || after.hasItem(back, 2422) {
		t.Fatal("missing transfer or unexpected tickets")
	}
	r := back.aiActor.resident
	savedTrial := r.nextScriptTrial
	r.nextScriptTrial = now.Add(time.Minute)
	if after.stepKatanCrossing(back) || back.char.Gold != gold {
		t.Fatal("paid during cooldown")
	}
	r.nextScriptTrial = savedTrial
	fish.KatanCatch = false
	if after.stepKatanCrossing(back) {
		t.Fatal("personal fish started trip")
	}
	fish.KatanCatch = true
	back.char.Gold = 0
	if after.stepKatanCrossing(back) {
		t.Fatal("unfunded trip")
	}
	back.char.Gold = gold
	owner := fish.Owner
	fish.Owner = 0
	if after.stepKatanCrossing(back) {
		t.Fatal("unowned fish started trip")
	}
	fish.Owner = owner
	if back.floor != 200 {
		t.Fatal("moved on refusal")
	}
	seen := map[int]bool{}
	purchased, landed := false, false
	var hunt *residentScriptRun
	for step := 0; step < 1500; step++ {
		now = now.Add(time.Second)
		if ft := back.fight; ft != nil {
			after.aiBattleCommands(back)
			after.resolveTurn(ft.room)
		} else {
			back.stepTokens = StepBurst
			after.maintainAIActorMount(back)
			after.improveResidentBattlePet(back)
			if back.assistTask != nil {
				after.advanceAssistTask(back, back.assistTask)
			}
			after.stepAIResident(back)
		}
		seen[back.floor] = true
		if back.floor == 2000 && after.countItem(back, 13041) == 1 && back.char.Gold == gold-7500 {
			purchased = true
		}
		if purchased && back.floor == 1000 && !after.hasItem(back, 13041) {
			landed = true
		}
		if run := back.aiActor.resident.script; hunt == nil && run != nil && run.entryID == airlineFishSam {
			hunt = run
		}
		if back.fight == nil && back.pets.freeCount() == 0 {
			break
		}
	}
	if !seen[2006] || !seen[1100] || !landed || back.floor != 10201 || hunt == nil || !hunt.huntCaught || hunt.huntAttempts == 0 || after.Panics() != 0 || after.petAt(back, 0) != fish {
		t.Fatalf("incomplete crossing maps=%v purchased=%t landed=%t free=%d", seen, purchased, landed, back.pets.freeCount())
	}
	after.saveAIActor(back)
	if !after.Flush(8 * time.Second) {
		t.Fatal("save pair")
	}
	final := New(after.game, after.db, slog.Default(), 1)
	defer close(final.fam.saves)
	defer close(final.saves)
	defer final.Flush(8 * time.Second)
	saved := reloadKatanResident(t, after, back, false, final)
	for i, temp := range []int{221, 222} {
		p := final.petAt(saved, i)
		if p == nil || p.TempNo != temp || !p.KatanCatch || p.Owner != saved.char.ID {
			t.Fatal("missing catch", temp)
		}
	}
	receipt, valid := final.katanReceipt(saved)
	if !valid || receipt == nil || saved.aiActor.resident.ledger.GiftStage == nil || final.countItem(saved, 13066) != 1 || final.hasItem(saved, 13041) || saved.char.Gold != gold-7500 {
		t.Fatal("lost receipt, pending gift or fare")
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

func checkKatanApproach(t *testing.T, w *World, e *entity, gift *Pet) {
	t.Helper()
	first, second := w.petAt(e, 0), w.petAt(e, 2)
	if first == nil || second == nil || first.TempNo != 224 || second.TempNo != 223 || e.floor != 10201 {
		t.Fatal("missing pair at Sam hunt site")
	}
	t.Logf("Koao battle slot=%d, 224 level=%d, 223 level=%d", e.pets.Battle, first.Level, second.Level)
	bag, probe := *e.pets, *e
	probe.pets = &bag
	other := *second
	other.KatanCatch = false
	bag.Pets[2] = &other
	if w.stepKatanApproach(&probe) {
		t.Fatal("personal catch prompted departure")
	}
	bag.Pets[2], bag.Pets[3] = second, &other
	if w.stepKatanApproach(&probe) {
		t.Fatal("ambiguous pair prompted departure")
	}

	ctx, end := context.WithCancel(t.Context())
	done := make(chan struct{})
	// Keep the bus timer and the actor ticker off the same RNG tick.
	time.Sleep(time.Nanosecond)
	go func() { defer close(done); w.Run(ctx) }()
	var route []int
	var trainee *Pet
	var level, xp, fights int
	settled := false
	for i := 0; i < 5000 && !settled; i++ {
		time.Sleep(300 * time.Millisecond)
		synctest.Wait()
		w.Do(func() {
			if len(route) == 0 || route[len(route)-1] != e.floor {
				route = append(route, e.floor)
			}
			if trainee != nil {
				if e.fight == nil {
					fights++
					t.Logf("Abu battle %d fish %d level/exp %d/%d -> %d/%d", fights, trainee.TempNo, level, xp, trainee.Level, trainee.Exp)
					settled = true
					// A battle can settle without experience. Observe the next
					// attempt, never count XP from the walk or a different pet.
					if fights < 5 && trainee.Level == level && trainee.Exp == xp && (trainee == first || trainee == second) {
						trainee = nil
						settled = false
					}
				}
				return
			}
			if ft := e.fight; ft != nil && e.floor == 10001 && ft.room.practiceArea != nil && ft.room.practiceArea.Index == 72 {
				trainee = w.petAt(e, ft.pet)
				if trainee == nil {
					t.Error("missing Abu fighter")
					settled = true
					return
				}
				level, xp = trainee.Level, trainee.Exp
			}
		})
	}
	// Check the first settlement before continuing the same world.
	w.Do(func() {
		if !slices.Equal(route, []int{10201, 1100, 1105, 1100, 100, 10001}) ||
			!settled || trainee != first && trainee != second || trainee.Level < level || trainee.Level == level && trainee.Exp <= xp || w.Panics() != 0 {
			t.Errorf("no marked trainee gain on Abu route %v goal=%s", route, e.aiActor.goal)
		}

		if !e.eventNow(35) || e.eventDone(35) || e.eventNow(4) || e.eventDone(4) || w.petAt(e, 1) != gift || gift.KatanCatch ||
			w.petAt(e, 0) != first || w.petAt(e, 2) != second || !w.katanQuestPet(e, 0) || !w.katanQuestPet(e, 2) {
			t.Error("unexpected quest or pet change after practice")
		}
	})
	receipt, resumed := false, false
	for i := 0; i < 210000 && !receipt && !t.Failed(); i++ {
		time.Sleep(300 * time.Millisecond)
		synctest.Wait()
		w.Do(func() {
			if e.floor == fishingOutskirts && e.aiActor.resident.katanClinicTrainee != nil {
				resumed = true
			}
			receipt = w.hasItem(e, 2607)

		})
	}
	end()
	<-done
	if t.Failed() {
		return
	}
	if !resumed || !receipt || first.Level != 25 || second.Level != 25 || w.petAt(e, 0) != nil || w.petAt(e, 2) != nil ||
		w.petAt(e, 1) != gift || !e.eventNow(35) || e.eventDone(35) || w.Panics() != 0 {
		t.Fatalf("first exchange floor=%d levels=%d/%d resumed=%v receipt=%v goal=%s", e.floor, first.Level, second.Level, resumed, receipt, e.aiActor.goal)
	}
	after := New(w.game, w.db, slog.Default(), 1)
	defer close(after.fam.saves)
	defer close(after.saves)
	defer after.Flush(8 * time.Second)
	if err := after.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	a := after.aiActors.profiles[aiCompanionProfiles]
	back := after.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	if back == nil || back.char.ID != e.char.ID || !back.eventNow(35) || back.eventDone(35) {
		t.Fatal("lost first exchange stage")
	}
	item, valid := after.katanReceipt(back)
	kept := after.petAt(back, 1)
	if !valid || item == nil || kept == nil || kept.KatanCatch || kept.EnemyID != gift.EnemyID || kept.Owner != back.char.ID ||
		after.petAt(back, 0) != nil || after.petAt(back, 2) != nil {
		t.Fatal("unexpected receipt or roster after reload")
	}
	t.Logf("first receipt reloaded with gift and both slots free, gold=%d", back.char.Gold)
}

// Test slot reservation up to catching 221 and unlocking 222. The natural
// field-care test additionally exercises transfer and capture of 222.
// This synthetic post-delivery checkpoint changes only the pending gift.
func TestKatanSecondHuntGiftSlots(t *testing.T) {
	t.Run("pending", func(t *testing.T) { testKatanSecondGift(t, true) })
	t.Run("noGift", func(t *testing.T) { testKatanSecondGift(t, false) })
}

func testKatanSecondGift(t *testing.T, pending bool) {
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
		defer w.Flush(8 * time.Second)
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
		n := w.katanCollector()
		if n == nil {
			t.Fatal("missing npc")
		}
		e := w.placeAIActor(a, 100, n.x+1, n.y)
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
		for i, temp := range []int{51, 51, 52} {
			enemy := w.residentTemplateEnemy(temp)
			if enemy == nil {
				t.Fatal("missing companion template", temp)
			}
			e.pets.Pets[i+2] = w.residentLevelOnePet(enemy, e.char.ID)
		}
		stage := 0
		e.aiActor.resident.ledger.GiftStage = &stage
		// Otherwise the higher-ranked Jan errand also buys this feather.
		for _, bit := range []int{20, 21, 22} {
			e.setEventDone(bit)
		}
		e.setEventDone(4)
		w.addItem(e.inv, w.newItem(g.Items[13066]))
		e.setEventNow(35)
		receipt := w.newItem(g.Items[2607])
		receipt.QuestReward = true
		w.addItem(e.inv, receipt)
		if e.pets.freeCount() != 2 || e.aiActor.resident.ledger.GiftStage == nil {
			t.Fatal("missing post-delivery slots or pending gift")
		}
		if !pending {
			e.aiActor.resident.ledger.GiftStage = nil
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("save before second trip")
		}
		after := New(g, db, slog.Default(), 1)
		defer close(after.fam.saves)
		defer close(after.saves)
		defer after.Flush(8 * time.Second)
		back := reloadKatanResident(t, w, e, false, after)
		checkKatanSecondHunt(t, after, back, lib, pending, nil)
	})
}

func TestKatanNatural(t *testing.T) {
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
		n := w.katanCollector()
		if n == nil {
			t.Fatal("missing npc")
		}
		e := w.placeAIActor(a, 100, n.x+1, n.y)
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
		// Otherwise the higher-ranked Jan errand also buys this feather.
		for _, bit := range []int{20, 21, 22} {
			e.setEventDone(bit)
		}
		e.setEventDone(4)
		w.addItem(e.inv, w.newItem(g.Items[13066]))
		if w.countItem(e, 13066) != 1 || e.eventNow(35) || e.eventDone(35) || w.katanRequest(e) == nil {
			t.Fatal("unexpected feather")
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		// Keep the bus timer and the actor ticker off the same RNG tick.
		time.Sleep(time.Nanosecond)
		go func() { defer close(done); w.Run(ctx) }()

		// Only the resident may bid, approach the collector, use its feather,
		// pay for a replacement and start each native hunt.
		accepted, landed, paid := false, false, false
		var first, second *Pet
		for i := 0; i < 10000 && second == nil; i++ {
			time.Sleep(300 * time.Millisecond)
			synctest.Wait()
			w.Do(func() {
				if e.floor == 100 && e.eventNow(35) && !accepted {
					accepted = true
					if w.katanDepartureSlot(e, katanFirstDeparture) < 0 || w.takeKatanFlight(e, katanDeparture) || w.countItem(e, 13066) != 1 {
						t.Error("wrong flight eligibility before first departure")
					}
				}
				if e.floor == 3400 && !w.hasItem(e, 13066) && e.char.Gold == 100000 {
					landed = true
				}
				if landed && e.floor == 200 && w.countItem(e, 13066) == 1 && e.char.Gold == 98000 {
					paid = true
				}
				for _, fish := range e.pets.Pets {
					if fish != nil && fish.KatanCatch && fish.Owner == e.char.ID {
						switch fish.TempNo {
						case 224:
							first = fish
						case 223:
							second = fish
						}
					}
				}
			})
		}
		cancel()
		<-done
		if !accepted || !landed || !paid || first == nil || second == nil || !e.eventNow(35) || e.eventDone(35) || w.hasItem(e, 2607) || w.Panics() != 0 {
			t.Fatalf("first departure accepted=%t landed=%t paid=%t catches=%t/%t floor=%d goal=%s", accepted, landed, paid, first != nil, second != nil, e.floor, a.goal)
		}
		t.Logf("resident chose first hunt and caught 224/223, levels %d/%d", first.Level, second.Level)
	})
}
