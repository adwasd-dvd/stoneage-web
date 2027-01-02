package world

import (
	"encoding/json"
	"log/slog"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/store"
)

// Controlled department from usedFixture; the feather offer, preflight and
// single sale all use native code. This is not the consecutive scheduler test.
func TestResidentDepartmentHeroPC0OneSlot2178(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatal("required isolated game data unavailable; PC0 fixture not run")
	}
	for _, tc := range []struct {
		name  string
		shell bool
	}{{"shell_one_slot_requotes", true}, {"no_shell_separate_preflight", false}} {
		t.Run(tc.name, func(t *testing.T) {
			w, counter, _, _, _ := usedFixture(t)
			w.Do(func() {
				checkResidentDepartmentHeroPC0OneSlot2178(t, w, counter, tc.shell, nil)
			})
			if w.Panics() != 0 {
				t.Fatal("world panic is not a preflight result")
			}
		})
	}
}

func checkResidentDepartmentHeroPC0OneSlot2178(t *testing.T, w *World, counter *entity, shell bool, afterSale func(*entity, *time.Time, *residentWorkBlock, int)) {
	t.Helper()
	const quest, feather, shellID = "hero-island-entry", "feather:1000", 2414
	e, now, _ := waitCapResident(t, w, false)
	p, r := e.aiActor, e.aiActor.resident
	// Set the starting position of this controlled counter input; no travel credit.
	w.removeFromFloor(e)
	e.x, e.y = counter.x-1, counter.y
	w.addToFloor(e)
	posFloor, posX, posY, life := e.floor, e.x, e.y, e.char.ID
	e.char.Level, e.char.Gold, e.char.Trans = 102, 0, 1
	e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 180, 180, 180, 100
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.setEventDone(4)
	e.setEventNow(2)
	r.nextGearSupply = now.Add(time.Hour)
	r.training.gateRecheck = now.Add(45 * time.Second)
	petSlot := e.pets.Battle
	pet := w.petAt(e, petSlot)
	if pet == nil {
		t.Error("fixture missing the battle pet")
		return
	}
	for pet.Level < e.char.Level {
		pet.Level++
		w.petLevelUp(pet)
	}
	pet.VariableAI, pet.HP = 10000, w.petMaxHP(pet)
	if err := w.EnableResidentWorkLedger("on"); err != nil {
		t.Error(err)
		return
	}
	prog := &residentHeroIslandEntryScript
	if len(prog.Code) != 1 || len(prog.Code[0]) != 2 || prog.Code[0][0] != "activity" || prog.Code[0][1] != quest {
		t.Error("fixture requires the unchanged native activity at PC0")
		return
	}
	w.aiActors.activityScripts = map[string]*activities.Script{quest: prog}
	w.aiActors.scripts = map[string]*activities.Script{prog.ID: prog}
	plan := activityPlanByID(t, quest)
	e.inv = &inventory{}
	for i := bagFirst; i < len(e.inv); i++ {
		e.inv[i] = &Item{ID: testTrash, QuestReward: true}
	}
	for i := bagFirst; i < bagFirst+3; i++ {
		e.inv[i] = &Item{ID: testMaterial, Pile: 4}
	}
	if shell {
		def := w.game.Items[shellID]
		if def == nil {
			t.Error("required shell definition 2414 missing")
			return
		}
		e.inv[bagFirst+3] = w.newItem(def)
		e.inv[bagFirst+3].QuestReward = true
	}
	pool := make([]*Item, itemPoolLimit(e))
	for i := range pool {
		pool[i] = &Item{ID: testMaterial}
	}
	e.char.Pool = poolString(pool)
	poolBefore := e.char.Pool
	if e.floor != fishingVillage || e.floor != counter.floor || !residentCounter(counter).reached(e.x, e.y) ||
		!w.aiActors.adaptiveTraining || !r.training.gateLayover || w.inventoryPileLimit(e) != 4 || w.freeBagSlots(e) != 0 ||
		w.countItem(e, testMaterial) != 12 || w.hasItem(e, shellID) != shell || w.residentQuestFeatherCount(e, feather) != 0 {
		t.Error("fixture must start at the counter with three full piles, zero free slots and no ticket")
		return
	}
	before := *e.inv
	values := make(map[int]Item, len(before))
	for i, it := range before {
		if it != nil {
			values[i] = *it
		}
	}
	bagMatches := func(sold bool) bool {
		for i, it := range *e.inv {
			if sold && i == bagFirst {
				if it != nil {
					return false
				}
				continue
			}
			if it != before[i] || it != nil && *it != values[i] {
				return false
			}
		}
		return true
	}
	keep := prog.Requirements().Items
	q := w.quoteLivelihoodDepartmentSlot(e, counter, bagFirst, keep)
	fo := w.residentFeatherOffer(e, fishingVillage, feather, maxGold(e.char.Trans))
	if q.offer.shop != counter || q.offer.count != 4 || q.offer.total <= 0 || fo.shop == nil || fo.good.price <= 0 || fo.count != 1 {
		t.Errorf("first missing native quote: sale=%+v feather=%+v", q, fo)
		return
	}
	if plan.StartFeather != 0 || len(plan.EntryFeathers) != 0 || plan.RepeatTripAfter != 0 {
		t.Error("fixture no longer has exactly one potential transport leg")
		return
	}
	want := fo.good.price + w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) + heroStorageReserve(e, plan)
	start := want - q.offer.total
	if start < 0 || want >= maxGold(e.char.Trans) {
		t.Errorf("one native pile cannot hit the exact target: start=%d target=%d", start, want)
		return
	}
	e.char.Gold = start
	if live := w.quoteLivelihoodDepartmentSlot(e, counter, bagFirst, keep); live.offer != q.offer {
		t.Error("first pile quote changed after computing the initial balance")
		return
	}
	initialShelf, _, ok := w.readUsedShelf()
	if !ok {
		t.Error("native shelf unreadable before preflight")
		return
	}
	checkAssets := func(stage string, sold bool) bool {
		t.Helper()
		gold, slots, serial := start, 0, initialShelf.Serial
		if sold {
			gold, slots, serial = want, 1, serial+1
		}
		s, _, read := w.readUsedShelf()
		if !read || s.Serial != serial || e.char.Gold != gold || w.freeBagSlots(e) != slots || !bagMatches(sold) ||
			e.char.Pool != poolBefore || w.residentQuestFeatherCount(e, feather) != 0 ||
			p.entity != e || e.char.ID != life || e.floor != posFloor || e.x != posX || e.y != posY ||
			e.pets.Battle != petSlot || w.petAt(e, petSlot) != pet {
			t.Errorf("%s: gold=%d/%d slots=%d/%d serial=%v/%v full asset/identity comparison failed", stage,
				e.char.Gold, gold, w.freeBagSlots(e), slots, s.Serial, serial)
			return false
		}
		return true
	}
	step, stepOK := w.residentActivityStep(e, plan)
	paidLeg := stepOK && step.Target.Floor == fishingVillage && step.Target.Action == "feather" && step.Target.To == 1000 &&
		step.Lack != nil && step.Lack.Name == feather && step.Lack.Need() == 1
	pre, ready := w.residentQuestTravelQuote(e, plan)
	if !paidLeg {
		if shell || ready || pre.goldGap != nil || pre.needsBagSpace {
			t.Errorf("first route mismatch: shell=%t ok=%t phase=%q target=%+v lack=%+v blocked=%q quote=%+v ready=%t",
				shell, stepOK, step.Phase, step.Target, step.Lack, step.Blocked, pre, ready)
			return
		}
		if checkAssets("no shell has a different native entry before dispatch", false) {
			t.Logf("no shell: no paid PC0 leg, ok=%t phase=%q target=%+v lack=%+v blocked=%q", stepOK, step.Phase, step.Target, step.Lack, step.Blocked)
		}
		return
	}
	if ready || pre.needsBagSpace || pre.cost != fo.good.price || pre.goldGap == nil ||
		pre.goldGap.Kind != shortfallGold || pre.goldGap.Have != start || pre.goldGap.Need != want ||
		w.residentQuestDepartureBlock(e) != "" || w.residentQuestTrialBlock(e, plan) != "" {
		t.Errorf("paid PC0 before sale: want cost=%d have=%d need=%d and funds first, got %+v ready=%t", fo.good.price, start, want, pre, ready)
		return
	}
	// Initialize the real observer as the earlier PC0-boundary fixture does.
	// This is not a scheduler witness. Do not write a blocked row or queue.
	w.observeResidentWorkLedger(e)
	l := r.workLedger
	if l == nil || !l.observed || l.lastGold != start || l.Resume != nil || len(l.ResumeNext) != 0 {
		t.Error("initial observer did not produce an uncommitted ledger")
		return
	}
	bid := residentBid{Goal: "quest", Quest: quest, Script: prog.ID}
	r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
	e.stepTokens = StepBurst
	at := w.now()
	w.runResidentScoredAction(e, bid)
	b := l.block("script:" + prog.ID)
	if b == nil || b.Bid.Goal != "script" || b.Bid.Script != prog.ID || b.earnQuest != quest ||
		!b.At.Equal(at) || b.Reason != residentBlockGold || b.NeedGold != want || b.filling(w.now()) ||
		r.earnGoal == nil || r.earnGoal.Target != want || !r.earnGoal.Until.Equal(b.earnStartUntil) || !at.Before(b.earnStartUntil) ||
		w.residentFareBlock(e) != b || !w.residentLedgerPlanReady(e, l) || !checkAssets("native preflight is not a sale", false) {
		_, otherSale := w.junkSaleRemedy(e, keep)
		t.Errorf("first dispatch did not produce the unfilled script order: block=%+v earn=%+v goal=%q ordinary sale estimate now=%d", b, r.earnGoal, p.goal, otherSale)
		return
	}
	// One call through the preparation controller, without elapsed-clock or
	// scheduler claims. If packing/care/another native action wins, keep red.
	prepared := w.prepareAIResident(e)
	if !checkAssets("single cabinet settlement", true) || !prepared {
		t.Errorf("preparation did not commit the first live sale: prepared=%t goal=%q", prepared, p.goal)
		return
	}
	postStep, postOK := w.residentActivityStep(e, plan)
	post, ready := w.residentQuestTravelQuote(e, plan)
	if !postOK || postStep.Target.Floor != fishingVillage || postStep.Target.Action != "feather" || postStep.Target.To != 1000 ||
		postStep.Lack == nil || postStep.Lack.Name != feather || postStep.Lack.Need() != 1 ||
		post.goldGap != nil || w.residentQuestDepartureBlock(e) != "" || w.residentQuestTrialBlock(e, plan) != "" {
		t.Errorf("after settlement: route/qualification/money still blocked: step=%+v quote=%+v", postStep, post)
		return
	}
	if shell {
		featherCounter := residentCounter(fo.shop)
		reachable := featherCounter.reached(e.x, e.y) || len(w.aiResidentPath(e, featherCounter)) != 0
		if !ready || post.needsBagSpace || post.cost != fo.good.price || post.offer != fo || !reachable || needsHeroStorage(e) || w.heroEntrySlotBlocked(e) {
			t.Errorf("with shell, one slot must cover the still-unbought ticket at the same native quote: %+v ready=%t reachable=%t", post, ready, reachable)
			return
		}
	} else if ready || !post.needsBagSpace {
		t.Errorf("same paid leg without a shell must still need bag space, not another gold remedy: %+v ready=%t", post, ready)
		return
	}
	if checkAssets("post-settlement quote must not buy, start, or move", true) && afterSale != nil {
		afterSale(e, now, b, fo.good.price)
	}
}

