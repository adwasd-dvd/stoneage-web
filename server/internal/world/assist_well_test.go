package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestWellRoute(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, role := range []string{"player", "resident", "tour", "supply", "prep", "meeting", "changed"} {
		t.Run(role, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "well", 1400, 74, 102)
			resident := role != "player" && role != "changed"
			client := &fakeClient{}
			if !resident {
				w.Enter(c, client)
			}
			w.Do(func() {
				e := w.players[int(c.ID)]
				if resident {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1400, 74, 102)
				}
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				d := w.importedAssistRoutes[wellRouteID]
				if d.program == nil || d.script.WildBattles != activities.RouteEscapeWild || !residentScriptIsTransport(d.program) || !w.residentSharedAssistProgram(d.program) {
					t.Error("missing shared walk")
					return
				}
				a, b := w.importedAssistRoutes[wellEntrance].program, w.importedAssistRoutes[wellInside].program
				if a == nil || b == nil {
					t.Error("original walks missing")
					return
				}
				changed := *a
				changed.Code = append([][]string{{"pause", "test"}}, a.Code...)
				if len(w.withWellRoute([]*activities.Script{&changed, b})) != 2 {
					t.Error("changed walk accepted")
				}
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				e.char.Level = 15
				e.char.Gold = 5000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				if role == "tour" {
					if w.addItem(e.inv, w.newItem(w.game.Items[2585])) < 0 {
						t.Error("no room for tour stone")
						return
					}
				}
				gold, free := e.char.Gold, w.freeBagSlots(e)
				if resident {
					if _, ok := w.residentScriptStart(e, d.program); !ok {
						t.Error("not a candidate")
						return
					}
					if msg := w.assignResidentScript(e, wellRouteID); e.assistTask == nil {
						t.Error(msg)
						return
					}
				} else {
					if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: wellRouteID}); task == nil {
						t.Errorf("start %+v", res)
						return
					}
				}
				task := e.assistTask
				if task == nil {
					t.Error("no shared task")
					return
				}
				if role == "changed" {
					for _, n := range w.floors[1400] {
						if n.npc != nil && n.x == 100 && n.y == 97 {
							old := n.npc
							changed := *old
							changed.Arg += "|DelItem:2575"
							n.npc = &changed
							defer func() { n.npc = old }()
						}
					}
				}
				sawLanding := false
				for i := 0; i < 3000 && task.state == "running"; i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = 2
					w.advanceAssistTask(e, task)
					if resident {
						if task.state == "done" {
							r := e.aiActor.resident
							switch role {
							case "supply":
								r.afterSupply = &residentActivityReturn{}
							case "prep":
								r.prepTrip = &residentPrepTrip{}
							case "meeting":
								r.brudeHelpTarget = 1
							}
						}
						w.stepResidentSharedAssist(e)
					}
					if e.floor == 10402 && e.x == 25 && e.y == 19 {
						sawLanding = true
					}
				}
				if e.char.Gold != gold || w.freeBagSlots(e) != free || e.window != nil {
					t.Error("unexpected spending or dialogue")
				}
				if role == "changed" {
					if e.floor != 1400 || task.state != "paused" || task.reason != assistReasonNPC {
						t.Errorf("unsafe gate %+v", task.result())
					}
				} else if !sawLanding || task.state != "done" || e.floor != 10408 || e.x != 28 || e.y != 25 {
					t.Errorf("landing %v at %d %d,%d %+v", sawLanding, e.floor, e.x, e.y, task.result())
				}
				if resident && role != "resident" {
					r := e.aiActor.resident
					if e.assistTask != nil || r.sharedAssist != nil || role == "tour" && !w.hasItem(e, 2585) || role == "supply" && r.afterSupply == nil || role == "prep" && r.prepTrip == nil || role == "meeting" && r.brudeHelpTarget != 1 {
						t.Errorf("took over pending work: %s", role)
					}
				}
				if role == "resident" && !t.Failed() {
					if e.assistTask == nil || e.assistTask.start.ID != wellReturnID {
						t.Error("no return from counter")
						return
					}
					checkWellExit(t, w, e, &now)
				}
			})
			if role == "player" && !t.Failed() {
				id := int(c.ID)
				n := findNPC(t, w, "ItemShop", "ss_10408_28_24")
				client.take()
				w.Talk(id, n.id)
				menu, ok := find[*proto.ShopWindow](client.take())
				if !ok || menu.Mode != "menu" {
					t.Fatal("merchant menu")
				}
				w.NpcWindowReply(id, n.id, menu.Seq, 0, "1")
				goods, ok := find[*proto.ShopWindow](client.take())
				if !ok || len(goods.Items) != 25 || goods.Items[24].Name != "怪物草" || goods.Items[24].Price != 2520 {
					t.Fatal("missing last herb")
				}
				w.NpcWindowReply(id, n.id, goods.Seq, 0, "25|1")
				client.take()
				w.Talk(id, n.id)
				menu, ok = find[*proto.ShopWindow](client.take())
				if !ok || menu.Mode != "menu" {
					t.Fatal("return to merchant menu")
				}
				w.NpcWindowReply(id, n.id, menu.Seq, 0, "2")
				sell, ok := find[*proto.ShopWindow](client.take())
				if !ok || sell.Mode != "sell" || len(sell.Items) != 1 || !sell.Items[0].Sealed {
					t.Fatal("the weapons-only merchant must not buy the herb")
				}
				<-w.Leave(id, client)
				if !w.Flush(8 * time.Second) {
					t.Fatal("shop save")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, &fakeClient{})
				w.Do(func() {
					e := w.players[id]
					if e.floor != 10408 || e.char.Gold != 2480 || w.countItem(e, 11957) != 1 || e.assistTask != nil {
						t.Error("missing purchase after login")
						return
					}
					if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: wellReturnID}); task == nil {
						t.Error(res)
						return
					}
					now := w.now()
					w.now = func() time.Time { return now }
					checkWellExit(t, w, e, &now)
				})
			}
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

func checkWellExit(t *testing.T, w *World, e *entity, now *time.Time) {
	t.Helper()
	gold, free := e.char.Gold, w.freeBagSlots(e)
	task := e.assistTask
	landing := false
	for i := 0; i < 600 && task.state == "running"; i++ {
		*now = now.Add(200 * time.Millisecond)
		e.stepTokens = 2
		w.advanceAssistTask(e, task)
		if isResident(e) {
			w.stepResidentSharedAssist(e)
		}
		if e.floor == 1400 && e.x == 79 && e.y == 70 {
			landing = true
		}
	}
	if task.state != "done" || !landing || e.floor != 1400 || e.x != 79 || e.y != 73 || e.char.Gold != gold || w.freeBagSlots(e) != free || e.window != nil {
		t.Errorf("return %d %d %d landing=%v %s %s", e.floor, e.x, e.y, landing, task.state, task.detail)
	}
}
