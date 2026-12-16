package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/store"
)

// Start one point short of the quest level, then settle a real wild
// encounter. Re-enter at Katan to isolate the role choice from travel.
func TestKatanFishExactLevel(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "exact.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var remainder int
	for pass := 0; pass < 2; pass++ {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := w.LoadAIResidentScripts(lib); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.adaptiveTraining = true
		w.Rules.EncounterRate = 1
		w.Rules.ShareExp = true
		w.rnd = rand.New(rand.NewPCG(234, 224))
		a := w.aiActors.profiles[aiCompanionProfiles]
		if pass == 0 {
			e := w.placeAIActor(a, 10001, 40, 7)
			prepareSharedAssistResident(w, e)
			e.char.Level, e.char.Charm = 80, 90
			e.char.Str, e.char.Vital, e.char.Dex, e.char.Tgh = 25, 70, 90, 60
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.pets = parsePets("")
			e.setEventNow(35)
			for i, id := range []int{425, 447} {
				p := petFromFighter(enemyFighter(w, g.Battle.Enemies[id], 24+i, 15), e.char.ID)
				p.KatanCatch, p.GetLevel = true, 17+2*i
				p.Exp = g.Battle.NextLevelExp(p.Level) - 1
				p.HP = w.petMaxHP(p)
				p.addVariableAI((100 - w.petLoyalty(e, p)) * 100)
				e.pets.Pets[i] = p
			}
			if !w.requestPetState(e, 0, "battle") {
				t.Fatal("start practice")
			}
			fish := e.pets.Pets[0]
			area := g.Battle.AreaAt(10001, 40, 7)
			for round := 0; round < 2; round++ {
				w.startBattle(e, area)
				if e.fight == nil {
					t.Fatal("missing encounter")
				}
				if round == 0 && e.fight.pet != 0 || round == 1 && e.fight.pet != -1 {
					t.Errorf("encounter %d pet %d", round, e.fight.pet)
				}
				for turn := 0; e.fight != nil && turn < 80; turn++ {
					ft := e.fight
					for _, foe := range ft.b.F {
						if foe.Alive() && foe.Enemy() {
							ft.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
							if ft.pet >= 0 {
								ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
							}
							break
						}
					}
					w.resolveTurn(ft.room)
				}
				if e.fight != nil || fish.Level != 25 || e.pets.Pets[1].Level != 25 {
					t.Fatalf("unexpected levels after %d: %d %d", round, fish.Level, e.pets.Pets[1].Level)
				}
				if round == 0 {
					remainder = fish.Exp
					t.Log("level", fish.Level, "remainder", remainder)
				}
				if fish.Exp != remainder || e.pets.Battle != -1 {
					t.Errorf("after %d slot %d experience %d", round, e.pets.Battle, fish.Exp)
				}
				w.maintainAIActorMount(e)
				w.improveResidentBattlePet(e)
				if e.pets.Battle != -1 {
					t.Errorf("auto-selected %d", e.pets.Battle)
				}
			}
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			continue
		}
		n := w.residentActivityNPC(activities.Route{Floor: 100, Action: "exchange", Mobile: true, NPC: "seimu/event/event02_1"})
		if n == nil {
			t.Fatal("collector")
		}
		e := w.placeAIActor(a, 100, n.x+1, n.y)
		if e.pets.Battle != -1 || e.pets.Pets[0] == nil || e.pets.Pets[0].Exp != remainder {
			t.Fatal("reloaded battle slot", e.pets.Battle)
		}
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		w.stepAIResident(e)
		if w.countItem(e, 2607) != 1 {
			t.Fatalf("did not deliver after reload, goal=%q selected=%q reason=%q", a.goal, residentSelectedBid(a.resident.intent).Quest, a.resident.intent.Reason)
		}
	}
}

func TestKatanFishSelectionScope(t *testing.T) {
	e := &entity{pets: parsePets("")}
	e.char.ID = 7
	e.setEventNow(35)
	fish := &Pet{Owner: 7, TempNo: 221, Level: 25, KatanCatch: true, HP: 50}
	e.pets.Pets[0] = fish
	e.pets.Pets[1] = &Pet{Owner: 7, TempNo: 224, Level: 25, HP: 50}
	selectPet := func(want int, resident bool) {
		t.Helper()
		e.pets.Battle = 0
		chooseAIActorBattlePet(e.pets, resident, &e.char)
		if e.pets.Battle != want {
			t.Fatalf("selected %d, want %d", e.pets.Battle, want)
		}
	}
	selectPet(1, true)
	selectPet(0, false)
	for _, change := range []func(*Pet){
		func(p *Pet) { p.Level-- },
		func(p *Pet) { p.Level++ },
		func(p *Pet) { p.TempNo = 220 },
		func(p *Pet) { p.KatanCatch = false },
		func(p *Pet) { p.EventPet = true },
		func(p *Pet) { p.Owner++ },
	} {
		original := *fish
		change(fish)
		selectPet(0, true)
		*fish = original
	}
	e.clearEventNow(35)
	selectPet(0, true)
	e.setEventNow(35)
	e.setEventDone(35)
	selectPet(0, true)
}
