package world

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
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
					gardener := w.residentActivityNPC(activities.Route{Floor: 7000, Action: "exchange", Mobile: true, NPC: "add80/eden1/zoo2/event83_2a"})
					if gardener == nil {
						t.Error("missing gardener")
						return
					}
					// Another player can move the gardener while we walk.
					gardener.evWarp = map[int]int{134: 1, 184: 2, 146: 3, 186: 4}[at[0]]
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
					if !ai {
						cp := w.assistTaskCheckpoint(e, task)
						if cp == nil || cp.Step == 3 {
							t.Error("missing initial checkpoint")
							return
						}
						w.finishPlayerAssistTask(e, "stopped", "simulate logout")
						w.presentLoginCheckpoint(e, cp)
						if e.assistOffer != nil {
							t.Error("late login checkpoint offered after stop")
							return
						}
						e.assistOffer, e.assistCheckpointStored = cp, true
						task, _ = w.startAssistTask(e, cmd)
						if task == nil || task.radishPicked || e.assistOffer != nil || e.assistCheckpointStored {
							t.Error("fresh start retained old checkpoint")
							return
						}
					}
					resumed := false
					for i := 0; i < 500 && task.state == "running"; i++ {
						now = now.Add(time.Second)
						if i == 2 {
							w.exWarpNpc(gardener, gardener.npc.Arg)
						}
						e.stepTokens = 2
						w.advanceAssistTask(e, task)
						if ai {
							w.stepResidentSharedAssist(e)
						} else if !resumed && task.radishPicked {
							cp := w.assistTaskCheckpoint(e, task)
							if cp == nil || cp.Step != 3 {
								t.Error("return checkpoint missing")
								return
							}
							w.finishPlayerAssistTask(e, "stopped", "test reconnect")
							e.assistOffer = cp
							if normal, _ := w.startAssistTask(e, cmd); normal != nil || e.assistOffer != cp {
								t.Error("ordinary start borrowed return checkpoint")
								return
							}
							w.resumeAssistCheckpoint(e)
							task = e.assistTask
							if task == nil || !task.radishPicked {
								t.Error("did not resume return")
								return
							}
							resumed = true
						}
					}
					if !ai && !resumed {
						t.Error("return not exercised")
					}
					if max(abs(e.x-gardener.x), abs(e.y-gardener.y)) > 1 || gardener.x != at[0] || task.state != "done" || w.countItem(e, gardenerShovel) != 1 || w.countItem(e, 19702)+w.countItem(e, 19703) != 1 || e.char.Gold != gold || e.window != nil {
						t.Errorf("at %d,%d result %+v shovel %d", e.x, e.y, task.result(), w.countItem(e, gardenerShovel))
						return
					}
					if e.assistOffer != nil {
						t.Error("return checkpoint still offered")
					}
					if ai {
						for _, id := range []int{gardenerShovel, 19702, 19703} {
							if !w.residentProtectedItem(g.Items[id]) || !residentReservesQuestItem(e, id) {
								t.Errorf("unprotected item %d", id)
							}
						}
						for slot, item := range e.inv {
							if item != nil && radishQuestItem(item.ID) && w.residentJunk(e, slot) != nil {
								t.Errorf("would discard %d", item.ID)
							}
						}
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

func TestEdenRadishLateLogout(t *testing.T) {
	w, db, _ := setup(t)
	for i, program := range []string{radishID, "s2-d7e9a1734fec"} {
		id := 9100 + i
		cp := &scriptCheckpoint{Program: program, Step: 2, Assist: &assistTaskResume{Command: proto.AssistTaskControl{ID: program}}}
		done := make(chan struct{})
		w.Do(func() {
			w.storeAssistCheckpoint(id, cp)
			// Model an immediate logout with neither a running task nor a delivered offer.
			w.keepAssistCheckpoint(&entity{id: id, supersededLoginProgram: radishID})
			w.saves <- func() { close(done) }
		})
		<-done
		raw, err := db.GetKV(t.Context(), assistCheckpointKey(id))
		if err != nil || (raw == "") != (program == radishID) {
			t.Errorf("program %s stored=%t error=%v", program, raw != "", err)
		}
	}
}

func TestEdenRadishPreparation(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "guide", 7000, 146, 144)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.setEventNow(71)
		e.setEventDone(81)
		e.setEventNow(82)
		e.setEventNow(83)
		for _, tc := range []struct {
			ids  []int
			want string
		}{
			{[]int{19704, 19713, 2414}, "多根"}, {[]int{19704, 19713, 2414, 19717}, "多根"}, {[]int{19715, 12093, 19703}, "不要再次"}, {[]int{19703, 19703}, "多根"},
			{[]int{19703, 12093, 12093}, "整批扣除"}, {nil, "12093"}, {[]int{19702}, "移出背包再挖"}, {[]int{19703, 12093}, "材料已齐"},
			{[]int{19704, 19701, 2414}, "丢弃即消失"}, {[]int{19711, 12090, 2414}, "先别"}, {[]int{19704}, "贝壳"},
			{[]int{19704, 2414}, "啦啦"}, {[]int{19711, 2414}, "项圈"}, {[]int{19711, 2414, 19716}, "啦啦"},
			{[]int{19713, 2414}, "黑色的服"}, {[]int{19713, 2414, 19717}, "啦啦"}, {[]int{19714, 19701}, "已备好"},
		} {
			for i := range e.inv {
				e.inv[i] = nil
			}
			for i, id := range tc.ids {
				e.inv[i+data.EquipSlots] = w.newItem(g.Items[id])
			}
			gate := proto.AssistScript{ID: sigWalk}
			w.describeSig(e, &gate)
			for _, s := range []string{gate.Purpose, w.radishEntry(e).Purpose} {
				if !strings.Contains(s, tc.want) {
					t.Errorf("%v: missing %q in %q", tc.ids, tc.want, s)
				}
			}
			for _, id := range tc.ids {
				if !w.hasItem(e, id) {
					t.Errorf("consumed %d", id)
				}
			}
		}
		back := proto.AssistScript{ID: sigReturn}
		w.describeSig(e, &back)
		if !strings.Contains(back.Purpose, "留一格背包，关闭自动逃跑") {
			t.Error(back.Purpose)
		}
		for i := range e.inv {
			e.inv[i] = nil
		}
		e.inv[data.EquipSlots] = w.newItem(g.Items[19703])
		e.inv[data.EquipSlots+1] = w.newItem(g.Items[12093])
		e.inv[data.EquipSlots+1].Pile = 2
		if s := w.sigPreparation(e); !strings.Contains(s, "整批扣除") {
			t.Error(s)
		}

		d := residentTrainingDestination{program: &activities.Script{ID: sigWalk}}
		e.setEventDone(83)
		mixed := proto.AssistScript{ID: sigWalk}
		w.describeScript2Entry(e, d, &mixed)
		if !strings.Contains(mixed.Purpose, "整批扣除") {
			t.Error(mixed.Purpose)
		}
		e.inv[data.EquipSlots] = w.newItem(g.Items[19715])
		for _, want := range []string{"19715", "19715", "60045"} {
			report := proto.AssistScript{ID: sigWalk, Steps: []string{"请继续"}}
			w.describeScript2Entry(e, d, &report)
			if len(report.Steps) != 0 || report.Progress == "" || !strings.Contains(report.Purpose, want) || strings.Contains(report.Purpose, "19714") || strings.Contains(report.Purpose, "继续") || strings.Contains(report.Purpose, "挑战") {
				t.Error(report.Purpose)
			}
			if e.eventDone(82) {
				e.setEventNow(174)
			}
			e.setEventDone(82)
		}
	})
}

