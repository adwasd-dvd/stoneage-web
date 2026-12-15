package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"testing"
)

func TestPetDrainAtCommandTime(t *testing.T) {
	w, db, g := setup(t)
	c, _ := petOwner(t, w, db, "drain", 80, 100)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = ps
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 2000, MaxHP: 2000, Tactics: "gu:1"}}, nil, nil)
	})
	for _, tc := range []struct {
		id, hp, maxHP int
		name          string
		allow         bool
	}{
		{623, 51, 100, "浴血狂袭", false}, {623, 50, 100, "浴血狂袭", true},
		{706, 51, 101, "浴血狂袭", false}, {706, 50, 101, "浴血狂袭", true},
		{623, 99, 100, "其他技能", true},
	} {
		sk := &data.Skill{ID: tc.id, Name: tc.name, Func: "PETSKILL_DamageToHp2", Field: 1, Target: 6}
		w.Do(func() {
			ft := w.players[id].fight
			ft.petCmd = nil
			f := ft.b.F[ft.slot+5]
			f.HP, f.MaxHP, f.Skills[1] = tc.hp, tc.maxHP, sk
		})
		w.BattlePetCommand(id, 1, 10)
		w.Do(func() {
			cmd := w.players[id].fight.petCmd
			if cmd == nil || tc.allow && (cmd.Skill != sk || cmd.Kind != battle.Attack || cmd.Target != 10) || !tc.allow && (cmd.Skill != nil || cmd.Kind != battle.None) {
				t.Errorf("%+v command %+v", tc, cmd)
			}
		})
	}
}
