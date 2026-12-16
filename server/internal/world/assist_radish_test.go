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
					if row := w.radishEntry(e); row.Progress == "" || !strings.Contains(row.Reason, "委托") {
						t.Errorf("missing quest shown as ready: %+v", row)
					}
					if task, _ := w.startAssistTask(e, cmd); task != nil {
						t.Error("started without quest")
						return
					}
					e.setEventNow(71)
					e.setEventDone(81)
					e.setEventNow(82)
					e.setEventNow(83)
					if row := w.radishEntry(e); row.Reason != "" || row.Progress != "" {
						t.Errorf("ready dig: %+v", row)
					}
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
					checkReturn := func() {
						row := w.radishEntry(e)
						if !strings.Contains(row.Reason, "正在返回") || strings.Contains(row.Purpose+w.sigPreparation(e), "再挖") || strings.Contains(w.radishTradeEntry(e).Reason, "移出") {
							t.Errorf("active return: %+v", row)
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
							checkReturn()
							cp := w.assistTaskCheckpoint(e, task)
							if cp == nil || cp.Step != 3 || cp.StepTitle != radishReturnTitle {
								t.Error("return checkpoint missing")
								return
							}
							w.finishPlayerAssistTask(e, "stopped", "test reconnect")
							e.assistOffer = cp
							for _, away := range []bool{true, false} {
								if away {
									e.floor = 1000
								} else {
									e.party = &party{slots: [partyMax]*entity{e}}
								}
								if row := w.radishEntry(e); !strings.Contains(row.Reason, "单人回到伊甸园") || !strings.Contains(row.Reason, "继续") {
									t.Errorf("missing return conditions: %+v", row)
								}
								w.resumeAssistCheckpoint(e)
								if e.assistTask != nil || e.assistOffer != cp {
									t.Error("blocked return consumed checkpoint")
									return
								}
								e.floor = 7000
								e.party = nil
							}
							if row := w.radishEntry(e); !strings.Contains(row.Purpose, "保留背包中的白萝卜") || strings.Contains(row.Purpose, "再挖") || !strings.Contains(row.Reason, "断点栏点「继续」") || !strings.Contains(row.Progress, "返程") {
								t.Errorf("return checkpoint: %+v", row)
							}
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
							checkReturn()
							w.pausePlayerAssist(e, assistPause{kind: assistReasonUser, reason: "已暂停"})
							for _, away := range []bool{true, false} {
								if away {
									e.floor = 1000
								} else {
									e.party = &party{slots: [partyMax]*entity{e}}
								}
								row := w.radishEntry(e)
								w.resumePlayerAssistTask(e, task, "继续")
								if task.state != "paused" || task.reason != assistReasonUser || e.assistTask != task || !task.radishPicked || !w.hasWhiteRadish(e) || !strings.Contains(row.Reason, "单人回到伊甸园") || row.Reason != task.detail {
									t.Errorf("lost paused return: %+v %s", row, task.detail)
									return
								}
								e.floor = 7000
								e.party = nil
							}
							w.resumePlayerAssistTask(e, task, "继续")
							if task.state != "running" || e.assistTask != task {
								t.Error("return did not resume")
								return
							}
							checkReturn()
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
					if strings.Contains(task.detail, "完成园丁返程后") {
						t.Error("stale advice on arrival")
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

func TestEdenRadishTrade(t *testing.T) {
	for _, mode := range []string{"player", "resident", "changed", "resident-changed", "full", "done83"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "radish-trade", 7000, 146, 144)
			ai := strings.HasPrefix(mode, "resident")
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 7000, 146, 144)
				}
				w.Rules.EncounterRate = 0
				e.char.Level = 95
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventNow(71)
				e.setEventDone(81)
				e.setEventNow(82)
				if mode == "done83" {
					e.setEventDone(83)
				} else {
					e.setEventNow(83)
				}
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				e.inv = &inventory{}
				put := func(slot, id int) { e.inv[data.EquipSlots+slot] = w.newItem(g.Items[id]) }
				put(0, 19701)
				put(1, 19703)
				cmd := proto.AssistTaskControl{ID: radishTradeID, ConfirmItems: []int{19703, 12093}}
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Error("missing red accepted")
					return
				}
				if entry := w.radishTradeEntry(e); entry.Progress == "" || !strings.Contains(entry.Reason, "12093") || !strings.Contains(entry.Reason, "59,49") {
					t.Errorf("missing red shop hint: %+v", entry)
				}
				put(2, 12093)
				if entry := w.radishTradeEntry(e); entry.Reason != "" || entry.Progress != "" {
					t.Errorf("ready status stale: %+v", entry)
				}
				for _, id := range []int{19702, 19703, 12093, 19704, 19715} {
					put(3, id)
					if task, _ := w.startAssistTask(e, cmd); task != nil {
						t.Errorf("conflicting %d accepted", id)
						return
					}
				}
				e.inv[data.EquipSlots+3] = nil
				for _, id := range []int{19703, 12093} {
					e.inv[0] = w.newItem(g.Items[id])
					if task, _ := w.startAssistTask(e, cmd); task != nil {
						t.Error("equipped duplicate accepted")
						return
					}
					e.inv[0] = nil
				}
				e.inv[data.EquipSlots+2].Pile = 2
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Error("stacked duplicate accepted")
					return
				}
				e.inv[data.EquipSlots+2].Pile = 1
				if mode == "full" {
					for i := data.EquipSlots + 3; i < len(e.inv); i++ {
						e.inv[i] = w.newItem(g.Items[2414])
					}
				}
				if ai && (!residentReservesQuestItem(e, 12093) || w.residentJunk(e, data.EquipSlots+2) != nil) {
					t.Error("sold reserved red radish")
					return
				}
				gold := e.char.Gold
				if ai {
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != radishTradeID || !w.runResidentScoredAction(e, bid) {
						t.Errorf("bid %+v gap %s", bid, w.radishTradeGap(e))
						return
					}
				} else {
					for _, bad := range [][]int{nil, {19703}, {19703, 19703}} {
						if task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: radishTradeID, ConfirmItems: bad}); task != nil || result.Reason != assistReasonConfirmation {
							t.Errorf("confirmation %+v", result)
							return
						}
					}
					if task, r := w.startAssistTask(e, cmd); task == nil {
						t.Errorf("start %+v", r)
						return
					}
				}
				gardener := w.residentActivityNPC(activities.Route{Floor: 7000, Mobile: true, NPC: "add80/eden1/zoo2/event83_2a"})
				task := e.assistTask
				for i := 0; i < 500 && task.state == "running"; i++ {
					now = now.Add(time.Second)
					if i == 2 {
						w.exWarpNpc(gardener, gardener.npc.Arg)
					}
					if i == 3 && mode == "player" {
						cp := w.assistTaskCheckpoint(e, task)
						if cp == nil || cp.Program != radishTradeID || !sameIntSet(cp.Assist.Command.ConfirmItems, cmd.ConfirmItems) {
							t.Error("missing confirmed hand-in checkpoint")
							return
						}
						w.finishPlayerAssistTask(e, "stopped", "test reconnect")
						e.assistOffer = cp
						w.resumeAssistCheckpoint(e)
						task = e.assistTask
						if task == nil {
							t.Error("no checkpoint resume")
							return
						}
					}
					if i == 4 && strings.HasSuffix(mode, "changed") {
						put(3, 12093)
					}
					e.stepTokens = 2
					w.advanceAssistTask(e, task)
					if ai {
						w.stepResidentSharedAssist(e)
					}
				}
				if e.char.Gold != gold || w.countItem(e, 19701) != 1 || e.window != nil || ai && e.aiActor.resident.sharedAssist != nil {
					t.Errorf("unexpected cost or hold: %s %s", task.state, task.detail)
				}
				if strings.HasSuffix(mode, "changed") {
					if task.state != "stopped" || w.countItem(e, 12093) != 2 || w.countItem(e, 19703) != 1 || w.hasItem(e, 19704) {
						t.Errorf("consumed changed inventory: %s %s", task.state, task.detail)
					}
					return
				}
				if task.state != "done" || w.countItem(e, 19704) != 1 || w.hasItem(e, 12093) || w.hasItem(e, 19703) {
					t.Errorf("exchange %s %s at %d,%d", task.state, task.detail, e.x, e.y)
				}
				if again, _ := w.startAssistTask(e, cmd); again != nil {
					t.Error("repeated exchange")
				}
			})
		})
	}
}