func TestEdenRadishRewardRisks(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "reward-risk", 7000, 146, 144)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.setEventNow(71)
		for _, id := range []int{81, 82, 83} {
			e.setEventDone(id)
		}
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(g.Items[19715])
		if s := w.sigPreparation(e); !strings.Contains(s, "贝壳") || strings.Contains(s, "啦啦") {
			t.Error(s)
		}
		for _, id := range []int{19701, 19702, 19703, 12090, 12091, 12092, 12093} {
			e.inv[data.EquipSlots+2] = w.newItem(g.Items[id])
			if s := w.sigPreparation(e); !strings.Contains(s, "请先准备不可思议的贝壳") || strings.Contains(s, "没有奖励") || strings.Contains(s, "啦啦") {
				t.Errorf("%d without shell: %s", id, s)
			}
		}
		e.inv[data.EquipSlots+1] = w.newItem(g.Items[2414])
		for _, id := range []int{19701, 19702, 19703, 12090, 12091, 12092, 12093, 19704, 19715} {
			e.inv[data.EquipSlots+2] = w.newItem(g.Items[id])
			s := w.sigPreparation(e)
			if strings.Contains(s, "啦啦") || !strings.Contains(s, "收走") {
				t.Errorf("%d: %s", id, s)
			}
			if id != 19704 && id != 19715 && (!strings.Contains(s, "先别与里拉拉交谈") || !strings.Contains(s, "没有奖励")) {
				t.Errorf("%d: %s", id, s)
			}
		}
	})
}
