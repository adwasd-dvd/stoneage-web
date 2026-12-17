package world

import (
	"math/rand/v2"
	"slices"
	"testing"

	"sa/server/internal/battle"
)

func TestOrdinaryWildCatch(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(1, 1))
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		a := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(a, fishingOutskirts, 118, 663)
		if e == nil {
			t.Error("could not place resident")
			return
		}
		e.char.Charm, e.char.Gold, e.char.Luck = 100, 0, 5
		before := e.pets.freeCount()
		area := g.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("missing fishing village encounter area")
			return
		}
		// Pick a native encounter with a level-one 乌力. Keep its rolled stats
		// and let the resident choose both turns, including the weakening hit.
		w.rnd = rand.New(rand.NewPCG(37, 11))
		w.startBattle(e, area)
		ft := e.fight
		if ft == nil {
			t.Error("missing encounter")
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Attack {
			t.Errorf("opening command %+v", ft.cmd)
			return
		}
		full := make(map[*battle.Fighter]bool)
		for _, f := range ft.b.F {
			if f.Alive() && f.Enemy() && f.HP == f.MaxHP {
				full[f] = true
			}
		}
		w.resolveTurn(ft.room)
		if e.fight != ft {
			t.Error("battle ended before capture")
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("expected capture and guard, got %+v and %+v", ft.cmd, ft.petCmd)
			return
		}
		target := ft.b.F[ft.cmd.Target]
		if !full[target] || !target.Alive() || target.HP >= target.MaxHP || target.Seed == nil || target.Seed.TempNo != 1 || target.Level != 1 {
			t.Error("expected a wounded level-one 乌力 from the opening group")
			return
		}
		w.resolveTurn(ft.room)
		p := a.resident.freshCapture
		if !target.Captured || e.fight != nil || e.pets.freeCount() != before-1 || p == nil || !slices.Contains(e.pets.Pets[:], p) || p.TempNo != target.Seed.TempNo || p.GetLevel != 1 || p.Owner != e.char.ID {
			t.Errorf("captured=%t battle active=%t free slots=%d fresh=%t", target.Captured, e.fight != nil, e.pets.freeCount(), p != nil)
		}
	})
}
