package world

import (
	"os"
	"reflect"
	"testing"
	"time"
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
		for id, guide := range map[string]string{
			"assa-32f1609ed750": darkChainID,
			"assa-114cadd8aeaf": "ruri-cave",
			"assa-d0e242f3bb75": "shinku-cave",
			"assa-77ca1d09d63c": "hekisei-cave",
			"assa-3143e36e1501": "hekisei-cave",
			"assa-935237e0480d": "hekisei-cave",
			"assa-85a1b7ef8982": "",
		} {
			p := w.aiActors.scripts[id]
			if p == nil {
				t.Errorf("missing %s", id)
				continue
			}
			want := w.questKnowledgeFor(e, guide)
			if guide != "" && want == nil {
				t.Errorf("missing guide %s", guide)
				continue
			}
			l.current.Bid.Script = id
			if !reflect.DeepEqual(w.actorObservation(e).QuestKnowledge, want) {
				t.Errorf("ledger %s", id)
			}
			l.current = residentWorkItem{}
			run := w.newResidentScriptRun(e, p, time.Hour)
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
