package world

import (
	"context"
	"testing"

	"sa/server/internal/data"
)

func TestEventToxicationMapRecoveryAndFainting(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "test toxin", 40, 60)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		maxHP, _ := w.maxHPMP(e)
		wantDamage := maxHP/100 + 1
		e.char.HP, e.char.MP = maxHP-10, 50
		w.runEventAction(e, "TOXICATION:TRUE|TOXICATIONMSG:验收中毒")
		startingHP := e.char.HP
		if !e.toxicated || e.toxicationTicks != 0 {
			t.Errorf("event did not set fresh toxication")
		}
		bag := data.EquipSlots
		e.inv[bag] = &Item{ID: 1}
		w.useRecoveryField(e, e, bag, &data.ItemDef{Argument: "体30|气15"}, nil)
		if e.char.HP != startingHP || e.char.MP != 50 || e.inv[bag] == nil {
			t.Errorf("rejected recovery consumed the item or changed status")
		}
		e.watch = new(battleRoom)
		w.tickToxication(e)
		e.watch = nil
		if e.char.HP != startingHP {
			t.Errorf("toxication ticked during spectating")
		}
		w.tickToxication(e)
		if e.char.HP != startingHP-wantDamage || e.toxicationTicks != 1 {
			t.Errorf("first tick HP %d, tick count %d", e.char.HP, e.toxicationTicks)
		}
		w.runEventAction(e, "TOXICATION:FALSE|DETOXIFYMSG:验收解毒")
		hp := e.char.HP
		w.tickToxication(e)
		if e.toxicated || e.char.HP != hp {
			t.Errorf("detoxify did not stop damage")
		}
		w.runEventAction(e, "TOXICATION:TRUE")
		e.char.HP, e.char.Elder = 1, -1
		w.tickToxication(e)
		if e.char.HP != 1 || e.toxicated || e.floor != 1006 || e.x != 15 || e.y != 15 {
			t.Errorf("fainting state: HP=%d toxic=%v position=%d (%d,%d)", e.char.HP, e.toxicated, e.floor, e.x, e.y)
		}
	})
}

func TestEventToxicationUsesCasterForFieldSpirits(t *testing.T) {
	w, db, g := setup(t)
	c, _ := petOwner(t, w, db, "test toxic spirit", 40, 60)
	def, _ := magicItem(t, g, "MAGIC_OtherRecovery")
	slot := equipMagicItem(w, int(c.ID), def)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.HP, e.char.MP = 10, 100
		w.runEventAction(e, "TOXICATION:TRUE")
		w.magicUseField(e, slot, 0)
		if e.char.HP != 10 || e.char.MP != 100-def.MagicMP {
			t.Errorf("field spirit HP=%d MP=%d, want 10 and %d", e.char.HP, e.char.MP, 100-def.MagicMP)
		}
	})
}

func TestEventToxicationIsClearedOnRelogin(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "test relog toxin", 40, 60)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.runEventAction(e, "TOXICATION:TRUE")
		e.char.HP = 32
		w.tickToxication(e)
	})
	w.Leave(id, cl)
	saved, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		got := e.char.HP
		w.tickToxication(e)
		if got >= 32 || e.char.HP != got || e.toxicated || e.toxicationTicks != 0 {
			t.Errorf("relogin HP before and after tick = %d, %d, active=%v, ticks=%d",
				got, e.char.HP, e.toxicated, e.toxicationTicks)
		}
	})
}