func TestEdenRadishShop(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		for _, n := range w.floors[1100] {
			if n.npc == nil || n.hidden() || n.x != 59 || n.y != 49 {
				continue
			}
			for _, good := range w.npcShopGoods(n) {
				if good.def.ID == 12093 && good.price > 0 {
					t.Log(n.npc.Name, good.def.Name, good.price)
					return
				}
			}
		}
		t.Error("no Ko red radish at the advertised shop")
	})
}

func TestEdenRadishTradeRelog(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "trade-relog", 7000, 146, 144)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.setEventNow(71)
		e.setEventDone(81)
		e.setEventNow(82)
		e.setEventNow(83)
		w.giveDrops(e, []int{19701, 19703, 12093}, nil)
		task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: radishTradeID, ConfirmItems: []int{19703, 12093}})
		if task == nil {
			t.Errorf("start %+v", r)
			return
		}
		e.stepTokens = 2
		w.advanceAssistTask(e, task)
	})
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	w.Flush(5 * time.Second)
	row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl = &fakeClient{}
	w.Enter(row, cl)
	offer := waitAssistCheckpointOffer(t, w, cl)
	if offer == nil || offer.State != "checkpoint" || offer.ID != radishTradeID {
		t.Fatalf("relogin: %+v", offer)
	}
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || e.assistOffer == nil || w.countItem(e, 19703) != 1 || w.countItem(e, 12093) != 1 {
			t.Error("unexpected auto hand-in")
			return
		}
		w.resumeAssistCheckpoint(e)
		task := e.assistTask
		if task == nil {
			t.Error("lost trade checkpoint")
			return
		}
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for i := 0; i < 500 && task.state == "running"; i++ {
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.advanceAssistTask(e, task)
		}
		if task.state != "done" || w.countItem(e, 19704) != 1 || w.hasItem(e, 19703) || w.hasItem(e, 12093) || !w.hasItem(e, 19701) {
			t.Errorf("resume: %s %s", task.state, task.detail)
		}
	})
	<-w.Leave(id, cl)
	w.Flush(5 * time.Second)
	if raw, err := db.GetKV(t.Context(), assistCheckpointKey(id)); err != nil || raw != "" {
		t.Errorf("completed checkpoint retained: %v", err)
	}
}

