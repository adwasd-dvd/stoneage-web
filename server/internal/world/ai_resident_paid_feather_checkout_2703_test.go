package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// Independent of the frozen 12-arm bag replay. Each arm enters the ordinary
// supply executor with a genuine interrupted interpreter frame.
func TestResidentPaidFeatherCheckoutBoundary2703(t *testing.T) {
	for _, tc := range []struct {
		name string
		bag  int
	}{
		{"cross_floor_return", 3}, {"cross_floor_wrong_counter", 3}, {"cross_floor_changed_origin", 3},
		{"cross_floor_replaced_ticket", 3}, {"cross_floor_expired_on_return", 3},
		{"free0_valid", 0}, {"free0_stale", 0}, {"free1_valid", 1}, {"free1_stale", 1}, {"free2_valid", 2}, {"free2_stale", 2},
		{"free0_relogin", 0}, {"free1_replaced", 1}, {"free2_duplicate", 2}, {"free2_missing", 2}, {"free3_duplicate", 3},
		{"bag_wait_accounting", 3}, {"bag_wait_then_resume", 3}, {"short_run_expires_before_backoff", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() { checkResidentPaidFeatherCheckoutBoundary2703(t, w, tc.name, tc.bag) })
			if w.Panics() != 0 {
				t.Fatal("world callback panicked")
			}
		})
	}
	t.Run("fresh_order_after_stale_checkpoint", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() { checkFreshFeatherOrder2703(t, w) })
		if w.Panics() != 0 {
			t.Fatal("world callback panicked")
		}
	})
}

