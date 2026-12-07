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

func TestMixedPartySharesDefaultComboTarget(t *testing.T) {
	w, db, _ := setup(t)
	leader, leaderClient := petOwner(t, w, db, "comboleader", 20, 80)
	peer, peerClient := petOwner(t, w, db, "combopeer", 20, 80)
	const front, back = 15, 10
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e, other := w.players[int(leader.ID)], w.players[int(peer.ID)]
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], e.floor, e.x, e.y)
		w.joinPartyMain(other, e)
		w.joinPartyMain(resident, e)
		w.startBattleWith(e, []*battle.Fighter{
			{Slot: back, Name: "后排", HP: 10, MaxHP: 100, Tactics: "gu:1"},
			{Slot: front, Name: "前排", HP: 70, MaxHP: 100, Tactics: "gu:1"},
		}, nil, func(string, []*entity) {})
		if resident.fight == nil || e.fight == nil {
			t.Error("mixed team did not enter one battle")
			return
		}
		w.aiBattleCommands(resident)
		if command := resident.fight.cmd; command == nil || command.Kind != battle.Attack || command.Target != front {
			t.Errorf("resident did not use shared front-row target: %+v", command)
		}
	})
	for _, client := range []*fakeClient{leaderClient, peerClient} {
		start, ok := find[*proto.BattleStart](client.take())
		if !ok || len(start.Fighters) < 2 || start.Fighters[len(start.Fighters)-2].Slot != back ||
			start.Fighters[len(start.Fighters)-1].Slot != front {
			t.Fatalf("each real player must receive the same enemy list: %+v", start)
		}
	}
	w.BattleCommand(int(leader.ID), "attack", back, -1)
	w.Do(func() {
		leaderFight := w.players[int(leader.ID)].fight
		if leaderFight.cmd == nil || leaderFight.cmd.Target != back {
			t.Error("the server rewrote an explicit player target")
		}
		for _, member := range leaderFight.room.members {
			member.fight.cmd = &battle.Command{Kind: battle.Guard}
			if member.fight.pet >= 0 {
				member.fight.petCmd = &battle.Command{Kind: battle.Guard}
			}
		}
		player, foe := leaderFight.b.F[leaderFight.slot], leaderFight.b.F[front]
		player.FixAtk, player.FixQuick, foe.HP = 2000, 2000, 1
		leaderFight.cmd = &battle.Command{Kind: battle.Attack, Target: front}
		w.resolveTurn(leaderFight.room)
		if next := leaderFight.b.AutoAttackTarget(0); next != back {
			t.Errorf("shared order did not advance to the surviving foe: %d", next)
		}
	})
	for _, client := range []*fakeClient{leaderClient, peerClient} {
		turn, ok := find[*proto.BattleTurn](client.take())
		if !ok {
			t.Fatal("each real player must receive the resolved round")
		}
		seen := false
		for _, event := range turn.Events {
			seen = seen || event.Target == front && event.Dead
		}
		if !seen {
			t.Fatalf("a front-row knockout must update each real player's enemy list: %+v", turn)
		}
	}
}
