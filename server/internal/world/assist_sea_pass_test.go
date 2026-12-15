package world

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func seaPassFixture() *activities.Script {
	p := &activities.Script{ID: seaPassID, Category: "任务", Floor: 40, Anchor: activities.Point{2, 9}, Entries: []activities.ScriptEntry{{Floor: 40, Anchor: activities.Point{2, 9}}}}
	p.Code = [][]string{{"set", "走路步伐", "1"}, {"waitmap", "40", "5", "+1"}, {"label", "通往南岛海底关卡对话"}}
	for _, a := range []activities.Point{{2, 9}, {3, 9}, {4, 9}, {5, 9}, {6, 9}, {6, 10}, {6, 11}, {6, 12}, {6, 13}, {7, 13}, {8, 13}, {9, 13}, {10, 13}, {11, 13}, {11, 14}, {11, 15}, {11, 16}, {11, 17}, {11, 18}} {
		p.Code = append(p.Code, []string{"walkpos", itoa(a[0]), itoa(a[1])})
	}
	p.Code = append(p.Code, [][]string{{"ifpos", "11", "18", "+2"}, {"goto", "-5"}, {"w", "11", "18", "C"}, {}, {"waitdlg", "?", "0", "5", "-3"}, {"delay", "500"}, {"button", "确定"}, {"delay", "1500"}, {"waitmap", "31501", "5", "15", "-6"}, {"label", "end"}, {"end"}, {"label", ".err."}, {}}...)
	return p
}

func jiluPassFixture() *activities.Script {
	p := &activities.Script{ID: jiluPassID, Category: "任务", Floor: 40, Anchor: activities.Point{11, 17}, Entries: []activities.ScriptEntry{{Floor: 40, Anchor: activities.Point{11, 17}}}}
	p.Code = [][]string{{"set", "走路步伐", "1"}, {"waitmap", "40", "5", "+1"}}
	for _, a := range []activities.Point{{11, 17}, {11, 16}, {11, 15}, {11, 14}, {11, 13}, {12, 13}, {13, 13}, {14, 13}, {15, 13}, {15, 12}, {15, 11}, {15, 10}, {15, 9}, {15, 8}, {15, 7}, {15, 6}, {15, 5}, {15, 4}, {14, 4}, {13, 4}, {13, 3}, {13, 2}} {
		p.Code = append(p.Code, []string{"walkpos", itoa(a[0]), itoa(a[1])})
	}
	p.Code = append(p.Code, [][]string{{"ifpos", "13", "2", "+2"}, {"goto", "-3"}, {"w", "13", "2", "北"}, {}, {"waitdlg", "?", "0", "5", "-3"}, {"delay", "100"}, {"button", "确定"}, {"delay", "500"}, {"waitmap", "31301", "15", "-6"}, {"end"}, {}, {"label", ".err."}, {}}...)
	return p
}

func northPassFixture() *activities.Script {
	p := &activities.Script{ID: northPassID, Category: "任务", Floor: 40, Anchor: activities.Point{10, 18}, Entries: []activities.ScriptEntry{{Floor: 40, Anchor: activities.Point{10, 18}}}}
	p.Code = [][]string{{"set", "走路步伐", "1"}, {"waitmap", "40", "5", "+1"}}
	for _, a := range []activities.Point{{10, 18}, {10, 17}, {10, 16}, {10, 15}, {10, 14}, {9, 14}, {8, 14}, {7, 14}, {6, 14}, {6, 13}, {6, 12}, {6, 11}, {6, 10}, {6, 9}, {6, 8}, {6, 7}, {5, 7}, {4, 7}, {3, 7}, {3, 8}, {2, 8}} {
		p.Code = append(p.Code, []string{"walkpos", itoa(a[0]), itoa(a[1])})
	}
	p.Code = append(p.Code, [][]string{{"ifpos", "2", "8", "+2"}, {"goto", "-3"}, {"w", "2", "8", "G"}, {}, {"waitdlg", "?", "0", "5", "-3"}, {"delay", "100"}, {"button", "确定"}, {"delay", "500"}, {"waitmap", "31401", "15", "-6"}, {"end"}, {}, {"label", ".err."}, {}}...)
	return p
}

