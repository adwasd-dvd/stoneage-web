package world

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentBlockRetryDoublesToTheCap(t *testing.T) {
	want := []time.Duration{10 * time.Minute, 20 * time.Minute, 40 * time.Minute, 80 * time.Minute, 160 * time.Minute,
		320 * time.Minute, 6 * time.Hour, 6 * time.Hour}
	for i, d := range want {
		if got := residentBlockRetry(i + 1); got != d {
			t.Fatalf("failure %d: wait %v, want %v", i+1, got, d)
		}
	}
	if got := residentBlockRetry(1000); got != residentBlockMaxRetry {
		t.Fatalf("a long run of failures stays at the cap, got %v", got)
	}
}

func TestResidentBlockReasonsAreClassified(t *testing.T) {
	for reason, want := range map[string]string{
		"原生任务无法在当前地点或条件下接续":         residentBlockQuestLocation,
		"没有可寄放的同名闲置宠物，或仓库、预算不足":     residentBlockGold,
		"找不到道具，或其用途需要单独核对":          residentBlockItem,
		"抓宠条件或当前战力已变化，重新选择目标":       residentBlockPetWeak,
		"当前怪群的练级经验不合适，开始换点":         residentBlockNoSpot,
		"当前位置接不上村内收购路线":             residentBlockRoute,
		"本次脚本时段结束 · 经验 +3":          "",
		"脚本重试用尽":                    "",
		"原生任务无法在当前地点或条件下接续 · 25 分钟": residentBlockQuestLocation,
	} {
		if got := residentBlockReasonFor(reason); got != want {
			t.Fatalf("%q: got %q, want %q", reason, got, want)
		}
	}
}

// A repeated report while blocked is the same block; after the retry time a
// new failure waits twice as long. The wait ends on time, not earlier.
func TestResidentWorkBlockBacksOffOnEachNewFailure(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		w.finishResidentScript(e, "原生任务无法在当前地点或条件下接续", false)
		w.observeResidentWorkLedger(e)
		l := r.workLedger
		key := "script:" + program.ID
		b := l.block(key)
		if b == nil || b.Reason != residentBlockQuestLocation || b.Failures != 1 || b.RetryAfter.Sub(*now) != residentBlockFirstRetry {
			t.Fatalf("the pause books a 10-minute quest_location block: %+v", b)
		}
		if x := l.find(residentTierShort, key); x.Status != residentWorkWaiting || !strings.HasPrefix(x.Pause, residentBlockPausePrefix) {
			t.Fatalf("the line waits with the block as its pause: %+v", x)
		}
		w.blockResidentWork(e, key, residentBlockQuestLocation, "again", residentWorkNeed{})
		if b := l.block(key); b.Failures != 1 || w.aiActors.workLedgerStats.Blocks != 1 {
			t.Fatalf("a report while blocked is not a new failure: %+v", b)
		}
		*now = now.Add(residentBlockFirstRetry - time.Second)
		w.observeResidentWorkLedger(e)
		if !l.block(key).blocked(*now) {
			t.Fatal("released before the retry time")
		}
		*now = now.Add(time.Second)
		w.observeResidentWorkLedger(e)
		if b := l.block(key); b == nil || b.blocked(*now) || b.Released.IsZero() {
			t.Fatalf("released at the retry time and kept for the next wait: %+v", b)
		}
		w.blockResidentWork(e, key, residentBlockQuestLocation, "", residentWorkNeed{})
		if b := l.block(key); b.Failures != 2 || b.RetryAfter.Sub(*now) != 2*residentBlockFirstRetry {
			t.Fatalf("the second failure waits 20 minutes: %+v", b)
		}
		s := w.aiActors.workLedgerStats
		if s.Blocks != 2 || s.BlockedByReason.QuestLocation != 2 || s.BlockReleases != 1 ||
			s.BlockedSeconds != uint64(residentBlockFirstRetry/time.Second) {
			t.Fatalf("stats: %+v", s)
		}
		// A useful run forgets the block, so the next failure starts over.
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		w.noteResidentWorkScriptEnd(e, r.script, "完成", true, true)
		if l.block(key) != nil {
			t.Fatalf("success clears the block: %+v", l.block(key))
		}
	})
}

