package world

import (
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestImportedQuestGuide(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 91, 90)
		e.char.Level = 100
		w.aiActors.workLedger = residentLedgerOn
		r := e.aiActor.resident
		l := &residentWorkLedger{Life: e.char.ID}
		r.workLedger = l
		for _, tc := range []struct{ id, title, guide string }{
			{"assa-b56fcaf57f55", "四大2竖琴", "genou-cave"},
			{"assa-132526efad8a", "渔村-玄黄", ""},
			{"assa-32f1609ed750", "漆黑洞窟转生", darkChainID},
			{"assa-114cadd8aeaf", "四大3琉璃接任务", "ruri-cave"},
			{"assa-d0e242f3bb75", "四大5深红接任务", "shinku-cave"},
			{"assa-77ca1d09d63c", "四大7碧青接任务", "hekisei-cave"},
			{"assa-3143e36e1501", "四大8碧青1", "hekisei-cave"},
			{"assa-935237e0480d", "四大9碧青2", "hekisei-cave"},
			{"assa-85a1b7ef8982", "渔村-碧青", ""},
		} {
			id, guide := tc.id, tc.guide
			p := w.aiActors.scripts[id]
			if p == nil || p.Title != tc.title {
				t.Errorf("expected %s %s", id, tc.title)
				continue
			}
			want := w.questKnowledgeFor(e, guide)
			if guide != "" && want == nil {
				t.Errorf("missing guide %s", guide)
				continue
			}
			run := w.newResidentScriptRun(e, p, time.Hour)
			r.script = run
			l.current = w.residentCurrentWork(e)
			if l.current.Bid.Script != id || !reflect.DeepEqual(w.actorObservation(e).QuestKnowledge, want) {
				t.Errorf("ledger %s", id)
			}
			r.script = nil
			if w.actorObservation(e).QuestKnowledge != nil {
				t.Errorf("stale ledger %s", id)
			}
			l.current = residentWorkItem{}

			r.script = run
			if run.activityID != "" || !reflect.DeepEqual(w.actorObservation(e).QuestKnowledge, want) {
				t.Errorf("observation %s %q", id, run.activityID)
			}
			found := false
			for pc := range p.Code {
				run.pc = pc
				plan, ok := w.interpreterPlan(e, run)
				if !ok {
					continue
				}
				found = true
				if !reflect.DeepEqual(plan.QuestKnowledge, want) {
					t.Errorf("help %s", id)
				}
				if guide != "" {
					e.char.Level++
					fresh, ok := w.interpreterPlan(e, run)
					e.char.Level--
					if !ok || plan.matches(fresh) {
						t.Errorf("stale help %s", id)
					}
				}
				break
			}
			if !found {
				t.Errorf("no supported instruction %s", id)
			}
			r.script = nil
		}
	})
}

// The active frame may belong to a called script. Its title, dialogue and
// arguments are private, and a guide cannot authorize a reply to the NPC.
func TestImportedQuestGuideModelInput(t *testing.T) {
	w, _, _ := setup(t)
	var m scriptHelpModel
	w.Do(func() {
		p, e, _ := sharedAssistResidentFixture(t, w)
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.adaptiveTraining = true
		w.EnableResidentLedgerModel()
		p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
		m = useTestScriptHelp(w, t.Context())
		child := &activities.Script{ID: "helper", Title: "private", Code: [][]string{{"button", "private"}, {"end"}}}
		run := w.newResidentScriptRun(e, &activities.Script{ID: "assa-32f1609ed750", Code: [][]string{{"call", "helper"}}}, time.Hour)
		run.script = child
		p.resident.script = run
		for range residentScriptRetries {
			w.retryResidentScript(e, "private", "")
		}
	})
	facts := nextScriptHelpFacts(t, m)
	w.Do(func() {
		if w.aiActors.scriptHelp.Resident.Guide != (scriptGuideUsage{scriptHelpUsage: scriptHelpUsage{Requested: 1}}) || w.aiActors.scriptHelp.Player.Guide != (scriptGuideUsage{}) {
			t.Errorf("unexpected guide accounting %+v", w.aiActors.scriptHelp)
		}
	})
	m.reply <- "keep"
	if facts.QuestKnowledge == nil || facts.QuestKnowledge.Dark == nil || facts.Checkpoint.Script != "helper" || !slices.Equal(facts.Options, []string{"keep", "check"}) {
		t.Errorf("unexpected child diagnosis %+v", facts)
	}
}

