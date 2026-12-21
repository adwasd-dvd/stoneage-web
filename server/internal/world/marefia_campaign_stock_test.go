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
