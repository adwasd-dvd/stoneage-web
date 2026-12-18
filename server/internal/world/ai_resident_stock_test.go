package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentStock(t *testing.T) {
	for _, kind := range []string{"forage", "withdraw", "exchange", "no exchange room", "no exchange fee", "no budget", "full pool", "shadow", "gap closed", "protected", "invalid pool"} {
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
				case "withdraw", "exchange", "no exchange room", "no exchange fee":
					p = &activities.Script{ID: "stock-test", Title: "测试取回", Floor: fishingVillage, Contract: &activities.ScriptContract{Requires: activities.ContractRequires{Items: []activities.ContractItem{{ID: 1568, Count: 1}}, FreeBag: 2}}}
					if w.aiActors.scripts == nil {
						w.aiActors.scripts = map[string]*activities.Script{}
					}
					w.aiActors.scripts[p.ID] = p
					e.char.HP, e.char.MP = w.maxHPMP(e)
					w.aiActors.scriptStarts = map[int][]residentScriptEntry{fishingVillage: {{program: p, anchor: activities.Point{91, 90}, trial: true}}}
					e.char.Pool = poolString([]*Item{w.newItem(game.Items[1568])})
					if kind != "withdraw" {
						pool := parsePool(e.char.Pool)
						for len(pool) < itemPoolLimit(e) {
							pool = append(pool, w.newItem(game.Items[1572]))
						}
						e.char.Pool = poolString(pool)
						e.inv[data.ItemSlots-1] = nil
						if kind != "no exchange room" {
							e.inv[data.ItemSlots-2] = nil
						}
						if kind == "no exchange fee" {
							e.char.Gold = w.residentProtectedGold(e)
						}
					}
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
				if kind != "forage" && kind != "withdraw" && kind != "exchange" && kind != "gap closed" {
					if ok || w.startResidentStock(e, p) {
						t.Fatal("unsafe trip")
					}
					return
				}
				if !ok {
					clerk, _ := w.stockCounter(e)
					t.Fatalf("missing plan clerk=%v spare=%d budget=%d", clerk != nil, w.stockSpare(e, nil, nil), w.residentDiscretionaryGold(e))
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
				if e.char.Gold != gold-plan.fee || w.freeBagSlots(e) != 2 || len(parsePool(e.char.Pool)) != len(parsePool(pool))-len(plan.withdraw)+len(plan.deposit) {
					t.Fatalf("bad inventory free=%d pool=%d gold=%d fee=%d floor=%d goal=%s", w.freeBagSlots(e), len(parsePool(e.char.Pool)), e.char.Gold, plan.fee, e.floor, e.aiActor.goal)
				}
				if kind == "exchange" && (len(plan.deposit) != 1 || len(plan.withdraw) != 1 || plan.fee != poolCost(plan.clerk.npc.Arg) || w.poolItemCount(e, activities.ContractItem{ID: 1572}) != itemPoolLimit(e)-1) {
					t.Fatal("exchange changed unrelated stock or fee")
				}
				if kind == "forage" && e.floor != fishingOutskirts {
					t.Fatalf("did not hunt: %d %s", e.floor, e.aiActor.goal)
				}
				if p != nil && r.afterSupply == nil && r.script == nil {
					t.Fatal("did not resume script")
				}
				if p != nil && (e.floor != fishingVillage || w.countItem(e, 1568) != 1 || len(w.scriptShortfalls(e, p)) != 0) {
					t.Fatal("departure not restored")
				}
			})
		})
	}
}

