package world

import (
	"os"
	"sa/server/internal/activities"
	"sa/server/internal/proto"
	"slices"
	"testing"
	"time"
)

func TestDreamNightMaze(t *testing.T) {
	for _, kind := range []string{"player", "resident"} {
		t.Run(kind, func(t *testing.T) {
			path := os.Getenv("STONEAGE_DREAM_TEST_LIBRARY")
			if path == "" {
				path = "../activities/imports/dream-night.json"
			}
			a, err := activities.LoadScripts(path)
			if err != nil {
				t.Fatal(err)
			}
			var p *activities.Script
			for _, r := range a {
				if r.ID == "s2-a92af8604141-maze874" {
					p = r
				}
			}
			if p == nil {
				t.Fatal("missing maze")
			}
			w, _, id, _, now := gapPlayer(t, "night-maze")
			var e *entity
			var gold int
			var bag string
			w.Do(func() {
				*now = time.Unix(saEra+2100, 0) // night portal
				w.Rules.EncounterRate = 0
				e = w.players[id]
				if kind == "resident" {
					e = contractTestResident(t, w, p.Floor, p.Anchor[0], p.Anchor[1])
					w.EnableAIResidentExpeditions()
					w.aiActors.adaptiveTraining = true
				}
				w.placeOnFloor(e, p.Floor, p.Anchor[0], p.Anchor[1], 0)
				e.char.Level = 100
				w.giveDrops(e, []int{2603}, nil)
				if !w.hasItem(e, 2603) {
					t.Error("missing light")
					return
				}
				gold = e.char.Gold
				bag = e.inv.String()
			})
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			if kind == "player" {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: p.ID})
			}
			w.Do(func() {
				if kind == "resident" {
					reply := w.assignResidentScript(e, p.ID)
					if e.aiActor.resident.sharedAssist == nil || e.aiActor.resident.script != nil {
						t.Errorf("expected shared assist: %s", reply)
						return
					}
				}
				run := e.assistTask
				if run == nil {
					t.Error("no task")
					return
				}
				var landings []activities.Point
				for i := 0; i < 400; i++ {
					if _, ok := w.game.WarpAt(e.floor, e.x, e.y); ok && e.floor == 42 {
						at := activities.Point{e.x, e.y}
						if len(landings) == 0 || landings[len(landings)-1] != at {
							landings = append(landings, at)
						}
					}
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if kind == "resident" {
						if e.aiActor.resident.sharedAssist == nil {
							break
						}
						w.tickPlayerAssistTasks()
						w.stepResidentSharedAssist(e)
					} else {
						if e.assistTask == nil {
							break
						}
						w.tickPlayerAssistTasks()
					}
					if e.assistTask != nil && e.assistTask.state == "paused" {
						t.Errorf("paused %v", e.assistTask.reason)
						break
					}
				}
				if run.state != "done" || e.assistTask != nil || (kind == "resident" && e.aiActor.resident.sharedAssist != nil) {
					t.Errorf("state=%s", run.state)
				}
				if e.char.Gold != gold || e.inv.String() != bag {
					t.Error("changed gold or inventory")
				}
				want := []activities.Point{{11, 8}, {61, 59}, {29, 10}, {45, 14}, {8, 25}, {61, 40}, {13, 40}, {13, 25}, {45, 59}, {36, 44}}
				if !slices.Equal(landings, want) {
					t.Errorf("maze landings %v", landings)
				}
				if e.floor != 42 || e.x != 33 || e.y != 42 || e.fight != nil {
					t.Error("wrong stop", run.detail)
				}
				for _, n := range w.floors[42] {
					if n.npc != nil && n.x == 33 && n.y == 41 && n.name == "卡卡金宝" {
						return
					}
				}
				t.Error("missing guard")
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
