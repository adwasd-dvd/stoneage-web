package world

import (
	"os"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func continueSOTFinal(t *testing.T, w *World, e *entity, path string, fly bool) {
	t.Helper()
	entryGold := e.char.Gold
	for phase := 0; phase < 2; phase++ {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Fatal(err)
		}
		w.Rules.EncounterRate = 0
		now := w.now()
		w.now = func() time.Time { return now }
		var prize sotPrize
		seen := map[string]bool{}
		for i := 0; i < 4000; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			if task := e.assistTask; task != nil {
				seen[task.start.ID] = true
				if task.start.ID == sotPrefix+"D-13" && e.floor == 2000 {
					prize = finishSOTPrize(t, w, e)
					break
				}
				w.advanceAssistTask(e, task)
			}
			w.stepAIResident(e)
			if s := e.aiActor.resident.script; s != nil {
				seen[s.entryID] = true
			}
			if phase == 0 && countItem(e, 2587) == 1 && e.aiActor.resident.sharedAssist == nil {
				break
			}
		}
		walk, buy := sotDSaFinal, sotSaFinalBuy
		if fly {
			walk, buy = sotDMarinaFinal, sotMarinaFinalBuy
		}
		if phase == 1 {
			walk, buy = sotDPrizeReturn, ""
			if fly {
				walk, buy = sotDPrizeVillage, sotPrizeBuy
			}
		}
		if !seen[walk] || buy != "" && !seen[buy] || phase == 1 && prize.enemy == 0 {
			r := e.aiActor.resident
			t.Fatalf("phase %d fly %t at %d (%d,%d) seen %v last %s bid %s entry %+v", phase, fly, e.floor, e.x, e.y, seen, r.lastScript, residentSelectedBid(r.intent).Quest, w.sotEntry(e))
		}
		if !w.Flush(8 * time.Second) {
			t.Fatal("save")
		}
		w = New(w.game, w.db, w.log, 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if e.char.Gold != entryGold-2000*(1+phase*boolInt(fly)) || countItem(e, 13042) != 1 || countItem(e, 13062) != boolInt(fly) || countItem(e, 13041) != 1 || countItem(e, 13061) != 1 {
			t.Fatalf("phase %d cost %d gold %d", phase, entryGold, e.char.Gold)
		}
		if phase == 0 {
			checkSOTCaveSave(t, w, e, 12)
		} else {
			checkDPrize(t, w, e, prize)
		}
	}
}

func checkDPrize(t *testing.T, w *World, e *entity, p sotPrize) {
	t.Helper()
	if e.floor != 2000 || w.sotEntry(e).ID != sotPrefix+"D-0" || countItem(e, 2587) != 0 || countItem(e, p.item) != 1 || e.pets.Pets[p.slot] == nil || e.pets.Pets[p.slot].EnemyID != p.enemy {
		t.Error("lost D prize")
	}
	if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotPrefix + "D-13", ConfirmItems: []int{2587}}); task != nil {
		t.Error("duplicate prize")
	}
}

