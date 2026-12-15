package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestHandheldMicrophone(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "speaker", 20, 60)
	b, listener := petOwner(t, w, db, "listener", 20, 60)
	id := int(c.ID)
	slot := bagSlot(w, id, g.Items[2609])
	use := func(slot int, mode string) {
		cl.take()
		w.ItemUse(id, slot, 0)
		if !strings.Contains(fmtMsgs(cl.take()), "将麦克风设定为"+mode+"。") {
			t.Fatalf("expected mic %s", mode)
		}
	}
	check := func(distance int, team bool, want int) {
		w.Do(func() {
			e, o := w.players[id], w.players[int(b.ID)]
			w.placeOnFloor(o, e.floor, e.x+distance, e.y+distance, 0)
			if team {
				p := &party{}
				p.slots[0], p.slots[1] = e, o
				e.party, o.party = p, p
			}
		})
		listener.take()
		w.Chat(id, "near", "轻声...", 0, 1)
		got := 0
		for _, m := range listener.take() {
			if msg, ok := m.(*proto.ChatMsg); ok && msg.Text == "轻声..." {
				got++
			}
		}
		if got != want {
			t.Errorf("distance %d team %v: got %d want %d", distance, team, got, want)
		}
	}
	use(slot, "ON")
	peer := int(b.ID)
	w.Do(func() {
		e, o := w.players[id], w.players[peer]
		e.char.Gold = 20
		o.x, o.y = e.x+MOVE[e.dir][0], e.y+MOVE[e.dir][1]
	})
	w.SetFlags(peer, fsParty|fsTrade)
	w.Trade(id, "request", 0, 0)
	w.Trade(id, "gold", 0, 10)
	for _, step := range []string{"lock", "ok"} {
		w.Trade(id, step, 0, 0)
		w.Trade(peer, step, 0, 0)
	}
	w.Do(func() {
		if w.players[id].char.Gold != 10 {
			t.Error("gold trade did not complete")
		}
	})
	check(15, false, 1)
	check(16, false, 0)
	use(slot, "OFF")
	check(15, false, 0)
	use(slot, "ON")
	check(15, true, 1)
	w.ItemDrop(id, slot)
	w.Do(func() {
		e := w.players[id]
		if e.microphone != 0 || e.inv[slot] != nil {
			t.Error("drop did not disable microphone")
		}
	})
	other := bagSlot(w, id, g.Items[13019])
	use(other, "ON")
	use(bagSlot(w, id, g.Items[2704]), "OFF")
	use(other, "ON")
	w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		if w.players[id].microphone != 0 {
			t.Error("microphone state survived logout")
		}
	})
}