// Reuse the exact shell preflight and checked native counter settlement. Do
// not inject later gold, tickets, movement, or a resume row. Restart the
// resident from the saved SQLite roster in a fresh World after the original
// native run advances, then let the scheduler make more decisions.
func TestResidentDepartmentHeroPaidReload2810(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatal("required isolated game data unavailable; paid reload not run")
	}
	const quest, feather = "hero-island-entry", "feather:1000"
	w, counter, _, _, _ := usedFixture(t)
	plan := activityPlanByID(t, quest)
	var (
		clock, paidUntil time.Time
		life             int64
		wallet           int
		pool             string
		advanced         bool
	)
	// Read-only witnesses; subtests are emitted only on the original reload failure.
	type reloadProbe struct {
		present, sameLife, samePool, complete, shell bool
		floor, gold, tickets                         int
		fare                                         time.Time
	}
	probe := func(world *World, e *entity, fare time.Time) reloadProbe {
		if e == nil {
			return reloadProbe{}
		}
		return reloadProbe{present: true, sameLife: e.char.ID == life, samePool: e.char.Pool == pool,
			complete: world.nativeActivityComplete(e, plan), shell: world.hasItem(e, 2414),
			floor: e.floor, gold: e.char.Gold, tickets: world.residentQuestFeatherCount(e, feather), fare: fare}
	}
	probeCharacter := func(world *World, c store.Character, fare time.Time) reloadProbe {
		return probe(world, &entity{char: c, floor: c.Floor, inv: parseInventory(c.Items)}, fare)
	}
	var beforeLogout, afterLogout, disk reloadProbe
	var beforeFareOutcome, afterFareOutcome residentScriptExperience
	var profileKey string
	w.Do(func() {
		checkResidentDepartmentHeroPC0OneSlot2178(t, w, counter, true, func(e *entity, now *time.Time, b *residentWorkBlock, fare int) {
			r, actor := e.aiActor.resident, e.aiActor
			l, from := r.workLedger, b.At
			resumeKey := residentBidWorkKey(residentBid{Goal: "quest", Quest: quest, Script: b.Bid.Script})
			for _, p := range w.aiActors.profiles {
				p.suspended = p != actor
			}
			funded, resumeCount := e.char.Gold, w.aiActors.workLedgerStats.Resumed
			life, pool = e.char.ID, e.char.Pool
			*now = now.Add(time.Second)
			w.observeResidentWorkLedger(e)
			order := l.Resume
			if order == nil || order.Key != resumeKey || order.Bid.Quest != quest || order.Bid.Script != residentHeroIslandEntryScript.ID ||
				!order.Since.Equal(*now) || order.Away != int(now.Sub(from).Seconds()) || order.ticketPaid || e.floor != fishingVillage {
				t.Error("sale did not release the original unpaid PC0 work")
				return
			}
			var run *residentScriptRun
			payments, departures := 0, 0
			for tick := 1; tick <= 900; tick++ {
				*now = now.Add(time.Second)
				before, floor := e.char.Gold, e.floor
				w.stepAIActors(*now, false, true, false)
				if e.char.ID != life || e.char.Pool != pool || actor.entity != e {
					t.Errorf("resident or stored goods changed at step %d", tick)
					return
				}
				if e.char.Gold != before {
					payments++
					paidUntil = r.nativeRouteFees[heroEntryFareKey]
					if payments != 1 || before-e.char.Gold != fare || floor != fishingVillage ||
						!now.Before(paidUntil) || w.residentQuestFeatherCount(e, feather) != 1 {
						t.Errorf("step %d: not one actual purchase, delta=%d fare=%d count=%d", tick, before-e.char.Gold, fare, payments)
						return
					}
				}
				if floor == fishingVillage && e.floor != fishingVillage {
					departures++
					if departures != 1 || payments != 1 || e.floor != 1000 || w.residentQuestFeatherCount(e, feather) != 0 {
						t.Errorf("step %d: expected actual ticket consumption and one native village departure, got floor %d", tick, e.floor)
						return
					}
				}
				if candidate := r.script; candidate != nil && candidate.script == &residentHeroIslandEntryScript && run == nil {
					if candidate.pc != 0 || w.aiActors.workLedgerStats.Resumed != resumeCount+1 {
						t.Error("not the original run at PC 0")
						return
					}
					run = candidate
				}
				if run != nil && run.pc > 0 && e.floor == 500 && w.nativeActivityComplete(e, plan) {
					if payments != 1 || departures != 1 || e.char.Gold != funded-fare || !w.hasItem(e, 2414) {
						t.Error("PC advance was not backed by exactly one fare and the original shell")
						return
					}
					advanced, wallet, clock = true, e.char.Gold, *now
					profileKey = actor.key
					beforeFareOutcome = r.scriptExperience[residentHeroIslandEntryScript.ID]
					beforeLogout = probe(w, e, r.nativeRouteFees[heroEntryFareKey])
					w.removeAIActor(actor)
					afterFareOutcome = r.scriptExperience[residentHeroIslandEntryScript.ID]
					afterLogout = probe(w, e, r.nativeRouteFees[heroEntryFareKey])
					return
				}
			}
			t.Errorf("original work did not complete: payments=%d departures=%d run=%v floor=%d", payments, departures, run != nil, e.floor)
		})
	})
	if !advanced || w.Panics() != 0 || !w.Flush(8*time.Second) {
		t.Fatal("no saved native advance to reload")
	}
	var saved aiActorSave
	var diskReadError, diskMissing, diskDecodeError bool
	if raw, err := w.db.GetKV(t.Context(), profileKey); err != nil {
		diskReadError = true
	} else if raw == "" {
		diskMissing = true
	} else if json.Unmarshal([]byte(raw), &saved) != nil {
		diskDecodeError = true
	} else {
		disk = probeCharacter(w, saved.Character, saved.NativeRouteFees[heroEntryFareKey])
	}
	next := New(w.game, w.db, slog.Default(), 1)
	defer close(next.fam.saves)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	next.now = func() time.Time { return clock }
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	if err := next.EnableResidentWorkLedger("on"); err != nil {
		t.Fatal(err)
	}
	prog := &residentHeroIslandEntryScript
	next.aiActors.scripts = map[string]*activities.Script{prog.ID: prog}
	next.aiActors.activityScripts = map[string]*activities.Script{quest: prog}
	actor := next.aiActors.profiles[aiCompanionProfiles]
	for _, p := range next.aiActors.profiles {
		p.suspended = p != actor
	}
	decoded := probeCharacter(next, actor.char, actor.resident.nativeRouteFees[heroEntryFareKey])
	sameProfileKey := actor.key == profileKey
	savedFloor := next.game.Floors[actor.char.Floor]
	tileWalkable := savedFloor != nil && next.game.Tiles.Walkable(savedFloor, actor.char.X, actor.char.Y)
	next.startAIResident(actor)
	e := actor.entity
	if e == nil || e.char.ID != life || e.floor != 500 || e.char.Gold != wallet || e.char.Pool != pool ||
		!next.nativeActivityComplete(e, plan) || !next.hasItem(e, 2414) || !actor.resident.nativeRouteFees[heroEntryFareKey].Equal(paidUntil) ||
		next.residentQuestFeatherCount(e, feather) != 0 {
		// Select one fixed leaf per phase in the order of the original predicates.
		// Keep errors at separate source lines: focus may not return message text.
		emit := func(phase string, got reloadProbe, wantShell bool, wantFare time.Time, okField string) {
			check := func(field string, f func(*testing.T)) { t.Run("reload_diag_"+phase+"_"+field, f) }
			switch {
			case phase == "disk" && diskReadError:
				check("kv_read", func(t *testing.T) { t.Error("fixture profile KV read failed") })
			case phase == "disk" && diskMissing:
				check("kv_missing", func(t *testing.T) { t.Error("fixture profile KV absent after flush") })
			case phase == "disk" && diskDecodeError:
				check("kv_decode", func(t *testing.T) { t.Error("fixture profile KV did not decode") })
			case phase == "decoded" && !sameProfileKey:
				check("profile", func(t *testing.T) { t.Error("restored profile is not the saved profile") })
			case !got.present:
				check("entity", func(t *testing.T) { t.Error("resident entity absent") })
			case !got.sameLife:
				check("life", func(t *testing.T) { t.Error("resident life changed") })
			case got.floor != 500:
				check("floor", func(t *testing.T) { t.Error("resident floor changed") })
			case got.gold != wallet:
				check("gold", func(t *testing.T) { t.Error("resident wallet changed") })
			case !got.samePool:
				check("pool", func(t *testing.T) { t.Error("resident storage changed") })
			case !got.complete:
				check("complete", func(t *testing.T) { t.Error("native completion predicate changed") })
			case got.shell != wantShell:
				check("shell", func(t *testing.T) { t.Error("resident shell differs from the phase expectation") })
			case !got.fare.Equal(wantFare):
				check("fare", func(t *testing.T) { t.Error("resident fare deadline differs from the phase expectation") })
			case got.tickets != 0:
				check("tickets", func(t *testing.T) { t.Error("resident holds a consumed ticket") })
			default:
				check(okField, func(t *testing.T) {})
			}
		}
		// A recorded paid-script extension is not another charge. Normalize it
		// only for intermediate evidence; the original placement check is strict.
		expectedFare := func(prior time.Time, out residentScriptExperience) time.Time {
			if out.InputValue > 0 && out.Until.After(prior) {
				return out.Until
			}
			return prior
		}
		beforeWantFare := expectedFare(paidUntil, beforeFareOutcome)
		afterWantFare := expectedFare(beforeWantFare, afterFareOutcome)
		beforeOK, afterOK, decodedOK := "ok", "ok", "ok"
		if !beforeWantFare.Equal(paidUntil) {
			beforeOK = "ok_paid_extension"
		}
		if !afterWantFare.Equal(beforeWantFare) {
			afterOK = "ok_paid_extension"
		}
		shellDef := w.game.Items[2414]
		wantSavedShell := shellDef == nil || !shellDef.DropAtLogout
		if !wantSavedShell {
			t.Run("reload_diag_context_shell_drop_at_logout", func(t *testing.T) {})
		}
		if !tileWalkable {
			t.Run("reload_diag_context_saved_tile_unwalkable", func(t *testing.T) {})
		}
		decodedWantFare := afterWantFare
		if disk.present {
			// Native loading may restore an unexpired paid outcome missing from
			// the explicit deadline, but must not undo the saved deadline.
			decodedWantFare = disk.fare
			out := saved.ScriptExperience[residentHeroIslandEntryScript.ID]
			if clock.Before(out.Until) {
				decodedWantFare = expectedFare(decodedWantFare, out)
			}
			if !decodedWantFare.Equal(disk.fare) {
				decodedOK = "ok_paid_extension"
			}
		}
		emit("before_logout", beforeLogout, true, beforeWantFare, beforeOK)
		emit("after_logout", afterLogout, wantSavedShell, afterWantFare, afterOK)
		emit("disk", disk, wantSavedShell, afterWantFare, "ok")
		emit("decoded", decoded, wantSavedShell, decodedWantFare, decodedOK)
		emit("placed", probe(next, e, actor.resident.nativeRouteFees[heroEntryFareKey]), true, paidUntil, "ok")
		t.Fatal("new World did not reload the paid resident, wallet and consumed ticket")
	}
	for range 30 {
		clock = clock.Add(time.Second)
		next.stepAIActors(clock, false, true, false)
		if actor.entity != e || actor.entity.char.Gold != wallet || next.residentQuestFeatherCount(e, feather) != 0 ||
			!actor.resident.nativeRouteFees[heroEntryFareKey].Equal(paidUntil) || next.aiActors.workLedgerStats.Resumed != 0 {
			t.Fatal("reload permitted a repeated debit, ticket or resumed old dispatch")
		}
	}
}
