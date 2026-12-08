package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPvEDuelPointResultUsesNativeBattleSettlement(t *testing.T) {
	for _, tc := range []struct {
		name         string
		wantResult   string
		endDP, delta int
		escape, down bool
	}{
		{name: "victory after pet defeat", wantResult: "win", endDP: 112, delta: 12},
		{name: "escaped before receiving points", wantResult: "escape", endDP: 100, escape: true},
		{name: "defeated by an enemy", wantResult: "lose", endDP: 90, delta: -10, down: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			h := data.Hometowns[0]
			char := newChar(t, db, "fighter", h.Floor, h.X, h.Y)
			cl := &fakeClient{}
			w.Enter(char, cl)
			cl.take()
			var callback string
			w.Do(func() {
				e := w.players[int(char.ID)]
				e.char.HP, e.char.DP, e.char.Gold = -1, 100, 850
				e.fs |= fsDuel
				e.pets.Battle = 0
				e.pets.Pets[0] = &Pet{Name: "战宠", HP: 20, Level: 1, Vital: 500, VariableAI: 10000}
				w.Rules.BattleGold = 50
				enemy := *petEnemy(t, g, 1)
				enemy.DuelPoint = 120
				foe := battle.NewEnemy(battle.EnemySpec{Enemy: &enemy, Temp: g.Battle.Temps[enemy.TempNo], Level: 1},
					battle.EnemySlot(0), g.Battle.Skills, w.rnd)
				foe.Exp = 300
				w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(result string, _ []*entity) { callback = result })
				ft := e.fight
				p := ft.b.F[ft.slot]
				switch {
				case tc.down:
					p.HP, p.KilledBy = 0, foe.Slot
				case tc.escape:
					p.Escaped, ft.b.F[5].Escaped = true, true
					p.DuelDelta = 12
				default:
					foe.HP, foe.KilledBy = 0, 5
				}
				w.resolveTurn(ft.room)
				if e.char.DP != tc.endDP || e.char.Gold != 850 || e.pets.Pets[0].Exp != 0 || e.fs&fsDuel == 0 {
					t.Errorf("DP=%d, gold=%d, pet XP=%d, duel option=%t", e.char.DP, e.char.Gold,
						e.pets.Pets[0].Exp, e.fs&fsDuel != 0)
				}
			})
			msgs := cl.take()
			end, _ := find[*proto.BattleEnd](msgs)
			if end == nil || end.Result != tc.wantResult || end.Exp != 0 || len(end.Items) != 0 || callback != tc.wantResult {
				t.Fatalf("battle end=%+v, callback=%q", end, callback)
			}
			result, ok := find[*proto.DuelResult](msgs)
			if tc.escape && ok || !tc.escape && (!ok || result.Delta != tc.delta || result.DP != tc.endDP) {
				t.Fatalf("duel point result = %+v", result)
			}
			flushSaves(w)
			row, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
			if err != nil || row.DP != tc.endDP {
				t.Fatalf("stored DP = %d, want %d, err = %v", row.DP, tc.endDP, err)
			}
		})
	}
}
