package world

import (
	"strings"
	"testing"
	"time"
)

func TestResidentPaidFeatherBagResume2703(t *testing.T) {
	for _, mode := range []string{
		"no_bag_gap", "room_after_release", "room_before_release", "still_full_expires",
		"other_life", "changed_task", "cancelled", "wrong_ticket",
		"relogin_before_checkout", "relogin_after_checkout", "stale_checkout", "revoked_budget",
	} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() { checkResidentPaidFeatherBagResume2703(t, w, mode) })
			if w.Panics() != 0 {
				t.Fatal("world callback panicked")
			}
		})
	}
}

func checkResidentPaidFeatherBagResume2703(t *testing.T, w *World, mode string) {
	t.Helper()
	e, now, p := ledgerResident(t, w, "on")
	actor, destination := e.aiActor, 3000
	r := actor.resident
	r.nextPetQuest = now.Add(time.Hour)
	p.RunMinutes, p.Category, r.disposition.Style = 20, "任务", "做任务"
	step := func() {
		*now = now.Add(time.Second)
		w.stepAIActors(*now, true, true, false)
	}
	// The original flight consumes the first feather and writes its own PC2
	// on real useitem failure. The contract is installed before the run.
	need := 3
	if mode == "no_bag_gap" {
		need = 0
	}
	f := interruptLedgerFlight(t, w, e, now, p, destination, true, step, need)
	l, key := r.workLedger, "script:"+p.ID
	// Ordinary non-sale travel items make three slots before checkout and
	// two after receiving the feather. No sale or slot policy is overridden.
	fillSlot := -1
	if mode != "no_bag_gap" {
		d, _ := w.residentScriptFeatherQuote(e, 2000)
		for w.freeBagSlots(e) > 3 {
			fillSlot = w.addItem(e.inv, w.newItem(d))
			if fillSlot < 0 {
				t.Fatal("fixture failed to fill a bag slot")
			}
		}
	}
	book := func() {
		t.Helper()
		for range 90 {
			if r.sharedAssist != nil {
				break
			}
			step()
		}
		if run := r.sharedAssist; run == nil || run.care != careSupply || e.assistTask == nil || e.char.Gold != f.gold || f.run.pc != 2 {
			t.Fatal("no uncharged native supply order for the genuine interruption")
		}
	}
	checkout := func() {
		t.Helper()
		for range 90 {
			if r.sharedAssist == nil {
				break
			}
			*now = now.Add(time.Second)
			w.stepResidentSharedAssist(e)
		}
		if r.sharedAssist != nil {
			t.Fatal("native counter did not settle")
		}
	}
	login := func() {
		t.Helper()
		old := e
		w.removeAIActor(actor)
		*now = now.Add(time.Second)
		e = w.placeAIActor(actor, old.floor, old.x, old.y)
		if e == nil || e == old || r.workLedger != l {
			t.Fatal("expected a new entity with the in-process ledger")
		}
	}
	book()
	if mode == "relogin_before_checkout" {
		old := e.assistTask
		login()
		if old.result().State == assistTaskRunning || old.result().State == assistTaskCompleted || e.char.Gold != f.gold || w.contractItemCount(e, f.missing) != 0 {
			t.Fatal("an unpaid pre-login order was not stopped cleanly")
		}
		// A fresh dispatch is allowed; the old order itself never settles.
		book()
	}
	if mode == "stale_checkout" || mode == "revoked_budget" {
		before := e.char.Gold
		if mode == "stale_checkout" {
			l.entry(f.entryID).Status = residentWorkDropped
		} else {
			before = f.price - 1
			e.char.Gold = before // checkout must recheck, not trust the old quote
		}
		checkout()
		if w.contractItemCount(e, f.missing) != 0 || e.char.Gold != before || f.run.pc != 2 || r.script != nil {
			t.Fatal("stale order charged or resumed the original stop")
		}
		return
	}
	checkout()
	_, paid := w.residentScriptNamedItem(e, f.missing.Name)
	if got := f.gold - e.char.Gold; paid == nil || w.contractItemCount(e, f.missing) != 1 || got != f.price || f.run.pc != 2 {
		t.Fatalf("checkout: count=%d debit=%d want=%d pc=%d", w.contractItemCount(e, f.missing), got, f.price, f.run.pc)
	}
	w.observeResidentWorkLedger(e)
	if l.Resume == nil || l.Resume.checkpoint == nil || l.Resume.checkpoint.run != f.run || l.Resume.Entry != f.entryID ||
		residentSelectedBid(r.intent).Script != p.ID || !now.Before(r.intent.Until) {
		t.Fatal("checkout did not reach an actual selected dispatch of the original run")
	}
	if mode == "no_bag_gap" {
		w.stepResidentSelectedSkill(e)
		for range 20 {
			if r.script != f.run || f.run.pc != 2 {
				break
			}
			*now = now.Add(time.Second)
			w.stepResidentScript(e)
		}
		checkPaidBagFlightAdvance2703(t, w, e, f, destination, key)
		return
	}
	if w.freeBagSlots(e) != 2 || len(w.contractShortfalls(e, p.Requirements())) != 1 || w.residentScriptReady(e, p) {
		t.Fatal("expected an actual two-slot entry but a three-slot contract gap")
	}
	if _, noSpace := w.residentInterruptedPreparation(e, p); noSpace == nil || noSpace.Kind != shortfallBag {
		t.Fatal("fixture has a legal remedy and cannot prove the no-space branch")
	}
	w.residentScriptOffer(e, w.residentDecisionState(e))
	if l.Resume == nil || l.block(key) != nil {
		t.Fatal("ranking alone was treated as a dispatch")
	}
	w.stepResidentSelectedSkill(e)
	parked := l.block(key)
	if parked == nil || l.Resume != nil || r.script != nil || f.run.pc != 2 ||
		!parked.RetryAfter.Equal(now.Add(residentBlockFirstRetry)) || parked.NeedCount != 0 {
		t.Fatal("first divergence: selected paid PC2 did not move to a bounded bag wait")
	}
	// Old saves have no in-process proof: even the saved work row is not a
	// live resume. This is separate from the same-process relog arm below.
	saved := l.clone()
	if saved.Resume != nil || saved.entry(f.entryID).Status != residentWorkDropped {
		t.Fatal("a snapshot copied the permission to resume an unverified run")
	}
	free := func() {
		t.Helper()
		w.dropItem(e, fillSlot)
		if w.freeBagSlots(e) != 3 {
			t.Fatal("ordinary drop did not free the missing slot")
		}
	}
	notAdvanced := func() {
		t.Helper()
		if r.script != nil || r.sharedAssist != nil || f.run.pc != 2 || e.char.Gold != f.gold-f.price || w.contractItemCount(e, f.missing) != 1 {
			t.Fatal("waiting, rejection or relog advanced the PC or replayed checkout")
		}
	}
	if mode == "room_before_release" {
		free()
	}
	*now = parked.RetryAfter.Add(-time.Second)
	w.observeResidentWorkLedger(e)
	if offered, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); offered == p || !parked.Released.IsZero() {
		t.Fatal("paid step was offered before the existing block clock")
	}
	notAdvanced()
	*now = parked.RetryAfter
	w.observeResidentWorkLedger(e)
	if parked.Released != *now {
		t.Fatal("releasing the wait prematurely dropped the paid step")
	}
	notAdvanced()
	if mode != "room_before_release" {
		if offered, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); offered == p {
			t.Fatal("release without room was treated as ordinary reselection")
		}
	}
	switch mode {
	case "still_full_expires":
		*now = f.run.expires
	case "other_life":
		e.char.Trans++ // same session, but a different life generation
	case "changed_task":
		p.Purpose = "修订后的任务" // one canonical revision changes, with the same script ID
	case "cancelled":
		l.entry(f.entryID).Status = residentWorkDropped
	case "wrong_ticket":
		slot, _ := w.residentScriptNamedItem(e, f.missing.Name)
		copy := *paid
		e.inv[slot] = &copy // same template and contents, not the paid object
	case "relogin_after_checkout":
		login()
		if _, current := w.residentScriptNamedItem(e, f.missing.Name); current == nil || current == paid {
			t.Fatal("relogin did not rebuild the paid inventory")
		}
	}
	if mode != "room_before_release" && mode != "still_full_expires" {
		free()
	}
	w.observeResidentWorkLedger(e)
	switch mode {
	case "room_after_release", "room_before_release", "relogin_before_checkout":
		state := w.residentDecisionState(e)
		if offered, _ := w.residentScriptOffer(e, state); offered != p {
			t.Fatal("ordinary scoring did not offer the saved original step")
		}
		// Use the real ranker and chooser; do not write an intent, a PC or a
		// cooldown to make the desired route win.
		w.chooseResidentIntent(e)
		if got := residentSelectedBid(r.intent); got.Goal != "script" || got.Script != p.ID {
			t.Fatalf("ordinary selection chose another action: %+v", got)
		}
		_, held := w.residentScriptNamedItem(e, f.missing.Name)
		if held != paid || f.run.pc != 2 {
			t.Fatal("selection itself used or replaced the paid item")
		}
		w.stepResidentSelectedSkill(e)
		for range 20 {
			if r.script != f.run || f.run.pc != 2 {
				break
			}
			*now = now.Add(time.Second)
			w.stepResidentScript(e)
		}
		checkPaidBagFlightAdvance2703(t, w, e, f, destination, key)
		if w.aiActors.workLedgerStats.Resumed != 1 {
			t.Fatal("expected exactly one measured resume")
		}
	default:
		notAdvanced()
		if l.Resume != nil || l.entry(f.entryID).Status != residentWorkDropped ||
			w.aiActors.workLedgerStats.Resumed != 0 || w.aiActors.workLedgerStats.ResumeFailed != 1 {
			t.Fatal("invalid paid step was not explicitly abandoned exactly once")
		}
		for _, event := range actor.history {
			if event.Kind == "台账" && strings.Contains(event.Text, "放弃原步骤") {
				return
			}
		}
		t.Fatal("no explicit abandonment in the ledger history")
	}
}

func checkPaidBagFlightAdvance2703(t *testing.T, w *World, e *entity, f blockedLedgerFlight, destination int, key string) {
	t.Helper()
	r := e.aiActor.resident
	entry := r.workLedger.find(residentTierShort, key)
	if entry == nil || entry.ID != f.entryID || r.script != f.run || f.run.pc != 3 || e.floor != destination ||
		w.contractItemCount(e, f.missing) != 0 || e.char.Gold != f.gold-f.price {
		t.Fatalf("same row/run and PC2→3 required: floor=%d pc=%d ticket=%d debit=%d", e.floor, f.run.pc, w.contractItemCount(e, f.missing), f.gold-e.char.Gold)
	}
}
