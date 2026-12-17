package world

import (
	"crypto/sha256"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Publish through the native interpreter, including checkout and resumption.
func publishLedgerFlight(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script) *experienceScript {
	t.Helper()
	return publishLedgerFlightUsing(t, w, e, now, program, "feather:3000")
}

func publishLedgerFlightUsing(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, feather string) *experienceScript {
	t.Helper()
	w.EnableExperienceScripts()
	r := e.aiActor.resident
	e.inv = &inventory{}
	e.char.Gold = 100000
	_, e.char.MP = w.maxHPMP(e)
	r.nextGearSupply = now.Add(time.Hour)
	program.Floor = e.floor
	item := activities.ContractItem{Name: feather, Count: 1}
	program.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{item}}).Contract
	program.Code = [][]string{{"useitem", item.Name}, {"end"}}
	w.aiActors.scriptStarts = map[int][]residentScriptEntry{
		e.floor: {{program: program, anchor: activities.Point{e.x, e.y}, trial: true}},
	}
	w.observeResidentWorkLedger(e)
	w.startResidentScript(e, program)
	w.observeResidentWorkLedger(e)
	original := r.script
	for range 45 {
		if r.script == nil {
			break
		}
		*now = now.Add(time.Second)
		w.stepResidentScript(e)
	}
	block := r.workLedger.block("script:" + program.ID)
	if r.script != nil || block == nil || block.checkpoint == nil || block.checkpoint.run != original {
		t.Fatal("the original interpreter did not retain the blocked feather checkpoint")
	}
	remedies, blocked := w.residentInterruptedPreparation(e, program)
	if blocked != nil || len(remedies) != 1 {
		t.Fatal("existing preparation could not quote the required feather")
	}
	// Exercise the shared entry also used by #714's planner. The active
	// checkpoint identifies the source without the planner's own files.
	if !w.holdResidentSupply(e, []supplyLine{remedies[0].supplyLine()}, "台账规划 · 补给", nil, nil) {
		t.Fatal("the shared executor refused the native quote")
	}
	runResidentSupply(t, w, e)
	if len(w.experienceScripts) != 0 || r.experienceDraft == nil || r.experienceDraft.checkpoint != original {
		t.Fatal("native purchase alone must leave an unverified draft tied to the blocked run")
	}
	w.observeResidentWorkLedger(e)
	if r.workLedger.Resume == nil || r.workLedger.Resume.checkpoint == nil {
		t.Fatal("the paid native supply did not queue the original checkpoint")
	}
	for range 60 {
		if len(w.experienceScripts) != 0 {
			break
		}
		// Keep the ledger and executor on the same simulated clock after
		// the shared supply helper has advanced it.
		n := w.now().Add(time.Second)
		w.now = func() time.Time { return n }
		w.stepAIActors(n, true, true, false)
	}
	if len(w.experienceScripts) != 1 {
		t.Fatalf("native purchase, feather consumption and original completion published %d versions (floor=%d draft=%t script=%t resume=%t held=%t)", len(w.experienceScripts), e.floor, r.experienceDraft != nil, r.script != nil, r.workLedger.Resume != nil, r.sharedAssist != nil)
	}
	var lesson *experienceScript
	for _, published := range w.experienceScripts {
		lesson = published
	}
	return lesson
}

