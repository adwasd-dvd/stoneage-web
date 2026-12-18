package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentWishesComeFromTheListByPersonality(t *testing.T) {
	for _, key := range []string{"ai-player:v1:1:reef", "ai-player:v1:1:shell", "ai-player:v1:1:tide", "x"} {
		d := newResidentDisposition(key)
		d.Personality = newResidentPersonality(key)
		wishes := chooseResidentWishes(d, key, nil, 0)
		again := chooseResidentWishes(d, key, nil, 0)
		if len(wishes) < residentLedgerWishMin || len(wishes) > residentLedgerWishMax {
			t.Fatalf("%s: %d wishes", key, len(wishes))
		}
		total := 0
		seen := map[string]bool{}
		for i, wish := range wishes {
			if residentWishTemplateByID(wish.ID) == nil || seen[wish.ID] {
				t.Fatalf("%s: wish %q is not from the list or repeats", key, wish.ID)
			}
			seen[wish.ID] = true
			if wish.Weight < residentLedgerWeightFloor || again[i] != wish {
				t.Fatalf("%s: weight %d, or the choice is not stable", key, wish.Weight)
			}
			total += wish.Weight
		}
		if total != 100 {
			t.Fatalf("%s: weights sum to %d", key, total)
		}
	}
	// A trade-minded resident leans to wealth.
	d := residentDisposition{Style: "经商", Risk: 0, Personality: residentPersonality{MBTI: "ISTJ"}}
	if wishes := chooseResidentWishes(d, "k", nil, 0); wishes[0].ID != "wealth" {
		t.Fatalf("经商 should lead with wealth, got %+v", wishes)
	}
}

func TestResidentWishAdjustmentIsCappedAndNormalized(t *testing.T) {
	l := &residentWorkLedger{Wishes: []residentWish{{ID: "rebirth", Weight: 50}, {ID: "wealth", Weight: 30}, {ID: "helper", Weight: 20}}}
	l.adjustWish("helper", 60)
	if got := l.wishWeight("helper"); got > 30 {
		t.Fatalf("one adjustment moved helper to %d", got)
	}
	for range 20 {
		l.adjustWish("wealth", -10)
	}
	total := 0
	for _, w := range l.Wishes {
		total += w.Weight
		if w.Weight < residentLedgerWeightFloor {
			t.Fatalf("weight below floor: %+v", l.Wishes)
		}
	}
	if total != 100 {
		t.Fatalf("weights sum to %d", total)
	}
}

