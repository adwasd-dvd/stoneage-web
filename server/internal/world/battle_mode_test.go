package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestOriginalBattleOpeningModes(t *testing.T) {
	w, db, g := setup(t)
	dojo := findNPC(t, w, "NPCEnemy", "samdou001.arg")
	boss := findNPC(t, w, "NPCEnemy", "sardon.arg")
	species := petEnemy(t, g, 1)
	for _, tc := range []struct {
		name                 string
		npc                  *entity
		dp                   bool
		wantLeader, wantAlly int
	}{
		{"wild", nil, false, battleModePvE, battleModePvE},
		{"dojo", dojo, false, battleModePvE, battleModePvE},
		{"boss", boss, false, battleModeBoss, battleModeBoss},
		{"DP boss", boss, true, battleModeDP, battleModeBoss},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, client := besideNPC(t, w, db, "leader "+tc.name, dojo)
			m, ally := besideNPC(t, w, db, "follower "+tc.name, dojo)
			id := int(c.ID)
			w.Do(func() {
				leader, member := w.players[id], w.players[int(m.ID)]
				w.joinPartyMain(member, leader)
				enemy := enemyFighter(w, species, 1, battle.EnemySlot(0))
				if tc.dp {
					enemy.DuelPoints = 10
				}
				w.startBattleWith(leader, []*battle.Fighter{enemy}, tc.npc, nil)
			})
			for _, expect := range []struct {
				client *fakeClient
				mode   int
			}{{client, tc.wantLeader}, {ally, tc.wantAlly}} {
				start, _ := find[*proto.BattleStart](expect.client.take())
				if start == nil || start.BattleMode != expect.mode || start.Event != (tc.npc != nil) {
					t.Fatalf("应收到战斗类型 %d 和独立的 NPC 战斗标志：%+v", expect.mode, start)
				}
			}
			w.Do(func() {
				e := w.players[id]
				if e.fight != nil {
					w.endBattle(e.fight.room, 0)
				}
			})
		})
	}
}