func TestExperienceScriptFromNativeLedgerFlight(t *testing.T) {
	w, db, _ := setup(t)
	player := newChar(t, db, "experience-panel", fishingVillage, 91, 90)
	player.Gold = 100000
	w.Enter(player, &fakeClient{})
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		lesson := publishLedgerFlight(t, w, e, now, program)
		r := e.aiActor.resident
		item := activities.ContractItem{Name: "feather:3000", Count: 1}
		human := w.players[int(player.ID)]
		spec := lesson.spec
		line, ok := w.experienceScriptOrder(spec)
		if !ok || lesson.program.ID != spec.version() {
			t.Fatal("the published version must compile against current shop rules")
		}

		if !w.warpForAny(human, spec.Floor, line.shop.x, line.shop.y+1, false) {
			t.Fatal("could not place the player by the native counter")
		}
		human.inv = &inventory{}
		if entry := w.experienceScriptEntry(human, lesson); entry.Reason != "" || !entry.Native {
			t.Fatalf("validated script is unavailable to an eligible player: %s", entry.Reason)
		}
		command := proto.AssistTaskControl{ID: lesson.program.ID, ConfirmGold: true, ConfirmItems: []int{spec.Item}, GoldLimit: spec.Price}
		if _, result := w.startAssistTask(human, proto.AssistTaskControl{ID: lesson.program.ID}); result.Reason != assistReasonConfirmation {
			t.Fatal("purchase started without panel confirmation")
		}
		startOrder := func(buyer *entity) *playerAssistTask {
			t.Helper()
			var task *playerAssistTask
			if isResident(buyer) {
				hold, reply := w.holdResidentAssist(buyer, command, lesson.program.Title)
				if hold == nil {
					t.Fatalf("resident refused valid lesson: %s", reply.Detail)
				}
				task = hold.task
			} else {
				run, reply := w.startAssistTask(buyer, command)
				if run == nil {
					t.Fatalf("player refused valid lesson: %s", reply.Detail)
				}
				task = run
			}
			return task
		}
		checkAlreadySupplied := func(buyer *entity) {
			t.Helper()
			gold, usage, inv := buyer.char.Gold, w.experienceUsage, *buyer.inv
			task := startOrder(buyer)
			// Another source fills the gap after confirmation but before checkout.
			w.addItem(buyer.inv, w.newItem(line.good.def))
			if w.countItem(buyer, spec.Item) != 1 {
				t.Fatal("expected one incoming feather before checkout")
			}
			if isResident(buyer) {
				runResidentSupply(t, w, buyer)
			} else {
				for range 2 {
					if buyer.assistTask == task {
						w.stepCareSupply(buyer, task)
					}
				}
			}
			if result := task.result(); result.State != assistTaskCompleted || result.Detail != "到店核对后已不需要补给" || buyer.assistTask != nil {
				t.Fatalf("satisfied order did not finish cleanly: %+v", result)
			}
			if buyer.char.Gold != gold || w.countItem(buyer, spec.Item) != 1 || w.experienceUsage != usage {
				t.Fatal("satisfied order changed the balance, inventory or checkout totals")
			}
			*buyer.inv = inv
		}
		// Change one eligibility condition between confirmation and checkout.
		// Neither buyer should pay or record a rejection against the lesson.
		checkStaleOrder := func(buyer *entity, cause string) {
			t.Helper()
			verified, usage, gold := lesson.verified, w.experienceUsage, buyer.char.Gold
			checkout := w.now().Add(time.Second)
			if cause == "expiry" {
				lesson.verified = checkout.Add(-experienceScriptLifetime)
			}
			task := startOrder(buyer)
			code := program.Code
			if cause == "source revision" {
				program.Code = [][]string{{"useitem", item.Name}, {"waitmap", "3000"}, {"end"}}
			}
			if isResident(buyer) {
				runResidentSupply(t, w, buyer)
			} else {
				w.now = func() time.Time { return checkout }
				w.stepCareSupply(buyer, task)
			}
			// Restore only the changed condition at the same checkout tick.
			if !w.now().Equal(checkout) || w.experienceScriptUsable(lesson) {
				t.Fatalf("%s: expected unusable lesson at checkout, time offset %v", cause, w.now().Sub(checkout))
			}
			program.Code, lesson.verified = code, verified
			if !w.experienceScriptUsable(lesson) {
				t.Fatalf("%s: lesson still unusable after restoration", cause)
			}
			if result := task.result(); result.Reason != assistReasonFailed || result.Detail != "经验、商店报价或可用预算已变化，请重新核对" {
				t.Fatalf("%s: unexpected feedback: %+v", cause, result)
			}
			if task.state != "stopped" || buyer.assistTask != nil || buyer.char.Gold != gold || w.countItem(buyer, spec.Item) != 0 {
				t.Fatalf("%s: order did not stop cleanly: %+v", cause, task.result())
			}
			if w.experienceUsage != usage || lesson.failures != 0 || lesson.residentFailures != 0 {
				t.Fatalf("%s counted as a checkout", cause)
			}
		}
		checkFeatherProof(t, w, human, lesson, line)
		func() {
			defer addAlternativeFeatherRecords(w, lesson)()
			gap := itemShortfall(line.item, 0)
			task := &playerAssistTask{gap: &gap, reason: assistReasonMissingItem}
			task.help.attempts = 1
			plan := w.assistHelpPlan(human, task)
			if plan.PriorFeatherFlight == "" || plan.FeatherPriceConflict == "" || plan.FeatherNeedsRecheck == "" ||
				plan.FillGold != spec.Price || !slices.Equal(plan.items, command.ConfirmItems) || !slices.Contains(plan.Options, "fill") {
				t.Fatalf("mixed player history changed the order: %+v", plan.assistHelpFacts)
			}
			gold := human.char.Gold
			for _, invalid := range []proto.AssistTaskControl{
				{ID: command.ID, ConfirmItems: command.ConfirmItems, GoldLimit: spec.Price},
				{ID: command.ID, ConfirmGold: true, GoldLimit: spec.Price},
				{ID: command.ID, ConfirmGold: true, ConfirmItems: command.ConfirmItems, GoldLimit: spec.Price + 1},
			} {
				if run, reply := w.startAssistTask(human, invalid); run != nil || reply.Reason != assistReasonConfirmation || human.char.Gold != gold || human.assistTask != nil {
					t.Fatal("mixed history bypassed player confirmation")
				}
			}
		}()
		checkStaleOrder(human, "expiry")
		checkStaleOrder(human, "source revision")
		checkAlreadySupplied(human)
		// The buyer's funds changed after confirmation, before the native call.
		unfunded, reply := w.startAssistTask(human, command)
		if unfunded == nil {
			t.Fatalf("could not start budget probe: %s", reply.Detail)
		}
		savedGold := human.char.Gold
		human.char.Gold = 0
		w.stepCareSupply(human, unfunded)
		if human.assistTask != nil || human.char.Gold != 0 || w.countItem(human, spec.Item) != 0 || lesson.failures != 0 {
			t.Error("buyer budget shortfall counted against the shared lesson or moved money")
		}
		human.char.Gold = savedGold
		buyAsPlayer := func(version *experienceScript) {
			t.Helper()
			run, result := w.startAssistTask(human, command)
			if run == nil || run.experienceScript != version {
				t.Fatalf("native panel task was refused: %s", result.Detail)
			}
			before := human.char.Gold
			playerNow := w.now()
			w.now = func() time.Time { return playerNow }
			for range 60 {
				if human.assistTask == nil {
					break
				}
				human.stepTokens = 2
				w.tickPlayerAssistTasks()
				playerNow = playerNow.Add(time.Second)
			}
			if run.result().State != assistTaskCompleted || before-human.char.Gold != spec.Price || w.countItem(human, spec.Item) != 1 {
				t.Fatal("player did not receive precisely the confirmed native purchase")
			}
		}
		buyAsPlayer(lesson)
		if _, result := w.startAssistTask(human, command); result.Reason != assistReasonUnavailable {
			t.Fatal("player could buy a second feather despite having the required item")
		}

		if !w.warpForAny(e, spec.Floor, human.x, human.y, false) {
			t.Fatal("could not return the resident to the shop")
		}
		checkFeatherProof(t, w, e, lesson, line)
		checkStaleOrder(e, "expiry")
		checkStaleOrder(e, "source revision")
		checkAlreadySupplied(e)
		// Neither an empty budget nor a changed quote tries the lesson.
		for _, stop := range []string{"budget", "quote", "bag"} {
			hold, reply := w.holdResidentAssist(e, command, lesson.program.Title)
			if hold == nil {
				t.Fatalf("could not start %s probe: %s", stop, reply.Detail)
			}
			gold, price := e.char.Gold, lesson.spec.Price
			inv := *e.inv
			if stop == "bag" {
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					e.inv[i] = &Item{ID: 1500}
				}
			} else if stop == "budget" {
				e.char.Gold = 0
			} else {
				lesson.spec.Price++
			}
			before := e.char.Gold
			runResidentSupply(t, w, e)
			if e.char.Gold != before || w.countItem(e, spec.Item) != 0 || e.assistTask != nil {
				t.Error("stale order charged or left the task active")
			}
			*e.inv = inv
			e.char.Gold, lesson.spec.Price = gold, price
			if lesson.failures != 0 || lesson.residentFailures != 0 || !w.experienceScriptUsable(lesson) {
				t.Errorf("%s disabled an untried lesson: %d failures, %d resident", stop, lesson.failures, lesson.residentFailures)
			}
		}
		e.aiActor.resident.nextSupplyRetry = time.Time{}
		remedy := residentScriptRemedy{kind: remedyBuy, npc: line.shop, good: line.good, count: 1,
			shortfall: scriptShortfall{Kind: shortfallItem, Item: line.item, Need: 1}}
		if !w.prepareResidentScript(e, program, remedy) || e.assistTask == nil || e.assistTask.experienceScript != lesson {
			t.Fatal("resident preparation did not select the verified shared version")
		}
		runResidentSupply(t, w, e)
		if w.countItem(e, spec.Item) != 1 || lesson.purchases != 2 {
			t.Fatal("expected one settled purchase per executor user")
		}

		want := experienceScriptUsage{Published: 1, Player: experienceCheckouts{Purchased: 1}, Resident: experienceCheckouts{Purchased: 1}}
		if w.experienceUsage != want {
			t.Errorf("checkout totals include untried stops or drafts: %+v", w.experienceUsage)
		}
		d := *e.aiActor.resident.experienceDraft
		settle := func(candidate experienceScriptDraft) {
			w.settleExperienceDraft(e, &residentScriptRun{
				residentScriptFrame: residentScriptFrame{script: program},
				experienceDraft:     &candidate,
			})
		}
		verifiedNow := w.now().Add(time.Second)
		w.now = func() time.Time { return verifiedNow }
		w.noteExperienceCheckout(lesson, human, false)
		w.noteExperienceCheckout(lesson, e, false)
		if lesson.failures != 2 || lesson.residentFailures != 1 || !w.experienceScriptUsable(lesson) {
			t.Fatal("human refusal disabled a resident lesson")
		}
		w.noteExperienceCheckout(lesson, e, false)
		if lesson.failures != 3 || lesson.residentFailures != 2 || w.experienceScriptUsable(lesson) {
			t.Fatal("two resident checkout rejections did not suspend the lesson")
		}
		verifiedAt := lesson.verified
		foreign, previous, expired := d, d, d
		foreign.life++
		previous.trans++
		expired.purchased = verifiedNow.Add(-experienceProofWindow)
		for name, candidate := range map[string]experienceScriptDraft{
			"other character": foreign,
			"other rebirth":   previous,
			"expired":         expired,
		} {
			settle(candidate)
			if w.experienceScripts[spec.key()] != lesson || lesson.verified != verifiedAt || lesson.residentFailures != 2 {
				t.Fatalf("%s receipt replaced or refreshed the suspended version", name)
			}
		}
		fresh := expired
		fresh.purchased = fresh.purchased.Add(time.Nanosecond)
		settle(fresh)
		if w.experienceScripts[spec.key()] != lesson || lesson.verified != verifiedNow || lesson.residentFailures != 0 || !w.experienceScriptUsable(lesson) {
			t.Fatal("valid receipt just inside the proof window did not restore the same version")
		}
		d.spec.Price++
		settle(d)
		if w.experienceScripts[spec.key()] != lesson || w.experienceScriptEntry(e, lesson).Reason != "已经持有前往该地的羽毛" {
			t.Fatal("failed revision replaced the previous validated version")
		}
		// Revised source bytes require fresh evidence. A native purchase
		// followed by actual flight through the revised script can replace it.
		program.Floor = spec.Floor
		program.Code = [][]string{{"useitem", line.item.Name}, {"waitmap", "3000"}, {"end"}}
		if w.experienceScriptUsable(lesson) {
			t.Fatal("changed source instructions kept an old script eligible")
		}
		for i, it := range e.inv {
			if it != nil && it.ID == spec.Item {
				e.inv[i] = nil
			}
		}
		if !w.prepareResidentScript(e, program, remedy) || e.assistTask.experienceScript != nil {
			t.Fatal("revised source should make a fresh native trial")
		}
		runResidentSupply(t, w, e)
		w.startResidentScript(e, program)
		for range 30 {
			if e.aiActor.resident.script == nil {
				break
			}
			w.stepResidentScript(e)
		}
		revised := w.experienceScripts[spec.key()]
		if revised == nil || revised.program.ID == lesson.program.ID || w.experienceScriptByID(lesson.program.ID) != nil {
			t.Fatal("new native evidence did not produce a distinct revision")
		}
		want.Reverified, want.Revised = 1, 1
		want.Player.Rejected, want.Resident.Rejected = 1, 2
		if w.experienceUsage != want {
			t.Errorf("receipt totals after replacing lesson: %+v", w.experienceUsage)
		}
		// Both buyers can afford the same item at the same counter. Only
		// the version ID distinguishes a stale confirmation from a new one.
		human.inv = &inventory{}
		if !w.warpForAny(e, spec.Floor, human.x, human.y, false) || w.countItem(e, spec.Item) != 0 {
			t.Fatal("expected the resident back at the counter without a feather")
		}
		humanGold, residentGold := human.char.Gold, e.char.Gold
		if task, reply := w.startAssistTask(human, command); task != nil || reply.Reason != assistReasonUnknownTask {
			t.Fatalf("player stale confirmation: %+v", reply)
		}
		if hold, reply := w.holdResidentAssist(e, command, lesson.program.Title); hold != nil || reply.Reason != assistReasonUnknownTask {
			t.Fatalf("resident stale confirmation: %+v", reply)
		}
		if human.char.Gold != humanGold || e.char.Gold != residentGold || w.countItem(human, spec.Item) != 0 || w.countItem(e, spec.Item) != 0 || w.experienceUsage != want {
			t.Fatal("stale confirmations changed balances, items or checkout totals")
		}
		revisionVerified := revised.verified
		command.ID = revised.program.ID
		buyAsPlayer(revised)
		hold, reply := w.holdResidentAssist(e, command, revised.program.Title)
		if hold == nil || hold.task.experienceScript != revised {
			t.Fatalf("resident could not use revision: %+v", reply)
		}
		runResidentSupply(t, w, e)
		if e.assistTask != nil || residentGold-e.char.Gold != spec.Price || w.countItem(e, spec.Item) != 1 {
			t.Fatal("expected one resident purchase on the revised lesson")
		}
		want.Player.Purchased++
		want.Resident.Purchased++
		if w.experienceUsage != want || revised.purchases != 2 || lesson.purchases != 2 {
			t.Fatalf("post-revision totals: %+v, revised %d, previous %d", w.experienceUsage, revised.purchases, lesson.purchases)
		}
		// The next supply request has only the source script and its shortfall.
		// The resident must discover the replacement without a version ID.
		e.inv = &inventory{}
		residentGold = e.char.Gold
		if !w.prepareResidentScript(e, program, remedy) || e.assistTask == nil || e.assistTask.experienceScript != revised {
			t.Fatal("resident did not automatically select the revised lesson")
		}
		runResidentSupply(t, w, e)
		want.Resident.Purchased++
		if e.assistTask != nil || residentGold-e.char.Gold != spec.Price || w.countItem(e, spec.Item) != 1 {
			t.Fatal("automatic revision selection did not settle exactly one purchase")
		}
		if w.experienceUsage != want || revised.purchases != 3 || lesson.purchases != 2 {
			t.Fatalf("automatic revision totals: %+v, revised %d, previous %d", w.experienceUsage, revised.purchases, lesson.purchases)
		}
		// Purchasing does not extend the proof. At expiry the same shortfall
		// must use ordinary supply without crediting either lesson.
		if !revised.verified.Equal(revisionVerified) {
			t.Fatal("purchasing refreshed the revision proof")
		}
		expiry := revisionVerified.Add(experienceScriptLifetime)
		w.now = func() time.Time { return expiry.Add(-time.Nanosecond) }
		// The player opens the quote just before expiry and confirms at
		// the deadline. Only resident preparation may fall back to supply.
		human.inv = &inventory{}
		humanGold = human.char.Gold
		if task, reply := w.startAssistTask(human, proto.AssistTaskControl{ID: command.ID}); task != nil || reply.Reason != assistReasonConfirmation {
			t.Fatalf("expected a confirmation prompt just before expiry: %+v", reply)
		}
		w.now = func() time.Time { return expiry }
		entry := w.experienceScriptEntry(human, revised)
		if entry.Reason == "" {
			t.Fatal("expired revision still offered to the player")
		}
		if task, reply := w.startAssistTask(human, command); task != nil || reply.Reason != assistReasonUnavailable || reply.Detail != entry.Reason {
			t.Fatalf("expected the panel's expiry reason on confirmation: %+v", reply)
		}
		if human.assistTask != nil || human.char.Gold != humanGold || w.countItem(human, spec.Item) != 0 || w.experienceUsage != want || revised.failures != 0 {
			t.Fatal("expired player confirmation started supply, moved funds or items, or changed lesson feedback")
		}
		e.inv = &inventory{}
		residentGold = e.char.Gold
		// An explicit dispatch cannot silently substitute ordinary supply.
		if hold, reply := w.holdResidentAssist(e, command, revised.program.Title); hold != nil || reply.Reason != assistReasonUnavailable || reply.Detail != entry.Reason {
			t.Fatalf("resident dispatch at revision expiry: %+v", reply)
		}
		if r.sharedAssist != nil || e.assistTask != nil || e.char.Gold != residentGold || w.countItem(e, spec.Item) != 0 ||
			w.experienceUsage != want || revised.failures != 0 || revised.residentFailures != 0 {
			t.Fatal("expired resident dispatch occupied the executor or changed funds, items or feedback")
		}
		if !w.prepareResidentScript(e, program, remedy) || e.assistTask == nil || e.assistTask.experienceScript != nil {
			t.Fatal("expired revision did not fall back to ordinary supply")
		}
		runResidentSupply(t, w, e)
		if e.assistTask != nil || residentGold-e.char.Gold != spec.Price || w.countItem(e, spec.Item) != 1 {
			t.Fatal("ordinary supply did not settle exactly one purchase after expiry")
		}
		if w.experienceUsage != want || revised.purchases != 3 || lesson.purchases != 2 || w.experienceScripts[spec.key()] != revised {
			t.Fatalf("ordinary supply changed lesson records: %+v, revised %d, previous %d", w.experienceUsage, revised.purchases, lesson.purchases)
		}
		if err := w.EnableResidentWorkLedger("shadow"); err != nil || w.experienceScriptByID(revised.program.ID) != nil {
			t.Fatal("shadow mode exposed an executable lesson")
		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("shared supply verification intercepted %d world panics", n)
	}
}