func TestQuestGuideProgressAccounting(t *testing.T) {
	var stats ScriptHelpStats
	for _, k := range []*questKnowledge{nil, {}, {PastExchange: true}} {
		q := &assistHelpRequest{stats: &stats}
		q.plan.QuestKnowledge = k
		q.plan.Options = []string{"retry"}
		q.recordRequest()
		q.recordModelRetry()
		q.recordChoice("retry")
		q.recordExecution()
		s := assistHelpState{progress: q}
		s.advance()
		s.advance()
	}
	if stats.Requested != 3 || stats.Advanced != 3 || stats.Guide != (scriptGuideUsage{scriptHelpUsage: scriptHelpUsage{Requested: 2, RetryOffered: 2, ModelRetry: 2, Retry: 2, Executed: 2, Advanced: 2, RetryExecuted: 2, RetryAdvanced: 2}, ExchangeRequested: 1, ExchangeAdvanced: 1}) {
		t.Fatalf("unexpected totals %+v", stats)
	}
}

func TestImportedQuestGuideCampaign(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("requires catalog")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Fatal(err)
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 92, 90)
		e.char.Level = 100
		e.inv = &inventory{}
		for _, id := range []string{"assa-f638344a8797", "assa-1c76024fa10f", "assa-07330a6304a9", "assa-fb7fb4b839f0"} {
			p := w.aiActors.scripts[id]
			if p == nil {
				t.Fatal(id)
			}
			run := w.newResidentScriptRun(e, p, time.Hour)
			plan, ok := w.interpreterPlan(e, run)
			if !ok || plan.Failure != assistReasonAction || plan.QuestKnowledge == nil || !slices.Equal(plan.Options, []string{"keep", "check"}) {
				t.Errorf("native %s: %+v", id, plan)
			}
		}
		e.setEventDone(4)
		e.setEventNow(39)
		for _, parent := range []string{"assa-2a151398db0c", "assa-16f84ffaed51"} {
			for _, child := range []struct{ id, guide string }{
				{"assa-1c76024fa10f", "genou-cave"},
				{"assa-07330a6304a9", "ruri-cave"},
				{"assa-fb7fb4b839f0", "shinku-cave"},
				{"assa-b56fcaf57f55", "genou-cave"},
			} {
				root := w.aiActors.scripts[parent]
				if root == nil {
					t.Fatal(parent)
				}
				run := w.newResidentScriptRun(e, root, time.Hour)
				e.aiActor.resident.script = run
				enter := func(id string) {
					run.pc = slices.IndexFunc(run.script.Code, func(line []string) bool { return slices.Equal(line, []string{"run", id}) })
					if run.pc < 0 || w.executeResidentScriptLine(e, run, "run", run.script.Code[run.pc][1:]) || run.script.ID != id {
						t.Fatal("missing child", parent, id)
					}
				}
				enter(child.id)
				want := w.questKnowledgeFor(e, child.guide)
				if !reflect.DeepEqual(w.actorObservation(e).QuestKnowledge, want) {
					t.Error("wrong active cave", child.id)
				}
				if child.id == "assa-b56fcaf57f55" {
					enter("assa-132526efad8a")
					if run.questGuideID() != child.guide || !run.leaveFrame() {
						t.Error("lost harp guide during transport")
					}
				} else if plan, ok := w.interpreterPlan(e, run); !ok || plan.Failure != assistReasonAction || !reflect.DeepEqual(plan.QuestKnowledge, want) {
					t.Errorf("native child %s %+v", child.id, plan)
				}
				if !run.leaveFrame() || run.questGuideID() != caveCampaignID {
					t.Error("child guide leaked")
				}
			}
		}
		for _, p := range caveCampaignPlans[:3] {
			e.setEventDone(p.Event)
		}
		for _, id := range []string{"assa-2a151398db0c", "assa-16f84ffaed51"} {
			p := w.aiActors.scripts[id]
			if p == nil {
				t.Fatal(id)
			}
			run := w.newResidentScriptRun(e, p, time.Hour)
			e.aiActor.resident.script = run
			run.pc = slices.IndexFunc(p.Code, func(line []string) bool { return slices.Equal(line, []string{"run", "assa-77ca1d09d63c"}) })
			if run.pc < 0 || w.executeResidentScriptLine(e, run, "run", p.Code[run.pc][1:]) || run.script.ID != "assa-77ca1d09d63c" {
				t.Fatal("missing child", id)
			}
			k := w.actorObservation(e).QuestKnowledge
			if k == nil || k.Caves == nil || !slices.Equal(k.Caves.Remaining, []string{caveCampaignPlans[3].Title}) || len(k.Caves.Feathers) != 2 {
				t.Errorf("wrong remaining caves %s %+v", id, k)
			}
			found := false
			for pc := range run.script.Code {
				run.pc = pc
				if plan, ok := w.interpreterPlan(e, run); ok {
					found = true
					if !reflect.DeepEqual(plan.QuestKnowledge, k) {
						t.Error("child guide", id)
					}
					break
				}
			}
			if !found {
				t.Error("no child diagnosis", id)
			}
		}
	})
}

