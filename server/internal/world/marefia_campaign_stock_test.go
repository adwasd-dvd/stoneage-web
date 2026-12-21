package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestMMStoreOre(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.aiActor.mmCareOnly = true
			e.char.Gold = 50000
			for i := 10; i < data.ItemSlots-8; i++ {
				e.inv[i] = &Item{ID: 19626, Pile: 1}
			}
			e.inv[10] = &Item{ID: 20240, Pile: 6}
			e.inv[11] = &Item{ID: 20240, Pile: 2}
			if w.mmStoreOre(e, m) {
				t.Error("implicit deposit")
			}
			w.EnableMMSurplusCleanup()
			e.inv[11].QuestReward = true
			if w.mmOreSlot(e) >= 0 {
				t.Error("reward")
			}
			e.inv[11].QuestReward = false
			e.aiActor.resident.listedSince = map[*Item]time.Time{e.inv[11]: w.now()}
			if w.mmOreSlot(e) >= 0 {
				t.Error("ore offered for sale")
			}
			delete(e.aiActor.resident.listedSince, e.inv[11])
			for _, lv := range []int{69, 79} {
				m.Level = lv
				if w.mmStoreOre(e, m) {
					t.Error("unexpected storage at level", lv)
				}
			}
			m.Level = 70
			e.aiActor.mmCareOnly = false
			if w.mmStoreOre(e, m) {
				t.Error("missing veteran binding")
			}
			e.aiActor.mmCareOnly = true
			e.char.Gold = 18999
			if w.mmStoreOre(e, m) {
				t.Error("travel reserve")
			}
			e.char.Gold = 50000
			for _, tc := range []struct{ rows, id int }{{4, 20240}, {itemPoolLimit(e) - 1, 1501}} {
				var inventory []*Item
				for range tc.rows {
					inventory = append(inventory, &Item{ID: tc.id, Pile: 1})
				}
				e.char.Pool = poolString(inventory)
				if w.mmStoreOre(e, m) {
					t.Error("storage reserve", tc)
				}
			}
			e.char.Pool = ""
			if w.mmOreSlot(e) != 11 {
				t.Error("ordinary duplicate not recognized", poolable(g.Items[20240]), residentReservesQuestItem(e, 20240), w.materialInPersonalPlans(e, g.Items[20240], nil))
				return
			}
			n, _ := w.stockCounter(e)
			if n == nil {
				t.Error("village clerk")
				return
			}
			fee := poolCost(n.npc.Arg)
			for j := 0; j < 200 && e.inv[11] != nil; j++ {
				e.stepTokens = StepBurst
				if !w.mmStoreOre(e, m) {
					t.Error("no deposit", fee, e.floor, e.x, e.y)
					return
				}
			}
			pool := parsePool(e.char.Pool)
			if e.char.Gold != 50000-fee || e.inv[10] == nil || e.inv[11] != nil || len(pool) != 1 || pool[0].ID != 20240 || pool[0].count() != 2 || w.mmOreSlot(e) >= 0 {
				t.Errorf("invalid deposit fee=%d gold=%d pool=%d", fee, e.char.Gold, len(pool))
			}
		})
	})
}

