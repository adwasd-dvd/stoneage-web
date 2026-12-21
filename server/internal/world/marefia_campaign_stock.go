package world

import (
	"sa/server/internal/data"
	"time"
)

// Spare yellow ore stacks from the stone hunts can displace the return
// ticket or the last four doses. Use the ordinary paid village counter,
// never a raw MM stone, a flower, gear or the last stack of ore.
func (w *World) mmOreSlot(e *entity) int {
	const ore = 20240
	d := w.game.Items[ore]
	if !poolable(d) || residentReservesQuestItem(e, ore) || w.materialInPersonalPlans(e, d, nil) {
		return -1
	}
	kept := false
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || it.ID != ore || it.Pile < 1 || *it != (Item{ID: ore, Pile: it.Pile}) || !plainPoolItem(it, d) {
			continue
		}
		if _, listed := e.aiActor.resident.listedSince[it]; listed {
			continue
		}
		if !kept {
			kept = true
			continue
		}
		return i
	}
	return -1
}

// A completed hunt can leave one prepaid single for each earlier
// village. Keep those tickets intact at the counter instead of losing
// the last healing slots. Dana, Ford and home travel stay on the owner.
func (w *World) mmPastHuntTicket(e *entity, m *Pet, pool []*Item) int {
	hunt := m.Level == 70 && m.LimitLevel == 70 && w.freeBagSlots(e) < 5
	if !hunt && (m.Level < 75 || m.LimitLevel != 79 || m.Alloc != [4]int{50, 50, 50, 50} || w.freeBagSlots(e) >= 6) {
		return -1
	}
	for _, t := range [...]struct {
		id  int
		arg string
	}{{13066, "0 3400 63 48"}, {13070, "0 1400 74 104"}, {13071, "0 3300 69 51"}} {
		if hunt && (t.id != 13070 || m.Alloc[3] != 50) {
			continue
		}
		i := w.exactMarefiaFeather(e, t.id, t.arg)
		if i < 0 || residentReservesQuestItem(e, t.id) || w.countItem(e, t.id) != 1 {
			continue
		}
		it := e.inv[i]
		if *it != (Item{ID: t.id, Pile: it.Pile}) || !plainPoolItem(it, w.itemDef(it)) {
			continue
		}
		if _, listed := e.aiActor.resident.listedSince[it]; listed {
			continue
		}
		stored := false
		for _, v := range pool {
			if v != nil && v.ID == t.id {
				stored = true
				break
			}
		}
		if !stored {
			return i
		}
	}
	return -1
}

