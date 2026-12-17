package world

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestMarefiaKnowledge(t *testing.T) {
	library := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if library == "" {
		t.Skip("set script library")
	}
	w, _, game := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 3000, 92, 96)
		prepareSharedAssistResident(w, e)
		e.char.Level = 90
		if _, err := w.LoadAIResidentScripts(library); err != nil {
			t.Error(err)
			return
		}
		pet := w.petFromEnemy(game.Battle.Enemies[1479])
		pet.Owner, pet.TempNo, pet.HP = e.char.ID, 401, 100
		e.pets.Pets[1] = pet
		for _, tc := range []struct {
			id    string
			level int
			other string
		}{{katanSceneryID, 15, "3400"}, {"s2-2716f66b1dc2", 25, "5577 或 5578"}, {"s2-8dcb8360e7ed", 65, ""}} {
			d := w.importedAssistRoutes[tc.id]
			pet.Level, pet.LimitLevel = tc.level, tc.level
			task := &playerAssistTask{start: proto.AssistTaskControl{ID: tc.id}, training: &playerAssistTraining{destination: d}}
			e.assistTask = task
			k := w.currentQuestKnowledge(e)
			if k == nil || k.SceneryLevel != tc.level || k.SceneryFloor != d.floor || w.assistHelpPlan(e, task).QuestKnowledge.summary() != k.Next {
				t.Errorf("missing context %s %+v", tc.id, k)
				return
			}
			if tc.other != "" {
				if k.Phase != "other-map" || !strings.Contains(k.Next, tc.other) {
					t.Errorf("generation %+v", k)
				}
				run := &residentScriptRun{entryID: tc.id, residentScriptFrame: residentScriptFrame{script: &activities.Script{ID: tc.id, Code: [][]string{{"button"}}}}}
				plan, ok := w.interpreterPlan(e, run)
				if !ok || plan.QuestKnowledge == nil || !strings.HasPrefix(plan.QuestKnowledge.Next, "请先核对通关员") || !strings.Contains(plan.QuestKnowledge.Next, tc.other) {
					t.Error("lost interpreter guidance")
				}
				pet.HP = 0
				if got := w.currentQuestKnowledge(e); got.Phase != "unavailable" || strings.Contains(got.Next, tc.other) {
					t.Error("dead pet sent to alternate floor")
				}
				pet.HP, pet.CommissionID = 100, 1
				if got := w.currentQuestKnowledge(e); got.Phase != "unavailable" || strings.Contains(got.Next, tc.other) {
					t.Error("commissioned pet sent to alternate floor")
				}
				pet.CommissionID = 0
				pet.TempNo = 718
				if got := w.currentQuestKnowledge(e); got.Phase != "travel" || !strings.Contains(got.Next, "一代") {
					t.Errorf("first generation %+v", got)
				}
				pet.TempNo = 401
			} else {
				if k.Phase != "travel" || !strings.Contains(k.Next, "二代") {
					t.Errorf("shared map %+v", k)
				}
				old := w.assistHelpPlan(e, task)
				for i := data.EquipSlots; i < data.ItemSlots-1; i++ {
					e.inv[i] = w.newItem(game.Items[1612])
				}
				k = w.currentQuestKnowledge(e)
				if k.Phase != "bag" || !strings.Contains(k.Next, "还差 2") || old.matches(w.assistHelpPlan(e, task)) {
					t.Errorf("stale bag %+v", k)
				}
			}
			other := *pet
			other.LimitLevel += 5
			pet.HP = 0
			for _, slot := range []int{0, 2} {
				e.pets.Pets[slot] = &other
				if got := w.currentQuestKnowledge(e); got.Phase != "unavailable" {
					t.Errorf("slot %d changed advice %+v", slot, got)
				}
				e.pets.Pets[slot] = nil
			}
			pet.HP = 100
			if tc.level == 65 {
				oldFloor := e.floor
				e.floor = d.floor
				var objects []*entity
				for range 81 {
					objects = append(objects, w.putGround(e.floor, e.x, e.y, "gold", "", 0, &ground{}))
				}
				if got := w.currentQuestKnowledge(e); got.Phase != "crowded" || got.NeedFree != 3 || !strings.Contains(got.Next, "还差 2") || strings.Contains(got.Next, "放在面前") {
					t.Errorf("crowded %+v", got)
				}
				before := w.assistHelpPlan(e, task)
				e.inv[data.EquipSlots] = nil
				if before.matches(w.assistHelpPlan(e, task)) {
					t.Error("stale crowd and bag guidance")
				}
				for _, o := range objects {
					w.removeGround(o)
				}
				e.floor = oldFloor
			}
			pet.Owner++
			if w.currentQuestKnowledge(e).Phase != "prepare" {
				t.Error("other owner")
			}
			pet.Owner--
			pet.LimitLevel++
			if w.currentQuestKnowledge(e).Phase != "raised" {
				t.Error("already raised")
			}
			task.start.ID = "unrelated"
			if w.assistQuestKnowledge(e, task) != nil {
				t.Error("leaked route")
			}
			e.assistTask = nil
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestMarefiaPlayerHelp(t *testing.T) {
	library := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if library == "" {
		t.Skip("set script library")
	}
	const key = "s2-2716f66b1dc2"
	for _, choice := range []string{"keep", "check", "stale", "npc"} {
		t.Run(choice, func(t *testing.T) {
			w, db, g := setup(t)
			var floor, x, y int
			w.Do(func() {
				if _, err := w.LoadAIResidentScripts(library); err != nil {
					t.Error(err)
					return
				}
				p := w.importedAssistRoutes[key].program
				floor, x, y = p.Floor, p.Anchor[0], p.Anchor[1]
			})
			if floor == 0 {
				t.Fatal("no entry")
			}
			c := newChar(t, db, "mmhelp", floor, x, y)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			var m scriptHelpModel
			w.Do(func() {
				e := w.players[id]
				e.char.Level = 90
				pet := w.petFromEnemy(g.Battle.Enemies[1479])
				pet.Owner, pet.TempNo, pet.Level, pet.LimitLevel, pet.HP = e.char.ID, 401, 25, 25, 100
				e.pets.Pets[1] = pet
				m = useTestScriptHelp(w, t.Context())
			})
			w.AssistCatalog(id)
			cat, ok := find[*proto.AssistCatalog](cl.take())
			if !ok {
				t.Fatal("catalog")
			}
			shown := false
			for _, entry := range cat.Scripts {
				if entry.ID == key && strings.Contains(entry.Purpose, "二代 MM") && strings.Contains(entry.Purpose, "5578") {
					shown = true
				}
			}
			if !shown {
				t.Fatal("missing player guidance")
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "start"})
			var task *playerAssistTask
			var pause string
			w.Do(func() {
				e := w.players[id]
				task = e.assistTask
				if task == nil {
					return
				}
				reason := assistReasonPath
				if choice == "npc" {
					reason = assistReasonNPC
				}
				w.pausePlayerAssistTaskFor(e, reason, "synthetic")
				pause = task.help.pauseID
			})
			if pause == "" {
				t.Fatal("no pause")
			}
			w.AssistHelp(id, proto.AssistHelp{PauseID: pause})
			facts := nextScriptHelpFacts(t, m)
			if facts.QuestKnowledge == nil || facts.QuestKnowledge.Phase != "other-map" || facts.Checkpoint.Script != key {
				t.Fatalf("facts %+v", facts)
			}
			raw, _ := json.Marshal(facts)
			t.Logf("scenery facts %s", raw)
			reply := choice
			if choice == "npc" {
				reply = "check"
				if !strings.HasPrefix(facts.QuestKnowledge.Next, "请先核对通关员") {
					t.Error("lost NPC condition")
				}
			}
			if choice == "stale" {
				w.Do(func() { w.players[id].pets.Pets[1].TempNo = 718 })
				reply = "check"
			}
			m.reply <- `{"goal":"` + reply + `"}`
			waitActorCondition(t, w, func() bool { return task.help.request == nil })
			w.Do(func() {
				if w.players[id].assistTask != task || task.state != "paused" {
					t.Error("advanced")
				}
			})
			for _, ev := range cl.take() {
				if status, ok := ev.(*proto.AssistHelpStatus); ok && status.State != "pending" {
					if choice == "stale" && status.State == "stale" && !strings.Contains(status.Detail, "5578") {
						return
					}
					if choice == "npc" && !strings.HasPrefix(status.Detail, "请先核对通关员") {
						t.Error("lost NPC receipt")
					}
					if choice != "stale" && strings.Contains(status.Detail, "5578") && status.PreviewID == "" {
						return
					}
				}
			}
			t.Fatal("missing or stale hint")
		})
	}
}
