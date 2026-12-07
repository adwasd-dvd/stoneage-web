package world

import (
	"maps"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestBattleGoldSettlement(t *testing.T) {
	for _, tc := range []struct {
		name       string
		reward     int
		trans      int
		before     int
		want       int
		pvp        bool
		duelPoints bool
		escaped    bool
		knockedOut bool
	}{
		{name: "win without XP and with battle pet", reward: 35, before: 900, want: 935},
		{name: "purse cap", reward: 35, trans: 2, before: 4_999_990, want: 5_000_000},
		{name: "disabled", before: 900, want: 900},
		{name: "escaped", reward: 35, before: 900, want: 900, escaped: true},
		{name: "knocked out", reward: 35, before: 900, want: 900, knockedOut: true},
		{name: "PvP", reward: 35, before: 900, want: 900, pvp: true},
		{name: "duel points enemy", reward: 35, before: 900, want: 900, duelPoints: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, _ := setup(t)
			h := data.Hometowns[0]
			char := newChar(t, db, "fighter", h.Floor, h.X, h.Y)
			cl := &fakeClient{}
			w.Enter(char, cl)
			cl.take()
			w.Do(func() {
				w.Rules.BattleGold = tc.reward
				e := w.players[int(char.ID)]
				e.char.Gold, e.char.Trans, e.char.HP = tc.before, tc.trans, -1
				e.pets.Battle = 0
				e.pets.Pets[0] = &Pet{Name: "战宠", HP: 20, Level: 1, Vital: 500, VariableAI: 10000}
				foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 1, HP: 10, MaxHP: 10}
				if tc.duelPoints {
					game, bd := *w.game, *w.game.Battle
					bd.Enemies = maps.Clone(bd.Enemies)
					const enemyID = -2
					bd.Enemies[enemyID] = &data.Enemy{ID: enemyID, DuelPoint: 1}
					game.Battle, w.game = &bd, &game
					foe.Seed = &battle.PetSeed{EnemyID: enemyID}
				}
				w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
				room := e.fight.room
				room.pvp = tc.pvp
				if f := room.b.F[0]; tc.knockedOut {
					f.HP = 0
				} else if tc.escaped {
					f.Escaped = true
					room.b.F[5].Escaped = true
				} else {
					foe.HP = 0
				}
				w.resolveTurn(room)
				if e.fight != nil || e.char.Gold != tc.want {
					t.Errorf("battle finished = %t, stone coins = %d, want %d", e.fight == nil, e.char.Gold, tc.want)
				}
			})
			if tc.before != tc.want {
				inv, ok := find[*proto.Inventory](cl.take())
				if !ok || inv.Gold != tc.want {
					t.Errorf("inventory should receive the new balance: %+v", inv)
				}
			}
			flushSaves(w)
			row, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
			if err != nil || row.Gold != tc.want {
				t.Errorf("stored stone coins = %d, want %d, err = %v", row.Gold, tc.want, err)
			}
		})
	}
}
