package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func leadMenu(t *testing.T, w *World, id int, c *fakeClient) int {
	t.Helper()
	c.take()
	w.PartyLeader(id)
	m, ok := find[*proto.NpcWindow](c.take())
	if !ok || m.Kind != "select" || m.Buttons != BtnCancel || m.Seq == 0 || !strings.HasPrefix(m.Text, "1\n请选择新队长") {
		t.Fatal("no handoff menu", m)
	}
	return m.Seq
}

func TestPartyLeaderOrder(t *testing.T) {
	w, db, g := setup(t)
	t.Cleanup(func() {
		if w.Panics() != 0 {
			t.Error("world panicked")
		}
	})
	var members []*entity
	var clients []*fakeClient
	var now time.Time
	w.Do(func() { now = w.now(); w.now = func() time.Time { return now }; w.Rules.EncounterRate = 0 })
	for _, name := range []string{"lead", "gone", "first", "next", "last"} {
		c := newChar(t, db, name, 10006, 25, 50)
		cl := &fakeClient{}
		clients = append(clients, cl)
		w.Enter(c, cl)
		w.Do(func() {
			e := w.players[int(c.ID)]
			if len(members) > 0 {
				w.joinPartyMain(e, members[0])
			}
			members = append(members, e)
		})
	}
	a, b, c, d, e := members[0], members[1], members[2], members[3], members[4]
	stale := leadMenu(t, w, a.id, clients[0])
	w.PartyRequest(b.id, 0)
	w.NpcWindowReply(a.id, 0, stale, 0, "2")
	w.Do(func() {
		if !a.isLeader() {
			t.Error("stale seat accepted")
		}
		w.startStayEncounter(a)
	})
	seq := leadMenu(t, w, a.id, clients[0])
	for _, cl := range clients {
		cl.take()
	}
	w.NpcWindowReply(a.id, 0, seq, 0, "2")
	for _, m := range []*entity{a, c, d, e} {
		ids := [partyMax]int{a.id, 0, c.id, d.id, e.id}
		for _, msg := range m.client.(*fakeClient).take() {
			if r, ok := msg.(*proto.PartyMember); ok {
				ids[r.Slot] = r.ID
			}
		}
		if ids != [partyMax]int{d.id, a.id, c.id, e.id} {
			t.Fatal("client order", ids)
		}
	}
	w.Do(func() {
		if !d.isLeader() || !d.stay || a.stay || b.party != nil {
			t.Error("leadership or encounters")
		}
	})
	w.StopStayEncounter(d.id)
	dir, ok := walkableStep(g, g.Floors[10006], 25, 50)
	if !ok {
		t.Fatal("step")
	}
	w.Move(a.id, 25, 50, dir)
	w.Do(func() {
		if d.stay || a.x != 25 || a.y != 50 {
			t.Error("old leader moved or failed stop")
		}
	})
	w.Move(d.id, 25, 50, dir)
	w.Do(func() {
		if d.x == 25 && d.y == 50 {
			t.Error("new leader cannot move")
		}
	})
	<-w.Leave(d.id, clients[3])
	saved, err := db.GetCharacter(t.Context(), d.char.AccountID, d.char.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, clients[3])
	w.Do(func() {
		for _, m := range []*entity{a, c, w.players[d.id], e} {
			if m.party != nil || m.stay {
				t.Error("logout retained party")
			}
		}
	})
}

func TestPartyLeaderGuards(t *testing.T) {
	w, db, _ := setup(t)
	t.Cleanup(func() {
		if w.Panics() != 0 {
			t.Error("world panicked")
		}
	})
	l, cl := petOwner(t, w, db, "oldlead", 30, 80)
	n, cn := petOwner(t, w, db, "newlead", 30, 80)
	var a, b *entity
	w.Do(func() { a, b = w.players[int(l.ID)], w.players[int(n.ID)]; w.joinPartyMain(b, a) })
	cn.take()
	w.PartyLeader(b.id)
	if _, ok := find[*proto.NpcWindow](cn.take()); ok {
		t.Fatal("non-leader menu")
	}
	for _, mode := range []string{"cancel", "invalid", "same seat", "trade", "battle", "walk", "task", "transport", "restricted", "different floor"} {
		seq := leadMenu(t, w, a.id, cl)
		w.Do(func() {
			button, arg := 0, "1"
			switch mode {
			case "cancel":
				button = BtnCancel
			case "invalid":
				arg = "1x"
			case "same seat":
				w.leaveParty(b, false)
				w.joinPartyMain(b, a)
			case "trade":
				b.trade = &trade{}
				defer func() { b.trade = nil }()
			case "battle":
				b.fight = &fight{}
				defer func() { b.fight = nil }()
			case "walk":
				w.assistWalks = map[*entity]assistWalk{b: {}}
				defer delete(w.assistWalks, b)
			case "task":
				b.assistTask = &playerAssistTask{state: "running"}
				defer func() { b.assistTask = nil }()
			case "transport":
				a.kind = "npc"
				defer func() { a.kind = "player" }()
			case "restricted":
				f := a.floor
				a.floor, b.floor = ticketFloor, ticketFloor
				defer func() { a.floor, b.floor = f, f }()
			case "different floor":
				b.floor++
				defer func() { b.floor-- }()
			}
			if a.window == nil || a.window.wireSeq != seq {
				t.Error("missing challenge")
				return
			}
			w.answerNpcWindow(a.id, 0, partyLeaderSeq, button, arg)
			if !a.isLeader() || b.stay {
				t.Error(mode)
			}
		})
	}
}

func TestResidentPartyLeader(t *testing.T) {
	w, db, _ := setup(t)
	t.Cleanup(func() {
		if w.Panics() != 0 {
			t.Error("world panicked")
		}
	})
	c := newChar(t, db, "trainee", 10006, 25, 50)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var owner, peer *entity
	var now time.Time
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = now.Add(time.Hour)
		owner = w.players[int(c.ID)]
		peer = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10006, 25, 50)
		owner.char.HP, peer.char.HP = -1, -1
		w.recruitResident(owner, peer)
	})
	if t.Failed() {
		return
	}
	pass := func() { w.NpcWindowReply(owner.id, 0, leadMenu(t, w, owner.id, cl), 0, "1") }
	pass()
	w.Do(func() {
		if !peer.isLeader() {
			t.Error("resident did not take over")
			return
		}
		now = now.Add(stayEncounterInterval - time.Millisecond)
		w.tickHumanStayEncounters()
		if peer.fight != nil {
			t.Error("early encounter")
			return
		}
		now = now.Add(time.Millisecond)
		w.tickHumanStayEncounters()
		if peer.fight == nil || owner.fight == nil || peer.fight.slot != 0 {
			t.Error("resident did not lead")
			return
		}
		w.endBattle(peer.fight.room, 0)
		owner.closeBattleScreen()
		peer.closeBattleScreen()
		peer.char.HP = 1
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if !owner.isLeader() || owner.stay || peer.fight != nil {
			t.Error("no handback at low HP")
		}
	})
	if t.Failed() {
		return
	}
	pass()
	w.Do(func() {
		if !owner.isLeader() {
			t.Error("accepted while injured")
		}
		peer.char.HP = -1
		owner.char.HP = -1
	})
	pass()
	w.Do(func() {
		if !peer.isLeader() {
			t.Error("second handoff")
		}
	})
	w.PartyLeader(owner.id)
	w.Do(func() {
		if !owner.isLeader() || owner.stay || peer.aiActor.owner != owner {
			t.Error("manual return")
		}
	})
}
