package world

import (
	"time"

	"sa/server/internal/data"
)

const katanDeliveryQuest = "katan-delivery"

// This authority lasts for one synchronous NPC conversation. The receipt
// and both slots must still match when the final OK is processed.
type katanDelivery struct {
	npc     *entity
	receipt *Item
	offer   exchangeOffer
}

func (w *World) planKatanDelivery(e *entity) *katanDelivery {
	if e.floor != 100 || !e.eventNow(35) {
		return nil
	}
	n := w.nearKatan(e, katanDeliveryQuest)
	if n == nil {
		return nil
	}
	k, b, _, g, ok := w.exSelect(e, n, 0)
	if !ok {
		return nil
	}
	d := &katanDelivery{npc: n, offer: currentExchangeOffer(e, n, k, b, g)}
	// DelItem without a quantity removes every copy, including worn rings.
	for i, it := range e.inv {
		if it == nil || it.ID != 2607 {
			continue
		}
		if i < data.EquipSlots || d.receipt != nil || !it.QuestReward || it.count() != 1 || it.Inlay != "" || it.Merged || it.Name != "" || it.Magic != nil || it.InlaidDamage != nil {
			return nil
		}
		d.receipt = it
	}
	first := 223
	if d.receipt != nil {
		first = 221
		en := w.game.Battle.Enemies[93]
		if en == nil || en.TempNo != 171 || en.LvMin != 1 || en.LvMax != 1 || w.game.Battle.Temps[171] == nil {
			return nil
		}
	} else if w.freeBagSlots(e) < 1 || w.game.Items[2607] == nil {
		return nil
	}
	// Use the original slot order. Never skip a protected first match in
	// favour of another candidate or pick between duplicate eligible fish.
	var seen [2]bool
	for i, p := range e.pets.Pets {
		if p == nil {
			continue
		}
		index := p.TempNo - first
		if index < 0 || index > 1 || p.Level != 25 || p.EventPet {
			if d.offer.pets[i] != nil {
				return nil
			}
			continue
		}
		if seen[index] || d.offer.pets[i] != p || !p.KatanCatch || p.Owner != e.char.ID || p.FreeName != "" ||
			!w.residentBattlePetAvailable(e, i) || i == e.pets.Battle || p.AutoSwap || p.MailItem != nil || len(p.Items) != 0 || p.Trans != 0 || p.Fused != 0 {
			return nil
		}
		low, high := 15, 17
		if p.TempNo == 222 || p.TempNo == 223 {
			low, high = 18, 22
		}
		en := w.game.Battle.Enemies[p.EnemyID]
		if p.GetLevel < low || p.GetLevel > high || en == nil || en.TempNo != p.TempNo {
			return nil
		}
		seen[index] = true
	}
	if !seen[0] || !seen[1] {
		return nil
	}
	return d
}

func (w *World) allowResidentOffer(p, n *entity, o *exchangeOffer) bool {
	if !isResident(p) || p.residentNPC == nil || p.residentNPC.katan == nil {
		return o.safeResidentHandIn(p)
	}
	d := p.residentNPC.katan
	if n != d.npc || d.offer != *o {
		return false
	}
	current := w.planKatanDelivery(p)
	return current != nil && *current == *d
}

func (w *World) stepKatanDelivery(e *entity) bool {
	d := w.planKatanDelivery(e)
	if d == nil {
		return false
	}
	n := d.npc
	at := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !at.reached(e.x, e.y) {
		w.walkAIResident(e, at)
		return true
	}
	result := e.captureResidentNPC()
	result.katan = d
	defer func() { e.window = nil; e.residentNPC = nil }()
	w.talkNPC(e, n)
	for _, reply := range [][2]int{{seqExAccMain, BtnYes}, {seqExAccThankNew, BtnOK}} {
		win := e.window
		if result.refused != "" || win == nil || win.npc != n.id || win.seq != reply[0] || win.exchange == nil || *win.exchange != d.offer {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, reply[1], "")
	}
	if d.receipt == nil && w.countItem(e, 2607) == 1 {
		w.recordAIProfile(e.aiActor, "卡坦委托", "交付加格和邦恩吉，收好捕获证明")
		return true
	}
	if d.receipt != nil && e.eventDone(35) && !w.hasItem(e, 2607) {
		w.recordAIProfile(e.aiActor, "卡坦委托", "交付克邦凯斯、加克拉和捕获证明，领到修宝")
		return true
	}
	e.aiActor.resident.nextPetQuest = w.now().Add(time.Minute)
	return false
}
