package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestDodoNpcUsesNativeDuelPointSettlement(t *testing.T) {
	w, db, game := setup(t)
	if game.Floors[60067] == nil || game.Battle.Enemies[10476] == nil {
		t.Skip("load game data including the Dodo encounter")
	}
	npc := findNPC(t, w, "NPCEnemy", "dodopupk1-1.arg")
	hero, client := besideNPC(t, w, db, "dodo-dp", npc)
	id := int(hero.ID)
	giveItem(w, id, 1482)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.DP, e.char.Gold = 100, 100, 850
		e.char.EndEvents, e.char.NowEvents = "4,81", "125"
		e.char.Vital, e.char.HP = 2000, -1
		w.Rules.BattleGold = 35
		w.rnd = rand.New(rand.NewPCG(36, 77))
	})
	client.take()
	talkYes(t, w, id, client, npc)
	foes := 0
	w.Do(func() {
		ft := w.players[id].fight
		if ft == nil || ft.room.npc != npc || !ft.b.DuelPointBattle {
			t.Error("the original NPC did not enter a duel-point battle")
			return
		}
		dogs := 0
		for _, enemy := range ft.b.F {
			if enemy == nil || !enemy.Enemy() {
				continue
			}
			foes++
			if enemy.Seed != nil && (enemy.Seed.EnemyID == 10476 || enemy.Seed.EnemyID == 10477) && enemy.DuelPoints == 1 {
				dogs++
			}
		}
		if dogs != 2 {
			t.Errorf("expected both original duel-point dogs, got %d", dogs)
		}
		f := ft.b.F[ft.slot]
		// A strong controlled fighter isolates NPC settlement from character build.
		f.FixAtk, f.FixDef, f.FixQuick = 50000, 50000, 10000
		f.HP, f.MaxHP = 300000, 300000
	})
	if t.Failed() {
		return
	}
	var end *proto.BattleEnd
	var result *proto.DuelResult
	var arriving bool
	for range battle.Slots * 3 {
		target := -1
		w.Do(func() {
			ft := w.players[id].fight
			if ft == nil {
				return
			}
			for _, f := range ft.b.F {
				if f != nil && f.Enemy() && f.Alive() {
					target = f.Slot
					return
				}
			}
		})
		if target < 0 {
			break
		}
		w.BattleCommand(id, "attack", target, -1)
		messages := client.take()
		if end, _ = find[*proto.BattleEnd](messages); end != nil {
			result, _ = find[*proto.DuelResult](messages)
			floor, _ := find[*proto.EnterFloor](messages)
			arriving = floor != nil && floor.Floor == 60068
			break
		}
	}
	if end == nil || end.Result != "win" || end.Exp != 0 || len(end.Items) != 0 ||
		result == nil || result.Delta != foes || result.DP != 100+foes || !arriving {
		t.Fatalf("native NPC result: battle=%+v points=%+v reached next floor=%t foes=%d", end, result, arriving, foes)
	}
	w.Leave(id, client)
	if !w.Flush(3 * time.Second) {
		t.Fatal("Dodo reward save did not finish")
	}
	stored, err := db.GetCharacter(t.Context(), hero.AccountID, hero.ID)
	if err != nil || stored.DP != 100+foes || stored.Gold != 850 || stored.Exp != 0 || stored.Floor != 60068 {
		t.Fatalf("saved NPC result: DP=%d gold=%d XP=%d floor=%d error=%v", stored.DP, stored.Gold, stored.Exp, stored.Floor, err)
	}
}
