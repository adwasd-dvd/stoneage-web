package world

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestArrivalTargetCatalog(t *testing.T) {
	var pets, materials, pairs int
	for id, target := range arrivalTargets {
		if id == "" || target.floor <= 0 || target.x < 0 || target.y < 0 {
			t.Errorf("invalid arrival route %q: %+v", id, target)
		}
		switch {
		case target.pet != "" && target.item == 0 && target.secondItem == 0:
			pets++
		case target.pet == "" && target.item > 0 && target.secondItem >= 0 && target.item != target.secondItem:
			materials++
			if target.secondItem > 0 {
				pairs++
			}
		default:
			t.Errorf("invalid objective for %s: %+v", id, target)
		}
	}
	if pets != 81 || materials != 29 || pairs != 2 {
		t.Fatalf("catalog has %d capture, %d material and %d paired goals", pets, materials, pairs)
	}
	// Two distinct objectives intentionally share a tile.
	for id, item := range map[string]int{"s2-1407b3e16c6e": 1575, "s2-a242bb33ab36": 11899} {
		if got := arrivalTargets[id]; got != (arrivalTarget{floor: 300, x: 155, y: 229, item: item}) {
			t.Errorf("wrong shared destination objective for %s: %+v", id, got)
		}
	}
}

func TestArrivalTargetEncounters(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("requires game and reference data")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Match TestScriptSpots' data overlay and deterministic draw sequence.
	game, err := data.Load(base)
	must(err)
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
	for id, target := range arrivalTargets {
		spot := sampleSpot(game, [3]int{target.floor, target.x, target.y}, 8192)
		pet, first, second := false, false, false
		for _, e := range spot.Enemies {
			pet = pet || (e.Template == target.pet && e.LevelOne > 0 && e.Capturable && len(e.CaptureItems) == 0)
			first = first || e.Drops[target.item] != ""
			second = second || e.Drops[target.secondItem] != ""
		}
		if target.pet != "" {
			if !pet {
				t.Errorf("%s: no capturable level-one %s at endpoint", id, target.pet)
			}
		} else if !first || target.secondItem != 0 && !second {
			t.Errorf("%s: missing encounter drop for %+v", id, target)
		}
	}
}
