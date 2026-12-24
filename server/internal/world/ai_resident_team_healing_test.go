package world

import (
	"testing"

	"sa/server/internal/battle"
)

func TestResidentBattleAidUsesUncoveredAllyDeficit(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 4); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		var team []*entity
		for i := range 4 {
			p := w.aiActors.profiles[aiCompanionProfiles+i]
			p.char.Level, p.char.HP = 120, -1
			e := w.placeAIActor(p, 1000, 47+i, 82)
			e.pets.Battle = -1
			e.inv = &inventory{}
			for _, id := range []int{1500, 1506} {
				w.addItem(e.inv, w.newItem(w.game.Items[id]))
			}
			team = append(team, e)
		}
		first, critical, second, light := team[0], team[1], team[2], team[3]
		for _, ally := range team[1:] {
			w.joinPartyMain(ally, first)
		}
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 1, HP: 100, MaxHP: 100}
		w.startBattleWith(first, []*battle.Fighter{foe}, nil, nil)
		room := first.fight.room
		room.b.Surprised = -1
		criticalFighter, lightFighter := room.b.F[critical.fight.slot], room.b.F[light.fight.slot]
		criticalFighter.HP, criticalFighter.MaxHP, criticalFighter.MP = 130, 860, criticalFighter.MaxMP
		lightFighter.HP, lightFighter.MaxHP = 80, 180
		criticalSelf := w.residentBattleRecovery(critical, criticalFighter)
		if criticalSelf == nil || w.itemDef(critical.inv[criticalSelf.ItemSlot]).ID != 1506 {
			t.Error("the critical resident should be able to heal themselves if nobody has committed aid")
			return
		}

		aid := w.residentBattleAssist(first, nil)
		if aid == nil || aid.Target != criticalFighter.Slot || w.itemDef(first.inv[aid.ItemSlot]).ID != 1506 {
			t.Errorf("healthy helper should use the 800-point remedy on a large allied deficit: %+v", aid)
			return
		}
		first.fight.cmd = aid
		if repeated := w.residentBattleRecovery(critical, criticalFighter); repeated != nil {
			t.Errorf("an ally already receiving a strong heal should preserve their own remedy: %+v", repeated)
		}
		aid = w.residentBattleAssist(second, nil)
		if aid == nil || aid.Target != lightFighter.Slot || w.itemDef(second.inv[aid.ItemSlot]).ID != 1500 {
			t.Errorf("next helper should use the smaller remedy on the next uncovered ally: %+v", aid)
			return
		}
		second.fight.cmd = aid
		critical.fight.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
		light.fight.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
		w.resolveTurn(room)
		if criticalFighter.HP < 800 || lightFighter.HP < 160 || w.countItem(first, 1506) != 0 ||
			w.countItem(first, 1500) != 1 || w.countItem(second, 1500) != 0 || w.countItem(second, 1506) != 1 {
			t.Errorf("native turn should heal both allies and consume only the chosen remedies: HP=%d/%d", criticalFighter.HP, lightFighter.HP)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("resident battle aid triggered a world panic")
	}
}