func TestMMStorePastHuntTickets(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMSurplusCleanup()
			e.aiActor.mmCareOnly = true
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			for i := 10; i < data.ItemSlots-2; i++ {
				e.inv[i] = &Item{ID: 19626, Pile: 1}
			}
			for k, id := range []int{13065, 13067, 13062, 13066, 13070, 13071} {
				e.inv[10+k] = w.newItem(g.Items[id])
			}
			m.Level, m.LimitLevel = 76, 79
			if w.mmPastHuntTicket(e, m, nil) >= 0 {
				t.Fatal("not full yet")
			}
			m.Alloc = [4]int{50, 50, 50, 50}
			if got := w.mmPastHuntTicket(e, m, nil); got != 13 {
				t.Fatalf("first eligible ticket %d", got)
			}
			e.inv[13].QuestReward = true
			e.aiActor.resident.listedSince = map[*Item]time.Time{e.inv[14]: w.now()}
			if got := w.mmPastHuntTicket(e, m, nil); got != 15 {
				t.Fatalf("protected ticket %d", got)
			}
			if w.mmPastHuntTicket(e, m, []*Item{{ID: 13071, Pile: 1}}) >= 0 {
				t.Fatal("duplicate or current route")
			}
			for i := 16; i < 20; i++ {
				e.inv[i] = w.newItem(g.Items[1511])
			}
			if got := w.mmSpareBottle(e, m, nil); got != 17 {
				t.Errorf("spare %d", got)
			}
			e.inv[17].QuestReward = true
			e.inv[18].QuestReward = true
			e.aiActor.resident.listedSince[e.inv[19]] = w.now()
			if w.mmSpareBottle(e, m, nil) >= 0 {
				t.Error("protected or listed bottle")
			}
			e.inv[18].QuestReward = false
			if w.mmSpareBottle(e, m, []*Item{{ID: 1511, Pile: 3}}) >= 0 {
				t.Error("duplicate deposit")
			}
			e.inv[22], e.inv[23], e.inv[24] = nil, nil, nil
			if w.mmSpareBottle(e, m, nil) >= 0 {
				t.Error("unneeded deposit")
			}

		})
	})
}

func TestMMHuntRationRoom(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			m.Level, m.LimitLevel, m.Alloc = 70, 70, [4]int{24, 26, 27, 24}
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				e.inv[i] = &Item{ID: 19626, Pile: 1}
			}
			for i := 10; i < 17; i++ {
				e.inv[i] = w.newItem(g.Items[1501])
			}
			e.inv[data.ItemSlots-1], e.inv[data.ItemSlots-2] = nil, nil
			e.inv[10].QuestReward = true
			e.aiActor.resident.listedSince = map[*Item]time.Time{e.inv[11]: w.now()}
			pool := []*Item{w.newItem(g.Items[1501]), w.newItem(g.Items[1501]), w.newItem(g.Items[1501])}
			for i := 12; i < 15; i++ {
				if slot := w.mmSurplusSupply(e, m, pool); slot != i {
					t.Fatalf("slot %d want %d", slot, i)
				}
				pool = append(pool, e.inv[i])
				e.inv[i] = nil
			}
			if w.freeBagSlots(e) != 5 || w.kelDoses(e) != 4 || w.mmSurplusSupply(e, m, nil) >= 0 {
				t.Fatal("hunt reserve")
			}
			e.inv[12] = w.newItem(g.Items[1501])
			if w.mmSurplusSupply(e, m, pool) >= 0 {
				t.Fatal("exceeded total bank limit")
			}
			e.inv[12] = nil
			e.inv[13] = &Item{ID: 19626, Pile: 1}
			if w.mmSurplusSupply(e, m, nil) >= 0 {
				t.Fatal("stored a required dose")
			}
		})
	})
}