func TestEdenRadishTradeReservation(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "gardener-sale", 7000, 146, 144)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.players[int(c.ID)]
		p.char.Gold, p.char.Level = 5000, 100
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 7000, 146, 145)
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(g.Items[12093])
		offer := &trade{}
		w.startAITrade(offer, p, e)
		buyer := &tradeSide{e: p, gold: g.Items[12093].Cost}
		seller := &tradeSide{e: e, items: [][2]int{{data.EquipSlots, 1}}}
		if offer.aiSaleSlot != data.EquipSlots || !w.aiTradeValid(offer, buyer, seller) {
			t.Error("initial trade unavailable")
			return
		}
		e.setEventNow(82)
		if w.aiTradeValid(offer, buyer, seller) {
			t.Error("stale quote could consume quest item")
		}
		w.startAITrade(offer, p, e)
		if offer.aiSaleSlot != -1 {
			t.Error("offered reserved radish")
		}
		e.setEventDone(82)
		w.startAITrade(offer, p, e)
		if offer.aiSaleSlot != data.EquipSlots {
			t.Error("red radish permanently reserved")
		}
	})
}

func TestEdenRadishCatalogSpace(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "radish-bag", 7000, 146, 144)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.setEventNow(71)
		e.setEventDone(81)
		e.setEventNow(82)
		e.setEventNow(83)
		e.assistOffer = &scriptCheckpoint{Program: radishID, Step: 3, StepTitle: "去挖"}
		if !strings.Contains(e.assistOffer.prompt(), radishReturnTitle) || strings.Contains(e.assistOffer.prompt(), "去挖") {
			t.Error("stale return title")
		}
		offer := e.assistOffer
		e.assistOffer = nil
		e.assistTask = &playerAssistTask{state: "running", radishPicked: true}
		e.inv[data.EquipSlots] = w.newItem(g.Items[19702])
		if row := w.radishEntry(e); !strings.Contains(row.Reason, "正在返回") || strings.Contains(w.radishTradeEntry(e).Reason, "移出") || strings.Contains(w.sigPreparation(e), "再挖") {
			t.Error("active ordinary return")
		}
		e.assistTask.state = "paused"
		if row := w.radishEntry(e); !strings.Contains(row.Reason, "返程已暂停") || strings.Contains(w.radishTradeEntry(e).Reason, "移出") || strings.Contains(w.sigPreparation(e), "再挖") {
			t.Error("paused ordinary return")
		}
		e.assistTask = nil
		e.assistOffer = offer
		if row := w.radishEntry(e); strings.Contains(row.Purpose, "再挖") || !strings.Contains(row.Purpose, "保留背包中的白萝卜") || !strings.Contains(row.Reason, "继续") || strings.Contains(w.radishTradeEntry(e).Reason, "移出") || strings.Contains(w.sigPreparation(e), "再挖") {
			t.Error("ordinary carrot must stay until the return trip ends")
		}
		e.assistOffer = nil
		for i := data.EquipSlots; i < len(e.inv)-1; i++ {
			e.inv[i] = w.newItem(g.Items[12093])
		}
		if a := w.radishEntry(e); a.Progress == "" || !strings.Contains(a.Reason, "两个背包空位") {
			t.Errorf("one empty slot without shovel: %+v", a)
		}
		e.inv[data.EquipSlots] = w.newItem(g.Items[gardenerShovel])
		if a := w.radishEntry(e); a.Progress != "" || a.Reason != "" {
			t.Errorf("one empty slot with shovel: %+v", a)
		}
		e.inv[len(e.inv)-1] = w.newItem(g.Items[12093])
		if a := w.radishEntry(e); a.Progress == "" || !strings.Contains(a.Reason, "一个背包空位") {
			t.Errorf("full: %+v", a)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
