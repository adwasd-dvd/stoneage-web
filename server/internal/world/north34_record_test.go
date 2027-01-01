package world

import (
	"strconv"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// Manuscript 34 returns to the record point after mining. At the fishing
// village the shop exit leads straight to the start of the Meng route.
func TestNorth34Record(t *testing.T)     { north34Record(t, false, false) }
func TestNorth34MailPlayer(t *testing.T) { north34Record(t, true, false) }
func TestNorth34CPlayer(t *testing.T)    { north34Record(t, true, true) }
func north34Record(t *testing.T, mail, dragon bool) {
	for _, at := range []struct{ home, floor, x, y, dir, nx, ny int }{
		{2006, 2009, 16, 34, 5, 17, 34},
		{7407, 7407, 16, 6, 3, 16, 4},
		{7119, 7119, 15, 8, 3, 15, 6},
		{7203, 7203, 6, 11, 3, 6, 9},
		{7305, 7305, 16, 18, 5, 17, 18},
	} {
		t.Run(strconv.Itoa(at.home), func(t *testing.T) {
			w, db, g := setup(t)
			gemLibrary(t, w)
			account, err := db.CreateAccount(t.Context(), "northrecord", "pw", "")
			if err != nil {
				t.Fatal(err)
			}
			c, err := db.CreateCharacter(t.Context(), store.Character{AccountID: account.ID, Name: "northrecord", Sprite: 100000, Level: 1, Hometown: 1, Floor: at.floor, X: at.x, Y: at.y})
			if err != nil {
				t.Fatal(err)
			}
			id, cl := int(c.ID), &fakeClient{}
			w.Enter(c, cl)
			reload := func() {
				t.Helper()
				<-w.Leave(id, cl)
				if !w.Flush(8*time.Second) || w.Panics() != 0 {
					t.Fatal("persistence")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, cl)
			}
			var clerk int
			exChar(w, id, func(e *entity) {
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				if dragon {
					northDragonHandIn(t, w, e)
					w.placeOnFloor(e, at.floor, at.x, at.y, at.dir)
				}
				e.dir = at.dir
				if at.home != 2006 {
					for k, h := range g.Elders {
						if h.Floor == at.home {
							e.char.Elder = k
							break
						}
					}
				}
				var pool []*Item
				for _, n := range []int{13066, 13061, 13062, 13072, 13070, 13062, 13068} {
					pool = append(pool, w.newItem(g.Items[n]))
				}
				if mail {
					for _, id := range []int{13072, 13061} {
						pool = append(pool, w.newItem(g.Items[id]))
					}
				}
				e.char.Pool = poolString(pool)
				for _, n := range w.floors[at.floor] {
					if n.npc != nil && n.npc.Function == "PoolItemShop" && n.x == at.nx && n.y == at.ny && !n.hidden() {
						clerk = n.id
						break
					}
				}
			})
			if dragon {
				reload()
				cl.take()
			}
			if clerk == 0 {
				t.Fatal("counter")
			}
			drawAfterFirstDeposit(t, w, cl, id, clerk, 13061)
			var slot int
			exChar(w, id, func(e *entity) { slot, _ = w.playerHeldFeather(e, 1000) })
			if slot < 0 {
				t.Fatal("Samugir ticket")
			}
			w.ItemUse(id, slot, 0)
			exChar(w, id, func(e *entity) {
				checkNorthNext(t, w, e, northTen, mineID)
				if e.floor != 1000 || !mineStart(t, w, e) {
					t.Error("mine start")
					return
				}
				if runGemTest(t, w, e, 0) != 1 {
					t.Error("rock")
				}
				mineEnd(t, w, e)
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("mine")
			}
			counter := func() {
				w.ReturnHome(id)
				reload()
				exChar(w, id, func(e *entity) {
					if e.floor != at.home {
						t.Errorf("record %d", e.floor)
						return
					}
					if e.floor == 2006 {
						south35Walk(w, e, fishingCircuit.leaveHome[0])
					}
					if e.floor == 2000 {
						south35Walk(w, e, aiWaypoint{x: 73, y: 103, exitFloor: 2009})
					}
					if e.floor == at.floor {
						south35Walk(w, e, aiWaypoint{x: at.x, y: at.y})
					}
					if e.floor != at.floor || e.x != at.x || e.y != at.y {
						t.Errorf("counter %d %d,%d", e.floor, e.x, e.y)
					}
					e.dir = at.dir
				})
				cl.take()
			}
			counter()
			drawAfterFirstDeposit(t, w, cl, id, clerk, 13062, 13072, 13070)
			reload()
			cost := 0
			if at.home != 2006 {
				cost = 2000
				exChar(w, id, func(e *entity) { slot, _ = w.playerHeldFeather(e, 2000) })
				if slot < 0 {
					t.Fatal("Marina ticket")
				}
				w.ItemUse(id, slot, 0)
			}
			exChar(w, id, func(e *entity) {
				if at.home == 2006 {
					south35Walk(w, e, aiWaypoint{x: 10, y: 26, exitFloor: 2000})
				}
				checkNorthNext(t, w, e, northTen, mengID)
				if e.floor != 2000 || w.mengEntry(e).GoldBudget != cost || !mengStart(t, w, e) {
					t.Errorf("meng start %d %d,%d", e.floor, e.x, e.y)
					return
				}
				if runGemTest(t, w, e, 0) != 2 {
					t.Error("guards")
				}
			})
			reload()
			exChar(w, id, func(e *entity) { checkNorth34End(t, w, e, 49000-cost, true, mail) })
			counter()
			drawAfterFirstDeposit(t, w, cl, id, clerk, 13062, 13068)
			reload()
			exChar(w, id, func(e *entity) { slot, _ = w.playerHeldFeather(e, 1100) })
			if slot < 0 {
				t.Fatal("Kao ticket")
			}
			w.ItemUse(id, slot, 0)
			reload()
			exChar(w, id, func(e *entity) { checkNorthNext(t, w, e, northTen, sadonID); north34Sadon(t, w, e) })
			reload()
			exChar(w, id, func(e *entity) { north34EndSadon(t, w, e, 49000-cost, mail) })
			if mail {
				exChar(w, id, func(e *entity) {
					checkNorthNext(t, w, e, northTen, marjuApproachID)
					a := w.marjuApproachEntry(e)
					if a.Reason == "" || a.Progress != "萨顿已交件" || a.GoldBudget != 0 {
						t.Error("missing transfer guidance")
					}
				})
				counter()
				drawAfterFirstDeposit(t, w, cl, id, clerk, 13072)
				exChar(w, id, func(e *entity) { slot = residentFreightFeatherItemSlot(e, 13062) })
				w.Talk(id, clerk)
				w.NpcWindowReply(id, clerk, seqPoolStart, 0, "1")
				w.NpcWindowReply(id, clerk, windowWire2799(t, w, id, clerk, seqPoolPool, -1), 0, strconv.Itoa(slot+1))
				w.NpcWindowReply(id, clerk, windowWire2799(t, w, id, clerk, seqPoolPool, -1), 0, "0")
				w.NpcWindowReply(id, clerk, seqPoolStart, 0, "4")
				cl.take()
				drawAfterFirstDeposit(t, w, cl, id, clerk, 13061)
				reload()
				exChar(w, id, func(e *entity) { slot = residentFreightFeatherItemSlot(e, 13072) })
				w.ItemUse(id, slot, 0)
				reload()
				exChar(w, id, func(e *entity) { startNorthMail(t, w, e) })
				reload()
				plan, _ := playerAssistPlan(playerQuestPrefix + marjuPlan)
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: playerQuestPrefix + marjuPlan, ConfirmGold: true, GoldLimit: 2000, ConfirmItems: plan.Reward.SpendItems})
				confirmNorthFlights(t, w, id)
				reload()
				cost += 2000
				exChar(w, id, func(e *entity) {
					checkNorthMail(t, w, e, 46950-cost, true)
					if !t.Failed() {
						startNorthAxe(t, w, e)
					}
				})
				if t.Failed() {
					return
				}
				reload()
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: playerQuestPrefix + yamPlan, ConfirmItems: []int{2416, 2423}})
				confirmNorthFlights(t, w, id)
				reload()
				exChar(w, id, func(e *entity) {
					checkNorthNext(t, w, e, northTen, northFlower)
					checkNorthAxe(t, w, e, 42950-cost)
					if at.home != 7407 {
						checkNorthWell(t, w, e)
					}
				})
				if at.home == 7407 && !t.Failed() {
					northFlowerPlayer(t, w, cl, id, clerk, at.home, counter, reload, 42950-cost)
					return
				}
				if !t.Failed() {
					finishPlayerWell(t, w, id, cl, reload, 42950-cost, at.home == 2006)
					if !t.Failed() {
						northFlowerPlayer(t, w, cl, id, clerk, at.home, counter, reload, 42950-cost-26*boolInt(at.home == 2006))
					}
				}
			}
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func checkNorth34End(t *testing.T, w *World, e *entity, gold int, onward, mail bool) {
	t.Helper()
	mengEndGold(t, w, e, gold)
	pool := parsePool(e.char.Pool)
	if len(pool) != 1+2*boolInt(onward)+2*boolInt(mail) || pool[0].ID != 13066 || onward && (pool[1].ID != 13062 || pool[2].ID != 13068) || w.hasItem(e, 13061) || w.hasItem(e, 13072) || w.countItem(e, 2474) != 1 || w.countItem(e, 2477) != 1 {
		t.Errorf("post-Meng tickets or mining rewards %v pool=%d", residentScriptItemCounts(e), len(pool))
	}
}

func north34Sadon(t *testing.T, w *World, e *entity) {
	t.Helper()
	if e.floor != 1100 || e.x != 48 || e.y != 91 || w.hasItem(e, 13068) {
		t.Error("Kao arrival", e.floor, e.x, e.y)
		return
	}
	north37Continue(t, w, e, 14)
}

func north34EndSadon(t *testing.T, w *World, e *entity, gold int, mail bool) {
	t.Helper()
	sadonEndCheck(t, w, e, gold)
	pool := parsePool(e.char.Pool)
	if len(pool) != 1+2*boolInt(mail) || pool[0].ID != 13066 || w.hasItem(e, 13068) {
		t.Error("tickets")
	}
	for _, id := range []int{13062, 2474, 2477, 1052, 1357, 2421} {
		if w.countItem(e, id) != 1 {
			t.Error("lost reward or ticket", id)
		}
	}
}
