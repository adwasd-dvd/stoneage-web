package world

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestAIActorCompanionLifecycle(t *testing.T) {
	w, db, g := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "airecruit", h.Floor, h.X, h.Y)
	c.Level = 5
	player := &fakeClient{}
	w.Enter(c, player)
	player.take()
	id := int(c.ID)
	var loadErr error
	w.Do(func() {
		loadErr = w.LoadAIActors(context.Background(), 1)
		if loadErr == nil {
			w.tickAIActors()
			w.aiActors.nextTick = time.Now().Add(time.Hour)
		}
	})
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	visible, ok := find[*proto.ObjAppear](player.take())
	if !ok || len(visible.Objs) == 0 || visible.Objs[0].ID < aiActorIDBase {
		t.Fatalf("nearby AI player did not appear: %#v", visible)
	}

	w.Chat(id, "near", "/companion", 0, 1)
	var p *aiActorProfile
	step, ok := walkableStep(g, g.Floors[h.Floor], h.X, h.Y)
	if !ok {
		t.Fatal("no walkable step")
	}
	w.Do(func() {
		leader := w.players[id]
		if leader.party == nil {
			return
		}
		actor := leader.party.slots[1]
		if actor != nil && actor.aiActor != nil {
			p = actor.aiActor
			if actor.pets.Battle != 0 || actor.inv[data.SlotArm] == nil {
				t.Error("companion missing starting pet or weapon")
			}
		}
	})
	if p == nil || p.char.Level != 5 {
		t.Fatalf("expected matching level-five profile, got %v", p)
	}

	w.Move(id, h.X, h.Y, step)
	w.Do(func() {
		if p.entity.x != h.X || p.entity.y != h.Y {
			t.Error("companion did not follow the party leader")
		}
		bd := g.Battle
		e := bd.Enemies[1]
		spec := battle.EnemySpec{Enemy: e, Temp: bd.Temps[e.TempNo], Level: 5}
		foe := battle.NewEnemy(spec, battle.EnemySlot(0), bd.Skills, w.rnd)
		foe.HP, foe.MaxHP, foe.Exp, foe.Quick = 1, 1, 10000, 1
		foe.Def = 0
		p.entity.char.Exp = bd.NextLevelExp(5) - 1
		w.startBattleWith(w.players[id], []*battle.Fighter{foe}, nil, func(string, []*entity) {})
	})
	w.BattleCommand(id, "guard", -1, -1)
	w.Do(func() {
		for range 5 {
			if p.entity.fight == nil {
				break
			}
			ft := p.entity.fight
			w.aiBattleCommands(p.entity)
			if ft.cmd == nil || ft.petCmd == nil {
				t.Error("companion or pet failed to submit a command")
				break
			}
			w.tryResolve(ft.room)
			if leader := w.players[id]; leader.fight != nil {
				leader.fight.cmd = &battle.Command{Kind: battle.Guard}
			}
		}
		if p.entity.fight != nil || p.entity.char.Level <= 5 {
			t.Errorf("combat did not finish with native XP and leveling; level=%d", p.entity.char.Level)
		}
	})
	w.Chat(id, "near", "/companion dismiss", 0, 1)
	w.Do(func() {
		if p.entity != nil || p.owner != nil || w.players[id].party != nil {
			t.Error("companion was not removed from party and map")
		}
	})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		saved, err := db.GetKV(context.Background(), p.key)
		if err != nil {
			t.Fatal(err)
		}
		var stored store.Character
		if json.Unmarshal([]byte(saved), &stored) == nil && stored.ID == p.char.ID && stored.Level > 5 && stored.Pets != "" && stored.Items != "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("missing persisted profile state after battle")
}

func TestAICompanionMatchesMedicalGapAndSupportsParty(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "aipartymedic", h.Floor, h.X, h.Y)
	c.Level = 11
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		guard, medic := w.aiActors.profiles[1], w.aiActors.profiles[2]
		guard.char.Level = c.Level
		leader := w.players[int(c.ID)]
		w.companionCommand(leader, false)
		actor := medic.entity
		if actor == nil || medic.owner != leader || actor.party != leader.party {
			t.Error("party without medicine did not get the nearby-level medic")
			return
		}
		arena := battle.New(w.rnd)
		arena.Add(&battle.Fighter{Slot: 0, HP: 30, MaxHP: 100})
		arena.Add(&battle.Fighter{Slot: 1, HP: 100, MaxHP: 100})
		arena.Add(&battle.Fighter{Slot: 10, HP: 50, MaxHP: 50})
		room := &battleRoom{b: arena}
		leader.fight = &fight{room: room, b: arena, slot: 0, pet: -1}
		actor.fight = &fight{room: room, b: arena, slot: 1, pet: -1}
		w.aiBattleCommands(actor)
		cmd := actor.fight.cmd
		leader.fight, actor.fight = nil, nil
		if cmd == nil || cmd.Kind != battle.UseItem || cmd.Target != 0 || actor.inv[cmd.ItemSlot] == nil {
			t.Errorf("expected native recovery command for the injured leader, got %#v", cmd)
			return
		}
		w.addItem(leader.inv, w.newItem(w.itemDef(actor.inv[cmd.ItemSlot])))
		w.companionCommand(leader, true)
		w.companionCommand(leader, false)
		if guard.owner != leader {
			t.Error("party with medicine did not get the equal-level companion")
		}
	})
}
