package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// #615 A / #2570: pairing readiness and monopolizing the resident's turn
// are different questions. Five village arms; the extra World inside
// both_ready is an independent boss-entry regression, not a skipped journey.
func TestResidentShinzoWaitYieldsForOwnLevel615(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" || os.Getenv("STONEAGE_TEST_DATA") == "" || os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") == "" {
		t.Skip("requires the original, fishing expansion and script library fixtures")
	}
	for _, tc := range []struct {
		name                string
		level               int
		peerCaves, ordinary bool
	}{
		{"underlevel_peer_missing_cave", MaxLevel - 1, false, false},
		{"underlevel_peer_four_caves_done", MaxLevel - 1, true, false},
		{"maxlevel_peer_missing_cave", MaxLevel, false, false},
		{"both_ready", MaxLevel, true, false},
		{"ordinary_four_caves_done", MaxLevel - 1, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runShinzoWait615(t, path, tc.level, tc.peerCaves, tc.ordinary, false)
			if tc.name == "both_ready" {
				t.Run("native_two_person_frog_entry", func(t *testing.T) {
					runShinzoWait615(t, path, MaxLevel, true, false, true)
				})
			}
		})
	}
}

// Same seed, residents, native clocks and spend prerequisites as the ordinary
// arm. Remove only the completed visit association after the actual exit.
// This control tests the two old clocks, not whether the old arm can settle XP.
func TestResidentShinzoGearReturnWithoutKey615(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" || os.Getenv("STONEAGE_TEST_DATA") == "" || os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") == "" {
		t.Skip("requires the original, fishing expansion and script library fixtures")
	}
	runShinzoWaitTrial615(t, path, MaxLevel-1, true, true, false, true)
}

func runShinzoWait615(t *testing.T, path string, level int, peerCaves, ordinary, bossEntry bool) {
	t.Helper()
	runShinzoWaitTrial615(t, path, level, peerCaves, ordinary, bossEntry, false)
}

func runShinzoWaitTrial615(t *testing.T, path string, level int, peerCaves, ordinary, bossEntry, omitGearReturnKey bool) {
	t.Helper()
	runShinzoWaitWindow615(t, path, level, peerCaves, ordinary, bossEntry, omitGearReturnKey, nil)
}