// Mode on keeps the resident away from a blocked goal; shadow only books it.
func TestResidentWorkBlockSkipsTheGoalOnlyWhenOn(t *testing.T) {
	for _, mode := range []string{"shadow", "on"} {
		w, _, _ := setup(t)
		w.Do(func() {
			e, _, program := ledgerResident(t, w, mode)
			w.observeResidentWorkLedger(e)
			bid := residentBid{Goal: "script", Script: program.ID, Rate: 5}
			other := residentBid{Goal: "market", Rate: 1}
			w.blockResidentWork(e, residentBidWorkKey(bid), residentBlockRoute, "路不通", residentWorkNeed{})
			ranking := &[13]residentBid{bid, other}
			w.deferBlockedResidentBids(e, ranking)
			blocked := w.residentWorkBlocked(e, bid)
			if mode == "shadow" {
				if blocked || ranking[0].Script != program.ID || w.aiActors.workLedgerStats.Blocks != 1 {
					t.Fatalf("shadow books the block without acting on it: %v %+v", blocked, ranking[:2])
				}
				return
			}
			if !blocked || ranking[0].Goal != "market" || ranking[1].Script != program.ID ||
				!strings.Contains(ranking[1].Reason, "受阻") {
				t.Fatalf("on moves the blocked bid behind the others: %v %+v", blocked, ranking[:2])
			}
			if w.residentWorkBlocked(e, other) {
				t.Fatal("other goals are not blocked")
			}
			brief := w.residentWorkLedgerBrief(e)
			if brief == nil || len(brief.Blocked) != 1 || brief.Blocked[0].Reason != residentBlockReasonNames[residentBlockRoute] ||
				brief.Blocked[0].RetryIn != 10 {
				t.Fatalf("the model view lists the block: %+v", brief)
			}
			// The resident goes on with another goal: counted once.
			e.aiActor.resident.intent = residentIntent{Goal: "market", Until: w.now().Add(time.Minute)}
			w.observeResidentWorkLedger(e)
			w.observeResidentWorkLedger(e)
			if got := w.aiActors.workLedgerStats.SwitchedAfterBlock; got != 1 {
				t.Fatalf("switched after block = %d", got)
			}
		})
	}
}

// A gold gap gets a filler goal under a 补缺 frame; when the gold is there,
// the block ends early and the original goal is resumed.
func TestResidentWorkBlockFillsTheGapAndReturns(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		e.char.Gold = 0
		w.noteResidentScriptSkip(e, program, &scriptShortfall{Kind: shortfallGold, Have: 0, Need: 300, Detail: "需要 300 石币"})
		l := r.workLedger
		key := "script:" + program.ID
		b := l.block(key)
		if b == nil || b.Reason != residentBlockGold || b.NeedGold != 300 {
			t.Fatalf("a gold shortfall blocks the program: %+v", b)
		}
		w.observeResidentWorkLedger(e)
		b = l.block(key)
		if b.Filler == nil {
			t.Fatalf("a gold gap gets a filler: %+v", b)
		}
		if g := b.Filler.Bid.Goal; g != "forage" && g != "freight" && g != "market" {
			t.Fatalf("the gold filler earns money, got %q", g)
		}
		if r.intent.Goal != b.Filler.Bid.Goal || !strings.HasPrefix(r.intent.Reason, "补缺") {
			t.Fatalf("the filler is the intent: %+v", r.intent)
		}
		y := l.entry(b.Filler.Entry)
		if y == nil || y.Tier != residentTierShort || y.Parent != l.find(residentTierShort, key).ID ||
			b.Filler.Frame.Kind != residentBlockFillerFrame || !b.Filler.Frame.Resumable {
			t.Fatalf("the filler is a short line under the blocked one with a 补缺 frame: %+v %+v", y, b.Filler)
		}
		if !w.residentDecisionHasPlan(e) {
			t.Fatal("the decision point leaves a running filler alone")
		}
		e.char.Gold = 300
		w.observeResidentWorkLedger(e)
		if l.block(key) != nil {
			t.Fatalf("the closed gap ends the block: %+v", l.block(key))
		}
		if l.Resume == nil || l.Resume.Key != key || r.intent.Goal != "script" || residentSelectedBid(r.intent).Script != program.ID {
			t.Fatalf("the original goal is resumed: %+v %+v", l.Resume, r.intent)
		}
		if y := l.entry(y.ID); y.Status != residentWorkDone {
			t.Fatalf("the filler line is done: %+v", y)
		}
		s := w.aiActors.workLedgerStats
		if s.Fillers != 1 || s.FillersClosed != 1 || s.BlockReleases != 1 || s.ResumeApplied != 1 {
			t.Fatalf("stats: %+v", s)
		}
	})
}

