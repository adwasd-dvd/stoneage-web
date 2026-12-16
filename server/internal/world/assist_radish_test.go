package world

import (
	"crypto/sha256"
	"fmt"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestEdenRadish(t *testing.T) {
	for _, ai := range []bool{false, true} {
		for _, at := range [][2]int{{146, 144}, {134, 93}, {184, 108}, {186, 58}} {
			t.Run(fmt.Sprintf("%v-%v", ai, at), func(t *testing.T) {
				w, db, g := setup(t)
				c := newChar(t, db, "radish", 7000, at[0], at[1])
				if !ai {
					w.Enter(c, &fakeClient{})
				}
				w.Do(func() {
					e := w.players[int(c.ID)]
					if ai {
						if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Error(err)
							return
						}
						w.EnableAIResidentExpeditions()
						e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 7000, at[0], at[1])
					}
					for _, n := range w.floors[7000] {
						if n.npc != nil && ((n.x == 171 && n.y == 72) || (n.x == 176 && n.y == 73)) {
							t.Logf("%v %v %x", n.npc.Function, n.npc.Args, sha256.Sum256([]byte(n.npc.Arg)))
						}
					}
					w.Rules.EncounterRate = 0
					e.char.Level = 95
					e.char.HP, e.char.MP = w.maxHPMP(e)
					gold := e.char.Gold
					cmd := proto.AssistTaskControl{ID: radishID}
					if task, _ := w.startAssistTask(e, cmd); task != nil {
						t.Error("started without quest")
						return
					}
					e.setEventNow(71)
					e.setEventDone(81)
					e.setEventNow(82)
					e.setEventNow(83)
					if at[0] == 184 {
						w.addItem(e.inv, w.newItem(g.Items[gardenerShovel]))
					}
					clock, now := w.now, w.now()
					defer func() { w.now = clock }()
					w.now = func() time.Time { return now }
					if ai {
						w.chooseResidentIntent(e)
						bid := residentSelectedBid(e.aiActor.resident.intent)
						if bid.Quest != radishID || !w.runResidentScoredAction(e, bid) {
							t.Errorf("bid %+v gap %s", bid, w.radishGap(e))
							return
						}
					} else if task, result := w.startAssistTask(e, cmd); task == nil {
						t.Errorf("start %+v", result)
						return
					}
					task := e.assistTask
					for i := 0; i < 500 && task.state == "running"; i++ {
						now = now.Add(time.Second)
						e.stepTokens = 2
						w.advanceAssistTask(e, task)
						if ai {
							w.stepResidentSharedAssist(e)
						}
					}
					if task.state != "done" || w.countItem(e, gardenerShovel) != 1 || w.countItem(e, 19702)+w.countItem(e, 19703) != 1 || e.char.Gold != gold || e.window != nil {
						t.Errorf("at %d,%d result %+v shovel %d", e.x, e.y, task.result(), w.countItem(e, gardenerShovel))
						return
					}
					if again, _ := w.startAssistTask(e, cmd); again != nil {
						t.Error("started twice")
					}
				})
				if w.Panics() != 0 {
					t.Error("world panic")
				}
			})
		}
	}
}
