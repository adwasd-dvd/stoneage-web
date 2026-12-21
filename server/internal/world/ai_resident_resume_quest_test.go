package world

import (
	"encoding/json"
	"sa/server/internal/activities"
	"strings"
	"testing"
	"time"
)

func TestResidentResumeQuestProof(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	for _, tc := range []struct {
		name                      string
		tracked, completed, model uint64
	}{
		{"event", 1, 1, 0}, {"floor", 1, 1, 0}, {"end-only", 1, 0, 0}, {"paused", 1, 0, 0},
		{"already-done", 0, 0, 0}, {"replaced", 1, 0, 0}, {"rebirth", 1, 0, 0}, {"walk", 0, 0, 0},
		{"model", 1, 1, 1}, {"unrelated-model", 1, 1, 0}, {"wrong-script", 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, p := ledgerResident(t, w, "on")
				if err := w.EnableResidentBBS(); err != nil {
					t.Fatal(err)
				}
				w.observeResidentWorkLedger(e)
				r := e.aiActor.resident
				l := r.workLedger
				id := "adult-rite"
				if tc.name == "floor" {
					id = "hero-island-entry"
				}
				p.Code = [][]string{{"activity", id}}
				w.startResidentScript(e, p)
				if tc.name == "already-done" {
					e.setEventDone(4)
				}
				if tc.name == "walk" {
					r.script.activityID = ""
					r.script.travelQuest = id
				}
				res := &residentWorkResume{Key: "quest:" + id, Bid: residentBid{Goal: "quest", Quest: id}, Deadline: now.Add(time.Minute)}
				if tc.name == "model" || tc.name == "unrelated-model" || tc.name == "wrong-script" {
					pinned := p
					if tc.name == "wrong-script" {
						pinned = &activities.Script{ID: "different"}
						w.aiActors.scripts[pinned.ID] = pinned
					}
					w.aiActors.activityScripts = map[string]*activities.Script{id: pinned}
					res.Bid.Script = pinned.ID
					res.modelHunt = &residentEarnGoal{}
					res.fareEvidence = ledgerFareEvidence{peer: true, ownGap: true}
					if tc.name != "unrelated-model" {
						bid := res.Bid
						bid.fundedDispatch = res
						r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}}
					}
				}
				l.Resume = res
				w.observeResidentWorkLedger(e)
				w.observeResidentWorkLedger(e)
				if l.clone().questProof.run != nil || w.aiActors.workLedgerStats.Resumed != 1 {
					t.Error("snapshot leaked a run or handback was not counted once")
				}
				if got := w.aiActors.workLedgerStats.Model.OwnFareGap.Resumed; got != tc.model {
					t.Errorf("own fare gap handbacks %d, want %d", got, tc.model)
				}
				if got := w.aiActors.workLedgerStats.Model.PeerFare.Resumed; got != tc.model {
					t.Errorf("peer fare handbacks %d, want %d", got, tc.model)
				}
				if len(w.aiActors.bbs.fareWitnesses) != 0 {
					t.Fatal("published before completion")
				}
				switch tc.name {
				case "floor":
					e.floor = 500
				case "end-only":
				default:
					e.setEventDone(4)
				}
				if tc.name == "rebirth" {
					e.char.Trans++
				}
				if tc.name == "replaced" {
					copyRun := *r.script
					r.script = &copyRun
					w.observeResidentWorkLedger(e)
				}
				run := r.script
				w.finishResidentScript(e, "测试结束", tc.name != "paused")
				w.settleResumeQuest(e, l, run, true)
				if got := w.aiActors.workLedgerStats.Model.OwnFareGap.Completed; got != tc.model {
					t.Errorf("own fare gap completions %d, want %d", got, tc.model)
				}
				if got := w.aiActors.workLedgerStats.Model.PeerFare.Completed; got != tc.model {
					t.Errorf("peer fare completions %d, want %d", got, tc.model)
				}
				if len(w.aiActors.bbs.fareWitnesses) != int(tc.model) {
					t.Error("unverified or missing witness")
				}
				want := residentResumeQuestStats{Tracked: tc.tracked, Completed: tc.completed, ModelForageTracked: tc.model, ModelForageCompleted: tc.model}
				if got := w.aiActors.workLedgerStats.ResumeQuests; got != want || l.questProof.run != nil {
					t.Errorf("got %+v, want %+v, pending=%v", got, want, l.questProof.run != nil)
				}
			})
		})
	}
}