func TestScriptHelpNativeActivity(t *testing.T) {
	for _, choice := range []string{"keep", "check", "retry"} {
		t.Run(choice, func(t *testing.T) { testNativeActivityReply(t, choice, false) })
		if choice != "retry" {
			t.Run(choice+"-stale", func(t *testing.T) { testNativeActivityReply(t, choice, true) })
		}
	}
}

func testNativeActivityReply(t *testing.T, choice string, stale bool) {
	w, _, _ := setup(t)
	var m scriptHelpModel
	var e *entity
	var run *residentScriptRun
	w.Do(func() {
		p, actor, _ := sharedAssistResidentFixture(t, w)
		e = actor
		e.char.Level = 1
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.adaptiveTraining = true
		w.EnableResidentLedgerModel()
		p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
		m = useTestScriptHelp(w, t.Context())
		run = w.newResidentScriptRun(e, &activities.Script{ID: "rite", Code: [][]string{{"activity", "adult-rite"}}}, time.Hour)
		p.resident.script = run
		for range residentScriptRetries {
			w.executeResidentScriptLine(e, run, "activity", []string{"adult-rite"})
		}
	})
	facts := nextScriptHelpFacts(t, m)
	if facts.QuestKnowledge == nil || facts.Failure != assistReasonAction || !slices.Equal(facts.Options, []string{"keep", "check"}) {
		t.Fatal("missing diagnosis")
	}
	m.reply <- `{"goal":"` + choice + `"}`
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	w.Do(func() {
		want := scriptHelpUsage{Requested: 1}
		if choice == "keep" {
			want.ModelKeep = 1
		} else if choice == "check" {
			want.ModelCheck = 1
		}
		if got := w.aiActors.scriptHelp.Resident.Guide.scriptHelpUsage; got != want {
			t.Errorf("before recheck %+v, want %+v", got, want)
		}
		if stale {
			e.setEventNow(4) // The rite moved to the collection phase before revalidation.
		}
		w.stepResidentScript(e)
		stats := w.aiActors.scriptHelp
		if !stale {
			want.Keep, want.Check = want.ModelKeep, want.ModelCheck
		}
		choices := interpreterChoiceCounts{
			Requested: 1, ModelKeep: want.ModelKeep, ModelCheck: want.ModelCheck,
			Keep: want.Keep, Check: want.Check,
		}
		if stats.Resident.Guide.scriptHelpUsage != want || stats.Choices.Activity != choices ||
			stats.Resident.Valid != want.Keep+want.Check || stats.Resident.Selected != 0 ||
			stats.Resident.Executed != 0 || stats.Resident.Advanced != 0 || stats.Resident.Handback != 1 || run.pc != 0 {
			t.Errorf("activity %+v", stats)
		}
		if stale || choice != "check" {
			return
		}
		if !slices.ContainsFunc(e.aiActor.history, func(h aiActorMilestone) bool {
			return h.Kind == "脚本求助回执" && h.Text == facts.QuestKnowledge.summary()
		}) {
			t.Error("missing receipt")
		}
	})
}

func TestScriptHelpNativeActivityScope(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, e, _ := sharedAssistResidentFixture(t, w)
		makeRun := func(id string) *residentScriptRun {
			return w.newResidentScriptRun(e, &activities.Script{ID: "guide-scope", Code: [][]string{{"activity", id}}}, time.Hour)
		}
		if _, ok := w.interpreterPlan(e, makeRun("unknown")); ok {
			t.Error("accepted unguided activity")
		}
		mismatch := makeRun("adult-rite")
		mismatch.activityID = "genou-cave"
		if _, ok := w.interpreterPlan(e, mismatch); ok {
			t.Error("accepted mismatched guide")
		}
		run := makeRun("adult-rite")
		before, ok := w.interpreterPlan(e, run)
		if !ok {
			t.Fatal("expected guided activity")
		}
		e.char.Level++
		if after, ok := w.interpreterPlan(e, run); !ok || before.matches(after) {
			t.Error("stale guide accepted")
		}
		e.setEventDone(4)
		if _, ok := w.interpreterPlan(e, run); ok {
			t.Error("completed rite should not request help")
		}
	})
}