// No training spot: the wait cap books the block and the filler is the
// lower-tier fallback; experience gained closes the gap.
// No training spot is record-only (replay run2, #677): it is booked and
// released, but never holds training back, fills a gap or reaches the model.
func TestResidentWorkBlockNoSpotIsRecordOnly(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _ := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		w.observeResidentWorkLedger(e)
		lowerTier := r.waitCap.lowerTierUntil
		w.blockResidentWork(e, "goal:train", residentBlockNoSpot, "没有安全练级路线", residentWorkNeed{})
		w.observeResidentWorkLedger(e)
		b := r.workLedger.block("goal:train")
		if b == nil || b.Filler != nil || b.Fill || r.waitCap.lowerTierUntil != lowerTier {
			t.Fatalf("no_spot is booked without a filler: %+v", b)
		}
		if s := w.aiActors.workLedgerStats; s.Blocks != 1 || s.BlockedByReason.NoSpot != 1 || s.Fillers != 0 {
			t.Fatalf("no_spot is counted: %+v", s)
		}
		if w.residentWorkBlocked(e, residentBid{Goal: "train"}) || w.residentWorkFillerPending(e) {
			t.Fatal("no_spot never holds training back")
		}
		ranking := [13]residentBid{{Goal: "train"}, {Goal: "forage"}}
		w.deferBlockedResidentBids(e, &ranking)
		if ranking[0].Goal != "train" || strings.Contains(ranking[0].Reason, "受阻") {
			t.Fatalf("training keeps its rank: %+v", ranking[:2])
		}
		if briefs := w.residentWorkBlockBriefs(r.workLedger, e.char.Gold); len(briefs) != 0 {
			t.Fatalf("no_spot is not shown to the model: %+v", briefs)
		}
		e.char.Level++
		w.observeResidentWorkLedger(e)
		if r.workLedger.block("goal:train") != nil || r.workLedger.Resume != nil {
			t.Fatal("a level closes the gap; a goal is not a resumable line")
		}
	})
}

func TestResidentWorkBlockSaveRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	l := &residentWorkLedger{Wishes: []residentWish{{ID: "rebirth", Weight: 100}}, NextID: 2,
		Blocked: []residentWorkBlock{{Key: "script:x", Title: "X", Reason: residentBlockItem, Bid: residentBid{Goal: "script", Script: "x"},
			Since: at, At: at, RetryAfter: at.Add(time.Hour), Failures: 3, NeedItem: activities.ContractItem{ID: 7, Count: 2}, NeedCount: 2,
			Filler: &residentWorkFiller{Entry: 1, Key: "script:x", Bid: residentBid{Goal: "script", Script: "x"},
				Frame: residentWorkFrame{Kind: residentBlockFillerFrame, Entry: 1, Key: "script:x", Resumable: true}, Until: at.Add(10 * time.Minute)}}}}
	c := l.clone()
	c.Blocked[0].Filler.Tries = 9
	if l.Blocked[0].Filler.Tries != 0 {
		t.Fatal("clone shares the filler")
	}
	raw, err := json.Marshal(aiActorSave{WorkLedger: l})
	if err != nil {
		t.Fatal(err)
	}
	var back aiActorSave
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	got := back.WorkLedger.Blocked
	if len(got) != 1 || got[0].Failures != 3 || !got[0].RetryAfter.Equal(at.Add(time.Hour)) || got[0].NeedItem.ID != 7 ||
		got[0].Filler == nil || !got[0].Filler.Frame.Resumable || got[0].Bid.Script != "x" {
		t.Fatalf("round trip lost the block: %s", raw)
	}
	if raw, _ := json.Marshal(&residentWorkLedger{}); strings.Contains(string(raw), "blocked") {
		t.Fatal("no blocks, no key")
	}
}

func TestResidentWorkBlockOffBooksNothing(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, program := ledgerResident(t, w, "")
		if w.blockResidentWork(e, "script:"+program.ID, residentBlockRoute, "", residentWorkNeed{}) != nil ||
			e.aiActor.resident.workLedger != nil || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: program.ID}) {
			t.Fatal("off books no block")
		}
	})
}

