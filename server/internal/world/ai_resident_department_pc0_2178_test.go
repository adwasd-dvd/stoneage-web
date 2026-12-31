package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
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
				checkResidentDepartmentHeroPC0OneSlot2178(t, w, counter, tc.shell)
			})
			if w.Panics() != 0 {
				t.Fatal("world panic is not a preflight result")
			}
		})
	}
}

func checkResidentDepartmentHeroPC0OneSlot2178(t *testing.T, w *World, counter *entity, shell bool) {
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
	checkAssets("post-settlement quote must not buy, start, or move", true)
}
