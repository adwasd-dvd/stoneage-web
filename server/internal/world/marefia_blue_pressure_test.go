package world

import (
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"
)

// Synthetic departures from the pre-clearance replay (ba304b533).
// Longer legal walks change encounter rolls and medicine use. Replay the
// initial sale, 5-dose departure and 13-dose departure independently.
// Each case runs through the next reload. The 50/55 case continues through
// the crossing, the exchange, and the original end condition. No bag, hit
// or random stream is adjusted during a journey.
func TestResidentMarefiaOriginalBlueStock(t *testing.T) {
	for _, tc := range []struct {
		name     string
		scenario quarryScenario
	}{
		{"prior savings", savedPoints},
		{"paid crossing", paidReturn},
		{"live ledger", liveLedger},
		{"no savings", noSavings},
	} {
		t.Run(tc.name+"/blue", func(t *testing.T) { testOriginalBlueJourney(t, tc.scenario, 40) })
		t.Run(tc.name+"/forest", func(t *testing.T) { testOriginalBlueJourney(t, tc.scenario, 45) })
		t.Run(tc.name+"/qinui", func(t *testing.T) { testOriginalBlueJourney(t, tc.scenario, 50) })
	}
}

func testOriginalBlueJourney(t *testing.T, scenario quarryScenario, level int) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("requires script library")
	}
	_, db, g := setup(t)
	w := New(g, db, slog.Default(), 1)
	defer close(w.saves)
	var now time.Time
	floor, x, y, battle := 2006, 20, 16, 2
	var legacy, v2 float64
	switch level {
	case 40:
		legacy, v2 = 25, 206.5 // Only the adult rite is credited at this synthetic start.
		floor, x, y = 3300, 45, 67
		now = time.Date(2026, time.December, 19, 1, 54, 15, 0, time.UTC)
	case 45:
		now = time.Date(2026, time.December, 19, 4, 25, 3, 0, time.UTC)
		legacy, v2 = 107.44440775370104, 221.5
	case 50:
		now = time.Date(2026, time.December, 19, 7, 49, 57, 0, time.UTC)
		legacy, v2 = 117.47557594850771, 234
		battle = 1
	default:
		t.Fatal("invalid departure level", level)
	}
	setPracticeClock(w, &now)
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
	e.char.Level, e.char.Points, e.char.Charm, e.char.Exp = 80, 0, 100, 5850
	e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
	e.char.HP, e.char.MP, e.char.Gold = 435, 70, 22520
	for _, ev := range []int{4, 69, 70} {
		e.setEventDone(ev)
	}
	e.pets = parsePets("")
	for slot, pet := range []struct {
		id, level, cap, xp, hp, vital, str, tgh, dex, rank, loyalty int
		alloc                                                       [4]int
	}{
		{2608, 5, 0, 22, 97, 1375, 1592, 1774, 869, 0, 2186, [4]int{30, 36, 38, 18}},
		{1479, 40, 45, 62, 351, 5947, 5513, 5169, 5363, 0, 10000, [4]int{26, 24, 23, 24}},
		{1, 80, 0, 16, 534, 8064, 8736, 5040, 7392, 5, 10000, [4]int{23, 24, 9, 21}},
		{140, 4, 0, 32, 39, 575, 458, 424, 772, 5, -2368, [4]int{18, 14, 13, 26}},
	} {
		p := w.petFromEnemy(g.Battle.Enemies[pet.id])
		p.Owner, p.Level, p.LimitLevel, p.Exp, p.HP = e.char.ID, pet.level, pet.cap, pet.xp, pet.hp
		p.Vital, p.Str, p.Tgh, p.Dex = pet.vital, pet.str, pet.tgh, pet.dex
		p.Rank, p.VariableAI, p.Alloc = pet.rank, pet.loyalty, pet.alloc
		p.GetLevel = [4]int{1, 0, 80, 1}[slot]
		born := [4][4]int{{736, 851, 989, 460}, {600, 560, 500, 480}, {8064, 8736, 5040, 7392}, {220, 160, 150, 280}}
		p.Born = &born[slot]
		p.Skills = [7]int{1, 2, -1, -1, -1, -1, -1}
		if slot == 3 {
			p.Skills = [7]int{1, -1, 2, -1, -1, -1, -1}
		}
		e.pets.Pets[slot] = p
	}
	e.pets.Battle = battle
	dur := [3]int{194673, 192891, 187004}
	// Counter selection and the reserve of each meat depend on slot order.
	stock := [45]int{
		13065, 13064, 1247, 1248, 1247, 1247, 1247, 1247, 1248, 1247,
		2414, 19624, 1732, 2044, 1732, 1248, 1248, 1710, 1248, 1248,
		1247, 1248, 1247, 1247, 13063, 0, 1247, 1247, 1247, 1247,
		1247, 1247, 0, 1247, 22157, 1247, 1247, 1247, 1247, 0,
		1247, 1247, 1247, 1248, 1247,
	}
	if level == 45 {
		e.char.Exp, e.char.HP, e.char.MP, e.char.Gold = 6207, 432, 97, 19165
		m := e.pets.Pets[1]
		m.Level, m.LimitLevel, m.Exp, m.HP = 45, 50, 797, 416
		m.Vital, m.Str, m.Tgh, m.Dex = 6643, 6131, 5782, 5981
		e.pets.Pets[2].HP = 502
		dur = [3]int{192850, 192408, 185581}
		stock = [45]int{
			13065, 13064, 1247, 1248, 1247, 1247, 1247, 0, 1248, 0,
			2414, 19624, 1732, 2044, 1732, 1248, 1248, 1710, 0, 0,
			0, 0, 0, 0, 13063, 0, 0, 0, 0, 0,
			0, 0, 0, 0, 22157, 1501, 1501, 1501, 1501, 1501,
			0, 0, 0, 1248, 1247,
		}
	}
	if level == 50 {
		e.char.Exp, e.char.HP, e.char.MP, e.char.Gold = 6702, 417, 96, 13665
		m := e.pets.Pets[1]
		m.Level, m.LimitLevel, m.Exp, m.HP = 50, 55, 57, 470
		m.Vital, m.Str, m.Tgh, m.Dex = 7337, 6781, 6379, 6617
		e.pets.Pets[2].HP = 393
		dur = [3]int{190792, 191725, 183817}
		stock = [45]int{
			13065, 13064, 1247, 1248, 1247, 1247, 1247, 13065, 1248, 0,
			2414, 19624, 1732, 2044, 1732, 1248, 1248, 1710, 0, 0,
			0, 0, 0, 0, 0, 0, 1501, 1501, 1501, 1501,
			1501, 1501, 1501, 1501, 22157, 1501, 1501, 1501, 1501, 1501,
			0, 0, 0, 1248, 1247,
		}
	}
	w.publishPets(e)
	e.inv = &inventory{}
	for i, id := range []int{810, 1111, 210} {
		e.inv[i] = w.newItem(g.Items[id])
		e.inv[i].Dur = dur[i]
	}
	for i, id := range stock {
		if id != 0 {
			e.inv[9+i] = w.newItem(g.Items[id])
		}
	}
	if scenario == liveLedger {
		e.aiActor.char = e.char
		w.EnableResidentScoreV2()
		if r := e.aiActor.resident; r.ledger.Score == nil || r.netPoints() != residentScoreStart || r.ledger.Score.Level != e.char.Level {
			t.Fatal("unexpected opening balance", r.netPoints())
		}
	}
	r := e.aiActor.resident
	// Slot zero already carries this life's level-one gift, now level five.
	r.ledger.GiftStage = nil
	if scenario == liveLedger {
		restoreOriginalPracticeScore(e, level)
	} else if level > 40 {
		// On login the adult rite (event 4) is credited once.
		r.training.points = legacy - 25
	}
	w, e = reloadPracticeResident(t, w, e, &now)

	if e == nil || e.floor != floor || e.pets.Battle != battle || !w.hasItem(e, 19624) || !w.hasItem(e, 13064) {
		t.Fatal("lost original departure", level)
	}
	if r := e.aiActor.resident; r.ledger.GiftStage != nil || e.pets.free() != 4 || r.ledger.Spent != 0 || len(r.ledger.Entries) != 0 {
		t.Fatal("newcomer gift or prior purchase on resumed trip")
	} else if scenario == liveLedger && r.netPoints() != residentScoreStart+v2 || scenario != liveLedger && r.netPoints() != legacy {
		t.Fatal("lost opening points", level, r.netPoints())
	}
	if m := e.pets.Pets[1]; m == nil || m.Owner != e.char.ID || m.Level != level || m.LimitLevel != level+5 {
		t.Fatal("lost MM", level)
	}
	if level == 45 {
		testResidentForestLeg(t, w, e, 1, scenario, now, fordTrips[1:2], forestReceipt{
			balance: 19165, doses: 5, forestBalance: 13665, forestDoses: 12, escortHP: 534, mmHP: 470,
		})
		return
	}
	if level == 50 {
		testResidentForestLeg(t, w, e, 1, scenario, now, fordTrips[2:], forestReceipt{
			forestBalance: 13665, forestDoses: 13,
			escortHP: 393, mmHP: 470, weakPetExchange: true,
			qinui: 14, qinuiBalance: 12765, crossingBalance: 12465,
		})
		return
	}
	if e == nil || e.floor != 3300 || e.pets.Battle != 2 || w.freeBagSlots(e) != 3 || w.countItem(e, 1247) != 24 || w.countItem(e, 1248) != 8 || w.countItem(e, 1501) != 0 {
		t.Fatal("lost original Blue stock")
	}
	testResidentBlueLeg(t, w, e, 1, now, blueReceipt{
		meat1247: 24, meat1248: 8, hp: 0, sold: 22, free: 25,
		keep1247: 5, keep1248: 5, price: 3875, balance: 19165, remainingHP: 8,
	})
}

