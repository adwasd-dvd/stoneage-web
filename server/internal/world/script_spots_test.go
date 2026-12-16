package world

import (
	"encoding/json"
	"io"
	"math/rand/v2"
	"os"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

type spotEnemy struct {
	Name, Template string
	TempNo         int
	Seen, LevelOne int
	Capturable     bool
	CaptureItems   []int
	Drops          map[int]string
}
type spotResult struct {
	Point               [3]int
	Area, Draws         int
	EventNow, EventDone int
	ItemConditions      map[int]string
	Enemies             map[int]*spotEnemy
}

// Sample the same cell and picker as tryHumanStayEncounter, with no quest
// flags or inventory. Absence in a sample is not proof of impossibility.
// Drops are positive table entries at rate 1, not awarded loot.
func sampleSpot(game *data.Game, point [3]int, draws int) spotResult {
	r := spotResult{Point: point, Area: -1, Enemies: map[int]*spotEnemy{}, ItemConditions: map[int]string{}}
	a := game.Battle.AreaAt(point[0], point[1], point[2])
	if a == nil {
		return r
	}
	r.Area, r.Draws, r.EventNow, r.EventDone = a.Index, draws, a.EventNow, a.EventDone
	for _, id := range a.Groups {
		if g := game.Battle.Groups[id]; g != nil {
			for _, item := range []int{g.AppearItem, g.HideItem} {
				if item >= 0 {
					r.ItemConditions[item] = ""
					if def := game.Items[item]; def != nil {
						r.ItemConditions[item] = def.Name
					}
				}
			}
		}
	}
	rng := rand.New(rand.NewPCG(763, uint64(a.Index)))
	for range draws {
		for _, s := range battle.PickEnemies(game.Battle, a, rng, battle.EncounterCharacter{}) {
			e := s.Enemy
			m := r.Enemies[e.ID]
			if m == nil {
				m = &spotEnemy{Name: e.Name, Template: s.Temp.Name, TempNo: e.TempNo, Capturable: e.PetFlag != 0, CaptureItems: captureNeeds[e.TempNo], Drops: map[int]string{}}
				for j, id := range e.Items {
					if def := game.Items[id]; id > 0 && e.ItemProbs[j] > 0 && def != nil {
						m.Drops[id] = def.Name
					}
				}
				r.Enemies[e.ID] = m
			}
			m.Seen++
			if s.Level == 1 {
				m.LevelOne++
			}
		}
	}
	return r
}

// Feed JSONL [floor,x,y] from human replay endpoints. Keep inputs and
// observations outside the repository, as with TestScriptBatch.
func TestScriptSpots(t *testing.T) {
	path := os.Getenv("STONEAGE_SPOTS")
	if path == "" {
		t.Skip("set STONEAGE_SPOTS, STONEAGE_SPOT_RESULTS and both test data paths")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	in, err := os.Open(path)
	must(err)
	defer in.Close()
	game, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	must(err)
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	must(game.ApplyFishingArea(pack))
	must(game.ApplyAngelMissionData(pack))
	must(game.RestoreTearSeaFisher(pack))
	_, err = game.RestoreHighLevelLoot(pack)
	must(err)
	_, err = game.RestoreVerifiedCaptureAreas(pack)
	must(err)
	_, err = game.RestoreGemTrainer(pack)
	must(err)
	_, err = game.RestoreQuestChainSources(pack)
	must(err)
	game.ApplyTrainingEconomy()
	out, err := os.OpenFile(os.Getenv("STONEAGE_SPOT_RESULTS"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	defer func() { must(out.Close()) }()
	dec, enc := json.NewDecoder(in), json.NewEncoder(out)
	for {
		var p []int
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else {
			must(err)
		}
		if len(p) != 3 {
			t.Fatal("expected [floor,x,y]")
		}
		must(enc.Encode(sampleSpot(game, [3]int(p), 8192)))
	}
}

func TestSampleSpot(t *testing.T) {
	a := data.EncountArea{Floor: 2, X1: 3, X2: 4, Y1: 5, Y2: 6, EnemyMax: 1, ZOrder: 1, Groups: []int{1}, GroupProbs: []int{1}}
	top := a
	top.Index, top.ZOrder, top.Groups = 7, 2, []int{2}
	game := &data.Game{Items: map[int]*data.ItemDef{4: {Name: "ore"}, 5: {Name: "zero"}},
		Battle: &data.BattleData{Areas: []data.EncountArea{a, top},
			Groups:  map[int]*data.Group{2: {Enemies: []int{3}, Probs: []int{1}, AppearItem: -1, HideItem: -1}},
			Enemies: map[int]*data.Enemy{3: {ID: 3, TempNo: 6, LvMin: 1, LvMax: 1, CreateMax: 1, PetFlag: 1, Items: [10]int{4, 5, 9}, ItemProbs: [10]int{1, 0, 100}}},
			Temps:   map[int]*data.EnemyTemp{6: {Name: "baby"}}}}
	point := [3]int{2, 4, 6}
	r := sampleSpot(game, point, 3)
	e := r.Enemies[3]
	if r.Area != 7 || e == nil || e.LevelOne != 3 || !e.Capturable || len(e.Drops) != 1 || e.Drops[4] != "ore" {
		t.Fatalf("unexpected sample: %+v, enemy %+v", r, e)
	}
	game.Battle.Groups[2].AppearItem = 4
	if r := sampleSpot(game, point, 3); len(r.Enemies) != 0 || r.ItemConditions[4] != "ore" {
		t.Fatalf("missing item gate: %+v", r)
	}
	if r := sampleSpot(game, [3]int{2, 5, 6}, 3); r.Area != -1 || r.Draws != 0 {
		t.Fatalf("outside area: %+v", r)
	}
}
