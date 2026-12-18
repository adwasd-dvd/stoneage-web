package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestMaterialGuide(t *testing.T) {
	w, _, g := setup(t)
	var brain AIActorBrain
	brain.LoadMaterialGuide(g)
	for _, id := range []int{2006, 2007, 2008, 2010, 2011, 2012, 1568, 1572, 11899, 1575} {
		s, ok := brain.materialGuide[id]
		if !ok {
			t.Errorf("missing material %d", id)
			continue
		}
		hits := brain.QueryGuide(s.Name + "在哪里打？")
		if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, s.Enemy) || !strings.Contains(hits[0].Excerpt, s.Name) {
			t.Errorf("%d: %+v", id, hits)
		}
	}
	t.Logf("verified %d item sources", len(brain.materialGuide))
	if _, ok := materialAt(g, 1568, arrivalTargets["s2-a242bb33ab36"]); ok {
		t.Error("sprout on flower tile")
	}
	if len(brain.materialAnswer("千年花和水青芽怎么获得")) > 0 {
		t.Error("ambiguous material")
	}
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "on")
		w.aiActors.brain = &brain
		w.Rules.DropRate = 1
		e.inv = &inventory{}
		s := brain.materialGuide[11899]
		if s.script != "s2-a242bb33ab36" {
			t.Fatal("wrong route on shared tile")
		}
		w.aiActors.scripts[s.script] = &activities.Script{ID: s.script, Category: "素材", Code: [][]string{{"end"}}}
		b := residentWorkBlock{Key: "script:ledger-test", Reason: residentBlockItem, NeedCount: 2, NeedItem: activities.ContractItem{ID: 11899}, RetryAfter: now.Add(time.Minute)}
		l := &residentWorkLedger{Blocked: []residentWorkBlock{b}}
		e.aiActor.resident.workLedger = l
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[11899])})
		facts := func() *materialReference {
			f, q := w.residentLedgerPlanFacts(e, l, &[13]residentBid{}, residentDecisionState{})
			if len(q) != 0 || len(f.Supply) != 1 {
				t.Fatal("reference created an executable option")
			}
			raw, err := json.Marshal(actorObservation{LedgerPlanFacts: f})
			if err != nil || f.Supply[0].Material != nil && !strings.Contains(string(raw), s.Enemy) {
				t.Error("missing model evidence")
			}
			return f.Supply[0].Material
		}
		if r := facts(); r == nil || r.Stored != 1 || r.Assigned != "" || r.RecentLocal {
			t.Fatalf("unearned claim: %+v", r)
		}
		l.Blocked[0].Filler = &residentWorkFiller{Until: now.Add(time.Minute), Bid: residentBid{Goal: "script", Script: s.script}}
		if r := facts(); r == nil || r.Assigned != s.script {
			t.Fatal("assigned route lost")
		}
		l.Blocked[0].Filler.Bid.Script = "s2-1407b3e16c6e"
		if r := facts(); r == nil || r.Assigned != "" {
			t.Fatal("same tile, wrong drop")
		}
		w.Rules.DropRate = 0
		if facts() != nil {
			t.Fatal("disabled drops")
		}
		w.Rules.DropRate = 1
		e.inv[data.EquipSlots] = &Item{ID: 11899, Pile: 2}
		if facts() != nil {
			t.Fatal("closed gap")
		}
	})
}
