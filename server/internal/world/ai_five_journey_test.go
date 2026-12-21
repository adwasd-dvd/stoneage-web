package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentFiveBrothersJourneyFromDanna(t *testing.T)   { residentFiveJourney(t, 5106, false) }
func TestResidentFiveBrothersJourneyFromCompass(t *testing.T) { residentFiveJourney(t, 31610, false) }
func TestResidentFiveBrothersCompassToAntelope(t *testing.T)  { residentFiveJourney(t, 31610, true) }
func TestResidentFiveBrothersFromMarina(t *testing.T)         { residentFiveJourney(t, fishingVillage, false) }

func residentFiveJourney(t *testing.T, origin int, onward bool) {
	fromCompass, village := origin == 31610, origin == fishingVillage
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires native script catalog")
	}
	var g *data.Game
	if village {
		base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
		if base == "" || pack == "" {
			t.Skip("requires fishing village pack")
		}
		var err error
		g, err = data.Load(base)
		if err != nil {
			t.Fatal(err)
		}
		if err = g.ApplyFishingArea(pack); err != nil {
			t.Fatal(err)
		}
	} else {
		g = testWorldGame(t)
	}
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
	x, y := 20, 36
	if fromCompass {
		x, y = 25, 26
	}
	if village {
		x, y = 91, 90
	}
	e := w.placeAIActor(p, origin, x, y)
	if fromCompass && !onward {
		w.addItem(e.inv, w.newItem(g.Items[13067]))
		// Keeping the four gems is also valid. No implicit exchange.
		for id := 2528; id <= 2531; id++ {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
	}
	if onward {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		for i, it := range e.inv {
			if it != nil && it.ID == 1507 && w.countItem(e, 1507) > 8 {
				e.inv[i] = nil
			}
		}
		for _, id := range []int{13067, 13065} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		if w.brothersFollowUp(e) != 0 {
			t.Fatal("counted the first ticket twice")
		}
		w.addItem(e.inv, w.newItem(g.Items[13067]))
	} else {
		e.char.Level, e.char.HP, e.char.Str, e.char.Tgh, e.char.Vital = 48, -1, 200, 200, 200
		e.setEventDone(4)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 39, 10000
		pet.HP = w.petMaxHP(pet)
	}
	e.char.Gold = 15000
	now := w.now()
	w.now = func() time.Time { return now }
	plan, found := playerAssistPlan("quest:five-brothers")
	if !found {
		t.Fatal("missing plan")
	}
	if onward {
		if w.brothersFollowUp(e) <= 0 || e.eventDone(31) || w.countItem(e, 13067) != 2 || w.countItem(e, 13065) != 1 {
			t.Fatal("onward quote or inventory")
		}
	} else {
		ready := e.char
		e.char.Str, e.char.Tgh, e.char.Vital = 15, 18, 15
		if village {
			if _, ready := w.residentQuestTravelQuote(e, plan); ready {
				t.Fatal("weak resident should not buy a ticket")
			}
		} else if step, ok := w.residentActivityStep(e, plan); !ok || step.Blocked == "" {
			t.Fatal("weak resident should postpone the trip")
		}
		e.char = ready
	}
	wantGold := 15000
	if village {
		p.resident.intent = residentIntent{Goal: "train", Until: now.Add(-time.Second)}
		q, ready := w.residentQuestTravelQuote(e, plan)
		if !ready || q.cost != 7500 || w.residentQuestFeatherCount(e, "feather:5000") != 0 {
			t.Fatal("unexpected departure", q.cost)
		}
		wantGold -= q.cost
	}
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
		if village && e.floor == 5000 && !visited[5000] {
			// A newcomer may collect a separate gift pet before leaving Marina.
			free = e.pets.freeCount()
			if free < 1 || e.char.Gold != wantGold || w.residentQuestFeatherCount(e, "feather:5000") != 0 {
				t.Fatal("bad landing", free, e.char.Gold)
			}
		}
		visited[e.floor] = true
		sheet = sheet || w.hasItem(e, 2507)
		crystal = crystal || w.hasItem(e, 2517)
		if e.eventDone(31) && (onward || e.floor == 300) {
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
	endFloor := 300
	if onward {
		endFloor = 31706
		w.saveAIActor(e)
	}
	reward, ok := residentBrothersProof(e)
	t.Log("end", e.floor, p.goal, e.char.Gold, sheet, crystal, guardian, reward.item, e.eventDone(31))
	routeOK := visited[5106] && visited[5100] && !visited[5000] && !visited[30108]
	if village {
		routeOK = visited[5000] && visited[30101] && visited[30107] && visited[30108] && w.residentQuestFeatherCount(e, "feather:5000") == 0
	}
	if !selected || !ok || !guardian || !crystal || !sheet || !routeOK || w.countItem(e, 13067) != boolInt(onward) || e.char.Gold != wantGold || e.floor != endFloor || !e.eventDone(31) || e.pets.freeCount() != free-1 {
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
	if fromCompass && !onward {
		for id := 2528; id <= 2531; id++ {
			if countItem(restored, id) != 1 {
				t.Errorf("lost gem %d", id)
			}
		}
	}
	got, ok := residentBrothersProof(restored)
	if !ok || got.item != reward.item || !restored.eventDone(31) || next.hasItem(restored, 2517) || restored.char.Gold != wantGold || restored.pets.freeCount() != free-1 {
		t.Fatalf("lost progress floor=%d proof=%d flag=%t gold=%d slots=%d", restored.floor, got.item, restored.eventDone(31), restored.char.Gold, restored.pets.freeCount())
	}
	for _, q := range restored.pets.Pets {
		if q != nil && q.TempNo == got.petTemplate && q.Owner == 0 {
			t.Log("reward", got.pet, q.EnemyID)
			if onward {
				checkBrothersHandoff(t, next, restored, e.char.ID, catalog, got)
			}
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

func checkBrothersHandoff(t *testing.T, next *World, restored *entity, characterID int64, catalog string, got fiveBrothersReward) {
	t.Helper()
	next.EnableAIResidentExpeditions()
	if _, err := next.LoadAIResidentScripts(catalog); err != nil {
		t.Fatal(err)
	}
	next.aiActors.adaptiveTraining = true
	if restored.char.ID != characterID || restored.floor != 31706 || restored.assistTask != nil || next.countItem(restored, 13067) != 1 || next.countItem(restored, 13065) != 1 {
		t.Fatalf("restore at %d %v", restored.floor, residentScriptItemCounts(restored))
	}
	if !startAfterBrothers(t, next, restored) {
		return
	}
	task := restored.assistTask
	if task.resumed != nil || len(task.start.ConfirmItems) == 0 || task.start.ConfirmItems[0] != 13067 || restored.floor != 31706 {
		t.Fatal("no independent departure decision")
	}
	next.stepAntelope(restored, task)
	if restored.floor != 5106 || next.hasItem(restored, 13067) || next.countItem(restored, 13065) != 1 || restored.char.Gold != 15000 {
		t.Fatalf("departure at %d %v", restored.floor, residentScriptItemCounts(restored))
	}
	checkBrothersPrize(t, next, restored, got)
}

func TestFiveBrothersBeforeGear(t *testing.T) {
	now := time.Unix(1000, 0)
	r := &aiResident{}
	if !r.compareBrothersBeforeGear(now) {
		t.Fatal("initial decision")
	}
	r.intent = residentIntent{Goal: "train", Until: now.Add(time.Second)}
	if r.compareBrothersBeforeGear(now) {
		t.Fatal("interrupted active training")
	}
	r.intent.Until = now
	if !r.compareBrothersBeforeGear(now) {
		t.Fatal("expired training held back departure")
	}
	r.nextIntent = now.Add(time.Second)
	if r.compareBrothersBeforeGear(now) {
		t.Fatal("too soon to compare")
	}
	r.intent = residentIntent{Goal: "quest", Until: now.Add(time.Minute), Ranking: &[13]residentBid{{Goal: "quest", Quest: "five-brothers"}}}
	if !r.compareBrothersBeforeGear(now) {
		t.Fatal("interrupted selected trip")
	}
	r.nextPetQuest = now.Add(time.Minute)
	if r.compareBrothersBeforeGear(now) {
		t.Fatal("ignored quest retry delay")
	}
}