func runShinzoWaitWindow615(t *testing.T, path string, level int, peerCaves, ordinary, bossEntry, omitGearReturnKey bool, long *shinzoPracticeLong615) {
	t.Helper()
	w, _, g := trainingCampaignTestWorld(t)
	completed := false
	w.Do(func() {
		clock := w.now
		start := clock()
		now := start
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if long != nil {
			w.RecordAIHistory = true // use the native debit ledger in this new arm only
		}
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		for _, p := range w.aiActors.profiles {
			p.suspended = true
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.EnableMMTrainingCampaign()
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.rnd = rand.New(rand.NewPCG(6152570, 1))
		if len(w.aiActors.profiles) < aiCompanionProfiles+3 || w.aiActors.pilot != nil || !w.aiActors.petFirstCampaign || !w.aiActors.fixedLevelingCampaign || w.Rules.EncounterRate <= 0 {
			t.Error("fixture: native scheduler, both campaign switches and real encounters required")
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		if ordinary {
			p = w.aiActors.profiles[aiCompanionProfiles+1]
		}
		q := w.aiActors.profiles[aiCompanionProfiles+2]
		floor, x, y, ox, oy := fishingVillage, 61, 56, 66, 82
		if bossEntry {
			floor, x, y, ox, oy = 30605, 7, 10, 7, 10 // same native checkpoint as MMShinzoRetry
		}
		if mapFloor := w.game.Floors[floor]; mapFloor == nil || !w.game.Tiles.Walkable(mapFloor, x, y) || !w.game.Tiles.Walkable(mapFloor, ox, oy) {
			t.Error("fixture: missing the frozen village or boss cells")
			return
		}
		e, o := w.placeAIActor(p, floor, x, y), w.placeAIActor(q, floor, ox, oy)
		if e == nil || o == nil || e == o || e.aiActor != p || o.aiActor != q || p.entity != e || q.entity != o ||
			residentCampaignProfile(e) == ordinary || !residentCampaignProfile(o) {
			t.Error("fixture: wrong or missing resident identities")
			return
		}
		if g.Battle == nil || g.Battle.Enemies[1] == nil || g.Battle.Temps[g.Battle.Enemies[1].TempNo] == nil {
			t.Error("fixture: missing native starter definition")
			return
		}
		for _, m := range []*entity{e, o} {
			m.char.Level, m.char.Trans, m.char.Points, m.char.Exp = MaxLevel, 0, 0, 0
			m.char.Charm, m.char.Gold = 100, 50000
			// Same native starter, carried bag and health; no training/quest
			// intent, route, task handle, receipt, cooldown or party is seeded.
			m.char.Vital, m.char.Str, m.char.Tgh, m.char.Dex = 100, 100, 100, 100
			if bossEntry {
				// Build for surviving the opening turn, not winning solo.
				// The native risk precondition below still has to reject solo.
				m.char.Vital, m.char.Str, m.char.Tgh, m.char.Dex = 200, 10, 200, 20
			}
			m.inv = &inventory{}
			m.pets = parsePets("")
			pet := w.petFromEnemy(g.Battle.Enemies[1])
			pet.Owner = m.char.ID
			m.pets.Pets[0], m.pets.Battle = pet, 0
			m.char.HP, m.char.MP = w.maxHPMP(m)
			m.setEventDone(4)
			for _, event := range transNeedEvents {
				if m != o || peerCaves || event != 46 {
					m.setEventDone(event)
				}
			}
			if bossEntry {
				if g.Items[19622] == nil || w.addItem(m.inv, w.newItem(g.Items[19622])) < 0 {
					t.Error("fixture: missing the native bead")
					return
				}
				// Isolate the frog entry from original-pet binding in this trial.
				// These starters are not bound MM trainees or blessing recipients.
				m.aiActor.mmCareOnly = true
				m.setEventNow(69)
			}
		}
		e.char.Level = level
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if kingGateIncomplete(e) || kingGateIncomplete(o) == peerCaves || !o.eventDone(39) || !o.eventDone(40) || !o.eventDone(42) || o.eventDone(46) != peerCaves ||
			e.party != nil || o.party != nil || e.busy() || o.busy() || w.belowEncounterHP(e, 75) || w.belowEncounterHP(o, 75) || shinzoWait615PetNeedsFood(w, e) || shinzoWait615PetNeedsFood(w, o) || e.eventNow(69) != bossEntry || o.eventNow(69) != bossEntry || e.eventDone(70) || o.eventDone(70) {
			t.Error("fixture: wrong native events, independent availability or health")
			return
		}
		if !bossEntry && w.fishingTrainingTransport() == nil {
			t.Error("fixture: missing native training transport; do not interpret no progress")
			return
		}
		wantSelf, wantPeer := !ordinary && level == MaxLevel, peerCaves
		if w.shinzoParticipant(e) != wantSelf || w.shinzoParticipant(o) != wantPeer || (w.shinzoPartner(e) == o) != (wantSelf && wantPeer) {
			t.Error("fixture: own and peer eligibility changed; not a wait-policy sample")
			return
		}
		// Release the second resident at the following normal decision slot,
		// not for the entire window. First dispatch is uniquely attributable.
		p.suspended, p.nextStep = false, start
		q.suspended, q.nextStep = false, start.Add(residentStepGap)
		const peerWait = "等同伴完成四洞"
		if p.goal == peerWait {
			t.Error("fixture: stale peer wait before the first resident decision")
			return
		}
		var trace *shinzoWait615Trace
		if !bossEntry && level == MaxLevel-1 {
			initial := readShinzoWait615Trace(w, e)
			trace = &shinzoWait615Trace{start: start, actor: p, initial: initial, previous: initial, ordinary: ordinary}
			if ordinary && peerCaves && !omitGearReturnKey && long == nil {
				trace.short = &shinzo615ShortEvidence{}
			}
			defer func() { trace.finish(t, now) }()
		}
		var gearReturn *residentGearShopRecheck
		gearReorders, firstDueChecked := 0, false
		pulse := func() (waits bool, actorFrame shinzoWait615Frame, trainingAdvance bool) {
			trace.beforeResident(t, w, e, now)
			r := p.resident
			due := gearReturn != nil && !p.suspended && !now.Before(p.nextStep) && !now.Before(w.aiActors.nextTick)
			oldPaced, previousRank := p.pacedStep, r.intent.Ranking
			var menu residentPracticeRankingTrace
			var beforeChoice shinzo615QuestProgress
			sampleMenu := trace != nil && ordinary && due && !firstDueChecked && e.floor == fishingVillage
			if sampleMenu {
				beforeChoice = trace.readQuestProgress(e, now, "", 0)
				r.practiceRankingTrace = &menu
			}
			long.phase(t, w, e, start, now, "resident", w.tickAIActors)
			if sampleMenu {
				r.practiceRankingTrace = nil
			}
			if ordinary && gearReturn == nil && r.gearShopRecheck != nil && r.gearShopRecheck.landed {
				gearReturn = r.gearShopRecheck
				if omitGearReturnKey {
					r.gearShopRecheck = nil // only intervention in the paired control
				}
			}
			if due && p.pacedStep.After(oldPaced) && e.floor == fishingVillage && !firstDueChecked {
				firstDueChecked = true
				held, throttled := now.Before(gearReturn.intent.Until), now.Before(gearReturn.nextIntent)
				if !held || !throttled || previousRank != gearReturn.intent.Ranking {
					t.Error("fixture: the first actual return dispatch did not carry both old shop clocks and the same selection")
				}
				t.Logf("gear return +%s actual_dispatch=true remove_key=%t held=%t throttle=%t old_remaining=%s/%s",
					now.Sub(start), omitGearReturnKey, held, throttled, gearReturn.intent.Until.Sub(now), gearReturn.nextIntent.Sub(now))
				logShinzo615PracticeMenu(t, trace.seq+1, now.Sub(start), omitGearReturnKey, menu, r.intent, previousRank != r.intent.Ranking)
				if menu.calls == 1 && menu.quest != "" {
					trace.questID, trace.questEvent = menu.quest, menu.questStage.event
					t.Logf("r5 seq=%d +%s quest_offer=%q stage_observed=%t phase=%q route=%q target_floor=%d native_travel_quote=%t event=%d active=%t done=%t before_dispatch=%+v (offer and before-state, not an executed step)",
						trace.seq+1, now.Sub(start), menu.quest, menu.questStage.observed, menu.questStage.phase, menu.questStage.routeAction, menu.questStage.targetFloor,
						menu.questStage.quotedTravel, menu.questStage.event, menu.questStage.active, menu.questStage.done, beforeChoice)
				}
				if menu.freshQuestDeferred && (omitGearReturnKey || !menu.gearOwnLevelGap || !menu.nearFreshQuest || !menu.practiceWon || menu.fusionWon || !menu.nativePetListed) {
					t.Error("fresh quote deferred without the same keyed, native own-level practice comparison")
				}
				if omitGearReturnKey && (r.intent != gearReturn.intent || !r.nextIntent.Equal(gearReturn.nextIntent) ||
					e.assistTask != nil || r.sharedAssist != nil || r.gearShopRecheck != nil) {
					t.Error("no-key control reopened the shop ranking or dispatched work at the first held beat")
				}
			}
			if gearReturn != nil && gearReturn.choiceAt.Equal(now) {
				if gearReturn.reopened {
					gearReorders++
				}
				held, throttled := now.Before(gearReturn.intent.Until), now.Before(gearReturn.nextIntent)
				t.Logf("gear return +%s native_choice=true held=%t throttle=%t rank_replaced=%t reorders=%d",
					now.Sub(start), held, throttled, previousRank != r.intent.Ranking, gearReorders)
				if !held || !throttled || previousRank == r.intent.Ranking || r.gearShopRecheck != nil {
					t.Error("same-visit choice must consume the exception and install a native ranking within the two old clocks")
				}
			}
			// Attribute the wait to this dispatch, before another executor runs.
			waits, actorFrame = p.goal == peerWait, readShinzoWait615(w, e)
			trace.observe(t, w, e, now, "resident", waits, false)
			long.phase(t, w, e, start, now, "field_recovery", w.tickConfiguredFieldRecovery)
			trace.observe(t, w, e, now, "field_recovery", false, false)
			trainBefore := readShinzoTraining615(w, e)
			long.phase(t, w, e, start, now, "assist_task", w.tickPlayerAssistTasks)
			trainAfter := readShinzoTraining615(w, e)
			trainingAdvance = trainBefore.advancedTo(trainAfter)
			if trace != nil && trace.short != nil {
				trace.short.assistBefore, trace.short.assistAfter = trainBefore, trainAfter
			}
			trace.observe(t, w, e, now, "assist_task", false, trainingAdvance)
			long.phase(t, w, e, start, now, "stay_encounter", w.tickHumanStayEncounters)
			trace.observe(t, w, e, now, "stay_encounter", false, false)
			return
		}
		before := readShinzoWait615(w, e)
		peerBefore := readShinzoWait615(w, o)
		if ordinary && !omitGearReturnKey {
			defer func() {
				if !firstDueChecked || gearReorders != 1 || gearReturn == nil || p.resident.gearShopRecheck == gearReturn {
					t.Error("need exactly one observed native rerank from the same completed gear visit, separate from real progress")
				}
			}()
		}
		if now.Before(w.aiActors.nextTick) {
			t.Error("fixture: initial clock missed the native scheduler slot")
			return
		}
		steps := w.aiActors.nativeSteps
		if bossEntry {
			boss := w.shinzoNPC(floor)
			if boss == nil || !w.npcEnemyValid(boss) || w.guardAttackRisk(e, boss, boss.name) == "" ||
				w.partyCandidate(o, e) != e || w.shinzoLeg(e) != shinzoBoss || !w.residentSharedAssistProgram(w.importedAssistRoutes[shinzoBoss].program) {
				t.Error("fixture: missing route, risky native boss or independently eligible pair")
				return
			}
			pulse()
			if w.aiActors.nativeSteps != steps+1 || e.fight == nil || o.fight == nil || e.fight.room == nil || e.fight.room != o.fight.room || e.fight.room.npc != boss ||
				len(e.fight.room.members) != 2 || e.fight.room.members[0] != e || e.fight.room.members[1] != o || e.party == nil || o.party != e.party {
				t.Error("native first decision did not start the same real two-person frog fight")
				return
			}
			room, party := e.fight.room, e.party
			me, other := e.fight, o.fight
			meSlot, otherSlot := me.slot, other.slot
			turn := room.turn
			uncharged := func() bool {
				return before.noRouteCharge(w, e) && peerBefore.noRouteCharge(w, o) &&
					w.countItem(e, 19622) == 1 && w.countItem(o, 19622) == 1
			}
			stillPaired := func() bool {
				return p.entity == e && q.entity == o && e.aiActor == p && o.aiActor == q &&
					e.party == party && o.party == party && party.leader() == e && party.slots[1] == o &&
					e.fight == me && o.fight == other && me.room == room && other.room == room &&
					me.b == room.b && other.b == room.b && me.slot == meSlot && other.slot == otherSlot && meSlot != otherSlot &&
					room.npc == boss && len(room.members) == 2 && room.members[0] == e && room.members[1] == o
			}
			if !stillPaired() || !uncharged() {
				t.Error("pair entry changed resident/party/fight binding, gold, fares or beads")
				return
			}
			// The next pacing tick may precede a real battle tick. Visit the
			// native scheduler slots in order; require the original room to
			// resolve its next turn, not just the clock or scheduler to move.
			battleDue := w.aiActors.nextBattleTick
			if !battleDue.After(start) || battleDue.After(start.Add(2*time.Minute)) {
				t.Error("fixture: no bounded next native battle tick")
				return
			}
			for {
				next := w.aiActors.nextTick
				if !next.After(now) || next.After(battleDue) {
					t.Error("fixture: could not reach the reserved battle tick through native slots")
					return
				}
				now = next
				pulse()
				if e.fight == nil && o.fight == nil {
					t.Error("both fights cleared: no independently bound settlement; not continued co-battle")
					return
				}
				if !stillPaired() || !uncharged() || w.aiActors.nativeSteps != steps+1 {
					t.Error("subsequent native tick split/restarted the pair, dispatched a solo step or changed gold, fares or beads")
					return
				}
				if now.Equal(battleDue) {
					if !w.aiActors.nextBattleTick.After(now) || room.turn != turn+1 {
						t.Error("original two-person frog room did not resolve exactly one subsequent native turn")
					}
					break
				}
				if room.turn != turn || w.aiActors.nextBattleTick != battleDue {
					t.Error("unexpected early frog turn or changed battle deadline before its native tick")
					return
				}
			}
			completed = !t.Failed()
			return
		}

		waits, actorFrame, trainingAdvance := pulse()
		if w.aiActors.nativeSteps != steps+1 || !p.nextStep.After(start) || q.nextStep.Before(start.Add(residentStepGap)) {
			t.Error("fixture: first observation was not the focal resident's uniquely due natural decision")
			return
		}
		first := readShinzoWait615(w, e)
		if wantSelf {
			if !wantPeer && (!waits || actorFrame != before || first != before || e.party != nil) {
				t.Error("eligible self, peer missing 46: expected the first wait to be real and side-effect free")
			}
			if wantPeer && (waits || e.party != nil || first.fares != before.fares || e.eventDone(69) || e.eventNow(70)) {
				t.Error("fully eligible village pair waited for caves, bypassed preparation or consumed a fare on first decision")
			}
			completed = !t.Failed()
			return // One decision only; this does not bless waiting forever.
		}
		if waits {
			t.Errorf("first effective decision: ineligible resident entered the peer wait (peer caves complete=%t, ordinary=%t)", peerCaves, ordinary)
			// Separate observation: neither an endpoint change nor later XP
			// cancels the scheduling error. Continue and test progress anyway.
			if actorFrame != before || first != before {
				t.Errorf("first peer wait also changed the observed frame (native_changed=%t, full_pulse_changed=%t)", actorFrame != before, first != before)
			} else {
				t.Log("first peer wait consumed the decision with no observed frame effect")
			}
		}
		// A changed goal, partner lookup, movement alone or a fight handle
		// cannot pass. Require a real credited settlement or bound preparation.
		previous := before
		if long != nil {
			// Independent replay, not a grace period for the original red arm.
			until := start.Add(6 * time.Minute)
			for !long.complete() {
				next := w.aiActors.nextTick
				if !next.After(now) || next.After(until) {
					break
				}
				now = next
				pulse()
			}
			completed = long.finish(t, w, e, p, now.Sub(start), before.fares) && !t.Failed()
			return
		}
		for until := start.Add(2 * time.Minute); ; {
			after := readShinzoWait615(w, e)
			if e.aiActor != p || p.entity != e || e.char.Trans != 0 || kingGateIncomplete(e) || !e.eventDone(4) ||
				e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) ||
				w.hasItem(e, 19621) || w.hasItem(e, 19622) || w.hasItem(e, 19623) || e.party != nil && e.party == o.party {
				t.Error("eligibility bypass or lost original resident/cave progression")
				return
			}
			if after.fares != before.fares {
				t.Error("used or bought a Shinzo-route feather instead of a free progress witness")
				return
			}
			if omitGearReturnKey && firstDueChecked {
				completed = !t.Failed()
				return // separate counterfactual assertion; no success claim for the original arm
			}
			if after.xpAt.After(before.xpAt) && !after.xpAt.Before(start) && after.battleXP > 0 && (after.exp > before.exp || after.level > before.level) {
				t.Logf("character XP settlement: %+d, level %d to %d", after.battleXP, before.level, after.level)
				completed = !t.Failed()
				return
			}
			if trainingAdvance && previous.pos != after.pos {
				t.Log("same assist training step completed (not XP)")
				completed = !t.Failed()
				return
			}
			if shinzoWait615NativeProgress(w, e, now, previous, after) {
				if !ordinary && previous.pos[0] == fishingVillage && after.pos[0] != fishingVillage && previous.bag != after.bag {
					t.Error("the fixed resident's free training landing changed its bag")
				}
				t.Log("native training route or free landing advanced (not XP)")
				completed = !t.Failed()
				return
			}
			if next := w.aiActors.nextTick; next.After(now) && !next.After(until) {
				previous, now = after, next
				_, _, trainingAdvance = pulse()
				continue
			}
			t.Errorf("no credited XP or bound training preparation within the fixed window (first wait=%t, final level=%d exp=%d gold_delta=%d)", waits, after.level, after.exp, after.gold-before.gold)
			if trace != nil && trace.short != nil {
				short := trace.short
				full := w.aiActors.nextTick.After(until) && !now.After(until) && short.lastAt.Equal(now) && short.samples%4 == 0
				switch {
				case !full || trace.gap || short.gap || short.bindSeq == 0 || short.pairs == 0 || trace.preparation > 8 || trace.gold > 3:
					t.Error("r5 short: insufficient evidence for continuous same-binding movement classification")
				case short.moved:
					t.Errorf("r5 short: observed same-binding displacement without credited progress: %s", short.firstMove)
				default:
					t.Error("r5 short: no displacement at the continuously sampled same-binding boundaries")
				}
				short.report(t, trace, full)
			}
			return
		}
	})
	if w.Panics() != 0 {
		t.Fatal("native scheduler case did not complete without World panics")
	}
	if !completed && !t.Failed() {
		t.Fatal("native scheduler case did not reach its success boundary")
	}
}

// Log only the actual selection, including short-circuited gates.
func logShinzo615PracticeMenu(t *testing.T, seq int, elapsed time.Duration, noKey bool, menu residentPracticeRankingTrace, installed residentIntent, replaced bool) {
	t.Helper()
	if menu.calls == 0 {
		t.Logf("r5 seq=%d +%s native_practice_menu=not_observed remove_key=%t", seq, elapsed, noKey)
		return
	}
	if menu.calls != 1 {
		t.Logf("r5 seq=%d +%s native_practice_menu=ambiguous calls=%d remove_key=%t", seq, elapsed, menu.calls, noKey)
		return
	}
	gate := func(checked, value bool) string {
		if !checked {
			return "not_evaluated"
		}
		if value {
			return "yes"
		}
		return "no"
	}
	var free [5]string
	reached := true
	for i, passed := range menu.freeGates {
		free[i] = gate(reached, passed)
		reached = reached && passed
	}
	t.Logf("r5 seq=%d +%s native_practice_menu calls=%d remove_key=%t quest=%q raw=%g high_at_3.5=%t previous_quest_if_checked=%q continuation=%s keep_quest=%t free=%t no_trainee/no_ticket/no_journey/no_deposit/no_abu=%v fixed_pair=%s individual_practice=%s generated=%t",
		seq, elapsed, menu.calls, noKey, menu.quest, menu.questRaw, menu.questHigh, menu.previousQuest,
		gate(menu.continuationChecked, menu.continuing), menu.keepQuest, menu.free, free, gate(menu.free, menu.fixedPair),
		gate(menu.practiceChecked, menu.practiceGenerated), menu.practiceGenerated)
	t.Logf("r5 seq=%d +%s native_gear_return_comparison own_level_gap=%t fresh_near_quote=%t quest_deferred=%t", seq, elapsed, menu.gearOwnLevelGap, menu.nearFreshQuest, menu.freshQuestDeferred)
	t.Logf("r5 seq=%d +%s native_pet_slot before=%+v after_practice=%+v practice_took_slot=%t fusion_raw=%g after_fusion=%+v fusion_took_slot=%t native_goal=%q native_pet_listed=%t native_pet_script=%q installed_rank_replaced=%t installed_goal=%q installed_quest=%q",
		seq, elapsed, menu.beforePractice, menu.afterPractice, menu.practiceWon, menu.fusionRaw, menu.afterFusion, menu.fusionWon,
		menu.nativeGoal, menu.nativePetListed, menu.nativePetScript, replaced, installed.Goal, residentSelectedBid(installed).Quest)
}

// Trace only the original resident at native phase boundaries. Pointer
// identity stays in the test; the report uses local ordinals, typed states
// and counts, never task identifiers, text or per-payment guesses.
type shinzoWait615ObservedTask struct {
	Kind                         assistTaskKind
	Controller                   string // fixed test vocabulary, not the task ID
	SupplyLine, SupplyLines      int
	State, HoldState             assistTaskState
	Reason, HoldReason, Handback assistTaskReason
	Bound, AdmissionPause        bool
	Cursor                       int
}

type shinzoWait615ObservedPrep struct {
	RouteAction, VillageGoal             string
	Campaign, PairPractice, Strict       bool
	Clinic, Stocked, Resting, Gate, Trio bool
	GearLevel, Visits, Wins, Escapes     int
	TrainingAreaBound                    bool
}

// The observer records public offer and controller facts, not a receipt and
// not permission to bypass any return guard.
type shinzo615ReturnOffer struct {
	price, floor, x, y                                     int
	inRange, affordable, bagRoom, soloFeather, localRecord bool
	homeBlock                                              returnHomeBlock
	origin                                                 int
}

type shinzoWait615TraceFrame struct {
	pos, fares                     [3]int
	gold, level, exp, battleXP     int
	bag                            map[int]int // aggregate public item types, used only to count changes
	gear                           [data.EquipSlots]int
	moved, rideAt, xpAt, goalRound time.Time
	rideFloor                      int
	dungeon                        *residentDungeonRoute
	nativeRoute                    string // compared only, not printed
	fight                          *fight
	task                           *playerAssistTask
	hold                           *residentSharedAssist
	training                       *playerAssistTraining
	goal                           *assistGoalRun
	goalSpent                      int
	goalArmed                      bool
	status                         shinzoWait615ObservedTask
	prep                           shinzoWait615ObservedPrep
	returnOffer                    shinzo615ReturnOffer
	activity, intent               residentActivity
	ranking                        *[13]residentBid // pointer compared, never printed
	historySeq                     int
	scriptCooldown                 time.Time // compared only; a changed deadline is not a rejected start
	pendingGoldNote                string    // compared only; not a receipt
}

func readShinzoWait615Trace(w *World, e *entity) shinzoWait615TraceFrame {
	r := e.aiActor.resident
	f := shinzoWait615TraceFrame{
		pos: [3]int{e.floor, e.x, e.y}, fares: [3]int{w.countItem(e, 13062), w.countItem(e, 13065), w.countItem(e, 13045)},
		gold: e.char.Gold, level: e.char.Level, exp: e.char.Exp, battleXP: r.lastBattleXP,
		bag: make(map[int]int), moved: r.lastMoved, xpAt: r.lastXPAt, fight: e.fight,
		dungeon: r.trainingRoute, nativeRoute: r.nativeRouteID, task: e.assistTask, hold: r.sharedAssist,
		activity: r.activity, intent: residentIntentActivity[r.intent.Goal], pendingGoldNote: e.residentGoldReason,
		scriptCooldown: r.lastScriptUntil, ranking: r.intent.Ranking,
		status: shinzoWait615ObservedTask{Cursor: -1, Handback: r.sharedAssistHandback.reason},
	}
	// Only fixed built-in village labels; do not emit the presentation goal.
	switch e.aiActor.goal {
	case "gear_shop", "market", "pet_shop", "rest":
		f.prep.VillageGoal = e.aiActor.goal
	}
	for slot, item := range e.inv[:data.EquipSlots] {
		if item != nil {
			f.gear[slot] = item.ID
		}
	}
	for _, item := range e.inv[data.EquipSlots:] {
		if item != nil {
			f.bag[item.ID] += item.count()
		}
	}
	if ride := r.trainingRide.stops[r.trainingRide.last]; ride != nil {
		f.rideAt, f.rideFloor = ride.at, ride.floor
	}
	if history := e.aiActor.history; len(history) != 0 {
		f.historySeq = history[len(history)-1].Seq
	}
	if hold := f.hold; hold != nil && hold.entity == e && !hold.closed {
		f.status.Bound = f.task != nil && hold.task == f.task
		f.status.HoldState, f.status.HoldReason = hold.lastResult.State, hold.lastResult.Reason
		f.status.AdmissionPause = hold.admissionPause
	}
	if task := f.task; task != nil {
		result := task.result()
		f.status.Kind, f.status.State, f.status.Reason = task.kind, result.State, result.Reason
		f.training = task.training
		switch {
		case task.start.ID == villageSupplyScript.ID && task.care != nil && task.care.supply != nil:
			supply := task.care.supply
			f.status.Controller = "village_supply"
			f.status.SupplyLine, f.status.SupplyLines = supply.next, len(supply.lines)
		case f.training != nil:
			f.status.Controller = shinzo615PracticeFamily(task.start.ID)
			if f.status.Controller == "" {
				f.status.Controller = "other_training"
			}
		default:
			f.status.Controller = "other_task"
		}
		if task.hasRoute {
			switch task.route.Action {
			case activities.RouteWalk, activities.RouteBuy, activities.RouteWarp, activities.RoutePause, "charm-pet":
				f.prep.RouteAction = task.route.Action
			default:
				f.prep.RouteAction = "other"
			}
		}
		if training := f.training; training != nil {
			if e.floor == fishingVillage && f.status.Bound && training.destination.campaign {
				home, block := w.checkReturnHome(e)
				f.returnOffer = shinzo615ReturnOffer{
					localRecord: home.Floor == fishingElderHouse, homeBlock: block, origin: w.trainingOrigin(e),
					bagRoom: w.freeBagSlots(e) > 0, soloFeather: w.marefiaSoloFeather(e, 13062, "0 2000 65 58") >= 0,
				}
				if offer := w.trainingReturnOffer(e); offer.shop != nil {
					f.returnOffer.price = offer.good.price
					f.returnOffer.floor, f.returnOffer.x, f.returnOffer.y = offer.shop.floor, offer.shop.x, offer.shop.y
					f.returnOffer.inRange = residentCounter(offer.shop).reached(e.x, e.y)
					f.returnOffer.affordable = offer.good.price <= w.residentDiscretionaryGold(e)
				}
			}
			f.status.Cursor, f.goal = training.step, training.goal
			f.prep.Campaign, f.prep.PairPractice, f.prep.Strict = training.destination.campaign, training.pairPractice, training.strictOrder
			f.prep.Clinic, f.prep.Stocked, f.prep.Resting = training.clinic, training.stocked, !training.restingSince.IsZero()
			f.prep.Gate, f.prep.Trio = training.gate, training.destination.trio
			f.prep.GearLevel, f.prep.Visits, f.prep.Wins, f.prep.Escapes = training.gearLevel, training.visits, training.wins, training.session.escapes
			f.prep.TrainingAreaBound = training.area != 0
			if goal := f.goal; goal != nil {
				f.goalRound, f.goalSpent, f.goalArmed = goal.startedAt, goal.spent, goal.armed
			}
		}
	}
	return f
}

// Observe existing runtime fields; do not ask the planner for a second step.
// A route cursor or walk is a hint, not an attributed task advance.
type shinzo615QuestProgress struct {
	Position                                     [3]int
	Selected, Running                            string // native plan keys only
	Run, PC, RouteFloor, RouteCursor             int
	Active, Done, MatchingRun, Blocked           bool
	ExpiryLive, FareMarkers, Resume, NativeRoute bool
	Shared, Returning, Transfer, Detour          bool
}

func (trace *shinzoWait615Trace) readQuestProgress(e *entity, now time.Time, quest string, event int) shinzo615QuestProgress {
	r := e.aiActor.resident
	bid := residentSelectedBid(r.intent)
	f := shinzo615QuestProgress{
		Position: [3]int{e.floor, e.x, e.y}, Selected: bid.Quest, PC: -1,
		RouteFloor: r.activityFloor, RouteCursor: r.activityWaypoint,
		FareMarkers: bid.fundedDispatch != nil || r.intent.heroTakeoff != nil || r.intent.heroDeparture != nil || r.intent.genou != nil,
		Shared:      r.sharedAssist != nil || e.assistTask != nil, Returning: r.returning,
		Transfer: bid.transfer != nil || r.stockTrip != nil, Detour: r.activityDetour.goal.exitFloor != 0,
		NativeRoute: r.nativeRouteID != "",
	}
	if l := r.workLedger; l != nil {
		f.Resume = l.Resume != nil || len(l.ResumeNext) != 0
	}
	if run := r.script; run != nil {
		f.Running, f.Run, f.PC = run.activityID, trace.ordinal(run), run.pc
		f.Blocked = run.retryReason != ""
		f.ExpiryLive = !run.expires.IsZero() && now.Before(run.expires)
		f.MatchingRun = quest != "" && run.activityID == quest
	}
	if event > 0 {
		f.Active, f.Done = e.eventNow(event), e.eventDone(event)
	}
	return f
}

type shinzoWait615Trace struct {
	start                                    time.Time
	actor                                    *aiActorProfile
	gap, first, cooldownSeen                 bool
	initial, previous                        shinzoWait615TraceFrame
	seq                                      int // increments at every original native observation, even if not logged
	instances                                map[any]int
	lastAttached                             *playerAssistTask
	creation, binding, switches, detachments int
	preparation, rejection                   int
	assets, gold, nonGold                    int
	ordinary, firstFareIncrease              bool
	shopEntered, shopLeft, villageReturned   bool
	practiceEligible, rankSinceEligible      bool
	precheckAfterReturn, rankingAfterReturn  bool
	readinessLogged, rankings                int
	previousReady                            shinzo615PracticeReady
	questID                                  string
	questEvent, questChanges                 int
	questSampleAt                            time.Time
	questFirst, questLatest                  shinzo615QuestProgress
	short                                    *shinzo615ShortEvidence
}

// Only the keyed ordinary short arm retains these fixed-size diagnostics.
// No extra observations, executor calls, or raw positions are logged here.
type shinzo615ShortEvidence struct {
	assistBefore, assistAfter  shinzoTraining615Frame
	prep                       [2]string
	gold, firstDiff, firstMove string
	ids                        [3]int
	bindSeq, samples, pairs    int
	bindAt, lastAt             time.Time
	gap, moved                 bool
}

func (s *shinzo615ShortEvidence) observe(seq int, now time.Time, stage string, a, b *shinzoWait615TraceFrame, aIDs, bIDs [3]int, step bool) {
	phases := [...]string{"resident", "field_recovery", "assist_task", "stay_encounter"}
	phase := s.samples % len(phases)
	if seq != s.samples+1 || stage != phases[phase] || s.samples > 0 &&
		(phase == 0 && !now.After(s.lastAt) || phase != 0 && !now.Equal(s.lastAt)) {
		s.gap = true
	}
	s.samples++
	s.lastAt = now
	aBound := a.status.Bound && a.training != nil
	bBound := b.status.Bound && b.training != nil
	if s.bindSeq == 0 {
		if aBound {
			s.gap = true // bound before an observed start
		}
		if bBound {
			s.ids, s.bindSeq, s.bindAt = bIDs, seq, now
		}
		return // do not attribute movement across the attachment boundary
	}
	if !aBound || !bBound || aIDs != s.ids || bIDs != s.ids {
		s.gap = true // never join samples across a detachment or replacement
		return
	}
	s.pairs++
	motion := a.pos != b.pos
	if !motion && !a.moved.Equal(b.moved) {
		s.gap = true // the endpoints cannot account for this movement hint
	}
	reason := "outside_assist_phase"
	if stage == "assist_task" {
		before, after := s.assistBefore, s.assistAfter
		switch {
		case before.task == nil || after.task == nil || before.id == "" || before.hash == "":
			reason = "strict_witness_unavailable"
		case before.task != a.task || before.training != a.training || before.hold != a.hold || before.pos != a.pos ||
			after.task != b.task || after.training != b.training || after.hold != b.hold || after.pos != b.pos:
			s.gap = true
			reason = "assist_frame_mismatch"
		case before.goal != after.goal || before.route != after.route || before.id != after.id || before.hash != after.hash ||
			before.floor != after.floor || before.anchor != after.anchor || before.segment != after.segment || before.end != after.end:
			reason = "route_or_segment_changed"
		case before.step < 0 || after.step != before.step+1:
			reason = "cursor_not_plus_one"
		case !(before.walkStep && after.pos[0] == before.pos[0] && before.walk.reached(after.pos[1], after.pos[2]) || before.warpStep && after.pos == before.landing):
			reason = "expected_step_target_not_met"
		default:
			reason = "step_target_met"
		}
	}
	statusChanged, prepChanged := a.status != b.status, a.prep != b.prep
	routeChanged := a.goal != b.goal || a.nativeRoute != b.nativeRoute || a.dungeon != b.dungeon
	fightChanged := a.fight != b.fight
	if s.firstDiff == "" && (motion || statusChanged || prepChanged || routeChanged || fightChanged) {
		s.firstDiff = fmt.Sprintf("seq=%d stage=%s elapsed_from_bind=%s bound=%v moved=%t floor_changed=%t cursor=%d->%d state_changed=%t prep_changed=%t route_changed=%t fight_changed=%t assist_predicate=%t witness=%s",
			seq, stage, now.Sub(s.bindAt), s.ids, motion, a.pos[0] != b.pos[0], a.status.Cursor, b.status.Cursor, statusChanged, prepChanged, routeChanged, fightChanged, step, reason)
	}
	if motion && !s.moved {
		s.moved = true
		s.firstMove = fmt.Sprintf("seq=%d stage=%s witness=%s assist_predicate=%t", seq, stage, reason, step)
	}
}

func (s *shinzo615ShortEvidence) report(t *testing.T, trace *shinzoWait615Trace, full bool) {
	for _, line := range s.prep {
		if line != "" {
			t.Log(line)
		}
	}
	if s.gold != "" {
		t.Log(s.gold)
	}
	if s.firstDiff != "" {
		t.Log("r5 short first_diff", s.firstDiff)
	}
	sinceBindStart := time.Duration(0)
	if s.bindSeq != 0 {
		sinceBindStart = s.bindAt.Sub(trace.start)
	}
	t.Logf("r5 short coverage bind_seq=%d +%s through=+%s bound=%v phase_samples=%d same_bound_pairs=%d window_covered=%t chain_gap=%t moved=%t prep_seen=%d prep_unreported=%d balance_seen=%d balance_unreported=%d",
		s.bindSeq, sinceBindStart, s.lastAt.Sub(trace.start), s.ids, s.samples, s.pairs, full, trace.gap || s.gap, s.moved, trace.preparation, max(0, trace.preparation-8), trace.gold, max(0, trace.gold-3))
}

func shinzo615PracticeFamily(id string) string {
	switch id {
	case trainingCampaignID:
		return "self_practice"
	case trioTrainingID:
		return "trio_practice"
	case petTrainingID:
		return "pair_practice"
	}
	return ""
}

type shinzo615PracticeReady struct {
	PracticeStartFloor, Busy, TaskAttached, SharedHold bool
	Returning, IntentHeld, IntentThrottle, ClockDue    bool
	PairEligible, SelfEligible                         bool
}

// Sample at the existing virtual time before the resident pulse, so an
// expiring cooldown is not read at the previous tick's time. These are the
// native local practice-candidate checks only: neither full ranking nor
// dispatch is invoked. A positive does not prove that practice won a bid.
func (trace *shinzoWait615Trace) beforeResident(t *testing.T, w *World, e *entity, now time.Time) {
	if trace == nil || !trace.ordinary || trace.gap || e.aiActor != trace.actor || trace.actor.entity != e || trace.actor.resident == nil || e.inv == nil {
		return // observe owns attribution gap reporting
	}
	p, r := trace.actor, trace.actor.resident
	ready := shinzo615PracticeReady{
		PracticeStartFloor: e.floor == fishingVillage || e.floor == fishingElderHouse,
		Busy:               e.busy(), TaskAttached: e.assistTask != nil, SharedHold: r.sharedAssist != nil,
		Returning: r.returning, IntentHeld: now.Before(r.intent.Until), IntentThrottle: now.Before(r.nextIntent),
		ClockDue: !p.suspended && !now.Before(p.nextStep) && !now.Before(w.aiActors.nextTick),
	}
	if ready.PracticeStartFloor && !ready.Busy && !ready.TaskAttached && !ready.SharedHold {
		ready.PairEligible = w.residentPairPractice(e)
		if !ready.PairEligible { // self-practice is the normal fallback to pair practice
			pets, _ := w.residentPracticeGoals(e)
			ready.SelfEligible = pets != [PetSlots]*Pet{}
		}
	}
	firstEligible := !trace.practiceEligible && (ready.PairEligible || ready.SelfEligible)
	trace.practiceEligible = trace.practiceEligible || firstEligible
	firstAfterReturn := trace.villageReturned && !trace.precheckAfterReturn
	trace.precheckAfterReturn = trace.precheckAfterReturn || firstAfterReturn
	if firstEligible || firstAfterReturn || trace.readinessLogged < 6 && (trace.seq == 0 || ready != trace.previousReady && ready.PracticeStartFloor) {
		trace.readinessLogged++
		t.Logf("r5 seq=%d +%s before_resident practice_precheck floor=%d first_eligible=%t first_after_return=%t state=%+v (local candidate checks, not ranking or dispatch)",
			trace.seq+1, now.Sub(trace.start), e.floor, firstEligible, firstAfterReturn, ready)
	}
	trace.previousReady = ready
}

func (trace *shinzoWait615Trace) observeOrdinary(t *testing.T, now time.Time, stage string, a, b shinzoWait615TraceFrame, aIDs, bIDs [3]int, intent residentIntent) {
	if !trace.ordinary {
		return
	}
	from, to := a.pos[0], b.pos[0]
	markFloor := func(label string) {
		t.Logf("r5 seq=%d +%s %s %s floor=%d→%d task/training/hold=%v→%v state=%+v→%+v",
			trace.seq, now.Sub(trace.start), stage, label, from, to, aIDs, bIDs, a.status, b.status)
	}
	switch {
	case from != to && to == fishingCircuit.gearShopFloor && !trace.shopEntered:
		trace.shopEntered = true
		markFloor("first_gear_shop_entry")
	case from != to && from == fishingCircuit.gearShopFloor && !trace.shopLeft:
		trace.shopLeft = true
		markFloor("first_gear_shop_exit")
	}
	if trace.shopLeft && from != to && to == fishingVillage && !trace.villageReturned {
		trace.villageReturned = true
		markFloor("first_village_return_after_gear_shop")
	}
	if b.ranking == nil || b.ranking == a.ranking {
		return
	}
	trace.rankings++
	firstSinceEligible := trace.practiceEligible && !trace.rankSinceEligible
	trace.rankSinceEligible = trace.rankSinceEligible || firstSinceEligible
	firstAfterReturn := trace.villageReturned && !trace.rankingAfterReturn
	trace.rankingAfterReturn = trace.rankingAfterReturn || firstAfterReturn
	if trace.rankings > 4 && !firstSinceEligible && !firstAfterReturn {
		return
	}
	var self, pair, trio bool
	for _, bid := range *b.ranking {
		switch shinzo615PracticeFamily(bid.Script) {
		case "self_practice":
			self = true
		case "pair_practice":
			pair = true
		case "trio_practice":
			trio = true
		}
	}
	t.Logf("r5 seq=%d +%s %s ranking_replaced#%d floor=%d first_since_eligible=%t first_after_return=%t intent=%q selected_practice=%q offers_self/pair/trio=%t/%t/%t task/training/hold=%v→%v (same phase does not imply intra-phase order)",
		trace.seq, now.Sub(trace.start), stage, trace.rankings, to, firstSinceEligible, firstAfterReturn, b.intent,
		shinzo615PracticeFamily(residentSelectedBid(intent).Script), self, pair, trio, aIDs, bIDs)
}

func (trace *shinzoWait615Trace) ordinal(instance any) int {
	if trace.instances == nil {
		trace.instances = make(map[any]int)
	}
	if number := trace.instances[instance]; number != 0 {
		return number
	}
	number := len(trace.instances) + 1
	trace.instances[instance] = number
	return number
}

func (trace *shinzoWait615Trace) ordinals(f shinzoWait615TraceFrame) (ids [3]int) {
	if f.task != nil {
		ids[0] = trace.ordinal(f.task)
	}
	if f.training != nil {
		ids[1] = trace.ordinal(f.training)
	}
	if f.hold != nil {
		ids[2] = trace.ordinal(f.hold)
	}
	return
}

func (trace *shinzoWait615Trace) observe(t *testing.T, w *World, e *entity, now time.Time, stage string, wait, boundStep bool) {
	if trace == nil || trace.gap {
		return
	}
	trace.seq++
	if e.aiActor != trace.actor || trace.actor.entity != e || trace.actor.resident == nil || e.inv == nil {
		trace.gap = true
		t.Logf("r5 seq=%d attribution gap: original resident or inventory no longer observed", trace.seq)
		return
	}
	a, b := trace.previous, readShinzoWait615Trace(w, e)
	trace.previous = b
	aIDs, bIDs := trace.ordinals(a), trace.ordinals(b)
	if trace.short != nil {
		trace.short.observe(trace.seq, now, stage, &a, &b, aIDs, bIDs, boundStep)
	}
	trace.observeOrdinary(t, now, stage, a, b, aIDs, bIDs, e.aiActor.resident.intent)
	if trace.questID != "" {
		q := trace.readQuestProgress(e, now, trace.questID, trace.questEvent)
		prev := trace.questLatest
		first := trace.questSampleAt.IsZero()
		if first {
			trace.questFirst = q
		}
		// Bound state changes independently of periodic position samples.
		prev.Position = q.Position
		change := !first && prev != q && trace.questChanges < 8
		if change {
			trace.questChanges++
		}
		if change || first || now.Sub(trace.questSampleAt) >= 4*time.Second {
			trace.questSampleAt = now
			t.Logf("r5 seq=%d +%s %s watched_quest=%q state=%+v (engine fields, position alone is not task progress)",
				trace.seq, now.Sub(trace.start), stage, trace.questID, q)
		}
		trace.questLatest = q
	}
	motion := b.moved.After(a.moved) && b.moved.Equal(now)
	landing := a.rideAt != b.rideAt && b.rideAt.Equal(now) && a.pos[0] != b.pos[0] && b.pos[0] == b.rideFloor
	fight := b.fight != nil && b.fight != a.fight
	xp := b.xpAt.After(a.xpAt) && !b.xpAt.Before(trace.start) && b.battleXP > 0 && (b.level > a.level || b.exp > a.exp)
	if (motion || landing || fight || boundStep || xp) && !trace.first {
		trace.first = true
		t.Logf("r5 seq=%d +%s %s first_action pos=%v→%v walk=%t ride=%t fight=%t bound_step=%t xp=%t (no ordering inside phase)",
			trace.seq, now.Sub(trace.start), stage, a.pos, b.pos, motion, landing, fight, boundStep, xp)
	}

	// A rejected start may leave only a redacted milestone, not a task.
	// Look at the category and the sequence; do not parse the free text.
	rejectedRows, savedGoldRows := 0, 0
	for i := len(e.aiActor.history) - 1; i >= 0 && e.aiActor.history[i].Seq > a.historySeq; i-- {
		switch row := e.aiActor.history[i]; row.Kind {
		case "辅助未启动":
			rejectedRows++
		case "石币流水":
			if row.GoldBalance != nil {
				savedGoldRows++
			}
		}
	}

	logBoundary := func(category string, index int) {
		t.Logf("r5 seq=%d +%s %s %s#%d activity=%q→%q intent=%q→%q pos=%v→%v task/training/hold=%v→%v state=%+v→%+v prep=%+v→%+v",
			trace.seq, now.Sub(trace.start), stage, category, index, a.activity, b.activity, a.intent, b.intent,
			a.pos, b.pos, aIDs, bIDs, a.status, b.status, a.prep, b.prep)
	}
	observed := func(counter *int, category string, limit int) {
		*counter += 1
		if *counter <= limit {
			logBoundary(category, *counter)
		}
	}
	if trace.seq == 1 {
		logBoundary("first_resident_boundary", 1)
		t.Logf("r5 seq=%d first_peer_wait=%t; history_enabled=%t", trace.seq, wait, w.RecordAIHistory)
		trace.lastAttached = a.task // a fixture task is not a newly created task
	}
	if b.task != nil && a.task != b.task {
		observed(&trace.creation, "task_attached", 3)
		if prior := trace.lastAttached; prior != nil && prior != b.task {
			observed(&trace.switches, "instance_replaced", 4)
			if trace.switches <= 4 {
				t.Logf("r5 seq=%d prior_attached=%d new_attached=%d", trace.seq, trace.ordinal(prior), bIDs[0])
			}
		}
		trace.lastAttached = b.task
	}
	if a.task != nil && (b.task == nil || a.task == b.task && a.training != nil && b.training != a.training) {
		observed(&trace.detachments, "instance_detached_or_training_changed", 4)
	}
	if b.status.Bound && b.training != nil && (!a.status.Bound || aIDs != bIDs) {
		observed(&trace.binding, "training_bound", 3)
	}
	if (a.prep != b.prep && (b.task != nil || a.prep.VillageGoal != b.prep.VillageGoal)) ||
		a.dungeon != b.dungeon || a.nativeRoute != b.nativeRoute || landing || boundStep {
		observed(&trace.preparation, "prep_state_changed", 6)
		if short := trace.short; short != nil && (trace.preparation == 7 || trace.preparation == 8) {
			short.prep[trace.preparation-7] = fmt.Sprintf("r5 short prep#%d seq=%d +%s stage=%s bound=%v->%v moved=%t cursor=%d->%d prep=%+v->%+v",
				trace.preparation, trace.seq, now.Sub(trace.start), stage, aIDs, bIDs, a.pos != b.pos, a.status.Cursor, b.status.Cursor, a.prep, b.prep)
		}
	}
	if a.scriptCooldown != b.scriptCooldown {
		// A cooldown is a clue that a script start/close path changed it,
		// not an executor refusal. It cannot spend the refusal budget.
		if !trace.cooldownSeen {
			trace.cooldownSeen = true
			logBoundary("first_script_cooldown_change", 1)
		}
	}
	aReason, bReason := a.status, b.status
	reasonChanged := bReason.Reason != "" && (aReason.Reason != bReason.Reason || aIDs[0] != bIDs[0]) ||
		bReason.HoldReason != "" && (aReason.HoldReason != bReason.HoldReason || aIDs[2] != bIDs[2]) ||
		bReason.Handback != "" && aReason.Handback != bReason.Handback
	stateRejected := (bReason.State == assistTaskFailed || bReason.State == assistTaskPaused) && (aReason.State != bReason.State || aIDs[0] != bIDs[0])
	if rejectedRows > 0 || reasonChanged || stateRejected || !aReason.AdmissionPause && bReason.AdmissionPause {
		observed(&trace.rejection, "refusal_or_pause", 6)
		if trace.rejection <= 6 && rejectedRows != 0 {
			t.Logf("r5 seq=%d start_rejected_history=%d; specific reason unknown unless corroborated by this instance's executor status", trace.seq, rejectedRows)
		}
	}

	added, removed, equipped := 0, 0, 0
	for id, qty := range b.bag {
		added += max(0, qty-a.bag[id])
	}
	for id, qty := range a.bag {
		removed += max(0, qty-b.bag[id])
	}
	for slot, item := range a.gear {
		if item != b.gear[slot] {
			equipped++
		}
	}
	if a.gold == b.gold && a.fares == b.fares && added == 0 && removed == 0 && equipped == 0 {
		return // ordinary walking neither logs details nor uses any event budget
	}
	// Preserve the first fare increase even when equipment consumed the
	// ordinary gold log allowance. Attribute it to a scheduler phase and
	// the same bound controller, not to a transaction inferred from totals.
	if trace.ordinary && !trace.firstFareIncrease && (b.fares[0] > a.fares[0] || b.fares[1] > a.fares[1] || b.fares[2] > a.fares[2]) {
		trace.firstFareIncrease = true
		logBoundary("first_fare_increase", 1)
		t.Logf("r5 seq=%d first_fare_delta=%v→%v gold=%d→%d pre_offer=%+v; scheduler phase, not shop receipt",
			trace.seq, a.fares, b.fares, a.gold, b.gold, a.returnOffer)
	}
	trace.assets++
	// Non-gold changes can never evict the first two balance boundaries.
	ordinal, category := 0, "non_gold_assets"
	if a.gold != b.gold {
		trace.gold++
		ordinal, category = trace.gold, "gold_boundary"
		if short := trace.short; short != nil && ordinal == 3 {
			sameBound := a.status.Bound && b.status.Bound && a.training != nil && aIDs == bIDs
			short.gold = fmt.Sprintf("r5 short balance#3 seq=%d +%s stage=%s bound=%v->%v moved=%t net_balance=%d->%d fare_counts=%v->%v bag_units_added=%d bag_units_removed=%d equipment_slots_changed=%d same_bound_training=%t save_net_rows=%d new_pending_label=%t; not a transaction receipt",
				trace.seq, now.Sub(trace.start), stage, aIDs, bIDs, a.pos != b.pos, a.gold, b.gold, a.fares, b.fares, added, removed, equipped,
				sameBound, savedGoldRows, b.pendingGoldNote != "" && b.pendingGoldNote != a.pendingGoldNote)
		}
	} else {
		trace.nonGold++
		ordinal = trace.nonGold
	}
	if ordinal > 2 {
		return
	}
	logBoundary(category, ordinal)
	sameTraining := a.task != nil && a.task == b.task && a.training != nil && a.training == b.training && a.status.Bound && b.status.Bound && a.hold == b.hold
	sameRound := sameTraining && a.goal != nil && a.goal == b.goal && a.goalArmed && b.goalArmed && a.goalRound.Equal(b.goalRound)
	t.Logf("r5 seq=%d net_balance=%d→%d fare_counts=%v→%v bag_units_added=%d bag_units_removed=%d equipment_slots_changed=%d same_bound_training=%t save_net_rows=%d new_pending_label=%t; transaction purpose/item/units/amount unknown",
		trace.seq, a.gold, b.gold, a.fares, b.fares, added, removed, equipped, sameTraining, savedGoldRows, b.pendingGoldNote != "" && b.pendingGoldNote != a.pendingGoldNote)
	if sameRound && b.goalSpent > a.goalSpent {
		t.Logf("r5 seq=%d same_armed_goal_gross_counter=%d→%d (not a per-payment receipt)", trace.seq, a.goalSpent, b.goalSpent)
	}
}

func (trace *shinzoWait615Trace) finish(t *testing.T, now time.Time) {
	b := trace.previous
	t.Logf("r5 end +%s seq=%d observation_gap=%t first_action_seen=%t task_attachments=%d training_bindings=%d instance_switches=%d detached_or_training_changed=%d prep_changes=%d rejections_or_pauses=%d asset_boundaries=%d gold_boundaries=%d; last_observed pos=%v level=%d exp=%d balance=%d→%d fares=%v→%v task/training/hold=%v state=%+v; unobserved controller/rejection/transaction stays unknown",
		now.Sub(trace.start), trace.seq, trace.gap, trace.first, trace.creation, trace.binding, trace.switches, trace.detachments, trace.preparation, trace.rejection, trace.assets, trace.gold,
		b.pos, b.level, b.exp, trace.initial.gold, b.gold, trace.initial.fares, b.fares, trace.ordinals(b), b.status)
	if trace.questID != "" {
		t.Logf("r5 end watched_quest=%q first=%+v last=%+v; absence of a marker alone does not exclude commitment",
			trace.questID, trace.questFirst, trace.questLatest)
	}
	if trace.ordinary {
		t.Logf("r5 end ordinary shop_entry/exit/village_return=%t/%t/%t eligible_precheck=%t rankings_replaced=%d ranking_since_eligible=%t",
			trace.shopEntered, trace.shopLeft, trace.villageReturned, trace.practiceEligible, trace.rankings, trace.rankSinceEligible)
	}
}

type shinzoWait615Frame struct {
	pos, fares                  [3]int
	level, exp, gold, battleXP  int
	end, active, bag            string
	xpAt                        time.Time
	fight                       *fight
	party                       *party
	assist                      *residentSharedAssist
	route                       *residentDungeonRoute
	assistTask                  *playerAssistTask
	training                    *playerAssistTraining
	assistStep, routeCursor     int
	routePath                   *aiWaypoint
	routeAt, routeNext, routeTo aiWaypoint
}

func readShinzoWait615(w *World, e *entity) shinzoWait615Frame {
	r := e.aiActor.resident
	f := shinzoWait615Frame{
		pos: [3]int{e.floor, e.x, e.y}, fares: [3]int{w.countItem(e, 13062), w.countItem(e, 13065), w.countItem(e, 13045)},
		level: e.char.Level, exp: e.char.Exp, gold: e.char.Gold, end: e.char.EndEvents, active: e.char.NowEvents,
		bag: e.inv.String(), xpAt: r.lastXPAt, battleXP: r.lastBattleXP, fight: e.fight, party: e.party,
		assist: r.sharedAssist, route: r.trainingRoute, routeCursor: r.trainingRouteStep,
	}
	f.assistTask = e.assistTask
	if f.assistTask != nil {
		f.training = f.assistTask.training
		if f.training != nil {
			f.assistStep = f.training.step
		}
	}
	if path := r.trainingWaypoints; f.route != nil && f.routeCursor >= 0 && f.routeCursor < len(path) {
		f.routePath, f.routeAt = &path[0], path[f.routeCursor]
		if f.routeCursor+1 < len(path) {
			f.routeNext = path[f.routeCursor+1]
		}
		f.routeTo = r.destination
	}
	return f
}

func shinzoWait615PetNeedsFood(w *World, e *entity) bool {
	p, _ := w.residentPetNeedingFood(e)
	return p != nil
}

func (f shinzoWait615Frame) noRouteCharge(w *World, e *entity) bool {
	return e.char.Gold == f.gold && readShinzoWait615(w, e).fares == f.fares
}

// Treat handles as identities only. Purpose, segment, cursor and expected
// effect are copied before execution; no prior-frame value is reread through
// a task or training pointer after a tick.
type shinzoTraining615Frame struct {
	hold                      *residentSharedAssist
	task                      *playerAssistTask
	training                  *playerAssistTraining
	goal                      *assistGoalRun
	route                     *activities.NativeRoute
	id, hash                  string
	floor, step, segment, end int
	anchor                    aiWaypoint
	pos, landing              [3]int
	walk                      aiWaypoint
	walkStep, warpStep        bool
}

func readShinzoTraining615(w *World, e *entity) shinzoTraining615Frame {
	hold, task := e.aiActor.resident.sharedAssist, e.assistTask
	if hold == nil || hold.closed || hold.entity != e || task == nil || hold.task != task || task.state != "running" || task.kind != assistKindTraining || task.training == nil {
		return shinzoTraining615Frame{}
	}
	t := task.training
	d := t.destination
	// Only a strict cursor is an unambiguous witness here. The non-strict
	// executor may pick a nearer cursor before its action; leave it unproved.
	if d.craft != nil || d.script == nil || playerAssistTransport(d) || !t.strictOrder ||
		t.goal != nil && (t.goal.cond.Catch != nil || t.goal.cond.Item != nil) {
		return shinzoTraining615Frame{}
	}
	area := w.game.Battle.AreaAt(d.floor, d.anchor.x, d.anchor.y)
	if area == nil || area.ProbMax <= 0 || area.Index != d.script.Destination.Encounter {
		return shinzoTraining615Frame{}
	}
	f := shinzoTraining615Frame{hold: hold, task: task, training: t, goal: t.goal, route: d.script,
		id: task.start.ID, hash: assistPlanRouteHash(d), floor: d.floor, anchor: d.anchor,
		step: t.step, pos: [3]int{e.floor, e.x, e.y}, end: len(d.script.Steps)}
	if len(t.chain) != 0 {
		f.segment = -1
		for i, part := range t.chain {
			if f.step < part.endStep {
				f.segment, f.end = i, part.endStep
				break
			}
		}
	}
	if f.step < 0 || f.step >= f.end || f.step >= len(d.script.Steps) {
		return f // endpoint may still attest the cursor, not supply a next action
	}
	step := assistWalkTarget(d.script.Steps[f.step])
	if step.Floor != e.floor {
		return f
	}
	switch step.Action {
	case activities.RouteWalk:
		f.walk = nativeRouteWaypoint(step)
		f.walkStep = !f.walk.reached(e.x, e.y)
	case activities.RouteWarp:
		warp, ok := w.game.WarpAt(step.Floor, step.At[0], step.At[1])
		if ok && warp.Free == "" && warp.ToFloor == step.To {
			f.warpStep, f.landing = true, [3]int{warp.ToFloor, warp.ToX, warp.ToY}
		}
	}
	return f
}

func (f shinzoTraining615Frame) advancedTo(next shinzoTraining615Frame) bool {
	if f.task == nil || f.hash == "" || f.id == "" || f.hold != next.hold || f.task != next.task || f.training != next.training || f.goal != next.goal ||
		f.route != next.route || f.id != next.id || f.hash != next.hash || f.floor != next.floor || f.anchor != next.anchor ||
		f.segment != next.segment || f.end != next.end || f.step < 0 || next.step != f.step+1 || f.pos == next.pos {
		return false
	}
	return f.walkStep && next.pos[0] == f.pos[0] && f.walk.reached(next.pos[1], next.pos[2]) || f.warpStep && next.pos == f.landing
}

func shinzoWait615NativeProgress(w *World, e *entity, now time.Time, from, to shinzoWait615Frame) bool {
	if from.pos == to.pos {
		return false
	}
	// A native dungeon approach advances from an already reached route
	// point to the next target. Do not credit a recovery skip or re-anchor.
	if from.route != nil && from.route == to.route && from.routePath != nil && from.routePath == to.routePath &&
		to.routeCursor == from.routeCursor+1 && from.routeAt.exitFloor == 0 && from.routeAt.reached(from.pos[1], from.pos[2]) &&
		from.routeNext == to.routeAt && to.routeTo == to.routeAt && from.assistTask == nil && to.assistTask == nil {
		return true
	}
	ride := e.aiActor.resident.trainingRide
	r := ride.stops[ride.last]
	// Creditable preparation, not experience: a free native ride actually
	// landed at its recorded stop, in a still-admissible encounter region.
	if r == nil || !r.at.Equal(now) || r.floor != to.pos[0] || from.pos[0] != fishingVillage || to.pos[0] == fishingVillage ||
		from.gold != to.gold || from.fares != to.fares {
		return false
	}
	for _, stop := range trainingTransportStops {
		if stop.name != ride.last {
			continue
		}
		landing, ok := w.trainingTransportLanding(stop)
		return ok && to.pos == [3]int{landing.floor, landing.x, landing.y} && w.residentTrainingSpotAllowed(e, w.trainingTransportArea(landing))
	}
	return false
}
