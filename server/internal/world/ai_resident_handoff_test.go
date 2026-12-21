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
		route.Folder = "尼斯大陆任务 › 北岛任务 › 找里奥系列"
		route.Purpose = "从地图2000（61,58）出发。到地图100（117,640）后自行找里奥。仅带路，不自动交换。"
		if best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); best != nil {
			t.Error("walking to Leo was valued as a completed exchange")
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

func TestResidentSceneryHandoffHasArrival(t *testing.T) {
	route := &activities.Script{ID: mmSamugir, Category: "任务", Folder: "玛蕾菲雅 › 带MM看风景脚本", Purpose: "仅带路，到站后停止，手动对话或遇敌。"}
	if residentScriptIsTransport(route) {
		t.Fatal("lost resident scenery action")
	}
	route.ID = "ordinary-walk"
	if !residentScriptIsTransport(route) {
		t.Fatal("folder alone cannot supply an arrival action")
	}
}
