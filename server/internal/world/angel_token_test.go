package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestOriginalAngelTokenProtectsEquippedPlayer(t *testing.T) {
	w, db, game := setup(t)
	const floor, x, y = 10006, 25, 50
	c := newChar(t, db, "angel protection", floor, x, y)
	peer := newChar(t, db, "angel party candidate", floor, x+1, y)
	client, peerClient := &fakeClient{}, &fakeClient{}
	w.Enter(c, client)
	w.Enter(peer, peerClient)
	id := int(c.ID)
	token := game.Items[angelTokenID]
	if token == nil || token.UseFunc != "ITEM_AngelToken" || data.EquipSlot(token.Type) < 0 {
		t.Fatal("missing original angel token")
	}
	slot := bagSlot(w, id, token)
	now := time.Now().Unix()
	offer, err := db.OfferAngelMission(t.Context(), store.AngelMission{
		AngelID: c.ID, HeroID: peer.ID, Mission: 1, Deadline: now + 3600,
	}, [2]store.AngelMissionEvents{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AcceptAngelMission(t.Context(), offer.ID, store.AngelMissionActor{ID: c.ID}, now, now+3600, "[]"); err != nil {
		t.Fatal(err)
	}
	w.Do(func() { w.players[id].inv[slot].AngelMissionID = offer.ID })
	const entryItem = 2535
	giveItem(w, id, entryItem)
	npc := *findNPC(t, w, "NPCEnemy", "sb_bac.arg")
	definition := *npc.npc
	// Use the real opponent and entry item with the native charge-on-start mode.
	definition.Arg = strings.Replace(definition.Arg, "steal:1", "steal:0", 1)
	npc.npc = &definition
	client.take()
	w.ItemMove(id, slot, data.EquipSlot(token.Type))
	if !chatHas(client.take(), "你受到了精灵保护") {
		t.Error("equipping the native token should notify the wearer")
	}
	gearSlot := -1
	w.Do(func() {
		e, other := w.players[id], w.players[int(peer.ID)]
		for i, item := range e.inv[:data.EquipSlots] {
			if item != nil && item.ID == angelTokenID {
				gearSlot = i
			}
		}
		if gearSlot < 0 || !e.hasAngelEncounterProtection() {
			t.Error("the normal equipment command did not enable protection")
			return
		}
		w.Rules.EncounterRate = 1000
		w.rollEncounter(e)
		if e.fight != nil {
			t.Error("walking encounter started with the token equipped")
			return
		}
		deadline := w.now().Add(-time.Second)
		w.assistStationary(e, &deadline)
		if e.fight != nil {
			t.Error("H5 standing encounter started with the token equipped")
			return
		}
		if w.npcEnemyBattleIn(e, &npc) || e.fight != nil {
			t.Error("NPC fight started with the token equipped")
			return
		}
		if !w.hasItem(e, entryItem) {
			t.Error("the denied NPC battle still consumed its entry item")
		}
		if w.partyCandidate(other, e) != nil || !chatHas(peerClient.take(), "使者不可以当领队") {
			t.Error("another player was allowed to join the angel's party")
			return
		}
		if !w.startDuel(e, other) {
			t.Error("normal PvP must remain available")
			return
		}
		w.endBattle(e.fight.room, -1)
	})
	if gearSlot < 0 || t.Failed() {
		return
	}
	w.ItemMove(id, gearSlot, slot)
	w.Do(func() {
		e, other := w.players[id], w.players[int(peer.ID)]
		if e.hasAngelEncounterProtection() || w.partyCandidate(other, e) != e {
			t.Error("bag-only token still affected the player")
			return
		}
		w.tryHumanStayEncounter(e)
		if e.fight == nil {
			t.Error("removing the token did not restore encounters")
			return
		}
		w.endBattle(e.fight.room, -1)
		if !w.npcEnemyBattleIn(e, &npc) || e.fight == nil {
			t.Error("removing the token did not restore NPC combat")
		} else if w.hasItem(e, entryItem) {
			t.Error("the allowed NPC battle did not consume its entry item")
		}
	})
}

// The assist uses CheckedItemMove(-1), not the field ItemUse mission action.
func TestAngelTokenAssistEquip(t *testing.T) {
	w, db, g := setup(t)
	a, ac := petOwner(t, w, db, "assist-angel", 80, 80)
	h, hc := petOwner(t, w, db, "assist-hero", 80, 80)
	now := w.now().Unix()
	m, err := db.OfferAngelMission(t.Context(), store.AngelMission{AngelID: a.ID, HeroID: h.ID, Mission: 1, Deadline: now + 3600}, [2]store.AngelMissionEvents{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AcceptAngelMission(t.Context(), m.ID, store.AngelMissionActor{ID: a.ID}, now, now+3600, "[]"); err != nil {
		t.Fatal(err)
	}
	issue := func(id int) (int, string) {
		slot := bagSlot(w, id, g.Items[angelTokenID])
		var guard string
		w.Do(func() {
			it := w.players[id].inv[slot]
			it.AngelMissionID = m.ID
			guard = it.dropGuard()
		})
		return slot, guard
	}
	aid, hid := int(a.ID), int(h.ID)
	slot, guard := issue(hid)
	w.CheckedItemMove(hid, slot, -1, guard)
	if !chatHas(hc.take(), "无法装备") {
		t.Fatal("hero must not wear the angel necklace")
	}
	slot, guard = issue(aid)
	w.Do(func() { w.players[aid].inv[data.SlotDeco1] = w.newItem(g.Items[1231]) }) // necklace
	w.CheckedItemMove(aid, slot, data.SlotDeco2, guard)
	if !chatHas(ac.take(), "相同类型") {
		t.Fatal("must respect duplicate necklace restriction")
	}
	w.Do(func() {
		e := w.players[aid]
		e.inv[data.SlotDeco2] = e.inv[data.SlotDeco1] // replace this necklace, preserving the ring
		e.inv[data.SlotDeco1] = w.newItem(g.Items[1300])
	})
	w.CheckedItemMove(aid, slot, -1, guard+"x")
	w.Do(func() {
		if w.players[aid].inv[slot] == nil {
			t.Error("stale request moved the token")
		}
	})
	w.CheckedItemMove(aid, slot, -1, guard)
	if !chatHas(ac.take(), "你受到了精灵保护") {
		t.Fatal("token not equipped")
	}
	<-w.Leave(aid, ac)
	saved, err := db.GetCharacter(t.Context(), a.AccountID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, ac)
	w.Do(func() {
		e := w.players[aid]
		it := e.inv[data.SlotDeco2]
		if e.inv[slot] == nil || e.inv[slot].ID != 1231 || e.inv[data.SlotDeco1] == nil || e.inv[data.SlotDeco1].ID != 1300 {
			t.Error("automatic token swap lost the previous necklace or ring on relog")
		}
		if it == nil || it.ID != angelTokenID || it.AngelMissionID != m.ID || !e.hasAngelEncounterProtection() {
			t.Error("second decoration slot or protection not restored")
			return
		}
		guard = it.dropGuard()
	})
	w.CheckedItemMove(aid, data.SlotDeco2, -1, guard)
	w.Do(func() {
		e := w.players[aid]
		if e.hasAngelEncounterProtection() || w.countItem(e, angelTokenID) != 1 {
			t.Error("unequip changed token count or retained protection")
		}
	})
}