func checkResidentPaidFeatherCheckoutBoundary2703(t *testing.T, w *World, mode string, bag int) {
	t.Helper()
	e, now, p := ledgerResident(t, w, "on")
	r := e.aiActor.resident
	r.nextPetQuest, r.nextGearSupply = now.Add(time.Hour), now.Add(time.Hour)
	p.RunMinutes, p.Category, r.disposition.Style = 20, "任务", "做任务"
	cross := strings.HasPrefix(mode, "cross_floor_")
	park := strings.HasPrefix(mode, "bag_wait_") || mode == "short_run_expires_before_backoff"
	if mode == "short_run_expires_before_backoff" {
		p.RunMinutes = 5
	}
	const destination = 3000
	tick := func() { *now = now.Add(time.Second) }
	worldStep := func() {
		tick()
		w.stepAIActors(*now, true, true, false)
	}
	var f blockedLedgerFlight
	if cross {
		f = interruptFeatherOutside2703(t, w, e, p, now, bag)
	} else {
		f = interruptLedgerFlight(t, w, e, now, p, destination, true, worldStep, bag)
	}
	originalExpiry, originalCooldown := f.run.expires, r.lastScriptUntil
	l, key, origin := r.workLedger, "script:"+p.ID, e.floor
	if b := l.block(key); b == nil || b.checkpoint == nil || b.checkpoint.run != f.run || b.checkpoint.floor != origin {
		t.Fatal("missing real handback in its departure floor")
	}
	fillSlot := -1
	if park {
		d, _ := w.residentScriptFeatherQuote(e, 2000)
		for w.freeBagSlots(e) > 3 {
			if d == nil {
				t.Fatal("fixture lacks the real village feather")
			}
			fillSlot = w.addItem(e.inv, w.newItem(d))
			if fillSlot < 0 {
				t.Fatal("fixture could not fill the ordinary bag")
			}
		}
	}
	for range 90 {
		if r.sharedAssist != nil {
			break
		}
		worldStep()
	}
	if r.sharedAssist == nil || e.assistTask == nil || r.sharedAssist.care != careSupply || e.char.Gold != f.gold || f.run.pc != 2 {
		t.Fatal("fixture did not dispatch the unpaid native supply order")
	}
	order := r.sharedAssist.task.care.supply
	if len(order.lines) != 1 || order.lines[0].shop.floor != fishingVillage || cross && e.floor != fishingOutskirts {
		t.Fatal("fixture did not quote one village counter from the intended floor")
	}
	line := &order.lines[0]
	switch {
	case strings.HasSuffix(mode, "_stale"):
		l.entry(f.entryID).Status = residentWorkDropped
	case mode == "cross_floor_wrong_counter":
		// Same listing and position but not the entity chosen in the quote.
		other := *line.shop
		line.shop = &other
	case mode == "cross_floor_changed_origin":
		l.block(key).checkpoint.floor = fishingVillage
	}
	for range 150 {
		if r.sharedAssist == nil {
			break
		}
		tick()
		w.stepResidentSharedAssist(e)
	}
	if r.sharedAssist != nil || e.floor != fishingVillage {
		t.Fatal("fixture did not reach and settle at the actual counter floor")
	}
	stats := &w.aiActors.workLedgerStats
	assertBalance := func(pending uint64) {
		t.Helper()
		if got := l.pendingResumes(); got != pending || stats.ResumeInherited+stats.ResumeQueued != stats.Resumed+stats.ResumeFailed+got {
			t.Fatalf("resume accounting: pending=%d want=%d inherited=%d queued=%d resumed=%d failed=%d", got, pending, stats.ResumeInherited, stats.ResumeQueued, stats.Resumed, stats.ResumeFailed)
		}
	}
	threeBeats := func(gold, tickets, pc int) {
		t.Helper()
		resumed, failed, misses := stats.Resumed, stats.ResumeFailed, stats.ResumeMisses
		for range 3 {
			tick()
			w.observeResidentWorkLedger(e)
			if r.script != nil {
				w.stepResidentScript(e)
			} else {
				w.stepResidentSelectedSkill(e)
			}
			if e.char.Gold != gold || w.contractItemCount(e, f.missing) != tickets || stats.Resumed != resumed || stats.ResumeFailed != failed || stats.ResumeMisses != misses {
				t.Fatal("additional beat repeated a charge or resume settlement")
			}
		}
		if (pc == 2 && f.run.pc != pc) || f.run.pc < pc {
			t.Fatal("additional beats rewrote the original cursor")
		}
		assertBalance(0)
	}
	if strings.HasSuffix(mode, "_stale") || mode == "cross_floor_wrong_counter" || mode == "cross_floor_changed_origin" {
		if e.char.Gold != f.gold || w.contractItemCount(e, f.missing) != 0 || f.run.pc != 2 || r.script != nil || stats.Resumed != 0 {
			t.Fatal("invalid original step or wrong counter purchased or resumed")
		}
		threeBeats(f.gold, 0, 2)
		return
	}
	_, ticket := w.residentScriptNamedItem(e, f.missing.Name)
	if ticket == nil || w.contractItemCount(e, f.missing) != 1 || e.char.Gold != f.gold-f.price || f.run.pc != 2 {
		t.Fatal("native checkout did not debit precisely one quoted feather")
	}
	// At the first paid save, before the gap observation, the ledger still
	// owns the block's receipt; a new World cannot prove item pointer identity.
	saved := l.clone()
	encoded, err := json.Marshal(saved)
	var decoded residentWorkLedger
	if err != nil || json.Unmarshal(encoded, &decoded) != nil || decoded.entry(f.entryID) == nil ||
		decoded.entry(f.entryID).Status != residentWorkDropped || decoded.Resume != nil ||
		decoded.block(key) == nil || decoded.block(key).NeedCount != 0 || decoded.block(key).Filler != nil ||
		l.entry(f.entryID).Status == residentWorkDropped || l.block(key).NeedCount != 1 {
		t.Fatal("paid snapshot authorized replay, or altered the live wait")
	}
	w.observeResidentWorkLedger(e)
	receipt := queuedPaidBagFlight(l.Resume)
	if receipt == nil || receipt.origin != origin || receipt.counter != fishingVillage || receipt.ticket != ticket || receipt.checkpoint.run != f.run || stats.Resumed != 0 {
		t.Fatal("actual checkout was not bound to the original run and exact ticket")
	}
	assertBalance(1)
	switch mode {
	case "free0_relogin", "free1_replaced", "free2_duplicate", "free2_missing", "free3_duplicate":
		remaining := 0
		slot, _ := w.residentScriptNamedItem(e, f.missing.Name)
		switch mode {
		case "free0_relogin":
			actor, previous := e.aiActor, e
			tick()
			w.removeAIActor(actor)
			tick()
			e = w.placeAIActor(actor, origin, previous.x, previous.y)
			if e == nil || e == previous || e.aiActor.resident.workLedger != l || queuedPaidBagFlight(l.Resume) != receipt {
				t.Fatal("fixture lost the in-process original run on relogin")
			}
			if _, rebuilt := w.residentScriptNamedItem(e, f.missing.Name); rebuilt == nil || rebuilt == ticket || rebuilt.ID != ticket.ID {
				t.Fatal("fixture did not rebuild the paid feather")
			}
		case "free1_replaced":
			other := *ticket
			e.inv[slot] = &other
		case "free2_duplicate", "free3_duplicate":
			if w.addItem(e.inv, w.newItem(f.awayDef)) < 0 || w.contractItemCount(e, f.missing) != 2 {
				t.Fatal("fixture did not add a second matching feather")
			}
			remaining = 1
		case "free2_missing":
			e.inv[slot] = nil
		}
		w.observeResidentWorkLedger(e)
		if mode == "free3_duplicate" || mode == "free2_missing" {
			if stats.Resumed != 0 || stats.ResumeFailed != 1 || l.entry(f.entryID).Status != residentWorkDropped || f.run.pc != 2 {
				t.Fatal("required feather proof or availability was bypassed")
			}
			want := 0
			if mode == "free3_duplicate" {
				want = 2
			}
			threeBeats(f.gold-f.price, want, 2)
			return
		}
		for range 15 {
			if f.run.pc != 2 {
				break
			}
			tick()
			w.observeResidentWorkLedger(e)
			if r.script == nil {
				w.stepResidentSelectedSkill(e)
			} else {
				w.stepResidentScript(e)
			}
		}
		if row := l.find(residentTierShort, key); row == nil || row.ID != f.entryID || r.script != f.run || f.run.pc != 3 || e.floor != destination ||
			stats.Resumed != 1 || stats.ResumeFailed != 0 || stats.Model.FlightsAdvanced != 0 || l.Resume != nil || l.block(key) != nil {
			t.Fatal("legacy fallback did not advance the same run once without flight credit")
		}
		threeBeats(f.gold-f.price, remaining, 3)
		return
	}
	if cross {
		if w.residentItemContinuation(e, p) != nil || r.script != nil {
			t.Fatal("order could enter the interpreter from the counter floor")
		}
		switch mode {
		case "cross_floor_replaced_ticket":
			slot, _ := w.residentScriptNamedItem(e, f.missing.Name)
			copy := *ticket
			e.inv[slot] = &copy
		case "cross_floor_expired_on_return":
			// Start the real return and expire it before any arrival or use.
			if !w.stepResidentSelectedSkill(e) || e.floor != fishingVillage || f.run.pc != 2 {
				t.Fatal("return did not start from the village")
			}
			*now = originalExpiry
		}
		if mode == "cross_floor_replaced_ticket" || mode == "cross_floor_expired_on_return" {
			w.observeResidentWorkLedger(e)
			if stats.ResumeFailed != 1 || stats.Resumed != 0 || l.entry(f.entryID).Status != residentWorkDropped ||
				mode == "cross_floor_replaced_ticket" && stats.ResumeMisses.ActivityChanged != 1 ||
				mode == "cross_floor_expired_on_return" && stats.ResumeMisses.Deadline != 1 {
				t.Fatal("invalid returning receipt was not abandoned with the correct counter")
			}
			threeBeats(f.gold-f.price, 1, 2)
			return
		}
		for range 150 {
			if e.floor == origin {
				break
			}
			tick()
			w.observeResidentWorkLedger(e)
			if !w.stepResidentSelectedSkill(e) || f.run.pc != 2 || r.script != nil || e.char.Gold != f.gold-f.price || w.contractItemCount(e, f.missing) != 1 || stats.Resumed != 0 {
				t.Fatal("walking back did not preserve the paid receipt without advancement")
			}
		}
		if e.floor != origin {
			t.Fatal("native return never crossed the original area's door")
		}
	}
	w.stepResidentSelectedSkill(e)
	if park {
		waiting := l.block(key)
		if waiting == nil || waiting.NeedCount != 0 || waiting.paidBag != receipt || l.Resume != nil || stats.Resumed != 0 || stats.ResumeFailed != 0 || f.run.pc != 2 {
			t.Fatal("paid bag-only interruption was not parked as one outstanding attempt")
		}
		assertBalance(1)
		if mode != "bag_wait_then_resume" {
			if mode == "short_run_expires_before_backoff" && !originalExpiry.Before(waiting.RetryAfter) {
				t.Fatal("short script is not actually shorter than the wait")
			}
			*now = originalExpiry
			w.observeResidentWorkLedger(e)
			if stats.ResumeFailed != 1 || stats.ResumeMisses.Deadline != 1 || l.entry(f.entryID).Status != residentWorkDropped || waiting.paidBag != nil {
				t.Fatal("parked attempt was not settled once at the unchanged run deadline")
			}
			threeBeats(f.gold-f.price, 1, 2)
		} else {
			*now = waiting.RetryAfter
			w.observeResidentWorkLedger(e)
			if waiting.Released != *now || r.script != nil || stats.Resumed != 0 || f.run.pc != 2 {
				t.Fatal("clock release was counted as a resume")
			}
			assertBalance(1)
			w.dropItem(e, fillSlot)
			w.chooseResidentIntent(e)
			if got := residentSelectedBid(r.intent); got.Goal != "script" || got.Script != p.ID {
				t.Fatal("released paid run was not reselected after making real room")
			}
			w.stepResidentSelectedSkill(e)
		}
	}
	if !park || mode == "bag_wait_then_resume" {
		for range 15 {
			if r.script != f.run || f.run.pc > 2 {
				break
			}
			tick()
			w.stepResidentScript(e)
		}
		checkPaidBagFlightAdvance2703(t, w, e, f, destination, key)
		if stats.Resumed != 1 || stats.ResumeFailed != 0 || l.Resume != nil || l.block(key) != nil || l.clone().entry(f.entryID).Status == residentWorkDropped {
			t.Fatal("real ticket use did not finish the one original attempt")
		}
		threeBeats(f.gold-f.price, 0, 3)
	}

	if !f.run.expires.Equal(originalExpiry) || !r.lastScriptUntil.Equal(originalCooldown) {
		t.Fatal("checkout, return or backoff extended the original run window")
	}
}

