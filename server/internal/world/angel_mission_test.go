package world

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestAngelMissionConditionsUseAssignedRoleAndBoundToken(t *testing.T) {
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack and original game data")
	}
	missions, err := data.LoadAngelMissions(filepath.Join(pack, "mission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, game := setup(t)
	h := data.Hometowns[0]
	angel := newChar(t, db, "angel-condition", h.Floor, h.X, h.Y)
	hero := newChar(t, db, "hero-condition", h.Floor, h.X, h.Y)
	other := newChar(t, db, "other-condition", h.Floor, h.X, h.Y)
	for _, c := range []store.Character{angel, hero, other} {
		w.Enter(c, &fakeClient{})
	}
	offer, err := db.OfferAngelMission(t.Context(), store.AngelMission{
		AngelID: angel.ID, HeroID: hero.ID, Mission: 2, Deadline: 1200,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AcceptAngelMission(t.Context(), offer.ID, angel.ID, 1000, 2000, "[]"); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		localGame := *game
		localGame.AngelMissions = missions
		w.game = &localGame
		now := w.now
		w.now = func() time.Time { return time.Unix(1600, 0) }
		defer func() { w.now = now }()
		a, b, unrelated := w.players[int(angel.ID)], w.players[int(hero.ID)], w.players[int(other.ID)]
		slot := data.EquipSlots
		a.inv[slot] = &Item{ID: angelTokenID, AngelMissionID: offer.ID}
		b.inv[slot] = &Item{ID: heroTokenID}
		if !w.passCheck(a, "ANGEL_I_NOW=2") || !w.passCheck(b, "HERO_NOW=2") ||
			w.passCheck(a, "HERO_NOW=2") || w.passCheck(b, "HERO_I_NOW=2") {
			t.Error("conditions did not distinguish roles and unbound tokens")
		}
		b.inv[slot].AngelMissionID = offer.ID
		unrelated.inv[slot] = &Item{ID: heroTokenID, AngelMissionID: offer.ID}
		if !w.passCheck(b, "HERO_I_NOW=2") || w.passCheck(unrelated, "HERO_I_NOW=2") ||
			w.passCheck(b, "HERO_I_NOW=1") || w.passCheck(b, "HERO_I_OVER=2") {
			t.Error("bound token did not enforce role, mission and active state")
		}
		b.inv[0], b.inv[slot] = b.inv[slot], nil
		if w.passCheck(b, "HERO_I_NOW=2") {
			t.Error("original condition checks bag slots only")
		}
		b.inv[slot], b.inv[0] = b.inv[0], nil
		w.now = func() time.Time { return time.Unix(2000, 0) }
		if w.passCheck(b, "HERO_I_NOW=2") || !w.passCheck(b, "HERO_I_OUT=2") {
			t.Error("deadline did not switch NPC checks to the expired branch")
		}
	})
}