func (w *World) mmStoreOre(e *entity, m *Pet) bool {
	a := w.aiActors
	if a == nil || !a.fixedLevelingCampaign || !a.petFirstCampaign || !a.mmDiscardSurplus || !residentCampaignProfile(e) || e.floor != fishingVillage && e.floor != 2009 || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.pets == nil || e.inv == nil || e.assistTask != nil || e.assistOffer != nil || e.party != nil || e.busy() || e.window != nil || e.bus != nil || e.follow != nil || residentHasFreight(e) || e.char.Level != MaxLevel || e.char.Trans != 0 || e.eventNow(71) || !e.eventDone(70) || m == nil || (m.Level < 70 && !(m.Level >= 65 && m.LimitLevel == 70)) || m.Level >= 79 || m.Owner != e.char.ID || m.TempNo != transPetRebel || !w.hasItem(e, 19624) {
		return false
	}
	r := e.aiActor.resident
	if r.stockTrip != nil || r.script != nil || r.sharedAssist != nil || r.scriptCheckpoint != nil || r.returning || r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil || r.captureStorage != nil || r.defeats > 0 || r.petChoiceRoom != nil || r.nativeRouteID != "" || r.trainingRoute != nil || w.residentTripCommitment(e) != "" || w.residentWorkResumePending(e) {
		return false
	}
	if _, pet, why := journeyPet(e); why != "" || pet != m || !e.aiActor.mmCareOnly && (e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget) {
		return false
	}
	leave := func() bool {
		if e.floor != 2009 {
			return false
		}
		w.walkAIResident(e, stockExit)
		return true
	}
	if w.freeBagSlots(e) >= 10 || m.Level < 70 && w.freeBagSlots(e) >= 5 || w.now().Before(r.stockRetry) {
		return leave()
	}
	pool := parsePool(e.char.Pool)
	if poolString(pool) != e.char.Pool || len(pool) >= itemPoolLimit(e) {
		return leave()
	}
	// A repeat visit or a reloaded campaign must not gradually occupy
	// the whole store. Count existing stacks too, regardless of origin.
	rows := 0
	for _, item := range pool {
		if item != nil && item.ID == 20240 {
			rows++
		}
	}
	i := w.mmPastHuntTicket(e, m, pool)
	ticket := i >= 0
	if !ticket {
		i = w.mmSpareBottle(e, m, pool)
	}
	bottle := !ticket && i >= 0
	// Re-use ordinary medicine before buying more. At the last shelf
	// slot, draw only to make room for a verified exchange. Replan
	// each operation so a second request cannot use stale indices.
	draw := -1
	last := len(pool)+1 == itemPoolLimit(e)
	if last && (ticket || bottle) || !last && w.freeBagSlots(e) >= 4 {
		draw = w.mmStoredDose(e, m, pool)
	}
	if last && draw < 0 {
		return leave()
	}
	ration := false
	if !ticket && !bottle && draw < 0 {
		i = w.mmSurplusSupply(e, m, pool)
		if i >= 0 {
			ration = e.inv[i].ID == 1501
			bottle = !ration
		}
	}
	if !ticket && !bottle && !ration && draw < 0 {
		i = w.mmOreSlot(e)
		if rows >= 4 || i < 0 {
			return leave()
		}
	}
	n, _ := w.stockCounter(e)
	if n == nil {
		return leave()
	}
	cost := poolCost(n.npc.Arg)
	if cost > defaultPoolCost || cost+19000 > w.residentDiscretionaryGold(e) {
		return leave()
	}
	e.aiActor.goal = "MM 专训 · 寄存富余黄宝石矿，预留补给位置"
	if ration {
		e.aiActor.goal = "MM 专训 · 寄存多余的普通体力药，保留本段治疗量"
	}
	if bottle {
		e.aiActor.goal = "MM 专训 · 寄存富余气瓶，为回复药和往返票留位"
	}
	if ticket {
		e.aiActor.goal = "MM 专训 · 寄存已结束猎场的单人羽毛，预留补给位置"
	}
	if draw >= 0 {
		e.aiActor.goal = "MM 专训 · 取回专训所需的普通体力药"
	}
	if e.floor == fishingVillage {
		w.walkAIResident(e, stockEntrance)
		if e.floor == 2009 {
			r.training.gateLayover = false
		}
		return true
	}
	if counter := residentCounter(n); !counter.reached(e.x, e.y) {
		w.walkAIResident(e, counter)
		return true
	}
	w.face(e, n)
	if draw >= 0 {
		if !w.drawItem(e, draw, pool) {
			r.stockRetry = w.now().Add(time.Minute)
			return leave()
		}
	} else if w.poolItem(e, n, i, pool) != "" {
		r.stockRetry = w.now().Add(time.Minute)
		return leave()
	}
	w.recordAIProfile(e.aiActor, "道具寄放店", e.aiActor.goal)
	w.saveAIActor(e)
	return true
}

