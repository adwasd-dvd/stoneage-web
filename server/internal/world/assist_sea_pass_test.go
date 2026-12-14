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

func TestSeaPassShared(t *testing.T) {
	for _, mode := range []string{"player", "resident", "changed", "reserve", "invalid", "wall", "db"} {
		t.Run(mode, func(t *testing.T) {
			w, _, id, _, now := gapPlayer(t, "pass")
			var account int64
			gate := findNPC(t, w, "WarpMan", "wpm_40_12_18")
			w.Do(func() {
				e := w.players[id]
				account = e.char.AccountID
				resident := mode == "resident" || mode == "reserve"
				if resident {
					_, e, _ = sharedAssistResidentFixture(t, w)
					w.now = func() time.Time { return *now }
				}
				w.placeOnFloor(e, 40, 2, 9, 0)
				e.char.Gold = 5000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				p := seaPassFixture()
				w.loadSeaPass(p)
				d := w.importedAssistRoutes[p.ID]
				if d.program != p {
					t.Errorf("not compiled: %x", experienceSourceVersion(p))
					return
				}
				changed := seaPassFixture()
				changed.Code[28][1] = "否"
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
					original := w.game.Floors[31501]
					clone := *original
					if mode == "invalid" {
						clone.W = 32
					} else {
						clone.Tiles = slices.Clone(original.Tiles)
						clone.Objs = slices.Clone(original.Objs)
						i := clone.W*2 + 32
						clone.Tiles[i] = 0
						clone.Objs[i] = 0
					}
					w.game.Floors[31501] = &clone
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
				if w.seaPassGate(e, &other) {
					t.Error("accepted other gate")
				}
				if w.seaPassGate(e, gate) {
					t.Error("gate too far")
				}
				gold := e.char.Gold
				var pause assistTaskReason
				for range 100 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
					if e.floor == 31501 && (task.state != "done" || w.assistTaskCheckpoint(e, task) != nil) {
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
					if w.canPaySeaPass(e) {
						t.Error("repeated fare allowed")
					}
					e.char.Gold -= 300
				}
				w.npcWindowReply(e.id, gate.id, seqWarpMan, BtnYes, "")
				if e.floor != 31501 || e.x != 32 || e.y != 2 || gold-e.char.Gold != 300 || task.state != "done" {
					t.Errorf("end %d %d %d cost %d state %s %s", e.floor, e.x, e.y, gold-e.char.Gold, task.state, task.detail)
				}
			})
			if mode == "player" {
				saved := make(chan struct{})
				w.Do(func() { w.saves <- func() { close(saved) } })
				<-saved
				row, err := w.db.GetCharacter(t.Context(), account, int64(id))
				if err != nil || row.Gold != 4700 || row.Floor != 31501 || row.X != 32 || row.Y != 2 {
					t.Errorf("paid arrival not saved together: %v", err)
				}
			}
			if w.Panics() != 0 {
				t.Error("recovered panic")
			}
		})
	}
}