// ledgerGoldBlock books a gold block on a program the resident has run, so
// its short line exists, and lets the next observation open the filler.
func ledgerGoldBlock(t *testing.T, w *World, e *entity, program *activities.Script, need int) {
	t.Helper()
	w.startResidentScript(e, program)
	w.observeResidentWorkLedger(e)
	w.finishResidentScript(e, "先处理补给或队伍活动", false)
	w.noteResidentScriptSkip(e, program, &scriptShortfall{Kind: shortfallGold, Need: need, Detail: "缺石币"})
	w.observeResidentWorkLedger(e)
	if b := e.aiActor.resident.workLedger.block("script:" + program.ID); b == nil || b.Filler == nil {
		t.Fatalf("%s: expected a gold block with a filler: %+v", program.ID, b)
	}
}

// Codex review of #677: two gaps closing in one observation must not
// overwrite each other's resume; the second waits its turn.
func TestResidentWorkBlockTwoGapsClosingTogetherResumeBoth(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) { checkTwoGapResumes(t, false) })
	t.Run("no_spot", func(t *testing.T) { checkTwoGapResumes(t, true) })
}

func checkTwoGapResumes(t *testing.T, reportNoSpot bool) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, first := ledgerResident(t, w, "on")
		second := &activities.Script{ID: "ledger-test-2", Title: "测试练级二", Category: "练级", Code: [][]string{{"end"}}}
		w.aiActors.scripts[second.ID] = second
		r := e.aiActor.resident
		e.char.Gold = 0
		w.observeResidentWorkLedger(e)
		ledgerGoldBlock(t, w, e, first, 200)
		r.workLedger.block("script:" + first.ID).Filler.Until = w.now() // fillers run one at a time
		ledgerGoldBlock(t, w, e, second, 300)
		l := r.workLedger
		e.char.Gold = 300 // both gaps close in the same observation
		w.observeResidentWorkLedger(e)
		if l.block("script:"+first.ID) != nil || l.block("script:"+second.ID) != nil {
			t.Fatalf("both blocks end: %+v", l.Blocked)
		}
		if l.Resume == nil || l.Resume.Key != "script:"+first.ID || len(l.ResumeNext) != 1 || l.ResumeNext[0].Key != "script:"+second.ID {
			t.Fatalf("the first goal is resumed, the second waits: %+v %+v", l.Resume, l.ResumeNext)
		}
		if residentSelectedBid(r.intent).Script != first.ID {
			t.Fatalf("the intent is the first goal: %+v", r.intent)
		}
		s := w.aiActors.workLedgerStats
		if s.ResumeQueued != 2 || s.ResumeApplied != 1 || s.FillersClosed != 2 {
			t.Fatalf("stats after the gaps close: %+v", s)
		}
		if reportNoSpot {
			for _, key := range []string{l.Resume.Key, l.ResumeNext[0].Key} {
				x := l.find(residentTierShort, key)
				if x == nil {
					t.Fatalf("missing short entry for %s", key)
				}
				status, pause := x.Status, x.Pause
				w.blockResidentWork(e, key, residentBlockNoSpot, "", residentWorkNeed{})
				if x.Status != status || x.Pause != pause {
					t.Errorf("no_spot changed %s: %s %s", key, x.Status, x.Pause)
				}
			}
			if l.Resume == nil || len(l.ResumeNext) != 1 || w.aiActors.workLedgerStats.ResumeFailed != 0 ||
				w.aiActors.workLedgerStats.BlockedByReason.NoSpot != 2 {
				t.Fatal("no_spot must count both reports and preserve both resumes")
			}
		}
		// The first goal runs again; the second is picked up once it stops.
		w.startResidentScript(e, first)
		w.observeResidentWorkLedger(e)
		if l.Resume != nil || len(l.ResumeNext) != 1 {
			t.Fatalf("while the first runs the second still waits: %+v %+v", l.Resume, l.ResumeNext)
		}
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		if l.Resume == nil || l.Resume.Key != "script:"+second.ID || len(l.ResumeNext) != 0 ||
			residentSelectedBid(r.intent).Script != second.ID {
			t.Fatalf("the intent is the second goal: %+v", r.intent)
		}
		w.startResidentScript(e, second)
		w.observeResidentWorkLedger(e)
		s = w.aiActors.workLedgerStats
		if s.Resumed != 2 || s.ResumeFailed != 0 || s.ResumeApplied != 2 || l.Resume != nil {
			t.Fatalf("both goals resumed once: %+v", s)
		}
		if reportNoSpot {
			e.char.Level++
			w.observeResidentWorkLedger(e)
			if l.block("script:"+first.ID) != nil || l.block("script:"+second.ID) != nil ||
				w.aiActors.workLedgerStats.BlockReleases != s.BlockReleases+2 {
				t.Fatal("level gain should release both no_spot records")
			}
		}
	})
}