func TestSeaPassShared(t *testing.T) {
	t.Run("north", func(t *testing.T) { testSeaPass(t, northPassFixture, "wpm_40_1_8", 31401, 92, 27) })
	t.Run("south", func(t *testing.T) { testSeaPass(t, seaPassFixture, "wpm_40_12_18", 31501, 32, 2) })
	t.Run("jilu", func(t *testing.T) { testSeaPass(t, jiluPassFixture, "wpm_40_13_1", 31301, 10, 104) })
}
func testSeaPass(t *testing.T, fixture func() *activities.Script, gateName string, floor, x, y int) {
	for _, mode := range []string{"player", "resident", "changed", "reserve", "invalid", "wall", "db"} {
		t.Run(mode, func(t *testing.T) {
			w, _, id, _, now := gapPlayer(t, "pass")
			var account int64
			gate := findNPC(t, w, "WarpMan", gateName)
			w.Do(func() {
				e := w.players[id]
				account = e.char.AccountID
				resident := mode == "resident" || mode == "reserve"
				if resident {
					_, e, _ = sharedAssistResidentFixture(t, w)
					w.now = func() time.Time { return *now }
				}
				w.placeOnFloor(e, 40, fixture().Anchor[0], fixture().Anchor[1], 0)
				e.char.Gold = 5000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				p := fixture()
				w.loadImportedAssistRoutes([]*activities.Script{seaPassFixture(), jiluPassFixture(), northPassFixture()})
				p = w.importedAssistRoutes[p.ID].program
				if p == nil || !w.residentSharedAssistProgram(p) {
					t.Error("missing shared route")
					return
				}
				d := w.importedAssistRoutes[p.ID]
				changed := fixture()
				for _, step := range changed.Code {
					if len(step) > 1 && step[0] == "button" {
						step[1] = "否"
					}
				}
				w.loadSeaPass(changed)
				if w.importedAssistRoutes[p.ID].program != p {
					t.Error("accepted changed source")
				}
				if resident {
					w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
					w.EnableAIResidentExpeditions()
					e.char.Gold = w.residentCashReserve(e) + 299
					if w.residentScriptTripReady(e, p) {
						t.Error("short on reserve")
					}
					e.char.Gold++
					if value, _, objective := w.residentTransportOpportunity(e, p, w.residentDecisionState(e)); !residentScriptIsTransport(p) || value != 0 || objective != "" {
						t.Error("paid route offered without a follow-up")
					}
					if p.ID == seaPassID {
						r := e.aiActor.resident
						deadline := w.now().Add(12 * time.Minute)
						key := seaPasses[seaPassID].tollKey()
						r.nativeRouteFees = map[string]time.Time{seaPassID: deadline}
						if w.canPaySeaPass(e, p.ID) || w.residentScriptTripReady(e, p) || !w.canPaySeaPass(e, jiluPassID) {
							t.Error("legacy south cooldown lost or leaked to Jilu")
						}
						for _, later := range []string{key, seaPassID} {
							r.nativeRouteFees[key], r.nativeRouteFees[seaPassID] = w.now(), w.now()
							r.nativeRouteFees[later] = deadline
							if w.canPaySeaPass(e, p.ID) {
								t.Errorf("ignored later deadline %s", later)
							}
						}
						*now = deadline
						if !w.canPaySeaPass(e, p.ID) {
							t.Error("still blocked at deadline")
						}
					}
					if p.ID == northPassID {
						key := residentTrainingTollKey(gate)
						if key != "gate:40:1:8" {
							t.Errorf("wrong north toll %q", key)
							return
						}
						w.rememberResidentRouteFee(e, key)
						if w.canPaySeaPass(e, p.ID) || !w.canPaySeaPass(e, seaPassID) || !w.canPaySeaPass(e, jiluPassID) {
							t.Error("north fare missing or leaked to other gates")
						}
						delete(e.aiActor.resident.nativeRouteFees, key)
					}
					if p.ID == jiluPassID {
						r := e.aiActor.resident
						for _, key := range []string{residentTrainingTollKey(gate), "giiru-sea"} {
							if key == "" {
								t.Error("missing training gate")
								return
							}
							w.rememberResidentRouteFee(e, key)
							if w.canPaySeaPass(e, p.ID) {
								t.Errorf("ignored training payment %s", key)
							}
							delete(r.nativeRouteFees, key)
						}
					}
					w.assignResidentScript(e, p.ID)
				} else {
					if entry := w.playerTrainingEntry(e, d); entry.GoldBudget != 300 || entry.Category != "交通" {
						t.Error("missing quote")
					}
					for _, cmd := range []proto.AssistTaskControl{{ID: p.ID, StartAnyway: true}, {ID: p.ID, ConfirmGold: true, GoldLimit: 299}} {
						if task, _ := w.startAssistTask(e, cmd); task != nil {
							t.Error("missing consent")
							return
						}
					}
					w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID, ConfirmGold: true, GoldLimit: 300})
				}
				task := e.assistTask
				if task == nil {
					t.Error("not started")
					return
				}
				if mode == "reserve" {
					e.char.Gold--
				}
				if mode == "db" {
					e.char.ID = -1
				}
				if mode == "invalid" || mode == "wall" {
					game := *w.game
					game.Floors = maps.Clone(w.game.Floors)
					w.game = &game
					original := w.game.Floors[floor]
					clone := *original
					if mode == "invalid" {
						clone.W = x
					} else {
						clone.Tiles = slices.Clone(original.Tiles)
						clone.Objs = slices.Clone(original.Objs)
						i := clone.W*y + x
						clone.Tiles[i] = 0
						clone.Objs[i] = 0
					}
					w.game.Floors[floor] = &clone
				}
				if mode == "changed" {
					original := gate.npc
					clone := *original
					clone.Arg = strings.Replace(clone.Arg, "MONEY:300", "MONEY:301", 1)
					gate.npc = &clone
					defer func() { gate.npc = original }()
				}
				other := *gate
				other.x, other.y = e.x+1, e.y
				if w.seaPassGate(e, &other, p.ID) {
					t.Error("accepted other gate")
				}
				if w.seaPassGate(e, gate, p.ID) {
					t.Error("gate too far")
				}
				gold := e.char.Gold
				var pause assistTaskReason
				for range 100 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
					if e.floor == floor && (task.state != "done" || w.assistTaskCheckpoint(e, task) != nil) {
						t.Error("paid crossing left a resumable checkpoint")
						return
					}
					if task.state == "paused" {
						pause = task.reason
					}
					if resident {
						w.stepResidentSharedAssist(e)
					}
					if pause != "" {
						break
					}
				}
				if mode == "db" || mode == "wall" || mode == "invalid" || mode == "changed" || mode == "reserve" {
					want := assistReasonNPC
					if resident {
						want = assistReasonBudget
					}
					if e.floor != 40 || e.char.Gold != gold || pause != want {
						t.Errorf("unsafe payment or no pause %d %d %s", e.floor, e.char.Gold, task.state)
					}
					return
				}
				if resident {
					e.char.Gold += 300
					if p.ID == seaPassID {
						fees := e.aiActor.resident.nativeRouteFees
						if !fees[seaPassID].After(w.now()) || !fees[seaPassID].Equal(fees[seaPasses[p.ID].tollKey()]) {
							t.Error("rollback loses paid fare")
						}
					}
					if w.canPaySeaPass(e, p.ID) {
						t.Error("repeated fare allowed")
					}
					if p.ID == jiluPassID {
						for _, key := range []string{residentTrainingTollKey(gate), "giiru-sea"} {
							if !w.now().Before(e.aiActor.resident.nativeRouteFees[key]) {
								t.Errorf("training route can charge again %s", key)
							}
						}
					}
					e.char.Gold -= 300
				}
				w.npcWindowReply(e.id, gate.id, seqWarpMan, BtnYes, "")
				if e.floor != floor || e.x != x || e.y != y || gold-e.char.Gold != 300 || task.state != "done" {
					t.Errorf("end %d %d %d cost %d state %s %s", e.floor, e.x, e.y, gold-e.char.Gold, task.state, task.detail)
				}
			})
			if mode == "player" {
				saved := make(chan struct{})
				w.Do(func() { w.saves <- func() { close(saved) } })
				<-saved
				row, err := w.db.GetCharacter(t.Context(), account, int64(id))
				if err != nil || row.Gold != 4700 || row.Floor != floor || row.X != x || row.Y != y {
					t.Errorf("paid arrival not saved together: %v", err)
				}
			}
			if w.Panics() != 0 {
				t.Error("recovered panic")
			}
		})
	}
}

