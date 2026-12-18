package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentStockWaterHerb(t *testing.T) {
	for _, kind := range []string{"closed", "paused", "resume", "new plan", "current"} {
		t.Run(kind, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				e.setEventDone(4)
				e.char.Gold, e.char.Level, e.char.HP = 2000, 102, -1
				w.Rules.DropRate = 1
				w.aiActors.workLedger = residentLedgerOn
				p := &activities.Script{ID: "underwater", RequiredItems: []int{waterBreathHerb}}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				bid := residentBid{Goal: "script", Script: p.ID}
				key := "script:" + p.ID
				l := &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:stock", Reason: residentBlockGold, NeedGold: 8102, RetryAfter: now.Add(time.Hour)}}}
				r.workLedger = l
				e.inv = &inventory{}
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					e.inv[i] = w.newItem(g.Items[waterBreathHerb])
					e.inv[i].QuestReward = i >= data.EquipSlots+4
				}
				herb := activities.ContractItem{ID: waterBreathHerb}
				switch kind {
				case "paused", "closed":
					l.Entries = []residentWorkEntry{{Key: key, Tier: residentTierShort, Status: residentWorkDone}}
					l.Blocked = append(l.Blocked, residentWorkBlock{Key: key, Reason: residentBlockItem, NeedItem: herb, NeedCount: 5, Released: *now})
					if kind == "paused" {
						l.Entries[0].Status = residentWorkPaused
					}
				case "resume":
					l.Resume = &residentWorkResume{Key: key, Bid: bid, Deadline: now.Add(time.Minute)}
				case "current":
					r.intent = residentIntent{Goal: "script", Ranking: &[13]residentBid{bid}}
				}
				gold, bag := e.char.Gold, e.inv.String()
				plan, ok := w.planResidentStock(e, nil)
				if kind != "closed" && kind != "new plan" {
					if ok {
						t.Error("personal plan lost its water herbs")
					}
					return
				}
				if !ok || len(plan.deposit) != 2 || !w.startResidentStock(e, nil) {
					t.Error("no herb trip")
					return
				}
				changed := false
				for range 180 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if kind == "new plan" && e.floor == 2009 && !changed {
						l.Resume = &residentWorkResume{Key: key, Bid: bid, Deadline: now.Add(time.Minute)}
						changed = true
					}
					w.stepAIResident(e)
					if r.stockTrip == nil && (changed || e.floor == fishingOutskirts) {
						break
					}
				}
				if kind == "new plan" {
					if !changed || e.floor != fishingVillage || e.char.Gold != gold || e.inv.String() != bag || e.char.Pool != "" {
						t.Error("new demand did not cancel storage")
					}
					return
				}
				if w.poolItemCount(e, herb) != 2 || w.freeBagSlots(e) != 2 || e.char.Gold != gold-plan.fee || e.floor != fishingOutskirts || w.stockSpare(e, nil, nil) >= 0 {
					t.Errorf("storage failed pool=%d free=%d floor=%d", w.poolItemCount(e, herb), w.freeBagSlots(e), e.floor)
				}
			})
			if w.Panics() != 0 {
				t.Error("simulation panic")
			}
		})
	}
}
