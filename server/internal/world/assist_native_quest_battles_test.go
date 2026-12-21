package world

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

type nativeAssistQuestCase struct {
	id            string
	floor, x, y   int
	event, reward int
	feathers      []int
	used          []int
	guardFloors   []int
	phoenix       *activities.Point
	oldLanding    bool
	resumeTrial   bool
}

func TestPlayerAssistCompletesNativeElementalCaves(t *testing.T) {
	cases := []nativeAssistQuestCase{
		{id: "ruri-cave", floor: 200, x: 228, y: 988, event: 39, reward: 2701,
			used: []int{2698, 2699}, guardFloors: []int{21009, 21014}},
		{id: "genou-cave", floor: 2000, x: 91, y: 90, event: 42, reward: 2735,
			feathers: []int{1400, 1400}, used: []int{2736}, guardFloors: []int{100, 11107, 11214}},
		{id: "hekisei-cave", floor: 3400, x: 63, y: 73, event: 46, reward: 2770,
			feathers: []int{5000, 3400}, used: []int{2767, 2768, 2769}, guardFloors: []int{21208, 21214}},
		{id: "hekisei-cave", floor: 21215, x: 26, y: 10, event: 46, reward: 2770,
			used: []int{2769}, oldLanding: true},
	}
	for _, point := range []activities.Point{{18, 13}, {32, 28}, {46, 45}, {55, 49}} {
		scenario := nativeAssistQuestCase{id: "shinku-cave", floor: 5106, x: 26, y: 16, event: 40, reward: 2707,
			feathers: []int{3300, 30502}, used: []int{2706}, guardFloors: []int{30007, 30016}, phoenix: &point}
		if point == (activities.Point{46, 45}) {
			scenario.floor, scenario.x, scenario.y = 2000, 91, 90
			scenario.feathers = append(scenario.feathers, 5106)
		}
		cases = append(cases, scenario)
	}
	checkPlayerAssistQuestBattles(t, cases)
}

func TestPlayerAssistCompletesNativeFiveBrothers(t *testing.T) {
	checkPlayerAssistQuestBattles(t, []nativeAssistQuestCase{
		{id: "five-brothers", floor: 31610, x: 25, y: 26, event: 31, reward: 2525,
			feathers: []int{5106}, used: []int{2507, 2509, 2511, 2513, 2515, 2517}, guardFloors: []int{31706}},
		{id: "five-brothers", floor: 5106, x: 20, y: 36, event: 31, reward: 2525,
			used: []int{2507, 2509, 2511, 2513, 2515, 2517}, guardFloors: []int{31706}},
		{id: "five-brothers", floor: 5000, x: 45, y: 39, event: 31, reward: 2525,
			used: []int{2507, 2509, 2511, 2513, 2515, 2517}, guardFloors: []int{31706}},
		{id: "five-brothers", floor: fishingVillage, x: 91, y: 90, event: 31, reward: 2525,
			feathers: []int{5000}, used: []int{2507, 2509, 2511, 2513, 2515, 2517}, guardFloors: []int{31706}},
		{id: "five-brothers", floor: 2000, x: 91, y: 90, event: 31, reward: 2525,
			feathers: []int{5000}, used: []int{2517}, guardFloors: []int{31706}, resumeTrial: true},
	})
}