func TestResidentPeerFarePlanning(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		actors, now := bbsResidents(t, w, 3, true)
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		a, b, c := actors[0], actors[1], actors[2]
		prog := &residentHeroIslandEntryScript
		const quest = "hero-island-entry"
		w.aiActors.scripts = map[string]*activities.Script{prog.ID: prog}
		w.aiActors.activityScripts = map[string]*activities.Script{quest: prog}
		bbs := w.aiActors.bbs
		for _, e := range []*entity{a, a, b, c} {
			bbs.rememberFareCompletion(e.aiActor.key, quest, prog, *now)
		}
		bbs.rememberFareCompletion(a.aiActor.key, "other", prog, *now)
		bbs.rememberFareCompletion("future", quest, prog, now.Add(time.Hour))
		bbs.rememberFareCompletion("expired", quest, prog, now.Add(-residentBBSFresh))
		goal := residentEarnGoal{Target: b.char.Gold + 99}
		q := &residentLedgerPlanRequest{options: []string{"keep", "action/forage//"}, hunt: &ledgerHuntQuote{key: "bound", quest: quest, fare: goal}}
		g := residentLedgerGoldFact{Need: goal.Target, Shortfall: 99, Work: "bound"}
		f := &residentLedgerPlanningFacts{GoldGaps: []residentLedgerGoldFact{g, g}}
		f.GoldGaps[1].Work = "unrelated"
		f.GoldGaps[1].LastHuntGap = 20
		check := func(want int) {
			t.Helper()
			w.finalizeLedgerGoldFacts(b, q, f)
			raw, _ := json.Marshal(f)
			if f.GoldGaps[0].PeerCompletions != want || f.GoldGaps[1].PeerCompletions != 0 || strings.Contains(string(raw), a.aiActor.key) || strings.Contains(string(raw), "otherResidentsCompleted") != (want > 0) {
				t.Errorf("want %d peer completions, facts %s", want, raw)
			}
		}
		check(2)
		if q.fareEvidence.ownGap {
			t.Fatal("borrowed a shortfall from another task")
		}
		f.GoldGaps[0].LastHuntGap = 15
		check(2)
		if !q.fareEvidence.ownGap {
			t.Fatal("missed a previous shortfall different from today's gap")
		}
		q.options = q.options[:1]
		check(0)
		if q.fareEvidence != (ledgerFareEvidence{}) {
			t.Fatal("kept fare credit without a forage option")
		}
		q.options = append(q.options, "action/forage//")
		copyProgram := *prog
		w.aiActors.activityScripts[quest], w.aiActors.scripts[prog.ID] = &copyProgram, &copyProgram
		check(0)
		w.aiActors.activityScripts[quest], w.aiActors.scripts[prog.ID] = prog, prog
		w.aiActors.bbs = nil
		check(0)
		w.aiActors.bbs = bbs
		*now = now.Add(7 * time.Hour)
		check(0)
	})
}

func TestResidentPeerFareReload(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	var a, b *entity
	var now *time.Time
	const quest = "hero-island-entry"
	prog := &residentHeroIslandEntryScript
	w.Do(func() {
		actors, clock := bbsResidents(t, w, 2, true)
		a, b, now = actors[0], actors[1], clock
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		w.aiActors.scripts = map[string]*activities.Script{prog.ID: prog}
		w.aiActors.activityScripts = map[string]*activities.Script{quest: prog}
		w.aiActors.bbs.rememberFareCompletion(a.aiActor.key, quest, prog, *now)
		event := &ResidentBBSEvent{Kind: fareCompletionEvent, Target: residentLedgerQuestTitle(quest), Fare: &residentFareReport{Quest: quest, Revision: residentSupplyRevision(prog)}}
		if !w.postResidentBBSEvent(a, "chat", event) || w.postResidentBBSEvent(a, "chat", event) {
			t.Fatal("publication or throttle")
		}
		if w.peerFareCompletions(b, quest) != 1 {
			t.Fatal("counted both memory and post")
		}
	})
	flushSaves(w)
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		bbs := w.aiActors.bbs
		if len(bbs.fareWitnesses) != 0 || len(bbs.posts) != 1 {
			t.Fatal("expected clean reload from one persisted post")
		}
		p := bbs.posts[0]
		if p.AuthorName != "匿名居民" || p.Event == nil || p.Event.Fare == nil || p.Scored || w.peerFareCompletions(a, quest) != 0 || w.peerFareCompletions(b, quest) != 1 {
			t.Fatal("missing independent report or identity leak")
		}
		old := *prog
		old.Code = [][]string{{"end"}}
		w.aiActors.activityScripts[quest], w.aiActors.scripts[prog.ID] = &old, &old
		if w.peerFareCompletions(b, quest) != 0 {
			t.Fatal("old revision counted")
		}
		w.aiActors.activityScripts[quest], w.aiActors.scripts[prog.ID] = prog, prog
		bbs.conflictedIDs = map[int]bool{p.ID: true}
		if w.peerFareCompletions(b, quest) != 0 {
			t.Fatal("conflicting receipt")
		}
		bbs.conflictedIDs = nil
		*now = now.Add(residentBBSFresh)
		if w.peerFareCompletions(b, quest) != 0 {
			t.Fatal("expired post counted")
		}
	})
}
