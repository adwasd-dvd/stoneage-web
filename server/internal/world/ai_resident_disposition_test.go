package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func fillDispositionBag(e *entity, free int) {
	e.inv = &inventory{}
	for i := data.EquipSlots; i < data.ItemSlots-free; i++ {
		e.inv[i] = &Item{ID: 2414, QuestReward: true}
	}
}

func TestResidentDispositionMaterialCounterRechecksCommitments(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		e.char.Gold = 150
		fillDispositionBag(e, 15)
		const bag = data.EquipSlots
		e.inv[bag], e.inv[bag+1] = &Item{ID: 1572, Pile: 4}, &Item{ID: 1572, Pile: 4}
		r := e.aiActor.resident
		step, ok := w.planResidentDisposition(e, 16)
		offer := step.offer
		if !ok || offer.shop == nil || offer.count != 4 || offer.total <= 0 || offer.shop.floor != r.circuit.marketFloor {
			t.Errorf("expected quote for one whole stack from the village market, got %+v", offer)
			return
		}
		for i := 0; i < 200 && (!residentCounter(offer.shop).reached(e.x, e.y) || e.floor != offer.shop.floor); i++ {
			*now = now.Add(time.Second)
			if !w.stepResidentDisposition(e, 16) {
				t.Errorf("walk interrupted at %d %d,%d", e.floor, e.x, e.y)
				return
			}
		}
		if e.floor != offer.shop.floor || !residentCounter(offer.shop).reached(e.x, e.y) || e.char.Gold != 150 {
			t.Error("walk failed or sold before arrival")
			return
		}
		// A later plan needs this stock. The village quote is no longer valid.
		r.workLedger = &residentWorkLedger{Blocked: []residentWorkBlock{{NeedItem: activities.ContractItem{ID: 1572}}}}
		if w.stepResidentDisposition(e, 16) || e.char.Gold != 150 || w.countItem(e, 1572) != 8 {
			t.Error("sold committed stock")
		}
		r.workLedger = nil
		e.char.Gold = maxGold(e.char.Trans) - offer.total
		if w.stepResidentDisposition(e, 16) || w.countItem(e, 1572) != 8 {
			t.Error("partial sale to full wallet")
		}
		e.char.Gold = 150
		if !w.stepResidentDisposition(e, 16) || w.countItem(e, 1572) != 4 || w.freeBagSlots(e) != 16 || e.char.Gold != 150+offer.total || w.stepResidentDisposition(e, 16) {
			t.Errorf("sale did not settle exactly once, gold=%d free=%d", e.char.Gold, w.freeBagSlots(e))
		}
	})
}

func TestResidentDispositionDropsOnlyPlainExcessAndFindsRoom(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		e.char.Gold = 150
		fillDispositionBag(e, 14)
		const bag = data.EquipSlots
		e.inv[bag] = &Item{ID: 1585, Pile: 4}
		e.inv[bag+1] = &Item{ID: 1585, Pile: 4, QuestReward: true}
		e.inv[bag+2] = &Item{ID: 1585, Pile: 4, Name: "保留"}
		e.inv[bag+3] = &Item{ID: 21729, Pile: 4}
		if w.residentDispositionAvailable(e, 16) {
			t.Error("rewards and named items cannot substitute for the reserve")
		}
		e.inv[bag+4] = &Item{ID: 1585, Pile: 4}
		d := g.Items[1585]
		if !w.residentDispositionAvailable(e, 16) || e.inv[bag].count() != 4 || d.BlocksWalk {
			t.Error("missing safe nonblocking surplus")
			return
		}
		for _, m := range MOVE {
			w.putGround(e.floor, e.x+m[0], e.y+m[1], "item", d.Name, d.Image, &ground{item: &Item{ID: 1585}})
		}
		x, y := e.x, e.y
		if !w.stepResidentDisposition(e, 16) || e.floor != fishingVillage || max(abs(e.x-x), abs(e.y-y)) != 1 || e.inv[bag].count() != 4 {
			t.Error("did not step aside on full ground")
			return
		}
		for i := 0; i < 10 && w.residentDispositionAvailable(e, 16); i++ {
			*now = now.Add(time.Second)
			if !w.stepResidentDisposition(e, 16) {
				t.Error("promised a drop that cannot execute")
				return
			}
		}
		if e.inv[bag] != nil || e.inv[bag+4].count() != 4 || e.inv[bag+1].count() != 4 || e.inv[bag+2].count() != 4 || e.inv[bag+3].count() != 4 || w.freeBagSlots(e) != 15 || e.char.Gold != 150 {
			t.Errorf("only unprotected low-value excess may be dropped, free=%d", w.freeBagSlots(e))
		}
	})
}