// A detour's resume already pending is kept when a gap closes; the filled
// goal waits behind it, and an unresumed one counts as failed once.
func TestResidentWorkBlockGapClosingKeepsAPendingResume(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, detoured := ledgerResident(t, w, "on")
		blocked := &activities.Script{ID: "ledger-test-2", Title: "测试练级二", Category: "练级", Code: [][]string{{"end"}}}
		w.aiActors.scripts[blocked.ID] = blocked
		r := e.aiActor.resident
		e.char.Gold = 0
		w.observeResidentWorkLedger(e)
		ledgerGoldBlock(t, w, e, blocked, 300)
		// A supply detour interrupts the other script, then ends.
		w.startResidentScript(e, detoured)
		w.observeResidentWorkLedger(e)
		r.returning = true
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		*now = now.Add(time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		l := r.workLedger
		if l.Resume == nil || l.Resume.Key != "script:"+detoured.ID {
			t.Fatalf("the detour queues its resume: %+v", l.Resume)
		}
		e.char.Gold = 300
		w.observeResidentWorkLedger(e)
		if l.Resume == nil || l.Resume.Key != "script:"+detoured.ID || len(l.ResumeNext) != 1 || l.ResumeNext[0].Key != "script:"+blocked.ID {
			t.Fatalf("the pending resume is kept and the filled goal queued: %+v %+v", l.Resume, l.ResumeNext)
		}
		// The detoured work is never picked up: it fails at its deadline and
		// the queued goal takes its turn with a fresh window.
		*now = now.Add(residentLedgerResumeWindow)
		w.observeResidentWorkLedger(e)
		if l.Resume == nil || l.Resume.Key != "script:"+blocked.ID || !l.Resume.Deadline.Equal(now.Add(residentLedgerResumeWindow)) {
			t.Fatalf("the queued goal is promoted: %+v", l.Resume)
		}
		w.startResidentScript(e, blocked)
		w.observeResidentWorkLedger(e)
		s := w.aiActors.workLedgerStats
		if s.ResumeQueued != 2 || s.Resumed != 1 || s.ResumeFailed != 1 || l.Resume != nil || len(l.ResumeNext) != 0 {
			t.Fatalf("queued = resumed + failed: %+v", s)
		}
	})
}