func TestMMStoreIntermediate(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMSurplusCleanup()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.aiActor.mmCareOnly = true
			e.char.Gold = 70000
			m.Level, m.LimitLevel = 65, 70
			for j := 10; j < data.ItemSlots; j++ {
				e.inv[j] = &Item{ID: 19626, Pile: 1}
			}
			for j := 10; j < 18; j++ {
				e.inv[j] = &Item{ID: 1501, Pile: 1}
			}
			if !w.deferTrainingForMM(e) || w.mmSurplusSupply(e, m, nil) != 10 {
				t.Fatal("full bag handed the duty to another trainee")
			}
			e.inv[10].QuestReward = true
			e.aiActor.resident.listedSince = map[*Item]time.Time{e.inv[11]: w.now()}
			if i := w.mmSurplusSupply(e, m, nil); i != 12 {
				t.Fatal("selected protected ration", i)
			}
			for j := 10; j < 18; j++ {
				e.inv[j] = &Item{ID: 1512, Pile: 1}
			}
			e.inv[18] = w.newItem(g.Items[13070])
			m.Level, m.Alloc = 70, [4]int{27, 25, 24, 49}
			// The filler here is unprocessed water stone, not inert
			// baggage. The full-bag exception may store a bottle for
			// socketing, but never the still-needed wind ticket.
			if w.mmPastHuntTicket(e, m, nil) >= 0 || w.mmSurplusSupply(e, m, nil) != 10 {
				t.Fatal("full bag did not protect the wind ticket or make room for water")
			}
			m.Alloc[0] = 50
			if w.mmSurplusSupply(e, m, nil) >= 0 {
				t.Fatal("stored for completed water")
			}
			m.Alloc[0] = 27
			e.inv[19] = nil
			if w.mmPastHuntTicket(e, m, nil) >= 0 || w.mmSurplusSupply(e, m, nil) >= 0 {
				t.Fatal("stored supplies despite available socket space")
			}
			e.inv[19] = &Item{ID: 19626, Pile: 1}
			m.Alloc[3]++
			if w.mmPastHuntTicket(e, m, nil) != 18 || w.mmSurplusSupply(e, m, nil) != 10 {
				t.Fatal("could not make room for fire")
			}
			if w.mmSurplusSupply(e, m, []*Item{{ID: 1511, Pile: 2}, {ID: 1512, Pile: 1}}) >= 0 {
				t.Fatal("exceeded shared storage cap")
			}
			for i := 10; i < 14; i++ {
				e.inv[i] = nil
			}
			if w.mmSurplusSupply(e, m, nil) >= 0 {
				t.Fatal("did not retain four bottles")
			}
		})
	})
}

func TestMMDeepPracticeClinic(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			e.aiActor.mmCareOnly = true
			m.Level, m.LimitLevel = 65, 70
			c := w.fishingResidentCircuit()
			n := w.careNurse(c)
			if n == nil {
				t.Error("missing nurse")
				return
			}
			w.placeOnFloor(e, c.clinicFloor, c.nurse.x, c.nurse.y, 0)
			hp, mp := w.maxHPMP(e)
			e.char.HP, e.char.MP, e.char.Gold = hp*86/100, mp, 70000
			m.HP = w.petMaxHP(m) * 88 / 100
			fee := healerCost(e, n, true, false) // Full MP and pet care are free.
			if !w.prepareMMIsland(e, m) || e.char.HP >= 0 && e.char.HP < hp || m.HP != w.petMaxHP(m) || e.char.Gold != 70000-fee {
				t.Errorf("preflight treatment: hp=%d/%d pet=%d/%d paid=%d want=%d", e.char.HP, hp, m.HP, w.petMaxHP(m), 70000-e.char.Gold, fee)
			}
		})
	})
}

func TestMMFinalStockExchange(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMSurplusCleanup()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.aiActor.mmCareOnly = true
			e.char.Gold = 70000
			m.Level, m.LimitLevel, m.Alloc = 75, 79, [4]int{50, 50, 50, 50}
			for j := 10; j < data.ItemSlots-3; j++ {
				e.inv[j] = &Item{ID: 19626, Pile: 1}
			}
			for j, id := range []int{13066, 13071, 1501, 1501, 1511} {
				e.inv[10+j] = w.newItem(g.Items[id])
			}
			pool := make([]*Item, itemPoolLimit(e)-1)
			for j := range pool {
				pool[j] = w.newItem(g.Items[1512])
			}
			if w.mmStoredDose(e, m, pool) >= 0 {
				t.Error("unrelated supply")
			}
			pool[0], pool[1] = w.newItem(g.Items[1501]), w.newItem(g.Items[1501])
			pool[0].QuestReward = true
			if got := w.mmStoredDose(e, m, pool); got != 1 {
				t.Error("protected dose", got)
			}
			pool[0].QuestReward = false
			e.char.Pool = poolString(pool)
			n, _ := w.stockCounter(e)
			if n == nil {
				t.Error("missing clerk")
				return
			}
			for j := 0; j < 240; j++ {
				e.stepTokens = StepBurst
				if !w.mmStoreOre(e, m) {
					break
				}
			}
			if w.freeBagSlots(e) != 3 || w.kelDoses(e) != 4 || w.hasItem(e, 13066) || w.hasItem(e, 13071) || len(parsePool(e.char.Pool)) != len(pool) || e.char.Gold != 70000-2*poolCost(n.npc.Arg) {
				t.Errorf("room=%d stock=%d tickets=%d pool=%d paid=%d", w.freeBagSlots(e), w.kelDoses(e), w.countItem(e, 13066)+w.countItem(e, 13071), len(parsePool(e.char.Pool)), 70000-e.char.Gold)
			}
		})
	})
}

