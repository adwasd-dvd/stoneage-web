package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Evaluate the rolled item against each pet, not the name or the template's
// nominal modifiers. Never trade away an existing growth point autonomously.
func (w *World) residentNecklaceTarget(e *entity, it *Item) (slot, gain int) {
	def := w.itemDef(it)
	if def == nil || def.UseFunc != "ITEM_useOtherEditBase" || def.Type != data.ItemOther || def.Field == 1 ||
		it.QuestReward || w.residentProtectedItem(def) || e.char.Trans == 0 && e.char.Level < def.Level {
		return -1, 0
	}
	slot = -1
	for i, p := range e.pets.Pets {
		if !petIsMarefia(p) || p.Level >= 74 || p.Owner != e.char.ID || p.HP <= 0 || p.Guard || p.Away || p.CommissionID != 0 || p.MailItem != nil || p.incubating() {
			continue
		}
		total := necklaceChange(p, it).safeGain()
		if total > gain {
			slot, gain = i, total
		}
	}
	return
}

func (w *World) feedResidentMarefia(e *entity) bool {
	if e.aiActor.owner != nil || e.assistTask != nil || e.follow != nil {
		return false
	}
	best, slot, target := 0, -1, -1
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			continue
		}
		if j, gain := w.residentNecklaceTarget(e, e.inv[i]); gain > best {
			best, slot, target = gain, i, j
		}
	}
	if slot < 0 {
		return w.socketResidentMarefia(e)
	}
	pet := e.pets.Pets[target]
	before := pet.Alloc
	name := w.itemDef(e.inv[slot]).Name
	w.itemUse(e, slot, target+1)
	if pet.Alloc == before {
		return false
	}
	e.aiActor.goal = "为玛蕾菲雅补充成长"
	w.recordAIProfile(e.aiActor, "宠物成长", fmt.Sprintf("%s使用%s，成长从%v变为%v", pet.displayName(), name, before, pet.Alloc))
	w.saveAIActor(e)
	return true
}

// Preview the native exchange without drawing a reward. Keep a spare
// stone outside the dedicated campaign and evaluate the actual roll
// before a later tick feeds the necklace.
func (w *World) socketResidentMarefia(e *entity) bool {
	if e.window != nil || e.party != nil || !e.eventDone(70) || !w.hasItem(e, 19624) || w.freeBagSlots(e) < 1 {
		return false
	}
	n := w.residentActivityNPC(activities.Route{Action: "exchange", Floor: e.floor, Mobile: true, NPC: "king/event69_7"})
	if n == nil || chebyshev(e, n) > 1 {
		return false
	}
	stone := w.marefiaSocketStone(e, n)
	if stone == 0 {
		return false
	}
	before := w.countItem(e, stone)
	trainee, bag := w.stoneCampaignPet(e), *e.inv
	recoverBlock := w.mmBlockingStone(e, trainee, stone)
	w.face(e, n)
	w.talkNPC(e, n)
	if win := e.window; win != nil && win.npc == n.id && win.seq == seqExAccMain && win.buttons&BtnYes != 0 {
		w.npcWindowReply(e.id, n.id, win.seq, BtnYes, "")
		if thanks := e.window; thanks != nil && thanks.npc == n.id && thanks.seq == seqExAccThankNew && thanks.buttons == BtnOK {
			w.npcWindowReply(e.id, n.id, thanks.seq, BtnOK, "")
		}
	}
	e.window = nil
	if w.countItem(e, stone) != before-1 {
		return false
	}
	e.aiActor.goal = "用多余的灵石镶嵌项链"
	if trainee != nil {
		e.aiActor.goal = "满石专训 · 镶嵌成长项链"
		w.finishStoneRoll(e, trainee, stone, bag, recoverBlock)
	}
	w.recordAIProfile(e.aiActor, "宠物成长", e.aiActor.goal)
	w.saveAIActor(e)
	return true
}

// Preview the actual first exchange without spending a stone or rolling a reward.
func (w *World) marefiaSocketStone(e, n *entity) int {
	_, b, _, _, ok := w.exSelect(e, n, 0)
	cost, _ := data.ArgField(b, "DelItem")
	stone, quantity, valid := exFixedItem(cost)
	if !ok || !valid || quantity != 1 || stone < 19625 || stone > 19628 || w.residentProtectedItem(w.game.Items[stone]) {
		return 0
	}
	if w.stoneCampaignPet(e) == nil {
		if w.countItem(e, stone) < 2 {
			return 0
		}
	} else {
		// The native exchange chooses the physical slot. Never let it
		// consume an ambiguous stack, even if other copies are spare.
		if residentReservesQuestItem(e, stone) || w.countItem(e, stone) < 1 {
			return 0
		}
		for _, it := range e.inv[data.EquipSlots:] {
			if it != nil && it.ID == stone && (it.QuestReward || it.Merged) {
				return 0
			}
		}
	}
	if typ, _ := data.ArgField(b, "TYPE"); typ != "ACCEPT" {
		return 0
	}
	for _, key := range []string{"DelPet", "DelStone", "GetPet", "GetItem", "EndSetFlg", "Warp"} {
		if _, found := data.ArgField(b, key); found {
			return 0
		}
	}
	spec, _ := data.ArgField(b, "GetRandItem")
	useful := false
	for _, candidate := range strings.Split(spec, ",") {
		def := w.game.Items[data.Atoi(candidate)]
		if def == nil || def.UseFunc != "ITEM_useOtherEditBase" {
			return 0
		}
		sample := &Item{ID: def.ID}
		for i, r := range def.Mods {
			sample.Mods[i] = r[0]
		}
		if _, gain := w.residentNecklaceTarget(e, sample); gain > 0 {
			useful = true
		}
	}
	if !useful && !w.mmBlockingStone(e, w.stoneCampaignPet(e), stone) {
		return 0
	}
	return stone
}

// Older interrupted experiments can have one remaining capped stone
// ahead of the next color in the NPC's exchange order. Only an explicit
// recovery replay may spend it, through the same grandmother exchange.
func (w *World) mmBlockingStone(e *entity, m *Pet, stone int) bool {
	a := w.aiActors
	if a == nil || !a.mmRecoverBlocked || !a.mmReplayBatch || !a.mmUseResidualStones || !a.mmDiscardRejected || !a.fixedLevelingCampaign || m == nil || e.floor != fishingVillage || e.aiActor.mmPracticeOnly || e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget || w.petAt(e, e.pets.Battle) != e.aiActor.mmTarget || stone < 19625 || stone >= 19628 || holdsGrowthNecklace(e.inv) || m.HP <= 0 || m.Away || m.Guard || m.CommissionID != 0 || m.MailItem != nil {
		return false
	}
	h := mmHunts[MarefiaStoneReferences()[stone-19625].Script]
	if m.Alloc[h.stat] != 50 || w.stoneCampaignTarget(e, m).Item <= stone || w.countItem(e, stone) != 1 || residentReservesQuestItem(e, stone) {
		return false
	}
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && it.ID == stone {
			_, listed := e.aiActor.resident.listedSince[it]
			return !listed && !poolable(w.itemDef(it)) && *it == (Item{ID: stone, Pile: 1})
		}
	}
	return false
}