// Codex review of #677: in the round a gap closes, another block's filler
// neither starts nor retries over the resume. The resumed goal runs first;
// the fillers follow, one at a time, in booking order.
func TestResidentWorkBlockResumeRunsBeforeFillersInTheSameRound(t *testing.T) {
	for _, retry := range []bool{false, true} {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now, closing := ledgerResident(t, w, "on")
			waiting := &activities.Script{ID: "ledger-test-2", Title: "测试练级二", Category: "练级", Code: [][]string{{"end"}}}
			third := &activities.Script{ID: "ledger-test-3", Title: "测试练级三", Category: "练级", Code: [][]string{{"end"}}}
			w.aiActors.scripts[waiting.ID], w.aiActors.scripts[third.ID] = waiting, third
			r := e.aiActor.resident
			e.char.Gold = 0
			w.observeResidentWorkLedger(e)
			l := e.aiActor.resident.workLedger
			ledgerGoldBlock(t, w, e, closing, 200)
			if retry {
				// The other block already has a filler that is due to be set again.
				*now = now.Add(residentBlockFillerGap)
				l.block("script:" + closing.ID).Filler.Until = *now // the closing gap's filler window is over
				w.startResidentScript(e, waiting)
				w.observeResidentWorkLedger(e)
				w.finishResidentScript(e, "先处理补给或队伍活动", false)
				w.noteResidentScriptSkip(e, waiting, &scriptShortfall{Kind: shortfallGold, Need: 900, Detail: "缺石币"})
				w.observeResidentWorkLedger(e)
				if b := l.block("script:" + waiting.ID); b == nil || b.Filler == nil {
					t.Fatalf("the second block fills once the first filler window is over: %+v", b)
				}
				*now = now.Add(residentBlockFillerGap)
				r.intent = residentIntent{Goal: "train", Until: w.now().Add(time.Minute)}
			} else {
				// The other block is booked in the same round, its filler not yet started.
				w.startResidentScript(e, waiting)
				w.observeResidentWorkLedger(e)
				w.finishResidentScript(e, "先处理补给或队伍活动", false)
				w.noteResidentScriptSkip(e, waiting, &scriptShortfall{Kind: shortfallGold, Need: 900, Detail: "缺石币"})
			}
			*now = now.Add(time.Minute)
			w.startResidentScript(e, third)
			w.observeResidentWorkLedger(e)
			w.finishResidentScript(e, "先处理补给或队伍活动", false)
			w.noteResidentScriptSkip(e, third, &scriptShortfall{Kind: shortfallGold, Need: 1000, Detail: "缺石币"})
			before := w.aiActors.workLedgerStats
			e.char.Gold = 200 // the first gap closes
			w.observeResidentWorkLedger(e)
			if l.Resume == nil || l.Resume.Key != "script:"+closing.ID || residentSelectedBid(r.intent).Script != closing.ID {
				t.Fatalf("retry=%v: the resumed goal is the intent: %+v %+v", retry, l.Resume, r.intent)
			}
			after := w.aiActors.workLedgerStats
			if after.ResumeApplied != before.ResumeApplied+1 || after.Fillers != before.Fillers {
				t.Fatalf("retry=%v: one resume applied and no filler started: %+v -> %+v", retry, before, after)
			}
			if b := l.block("script:" + waiting.ID); retry && b.Filler.Tries != 1 || !retry && (b.Filler != nil || b.Fill) {
				t.Fatalf("retry=%v: the other filler waits: %+v", retry, b)
			}
			// The next ordinary step runs the resumed goal: it is not held back.
			if w.residentWorkBlocked(e, residentSelectedBid(r.intent)) {
				t.Fatalf("retry=%v: the resumed goal is free to run", retry)
			}
			w.startResidentScript(e, closing)
			w.observeResidentWorkLedger(e)
			if w.aiActors.workLedgerStats.Resumed != before.Resumed+1 {
				t.Fatalf("retry=%v: the resumed goal ran: %+v", retry, w.aiActors.workLedgerStats)
			}
			w.finishResidentScript(e, "先处理补给或队伍活动", false)
			if l.Resume != nil {
				t.Fatalf("retry=%v: the resume is settled: %+v", retry, l.Resume)
			}
			// Then the fillers, in booking order and one at a time.
			w.observeResidentWorkLedger(e)
			second := l.block("script:" + waiting.ID)
			if second.Filler == nil || !strings.Contains(r.intent.Reason, waiting.Title) {
				t.Fatalf("retry=%v: the second block's filler follows: %+v %+v", retry, second.Filler, r.intent)
			}
			if b := l.block("script:" + third.ID); b.Filler != nil || b.Fill {
				t.Fatalf("retry=%v: the third filler waits for the second: %+v", retry, b)
			}
			second.Filler.Until = *now // the second filler's window is over
			w.observeResidentWorkLedger(e)
			if b := l.block("script:" + third.ID); b.Filler == nil || !strings.Contains(r.intent.Reason, third.Title) {
				t.Fatalf("retry=%v: the third filler runs after the second's window: %+v", retry, b)
			}
		})
	}
}

// Codex review of #677: when a block's time is up and the goal is reported
// again before any observation, the old block is settled exactly once, its
// filler closed, and the next wait doubles; the totals reconcile.
func TestResidentWorkBlockExpiredAndReReportedSettlesOnce(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		e.char.Gold = 0
		w.observeResidentWorkLedger(e)
		ledgerGoldBlock(t, w, e, program, 300)
		l := r.workLedger
		key := "script:" + program.ID
		filler := l.block(key).Filler.Entry
		*now = now.Add(residentBlockFirstRetry + time.Minute)
		// The normal order: the action re-reports first, the observation after.
		w.noteResidentScriptSkip(e, program, &scriptShortfall{Kind: shortfallGold, Need: 300, Detail: "缺石币"})
		if y := l.entry(filler); y == nil || y.Status != residentWorkWaiting {
			t.Fatalf("the old filler line is settled: %+v", y)
		}
		w.observeResidentWorkLedger(e)
		b := l.block(key)
		if b.Failures != 2 || b.RetryAfter.Sub(*now) != 2*residentBlockFirstRetry || !b.Released.IsZero() {
			t.Fatalf("the new round waits 20 minutes: %+v", b)
		}
		s := w.aiActors.workLedgerStats
		if s.Blocks != 2 || s.BlockReleases != 1 || s.BlockedSeconds != uint64(residentBlockFirstRetry/time.Second) {
			t.Fatalf("the old block is settled once: %+v", s)
		}
		// Running the round to its end settles it once more, not twice.
		*now = b.RetryAfter
		w.observeResidentWorkLedger(e)
		w.observeResidentWorkLedger(e)
		s = w.aiActors.workLedgerStats
		if s.BlockReleases != 2 || s.BlockedSeconds != uint64(3*residentBlockFirstRetry/time.Second) {
			t.Fatalf("totals reconcile: %+v", s)
		}
	})
}

