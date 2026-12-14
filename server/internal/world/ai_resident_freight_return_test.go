package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentFreightFundsFlight(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		*now = time.Unix(saEra+3700, 0)
		w.EnableResidentPacing()
		w.aiActors.scripts[residentFreightScript.ID] = &residentFreightScript
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		r.nextGearSupply = now.Add(time.Hour)
		e.inv = &inventory{}
		const initial = 7000
		e.char.Gold, e.noenemy = initial, 1
		e.char.HP, e.char.MP = w.maxHPMP(e)
		item := activities.ContractItem{Name: "feather:3000", Count: 1}
		price := w.residentFeatherOffer(e, e.floor, item.Name, 100000).good.price
		p.Category, p.Floor = "任务", e.floor
		p.Code = [][]string{{"useitem", item.Name}, {"delay", "30000"}, {"end"}}
		p.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{item}}).Contract
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: activities.Point{e.x, e.y}, trial: true}}}
		w.observeResidentWorkLedger(e)
		bid := residentBid{Goal: "script", Script: p.ID}
		r.intent = residentIntent{Goal: "script", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
		if w.runResidentScoredAction(e, bid) {
			t.Fatal("started without fare")
		}
		w.observeResidentWorkLedger(e)
		l := r.workLedger
		b := l.block("script:" + p.ID)
		if b == nil || b.Filler == nil || b.Filler.Bid.Goal != "freight" {
			t.Fatalf("missing freight bid: %+v intent=%s", b, r.intent.Goal)
		}
		start := *now
		for range 1800 {
			old, floor := e.char.Gold, e.floor
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIActors(*now, true, true, false)
			if e.char.Gold != old || e.floor != floor {
				t.Logf("%s floor=%d gold=%d delta=%d goal=%s cargo=%d reserve=%d", now.Sub(start), e.floor, e.char.Gold, e.char.Gold-old, e.aiActor.goal, r.freightAccount.Cargo, w.residentCashReserve(e))
			}
			if e.floor == 3000 {
				break
			}
		}
		if e.floor != 3000 {
			t.Errorf("no flight, price=%d gold=%d floor=%d intent=%s resume=%+v history=%d", price, e.char.Gold, e.floor, r.intent.Goal, l.Resume, len(e.aiActor.history))
			for _, event := range e.aiActor.history {
				if event.Kind == "台账" || event.Kind == "脚本暂停" || event.Kind == "脚本开始" {
					t.Log(event.Kind, event.Text)
				}
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