func TestExperienceScriptStatus(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() { ledgerResident(t, w, "on"); w.EnableResidentPacing() })
	if s := w.ResidentStatus(1).SupplyExperience; s.Enabled || s.Usage != (experienceScriptUsage{}) {
		t.Fatalf("disabled: %+v", s)
	}
	w.Do(func() { w.EnableExperienceScripts() })
	if s := w.ResidentStatus(1).SupplyExperience; !s.Enabled || s.Usage != (experienceScriptUsage{}) {
		t.Fatalf("enabled with no receipts: %+v", s)
	}
	w.Do(func() {
		w.experienceUsage.Published++
		if err := w.EnableResidentWorkLedger("shadow"); err != nil {
			t.Error(err)
		}
	})
	if s := w.ResidentStatus(1).SupplyExperience; s.Enabled || s.Usage.Published != 1 {
		t.Fatalf("shadow: %+v", s)
	}
}

func TestExperienceScriptUnsupportedFeatherProducesSuggestion(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, program := ledgerResident(t, w, "on")
		w.EnableExperienceScripts()
		e.inv = &inventory{}
		e.char.Gold = 0
		gap := scriptShortfall{Kind: shortfallItem, Item: activities.ContractItem{Name: "feather:3000"}, Need: 1}
		suggestion, ok := w.experienceSuggestion(e, program.ID, gap)
		if !ok || suggestion.Reproduce == "" || suggestion.Verify == "" || suggestion.Destination != 3000 {
			t.Fatal("missing affordable ability needs a reproducible, verifiable suggestion")
		}
		w.noteResidentScriptSkip(e, program, &gap)
		if !slices.ContainsFunc(e.aiActor.history, func(event aiActorMilestone) bool { return event.Kind == "辅助改进建议" }) {
			t.Fatal("the in-game diagnosis did not record the assistant suggestion")
		}
		e.char.Gold = 100000
		remedy, ok := w.itemRemedy(e, gap, w.residentRemedySource(e))
		if !ok || w.contractItemCount(e, gap.Item) != 0 {
			t.Fatal("expected an affordable feather still missing from the bag")
		}
		if _, ok := w.experienceSuggestion(e, program.ID, gap); ok {
			t.Fatal("available supply still reported as a missing capability")
		}
		if !w.holdResidentSupply(e, []supplyLine{remedy.supplyLine()}, "补给", nil, nil) {
			t.Fatal("resident could not start the quoted purchase")
		}
		runResidentSupply(t, w, e)
		if w.contractItemCount(e, gap.Item) != 1 {
			t.Fatal("expected one feather after checkout")
		}
		// A delayed report of the old gap must respect the current inventory
		// even when the resident can no longer afford another purchase.
		e.char.Gold = 0
		if _, ok := w.experienceSuggestion(e, program.ID, gap); ok {
			t.Fatal("stale shortfall produced a suggestion for an owned feather")
		}
		if slices.ContainsFunc(program.Code, func(line []string) bool { return line[0] == "village_supply" }) ||
			len(w.experienceScripts) != 0 {
			t.Fatal("diagnostic created or edited executable instructions")
		}
	})
}