// Reuse the progress recorded by the original synthetic journey, including
// the repeat counters for the local scoring day. Restoring only the balance
// would award the current village and the already raised MM a second time.
func restoreOriginalPracticeScore(e *entity, level int) {
	b := e.aiActor.resident.ledger.Score
	b.Since = time.Date(2026, time.December, 18, 2, 0, 0, 0, time.UTC)
	b.Maps = []int{40, 100, 1000, 1200, 1400, 2000, 2001, 2006, 3000, 3300, 4000, 5000, 5001, 5540, 5542, 5543, 6000, 10103, 20301, 31301}
	if level >= 45 {
		b.Maps = append(b.Maps, 3400, 21201, 30104)
	}
	if level == 50 {
		b.Maps = append(b.Maps, 20105)
	}
	slices.Sort(b.Maps)
	b.Raised = []string{"718/&[600 560 500 480]"}
	for _, slot := range []int{2, 0, 1, 3} {
		p := e.pets.Pets[slot]
		b.PetLevels = append(b.PetLevels, residentPetLevel{Pet: residentPetKey(p), Level: p.Level})
	}
	b.Day = "2026-12-18"
	b.ByKind = map[string]float64{scorePet: 15, scoreChallenge: 60}
	switch level {
	case 40:
		b.ByKind[scorePetLevel], b.ByKind[scoreExplore] = 44, 87.5
		b.Kinds = map[string]int{scorePetLevel: 24, scorePet: 1, scoreExplore: 15}
	case 45:
		b.ByKind[scorePetLevel], b.ByKind[scoreExplore] = 51.5, 95
		b.Kinds = map[string]int{scorePetLevel: 29, scorePet: 1, scoreExplore: 18}
	case 50:
		b.Day = "2026-12-19"
		b.ByKind[scorePetLevel], b.ByKind[scoreExplore] = 59, 100
		b.Kinds = map[string]int{scorePetLevel: 2, scoreExplore: 1}
	}
	for _, points := range b.ByKind {
		b.Points += points
	}
	b.Earned = b.Points
}