// Codex review of #677: a five brothers quest bid, keyed "quest:five-brothers"
// like any quest, is booked when blocked but neither held back nor given a
// filler; an ordinary quest with the same gap gets both (the control).
func TestResidentWorkBlockBooksOnlySelfResumingQuests(t *testing.T) {
	for _, quest := range []string{"five-brothers", "adult-rite"} {
		w, _, _ := setup(t)
		w.Do(func() {
			e, _, _ := ledgerResident(t, w, "on")
			r := e.aiActor.resident
			e.char.Gold = 0
			w.observeResidentWorkLedger(e)
			bid := residentBid{Goal: "quest", Quest: quest, Rate: 5}
			key := residentBidWorkKey(bid)
			if key != "quest:"+quest || residentLedgerSelfResuming(key) != (quest == "five-brothers") {
				t.Fatalf("%s: key %q", quest, key)
			}
			r.intent = residentIntent{Goal: "quest", Reason: "原有逻辑", Until: w.now().Add(time.Minute), Ranking: &[13]residentBid{bid}}
			w.blockResidentWork(e, key, residentBlockGold, "缺石币", residentWorkNeed{Gold: 300})
			w.observeResidentWorkLedger(e)
			b := r.workLedger.block(key)
			if b == nil || w.aiActors.workLedgerStats.Blocks != 1 {
				t.Fatalf("%s: the block is booked: %+v", quest, b)
			}
			ranking := &[13]residentBid{bid, {Goal: "market", Rate: 1}}
			w.deferBlockedResidentBids(e, ranking)
			if quest == "five-brothers" {
				if w.residentWorkBlocked(e, bid) || ranking[0].Quest != quest || b.Filler != nil || b.Fill ||
					w.aiActors.workLedgerStats.Fillers != 0 || r.intent.Reason != "原有逻辑" || w.residentWorkFillerPending(e) {
					t.Fatalf("five brothers is booked only: blocked=%v filler=%+v intent=%+v", w.residentWorkBlocked(e, bid), b.Filler, r.intent)
				}
				return
			}
			if !w.residentWorkBlocked(e, bid) || ranking[0].Goal != "market" || b.Filler == nil ||
				!strings.HasPrefix(r.intent.Reason, "补缺") {
				t.Fatalf("an ordinary quest is held back and filled: blocked=%v filler=%+v intent=%+v", w.residentWorkBlocked(e, bid), b.Filler, r.intent)
			}
		})
	}
}

func TestResidentWorkBlockFillerOnlyHoldsCurrentLife(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "on")
		l := w.ensureResidentWorkLedger(e)
		until := now.Add(time.Minute)
		l.Blocked = []residentWorkBlock{{
			RetryAfter: until,
			Filler:     &residentWorkFiller{Until: until},
		}}
		if !w.residentWorkResumePending(e) {
			t.Fatal("active filler should keep the current plan")
		}
		l.Life = e.char.ID + 1
		if w.residentWorkResumePending(e) {
			t.Fatal("a previous life's filler should not delay the first decision")
		}
	})
}