func TestPlayerQuestFeatherPreservesOtherQuestItems(t *testing.T) {
	for _, tc := range []struct {
		id          string
		destination int
		count       int
		protected   int
	}{
		{"quest:five-brothers", 5000, 1, 2609},
		{caveCampaignID, 1400, 2, 2704},
	} {
		t.Run(tc.id, func(t *testing.T) {
			w, db, game := setup(t)
			c := newChar(t, db, "quest-feather", 2000, 91, 90)
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			var protectedSlot int
			w.Do(func() {
				e := w.players[id]
				e.char.Level, e.char.HP = 100, -1
				e.setEventDone(4)
				for _, def := range game.Items {
					if playerFeatherFits(e, def, tc.destination) {
						for range tc.count {
							w.addItem(e.inv, w.newItem(def))
						}
						break
					}
				}
				protectedSlot = w.addItem(e.inv, w.newItem(game.Items[tc.protected]))
			})
			w.AssistCatalog(id)
			list, ok := find[*proto.AssistCatalog](client.take())
			if !ok || !slices.ContainsFunc(list.Scripts, func(entry proto.AssistScript) bool {
				return entry.ID == tc.id && strings.Contains(entry.Reason, "飞行会移除其他任务物品")
			}) {
				t.Error("catalog did not explain that this departure would remove a quest item")
			}

			w.Do(func() { w.players[id].inv[protectedSlot] = nil })
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: tc.id, ConfirmTicket: true})
			w.Do(func() {
				e := w.players[id]
				if e.assistTask == nil || e.assistTask.state != "running" {
					t.Fatal("the original task did not start with an authorized feather")
				}
				protectedSlot = w.addItem(e.inv, w.newItem(game.Items[tc.protected]))
				w.tickPlayerAssistTasks()
				if e.floor != 2000 || !w.hasItem(e, tc.protected) ||
					w.residentQuestFeatherCount(e, fmt.Sprintf("feather:%d", tc.destination)) != tc.count ||
					e.assistTask == nil || e.assistTask.state != "paused" ||
					!strings.Contains(e.assistTask.detail, "飞行会移除其他任务物品") {
					t.Fatal("automated departure did not preserve both the feather and the newly acquired quest item")
				}
				e.inv[protectedSlot] = nil
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ID: tc.id, ConfirmTicket: true})
			w.Do(func() {
				w.tickPlayerAssistTasks()
				e := w.players[id]
				if e.floor != tc.destination ||
					w.residentQuestFeatherCount(e, fmt.Sprintf("feather:%d", tc.destination)) != tc.count-1 {
					t.Error("task did not resume native travel and spend exactly one feather after the conflict cleared")
				}
			})
		})
	}
}

