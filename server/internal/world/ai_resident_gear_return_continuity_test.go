package world

import (
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"
)

// Use the production comparison on an already scored menu. This is not a
// claim that the world naturally generates these exact three scores together.
func TestResidentGearReturnAdjacentComparison615(t *testing.T) {
	w, e := new(World), new(entity)
	const quest = "fixture-quest"
	tail := residentBid{Goal: "rest", Rate: 2, Reason: "independent tail"}
	practice := residentBid{Goal: "pet", Script: trainingCampaignID, Rate: 3.5, Reason: "eligible own-level practice"}
	fresh := residentBid{Goal: "quest", Quest: quest, Rate: 3.7, Reason: "new local quote"}
	sale := residentBid{Goal: "market", Rate: 3.6, Reason: "independent sale"}
	exact := fresh
	exact.Rate = 4
	outside := practice
	outside.Rate = math.Nextafter(practice.Rate, math.Inf(-1))
	for _, tc := range []struct {
		name string
		menu [13]residentBid
		swap bool
	}{
		{"middle_sale_unchanged", [13]residentBid{fresh, sale, practice}, false},
		{"adjacent_only_top_two_swap", [13]residentBid{fresh, practice, tail}, true},
		{"adjusted_exact_half", [13]residentBid{exact, practice, tail}, true},
		{"adjusted_just_over_half", [13]residentBid{exact, outside, tail}, false},
		{"practice_already_won", [13]residentBid{practice, fresh, tail}, false},
		{"different_practice_id_unchanged", [13]residentBid{fresh, {Goal: "pet", Script: trioTrainingID, Rate: practice.Rate}, tail}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, want := tc.menu, tc.menu
			if tc.swap {
				want[0], want[1] = want[1], want[0]
			}
			if changed := w.compareAdjacentGearReturnBids(e, &got, quest, trainingCampaignID); changed != tc.swap || !reflect.DeepEqual(got, want) {
				t.Fatalf("production comparison changed=%t, want %t; first three got=%+v want=%+v", changed, tc.swap, got[:3], want[:3])
			}
		})
	}
	t.Run("adjacent_trio_swaps", func(t *testing.T) {
		pair := residentBid{Goal: "pet", Script: trioTrainingID, Rate: practice.Rate}
		got, want := [13]residentBid{fresh, pair, tail}, [13]residentBid{pair, fresh, tail}
		if !w.compareAdjacentGearReturnBids(e, &got, quest, trioTrainingID) || !reflect.DeepEqual(got, want) {
			t.Fatal("eligible adjacent two-pet practice did not swap just the first two")
		}
	})
	for _, tc := range []struct {
		name string
		bid  residentBid
	}{{"ledger_practice_veto", practice}, {"ledger_fresh_quest_veto", fresh}} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Unix(615, 0)
			blocked := &World{now: func() time.Time { return now }, aiActors: &aiActorRoster{workLedger: residentLedgerOn}}
			actor := &entity{aiActor: &aiActorProfile{resident: &aiResident{workLedger: &residentWorkLedger{Blocked: []residentWorkBlock{{
				Key: residentBidWorkKey(tc.bid), Reason: residentBlockRoute, At: now, RetryAfter: now.Add(time.Minute),
			}}}}}}
			got := [13]residentBid{fresh, practice, tail}
			want := got
			if !blocked.residentWorkBlocked(actor, tc.bid) || blocked.compareAdjacentGearReturnBids(actor, &got, quest, trainingCampaignID) || !reflect.DeepEqual(got, want) {
				t.Fatal("a live ledger veto must keep the entire ranking unchanged")
			}
		})
	}
	t.Run("raw_exact_and_just_below_floor", func(t *testing.T) {
		if !freshGearReturnQuestScoreWithinMargin(3.5, 3.5) || freshGearReturnQuestScoreWithinMargin(math.Nextafter(3.5, math.Inf(-1)), 3.5) {
			t.Fatal("the lower edge must admit 3.5 but not the immediately lower score")
		}
	})
	t.Run("raw_exact_four", func(t *testing.T) {
		if !freshGearReturnQuestScoreWithinMargin(4, 3.5) {
			t.Fatal("the unadjusted score at the upper edge must still allow comparison")
		}
	})
	t.Run("raw_just_over_four", func(t *testing.T) {
		if freshGearReturnQuestScoreWithinMargin(math.Nextafter(4, math.Inf(1)), 3.5) {
			t.Fatal("the first score above the upper edge must retain the ordinary quest guard")
		}
	})
}

