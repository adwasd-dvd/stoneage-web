package world

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/store"
)

func TestKatanFishReturn(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	g := testWorldGame(t)
	for _, mode := range []string{"healthy", "village", "encounter", "critical", "relay", "second", "second-relay"} {
		t.Run(mode, func(t *testing.T) {
			second := strings.HasPrefix(mode, "second")
			relay := strings.HasSuffix(mode, "relay")
			synctest.Test(t, func(t *testing.T) {
				db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "return.db"))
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
				w.RecordAIHistory = true

				w.Rules.EncounterRate = 1
				a := w.aiActors.profiles[aiCompanionProfiles]
				floor, x, y := 10001, 40, 7
				if mode == "village" {
					floor, x, y = fishingVillage, 56, 48
				}
				e := w.placeAIActor(a, floor, x, y)
				prepareSharedAssistResident(w, e)
				if mode == "encounter" || relay {
					e.noenemy = 0
					w.rnd = rand.New(rand.NewPCG(234, 224))
					w.Rules.ShareExp = true
				}
				e.char.Level, e.char.Charm = 80, 90
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 70, 95, 65, 65
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventNow(35)
				e.pets = parsePets("")
				pair := [2]int{224, 223}
				var receipt *Item
				if second {
					pair = [2]int{221, 222}
					receipt = w.newItem(g.Items[2607])
					receipt.QuestReward = true
					w.addItem(e.inv, receipt)
				}
				// Use the quest's native fishing grounds (areas 163 and 203).
				// An arbitrary enemy with the same template can be a dojo
				// or level-one variant with different rolls and abilities.
				fishIDs := [2]int{425, 447}
				if second {
					fishIDs = [2]int{422, 443}
				}
				for i, temp := range pair {
					fish := g.Battle.Enemies[fishIDs[i]]
					if fish == nil || fish.TempNo != temp || fish.LvMin != [2]int{15, 18}[i] || fish.LvMax != [2]int{17, 22}[i] {
						t.Fatalf("missing native fish %d for slot %d", fishIDs[i], i)
					}
					p := w.petFromEnemy(fish)
					p.KatanCatch, p.Level, p.GetLevel, p.Owner = true, 25, 17+2*i, e.char.ID
					e.pets.Pets[i] = p
				}
				for i := 2; i < PetSlots; i++ {
					p := w.petFromEnemy(g.Battle.Enemies[93])
					p.FreeName = "留用"
					e.pets.Pets[i] = p
				}
				keeper := e.pets.Pets[2]
				keeper.Level, keeper.Owner, keeper.VariableAI = 36, e.char.ID, 3000
				keeper.Vital, keeper.Str, keeper.Tgh, keeper.Dex = 6000, 9500, 6500, 6500
				keeper.HP = w.petMaxHP(keeper)
				e.pets.Battle = 2
				e.pets.Pool = append(e.pets.Pool, &Pet{TempNo: pair[0], HP: 100, Name: "邦恩吉", Level: 25, Owner: e.char.ID, FreeName: "旧伙伴"})
				var trainee *Pet
				if relay {
					w.EnableResidentPetSwap()
					trainee = petFromFighter(enemyFighter(w, g.Battle.Enemies[fishIDs[1]], 20, 15), e.char.ID)
					trainee.KatanCatch, trainee.GetLevel = true, 20
					e.pets.Pets[1] = trainee
					// Keep room for native drops. A full bag triggers a trip to sell them.
					for range 6 {
						w.addItem(e.inv, w.newItem(g.Items[1501]))
					}
					trainee.HP = w.petMaxHP(trainee)
					trainee.addVariableAI((100 - w.petLoyalty(e, trainee)) * 100)
					trainee.FreeName = "保留"
					if slot, _ := w.katanRelay(e); slot != -1 {
						t.Fatal("selected renamed partner")
					}
					trainee.FreeName = ""
					e.pets.Standby = 1 << 1
					if slot, _ := w.katanRelay(e); slot != -1 {
						t.Fatal("selected standby partner")
					}
					e.pets.Standby = 0
					health := trainee.HP
					trainee.HP = 1
					if slot, _ := w.katanRelay(e); slot != -1 {
						t.Fatal("selected injured trainee")
					}
					trainee.HP = health
					if second {
						if w.katanRelaySlot(e) != 1 {
							t.Fatal("no second-pair relay")
						}
						trainee.KatanCatch = false
						if w.katanRelaySlot(e) >= 0 {
							t.Fatal("personal fish selected")
						}
						trainee.KatanCatch = true
						receipt.QuestReward = false
						if w.katanRelaySlot(e) >= 0 || w.stepKatanReturn(e) {
							t.Fatal("unverified receipt")
						}
						receipt.QuestReward = true
					}
				}
				if mode == "critical" {
					e.char.HP = 1
				}
				ctx, cancel := context.WithCancel(t.Context())
				done := make(chan struct{})
				// Keep the bus timer and the actor ticker off the same RNG tick.
				time.Sleep(time.Nanosecond)
				go func() { defer close(done); w.Run(ctx) }()
				outside, near, returned, home, delivered := false, false, false, false, false
				wild, trained := false, false
				// A relay fish starts five levels below delivery. Give the journey
				// after leaving Abu the same budget as an already trained pair.
				const roadLimit = 5000
				steps := roadLimit
				if mode == "village" {
					steps = 8000
				}
				if relay {
					steps = 20000
				}
				departure, idle, lastX, lastY := 0, 0, -1, -1
				tick := 1
				for ; tick <= steps; tick++ {
					time.Sleep(300 * time.Millisecond)
					synctest.Wait()
					w.Do(func() {
						if relay && e.floor == 10001 && e.fight != nil && e.fight.pet == 1 {
							trained = true
						}
						if mode == "encounter" && e.floor == 100 && e.fight != nil && e.fight.room.npc == nil {
							wild = true
							if e.fight.pet == 0 || e.fight.pet == 1 {
								t.Error("quest fish in battle")
							}
						}
						returned = returned || a.resident.returning
						home = e.floor == a.resident.circuit.homeFloor
						if e.floor == 100 {
							if !outside && mode == "village" && (e.x != 114 || e.y != 662) {
								t.Errorf("village landing %d,%d", e.x, e.y)
							}
							if !outside && mode != "village" && (e.x != 191 || e.y != 365) {
								t.Errorf("unexpected landing %d,%d", e.x, e.y)
							}
							if !outside && relay {
								departure = tick
								steps = tick + roadLimit
							}
							outside = true
							if e.x == lastX && e.y == lastY {
								idle++
							} else {
								idle = 0
							}
							lastX, lastY = e.x, e.y
							n := w.residentActivityNPC(activities.Route{Floor: 100, Action: "exchange", Mobile: true, NPC: "seimu/event/event02_1"})
							if n != nil && chebyshev(e, n) <= 12 {
								near = true
							}
						}
						delivered = w.countItem(e, 2607) == 1
						if second {
							delivered = e.eventDone(35) && !w.hasItem(e, 2607)
						}
					})
					if home || delivered || (relay && idle >= 1000) {
						break
					}
				}
				cancel()
				<-done
				if relay {
					t.Logf("departure=%d ticks, idle=%d ticks, total=%d", departure, idle, tick)
				}
				if w.Panics() != 0 {
					t.Fatal("world panicked")
				}
				if mode == "critical" {
					if !home || !returned || delivered || outside || !strings.Contains(residentHistory(e), "野外无法继续补血") {
						t.Fatal("expected retreat", e.floor, a.goal, residentHistory(e))
					}
					return
				}
				if relay && (!trained || trainee.Level != 25) {
					t.Errorf("relay trained=%t level=%d battle=%d", trained, trainee.Level, e.pets.Battle)
				}
				if mode == "encounter" && !wild {
					t.Error("no wild encounter")
				}
				if returned || !outside || !near || !delivered {
					t.Fatalf("stopped at %d (%d,%d) goal=%s intent=%s returning=%v entered=%v", e.floor, e.x, e.y, a.goal, a.resident.intent.Goal, returned, near)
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
				if second {
					if !e.eventDone(35) || next.hasItem(e, 2607) || e.pets.freeCount() != 1 || next.stepKatanDelivery(e) {
						t.Fatal("invalid second delivery after reload")
					}
					reward := 0
					for _, p := range e.pets.Pets[:2] {
						if p == nil {
							continue
						}
						// The NPC awards an ordinary pet, not a player capture.
						if p.TempNo != 171 || p.EnemyID != 93 || p.Level != 1 || p.KatanCatch || p.Owner != e.char.ID || p.EventPet || p.GetLevel != 0 {
							t.Fatalf("unexpected reward template=%d enemy=%d level=%d get=%d event=%v ownerSet=%v", p.TempNo, p.EnemyID, p.Level, p.GetLevel, p.EventPet, p.Owner != 0)
						}
						reward++
					}
					if reward != 1 {
						t.Fatal("second reward count")
					}
				} else if next.countItem(e, 2607) != 1 || !e.eventNow(35) || e.pets.freeCount() != 2 {
					t.Fatal("invalid first delivery after reload")
				}
				checkStoredFish(t, e, pair[0])
				for _, pet := range e.pets.Pets[2:] {
					if pet == nil || pet.FreeName != "留用" || pet.TempNo != 171 {
						t.Fatal("lost companion")
					}
				}
			})
		})
	}
}