// Keep at least one energy bottle for the final practice leg. When the bag
// cannot fit both fares, four healing doses and a spare slot, bank
// at most three plain spare bottles of each strength at the paid counter.
func (w *World) mmSpareBottle(e *entity, m *Pet, pool []*Item) int {
	if m.Level < 75 || m.Level >= 79 || m.LimitLevel != 79 || m.Alloc != [4]int{50, 50, 50, 50} ||
		residentReservesQuestItem(e, 1511) {
		return -1
	}
	need := 1 + max(0, 4-w.kelDoses(e))
	if w.campaignFordSlot(e) < 0 {
		need++
	}
	if w.campaignDanaSlot(e) < 0 {
		need++
	}
	if w.freeBagSlots(e) >= need {
		return -1
	}
	stored := map[int]int{}
	for _, it := range pool {
		if it != nil && (it.ID == 1511 || it.ID == 1512) {
			stored[it.ID] += it.count()
		}
	}
	plain := 0
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || (it.ID != 1511 && it.ID != 1512) || residentReservesQuestItem(e, it.ID) || it.count() != 1 || *it != (Item{ID: it.ID, Pile: it.Pile}) ||
			!isEnergyRecovery(w.itemDef(it)) || !plainPoolItem(it, w.itemDef(it)) {
			continue
		}
		if _, listed := e.aiActor.resident.listedSince[it]; listed {
			continue
		}
		plain++
		if plain > 1 && stored[it.ID] < 3 {
			return i
		}
	}
	return -1
}

// Keep room for fare and drops after unlocking the next cave or
// finishing a color. Never bank active stones or a listed supply.
func (w *World) mmSurplusSupply(e *entity, m *Pet, pool []*Item) int {
	if m.LimitLevel != 70 || w.freeBagSlots(e) >= 5 || m.Level < 65 || m.Level > 70 {
		return -1
	}
	// Drops on the way from 65 to 70 can fill the slots that were
	// free when leaving the village. Bank only the surplus above four
	// treatments for hunting, even if the previous leg stored three.
	// A spare shelf is reserved by mmStoreOre. Never bank raw stones.
	if m.Level < 70 {
		if w.kelDoses(e) <= 6 {
			return -1
		}
		return w.mmBankableSupply(e, pool, 1501, 3)
	}
	if w.kelDoses(e) > 4 {
		if i := w.mmBankableSupply(e, pool, 1501, 6); i >= 0 {
			return i
		}
	}
	// Even before the wind hunt ends, a full bag with unprocessed
	// stones must be able to free one slot for the necklace.
	if trainingBottles(w, e) <= 4 || m.Alloc[3] != 50 && (w.freeBagSlots(e) != 0 || !w.mmPendingStone(e)) {
		return -1
	}
	return w.mmBankableSupply(e, pool, 1512, 3)
}

func (w *World) mmBankableSupply(e *entity, pool []*Item, id, limit int) int {
	if residentReservesQuestItem(e, id) {
		return -1
	}
	stored := 0
	for _, it := range pool {
		if it != nil && (it.ID == id || id == 1512 && it.ID == 1511) {
			stored += it.count()
		}
	}
	if stored >= limit {
		return -1
	}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || it.ID != id || it.count() != 1 || *it != (Item{ID: id, Pile: it.Pile}) || !plainPoolItem(it, w.itemDef(it)) {
			continue
		}
		if _, listed := e.aiActor.resident.listedSince[it]; !listed {
			return i
		}
	}
	return -1
}

func (w *World) mmStoredDose(e *entity, m *Pet, pool []*Item) int {
	if m.Level < 75 || m.Level >= 79 || m.LimitLevel != 79 || m.Alloc != [4]int{50, 50, 50, 50} ||
		w.freeBagSlots(e) == 0 || w.kelDoses(e) >= 4 || residentReservesQuestItem(e, 1501) {
		return -1
	}
	for i, it := range pool {
		if it == nil || it.ID != 1501 || it.count() != 1 || *it != (Item{ID: 1501, Pile: it.Pile}) {
			continue
		}
		if d := w.itemDef(it); d != nil && plainPoolItem(it, d) && isBattleRecovery(d) && argNum(d.Argument, "体", 0) == 200 {
			return i
		}
	}
	return -1
}
