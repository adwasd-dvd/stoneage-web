package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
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
		if s.ResumeFailed != 1 || s.ResumeApplied != 0 {
			t.Fatalf("an unresumed detour counts as failed: %+v", s)
		}
		if x := r.workLedger.find(residentTierShort, "script:"+program.ID); x.Status != residentWorkWaiting || x.Failures != 1 {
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
		next, lesson := w.reincarnateResidentWorkLedger(e, newResidentDisposition("other"), "other")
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
		if next, lesson := w.reincarnateResidentWorkLedger(e, newResidentDisposition("other"), "other"); next == nil || lesson != "" ||
			len(next.Wishes) != 2 || next.Wishes[0].Weight != 70 {
			t.Fatalf("off mode hands the ledger over unchanged and unreviewed: %+v %q", next, lesson)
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

// Codex review of #663: a rebirth while the switch is off keeps the ledger;
// the save carries it, and turning the switch on again picks it up.
func TestResidentWorkLedgerSurvivesARebirthWhileOff(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, program := ledgerResident(t, w, "on")
		p := e.aiActor
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		w.observeResidentWorkLedger(e)
		w.finishResidentScript(e, "先处理补给或队伍活动", false)
		before := p.resident.workLedger.clone()
		if before == nil || len(before.Entries) == 0 {
			t.Fatal("the ledger has lines before the rebirth")
		}
		w.EnableResidentWorkLedger("off")
		p.resident.livelihood = &residentLivelihood{Generation: 1, Started: w.now().Add(-time.Hour),
			Reincarnate: &residentReincarnation{Cause: "测试"}}
		if !w.replaceResidentCareer(e, 0) {
			t.Fatal("the rebirth failed")
		}
		raw, err := w.db.GetKV(t.Context(), p.key)
		if err != nil || raw == "" {
			t.Fatalf("no successor save: %v", err)
		}
		var saved aiActorSave
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			t.Fatal(err)
		}
		if saved.WorkLedger == nil || saved.WorkLedger.wishMix() != before.wishMix() || len(saved.WorkLedger.Entries) != len(before.Entries) {
			t.Fatalf("the successor save keeps the ledger unchanged: %+v", saved.WorkLedger)
		}
		for _, event := range p.history {
			if event.Kind == "台账" && strings.Contains(event.Text, "上一世") {
				t.Fatal("no review while off")
			}
		}
		if p.resident.workLedger == nil || p.resident.workLedger.wishMix() != before.wishMix() {
			t.Fatal("the live successor keeps the ledger too")
		}
		// On again: the same ledger is used, not a new one.
		w.EnableResidentWorkLedger("on")
		e = w.placeAIActor(p, fishingVillage, 91, 90)
		w.observeResidentWorkLedger(e)
		w.observeResidentWorkLedger(e)
		if l := p.resident.workLedger; l == nil || l.wishMix() != before.wishMix() || l.NextID < before.NextID {
			t.Fatalf("turning the switch on again continues the kept ledger: %+v", l)
		}
	})
}