func TestResidentHeroShellMidwalkRecheck615(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires the native script library fixture")
	}
	for _, scenario := range []string{"natural_due_walk_without_rerank", "explicit_due_rank_keeps_live_run", "explicit_due_rank_keeps_real_checkpoint"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := trainingCampaignTestWorld(t)
			completed := false
			w.Do(func() { heroShellMidwalkRecheck615(t, w, path, scenario, &completed) })
			if panics := w.Panics(); !completed || panics != 0 {
				t.Fatalf("midwalk control did not reach its success boundary: completed=%t World panics=%d", completed, panics)
			}
		})
	}
}

func heroShellMidwalkRecheck615(t *testing.T, w *World, path, scenario string, completed *bool) {
	t.Helper()
	clock, now := w.now, w.now()
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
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
	const x, y = 92, 89
	floor := w.game.Floors[fishingVillage]
	if floor == nil || !w.game.Tiles.Walkable(floor, x, y) || len(w.aiActors.profiles) <= aiCompanionProfiles+1 {
		t.Error("fixture: missing original village route or ordinary resident")
		return
	}
	p := w.aiActors.profiles[aiCompanionProfiles+1]
	e := w.placeAIActor(p, fishingVillage, x, y)
	if e == nil || p.entity != e || e.aiActor != p || residentCampaignProfile(e) || e.pets == nil {
		t.Error("fixture: expected the original ordinary resident and roster")
		return
	}
	r := p.resident
	e.char.Level, e.char.Trans, e.char.Gold = MaxLevel-1, 0, 50000
	e.char.Hometown, e.char.Elder, e.char.SavePoints = 1, -1, 1<<1
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.inv = &inventory{}
	e.noenemy = 1 // this control is a public village quest approach, not a battle
	e.setEventDone(4)
	for _, event := range transNeedEvents {
		e.setEventDone(event)
	}
	r.nextGearSupply, r.nextEnergySupply = now.Add(time.Hour), now.Add(time.Hour)
	p.suspended, p.nextStep = false, now
	if !residentShinzoOwnLevelGap(e) {
		t.Error("fixture: character must still have only the own-level gap")
		return
	}
	const quest = "hero-shell"
	plan, ok := playerAssistPlan("quest:" + quest)
	program := w.aiActors.activityScripts[quest]
	if !ok || program == nil || w.aiActors.scripts[program.ID] != program || e.eventNow(2) || e.eventDone(2) {
		t.Error("fixture: missing native unaccepted shell quest")
		return
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || step.Blocked != "" || step.Phase != "accept" || step.Target.Floor != fishingVillage || step.Target.At[0] != 55 || step.Target.At[1] != 92 {
		t.Error("fixture: native shell offer must lead to Yayoi on this layer")
		return
	}
	// Select the one real quest for the fixture; no hand-built run, event
	// activation, midwalk relocation, or forged second gear-return key.
	bid := residentBid{Goal: "quest", Quest: quest, Script: program.ID}
	if !w.setResidentIntentRanking(e, bid.Goal, "shell walk control", &[13]residentBid{bid}, nil) || !w.runResidentScoredAction(e, bid) {
		t.Error("fixture: native shell dispatch rejected")
		return
	}
	r.nextIntent = r.intent.Until // same ordinary 30-second decision deadline
	run := r.script
	if run == nil || run.activityID != quest || run.script != program || run.pc != 0 || r.scriptCheckpoint != nil {
		t.Error("fixture: dispatch did not create the original native PC0 run")
		return
	}
	assets := readShinzoWait615(w, e)
	end, active := e.char.EndEvents, e.char.NowEvents
	live := func(want *residentScriptRun) bool {
		return want != nil && p.entity == e && e.aiActor == p && r.script == want && want.activityID == quest &&
			want.script == program && want.pc == 0 && e.floor == fishingVillage &&
			e.char.EndEvents == end && e.char.NowEvents == active && e.assistTask == nil && r.sharedAssist == nil &&
			r.gearShopRecheck == nil && assets.noRouteCharge(w, e)
	}
	distance := func() int { return max(abs(e.x-55), abs(e.y-92)) }
	startDistance := distance()
	deadline := r.intent.Until
	for now.Before(deadline) || now.Before(p.nextStep) || now.Before(w.aiActors.nextTick) {
		if !now.Before(deadline.Add(5 * time.Second)) {
			t.Error("fixture: no eligible natural scheduling slot near both expired clocks")
			return
		}
		w.tickAIActors()
		if !live(run) {
			t.Error("fixture: original quest lost before reaching the midwalk decision")
			return
		}
		now = now.Add(aiTickGap)
	}
	if distance() >= startDistance || distance() <= 4 || now.Before(r.intent.Until) || now.Before(r.nextIntent) {
		t.Errorf("fixture: expected an actual midwalk with both clocks due, distance %d → %d", startDistance, distance())
		return
	}
	var trace residentPracticeRankingTrace
	var checkpoint *scriptCheckpoint
	var rankedFirst residentBid
	if scenario == "explicit_due_rank_keeps_real_checkpoint" {
		if why := w.trySuspendResidentScript(e, "midwalk test pause"); why != "" {
			t.Errorf("native midwalk checkpoint refused: %s", why)
			return
		}
		checkpoint = r.scriptCheckpoint
		if r.script != nil || checkpoint == nil || checkpoint.Program != program.ID || checkpoint.Resident == nil ||
			checkpoint.Resident.ActivityID != quest || len(checkpoint.Resident.Frames) != 1 || checkpoint.Resident.Frames[0].PC != 0 {
			t.Error("native pause did not capture the original program and PC")
			return
		}
	}
	r.practiceRankingTrace = &trace
	if scenario == "natural_due_walk_without_rerank" {
		paced, ranking := p.pacedStep, r.intent.Ranking
		w.tickAIActors()
		r.practiceRankingTrace = nil
		if !p.pacedStep.After(paced) || trace.calls != 0 || r.intent.Ranking != ranking || !live(run) || r.scriptCheckpoint != nil {
			t.Errorf("due scheduler did not protect the original run without scoring: calls=%d", trace.calls)
			return
		}
	} else {
		oldRank := r.intent.Ranking
		var saved scriptCheckpoint
		var frames []scriptCheckpointFrame
		if checkpoint != nil {
			saved, frames = *checkpoint, slices.Clone(checkpoint.Resident.Frames)
		}
		// Explicitly enter the chooser. Natural dispatch normally gives a
		// running script its step first; no such test stimulus is implied there.
		w.chooseResidentIntent(e)
		r.practiceRankingTrace = nil
		if trace.calls != 1 || r.intent.Ranking == oldRank || trace.gearOwnLevelGap || trace.freshQuestDeferred {
			t.Errorf("expected a real ordinary ranking, not a return exception: calls=%d", trace.calls)
			return
		}
		rankedFirst = r.intent.Ranking[0]
		if rankedFirst.Goal == "" || rankedFirst.Rate <= 0 {
			t.Error("explicit ranking did not produce an observable first bid")
			return
		}
		if checkpoint == nil {
			if !live(run) || r.scriptCheckpoint != nil {
				t.Error("explicit ranking replaced the original live run or PC")
				return
			}
		} else {
			if r.script != nil || r.scriptCheckpoint != checkpoint || *checkpoint != saved ||
				checkpoint.Resident.ActivityID != quest || !slices.Equal(checkpoint.Resident.Frames, frames) ||
				e.char.EndEvents != end || e.char.NowEvents != active || !assets.noRouteCharge(w, e) {
				t.Error("explicit ranking altered the real checkpoint, events or assets")
				return
			}
			if !w.resumeResidentScript(e) || r.script == run || !live(r.script) || r.script.resumed != checkpoint || r.scriptCheckpoint != nil {
				t.Error("native resume did not create a continuation of the original checkpoint and PC")
				return
			}
			run = r.script
		}
	}
	midDistance, lastMove := distance(), r.lastMoved
	for until := now.Add(8 * time.Second); now.Before(until); {
		now = now.Add(aiTickGap)
		w.tickAIActors()
		if !live(run) || r.scriptCheckpoint != nil || checkpoint != nil && run.resumed != checkpoint {
			t.Error("subsequent native beat did not keep the original shell continuation")
			return
		}
		if r.lastMoved.After(lastMove) && distance() < midDistance {
			t.Logf("shell approach continued at native PC0 after %d observed ranking call(s), resumed_checkpoint=%t, first_goal=%q first_quest=%q first_script=%q first_rate=%.3f",
				trace.calls, checkpoint != nil, rankedFirst.Goal, rankedFirst.Quest, rankedFirst.Script, rankedFirst.Rate)
			*completed = true
			return
		}
	}
	t.Error("original shell step did not continue towards Yayoi on subsequent natural beats")
}
