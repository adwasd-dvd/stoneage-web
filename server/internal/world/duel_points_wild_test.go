package world

import (
	"maps"
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestWalkingEncounterUsesConfiguredDuelPointEnemy(t *testing.T) {
	w, db, game := setup(t)
	const floorID, enemyID, groupID = 100, 10476, 999001
	floor, enemy := game.Floors[floorID], game.Battle.Enemies[enemyID]
	if floor == nil || enemy == nil || enemy.DuelPoint != 1 {
		t.Skip("load the original Saianas floor and positive-DP Dodo enemy")
	}
	var x, y, dir, areaIndex int
	found := false
	for row := 20; row < floor.H && !found; row++ {
		for col := 20; col < floor.W; col++ {
			if !game.Tiles.Walkable(floor, col, row) {
				continue
			}
			step, ok := walkableStep(game, floor, col, row)
			if !ok {
				continue
			}
			nx, ny := col+MOVE[step][0], row+MOVE[step][1]
			area := game.Battle.AreaAt(floorID, nx, ny)
			if area == nil || area.ProbMin <= 0 || area.EventNow != 0 {
				continue
			}
			x, y, dir, areaIndex, found = col, row, step, area.Index, true
			break
		}
	}
	if !found {
		t.Fatal("no walkable wild encounter tile in the original map")
	}
	// Isolate the encounter references. The production map has no positive-DP group.
	localGame, book := *game, *game.Battle
	book.Areas = slices.Clone(book.Areas)
	book.Groups = maps.Clone(book.Groups)
	book.Groups[groupID] = &data.Group{ID: groupID, Enemies: []int{enemyID}, Probs: []int{1}, AppearItem: -1, HideItem: -1}
	for i := range book.Areas {
		if book.Areas[i].Index == areaIndex {
			book.Areas[i].Groups, book.Areas[i].GroupProbs = []int{groupID}, []int{1}
			book.Areas[i].EnemyMax = 1
			break
		}
	}
	localGame.Battle = &book
	hero := newChar(t, db, "wild-dp", floorID, x, y)
	hero.Level, hero.Vital, hero.DP, hero.Gold = 100, 2000, 100, 850
	hero.HP = -1
	id := int(hero.ID)
	client := &fakeClient{}
	w.Do(func() {
		w.game = &localGame
		w.Rules.EncounterRate, w.Rules.BattleGold = 1000, 35
	})
	w.Enter(hero, client)
	client.take()
	w.Move(id, x, y, dir)
	if start, ok := find[*proto.BattleStart](client.take()); !ok || start.Event || start.Pvp {
		t.Fatalf("walking should start a wild battle: %+v", start)
	}
	var target int
	w.Do(func() {
		e := w.players[id]
		ft := e.fight
		if ft == nil || !ft.b.DuelPointBattle || ft.room.npc != nil ||
			ft.room.practiceArea == nil || ft.room.practiceArea.Index != areaIndex {
			t.Error("native wild move did not select the configured DP group")
			return
		}
		target = -1
		for _, f := range ft.b.F {
			if f != nil && f.Enemy() && f.Seed != nil && f.Seed.EnemyID == enemyID {
				target = f.Slot
				break
			}
		}
		if target < 0 {
			t.Error("original duel-point dog did not enter the field")
			return
		}
		player := ft.b.F[ft.slot]
		player.FixAtk, player.FixDef, player.FixQuick = 50000, 50000, 10000
	})
	if t.Failed() {
		return
	}
	for range 6 {
		w.BattleCommand(id, "attack", target, -1)
		messages := client.take()
		end, exited := find[*proto.BattleEnd](messages)
		if !exited {
			continue
		}
		points, _ := find[*proto.DuelResult](messages)
		if end.Result != "win" || end.Exp != 0 || len(end.Items) != 0 || points == nil || points.DP != 101 || points.Delta != 1 {
			t.Fatalf("wild battle=%+v duel result=%+v", end, points)
		}
		w.Leave(id, client)
		if !w.Flush(3 * time.Second) {
			t.Fatal("wild duel result did not save")
		}
		row, err := db.GetCharacter(t.Context(), hero.AccountID, hero.ID)
		if err != nil || row.DP != 101 || row.Gold != 850 || row.Exp != 0 || row.Floor != floorID {
			t.Fatalf("saved DP=%d gold=%d XP=%d floor=%d err=%v", row.DP, row.Gold, row.Exp, row.Floor, err)
		}
		return
	}
	t.Fatal("wild duel battle did not settle")
}
