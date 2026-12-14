package world

import (
	"maps"
	"testing"

	"sa/server/internal/data"
)

func TestLegacyBlueDogSprite(t *testing.T) {
	tmpl := &data.EnemyTemp{TempNo: 1421, Image: 104104}
	w := &World{game: &data.Game{Battle: &data.BattleData{Temps: map[int]*data.EnemyTemp{1421: tmpl}}}}
	bag := parsePets(`{"pets":[{"temp":1421,"sprite":104104,"name":"拉鲁拉哥","free":"旧伙伴"}],"ride":-1,"battle":-1}`)
	before := bag.String()
	old := bag.Pets[0]
	if w.petSprite(old) != 104104 {
		t.Error("unmodified template")
	}
	tmpl.Image = 104052
	if w.petSprite(old) != 104052 || bag.String() != before {
		t.Error("expected display-only correction")
	}
	for _, p := range []Pet{{TempNo: 1420, Sprite: 104104}, {TempNo: 1421, Sprite: 104124}, {TempNo: 1421, Sprite: 104052}} {
		if w.petSprite(&p) != p.Sprite {
			t.Errorf("changed unrelated pet %d/%d", p.TempNo, p.Sprite)
		}
	}
}

func TestLegacyBlueDogRide(t *testing.T) {
	w, db, g := setup(t)
	c, _ := petOwner(t, w, db, "old dog", 80, 100)
	w.Do(func() {
		clone := *g
		battle := *g.Battle
		battle.Temps = maps.Clone(battle.Temps)
		battle.Temps[1421] = &data.EnemyTemp{TempNo: 1421, Image: 104052}
		clone.Battle = &battle
		clone.Ride = &data.Ride{RidePets: []int{104052}, PetList: make([]int, 23), NewRideNo: [][]int{make([]int, 23)}}
		clone.Ride.PetList[22] = 104052
		clone.Ride.NewRideNo[0][22] = 104053
		w.game = &clone
		e := w.players[int(c.ID)]
		e.pets = parsePets(`{"pets":[{"temp":1421,"sprite":104104,"name":"拉鲁拉哥","lv":1,"hp":1}],"ride":-1,"battle":-1}`)
		if w.petInfo(e, 0).Sprite != 104052 || w.requestPetRide(e, 0) {
			t.Error("old pet must display normally without granting a licence")
		}
		e.pets.Licence[0] = 1 << 22
		if !w.petInfo(e, 0).Rideable || !w.requestPetRide(e, 0) || w.rideSprite(e) != 104053 {
			t.Error("legacy blue dog must use the licensed rider art")
		}
		if parsePets(e.pets.String()).Pets[0].Sprite != 104104 {
			t.Error("changed saved sprite")
		}
	})
}

func TestLegacyBlueDogFamilyDisplay(t *testing.T) {
	temps := map[int]*data.EnemyTemp{1421: {TempNo: 1421, Image: 104052}}
	w := &World{game: &data.Game{Battle: &data.BattleData{Temps: temps}}}
	const raw = "104104 42 51 8"
	fm := &family{PetAttr: raw}
	if w.familyGuardDisplay(fm) != "104052 42 51 8" || fm.PetAttr != raw {
		t.Error("family snapshot must only be converted on display")
	}
	temps[122] = &data.EnemyTemp{TempNo: 122, Image: 104104}
	if w.familyGuardDisplay(fm) != raw {
		t.Error("ambiguous sprite")
	}
	delete(temps, 122)
	temps[1421].Image = 104104
	if w.familyGuardDisplay(fm) != raw {
		t.Error("old data set")
	}
}
