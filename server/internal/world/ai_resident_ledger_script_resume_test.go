package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentLedgerItemFillerRequiresContractShortfall(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		e.inv = &inventory{}
		program.Floor = e.floor
		w.observeResidentWorkLedger(e)
		r := e.aiActor.resident
		r.lastScript, r.lastScriptUntil = program.ID, now.Add(time.Minute)
		key := "script:" + program.ID
		item := activities.ContractItem{Name: "feather:3000", Count: 1}
		r.workLedger.Blocked = []residentWorkBlock{{
			Key: key, Reason: residentBlockItem, NeedItem: item, NeedCount: 1,
			Filler: &residentWorkFiller{Key: key, Until: now.Add(time.Minute)},
		}}
		program.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{item}}).Contract
		if !w.residentScriptReady(e, program) {
			t.Fatal("the booked supply order should be ready")
		}
		// A runtime item gap alone must not let a fully prepared script restart.
		program.Contract = contractProgram(e, activities.ContractRequires{}).Contract
		if w.residentScriptReady(e, program) {
			t.Fatal("a satisfied contract bypassed script cooldown before resume")
		}
	})
}

func TestResidentLedgerBuysMissingFeatherAndContinuesScript(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		e.inv = &inventory{}
		e.char.Gold = 100000
		_, e.char.MP = w.maxHPMP(e)
		home := activities.ContractItem{Name: "feather:2000", Count: 1}
		missing := activities.ContractItem{Name: "feather:3000", Count: 1}
		homeDef, _ := w.residentScriptFeatherQuote(e, 2000)
		awayDef, price := w.residentScriptFeatherQuote(e, 3000)
		if homeDef == nil || awayDef == nil || price <= 0 {
			t.Fatal("the fixture needs ordinary feathers sold in the fishing village")
		}
		w.addItem(e.inv, w.newItem(homeDef))
		w.addItem(e.inv, w.newItem(awayDef))
		// The consumed first feather is the checkpoint. Re-entering the script
		// must skip that action and proceed with the flight that was blocked.
		program.Floor = e.floor
		program.Code = [][]string{
			{"ifitem", home.Name, "=", "0", "+2"},
			{"useitem", home.Name},
			{"useitem", missing.Name},
			{"delay", "30000"},
			{"end"},
		}
		program.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{missing}}).Contract
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		key := "script:" + program.ID
		l := r.workLedger
		entry := l.find(residentTierShort, key)
		if entry == nil {
			t.Fatal("the original program was not booked")
		}
		entryID := entry.ID
		w.stepResidentScript(e)
		if r.script == nil || r.script.pc != 2 || w.contractItemCount(e, home) != 0 {
			t.Fatal("the first flight did not consume its feather and reach the second flight")
		}

		// Simulate an intervening inventory change and hand back at the
		// interpreter's actual missing-item failure.
		slot, item := w.residentScriptNamedItem(e, missing.Name)
		if item == nil {
			t.Fatal("the second feather was missing before the interruption")
		}
		e.inv[slot] = nil
		w.stepResidentScript(e)
		if r.script == nil || r.script.pc != 2 || r.script.retryReason == "" {
			t.Fatal("the second flight did not stop on the missing item")
		}
		w.finishResidentScript(e, r.script.retryReason, false)
		if b := l.block(key); b == nil || b.NeedItem.Name != missing.Name || b.NeedCount != 1 {
			t.Fatalf("the original goal did not retain its item gap: %+v", b)
		}
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{
			e.floor: {{program: program, anchor: activities.Point{e.x, e.y}, trial: true}},
		}
		w.observeResidentWorkLedger(e)
		bid := residentSelectedBid(r.intent)
		if bid.Script != program.ID || !w.stepResidentSelectedSkill(e) || r.sharedAssist == nil {
			t.Fatal("the ledger filler could not run the original script's supply order")
		}
		gold := e.char.Gold
		runResidentSupply(t, w, e)
		if count := w.contractItemCount(e, missing); count != 1 || e.char.Gold != gold-price {
			t.Fatalf("expected one purchased feather and a debit of %d, got count=%d debit=%d", price, count, gold-e.char.Gold)
		}
		paid := e.char.Gold
		*now = w.now()
		w.now = func() time.Time { return *now }

		w.observeResidentWorkLedger(e)
		if l.Resume == nil || l.Resume.Entry != entryID || l.Resume.Key != key {
			t.Fatalf("the purchase did not queue the original ledger entry: %+v", l.Resume)
		}
		for range 120 {
			if r.script != nil {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepResidentSelectedSkill(e)
		}
		w.observeResidentWorkLedger(e)
		if r.script == nil || r.script.entryID != program.ID || r.script.pc != 3 || e.floor != 3000 {
			t.Fatalf("the original script did not advance past the blocked flight: floor=%d run=%+v", e.floor, r.script)
		}
		w.stepResidentScript(e)
		if w.contractItemCount(e, missing) != 0 || w.contractItemCount(e, home) != 0 ||
			e.char.Gold != paid || w.aiActors.workLedgerStats.Resumed != 1 {
			t.Fatal("the original flight must consume exactly one feather, with no repeat purchase or resume")
		}
	})
}
