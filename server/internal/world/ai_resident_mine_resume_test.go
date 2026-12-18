package world

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/store"
)

func setupMineResume(t *testing.T) (*World, *entity) {
	t.Helper()
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "mine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	w := New(g, db, slog.Default(), 1)
	t.Cleanup(func() { w.Flush(8 * time.Second); close(w.saves) })
	gemLibrary(t, w)
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 100, 114, 662)
	equipGemTraveller(t, w, e)
	removeAntelopeFeather(e)
	return w, e
}

func TestMineResumeFromFishingGate(t *testing.T) {
	w, e := setupMineResume(t)
	for _, id := range []int{2477, 13061} {
		if w.addItem(e.inv, w.newItem(w.game.Items[id])) < 0 {
			t.Fatal(id)
		}
	}
	for _, pos := range [][2]int{{114, 662}, {119, 663}, {126, 663}} {
		e.x, e.y = pos[0], pos[1]
		if _, v := w.residentMine(e); v > 0 {
			task := &playerAssistTask{}
			w.mineWalk(e, task, 1000, mineShop)
			t.Fatalf("from %v incorrectly started mine walk toward %+v state=%s", pos, task.goal, task.state)
		}
	}
	e.x, e.y = 114, 662
	w.chooseResidentIntent(e)
	bid := residentSelectedBid(e.aiActor.resident.intent)
	if bid.Quest != mineDeparture || !w.runResidentScoredAction(e, bid) || e.floor != 1000 || w.hasItem(e, 13061) || !w.hasItem(e, 2477) {
		t.Fatalf("flight floor=%d bid=%+v", e.floor, bid)
	}
	if !mineStart(t, w, e) {
		return
	}
	runGemTest(t, w, e, 0)
	if w.countItem(e, 2474) != 1 || w.countItem(e, 2477) != 1 || e.char.Gold != 50000 {
		t.Fatalf("end floor=%d gold=%d cert=%d", e.floor, e.char.Gold, w.countItem(e, 2474))
	}
}

func TestMineResumeTravel(t *testing.T) {
	for _, source := range []string{"pool", "buy", "group", "group pool"} {
		t.Run(source, func(t *testing.T) {
			w, e := setupMineResume(t)
			add := func(id int) {
				t.Helper()
				if w.addItem(e.inv, w.newItem(w.game.Items[id])) < 0 {
					t.Fatal(id)
				}
			}
			add(2471)
			cost := 0
			switch source {
			case "pool":
				e.char.Pool = poolString([]*Item{w.newItem(w.game.Items[13061])})
			case "group pool":
				e.char.Pool = poolString([]*Item{w.newItem(w.game.Items[13041])})
			case "group":
				add(13041)
			case "buy":
				offer := w.playerFeatherOfferAt(e, fishingVillage, 1000)
				if offer.shop == nil {
					t.Fatal("no vendor")
				}
				cost = offer.good.price
				e.char.Gold = w.residentProtectedGold(e) + cost + 999
				if w.stepMineDeparture(e) || e.floor != 100 {
					t.Fatal("spent permit reserve")
				}
				e.char.Gold = 50000
			}
			now := w.now()
			w.now = func() time.Time { return now }
			for range 180 {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				if !w.stepMineDeparture(e) {
					t.Fatalf("no departure at %d %d,%d gold %d", e.floor, e.x, e.y, e.char.Gold)
				}
				if e.floor == 1000 {
					break
				}
			}
			t.Logf("floor=%d travel=%d", e.floor, 50000-e.char.Gold)
			if e.floor != 1000 || e.char.Gold != 50000-cost || w.countItem(e, 2471) != 1 || w.hasItem(e, 13061) || w.hasItem(e, 13041) || len(parsePool(e.char.Pool)) != 0 {
				t.Fatal("incorrect arrival or charge")
			}
			if _, v := w.residentMine(e); v <= 0 {
				t.Fatal("mine objective lost")
			}
		})
	}
}