func TestResidentWorkBlockPause(t *testing.T) {
	for _, reason := range []string{"石币不足", "找不到道具"} {
		t.Run(reason, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, p := ledgerResident(t, w, "on")
				e.char.Gold = 0
				p.Floor = e.floor
				p.Code = [][]string{{"delay", "30000"}, {"end"}}
				w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: activities.Point{e.x, e.y}, trial: true}}}
				w.observeResidentWorkLedger(e)
				w.startResidentScript(e, p)
				w.observeResidentWorkLedger(e)
				req := activities.ContractRequires{Gold: 300}
				if reason == "找不到道具" {
					req = activities.ContractRequires{Items: []activities.ContractItem{{ID: 2422, Count: 1}}}
				}
				p.Contract = contractProgram(e, req).Contract
				w.finishResidentScript(e, reason, false)
				l := e.aiActor.resident.workLedger
				key := "script:" + p.ID
				w.observeResidentWorkLedger(e)
				b := l.block(key)
				if b == nil || (reason == "石币不足" && b.NeedGold != 300) || (reason == "找不到道具" && (b.NeedItem.ID != 2422 || b.NeedCount != 1)) {
					t.Fatalf("missing pause requirement: %+v", b)
				}
				*now = now.Add(time.Minute)
				if reason == "石币不足" {
					e.char.Gold = 300
				} else {
					w.addItem(e.inv, w.newItem(w.game.Items[2422]))
				}
				queued := *now
				w.observeResidentWorkLedger(e)
				if l.block(key) != nil || l.Resume == nil || l.Resume.Key != key || !l.Resume.Since.Equal(queued) {
					t.Fatalf("expected immediate queue: %+v", l.Resume)
				}
				r := e.aiActor.resident
				if !w.residentScriptReady(e, p) {
					t.Fatalf("not ready at queue: missing=%+v intent=%+v", w.scriptShortfalls(e, p), residentSelectedBid(r.intent))
				}
				if reason == "石币不足" {
					e.char.Gold--
					if w.residentScriptReady(e, p) {
						t.Fatal("spent gold still eligible")
					}
					e.char.Gold++
				}
				for _, mode := range []residentLedgerMode{residentLedgerOff, residentLedgerShadow} {
					w.aiActors.workLedger = mode
					if w.residentScriptReady(e, p) {
						t.Fatalf("cooldown ignored in %v", mode)
					}
				}
				w.aiActors.workLedger = residentLedgerOn
				trial := r.nextScriptTrial
				r.nextScriptTrial = trial.Add(time.Second)
				if w.residentScriptReady(e, p) {
					t.Fatal("new trial cooldown ignored")
				}
				r.nextScriptTrial = trial
				until := r.lastScriptUntil
				r.lastScriptUntil = until.Add(time.Second)
				if w.residentScriptReady(e, p) {
					t.Fatal("new cooldown ignored")
				}
				r.lastScriptUntil = until
				ev := fmt.Sprintf("%s:%d", p.ID, e.floor)
				w.aiActors.scriptEvidence = map[string]residentScriptEvidence{ev: {Confirmed: true, Until: until}}
				if w.residentScriptReady(e, p) {
					t.Fatal("danger hold ignored")
				}
				delete(w.aiActors.scriptEvidence, ev)
				w.aiActors.nextTick = queued
				for range 600 {
					*now = now.Add(time.Second)
					w.tickAIActors()
					if w.aiActors.workLedgerStats.Resumed > 0 {
						break
					}
				}
				if l.Resume != nil || w.aiActors.workLedgerStats.Resumed != 1 || e.aiActor.resident.script == nil || e.aiActor.resident.script.entryID != p.ID {
					t.Fatalf("not resumed: ready=%v missing=%+v goal=%s", w.residentScriptReady(e, p), w.scriptShortfalls(e, p), e.aiActor.goal)
				}
				t.Logf("enqueue=%v, resumed after %v", queued, now.Sub(queued))
			})
		})
	}
}

func TestResidentWorkBlockUpgrade(t *testing.T) {
	for _, why := range []string{residentBlockGold, residentBlockQuestLocation} {
		t.Run(why, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, p := ledgerResident(t, w, "on")
				key := "script:" + p.ID
				b := w.blockResidentWork(e, key, residentBlockNoSpot, "spot", residentWorkNeed{})
				since := b.Since
				*now = now.Add(time.Minute)
				b = w.blockResidentWork(e, key, why, "real", residentWorkNeed{Gold: 300})
				if b.Reason != why || b.Failures != 1 || !b.Since.Equal(since) || !w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) {
					t.Fatalf("masked: %+v", b)
				}
				w.blockResidentWork(e, key, residentBlockNoSpot, "spot", residentWorkNeed{})
				if b.Detail != "real" || b.Reason != why {
					t.Fatal("downgraded")
				}
			})
		})
	}
}

func TestResidentWorkBlockPauseUnknownCost(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, p := ledgerResident(t, w, "on")
		w.startResidentScript(e, p)
		w.observeResidentWorkLedger(e)
		w.finishResidentScript(e, "预算不足", false)
		w.observeResidentWorkLedger(e)
		l := e.aiActor.resident.workLedger
		key := "script:" + p.ID
		if b := l.block(key); b == nil || b.Filler != nil {
			t.Fatalf("unmeasured gap started filler: %+v", b)
		}
		w.clearResidentWorkBlock(e, l, key, w.now())
		if l.Resume != nil {
			t.Fatal("successful script queued again")
		}
	})
}