func TestSeaPassOldFeeAtNPC(t *testing.T) {
	w, _, _, _, now := gapPlayer(t, "pass")
	gate := findNPC(t, w, "WarpMan", "wpm_40_12_18")
	w.Do(func() {
		_, e, _ := sharedAssistResidentFixture(t, w)
		w.now = func() time.Time { return *now }
		w.placeOnFloor(e, 40, 11, 18, 5)
		e.char.Gold = 5000
		if e.assistTask != nil {
			t.Error("expected plain NPC")
			return
		}
		r := e.aiActor.resident
		until := now.Add(time.Minute)
		r.nativeRouteFees = map[string]time.Time{seaPassID: until}
		cross := func() {
			w.warpmanOpen(e, gate)
			if e.window == nil || e.window.cost != 300 {
				t.Error("wrong fee")
				return
			}
			w.npcWindowReply(e.id, gate.id, seqWarpMan, BtnYes, "")
		}
		cross()
		if e.floor != 40 || e.char.Gold != 5000 || len(r.nativeRouteFees) != 1 {
			t.Error("old fee not honored")
		}
		*now = until
		cross()
		if e.floor != 31501 || e.char.Gold != 4700 {
			t.Errorf("not charged once %d %d", e.floor, e.char.Gold)
		}
		if !r.nativeRouteFees[seaPassID].Equal(now.Add(12*time.Minute)) || w.canPaySeaPass(e, seaPassID) {
			t.Error("NPC payment missed")
		}
	})
	if w.Panics() != 0 {
		t.Error("recovered panic")
	}
}
