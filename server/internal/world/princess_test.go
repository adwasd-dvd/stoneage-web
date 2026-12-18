package world

import (
	"strings"
	"testing"
	"time"
)

func TestPrincessHandIn(t *testing.T) {
	w, db := setupQuestChains(t)
	npc := func(key string) *entity { return findNPC(t, w, "ExChangeMan", "eden3/"+key) }
	queen, nurse, prince, aqua := npc("princess/naris"), npc("princess/tori"), npc("karo/kidd"), npc("princess/aqua")
	c, cl := besideNPC(t, w, db, "royal", queen)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 89
		for _, bit := range []int{4, 81, 112} {
			e.setEventDone(bit)
		}
	})
	talkThrough(w, cl, id, queen)
	w.Do(func() {
		e := w.players[id]
		if e.eventNow(124) {
			t.Error("89 admitted")
		}
		e.char.Level = 90
	})
	talkThrough(w, cl, id, queen)
	talkThrough(w, cl, id, nurse)
	w.Do(func() {
		e := w.players[id]
		if !e.eventNow(124) || !e.eventNow(116) {
			t.Error("missing commission")
		}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{TempNo: 1}
		}
	})
	talkThrough(w, cl, id, nurse)
	w.Do(func() {
		e := w.players[id]
		if e.eventDone(124) || !e.eventNow(124) {
			t.Error("full roster consumed princess")
		}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = nil
		}
	})
	talkThrough(w, cl, id, nurse)
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush after grant")
	}
	granted, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl = &fakeClient{}
	w.Enter(granted, cl)
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[0]
		if !e.eventDone(124) || p == nil || p.Level != 1 || p.TempNo != 946 || p.EnemyID != 1893 || p.EventPet || p.PrincessRecipient != c.ID {
			t.Error("missing ordinary level 1 princess")
			return
		}
		p.Level = 49
	})
	if t.Failed() {
		return
	}
	talkThrough(w, cl, id, prince)
	w.Do(func() {
		e := w.players[id]
		if e.eventDone(116) || e.pets.Pets[0] == nil {
			t.Error("49 accepted")
			return
		}
		e.pets.Pets[0].Level = 50
	})
	if t.Failed() {
		return
	}
	private := givePet(t, w, id, w.game.Battle.Enemies[1893], 51)
	moveBeside(w, cl, id, prince)
	offer, _ := exTalk(w, cl, id, prince)
	if offer == nil || !strings.Contains(offer.Text, "交出以下 2 只") || !strings.Contains(offer.Text, "Lv50") || !strings.Contains(offer.Text, "Lv51") {
		t.Fatalf("two-pet offer %+v", offer)
	}
	exReply(w, cl, id, prince, offer, BtnNo)
	offer, _ = exTalk(w, cl, id, prince)
	if offer == nil || !strings.Contains(offer.Text, "交出以下 2 只") {
		t.Fatal("cancel changed roster")
	}
	w.Do(func() { w.players[id].pets.Pets[private].Level = 49 })
	exReply(w, cl, id, prince, offer, BtnYes)
	w.Do(func() {
		e := w.players[id]
		if e.eventDone(116) || e.pets.freeCount() != PetSlots-2 {
			t.Error("stale offer consumed pet")
		}
	})
	offer, _ = exTalk(w, cl, id, prince)
	if offer == nil || !strings.Contains(offer.Text, "交出以下 1 只") {
		t.Fatalf("single offer %+v", offer)
	}
	last, _ := exReply(w, cl, id, prince, offer, BtnYes)
	if last == nil || last.Seq == offer.Seq || last.Buttons&BtnOK == 0 {
		t.Fatalf("missing final confirmation %+v", last)
	}
	w.Do(func() {
		e := w.players[id]
		if e.pets.freeCount() != PetSlots-2 || e.eventDone(116) {
			t.Error("early hand-in")
		}
		e.pets.Pets[private].Level = 51
	})
	exReply(w, cl, id, prince, last, BtnOK)
	w.Do(func() {
		e := w.players[id]
		if e.pets.freeCount() != PetSlots-2 || e.eventDone(116) {
			t.Error("stale final confirmation consumed a pet")
			return
		}
		e.pets.Pets[private].Level = 49
	})
	if t.Failed() {
		return
	}
	talkThrough(w, cl, id, prince)
	talkThrough(w, cl, id, queen)
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(116) || e.pets.Pets[0] != nil || e.pets.Pets[private] == nil || w.hasItem(e, 20180) {
			t.Error("wrong hand-in or early reward")
		}
	})
	talkThrough(w, cl, id, aqua)
	talkThrough(w, cl, id, aqua)
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(116) || !e.eventDone(124) || w.countItem(e, 20180) != 1 || e.pets.freeCount() != PetSlots-1 || e.pets.Pets[private] == nil {
			t.Error("relogin lost commission, ring or private pet")
		}
	})
}
