package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/store"
)

func TestResidentFiveBrothersJourneyFromDanna(t *testing.T)   { residentFiveJourney(t, false) }
func TestResidentFiveBrothersJourneyFromCompass(t *testing.T) { residentFiveJourney(t, true) }
func residentFiveJourney(t *testing.T, fromCompass bool) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires native script catalog")
	}
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "brothers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(g, db, slog.Default(), 1)
	defer close(w.saves)
	defer w.Flush(8 * time.Second)
	if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	if _, err := w.LoadAIResidentScripts(catalog); err != nil {
		t.Fatal(err)
	}
	w.aiActors.adaptiveTraining = true
	w.Rules.EncounterRate = 0
	w.rnd = rand.New(rand.NewPCG(31, 28))
	p := w.aiActors.profiles[aiCompanionProfiles+2]
	floor, x, y := 5106, 20, 36
	if fromCompass {
		floor, x, y = 31610, 25, 26
	}
	e := w.placeAIActor(p, floor, x, y)
	if fromCompass {
		w.addItem(e.inv, w.newItem(g.Items[13067]))
		// Keeping the four gems is also valid. No implicit exchange.
		for id := 2528; id <= 2531; id++ {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
	}
	e.char.Level, e.char.HP, e.char.Str, e.char.Tgh, e.char.Vital = 48, -1, 200, 200, 200
	e.setEventDone(4)
	pet := w.petAt(e, e.pets.Battle)
	pet.Level, pet.VariableAI = 39, 10000
	pet.HP = w.petMaxHP(pet)
	e.char.Gold = 15000
	now := w.now()
	w.now = func() time.Time { return now }
	plan, found := playerAssistPlan("quest:five-brothers")
	if !found {
		t.Fatal("missing plan")
	}
	ready := e.char
	e.char.Str, e.char.Tgh, e.char.Vital = 15, 18, 15
	if step, ok := w.residentActivityStep(e, plan); !ok || step.Blocked == "" {
		t.Fatal("weak resident should postpone the trip")
	}
	e.char = ready
	selected := false
	visited := map[int]bool{}
	free := e.pets.freeCount()
	var sheet, crystal, guardian bool
	if e.eventDone(31) || w.hasItem(e, 2517) {
		t.Fatal("dirty start")
	}
	for i := 0; i < 3200; i++ {
		if !visited[e.floor] {
			t.Log("visit", i, e.floor, p.goal, e.char.Gold)
		}
		visited[e.floor] = true
		sheet = sheet || w.hasItem(e, 2507)
		crystal = crystal || w.hasItem(e, 2517)
		if e.eventDone(31) && e.floor == 300 {
			break
		}
		now = now.Add(800 * time.Millisecond)
		p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
		e.stepTokens = 2
		if e.fight != nil {
			room := e.fight.room
			guardian = guardian || e.floor == 31706 && (room.npc != nil || room.onEnd != nil)
			w.aiBattleCommands(e)
			w.tryResolve(room)
		} else {
			w.maintainAIActorMount(e)
			w.improveResidentBattlePet(e)
			w.stepAIResident(e)
		}
		selected = selected || residentSelectedBid(p.resident.intent).Quest == "five-brothers"
	}
	reward, ok := residentBrothersProof(e)
	t.Log("end", e.floor, p.goal, e.char.Gold, sheet, crystal, guardian, reward.item, e.eventDone(31))
	if !selected || !ok || !guardian || !crystal || !sheet || !visited[5106] || w.hasItem(e, 13067) || !visited[5100] || visited[5000] || visited[30108] || e.char.Gold != 15000 || e.floor != 300 || !e.eventDone(31) || e.pets.freeCount() != free-1 {
		t.Fatal("incomplete journey")
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 3); err != nil {
		t.Fatal(err)
	}
	a := next.aiActors.profiles[aiCompanionProfiles+2]
	restored := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	if fromCompass {
		for id := 2528; id <= 2531; id++ {
			if countItem(restored, id) != 1 {
				t.Errorf("lost gem %d", id)
			}
		}
	}
	got, ok := residentBrothersProof(restored)
	if !ok || got.item != reward.item || !restored.eventDone(31) || next.hasItem(restored, 2517) || restored.char.Gold != 15000 || restored.pets.freeCount() != free-1 {
		t.Fatalf("lost progress floor=%d proof=%d flag=%t gold=%d slots=%d", restored.floor, got.item, restored.eventDone(31), restored.char.Gold, restored.pets.freeCount())
	}
	for _, q := range restored.pets.Pets {
		if q != nil && q.TempNo == got.petTemplate && q.Owner == 0 {
			t.Log("reward", got.pet, q.EnemyID)
			return
		}
	}
	t.Fatal("missing reward pet")
}

// Residents may equip the accessory on their way out of the cave.
func residentBrothersProof(e *entity) (fiveBrothersReward, bool) {
	var proof fiveBrothersReward
	count := 0
	for _, it := range e.inv {
		if it == nil {
			continue
		}
		for _, option := range fiveBrothersRewards {
			if it.ID == option.item {
				proof = option
				count += it.count()
			}
		}
	}
	return proof, count == 1
}