func checkPlayerAssistQuestBattles(t *testing.T, cases []nativeAssistQuestCase) {
	t.Helper()
	for _, tc := range cases {
		name := tc.id
		if tc.phoenix != nil {
			name += fmt.Sprintf("-%d-%d", tc.phoenix[0], tc.phoenix[1])
		}
		if tc.oldLanding {
			name += "-previous-landing"
		}
		if tc.resumeTrial {
			name += "-resume-from-village"
		} else if tc.id == "five-brothers" && tc.floor == fishingVillage {
			name += "-fresh-from-village"
		} else if tc.id == "five-brothers" && tc.floor == 5106 {
			name += "-danna"
		} else if tc.floor == 31610 {
			name += "-tower"
		}
		t.Run(name, func(t *testing.T) {
			w, db, game := setup(t)
			c := newChar(t, db, "elemental-cave-player", tc.floor, tc.x, tc.y)
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			var towerPrize int
			feathers := make(map[int]bool)
			w.Do(func() {
				e := w.players[id]
				w.Rules.EncounterRate = 0
				w.rnd = rand.New(rand.NewPCG(61, 13))
				e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 420, 300, 300, 160
				e.char.HP, e.char.MP = -1, 100
				e.setEventDone(4)
				if tc.id == "hekisei-cave" {
					// Match the combat-ready character used by the learned route test.
					e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 800, 500, 1500, 400
					e.setEventDone(39)
				}
				if tc.oldLanding {
					e.setEventNow(46)
					w.addItem(e.inv, w.newItem(game.Items[2769]))
				}
				if tc.phoenix != nil {
					npc := w.residentActivityNPC(activities.Route{Floor: 20309, Action: "exchange",
						Mobile: true, NPC: "giiru/event/sink/sink01"})
					if npc == nil {
						t.Error("missing the native phoenix")
						return
					}
					w.exMoveNpc(npc, 20309, tc.phoenix[0], tc.phoenix[1])
				}
				if tc.floor == 31610 {
					cmd := proto.AssistTaskControl{ID: compassPrizeID, ConfirmItems: []int{2528, 2529, 2530, 2531}}
					for _, gem := range cmd.ConfirmItems {
						w.addItem(e.inv, w.newItem(game.Items[gem]))
					}
					task, out := w.startAssistTask(e, cmd)
					if task == nil {
						t.Error(out)
						return
					}
					for range 20 {
						if task.state != "running" {
							break
						}
						e.stepTokens = StepBurst
						w.stepCompassPrize(e, task)
					}
					checkCompassPrize(t, w, e)
					for _, item := range compassPrizes {
						if w.hasItem(e, item) {
							towerPrize = item
						}
					}
					if task.state != "done" || towerPrize == 0 {
						t.Error("missing tower reward")
						return
					}
				}
				if tc.floor == 31610 {
					plan, _ := playerAssistPlan("quest:five-brothers")
					if step, ok := w.playerActivityStep(e, plan); !ok || step.Blocked == "" || step.Lack == nil || step.Lack.Name != "feather:5106" {
						t.Errorf("missing Danna requirement %+v", step)
					}
				}
				for _, floor := range tc.feathers {
					best := 0
					for itemID, item := range game.Items {
						if playerFeatherFits(e, item, floor) && (best == 0 || itemID < best) {
							best = itemID
						}
					}
					if best == 0 {
						t.Errorf("missing a native feather for map %d", floor)
						continue
					}
					feathers[best] = true
					w.addItem(e.inv, w.newItem(game.Items[best]))
					if tc.floor == 31610 {
						plan, _ := playerAssistPlan("quest:five-brothers")
						slot := w.addItem(e.inv, w.newItem(game.Items[2609]))
						if slot < 0 {
							t.Error("missing cargo fixture")
							return
						}
						if step, ok := w.playerActivityStep(e, plan); !ok || step.Blocked == "" || step.Lack != nil {
							t.Errorf("cargo must block departure %+v", step)
						}
						e.inv[slot] = nil
					}
				}
			})
			if t.Failed() {
				return
			}
			scriptID := "quest:" + tc.id
			if tc.resumeTrial {
				w.Do(func() {
					e := w.players[id]
					e.setEventDone(28)
					e.setEventNow(31)
				})
				plan, found := playerAssistPlan(scriptID)
				if !found {
					t.Fatal("missing native trial plan")
				}
				w.Do(func() {
					e := w.players[id]
					if step, ok := w.playerActivityStep(e, plan); ok && step.Target.Action == caveDepartureFeather && step.Blocked == "" {
						t.Error("active trial cannot fly without the original crystal")
					}
					w.addItem(e.inv, w.newItem(game.Items[2517]))
					for _, protected := range []int{2609, 2704} {
						slot := w.addItem(e.inv, w.newItem(game.Items[protected]))
						if slot < 0 {
							t.Error("fixture ran out of bag space")
							return
						}
						if step, ok := w.playerActivityStep(e, plan); ok && step.Target.Action == caveDepartureFeather && step.Blocked == "" {
							t.Errorf("automatic flight would discard protected task item %d", protected)
						}
						e.inv[slot] = nil
					}
				})
			}
			w.AssistCatalog(id)
			list, _ := find[*proto.AssistCatalog](client.take())
			danna := tc.id == "five-brothers" && tc.floor == 5106
			available := false
			if list != nil {
				for _, script := range list.Scripts {
					if script.ID == scriptID && script.Native && script.Reason == "" {
						available = true
						if danna && script.Ticket != "" {
							t.Error("walking from Danna must not need a ticket")
						}
						if (tc.floor == 2000 || tc.floor == 31610) && script.Ticket == "" {
							t.Error("departures from the village must advertise feather consent")
						}
					}
				}
			}
			if !available {
				t.Error("the prepared player could not select the native quest in the catalogue")
			}
			if tc.floor == 31610 {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: scriptID})
				w.Do(func() {
					e := w.players[id]
					w.tickPlayerAssistTasks()
					if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != 31610 || w.residentQuestFeatherCount(e, "feather:5106") != 1 {
						t.Error("tower flight without consent")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop", ID: scriptID})
			}
			if tc.id == "genou-cave" {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: scriptID})
				w.Do(func() {
					e := w.players[id]
					w.tickPlayerAssistTasks()
					if e.assistTask == nil || e.assistTask.state != "paused" ||
						e.floor != tc.floor || w.residentQuestFeatherCount(e, "feather:1400") != 2 {
						t.Error("starting without authorization must pause without using either feather")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop", ID: scriptID})
			}
			if tc.resumeTrial {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: scriptID})
				w.Do(func() {
					e := w.players[id]
					w.tickPlayerAssistTasks()
					if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != tc.floor ||
						w.residentQuestFeatherCount(e, "feather:5000") != 1 || !w.hasItem(e, 2517) {
						t.Error("unconfirmed departure must preserve the feather, crystal and current floor")
					}
				})
				if t.Failed() {
					return
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ID: scriptID, ConfirmTicket: true})
			} else {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: scriptID, ConfirmTicket: !danna})
			}
			w.Do(func() {
				e := w.players[id]
				now, clock := w.now(), w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				guards, seenItems := map[int]bool{}, map[int]bool{}
				visitedDanna := false
				var ninthFloor []string
				var task *playerAssistTask
				for range 10000 {
					if danna || tc.floor == 31610 {
						if e.floor == 5000 || e.floor == 30108 {
							t.Error("detoured via Fuld")
							return
						}
						visitedDanna = visitedDanna || e.floor == 5100
					}
					now = now.Add(time.Second)
					for _, item := range tc.used {
						seenItems[item] = seenItems[item] || w.hasItem(e, item)
					}
					if tc.id == "five-brothers" && e.window != nil && e.window.seq == fiveBrothersRewardSeq {
						w.npcWindowReply(e.id, 0, fiveBrothersRewardSeq, 0, "5")
						w.npcWindowReply(e.id, 0, fiveBrothersConfirmSeq, BtnYes, "")
					}
					if e.assistTask == nil || e.assistTask.state != "running" {
						break
					}
					task = e.assistTask
					if fight := e.fight; fight != nil {
						if npc := fight.room.npc; npc != nil {
							guards[npc.floor] = true
						}
						for _, foe := range fight.b.F[battle.SideOffset:] {
							if foe.Alive() {
								fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
								w.tryResolve(fight.room)
								break
							}
						}
						if tc.id == "hekisei-cave" && e.fight == nil && fight.room.practiceArea != nil && fight.room.practiceArea.Index == 570 {
							// Keep the native quest drops. This route test does not depend on
							// how many other items the player picked up while hunting the stone.
							for slot, item := range e.inv {
								if item != nil && !feathers[item.ID] && !slices.Contains(tc.used, item.ID) {
									e.inv[slot] = nil
								}
							}
						}
						continue
					}
					e.stepTokens = 2
					if tc.id == "hekisei-cave" {
						w.Rules.EncounterRate = 0
						if e.floor == 30305 && !w.hasItem(e, 2767) {
							w.Rules.EncounterRate = 0.000001
						}
					}
					w.tickPlayerAssistTasks()
					if e.floor == 21009 {
						ninthFloor = append(ninthFloor, fmt.Sprintf("(%d,%d) %s", e.x, e.y, task.detail))
					}
				}
				if (danna || tc.floor == 31610) && !visitedDanna {
					t.Error("did not pass through Danna")
				}
				if task == nil || task.state != "done" || !e.eventDone(tc.event) || w.exBagEntries(e, tc.reward) != 1 {
					state, detail := "", ""
					if e.assistTask != nil {
						state, detail = e.assistTask.state, e.assistTask.detail
					}
					t.Errorf("cave incomplete at %d (%d,%d), %s %s, guards=%v, items=%v, events=%s/%s",
						e.floor, e.x, e.y, state, detail, guards, seenItems, e.char.NowEvents, e.char.EndEvents)
					return
				}
				for _, item := range tc.used {
					if !seenItems[item] || w.hasItem(e, item) {
						t.Errorf("expected to receive then consume original task item %d", item)
					}
				}
				for _, floor := range tc.feathers {
					if _, item := w.playerHeldFeather(e, floor); item != nil {
						t.Errorf("expected native feather for map %d to be used", floor)
					}
				}
				for _, floor := range tc.guardFloors {
					if !guards[floor] {
						t.Errorf("expected original guard battle on map %d, ninth floor=%v", floor, ninthFloor)
					}
				}
				if tc.id == "five-brothers" {
					pet := w.petAt(e, 0)
					if pet == nil || pet.EnemyID != 481 || !e.eventDone(28) {
						t.Error("the player must finish the five riddles and claim the original dragon")
					}
				}
				if tc.id == "genou-cave" && !e.eventDone(41) {
					t.Error("Will's original quest must complete before the goddess reward")
				}
			})
			if tc.id != "five-brothers" || t.Failed() {
				return
			}
			<-w.Leave(id, client)
			if !w.Flush(8 * time.Second) {
				t.Fatal("player reward flush")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, &fakeClient{})
			w.Do(func() {
				e := w.players[id]
				if tc.floor == 31610 && countItem(e, towerPrize) != 1 {
					t.Error("lost stone statue reward")
				}
				got, ok := claimedFiveBrothersReward(w, e)
				if !ok || got.item != tc.reward || !e.eventDone(31) || w.hasItem(e, 2517) {
					t.Error("five brothers proof, crystal or event did not survive login")
				}
				count := 0
				for _, pet := range e.pets.Pets {
					if pet != nil && pet.EnemyID == 481 && pet.TempNo == 95 && pet.Owner == 0 {
						count++
					}
				}
				if count != 1 {
					t.Errorf("expected one Brude reward after login, got %d", count)
				}
			})
		})
	}
}