// Use a real published lesson, not a synthetic success flag.
func checkFeatherProof(t *testing.T, w *World, e *entity, lesson *experienceScript, line supplyLine) {
	t.Helper()
	gap := itemShortfall(line.item, 0)
	task := &playerAssistTask{gap: &gap, reason: assistReasonMissingItem, goldRemaining: line.good.price}
	task.help.attempts = 1
	original := *lesson
	defer func() { *lesson = original; w.experienceScriptsEnabled = true }()
	plan := w.assistHelpPlan(e, task)
	if !strings.Contains(plan.PriorFeatherFlight, "历史记录") || !strings.Contains(plan.PriorFeatherFlight, "当前背包仍缺一张") || !slices.Contains(plan.Options, "fill") {
		t.Fatalf("resident=%t missing proof %+v", isResident(e), plan.assistHelpFacts)
	}
	stats := ScriptHelpStats{}
	q := &assistHelpRequest{plan: plan, stats: &stats}
	q.recordRequest()
	if stats.WithFeatherProof != 1 || stats.AdvancedWithFeatherProof != 0 {
		t.Fatal("request counted as progress")
	}
	state := assistHelpState{progress: q}
	state.advance()
	state.advance()
	if stats.AdvancedWithFeatherProof != 1 {
		t.Fatal("progress not counted exactly once")
	}
	for _, mutate := range []func(){
		func() { lesson.spec.Price++ }, func() { lesson.spec.Item++ }, func() { lesson.spec.X++ }, func() { lesson.spec.Destination++ }, func() { lesson.spec.SourceVersion[0]++ },
		func() { lesson.verified = w.now().Add(-experienceScriptLifetime) }, func() { lesson.residentFailures = 2 }, func() { w.experienceScriptsEnabled = false },
	} {
		mutate()
		fresh := w.assistHelpPlan(e, task)
		if fresh.PriorFeatherFlight != "" || !slices.Equal(plan.Options, fresh.Options) || plan.matches(fresh) {
			t.Fatal("invalid proof or changed authority")
		}
		if !isResident(e) {
			paused := &playerAssistTask{}
			w.setTaskGap(e, paused, gap, "缺票")
			remedy := paused.gapView.gaps[0].Remedy
			if strings.Contains(remedy, "居民曾按现价") || strings.Contains(remedy, "待复验") != (fresh.FeatherNeedsRecheck != "") || strings.Contains(remedy, "不同价格") != (fresh.FeatherPriceConflict != "") || paused.gapView.fillGold != line.good.price {
				t.Errorf("invalid history in paused remedy %q", remedy)
			}
		}
		*lesson = original
		w.experienceScriptsEnabled = true
	}
	if isResident(e) {
		task.goldRemaining--
		fresh := w.assistHelpPlan(e, task)
		if fresh.PriorFeatherFlight != "" || slices.Contains(fresh.Options, "fill") {
			t.Error("proof exceeded budget")
		}
	}
}

