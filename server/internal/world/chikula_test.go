package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestChikulaStones(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "blessing", 50, 60)
	id := int(c.ID)
	a := givePet(t, w, id, petEnemy(t, g, 1), 30)
	b := givePet(t, w, id, petEnemy(t, g, 1), 10)
	hpSlot := bagSlot(w, id, g.Items[1627])
	mpSlot := bagSlot(w, id, g.Items[1628])
	w.Do(func() {
		e := w.players[id]
		e.char.HP, e.char.MP = 1, 0
		e.pets.Pets[a].HP = 0
		e.pets.Pets[b].HP = w.petMaxHP(e.pets.Pets[b]) - 1
		w.ticks = 0
	})
	cl.take()
	w.ItemUse(id, hpSlot, 0)
	if !strings.Contains(fmtMsgs(cl.take()), "接受奇克拉的祝福") {
		t.Fatal("missing blessing")
	}
	w.Do(func() {
		e := w.players[id]
		p, q := e.pets.Pets[a], e.pets.Pets[b]
		for range 5 {
			w.tickPlayers()
		}
		if e.inv[hpSlot] != nil || e.char.HP != 1 || p.HP != 0 {
			t.Error("wrong activation or early recovery")
		}
		w.tickPlayers()
		hp, _ := w.maxHPMP(e)
		if e.char.HP != min(51, hp) || p.HP != min(50, w.petMaxHP(p)) || q.HP != w.petMaxHP(q) || e.char.MP != 0 {
			t.Error("HP recovery or cap")
		}
		e.fight = &fight{}
		e.char.HP = 1
		w.ticks = 11
		w.tickPlayers()
		e.fight = nil
		if e.char.HP != 1 {
			t.Error("healed during battle")
		}
		p.HP = 1
		w.startWatch(e, &battleRoom{b: battle.New(w.rnd)})
		w.ticks = 11
		w.tickPlayers()
		w.stopWatch(e, false)
		if e.char.HP != 1 || p.HP != 1 {
			t.Error("healed during spectating")
		}
		e.battleScreenUntil = w.now().Add(time.Minute)
		w.ticks = 11
		w.tickPlayers()
		if e.char.HP != 1 || p.HP != 1 {
			t.Error("healed in final battle screen")
		}
		e.closeBattleScreen()
	})
	w.ItemUse(id, mpSlot, 0)
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[a]
		old := p.HP
		_, mp := w.maxHPMP(e)
		w.ticks = 17
		w.tickPlayers()
		if e.inv[mpSlot] != nil || e.char.MP != min(20, mp) || e.char.HP != 1 || p.HP != old {
			t.Error("MP did not replace HP")
		}
		w.ticks = 23
		w.tickPlayers()
		if e.char.MP != min(40, mp) {
			t.Error("repeated MP recovery")
		}
	})
	w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if parseInventory(saved.Items)[hpSlot] != nil || parseInventory(saved.Items)[mpSlot] != nil || parsePets(saved.Pets).Pets[a].HP == 0 || saved.MP == 0 {
		t.Fatal("missing persisted recovery or consumption")
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		e.char.HP, e.char.MP = 1, 0
		w.ticks = 29
		w.tickPlayers()
		if e.char.HP != 1 || e.char.MP != 0 {
			t.Error("blessing survived logout")
		}
	})
}
