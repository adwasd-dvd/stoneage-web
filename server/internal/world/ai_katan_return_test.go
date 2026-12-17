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
	for _, mode := range []string{"healthy", "encounter", "critical", "relay"} {
		t.Run(mode, func(t *testing.T) {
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
				e := w.placeAIActor(a, 10001, 40, 7)
				prepareSharedAssistResident(w, e)
				if mode == "encounter" || mode == "relay" {
					e.noenemy = 0
					w.rnd = rand.New(rand.NewPCG(234, 224))
					w.Rules.ShareExp = true
				}
				e.char.Level, e.char.Charm = 80, 90
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 70, 95, 65, 65
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventNow(35)
				e.pets = parsePets("")
				for i, temp := range []int{224, 223} {
					p := w.petFromEnemy(enemyOfTemp(t, g, temp))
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
				e.pets.Pool = append(e.pets.Pool, &Pet{TempNo: 224, HP: 100, Name: "邦恩吉", Level: 25, Owner: e.char.ID, FreeName: "旧伙伴"})
				var trainee *Pet
				if mode == "relay" {
					w.EnableResidentPetSwap()
					trainee = petFromFighter(enemyFighter(w, enemyOfTemp(t, g, 223), 20, 15), e.char.ID)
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
				}
				if mode == "critical" {
					e.char.HP = 1
				}
				ctx, cancel := context.WithCancel(t.Context())
				done := make(chan struct{})
				go func() { defer close(done); w.Run(ctx) }()
				outside, near, returned, home, delivered := false, false, false, false, false
				wild, trained := false, false
				// A relay fish starts five levels below delivery. Give the journey
				// after leaving Abu the same budget as an already trained pair.
				const roadLimit = 5000
				steps := roadLimit
				if mode == "relay" {
					steps = 20000
				}
				departure, idle, lastX, lastY := 0, 0, -1, -1
				tick := 1
				for ; tick <= steps; tick++ {
					time.Sleep(300 * time.Millisecond)
					w.Do(func() {
						if mode == "relay" && e.floor == 10001 && e.fight != nil && e.fight.pet == 1 {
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
							if !outside && (e.x != 191 || e.y != 365) {
								t.Errorf("unexpected landing %d,%d", e.x, e.y)
							}
							if !outside && mode == "relay" {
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
					})
					if home || delivered || (mode == "relay" && idle >= 1000) {
						break
					}
				}
				cancel()
				<-done
				if mode == "relay" {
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
				if mode == "relay" && (!trained || trainee.Level != 25) {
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
				if next.countItem(e, 2607) != 1 || !e.eventNow(35) || e.pets.freeCount() != 2 {
					t.Fatal("invalid first delivery after reload")
				}
				checkStoredFish(t, e, 224)
				for _, pet := range e.pets.Pets[2:] {
					if pet == nil || pet.FreeName != "留用" || pet.TempNo != 171 {
						t.Fatal("lost companion")
					}
				}
			})
		})
	}
}