func TestResidentStockMixed(t *testing.T) {
	for _, scenario := range []string{"buy difference", "gift", "reserve", "lost funds", "lost stock", "counter reserve"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				w.aiActors.workLedger = residentLedgerOn
				e.char.Level, e.char.Gold = 42, 30000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.inv = &inventory{}
				want := activities.ContractItem{Name: "feather:1000", Count: 2}
				offers := w.shopOffers(e, itemShortfall(want, 0), 1, []int{fishingVillage}, 1)
				if len(offers) == 0 {
					t.Fatal("missing shrine maiden")
				}
				def := offers[0].good.def
				e.char.Pool = poolString([]*Item{w.newItem(game.Items[def.ID])})
				p := &activities.Script{ID: "mixed-stock", Title: "仓库与补购", Floor: fishingVillage, Contract: &activities.ScriptContract{Requires: activities.ContractRequires{Items: []activities.ContractItem{want}, FreeBag: 2, Gold: 1000}}}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				w.aiActors.scriptStarts = map[int][]residentScriptEntry{fishingVillage: {{program: p, anchor: activities.Point{91, 90}, trial: true}}}
				if scenario == "reserve" {
					e.char.Gold = 8000
					if _, ok := w.planResidentStock(e, p); ok {
						t.Fatal("spent departure reserve")
					}
					return
				}
				remedies, blocked := w.residentScriptPreparation(e, p)
				if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedyStock || remedies[0].gold != 7500 || !w.prepareResidentScriptRemedies(e, p, remedies) {
					t.Fatalf("no mixed order: %+v %+v", remedies, blocked)
				}
				for range 200 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if scenario == "lost stock" && e.floor == 2009 {
						e.char.Pool = ""
					}
					if r.stockTrip.leaving && e.floor == fishingVillage {
						if scenario == "gift" {
							e.inv[data.EquipSlots+2] = w.newItem(def)
						}
						if scenario == "lost funds" {
							e.char.Gold = 8000
						}
					}
					w.stepAIResident(e)
					if r.stockTrip == nil {
						break
					}
				}
				if r.stockTrip != nil {
					t.Fatal("trip stalled")
				}
				switch scenario {
				case "lost funds", "lost stock":
					if r.sharedAssist != nil || r.afterSupply != nil || r.stockRetry.IsZero() {
						t.Fatal("stale order authorized")
					}
					return
				case "counter reserve":
					e.char.Gold = 8000
					runResidentSupply(t, w, e)
					if e.char.Gold != 8000 || w.contractItemCount(e, want) != 1 || r.afterSupply != nil {
						t.Fatal("spent reserved gold at counter")
					}
					return
				case "gift":
					if r.sharedAssist != nil || e.char.Gold != 30000 {
						t.Fatal("bought a duplicate")
					}
				default:
					runResidentSupply(t, w, e)
					if e.char.Gold != 22500 {
						t.Fatalf("expected one purchase, gold=%d", e.char.Gold)
					}
				}
				if w.contractItemCount(e, want) != 2 || e.char.Pool != "" || r.afterSupply == nil || r.afterSupply.program != p {
					t.Fatalf("no handoff count=%d goal=%s", w.contractItemCount(e, want), e.aiActor.goal)
				}
			})
		})
	}
}

func TestResidentStockExperienceKeepsDepartureSpace(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		lesson := publishLedgerFlight(t, w, e, now, p)
		line, ok := w.experienceScriptOrder(lesson.spec)
		if !ok || !w.warpForAny(e, lesson.spec.Floor, line.shop.x, line.shop.y+1, false) {
			t.Fatal("counter unavailable")
		}
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots-3; i++ {
			e.inv[i] = &Item{ID: 1500}
		}
		gold := e.char.Gold
		line.stockProgram = p
		if !w.startResidentExperienceSupply(e, p, &playerAssistSupply{lines: []supplyLine{line}}, "补购羽毛") {
			t.Fatal("experience order not selected")
		}
		if e.aiActor.resident.sharedAssist.task.care.supply.lines[0].stockProgram != p {
			t.Fatal("lost departure guard")
		}
		e.inv[data.ItemSlots-3] = &Item{ID: 1500}
		runResidentSupply(t, w, e)
		if e.char.Gold != gold || w.freeBagSlots(e) != 2 || lesson.failures != 0 {
			t.Fatal("checkout consumed departure room or penalized an untried lesson")
		}
	})
}
