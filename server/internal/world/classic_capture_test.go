package world

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
)

// Unlike the multi-pet fixture this follows the consumption of the only
// bait through a capture. Select the encounter from the real group table;
// travel and weakening the target are outside this test.
func TestClassicTigerBaitAndDelivery(t *testing.T) {
	replayTiger(t, "")
}

func TestMarlonWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"marlon-house": 3412, "marlon-exit": 3400, marlonVillage: 3400, "marlon-field": 200, "marlon-return": 3412}, false, 200*time.Millisecond)
	replayTiger(t, path)
}

func replayTiger(t *testing.T, path string) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/kikukuev")
	c, cl := besideNPC(t, w, db, "tigercatch", n)
	id := int(c.ID)
	areaIndex := -1
	for i, a := range g.Battle.Areas {
		if a.Index == 143 && a.Floor == 200 {
			areaIndex = i
			break
		}
	}
	if areaIndex < 0 {
		t.Fatal("missing field 200 encounter 143")
	}
	area := g.Battle.Areas[areaIndex]
	exChar(w, id, func(p *entity) {
		p.char.Level = 95
		p.char.Charm = 100
		w.rnd = rand.New(rand.NewPCG(1275, 2))
		if w.residentAreaOffersCapture(p, area, 524, false) {
			t.Error("resident sees tiger without bait")
		}
	})
	var gold int
	if path != "" {
		exChar(w, id, func(p *entity) {
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Error(err)
			}
			w.Rules.EncounterRate = 0
			w.placeOnFloor(p, 3400, 60, 50, 0)
			gold = p.char.Gold
		})
		classicWalkReplay(t, w, id, gold)("marlon-house", 3412, 14, 15)
	}
	request, _ := exTalk(w, cl, id, n)
	if request == nil {
		t.Fatal("no bait request")
	}
	exFinish(w, cl, id, n, request)
	if exCount(w, id, 2456) != 1 {
		t.Fatal("expected one bait")
	}
	if path != "" {
		walk := classicWalkReplay(t, w, id, gold)
		walk("marlon-exit", 3400, 59, 72)
		walk(marlonVillage, 3400, 58, 49)
		walk("marlon-field", 200, 298, 928)
		exChar(w, id, func(p *entity) {
			if a := g.Battle.AreaAt(p.floor, p.x, p.y); a == nil || a.Index != 143 {
				t.Error("wrong tiger area")
			} else {
				area = *a
			}
		})
	}
	slot := battle.EnemySlot(0)
	ready := false
	exChar(w, id, func(p *entity) {
		if !w.residentAreaOffersCapture(p, area, 524, false) {
			t.Error("resident cannot locate tiger with bait")
		}
		for i := 0; i < 500; i++ {
			enemies := battle.PickEnemies(g.Battle, &area, w.rnd, w.encounterCharacter(p))
			if len(enemies) != 1 || enemies[0].Enemy.TempNo != 524 {
				continue
			}
			target := battle.NewEnemy(enemies[0], slot, g.Battle.Skills, w.rnd)
			target.HP = 1
			target.Tactics = "gu:1"
			w.startBattleWith(p, []*battle.Fighter{target}, nil, nil)
			ready = p.fight != nil
			return
		}
	})
	if !ready {
		t.Fatal("no native tiger encounter")
	}
	for turn := 0; turn < 20; turn++ {
		w.BattleCommand(id, "capture", slot, -1)
		var done bool
		exChar(w, id, func(p *entity) { done = p.fight == nil })
		if done {
			break
		}
	}
	exChar(w, id, func(p *entity) {
		pet := p.pets.Pets[0]
		if p.fight != nil || pet == nil || pet.TempNo != 524 || pet.Level != 15 || w.countItem(p, 2456) != 0 || w.residentAreaOffersCapture(p, area, 524, false) {
			t.Error("capture did not consume bait and close opportunity")
		}
	})
	if t.Failed() {
		return
	}
	if path != "" {
		classicWalkReplay(t, w, id, gold)("marlon-return", 3412, 14, 15)
	}
	w.PetRename(id, 0, "加特力奴")
	cl.take()
	offer, _ := exTalk(w, cl, id, n)
	if offer == nil || !strings.Contains(offer.Text, "第1栏  加特力奴  Lv15") {
		t.Fatalf("bad named offer: %+v", offer)
	}
	exFinish(w, cl, id, n, offer)
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	exChar(w, id, func(p *entity) {
		var grapes int
		for i := 2451; i <= 2454; i++ {
			grapes += w.countItem(p, i)
		}
		if grapes != 1 || w.countItem(p, 2455) != 0 || w.countItem(p, 2456) != 0 || p.pets.freeCount() != PetSlots {
			t.Error("expected one grape and no pet, mushroom or bait on reload")
		}
	})
}