func TestResidentDispositionUnsoldGearRespectsStyleAndRecipient(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p, q := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		e, b := w.placeAIActor(p, fishingVillage, 67, 61), w.placeAIActor(q, fishingVillage, 67, 62)
		e.char.Gold, b.char.Gold = 5000, 0
		e.char.HP, b.char.HP = -1, -1
		e.fs, b.fs = e.fs|fsTrade, b.fs|fsTrade
		fillDispositionBag(e, 15)
		fillDispositionBag(b, 16)
		const bag = data.EquipSlots
		for _, slot := range []int{data.SlotDeco1, data.SlotDeco2, bag} {
			e.inv[slot] = w.newItem(g.Items[1206])
			e.inv[slot].Mods[data.ModDef] += 30
			if slot != bag {
				e.inv[slot].Mods[data.ModDef] += 30
			}
		}
		p.resident.disposition.Sociability = 4
		p.resident.disposition.Style = "经商"
		if w.residentDispositionAvailable(e, 16) {
			t.Error("unlisted premium gear was released")
		}
		w.vendorSet(e, "装备", []int{0}, []int{bag}, []int{w.residentListingPrice(e, bag, g.Items[1206])})
		if e.stall == nil || w.residentDispositionAvailable(e, 16) {
			t.Error("expected protected active listing")
			return
		}
		w.vendorEnd(e)
		if w.residentDispositionAvailable(e, 16) {
			t.Error("trader did not keep its listing window")
		}
		p.resident.disposition.Style = "结伴"
		if step, ok := w.planResidentDisposition(e, 16); !ok || step.offer.shop == nil || step.peer != nil {
			t.Error("must offer to shop when recipient cannot spare room")
		}
		b.inv = &inventory{}
		e.char.Gold = 0
		if step, ok := w.planResidentDisposition(e, 16); !ok || step.offer.shop == nil || step.peer != nil {
			t.Error("resident below cash reserve must prefer a paid offer")
		}
		e.char.Gold = 5000
		if step, ok := w.planResidentDisposition(e, 16); !ok || step.peer != b || !w.stepResidentDisposition(e, 16) || e.inv[bag] != nil || e.char.Gold != 5000 || b.char.Gold != 0 ||
			b.inv[data.SlotDeco1] == nil && b.inv[data.SlotDeco2] == nil {
			t.Error("unsold spare did not reach a nearby poor resident who can use it")
		}
	})
}

func TestResidentDispositionRationReserveAndPendingWork(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		e.char.Gold = 0
		fillDispositionBag(e, 14)
		const bag = data.EquipSlots
		for i := 0; i < residentMeatReserve+1; i++ {
			e.inv[bag+i] = w.newItem(g.Items[1234])
		}
		e.inv[bag+residentMeatReserve].QuestReward = true
		if w.residentDispositionAvailable(e, 16) {
			t.Error("quest meat counted towards the ration reserve")
		}
		e.inv[bag+residentMeatReserve].QuestReward = false
		if step, ok := w.planResidentDisposition(e, 16); !ok || step.offer.shop == nil || step.offer.count != 1 {
			t.Error("uncommitted fifth ration should be offered to a buyer")
		}
		r := e.aiActor.resident
		r.workLedger = &residentWorkLedger{Blocked: []residentWorkBlock{{NeedItem: activities.ContractItem{ID: 1234}}}}
		if w.stepResidentDisposition(e, 16) || w.countItem(e, 1234) != residentMeatReserve+1 {
			t.Error("committed rations must remain available to original job")
		}
	})
}
