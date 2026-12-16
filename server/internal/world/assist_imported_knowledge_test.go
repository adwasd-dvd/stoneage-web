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
		if w.aiActors.scriptHelp.Resident.Guide != (scriptGuideUsage{Requested: 1}) || w.aiActors.scriptHelp.Player.Guide != (scriptGuideUsage{}) {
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
		q.recordRequest()
		s := assistHelpState{progress: q}
		s.advance()
		s.advance()
	}
	if stats.Requested != 3 || stats.Advanced != 3 || stats.Guide != (scriptGuideUsage{Requested: 2, Advanced: 2, ExchangeRequested: 1, ExchangeAdvanced: 1}) {
		t.Fatalf("unexpected totals %+v", stats)
	}
}