func katanSecondPair(t *testing.T, w *World, floor, x, y int, levels [2]int) (*entity, *Item) {
	t.Helper()
	e := contractTestResident(t, w, floor, x, y)
	prepareSharedAssistResident(w, e)
	w.aiActors.adaptiveTraining = true
	w.Rules.ShareExp = true
	w.Rules.EncounterRate = 1
	e.char.Level, e.char.Gold, e.char.Charm = 80, 100000, 90
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.setEventNow(35)
	e.pets = parsePets("")
	ticket := w.newItem(w.game.Items[2607])
	ticket.QuestReward = true
	w.addItem(e.inv, ticket)
	for i, temp := range []int{221, 222} {
		p := w.petFromEnemy(enemyOfTemp(t, w.game, temp))
		p.KatanCatch, p.Level, p.GetLevel, p.Owner = true, levels[i], min(levels[i], 19), e.char.ID
		p.HP = w.petMaxHP(p)
		p.addVariableAI((100 - w.petLoyalty(e, p)) * 100)
		e.pets.Pets[i] = p
	}
	return e, ticket
}

// The clinic can leave an unrelated veteran active. Start with one
// second-batch catch at the exact minimum and the other ready to hand in.
func TestKatanClinicReserve(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, ticket := katanSecondPair(t, w, fishingVillage, 56, 48, [2]int{15, 25})
		veteran := w.petFromEnemy(w.game.Battle.Enemies[93])
		veteran.Owner, veteran.Level = e.char.ID, 36
		veteran.HP = w.petMaxHP(veteran)
		e.pets.Pets[2] = veteran
		e.pets.Battle = 2
		fish := e.pets.Pets[0]
		reject := func(why string) {
			if w.stepKatanAfterClinic(e) || e.pets.Battle != 2 {
				t.Errorf("unexpected departure: %s", why)
			}
		}
		ticket.QuestReward = false
		reject("unverified receipt")
		ticket.QuestReward = true
		fish.KatanCatch = false
		reject("personal pet")
		fish.KatanCatch = true
		fish.HP = 1
		reject("injury")
		fish.HP = w.petMaxHP(fish)
		if !w.stepKatanAfterClinic(e) || e.pets.Battle != 0 || e.aiActor.resident.katanClinicTrainee != fish || w.residentAbuPetPractice(e).target != 0 {
			t.Fatalf("village handoff failed: slot=%d goal=%s", e.pets.Battle, e.aiActor.goal)
		}
		if !w.keepKatanTrainee(e) {
			t.Error("lost village trainee")
		}
		e.aiActor.resident.katanClinicUntil = w.now()
		if w.keepKatanTrainee(e) {
			t.Error("kept expired village trainee")
		}
	})
}

func TestKatanAbuEntrance(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _ := katanSecondPair(t, w, 10001, 40, 3, [2]int{16, 20})
		e.pets.Battle = 1
		e.aiActor.goal = "explore"
		r := e.aiActor.resident
		if !w.keepKatanTrainee(e) {
			t.Error("lost trainee on arrival")
		}
		r.petChoiceRoom = &battleRoom{pvp: true}
		if w.keepKatanTrainee(e) {
			t.Error("pinned in duel")
		}
		r.petChoiceRoom = nil
		e.pets.Pets[0].FreeName = "留用"
		if w.keepKatanTrainee(e) {
			t.Error("accepted renamed partner")
		}
		e.pets.Pets[0].FreeName = ""
		e.pets.Pets[1].HP = 1
		if w.keepKatanTrainee(e) {
			t.Error("blocked urgent recovery")
		}
	})
}