// A released item block is kept as history. Re-selecting the script after
// cooldown starts a new run; the first normal counter visit must succeed.
func checkFreshFeatherOrder2703(t *testing.T, w *World) {
	t.Helper()
	e, now, p := ledgerResident(t, w, "on")
	r := e.aiActor.resident
	r.nextPetQuest, r.nextGearSupply = now.Add(time.Hour), now.Add(time.Hour)
	p.RunMinutes, p.Category, r.disposition.Style = 5, "任务", "做任务"
	const destination = 3000
	step := func() {
		*now = now.Add(time.Second)
		w.stepAIActors(*now, true, true, false)
	}
	f := interruptLedgerFlight(t, w, e, now, p, destination, false)
	l, key := r.workLedger, "script:"+p.ID
	b := l.block(key)
	if b == nil || b.checkpoint == nil || b.checkpoint.run != f.run || !b.blocked(*now) {
		t.Fatal("fixture lacks the live interrupted run")
	}
	*now = b.RetryAfter
	w.observeResidentWorkLedger(e)
	if b.Released.IsZero() || b.checkpoint == nil || l.Resume != nil || e.char.Gold != f.gold || w.contractItemCount(e, f.missing) != 0 {
		t.Fatal("fixture did not release the unfilled gap while retaining history")
	}
	*now = r.lastScriptUntil.Add(time.Second)
	w.observeResidentWorkLedger(e)
	if now.Before(f.run.expires) || l.block(key) != b || w.residentItemContinuation(e, p) != nil {
		t.Fatal("fixture did not retain an expired checkpoint past its cooldown")
	}
	bid := residentBid{Goal: "script", Script: p.ID, Rate: 1}
	if !w.setResidentIntentRanking(e, "script", "重新选中普通起步", &[13]residentBid{bid}, nil) || !w.stepResidentSelectedSkill(e) {
		t.Fatal("new selection did not start native preparation")
	}
	if r.sharedAssist == nil || r.sharedAssist.care != careSupply || e.char.Gold != f.gold {
		t.Fatal("new selection failed to reach its first unpaid order")
	}
	order := r.sharedAssist.task.care.supply
	if len(order.lines) != 1 {
		t.Fatal("fixture did not quote a single feather for the fresh run")
	}
	bound := order.lines[0].paidBagOrder != nil || order.lines[0].ledgerOrder != nil
	for range 150 {
		if r.sharedAssist == nil {
			break
		}
		*now = now.Add(time.Second)
		w.stepResidentSharedAssist(e)
	}
	if got := w.contractItemCount(e, f.missing); r.sharedAssist != nil || e.char.Gold != f.gold-f.price || got != 1 || f.run.pc != 2 || bound {
		t.Fatalf("first fresh checkout: stale binding=%t debit=%d item=%d oldPC=%d", bound, f.gold-e.char.Gold, got, f.run.pc)
	}
	for range 120 {
		if e.floor == destination {
			break
		}
		*now = now.Add(time.Second)
		w.observeResidentWorkLedger(e)
		if r.script != nil {
			w.stepResidentScript(e)
		} else {
			if !now.Before(r.intent.Until) && !w.setResidentIntentRanking(e, "script", "继续已选普通起步", &[13]residentBid{bid}, nil) {
				t.Fatal("could not renew the selection after the counter walk")
			}
			w.stepResidentSelectedSkill(e)
		}
	}
	stats := &w.aiActors.workLedgerStats
	if r.script == nil || r.script == f.run || r.script.pc != 3 || f.run.pc != 2 || e.floor != destination ||
		e.char.Gold != f.gold-f.price || w.contractItemCount(e, f.missing) != 0 || stats.Resumed != 0 || stats.ResumeFailed != 0 {
		t.Fatal("fresh run did not fly on its first purchase without settling the old run")
	}
	for range 3 {
		step()
	}
	if f.run.pc != 2 || e.char.Gold != f.gold-f.price || w.contractItemCount(e, f.missing) != 0 || stats.Resumed != 0 || stats.ResumeFailed != 0 {
		t.Fatal("later beats charged again or counted the old checkpoint")
	}
}

