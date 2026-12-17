package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentStock(t *testing.T) {
	for _, kind := range []string{"forage", "withdraw", "no budget", "full pool", "shadow", "gap closed", "protected", "invalid pool"} {
		t.Run(kind, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				e.setEventDone(4)
				e.char.Gold, e.char.Level, e.char.HP = 2000, 102, -1
				w.Rules.DropRate = 1
				w.aiActors.workLedger = residentLedgerOn
				r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:stock", Reason: residentBlockGold, NeedGold: 8102, RetryAfter: now.Add(time.Hour)}}}
				e.inv = &inventory{}
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					e.inv[i] = w.newItem(game.Items[11899])
					e.inv[i].Pile = w.inventoryPileLimit(e)
					e.inv[i].QuestReward = i >= data.EquipSlots+5
				}
				var p *activities.Script
				switch kind {
				case "withdraw":
					p = &activities.Script{ID: "stock-test", Title: "测试取回", Floor: fishingVillage, Contract: &activities.ScriptContract{Requires: activities.ContractRequires{Items: []activities.ContractItem{{ID: 1568, Count: 1}}, FreeBag: 2}}}
					if w.aiActors.scripts == nil {
						w.aiActors.scripts = map[string]*activities.Script{}
					}
					w.aiActors.scripts[p.ID] = p
					e.char.HP, e.char.MP = w.maxHPMP(e)
					w.aiActors.scriptStarts = map[int][]residentScriptEntry{fishingVillage: {{program: p, anchor: activities.Point{91, 90}, trial: true}}}
					e.char.Pool = poolString([]*Item{w.newItem(game.Items[1568])})
				case "no budget":
					e.char.Gold = w.residentProtectedGold(e)
				case "full pool":
					var pool []*Item
					for range itemPoolLimit(e) {
						pool = append(pool, w.newItem(game.Items[1568]))
					}
					e.char.Pool = poolString(pool)
				case "shadow":
					w.aiActors.workLedger = residentLedgerShadow
				case "invalid pool":
					e.char.Pool = "["
				case "protected":
					r.workLedger.Blocked = append(r.workLedger.Blocked, residentWorkBlock{NeedItem: activities.ContractItem{ID: 11899}, NeedCount: 10})
				}
				total := w.countItem(e, 11899)
				gold, bag, pool := e.char.Gold, e.inv.String(), e.char.Pool
				plan, ok := w.planResidentStock(e, p)
				if gold != e.char.Gold || bag != e.inv.String() || pool != e.char.Pool {
					t.Fatal("planning mutated stock")
				}
				if kind != "forage" && kind != "withdraw" && kind != "gap closed" {
					if ok || w.startResidentStock(e, p) {
						t.Fatal("unsafe trip")
					}
					return
				}
				if !ok {
					clerk, _ := w.stockCounter(e)
					t.Fatalf("missing plan clerk=%v spare=%d budget=%d", clerk != nil, w.stockSpare(e, nil), w.residentDiscretionaryGold(e))
				}
				if p != nil {
					if !w.residentScriptReady(e, p) {
						t.Fatal("storage blocked by preflight")
					}
					offers, blocked := w.residentScriptPreparation(e, p)
					if blocked != nil || len(offers) != 1 || offers[0].kind != remedyStock || !w.prepareResidentScriptRemedies(e, p, offers) {
						t.Fatal("missed stock remedy")
					}
				} else if !w.startResidentStock(e, nil) {
					t.Fatal("did not start")
				}
				for range 180 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if kind == "gap closed" && e.floor == 2009 {
						r.workLedger.Blocked = nil
					}
					w.stepAIResident(e)
					if r.stockTrip == nil && (kind != "forage" || e.floor == fishingOutskirts) {
						break
					}
				}
				if kind == "gap closed" {
					if e.char.Gold != gold || e.inv.String() != bag || e.char.Pool != pool || e.floor != fishingVillage {
						t.Fatalf("cancel floor=%d gold=%d", e.floor, e.char.Gold)
					}
					return
				}
				if w.countItem(e, 11899)+w.poolItemCount(e, activities.ContractItem{ID: 11899}) != total {
					t.Fatal("lost material")
				}
				if e.char.Gold != gold-plan.fee || w.freeBagSlots(e) != 2 || len(parsePool(e.char.Pool)) != len(plan.deposit) {
					t.Fatalf("bad inventory free=%d pool=%d gold=%d fee=%d floor=%d goal=%s", w.freeBagSlots(e), len(parsePool(e.char.Pool)), e.char.Gold, plan.fee, e.floor, e.aiActor.goal)
				}
				if kind == "forage" && e.floor != fishingOutskirts {
					t.Fatalf("did not hunt: %d %s", e.floor, e.aiActor.goal)
				}
				if kind == "withdraw" && r.afterSupply == nil && r.script == nil {
					t.Fatal("did not resume script")
				}
				if kind == "withdraw" && (e.floor != fishingVillage || w.countItem(e, 1568) != 1 || len(w.scriptShortfalls(e, p)) != 0) {
					t.Fatal("departure not restored")
				}
			})
		})
	}
}
