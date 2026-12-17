package world

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSOTDTenth(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, mode := range []string{"walk", "flight", "group", "skip"} {
		t.Run(mode, func(t *testing.T) {
			game := *testWorldGame(t)
			game.Warps = maps.Clone(game.Warps)
			game.Warps[2000] = maps.Clone(game.Warps[2000])
			game.Warps[10004] = maps.Clone(game.Warps[10004])
			w, db, g := setupWithGame(t, &game)
			c := newChar(t, db, "sotten", 10912, 35, 5)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			w.Do(func() {
				e := w.players[id]
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				e.char.Level = 90
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.char.Gold = 5000
				for _, item := range []int{2584, 13042, 13041, 13061} {
					w.addItem(e.inv, w.newItem(g.Items[item]))
				}
				if mode != "group" {
					w.addItem(e.inv, w.newItem(g.Items[13062]))
				}
				w.itemsChanged(e)
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				const name = sotPrefix + "D-10"
				if !w.sotAbuReady(sotDMarina) || !w.sotAbuReady(sotDTenth) {
					t.Errorf("marina %t pit %t", w.sotAbuReady(sotDMarina), w.sotAbuReady(sotDTenth))
					return
				}
				reject := func(cmd proto.AssistTaskControl) {
					if task, _ := w.startAssistTask(e, cmd); task != nil {
						t.Errorf("unexpected %s", cmd.ID)
						w.cancelAssistTask(e, task)
					}
				}
				floors := []int{10912}
				run := func(cmd proto.AssistTaskControl) bool {
					task, res := w.startAssistTask(e, cmd)
					if task == nil {
						t.Errorf("start %s %+v", cmd.ID, res)
						return false
					}
					for i := 0; i < 3000 && task.state == "running"; i++ {
						now = now.Add(300 * time.Millisecond)
						e.stepTokens = StepBurst
						w.advanceAssistTask(e, task)
						if e.floor != floors[len(floors)-1] {
							floors = append(floors, e.floor)
						}
					}
					if task.state != "done" {
						t.Errorf("%s %d %d %d %+v", cmd.ID, e.floor, e.x, e.y, task.result())
						return false
					}
					return true
				}
				key := [2]int{24, 33}
				exit := game.Warps[10004][key]
				bad := exit
				bad.ToX++
				game.Warps[10004][key] = bad
				if w.sotFlightSlot(e, 1, 10) >= 0 {
					t.Error("flight into changed cave")
				}
				reject(proto.AssistTaskControl{ID: sotDTenth, StartAnyway: true})
				game.Warps[10004][key] = exit
				if mode != "group" {
					reject(proto.AssistTaskControl{ID: name, ConfirmItems: []int{2584, 13042}})
				}
				route := sotDTenth
				want := []int{10912, 10901, 100, 10001, 10002, 10003, 10004, 10005, 10006}
				if mode == "walk" {
					delete(game.Warps[2000], [2]int{74, 34})
					if w.sotFlightSlot(e, 1, 10) >= 0 || !strings.Contains(w.sotEntry(e).Reason, "第九站步行到第十站") {
						t.Error("walk fallback")
						return
					}
				} else {
					item := 13062
					if mode == "group" {
						item = 13042
					}
					flight := proto.AssistTaskControl{ID: name, ConfirmItems: []int{2584, item}}
					if !run(flight) || e.floor != 2000 || e.x != 65 || e.y != 58 || countItem(e, item) != 0 || countItem(e, 2584) != 1 {
						t.Error("flight")
						return
					}
					reject(flight)
					reject(proto.AssistTaskControl{ID: sotMarinaPurchase, ConfirmGold: true, GoldLimit: 1999})
					reject(proto.AssistTaskControl{ID: sotReturnPurchase, ConfirmGold: true, GoldLimit: 2000})
					buy := proto.AssistTaskControl{ID: sotMarinaPurchase, ConfirmGold: true, GoldLimit: 2000}
					if mode == "skip" {
						e.char.Gold = 1999
						if a := w.sotEntry(e); !strings.Contains(a.Progress, "已有玛丽娜丝集体羽毛") || strings.Contains(a.Reason, "补购") || strings.Contains(a.Reason, "萨村") || w.sotReturnEntry(e).ID != "" {
							t.Errorf("unaffordable %+v", a)
							return
						}
						reject(buy)
					} else {
						entry := w.sotEntry(e)
						if strings.Contains(entry.Reason, "补购") != (mode == "flight") || strings.Contains(entry.Progress, "已有玛丽娜丝集体羽毛") != (mode == "flight") || !run(buy) || countItem(e, 13062) != 1 || e.char.Gold != 3000 || e.x != 67 || e.y != 63 {
							t.Errorf("buy %+v", w.sotEntry(e))
							return
						}
						reject(buy)
					}
					route = sotDMarina
					want[1] = 2000
				}
				if !run(proto.AssistTaskControl{ID: route}) || !nearSOT(e, sotStops[1][10], 1) || !slices.Equal(floors, want) || countItem(e, 2584) != 1 || !run(proto.AssistTaskControl{ID: name, ConfirmItems: []int{2584}}) {
					t.Errorf("arrival %v %+v", floors, w.sotEntry(e))
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("journey")
			}
			<-w.Leave(id, cl)
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
			w.Do(func() {
				e := w.players[id]
				checkSOTCaveSave(t, w, e, 10)
				wantGold := 5000 - 2000*boolInt(mode != "walk")
				if mode == "skip" {
					wantGold = 1999
				}
				if e.char.Gold != wantGold || countItem(e, 13042) != boolInt(mode != "group") || countItem(e, 13062) != boolInt(mode != "skip") {
					t.Error("cost after reload")
				}
			})
		})
	}
}

// A village restart must not repeat the flight or the purchase. Use
// the saves produced by the two shared tasks, without a test-side save.
func TestSOTDTenthVillageReload(t *testing.T) {
	checkSOTVillageReload(t, 10, 13062, sotMarinaPurchase, sotDMarina)
}
func TestSOTDFinalVillageReload(t *testing.T) {
	t.Run("sa", func(t *testing.T) { checkSOTVillageReload(t, 12, 13061, sotSaFinalBuy, sotDSaFinal) })
	t.Run("marina", func(t *testing.T) { checkSOTVillageReload(t, 12, 13062, sotMarinaFinalBuy, sotDMarinaFinal) })
	t.Run("prize", func(t *testing.T) { checkSOTVillageReload(t, 13, 13062, sotPrizeBuy, sotDPrizeVillage) })
}
func checkSOTVillageReload(t *testing.T, step, ticket int, buy, walk string) {
	t.Helper()
	from := sotStops[1][step-1]
	village := sotFlightFor(1, step, ticket)
	stone := 2574 + step
	routeBid := sotMarinaQuest
	if step >= 12 {
		routeBid = sotFinalLegs[walk].quest
	}
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: from.floor, x: from.x, y: from.y + 1})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e.char.Level = 90
		e.char.Gold = 50000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, id := range []int{stone, village.group, ticket} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		w.itemsChanged(e)
		w.aiActors.nextTick = w.now().Add(time.Hour)
		offer := w.sotEntry(e)
		w.chooseResidentIntent(e)
		if residentSelectedBid(e.aiActor.resident.intent).Quest != offer.ID || !w.stepResidentSelectedSkill(e) || e.assistTask == nil {
			t.Error("flight")
			return
		}
		w.advanceAssistTask(e, e.assistTask)
		w.stepResidentSharedAssist(e)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("flight")
	}
	for phase, want := range []string{buy, routeBid} {
		if !w.Flush(8 * time.Second) {
			t.Fatal("save timeout")
		}
		w = New(g, db, w.log, 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Fatal(err)
		}
		if e.floor != village.floor || countItem(e, stone) != 1 || countItem(e, village.group) != 1 || countItem(e, ticket) != phase || e.char.Gold != 50000-2000*phase {
			t.Fatalf("phase %d floor %d gold %d single %d", phase, e.floor, e.char.Gold, countItem(e, ticket))
		}
		w.stepAIResident(e)
		if bid := residentSelectedBid(e.aiActor.resident.intent); bid.Quest != want {
			t.Fatalf("phase %d got %s want %s", phase, bid.Quest, want)
		}
		if phase == 1 {
			if e.aiActor.resident.script == nil || e.aiActor.resident.script.entryID != walk {
				t.Fatal("walk after purchase")
			}
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for tick := 0; tick < 60 && e.assistTask != nil; tick++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, e.assistTask)
			w.stepResidentSharedAssist(e)
		}
	}
}