func interruptFeatherOutside2703(t *testing.T, w *World, e *entity, p *activities.Script, now *time.Time, bag int) blockedLedgerFlight {
	t.Helper()
	r := e.aiActor.resident
	e.inv, e.char.Gold = &inventory{}, 100000
	_, e.char.MP = w.maxHPMP(e)
	missing := activities.ContractItem{Name: "feather:3000", Count: 1}
	_, price := w.residentScriptFeatherQuote(e, 3000)
	if price <= 0 {
		t.Fatal("fixture needs the real village offer before leaving")
	}
	// Use the normal village exit to place the synthetic script outdoors.
	door := r.circuit.leaveVillage[r.doorOffset]
	for range 100 {
		if e.floor == fishingOutskirts {
			break
		}
		*now = now.Add(time.Second)
		w.walkAIResident(e, door)
	}
	if e.floor != fishingOutskirts {
		t.Fatal("fixture could not walk out of the village")
	}
	p.Floor = e.floor
	p.Code = [][]string{{"delay", "1"}, {"delay", "1"}, {"useitem", missing.Name}, {"delay", "30000"}, {"end"}}
	p.Contract = contractProgram(e, activities.ContractRequires{FreeBag: bag, Items: []activities.ContractItem{missing}}).Contract
	w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: activities.Point{e.x, e.y}, trial: true}}}
	w.observeResidentWorkLedger(e)
	w.startResidentScript(e, p)
	run := r.script
	for range 40 {
		if r.script == nil {
			break
		}
		*now = now.Add(time.Second)
		w.observeResidentWorkLedger(e)
		w.stepResidentScript(e)
	}
	l, key := r.workLedger, "script:"+p.ID
	row, block := l.find(residentTierShort, key), l.block(key)
	if r.script != nil || run.pc != 2 || row == nil || block == nil || block.NeedItem != missing || block.NeedCount != 1 || e.floor != fishingOutskirts || e.char.Gold != 100000 {
		t.Fatal("outside interpreter did not stop at the real missing item")
	}
	return blockedLedgerFlight{missing: missing, price: price, gold: 100000, entryID: row.ID, run: run}
}
