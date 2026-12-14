package world

import (
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"strings"
	"testing"
)

func TestManorPermits(t *testing.T) {
	w, db, g := setup(t)
	ca, cla := petOwner(t, w, db, "issuer", 20, 80)
	cb, clb := petOwner(t, w, db, "holder", 20, 80)
	a, b := int(ca.ID), int(cb.ID)
	w.SetFlags(b, fsParty|fsTrade)
	const slot = data.EquipSlots
	want := [3]uint32{1, 3, 5}
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		eb.x, eb.y = ea.x+MOVE[ea.dir][0], ea.y+MOVE[ea.dir][1]
		eb.pets.Licence = want
	})
	for i, id := range []int{19005, 19006, 19007, 19008, 20224, 20225, 20226, 20227, 20228, 20766} {
		d, book := g.Items[id], g.Items[26000+i]
		bit, ok := residentRideLicenceItem(d)
		expected, valid := residentRideLicenceItem(book)
		if !ok || !valid || bit != expected || d.Image != book.Image || d.Field != 2 || d.Target != 0 || !strings.Contains(d.Memo, strings.Split(d.Argument, "|")[1]) {
			t.Fatalf("%d permit=%+v book=%+v", id, d, book)
		}
		sprite := g.Ride.PetList[bit]
		if bit == 8 || bit == 9 {
			sprite = 100372 + bit - 8
		}
		w.Do(func() {
			p := w.players[b]
			p.pets.Pets[0] = &Pet{Sprite: sprite, Level: 1, VariableAI: 10000}
			if w.mountSprite(p, sprite) != 0 {
				t.Errorf("premature mount %d", id)
			}
		})
		cla.take()
		w.Do(func() { w.makeLetter(w.players[a], id) })
		inv, ok := find[*proto.Inventory](cla.take())
		if !ok || len(inv.Items) != 1 || !inv.Items[0].Usable || inv.Items[0].ID != id || inv.Items[0].Target != 0 {
			t.Fatalf("inventory %d %+v", id, inv)
		}
		w.Trade(a, "request", 0, 0)
		w.Trade(a, "item", slot, 0)
		w.ItemUse(a, slot, 0)
		for _, op := range []string{"lock", "ok"} {
			w.Trade(a, op, 0, 0)
			w.Trade(b, op, 0, 0)
		}
		w.ItemUse(b, slot, 1)
		w.Do(func() {
			ea, eb := w.players[a], w.players[b]
			if ea.inv[slot] != nil || ea.pets.Licence[0] != 0 || eb.inv[slot] == nil || eb.inv[slot].ID != id || eb.pets.Licence != want {
				t.Errorf("trade/invalid target %d", id)
			}
		})
		clb.take()
		w.ItemUse(b, slot, 0)
		if m, _ := find[*proto.ChatMsg](clb.take()); m == nil || !strings.Contains(m.Text, "学习了新的骑宠") {
			t.Fatalf("%d notice %+v", id, m)
		}
		want[0] |= 1 << bit
		w.Do(func() {
			p := w.players[b]
			if p.inv[slot] != nil || p.pets.Licence != want {
				t.Errorf("consumption %d %+v", id, p.pets.Licence)
			}
			if w.rideInfo(p, p.pets.Pets[0]) != "ok" {
				t.Errorf("permit %d button not ready", id)
			}
		})
		w.PetRide(b, 0)
		w.Do(func() {
			p := w.players[b]
			if p.pets.Ride != 0 || p.sprite == 0 || p.sprite != w.mountSprite(p, sprite) {
				t.Errorf("permit %d pet %d no mount", id, sprite)
			}
		})
		w.PetRide(b, -1)
	}
	<-w.Leave(b, clb)
	row, err := db.GetCharacter(t.Context(), cb.AccountID, cb.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(row, clb)
	w.Do(func() {
		p := w.players[b]
		if p.pets.Licence != want || p.inv[slot] != nil {
			t.Errorf("relogin %+v", p.pets.Licence)
		}
	})
}

func TestManorPermitKeepsRideAfterLoss(t *testing.T) {
	w, db, g := setup(t)
	id, _ := foundFamily(t, w, db, g, "学骑家族", "持证人")
	var slot, bag int
	w.Do(func() {
		defer w.famLock()()
		e := w.players[id]
		fm, _, _ := w.fmOf(e)
		fm.Sprite = 0
		w.claimManor(fm, 0)
		w.famSync(e)
		slot = w.addPet(e, &Pet{Sprite: 100372, Name: "左迪洛斯", Level: 1, VariableAI: 10000})
		bag = w.addItem(e.inv, w.newItem(g.Items[19006]))
	})
	w.PetRide(id, slot)
	w.Do(func() {
		p := w.players[id]
		if p.pets.Ride != slot || p.pets.Licence[0] != 0 {
			t.Error("temporary ride must not teach permanent licence")
		}
	})
	w.ItemUse(id, bag, 0)
	w.Do(func() {
		defer w.famLock()()
		p := w.players[id]
		w.fam.manors[0] = manorState{}
		w.famSync(p)
		if p.pets.Ride != slot || p.pets.Licence[0] != 1<<8 || p.sprite != 101008 {
			t.Error("learned licence lost after manor loss")
		}
	})
}

func TestManorPermitSecretary(t *testing.T) {
	w, db, g := setup(t)
	id, cl := foundFamily(t, w, db, g, "秘书家族", "制证人")
	var n *entity
	w.Do(func() {
		defer w.famLock()()
		p := w.players[id]
		fm, _, _ := w.fmOf(p)
		w.claimManor(fm, 0)
		for _, e := range w.floors[1041] {
			if e.npc != nil && e.npc.Function == "FmLetter" && e.npc.Family == 1 {
				n = e
				break
			}
		}
		if n != nil {
			w.placeOnFloor(p, n.floor, n.x+1, n.y, 2)
		}
	})
	if n == nil {
		t.Fatal("missing manor secretary")
	}
	open := func() {
		cl.take()
		w.Talk(id, n.id)
		win, _ := find[*proto.NpcWindow](cl.take())
		if win == nil || win.Seq != 101 {
			t.Fatalf("secretary menu %+v", win)
		}
		w.NpcWindowReply(id, n.id, win.Seq, 0, "2")
		win, _ = find[*proto.NpcWindow](cl.take())
		if win == nil || win.Seq != 120 || win.Buttons != BtnYesNo {
			t.Fatalf("confirm %+v", win)
		}
	}
	open()
	w.NpcWindowReply(id, n.id, 120, BtnNo, "")
	open()
	w.Do(func() { defer w.famLock()(); w.fam.manors[0] = manorState{} })
	w.NpcWindowReply(id, n.id, 120, BtnYes, "")
	w.Do(func() {
		defer w.famLock()()
		p := w.players[id]
		if w.hasItem(p, 19005) {
			t.Error("cancel or stale dialog issued permit")
		}
		fm, _, _ := w.fmOf(p)
		w.claimManor(fm, 0)
	})
	open()
	w.NpcWindowReply(id, n.id, 120, BtnYes, "")
	w.Do(func() {
		if !w.hasItem(w.players[id], 19005) {
			t.Error("confirmed permit missing")
		}
	})
}
