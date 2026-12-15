package world

import (
	"sa/server/internal/activities"
	"testing"
)

func TestResidentVersionHandoffNeedsTravelObjective(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		c := p.resident.circuit
		e := w.placeAIActor(p, c.villageFloor, c.counter.x, c.counter.y)
		e.char.Level = 42
		e.char.HP, e.char.MP = w.maxHPMP(e)
		at := activities.Point{e.x, e.y}
		route := &activities.Script{ID: "handoff", Title: "水城到巴克", Category: "任务", Folder: "版本任务 › 3.0", Purpose: "仅带路，从水城出发。"}
		if !w.residentScriptReady(e, route) {
			t.Error("resident not ready for handoff control")
			return
		}
		w.aiActors.scriptStarts = make(map[int][]residentScriptEntry)
		w.aiActors.scriptStarts[e.floor] = []residentScriptEntry{{program: route, anchor: at, trial: true}}
		if best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); best != nil {
			t.Error("handoff selected without a goal")
			return
		}
		route.Purpose = "完成任务并领取奖励"
		if best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); best != route {
			t.Error("ordinary quest was hidden")
			return
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world recovered panic during script selection")
	}
}