// Old binaries decode saves with encoding/json, which skips unknown keys; a
// save without the key leaves the ledger empty.
func TestResidentWorkLedgerSaveIsBackwardCompatible(t *testing.T) {
	l := &residentWorkLedger{Wishes: []residentWish{{ID: "rebirth", Weight: 100, Start: -1, Last: -1}}, NextID: 3,
		Entries: []residentWorkEntry{{ID: 1, Tier: residentTierShort, Key: "quest:x", Status: residentWorkPaused,
			Bid: &residentBid{Goal: "quest", Quest: "x"}}},
		Stack: []residentWorkFrame{{Kind: "补给", Entry: 1, Key: "quest:x", Resumable: true}}}
	raw, err := json.Marshal(aiActorSave{Goal: "g", WorkLedger: l.clone()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"aiWorkLedger"`) {
		t.Fatalf("the ledger is not saved under aiWorkLedger: %s", raw)
	}
	var back aiActorSave
	if err := json.Unmarshal(raw, &back); err != nil || back.WorkLedger == nil ||
		len(back.WorkLedger.Entries) != 1 || back.WorkLedger.Entries[0].Bid.Quest != "x" || len(back.WorkLedger.Stack) != 1 {
		t.Fatalf("round trip lost the ledger: %v %+v", err, back.WorkLedger)
	}
	type oldSave struct {
		Goal string `json:"aiGoal,omitempty"`
	}
	var old oldSave
	if err := json.Unmarshal(raw, &old); err != nil || old.Goal != "g" {
		t.Fatalf("an older reader must ignore the new key: %v", err)
	}
	var none aiActorSave
	if err := json.Unmarshal([]byte(`{"aiGoal":"g"}`), &none); err != nil || none.WorkLedger != nil {
		t.Fatalf("an old save has no ledger: %v", err)
	}
	if raw, _ := json.Marshal(aiActorSave{}); strings.Contains(string(raw), "aiWorkLedger") {
		t.Fatal("an empty ledger must not be written")
	}
}

// ledgerResident is an adaptive resident in the fishing village with a
// catalog script it can run, and a controllable clock.
func ledgerResident(t *testing.T, w *World, mode string) (*entity, *time.Time, *activities.Script) {
	t.Helper()
	e, now, _ := waitCapResident(t, w, false)
	e.aiActor.resident.training.gateLayover = false
	if err := w.EnableResidentWorkLedger(mode); err != nil {
		t.Fatal(err)
	}
	program := &activities.Script{ID: "ledger-test", Title: "测试练级", Category: "练级", Code: [][]string{{"end"}}}
	w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
	return e, now, program
}

func TestResidentWorkLedgerOffDoesNothing(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "")
		r := e.aiActor.resident
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		r.returning = true
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		*now = now.Add(time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		if r.workLedger != nil || w.residentWorkLedgerBrief(e) != nil || w.residentWorkResumePending(e) {
			t.Fatal("with the switch off no ledger may be created")
		}
		if w.aiActors.workLedgerStats != (ResidentWorkLedgerStats{Mode: "off"}) {
			t.Fatalf("stats moved while off: %+v", w.aiActors.workLedgerStats)
		}
	})
	if w.ResidentStatus(1).WorkLedger != nil {
		t.Fatal("the status file must not carry ledger stats while off")
	}
}

// The core case (#615): a supply detour pauses a script; when the detour
// ends, the ledger sets the same work as the intent, and the resident running
// it again counts as resumed.
func TestResidentWorkLedgerResumesWorkAfterADetour(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		w.observeResidentWorkLedger(e) // first sight
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		l := r.workLedger
		x := l.find(residentTierShort, "script:"+program.ID)
		if x == nil || x.Status != residentWorkActive || x.Parent == 0 {
			t.Fatalf("running work is booked as an active short line under a parent: %+v", l.Entries)
		}
		if n := len(l.Wishes); n < 2 || n > 3 {
			t.Fatalf("a new ledger has 2-3 wishes, got %d", n)
		}
		// The trip home pauses the script.
		r.returning = true
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		x = l.find(residentTierShort, "script:"+program.ID)
		if len(l.Stack) != 1 || !l.Stack[0].Resumable || x.Status != residentWorkPaused || x.Failures != 0 {
			t.Fatalf("the detour should push resumable work: stack %+v entry %+v", l.Stack, x)
		}
		if brief := w.residentWorkLedgerBrief(e); brief == nil || !strings.Contains(brief.Interrupted, program.Title) {
			t.Fatalf("the model view names the interrupted work: %+v", brief)
		}
		*now = now.Add(6 * time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		if l.Resume == nil || len(l.Stack) != 0 {
			t.Fatalf("the end of the detour queues a resume: %+v", l)
		}
		if r.intent.Goal != "script" || residentSelectedBid(r.intent).Script != program.ID || !now.Before(r.intent.Until) {
			t.Fatalf("the interrupted script is the intent again: %+v", r.intent)
		}
		if !w.residentDecisionHasPlan(e) {
			t.Fatal("the decision point leaves a pending resume alone")
		}
		// The ordinary scored action starts it again.
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		s := w.aiActors.workLedgerStats
		if s.Resumed != 1 || s.ResumeApplied != 1 || s.Interrupts != 1 || l.Resume != nil ||
			l.find(residentTierShort, "script:"+program.ID).Status != residentWorkActive {
			t.Fatalf("expected one resumed detour, got %+v", s)
		}
		w.finishResidentScript(e, "完成", true)
		w.observeResidentWorkLedger(e)
		if got := l.find(residentTierShort, "script:"+program.ID).Status; got == residentWorkActive {
			t.Fatalf("a finished run leaves the active state, got %s", got)
		}
		found := false
		for _, event := range e.aiActor.history {
			found = found || event.Kind == "台账" && strings.Contains(event.Text, "接回"+program.Title)
		}
		if !found {
			t.Fatal("the resume is written to the history")
		}
	})
}

func TestResidentWorkLedgerShadowOnlyKeepsBooks(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "shadow")
		r := e.aiActor.resident
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		r.returning = true
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		intent := r.intent
		*now = now.Add(time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		if r.intent.Goal != intent.Goal || r.intent.Reason != intent.Reason || w.residentWorkResumePending(e) {
			t.Fatalf("shadow mode must not change the intent: %+v", r.intent)
		}
		if r.workLedger.Resume == nil || w.aiActors.workLedgerStats.ResumeQueued != 1 {
			t.Fatal("shadow mode still measures the natural resume")
		}
		*now = now.Add(residentLedgerResumeWindow)
		w.observeResidentWorkLedger(e)
		s := w.aiActors.workLedgerStats
		if s.ResumeFailed != 1 || s.ResumeMisses.Deadline != 1 || s.ResumeApplied != 0 {
			t.Fatalf("an unresumed detour counts as failed: %+v", s)
		}
		if x := r.workLedger.find(residentTierShort, "script:"+program.ID); x.Status != residentWorkWaiting || x.Failures != 0 {
			t.Fatalf("the line waits after a missed resume: %+v", x)
		}
	})
}

func TestResidentWorkLedgerDoesNotResumeAfterADefeatOrALongDetour(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		r.defeats = 1
		r.returning = true
		w.observeResidentWorkLedger(e)
		r.defeats = 0
		*now = now.Add(time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		if r.workLedger.Resume != nil || w.aiActors.workLedgerStats.Resumable != 0 {
			t.Fatal("a defeat is not simply resumed")
		}
		// Running again, then a detour longer than the limit.
		w.observeResidentWorkLedger(e)
		r.returning = true
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		*now = now.Add(residentLedgerInterruptLimit + time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		if r.workLedger.Resume != nil || w.aiActors.workLedgerStats.Expired != 1 {
			t.Fatalf("a long detour expires: %+v", w.aiActors.workLedgerStats)
		}
		if x := r.workLedger.find(residentTierShort, "script:"+program.ID); x.Status != residentWorkWaiting {
			t.Fatalf("the expired line waits: %+v", x)
		}
	})
}

func TestResidentWorkLedgerStackDepthIsLimited(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		l := e.aiActor.resident.workLedger
		for range residentLedgerStackDepth + 1 {
			w.pushResidentWork(e, l, *now)
		}
		if len(l.Stack) != residentLedgerStackDepth || w.aiActors.workLedgerStats.Overflow != 1 {
			t.Fatalf("depth %d overflow %d", len(l.Stack), w.aiActors.workLedgerStats.Overflow)
		}
	})
}

func TestResidentWorkLedgerDropsRepeatedFailuresAtReview(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		w.observeResidentWorkLedger(e)
		for range residentLedgerFailLimit {
			w.startResidentScript(e, program)
			w.observeResidentWorkLedger(e)
			w.finishResidentScript(e, "脚本重试用尽", false)
			w.observeResidentWorkLedger(e)
		}
		x := r.workLedger.find(residentTierShort, "script:"+program.ID)
		if x.Status != residentWorkDrop {
			t.Fatalf("five failures make a drop candidate: %+v", x)
		}
		w.reviewResidentWorkLedger(e, r.workLedger, *now, "")
		if x := r.workLedger.find(residentTierShort, "script:"+program.ID); x.Status != residentWorkDropped || x.Drop == "" {
			t.Fatalf("the review drops it with a reason: %+v", x)
		}
	})
}

func TestResidentWishChangeHasACooldown(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		l := e.aiActor.resident.workLedger
		low := l.Wishes[len(l.Wishes)-1].ID
		l.Wishes[len(l.Wishes)-1].Low = 2
		l.Wishes[len(l.Wishes)-1].Weight = residentLedgerWeightFloor
		normalizeResidentWishes(l.Wishes)
		w.reviewResidentWorkLedger(e, l, *now, "")
		if l.Wishes[len(l.Wishes)-1].ID == low || w.aiActors.workLedgerStats.WishChanges != 1 {
			t.Fatalf("a wish low for two reviews gives way: %+v", l.Wishes)
		}
		second := l.Wishes[0].ID
		lowFirst(l)
		*now = now.Add(time.Hour)
		w.reviewResidentWorkLedger(e, l, *now, "")
		if l.Wishes[0].ID != second || w.aiActors.workLedgerStats.WishChanges != 1 {
			t.Fatal("a second change waits for the 24-hour cooldown")
		}
		lowFirst(l)
		*now = now.Add(residentLedgerWishCooldown)
		w.reviewResidentWorkLedger(e, l, *now, "")
		if w.aiActors.workLedgerStats.WishChanges != 2 {
			t.Fatalf("after the cooldown the wish may change: %+v %+v", l.Wishes, w.aiActors.workLedgerStats)
		}
	})
}

// Reincarnation reviews the life: progressed wishes stay, stalled ones are
// chosen again, weights move toward an even split, lines are cleared.
func TestResidentWorkLedgerReincarnationReviewsTheLife(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _ := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		l := e.aiActor.resident.workLedger
		l.Wishes = []residentWish{{ID: "rebirth", Weight: 70, Start: 0}, {ID: "crafter", Weight: 30, Start: 0}}
		l.WishChanged = w.now() // a cooldown does not hold back reincarnation
		e.char.Level = 60
		next, lesson := w.reincarnateResidentWorkLedger(e, newResidentDisposition("other"), "other", e.char.ID+1)
		if next == nil || len(next.Entries) != 0 || len(next.Stack) != 0 || !strings.Contains(lesson, "上一世") {
			t.Fatalf("expected a fresh ledger with a lesson, got %+v %q", next, lesson)
		}
		ids := []string{next.Wishes[0].ID, next.Wishes[1].ID}
		if ids[0] != "rebirth" || ids[1] == "crafter" || !strings.Contains(lesson, "重选：成为工匠") {
			t.Fatalf("rebirth progressed and stays, crafter stalled and is replaced: %v %q", ids, lesson)
		}
		total := 0
		for _, wish := range next.Wishes {
			total += wish.Weight
		}
		if total != 100 || next.Wishes[0].Weight >= 70 {
			t.Fatalf("weights move toward even and sum to 100: %+v", next.Wishes)
		}
		w.EnableResidentWorkLedger("off")
		if next, lesson := w.reincarnateResidentWorkLedger(e, newResidentDisposition("other"), "other", e.char.ID+1); next == nil || lesson != "" ||
			len(next.Wishes) != 2 || next.Wishes[0].Weight != 70 || next.Ended == nil || next.Ended.Life != e.char.ID {
			t.Fatalf("off mode hands the ledger over unchanged and unreviewed, with the life's end: %+v %q", next, lesson)
		}
	})
}

func TestResidentLedgerModeParsing(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		for in, want := range map[string]residentLedgerMode{"": residentLedgerOff, "off": residentLedgerOff,
			"shadow": residentLedgerShadow, "on": residentLedgerOn} {
			if err := w.EnableResidentWorkLedger(in); err != nil || w.residentLedgerMode() != want {
				t.Fatalf("%q: %v %v", in, err, w.residentLedgerMode())
			}
		}
		if err := w.EnableResidentWorkLedger("maybe"); err == nil {
			t.Fatal("an unknown mode is an error")
		}
	})
}

// Slots are a to-do pool: more work than slots evicts closed lines first.
func TestResidentWorkLedgerKeepsTiersWithinSlots(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		for i := range 7 {
			program := &activities.Script{ID: "ledger-slot-" + string(rune('a'+i)), Title: "测试", Category: "练级", Code: [][]string{{"end"}}}
			w.aiActors.scripts[program.ID] = program
			w.startResidentScript(e, program)
			w.observeResidentWorkLedger(e)
			w.finishResidentScript(e, "换路线", false)
			w.observeResidentWorkLedger(e)
			*now = now.Add(time.Minute)
		}
		l := e.aiActor.resident.workLedger
		w.reviewResidentWorkLedger(e, l, *now, "")
		count := map[string]int{}
		for _, x := range l.Entries {
			count[x.Tier]++
		}
		for tier, n := range count {
			if n > residentLedgerSlots[tier] {
				t.Fatalf("tier %s holds %d entries, over its %d slots", tier, n, residentLedgerSlots[tier])
			}
		}
		if count[residentTierShort] != residentLedgerSlots[residentTierShort] || count[residentTierLong] == 0 || count[residentTierMid] == 0 {
			t.Fatalf("expected full short slots and planned long/mid lines, got %v", count)
		}
	})
}

// lowFirst puts the first wish at the weight floor and spreads the rest.
func lowFirst(l *residentWorkLedger) {
	rest := 100 - residentLedgerWeightFloor
	l.Wishes[0].Weight = residentLedgerWeightFloor
	for i := 1; i < len(l.Wishes); i++ {
		l.Wishes[i].Weight = rest / (len(l.Wishes) - 1)
	}
	normalizeResidentWishes(l.Wishes)
}

// Codex review of #663 (two rounds): a rebirth while the switch is off
// keeps the ledger in the save; when the switch is on again the ended life
// is reviewed, and its interrupted or queued work never becomes the new
// character's intent. Both lives are at rebirth 0: the life is told apart by
// the character, not the rebirth count.
func TestResidentWorkLedgerSurvivesARebirthWhileOff(t *testing.T) {
	for _, queued := range []bool{false, true} {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now, program := ledgerResident(t, w, "on")
			p := e.aiActor
			r := p.resident
			w.observeResidentWorkLedger(e)
			w.startResidentScript(e, program)
			w.observeResidentWorkLedger(e)
			r.returning = true
			w.finishResidentScript(e, "先处理补给或队伍活动", false)
			w.observeResidentWorkLedger(e) // the detour pushes the script
			if queued {
				*now = now.Add(time.Minute)
				r.returning = false
				w.observeResidentWorkLedger(e) // the detour ends: a resume is queued
			}
			before := r.workLedger.clone()
			if queued && before.Resume == nil || !queued && len(before.Stack) != 1 {
				t.Fatalf("queued=%v: expected an interruption on the books: %+v", queued, before)
			}
			oldLife := e.char.ID
			applied := w.aiActors.workLedgerStats.ResumeApplied
			w.EnableResidentWorkLedger("off")
			r.returning = false
			r.livelihood = &residentLivelihood{Generation: 1, Started: w.now().Add(-time.Hour),
				Reincarnate: &residentReincarnation{Cause: "测试"}}
			if !w.replaceResidentCareer(e, 0) {
				t.Fatal("the rebirth failed")
			}
			// Reload the successor's save, as a restart would.
			raw, err := w.db.GetKV(t.Context(), p.key)
			if err != nil || raw == "" {
				t.Fatalf("no successor save: %v", err)
			}
			var saved aiActorSave
			if err := json.Unmarshal([]byte(raw), &saved); err != nil {
				t.Fatal(err)
			}
			kept := saved.WorkLedger
			if kept == nil || kept.wishMix() != before.wishMix() || len(kept.Entries) != len(before.Entries) ||
				len(kept.Stack) != len(before.Stack) || (kept.Resume != nil) != (before.Resume != nil) ||
				kept.Ended == nil || kept.Ended.Life != oldLife {
				t.Fatalf("off keeps the ledger as it was, with the ended life recorded: %+v", kept)
			}
			for _, event := range p.history {
				if event.Kind == "台账" && strings.Contains(event.Text, "上一世") {
					t.Fatal("no review while off")
				}
			}
			p.resident.workLedger = kept
			r = p.resident
			if p.char.ID == oldLife || p.char.Trans != 0 {
				t.Fatalf("a new character at rebirth 0: id %d trans %d", p.char.ID, p.char.Trans)
			}
			// On again.
			w.EnableResidentWorkLedger("on")
			e = w.placeAIActor(p, fishingVillage, 91, 90)
			r.intent = residentIntent{}
			if w.residentDecisionHasPlan(e) {
				t.Fatal("old life blocked the successor's first decision")
			}
			for range 3 {
				w.observeResidentWorkLedger(e)
				*now = now.Add(time.Minute)
			}
			l := r.workLedger
			if l == nil || l.Life != e.char.ID || l.Ended != nil || len(l.Stack) != 0 || l.Resume != nil {
				t.Fatalf("the new life's ledger carries no old interruption: %+v", l)
			}
			if r.intent.Goal == "script" && residentSelectedBid(r.intent).Script == program.ID || w.residentWorkResumePending(e) {
				t.Fatalf("the old life's work must not become the new character's intent: %+v", r.intent)
			}
			if s := w.aiActors.workLedgerStats; s.ResumeApplied != applied || s.ResumeFailed != before.pendingResumes() || s.ResumeMisses.LifeEnded != s.ResumeFailed {
				t.Fatalf("nothing is resumed across lives: %+v", s)
			}
			reviewed := false
			for _, event := range p.history {
				reviewed = reviewed || event.Kind == "台账" && strings.Contains(event.Text, "上一世")
			}
			if !reviewed {
				t.Fatal("the ended life is reviewed when the switch is on again")
			}
		})
	}
}

// The five brothers chain resumes at its own native checkpoint after a
// supply trip or one of its retreats (#615 plan: booked only). The ledger
// books the interruption but never sets the intent; an ordinary quest is
// resumed by the ledger, as the control.
func TestResidentWorkLedgerOnlyBooksSelfResumingQuests(t *testing.T) {
	for _, tc := range []struct {
		name, quest string
		entry       string // supply, jiajia, tear, intent
		resumed     bool
	}{
		{"five brothers via supply", "five-brothers", "supply", false},
		{"five brothers via Jiajia crystal retreat", "five-brothers", "jiajia", false},
		{"five brothers via Tear Sea retreat", "five-brothers", "tear", false},
		{"five brothers pursued by intent", "five-brothers", "intent", false},
		{"ordinary quest via supply (control)", "adult-rite", "supply", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				program := &activities.Script{ID: "ledger-quest-" + tc.quest, Title: residentLedgerQuestTitle(tc.quest),
					Category: "任务", Code: [][]string{{"activity", tc.quest}}}
				w.aiActors.scripts[program.ID] = program
				w.observeResidentWorkLedger(e)
				if tc.entry == "intent" {
					r.intent = residentIntent{Goal: "quest", Until: w.now().Add(time.Minute),
						Ranking: &[13]residentBid{{Goal: "quest", Quest: tc.quest, Rate: 3}}}
					r.activity = activityQuest
				} else {
					w.startResidentScript(e, program)
					if r.script.activityID != tc.quest {
						t.Fatalf("the program runs the quest: %+v", r.script.activityID)
					}
				}
				w.observeResidentWorkLedger(e)
				key := "quest:" + tc.quest
				l := r.workLedger
				if x := l.find(residentTierShort, key); x == nil || x.Status != residentWorkActive {
					t.Fatalf("the quest is booked: %+v", l.Entries)
				}
				events := e.char.EndEvents + "|" + e.char.NowEvents
				switch tc.entry {
				case "jiajia":
					r.jiajiaCrystalRetreat = &residentJiajiaCrystalRetreat{Step: 2, Until: w.now().Add(30 * time.Minute)}
				case "tear":
					r.namidaRetreatStep = 3
				}
				r.returning = true
				if r.script != nil {
					w.finishResidentScript(e, "先处理补给或队伍活动", false)
				}
				w.observeResidentWorkLedger(e)
				if len(l.Stack) != 1 || l.Stack[0].Key != key || l.Stack[0].Resumable != tc.resumed {
					t.Fatalf("the interruption is booked (resumable=%v): %+v", tc.resumed, l.Stack)
				}
				*now = now.Add(2 * time.Minute)
				r.returning = false
				r.intent = residentIntent{Goal: "train", Reason: "原有逻辑", Until: w.now().Add(time.Minute)}
				w.observeResidentWorkLedger(e)
				s := w.aiActors.workLedgerStats
				if !tc.resumed {
					if l.Resume != nil || s.ResumeQueued != 0 || s.ResumeApplied != 0 || r.intent.Reason != "原有逻辑" {
						t.Fatalf("the ledger leaves a self-resuming quest alone: resume %+v stats %+v intent %+v", l.Resume, s, r.intent)
					}
					// The quest's own checkpoint is untouched.
					if got := e.char.EndEvents + "|" + e.char.NowEvents; got != events {
						t.Fatal("the ledger must not touch quest progress")
					}
					if tc.entry == "jiajia" && (r.jiajiaCrystalRetreat == nil || r.jiajiaCrystalRetreat.Step != 2) ||
						tc.entry == "tear" && r.namidaRetreatStep != 3 {
						t.Fatal("the retreat keeps its own step")
					}
					if x := l.find(residentTierShort, key); x == nil || residentWorkClosed(x.Status) || x.Status == residentWorkWaiting {
						t.Fatalf("the line stays open for the quest's own resume: %+v", x)
					}
					return
				}
				if l.Resume == nil || s.ResumeApplied != 1 || r.intent.Goal != "quest" || residentSelectedBid(r.intent).Quest != tc.quest {
					t.Fatalf("an ordinary quest is resumed by the ledger: %+v %+v", s, r.intent)
				}
			})
		})
	}
}

// Replay run2 (#677): a pending resume interrupted again was queued twice but
// settled once. It now counts as failed (and requeued when it goes back on
// the stack), so queued = resumed + failed + pending at every step.
func TestResidentWorkLedgerResumeCountersReconcile(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		check := func(step string) {
			t.Helper()
			s, pending := w.aiActors.workLedgerStats, uint64(0)
			if r.workLedger.Resume != nil {
				pending = 1
			}
			if s.ResumeRequeued != s.ResumeRequeuedSupply+s.ResumeRequeuedFullBag {
				t.Fatalf("%s: requeue breakdown %+v", step, s)
			}
			if s.ResumeQueued != s.Resumed+s.ResumeFailed+pending {
				t.Fatalf("%s: queued %d != resumed %d + failed %d + pending %d", step, s.ResumeQueued, s.Resumed, s.ResumeFailed, pending)
			}
		}
		detour := func() {
			r.returning = true
			w.observeResidentWorkLedger(e)
			*now = now.Add(time.Minute)
			r.returning = false
			w.observeResidentWorkLedger(e)
		}
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		r.returning = true
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		*now = now.Add(time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		check("first detour ends")
		// Interrupted again before the script runs: failed, back on the stack, queued again.
		detour()
		check("second detour ends")
		if s := w.aiActors.workLedgerStats; s.ResumeQueued != 2 || s.ResumeFailed != 1 || s.ResumeMisses.Interrupted != 1 || s.ResumeRequeued != 1 || s.ResumeRequeuedSupply != 1 || s.Resumed != 0 || r.workLedger.Resume == nil {
			t.Fatalf("the re-interrupted resume is failed once and queued again: %+v", s)
		}
		// The same work is interrupted again, this time with no free bag slot.
		bag := *e.inv
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				e.inv[i] = &Item{ID: 1500}
			}
		}
		detour()
		*e.inv = bag
		check("full bag detour ends")
		if s := w.aiActors.workLedgerStats; s.ResumeRequeuedSupply != 1 || s.ResumeRequeuedFullBag != 1 || s.ResumeRequeued != 2 {
			t.Fatalf("wrong requeue causes: %+v", s)
		}
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		check("resumed")
		// Other work runs when the next detour starts: the pending resume fails, not requeued.
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		r.returning = true
		w.observeResidentWorkLedger(e)
		*now = now.Add(time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		other := &activities.Script{ID: "ledger-other", Title: "别的事", Category: "练级", Code: [][]string{{"end"}}}
		w.aiActors.scripts[other.ID] = other
		w.startResidentScript(e, other)
		w.observeResidentWorkLedger(e)
		r.returning = true
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		check("pending resume dropped for other work")
		*now = now.Add(residentLedgerResumeWindow)
		r.returning = false
		w.observeResidentWorkLedger(e)
		w.observeResidentWorkLedger(e)
		check("window over")
	})
}

func TestResidentWorkLedgerDefeatDoesNotRequeue(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		r.returning = true
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		w.observeResidentWorkLedger(e)
		*now = now.Add(time.Minute)
		r.returning = false
		w.observeResidentWorkLedger(e)
		l := r.workLedger
		if l.Resume == nil || l.current.Key != "" || !w.residentDecisionHasPlan(e) {
			t.Fatal("expected pending work before defeat")
		}
		r.defeats = 1
		r.returning = true
		w.observeResidentWorkLedger(e)
		s := w.aiActors.workLedgerStats
		if s.ResumeFailed != 1 || s.ResumeMisses.Interrupted != 1 || s.ResumeRequeued != 0 || s.ResumeRequeuedFullBag != 0 || s.ResumeRequeuedSupply != 0 || l.Resume != nil || len(l.Stack) != 1 || l.Stack[0].Resumable {
			t.Fatalf("defeat should fail the resume without requeueing: %+v", s)
		}
	})
}

func TestResidentWorkLedgerRestartAccounting(t *testing.T) {
	w, db, _ := setup(t)
	ctx := t.Context()
	program := &activities.Script{ID: "ledger-test", Title: "测试练级", Category: "练级", Code: [][]string{{"end"}}}
	w.Do(func() {
		if err := w.LoadAIActors(ctx, 1, 2); err != nil {
			t.Fatal(err)
		}
		for i, p := range w.aiActors.profiles[aiCompanionProfiles:] {
			l := &residentWorkLedger{NextID: 1}
			if i == 0 {
				// The restored detour supersedes an older pending attempt.
				l.Resume = &residentWorkResume{Key: "old"}
				l.NextID = 2
				key := "script:" + program.ID
				l.Entries = []residentWorkEntry{{ID: 1, Key: key, Tier: residentTierShort, Status: residentWorkPaused}}
				l.Stack = []residentWorkFrame{{Entry: 1, Key: key, At: w.now(), Resumable: true, Bid: residentBid{Goal: "script", Script: program.ID}}}
			} else {
				l.ResumeNext = []residentWorkResume{{Key: "waiting"}}
			}
			raw, err := json.Marshal(aiActorSave{Character: p.char, WorkLedger: l})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.PutKV(ctx, p.key, string(raw)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.LoadAIActors(ctx, 1, 2); err != nil {
			t.Fatal(err)
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.EnableResidentPacing()
		w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
	})
	check := func(pending, failed, queued, resumed uint64) {
		t.Helper()
		s := w.ResidentStatus(1).WorkLedger
		if s == nil || s.ResumeInherited != 2 || s.ResumePending != pending || s.ResumeFailed != failed || s.ResumeMisses.Superseded != min(failed, 1) || s.ResumeMisses.Superseded+s.ResumeMisses.Deadline != failed || s.ResumeQueued != queued || s.Resumed != resumed ||
			s.ResumeInherited+s.ResumeQueued != s.Resumed+s.ResumeFailed+s.ResumePending {
			t.Fatalf("unexpected resume accounting: %+v", s)
		}
	}
	check(2, 0, 0, 0)
	for range 2 {
		w.Do(func() {
			for i, p := range w.aiActors.profiles[aiCompanionProfiles:] {
				if w.placeAIActor(p, 31706, 15+i, 64) == nil {
					t.Fatal("resident did not return")
				}
				w.removeAIActor(p)
			}
		})
		check(2, 0, 0, 0)
	}
	w.Do(func() {
		for i, p := range w.aiActors.profiles[aiCompanionProfiles:] {
			e := w.placeAIActor(p, 31706, 15+i, 64)
			w.observeResidentWorkLedger(e)
			if i == 0 {
				w.startResidentScript(e, program)
			}
			w.observeResidentWorkLedger(e)
		}
	})
	check(1, 1, 1, 1)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles+1]
		p.resident.workLedger.Resume.Deadline = w.now()
		w.observeResidentWorkLedger(p.entity)
	})
	check(0, 2, 1, 1)
}

func TestResidentWorkResumeMissReasons(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "shadow")
		l := w.ensureResidentWorkLedger(e)
		l.Resume = &residentWorkResume{Key: "task-a"}
		l.ResumeNext = []residentWorkResume{{Key: "task-b"}}
		for _, key := range []string{"task-a", "task-b"} {
			w.blockResidentWork(e, key, residentBlockGold, "private", residentWorkNeed{Gold: 1})
		}
		if l.Resume != nil || len(l.ResumeNext) != 0 {
			t.Error("blocks did not settle resumes")
			return
		}
		l.Entries = append(l.Entries, residentWorkEntry{ID: 1001, Status: residentWorkDone})
		stale := residentWorkResume{Key: residentLedgerQuestKey + "missing", Bid: residentBid{Goal: "quest", Quest: "missing", Script: "removed"}, Deadline: now.Add(time.Minute)}
		expired := stale
		expired.Deadline = *now
		l.ResumeNext = []residentWorkResume{{Entry: 1001}, stale, expired}
		for len(l.ResumeNext) > 0 {
			w.promoteResidentWorkResume(e, l, *now)
		}
		l.Resume = &residentWorkResume{Key: "running"}
		l.ResumeNext = make([]residentWorkResume, residentLedgerStackDepth)
		w.queueResidentGapResume(e, l, residentWorkFrame{Key: "new", Resumable: true, At: *now}, *now, "")
		s := w.aiActors.workLedgerStats
		want := residentResumeMisses{Blocked: 2, Closed: 1, ActivityChanged: 1, Deadline: 1, QueueFull: 1}
		if s.ResumeFailed != 6 || s.ResumeMisses != want {
			t.Errorf("got %d %+v", s.ResumeFailed, s.ResumeMisses)
		}
		raw, err := json.Marshal(s)
		var status struct {
			Reasons map[string]uint64 `json:"resume_misses"`
		}
		if err != nil || json.Unmarshal(raw, &status) != nil || len(status.Reasons) != 8 || strings.Contains(string(raw), "private") {
			t.Errorf("invalid aggregate: %v %+v", err, status)
		}
		var total uint64
		for _, n := range status.Reasons {
			total += n
		}
		if total != s.ResumeFailed {
			t.Error("reason counts do not reconcile")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// Starting the same work after the original window is not a timely
// handback. Missing the window is not evidence of a failed attempt.
func TestResidentWorkLedgerResumeBoundary(t *testing.T) {
	for _, mode := range []string{"in-time", "exact", "late", "closed", "no-attempt", "evicted", "unbound"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				w.observeResidentWorkLedger(e)
				w.startResidentScript(e, program)
				w.observeResidentWorkLedger(e)
				r.returning = true
				w.finishResidentScript(e, "先处理补给或队伍活动", false)
				w.observeResidentWorkLedger(e)
				*now = now.Add(time.Minute)
				r.returning = false
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				res := l.Resume
				if res == nil || res.Entry == 0 {
					t.Fatal("missing original resume")
				}
				x := l.entry(res.Entry)
				x.Failures = 1
				*now = res.Deadline.Add(-time.Nanosecond)
				switch mode {
				case "exact", "no-attempt":
					*now = res.Deadline
				case "late":
					*now = res.Deadline.Add(time.Second)
				case "closed":
					x.Status = residentWorkDone
				case "evicted":
					for i, v := range l.Entries {
						if v.ID == res.Entry {
							l.Entries = append(l.Entries[:i], l.Entries[i+1:]...)
							break
						}
					}
				case "unbound":
					res.Entry = 0
				}
				if mode != "no-attempt" {
					w.startResidentScript(e, program)
				}
				w.observeResidentWorkLedger(e)
				w.observeResidentWorkLedger(e)
				s := w.aiActors.workLedgerStats
				if l.Resume != nil || s.ResumeQueued != 1 || s.Resumed+s.ResumeFailed != 1 {
					t.Fatal("lost or duplicated settlement")
				}
				switch mode {
				case "in-time", "evicted", "unbound":
					if s.Resumed != 1 {
						t.Error("lost valid resume")
					}
				case "closed":
					if s.ResumeMisses.Closed != 1 || s.Resumed != 0 {
						t.Error("credited a new run against a closed entry")
					}
				default:
					if s.ResumeMisses.Deadline != 1 || s.Resumed != 0 {
						t.Error("credited a late run")
					}
				}
				x = l.find(residentTierShort, "script:"+program.ID)
				if x == nil {
					t.Fatal("missing work")
				}
				if mode != "closed" && mode != "evicted" && x.Failures != 1 {
					t.Errorf("changed past failure count to %d", x.Failures)
				}
				if mode != "no-attempt" && x.Status != residentWorkActive {
					t.Error("fresh work not active")
				}
			})
		})
	}
}

func TestResidentWorkLedgerResumeQueueOrder(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "shadow")
		w.observeResidentWorkLedger(e)
		l := e.aiActor.resident.workLedger
		l.Resume = &residentWorkResume{Key: "A", Deadline: *now}
		l.ResumeNext = []residentWorkResume{{Key: "B"}}
		e.char.Gold = 100
		l.Blocked = []residentWorkBlock{{Key: "C", Reason: residentBlockGold, NeedGold: 50, At: *now, RetryAfter: now.Add(time.Minute), Filler: &residentWorkFiller{Frame: residentWorkFrame{Entry: 901, Key: "C", At: *now, Resumable: true}}}}
		w.observeResidentWorkLedger(e)
		if l.Resume == nil || l.Resume.Key != "B" || len(l.ResumeNext) != 1 || l.ResumeNext[0].Key != "C" || w.aiActors.workLedgerStats.ResumeMisses.Deadline != 1 {
			t.Fatal("a fresh fill overtook the waiting resume")
		}
	})
}

func TestResidentWorkLedgerReviewSeparatesExpiryFromFailure(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		failures     int
		penalize     bool
	}{
		{"untried", residentWorkWaiting, 0, false},
		{"interrupted", residentWorkPaused, 1, false},
		{"completed", residentWorkDone, 0, false},
		{"failed", residentWorkDrop, residentLedgerFailLimit, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			checked := false
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				w.observeResidentWorkLedger(e)
				l := e.aiActor.resident.workLedger
				l.WishChanged = *now
				id := l.Wishes[len(l.Wishes)-1].ID // The heaviest wish absorbs rounding.
				before := l.wishWeight(id)
				key := "script:" + program.ID
				x := l.add(residentWorkEntry{Tier: residentTierShort, Key: key, Wishes: []string{id}, Status: tc.status, Touched: now.Add(-residentLedgerStaleAfter), Failures: tc.failures}, &w.aiActors.workLedgerStats)
				if tc.penalize {
					x.Drop = "连续失败 5 次"
				}
				w.reviewResidentWorkLedger(e, l, *now, "")
				x = l.find(residentTierShort, key)
				want := residentWorkDropped
				if tc.status == residentWorkDone {
					want = residentWorkDone
				}
				if x == nil || x.Status != want || x.Failures != tc.failures {
					t.Errorf("reviewed entry: %+v", x)
				}
				if got := l.wishWeight(id); tc.penalize && got >= before || !tc.penalize && got != before {
					t.Errorf("weight %d -> %d, penalize=%v", before, got, tc.penalize)
				}
				w.startResidentScript(e, program)
				w.observeResidentWorkLedger(e)
				if x = l.find(residentTierShort, key); x == nil || x.Status != residentWorkActive {
					t.Errorf("fresh attempt: %+v", x)
				}
				checked = true
			})
			if !checked {
				t.Fatal("review did not finish")
			}
		})
	}
}

func TestResidentWorkLedgerResumeReturnBoundary(t *testing.T) {
	for _, expired := range []bool{true, false} {
		name := "接回超时"
		if !expired {
			name = "再次打断"
		}
		t.Run(name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				w.RecordAIHistory = true
				r := e.aiActor.resident
				w.observeResidentWorkLedger(e)
				w.startResidentScript(e, program)
				w.observeResidentWorkLedger(e)
				r.returning = true
				w.finishResidentScript(e, "先处理补给或队伍活动", false)
				w.observeResidentWorkLedger(e)
				*now = now.Add(time.Minute)
				r.returning = false
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				if l.Resume == nil || l.Resume.Tries != 1 {
					t.Fatal("expected first dispatch")
				}
				*now = l.Resume.Deadline
				if !expired {
					*now = now.Add(-time.Second)
				}
				r.returning = true
				w.observeResidentWorkLedger(e)
				*now = now.Add(time.Minute)
				r.returning = false
				w.observeResidentWorkLedger(e)
				s := w.aiActors.workLedgerStats
				if s.ResumeFailed != 1 || s.Resumed != 0 {
					t.Fatal("incorrect settlement")
				}
				if expired {
					if s.ResumeMisses.Deadline != 1 || s.ResumeRequeued != 0 || l.Resume != nil || s.ResumeQueued != 1 {
						t.Fatalf("renewed expired attempt: %+v requeued %d", s.ResumeMisses, s.ResumeRequeued)
					}
				} else if s.ResumeMisses.Interrupted != 1 || s.ResumeRequeued != 1 || l.Resume == nil || s.ResumeQueued != 2 {
					t.Fatal("lost eligible retry")
				}
				count := 0
				for _, h := range e.aiActor.history {
					if h.Kind == "台账" && strings.Contains(h.Text, name) && strings.Contains(h.Text, "已派发 1 次") {
						count++
					}
				}
				if count != 1 {
					t.Errorf("got %d receipts", count)
				}
			})
		})
	}
}