func TestMMLandingRoom(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			e.aiActor.mmCareOnly = true
			m.Level, m.LimitLevel, m.Alloc = 75, 79, [4]int{50, 50, 50, 50}
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				e.inv[i] = &Item{ID: 19626, Pile: 1}
			}
			for i, id := range []int{13045, 13047, 1501, 1501, 1501, 1501, 1511} {
				e.inv[10+i] = w.newItem(g.Items[id])
			}
			if w.freeBagSlots(e) != 0 || !w.mmLandingRoom(e) || e.inv[11] == nil || w.freeBagSlots(e) != 0 {
				t.Fatal("landing preview")
			}
			for _, j := range []int{10, 11, 12, 16} {
				old := e.inv[j]
				e.inv[j] = &Item{ID: 19626, Pile: 1}
				if w.mmLandingRoom(e) {
					t.Fatal("unsafe landing", j)
				}
				e.inv[j] = old
			}
			e.inv[11].Pile = 2
			if w.mmLandingRoom(e) {
				t.Fatal("still full on arrival")
			}
		})
	})
}

func TestMMReturnSocketFirst(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMSurplusCleanup()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.aiActor.mmCareOnly = true
			for i := 10; i < data.ItemSlots; i++ {
				e.inv[i] = w.newItem(g.Items[19628])
			}
			for i := 10; i < 17; i++ {
				e.inv[i] = w.newItem(g.Items[1512])
			}
			e.inv[10].QuestReward = true
			e.aiActor.resident.listedSince = map[*Item]time.Time{e.inv[11]: w.now()}
			if !w.mmPendingStone(e) || w.mmSurplusSupply(e, m, nil) != 12 {
				t.Fatal("no necklace room")
			}
			r := e.aiActor.resident
			r.spendRoom = &residentSpendRoom{until: w.now().Add(time.Minute)}
			if w.stepResidentSpendRoom(e) || r.spendRoom != nil || w.commitResidentExchange(e, &residentExchangeOffer{kind: "pet"}, "", "", "") {
				t.Fatal("optional exchange displaced socketing")
			}
			e.inv[12] = nil
			if w.mmSurplusSupply(e, m, nil) >= 0 {
				t.Fatal("stored more than one bottle")
			}
			e.aiActor.mmCareOnly = false
			if w.mmPendingStone(e) {
				t.Fatal("no active training")
			}
			e.aiActor.mmCareOnly = true
			m.Alloc[3] = 50
			if w.mmPendingStone(e) {
				t.Fatal("surplus wind stone")
			}
		})
	})
}

func TestMMDoorRation(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 31701, 29, 45, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMSurplusCleanup()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.aiActor.mmCareOnly = true
			m.Level, m.LimitLevel = 65, 65
			m.HP = w.petMaxHP(m)
			for i := 10; i < data.ItemSlots-1; i++ {
				e.inv[i] = w.newItem(g.Items[1501])
			}
			e.inv[10] = w.newItem(g.Items[13045])
			e.inv[11].QuestReward = true
			if w.mmDoorRation(e, m) {
				t.Fatal("unneeded heal")
			}
			hp, _ := w.maxHPMP(e)
			e.char.HP = hp * 80 / 100
			if !w.mmDoorRation(e, m) || e.char.HP <= hp*80/100 || w.freeBagSlots(e) != 2 || e.inv[10] == nil || e.inv[11] == nil {
				t.Fatal("did not open the missing landing slot")
			}
			e.char.HP = hp * 80 / 100
			if w.mmDoorRation(e, m) {
				t.Fatal("second unnecessary ration")
			}
			e.inv[data.ItemSlots-1] = w.newItem(g.Items[1501])
			e.aiActor.mmCareOnly = false
			if w.mmDoorRation(e, m) {
				t.Fatal("unbound trainee")
			}
		})
	})
}