// Keep the native publication intact and seed two independent historical
// sources at the same counter. Only the original has a current matching quote.
func addAlternativeFeatherRecords(w *World, lesson *experienceScript) func() {
	var records []*experienceScript
	for _, id := range []string{"other-price", "other-expired"} {
		source := *w.aiActors.scripts[lesson.spec.Source]
		source.ID = id
		w.aiActors.scripts[id] = &source
		record := *lesson
		record.spec.Source = id
		record.spec.SourceVersion = flightLessonVersion(&source)
		if id == "other-price" {
			record.spec.Price++
		} else {
			record.verified = w.now().Add(-experienceScriptLifetime)
		}
		record.program.ID = record.spec.version()
		w.experienceScripts[record.spec.key()] = &record
		records = append(records, &record)
	}
	return func() {
		for _, record := range records {
			delete(w.experienceScripts, record.spec.key())
			delete(w.aiActors.scripts, record.spec.Source)
		}
	}
}

func TestExperienceSourceDigestCompatibility(t *testing.T) {
	p := &activities.Script{ID: "route", Code: [][]string{{"end"}}}
	const prefix = `{"ID":"route","StartFeather":0,"Floor":0,"StartItem":"","RequiredItems":null,"Entries":null,"Requires":{"wildLevel":[0,0]},"Code":[["end"]]`
	pinned := sha256.Sum256([]byte(prefix + "}"))
	for _, tc := range []struct {
		lines  []int
		suffix string
	}{
		{nil, `,"SourceLines":null}`}, {[]int{3}, `,"SourceLines":[3]}`},
	} {
		p.SourceLines = tc.lines
		if experienceSourceVersion(p) != pinned || flightLessonVersion(p) != sha256.Sum256([]byte(prefix+tc.suffix)) {
			t.Fatal("route or lesson digest format changed")
		}
	}
}
