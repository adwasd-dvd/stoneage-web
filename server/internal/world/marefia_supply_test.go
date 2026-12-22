package world

import (
	"fmt"
	"testing"
)

func TestResidentMarefiaFinalBow(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		e.char.Level, e.char.Charm = 75, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(4)
		e.setEventDone(70)
		p.resident.training.points = 2000
		m := w.petFromEnemy(w.game.Battle.Enemies[1479])
		m.bindMarefiaOwner(e.char.ID)
		m.Level, m.LimitLevel, m.HP = 75, 79, 1
		e.pets.Pets[0], e.pets.Battle = m, 0
		w.addItem(e.inv, w.newItem(w.game.Items[19624]))
		open, _ := w.residentSpendCandidates(e, 2000)
		bow := w.marefiaFinalBow(e, open)
		if bow == nil || bow.price != 200 {
			use, why := w.residentItemUse(e, w.game.Items[24140])
			t.Fatal("no candidate", use, why, len(open), m.TempNo)
		}
		cheap, _ := w.residentSpendCandidates(e, 199)
		if w.marefiaFinalBow(e, cheap) != nil {
			t.Fatal("over budget")
		}
		m.Away = true
		if w.marefiaFinalBow(e, open) != nil {
			t.Fatal("away")
		}
		m.Away = false
		m.Guard = true
		if w.marefiaFinalBow(e, open) != nil {
			t.Fatal("guard")
		}
		m.Guard = false
		m.CommissionID = 1
		if w.marefiaFinalBow(e, open) != nil {
			t.Fatal("commission")
		}
		m.CommissionID = 0
		other := *m
		e.pets.Pets[1] = &other
		if w.marefiaFinalBow(e, open) != nil {
			t.Fatal("ambiguous")
		}
		e.pets.Pets[1] = nil
		m.Level = 79
		if w.marefiaFinalBow(e, open) != nil {
			t.Fatal("finished")
		}
		m.Level = 75
		// Simulate an inlaid low-value weapon. It can heal for free, but
		// the resident will not downgrade the current weapon to wear it.
		weak := w.newItem(w.game.Items[2494])
		weak.Magic = &[2]int{bow.item.MagicID, 0}
		main := residentGearSlot(e, bow.item, w.residentItemValue)
		e.inv[main] = weak
		if !w.finalMarefiaReady(e) {
			t.Fatal("fixture has no healing")
		}
		// Even the inlaid spirit counts toward the weapon's score. Use
		// a level-75 club that actually outranks it before buying the bow.
		e.inv[main] = w.newItem(w.game.Items[20456])
		if w.canEquip(e, e.inv[main], main) != nil || w.residentItemValue(weak) >= w.residentItemValue(e.inv[main]) {
			t.Fatal("expected a legal weapon stronger than the inlaid club")
		}
		if w.canEquip(e, weak, main) != nil || w.addItem(e.inv, weak) < 0 || w.equipResidentLoot(e) || w.marefiaFinalBow(e, open) != bow {
			t.Fatal("unwanted downgrade")
		}
		before := p.resident.ledger.Spent
		if !w.stepResidentBehaviorSpend(e) || !w.hasItem(e, 24140) || p.resident.ledger.Spent-before != 200 || p.resident.ledger.ItemSpent != 200 {
			t.Fatal("exchange", p.resident.ledger.Items, before, p.resident.ledger.Spent)
		}
		if w.marefiaFinalBow(e, open) != nil || !w.equipResidentLoot(e) || !w.finalMarefiaReady(e) || w.marefiaFinalBow(e, open) != nil {
			t.Fatal("equip or duplicate")
		}
		mp := e.char.MP
		slot, _, _ := w.residentHealingSpirit(e, 390, mp, false, true)
		w.magicUseField(e, slot, 1)
		if m.HP <= 1 || e.char.MP != mp {
			t.Fatal("healing", m.HP, mp, e.char.MP)
		}
	})
}

func TestMarefiaSupplyShops(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := &entity{inv: &inventory{}, pets: parsePets("")}
		e.char.Gold = 30800
		for _, s := range []struct{ floor, x, y, id, price, qty int }{
			{7406, 24, 13, 1506, 1000, 24}, {7406, 24, 13, 1513, 350, 8},
			{5001, 25, 12, 13065, 2000, 1}, {5106, 16, 12, 13067, 2000, 1},
		} {
			before := e.char.Gold
			for _, n := range w.floors[s.floor] {
				if n.npc == nil || n.hidden() || n.npc.Function != "ItemShop" || n.x != s.x || n.y != s.y {
					continue
				}
				for i, g := range w.buyerShopGoods(e, n) {
					if g.def.ID == s.id && g.price == s.price && g.fame < 0 && i < len(w.npcShopGoods(n)) {
						if !w.shopBuy(e, n, fmt.Sprintf("%d|%d", i+1, s.qty)) {
							t.Fatal("shop", s)
						}
						break
					}
				}
			}
			if before-e.char.Gold != s.price*s.qty || w.countItem(e, s.id) != s.qty {
				t.Fatal("receipt", s)
			}
		}
	})
}
