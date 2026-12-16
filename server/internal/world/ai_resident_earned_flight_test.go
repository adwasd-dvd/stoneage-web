package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentEarnsFirstFeatherBeforeScriptEntry(t *testing.T) {
	for _, mode := range []string{"filler", "direct", "quote", "backup", "late", "expired", "missed"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, p := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				r.nextGearSupply = now.Add(time.Hour)
				e.inv = &inventory{}
				e.char.Gold = 0
				e.char.HP, e.char.MP = w.maxHPMP(e)
				item := activities.ContractItem{Name: "feather:3000", Count: 1}
				price := w.residentFeatherOffer(e, e.floor, item.Name, 100000).good.price
				p.Category, p.Floor = "任务", e.floor
				p.Code = [][]string{{"useitem", item.Name}, {"delay", "30000"}, {"end"}}
				p.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{item}}).Contract
				w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: activities.Point{e.x, e.y}, trial: true}}}
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				key := "script:" + p.ID
				if mode == "quote" {
					if best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); best != p {
						t.Fatal("missing price offer")
					}
					e.char.Gold = 100000
					w.observeResidentWorkLedger(e)
					if l.Resume != nil || r.earnGoal != nil || l.block(key) != nil {
						t.Fatal("pricing committed work")
					}
					return
				}
				bid := residentBid{Goal: "script", Script: p.ID}
				r.intent = residentIntent{Goal: "script", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
				if mode == "backup" {
					r.intent.Goal = "market"
				}
				if w.runResidentScoredAction(e, bid) {
					t.Fatal("started without fare")
				}
				b := l.block(key)
				if price <= 0 || b == nil || b.NeedGold != price+w.residentCashReserve(e)+r.credit.Principal || l.find(residentTierShort, key) != nil {
					t.Fatalf("expected pre-start gold gap: price=%d block=%+v", price, b)
				}
				gold := b.NeedGold
				if mode == "missed" || mode == "filler" || mode == "late" || mode == "expired" {
					e.char.Gold = gold - 1
					w.observeResidentWorkLedger(e)
					if b = l.block(key); b == nil || b.Filler == nil || l.Resume != nil {
						t.Fatalf("expected earning action before funding: %+v", b)
					}
				}
				if mode == "late" || mode == "expired" {
					*now = b.RetryAfter.Add(time.Second)
					w.observeResidentWorkLedger(e)
					if b = l.block(key); b == nil || b.Released.IsZero() || l.Resume != nil {
						t.Fatal("unfunded retry should release without resuming")
					}
					*now = now.Add(30 * time.Minute)
					if mode == "expired" {
						*now = now.Add(prepEarnHold)
					}
				}
				if mode == "missed" {
					*now = now.Add(prepEarnHold + time.Minute)
				}
				e.char.Gold = gold
				w.observeResidentWorkLedger(e)
				if mode == "backup" || mode == "expired" || mode == "missed" {
					if l.Resume != nil {
						t.Fatal("backup or expired goal stole the selected intent")
					}
					return
				}
				if l.Resume == nil || l.Resume.Key != key || residentSelectedBid(r.intent).Script != p.ID {
					t.Fatalf("lost selected script after funding: %+v", l.Resume)
				}
				for range 600 {
					*now = now.Add(time.Second)
					w.stepAIActors(*now, true, true, false)
					if e.floor == 3000 {
						break
					}
				}
				if e.floor != 3000 || gold-e.char.Gold != price || w.contractItemCount(e, item) != 0 {
					t.Fatalf("expected one purchase and flight: floor=%d cost=%d price=%d goal=%s", e.floor, gold-e.char.Gold, price, e.aiActor.goal)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