func TestSOTDFinal(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, mode := range []string{"walk", "sa", "marina", "group"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "sotfinal", 10703, 57, 26)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			var prize sotPrize
			reload := func() {
				if t.Failed() || w.Panics() != 0 {
					t.Fatal("journey")
				}
				<-w.Leave(id, cl)
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, cl)
			}
			for phase := 0; phase <= 3; phase++ {
				w.Do(func() {
					e := w.players[id]
					if phase == 0 {
						if _, err := w.LoadAIResidentScripts(path); err != nil {
							t.Error(err)
							return
						}
						e.char.Level = 90
						e.char.HP, e.char.MP = w.maxHPMP(e)
						e.char.Gold = 6000
						items := []int{2586}
						if mode == "marina" || mode == "group" {
							items = append(items, 13042)
						}
						if mode == "sa" || mode == "marina" {
							items = append(items, 13061)
						}
						if mode == "marina" {
							items = append(items, 13062)
						}
						for _, item := range items {
							w.addItem(e.inv, w.newItem(g.Items[item]))
						}
						w.itemsChanged(e)
					}
					now := w.now()
					w.now = func() time.Time { return now }
					w.Rules.EncounterRate = 0
					run := func(name string, items ...int) bool {
						cmd := proto.AssistTaskControl{ID: name, ConfirmItems: items}
						if isSOTPurchase(name) {
							cmd.ConfirmGold = true
							cmd.GoldLimit = 2000
						}
						task, res := w.startAssistTask(e, cmd)
						if task == nil {
							t.Errorf("start %s %+v entry %+v", name, res, w.sotEntry(e))
							return false
						}
						for tick := 0; tick < 3000 && task.state == "running"; tick++ {
							now = now.Add(300 * time.Millisecond)
							e.stepTokens = StepBurst
							w.advanceAssistTask(e, task)
						}
						if task.state != "done" {
							t.Errorf("%s at %d (%d,%d) %+v", name, e.floor, e.x, e.y, task.result())
							return false
						}
						return true
					}
					const d12 = sotPrefix + "D-12"
					const d13 = sotPrefix + "D-13"
					switch phase {
					case 0:
						if mode == "walk" {
							return
						}
						ticket := 13062
						if mode == "sa" {
							ticket = 13061
						} else if mode == "group" {
							ticket = 13042
						}
						run(d12, 2586, ticket)
					case 1:
						walk, buy := sotDCaveFinal, ""
						if mode == "sa" {
							walk, buy = sotDSaFinal, sotSaFinalBuy
						} else if mode != "walk" {
							walk, buy = sotDMarinaFinal, sotMarinaFinalBuy
						}
						if buy != "" && !run(buy) {
							return
						}
						if run(walk) {
							run(d12, 2586)
						}
					case 2:
						if countItem(e, 2587) != 1 || !nearSOT(e, sotStops[1][12], 1) {
							t.Error("D12 save")
							return
						}
						if mode == "marina" || mode == "group" {
							run(d13, 2587, 13062)
						} else {
							run(sotDPrizeReturn)
						}
					case 3:
						if mode == "marina" || mode == "group" {
							if !run(sotPrizeBuy) || !run(sotDPrizeVillage) {
								return
							}
						}
						if e.floor != 2000 || countItem(e, 2587) != 1 || e.char.Gold != 6000-2000*boolInt(mode != "walk")-2000*boolInt(mode == "marina" || mode == "group") {
							t.Error("cost")
							return
						}
						if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: d13, ConfirmItems: []int{2587}}); task == nil {
							t.Errorf("claim %+v", res)
							return
						}
						prize = finishSOTPrize(t, w, e)
					}
				})
				reload()
			}
			w.Do(func() { checkDPrize(t, w, w.players[id], prize) })
		})
	}
}

func TestSOTDFinalGuards(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "sotguards", 100, 74, 490)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		for _, item := range []int{2587, 13062} {
			w.addItem(e.inv, w.newItem(g.Items[item]))
		}
		w.itemsChanged(e)
		cmd := proto.AssistTaskControl{ID: sotPrefix + "D-13", ConfirmItems: []int{2587, 13062}}
		e.party = &party{}
		if w.sotDWalkStart(e, sotDPrizeReturn) || w.sotEntry(e).Reason == "" {
			t.Error("joined party")
		}
		e.party = nil
		task, res := w.startAssistTask(e, cmd)
		if task == nil {
			t.Errorf("flight %+v", res)
			return
		}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{TempNo: 292}
		}
		w.advanceAssistTask(e, task)
		if task.state != "stopped" || e.floor != 100 || countItem(e, 13062) != 1 || countItem(e, 2587) != 1 {
			t.Error("full pet roster took flight")
		}
	})
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 2000, x: 65, y: 58})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.addItem(e.inv, w.newItem(g.Items[2586]))
		w.itemsChanged(e)
		e.aiActor.resident.credit.Principal = 1000
		e.char.Gold = w.residentProtectedGold(e) + 1999
		if w.sotReturnEntry(e).ID != "" {
			t.Error("borrowed principal")
		}
		e.char.Gold++
		if w.sotReturnEntry(e).ID != sotMarinaFinalBuy {
			t.Errorf("no shop, spendable %d route %s", w.residentDiscretionaryGold(e), w.sotFinalWalk(e, 12).ID)
			return
		}
		for _, other := range []string{sotSaFinalBuy, sotPrizeBuy, sotMarinaPurchase} {
			if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: other, ConfirmGold: true, GoldLimit: 2000}); task != nil {
				t.Error("wrong village or stage")
				return
			}
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotMarinaFinalBuy, ConfirmGold: true, GoldLimit: 1999}); task != nil {
			t.Error("budget")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("guards")
	}
}