func TestMMTravelBottles(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			o := w.energySupplyOffer(e, fishingClinic, 1500, 100, 3)
			if o.shop == nil || o.good.def.ID != 1511 || o.count != 2 {
				t.Fatal("ordinary two-bottle quote")
			}
			gold, free := e.char.Gold, w.freeBagSlots(e)
			big := w.mmTravelBottles(e, o, 1500, o.count)
			if big.shop != o.shop || big.count != o.count || big.good.def.ID != 1512 || big.good.price*big.count > 1500 || w.freeBagSlots(e) != free || e.char.Gold != gold {
				t.Fatal("wrong quote or side effect", big.good.def.ID, big.good.price)
			}
			if limited := w.mmTravelBottles(e, o, big.good.price*2-1, o.count); limited.good.def.ID != 1511 {
				t.Error("short on last bottle")
			}
			if empty := w.mmTravelBottles(e, residentSupplyPurchase{}, 1500, 2); empty.shop != nil {
				t.Error("no quote")
			}
		})
	})
}

func TestMMFinalFieldReserve(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 30007, 15, 5, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			e.aiActor.mmCareOnly = true
			m.Level, m.LimitLevel, m.Alloc = 78, 79, [4]int{50, 50, 50, 50}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			m.HP = w.petMaxHP(m)
			e.inv[10], e.inv[11] = w.newItem(g.Items[13045]), w.newItem(g.Items[1501])
			if !w.mmFinalSupplied(e) || w.prepareMMIsland(e, m) {
				t.Fatal("recalled despite a usable charge and a ration")
			}
			e.char.MP = 1
			if w.mmFinalSupplied(e) {
				t.Fatal("ignored exhausted reserve")
			}
			e.inv[12] = w.newItem(g.Items[1512])
			if !w.mmFinalSupplied(e) {
				t.Fatal("rejected refill")
			}
			e.inv[10] = nil
			if w.mmFinalSupplied(e) {
				t.Fatal("no return ticket")
			}
			e.inv[10] = w.newItem(g.Items[13045])
			m.Alloc[2]--
			if w.mmFinalSupplied(e) {
				t.Fatal("unfinished MM")
			}
			m.Alloc[2]++
			at := *e
			at.floor = 30004
			at.x, at.y = 48, 4
			if w.mmFinalSupplied(&at) {
				t.Fatal("relaxed preflight via copied position")
			}
			e.inv[11] = nil
			if w.mmFinalSupplied(e) {
				t.Fatal("no rations")
			}
		})
	})
}

func TestMMFourthDose(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			e.aiActor.mmCareOnly = true
			m.Level, m.LimitLevel, m.Alloc = 76, 79, [4]int{50, 50, 50, 50}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			m.HP = w.petMaxHP(m)
			e.char.Gold = 80000
			for i := 10; i < data.ItemSlots-2; i++ {
				e.inv[i] = w.newItem(g.Items[19628])
			}
			for i, id := range []int{13045, 1501, 1501, 1501, 1512, 1512} {
				e.inv[10+i] = w.newItem(g.Items[id])
			}
			o := w.campSupplyReserve(e, m, 1)
			if o.shop == nil || o.count != 1 || w.kelDoses(e) != 3 || w.freeBagSlots(e) != 2 {
				t.Error("missing fourth-dose offer", o.count, w.kelDoses(e), w.freeBagSlots(e))
				return
			}
			dose := w.mmFourthDose(e, o)
			if dose.shop != o.shop || dose.good.def.ID != 1501 || dose.good.price != 50 || dose.count != 1 {
				t.Error("short dose at the last slot")
				return
			}
			goal := residentCounter(o.shop)
			w.placeOnFloor(e, fishingClinic, goal.x, goal.y, 0)
			if !w.prepareMMIsland(e, m) || w.kelDoses(e) != 4 || w.freeBagSlots(e) != 1 || e.char.Gold != 80000-50 || w.campaignFordSlot(e) < 0 {
				t.Error("failed to preserve the paid leg", w.kelDoses(e), w.freeBagSlots(e), e.char.Gold)
			}
		})
	})
}
