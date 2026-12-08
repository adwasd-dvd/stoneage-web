package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// A rescuer enters after the first knockout. They cannot receive its loot
// but can earn the next drop by finishing the next enemy.
func TestBattleDropsFollowAttacksAcrossNativeRescue(t *testing.T) {
	w, db, _ := setup(t)
	leader := newChar(t, db, "rescue-hunter", 1000, 47, 82)
	client := &fakeClient{}
	w.Enter(leader, client)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(45, 19))
		w.Rules.ShareExp = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.players[int(leader.ID)]
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Str, p.char.Dex = 140, 200, 160
		peer := w.placeAIActor(p, e.floor, e.x+1, e.y)
		e.char.Level, e.char.Str, e.char.Dex, e.char.HP = 140, 200, 160, -1
		peer.pets.Battle = -1
		first := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 10, MaxHP: 1000, Level: 1, Drops: []int{2890}}
		second := &battle.Fighter{Slot: battle.EnemySlot(1), HP: 650, MaxHP: 1000, Level: 1, Drops: []int{1234}}
		w.startBattleWith(e, []*battle.Fighter{first, second}, nil, nil)
		room := e.fight.room
		room.b.Surprised = -1
		if !w.setBattleHelp(e, true) || !w.answerResidentHelpCall(peer) {
			t.Error("resident did not join the real rescue path")
			return
		}
		e.fight.cmd = &battle.Command{Kind: battle.Attack, Target: first.Slot}
		w.resolveTurn(room)
		if first.HP != 0 || !second.Alive() || peer.fight == nil || peer.fight.rescuePending {
			turn, _ := find[*proto.BattleTurn](client.take())
			t.Errorf("first round did not defeat just the first target or activate rescue: first=%d second=%d peer=%t events=%+v", first.HP, second.HP, peer.fight != nil, turn)
			return
		}
		for range 10 {
			if e.fight == nil || peer.fight == nil {
				break
			}
			e.fight.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
			peer.fight.cmd = &battle.Command{Kind: battle.Attack, Target: second.Slot}
			w.resolveTurn(room)
		}
		if e.fight != nil || peer.fight != nil || w.countItem(e, 2890) != 1 || w.countItem(peer, 2890) != 0 ||
			w.countItem(e, 1234) != 0 || w.countItem(peer, 1234) != 1 {
			t.Errorf("loot was not awarded once per attack: hunter fangs/meat %d/%d, rescuer %d/%d",
				w.countItem(e, 2890), w.countItem(e, 1234), w.countItem(peer, 2890), w.countItem(peer, 1234))
		}
	})
	// The world queues both character and resident saves. An individual
	// SQLite write may use up to five seconds under contention.
	if !w.Flush(10 * time.Second) {
		t.Fatal("battle reward save queue did not drain")
	}
	if n := w.Panics(); n != 0 {
		t.Fatalf("world panicked %d times while resolving battle rewards", n)
	}
	characters, err := db.ListCharacters(t.Context(), leader.AccountID)
	if err != nil || len(characters) != 1 || characters[0].ID != leader.ID ||
		!storedOneBattleFang(characters[0]) {
		t.Fatalf("hunter's native fang was not persisted: %v", err)
	}
}

func storedOneBattleFang(c store.Character) bool {
	inv := parseInventory(c.Items)
	count := 0
	for _, item := range inv {
		if item != nil && item.ID == 2890 {
			count += item.count()
		}
	}
	return count == 1
}

func TestAssignedBattleLootIsDiscardedWhenWinnerCannotReceiveIt(t *testing.T) {
	w, db, g := setup(t)
	const drop = 2890
	for _, tc := range []struct {
		name                string
		down, escaped, full bool
		wantDrops           int
		wantResult          string
	}{
		{name: "available", wantDrops: 1, wantResult: "win"},
		{name: "full", full: true, wantResult: "win"},
		{name: "down", down: true, wantResult: "win"},
		{name: "escaped", escaped: true, wantResult: "escape"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, client := petOwner(t, w, db, "loot"+tc.name, 20, 80)
			peer, peerClient := petOwner(t, w, db, "ally"+tc.name, 20, 80)
			var result string
			w.Do(func() {
				a, b := w.players[int(owner.ID)], w.players[int(peer.ID)]
				w.joinPartyMain(b, a)
				if tc.full {
					for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
						a.inv[slot] = w.newItem(g.Items[1234])
					}
				}
				enemy := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 1, MaxHP: 1}
				w.startBattleWith(a, []*battle.Fighter{enemy}, nil, func(outcome string, _ []*entity) {
					result = outcome
				})
				// The owner earned exactly one drop before the final round.
				fighter := a.fight.b.F[a.fight.slot]
				fighter.Loot = []int{drop}
				enemy.HP = 0
				if tc.down {
					fighter.HP = 0
				}
				fighter.Escaped = tc.escaped
				w.endBattle(a.fight.room, 0)
				if ownerGot, peerGot := w.countItem(a, drop), w.countItem(b, drop); ownerGot != tc.wantDrops || peerGot != 0 {
					t.Errorf("allocated loot went to owner/ally %d/%d, want %d/0", ownerGot, peerGot, tc.wantDrops)
				}
			})
			end, _ := find[*proto.BattleEnd](client.take())
			peerEnd, _ := find[*proto.BattleEnd](peerClient.take())
			if end == nil || end.Result != tc.wantResult || len(end.Items) != tc.wantDrops ||
				peerEnd == nil || len(peerEnd.Items) != 0 || result != tc.wantResult {
				t.Fatalf("unexpected result or loot: owner=%+v ally=%+v callback=%q", end, peerEnd, result)
			}
		})
	}
}
