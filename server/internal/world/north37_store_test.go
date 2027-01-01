package world

import (
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestNorth37StorePlayer(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "sastore", 1000, 92, 99)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	seller := 0
	exChar(w, id, func(e *entity) {
		south35Walk(w, e, aiWaypoint{x: 93, y: 101})
		o := w.sotReplacement(e, sotShop(9, 1000))
		if o.shop == nil {
			return
		}
		seller = o.shop.id
		w.face(e, o.shop)
		e.char.Gold = 1999
		if w.buyActivityShopItem(e, o) || e.char.Gold != 1999 || w.hasItem(e, 13061) {
			t.Error("insufficient fare")
		}
		e.char.Gold = 3200
	})
	if seller == 0 {
		t.Fatal("missing seller")
	}
	w.Talk(id, seller)
	shop, ok := find[*proto.ShopWindow](cl.take())
	if !ok {
		t.Fatal("no shop")
	}
	w.NpcWindowReply(id, seller, windowWire2799(t, w, id, seller, seqShopStart, shop.Seq), 0, "1")
	buy, ok := find[*proto.ShopWindow](cl.take())
	if !ok || len(buy.Items) == 0 || buy.Items[0].Price != 2000 {
		t.Fatal("single ticket")
	}
	w.NpcWindowReply(id, seller, windowWire2799(t, w, id, seller, seqShopBuy, buy.Seq), 0, "1|1")
	cl.take()
	clerk := 0
	var slots []int
	exChar(w, id, func(e *entity) {
		south35Walk(w, e, aiWaypoint{x: 106, y: 91, exitFloor: 1009})
		south35Walk(w, e, aiWaypoint{x: 14, y: 14})
		for _, n := range w.floors[1009] {
			if n.x == 14 && n.y == 13 && n.npc != nil && n.npc.Function == "PoolItemShop" && !n.hidden() {
				clerk = n.id
				w.face(e, n)
				break
			}
		}
		if e.char.Gold != 1200 || w.countItem(e, 13061) != 1 {
			t.Error("fare")
		}
		for _, i := range []int{2688, 2689, 2690, 1052, 1357, 2421, 2415, 2697} {
			if poolable(g.Items[i]) != (i != 2415 && i != 2697) {
				t.Error("eligibility", i)
			}
			if i == 2689 || i == 2690 {
				continue
			}
			w.addItem(e.inv, w.newItem(g.Items[i]))
			for j, it := range e.inv {
				if it != nil && it.ID == i && poolable(g.Items[i]) && i != 2415 && i != 2697 {
					slots = append(slots, j+1)
				}
			}
		}
	})
	if len(slots) != 4 || clerk == 0 {
		t.Fatal("no clerk")
	}
	w.Talk(id, clerk)
	menu, ok := find[*proto.NpcWindow](cl.take())
	if !ok || menu.Seq != seqPoolStart {
		t.Fatal("no menu")
	}
	w.NpcWindowReply(id, clerk, menu.Seq, 0, "1")
	for _, slot := range slots {
		m, ok := find[*proto.ShopWindow](cl.take())
		if !ok || m.Mode != "pool" {
			t.Fatal("no deposit")
		}
		windowWire2799(t, w, id, clerk, seqPoolPool, m.Seq)
		quoted := false
		for _, it := range m.Items {
			if it.Slot == slot && !it.Sealed && it.Price == 50 {
				quoted = true
			}
		}
		if !quoted {
			t.Fatal("missing price")
		}
		w.NpcWindowReply(id, clerk, m.Seq, 0, strconv.Itoa(slot))
	}
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("save")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	exChar(w, id, func(e *entity) {
		pool := parsePool(e.char.Pool)
		for i, item := range []int{2688, 1052, 1357, 2421} {
			if i >= len(pool) || pool[i].ID != item || w.hasItem(e, item) {
				t.Error("stored item", item)
			}
		}
		if w.countItem(e, 13061) != 1 || len(pool) != len(slots) || e.char.Gold != 1200-50*len(slots) || !w.hasItem(e, 2415) || !w.hasItem(e, 2697) {
			t.Error(e.char.Gold, e.char.Pool)
		}
		south35Walk(w, e, aiWaypoint{x: 10, y: 25, exitFloor: 1000})
		if a := w.mineEntry(e); e.floor != 1000 || a.Reason != "" {
			t.Error(e.floor, e.x, e.y, a.Reason)
		}
	})
}

func TestNorth37StoreReturn(t *testing.T) {
	for _, name := range []string{"walk", "fly", "resident"} {
		t.Run(name, func(t *testing.T) {
			w, db, g := setup(t)
			gemLibrary(t, w)
			var before map[int]int
			run := func(e *entity) {
				if name == "resident" {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					gemLibrary(t, w)
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1200, 96, 75)
				}
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				for _, i := range []int{4, 9, 10, 11, 12, 38} {
					e.setEventDone(i)
				}
				for _, i := range []int{13041, 2415, 2697, 2421, 1052, 2688, 1357} {
					w.addItem(e.inv, residentExchangeItem(w, e, g.Items[i]))
				}
				if name == "fly" {
					w.addItem(e.inv, w.newItem(g.Items[13061]))
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: samugirStoreID}); task != nil || !w.hasItem(e, 13061) {
						t.Error("unconfirmed flight")
						return
					}
				}
				if isResident(e) {
					for w.freeBagSlots(e) > 5 {
						if w.addItem(e.inv, w.newItem(g.Items[1507])) < 0 {
							t.Error("bag")
							return
						}
					}
					ticket := w.addItem(e.inv, w.newItem(g.Items[13061]))
					if ticket < 0 {
						t.Error("ticket slot")
						return
					}
					if gap, _ := w.samugirMineGap(e); gap != 1 {
						t.Error("last ticket must free a slot", gap)
					}
					e.inv[ticket].Pile = 2
					if gap, _ := w.samugirMineGap(e); gap != 2 {
						t.Error("stack still occupies a slot", gap)
					}
					e.inv[ticket].Pile = 1
					for _, certificate := range []bool{false, true} {
						e.char.Gold = 1049
						extra := -1
						if certificate {
							e.char.Gold = 50000
							extra = w.addItem(e.inv, w.newItem(g.Items[2474]))
						}
						k := w.questKnowledgeFor(e, samugirStoreID)
						if k.Storage == nil || k.Storage.ID != "item-pool" || k.Storage.Gold != 50 || k.Storage.Affordable != (w.residentDiscretionaryGold(e) >= 50) {
							t.Errorf("resident storage facts %+v", k)
						}
						task := &playerAssistTask{state: "running", start: proto.AssistTaskControl{ID: samugirStoreID, ConfirmItems: []int{13061}}, plan: activities.Plan{ID: "samugir-store"}}
						e.assistTask = task
						w.stepSamugirStore(e, task)
						if k.Phase != "prepare" || e.assistTask != nil || e.floor != 1200 || !w.hasItem(e, 13061) {
							t.Errorf("invalid flight certificate=%v: %+v", certificate, k)
							return
						}
						if extra >= 0 {
							e.inv[extra] = nil
						}
					}
					e.inv[ticket] = nil
					e.char.Gold = 1049
					if k := w.questKnowledgeFor(e, samugirStoreID); k == nil || k.Phase != "prepare" || !strings.Contains(k.Next, "暂不寄放") {
						t.Errorf("unsafe store offer %+v", k)
					}
					if _, ok := w.residentStoreSlot(e); ok {
						t.Error("mining budget")
					}
					e.char.Gold = 50000
					for range itemPoolLimit(e) {
						e.char.Pool = poolString(append(parsePool(e.char.Pool), w.newItem(g.Items[13066])))
					}
					if _, ok := w.residentStoreSlot(e); ok {
						t.Error("full storage")
					}
					e.char.Pool = "invalid"
					if _, ok := w.residentStoreSlot(e); ok {
						t.Error("invalid storage")
					}
					e.char.Pool = poolString([]*Item{w.newItem(g.Items[13066])})
					slot := residentFreightFeatherItemSlot(e, 2421)
					e.inv[slot].Name = "马祖的矛"
					if got, _ := w.residentStoreSlot(e); got == slot {
						t.Error("renamed item")
					}
					e.inv[slot].Name = ""
					old := e.inv[slot]
					e.inv[slot] = w.newItem(g.Items[2474])
					if _, v := w.residentSamugirStore(e); v != 0 {
						t.Error("already certified")
					}
					e.inv[slot] = old
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != samugirStoreID || !w.runResidentScoredAction(e, bid) {
						a, v := w.residentSamugirStore(e)
						t.Errorf("bid %+v %v %v", bid, a.Reason, v)
						return
					}
				} else {
					a := w.samugirStoreEntry(e)
					if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}); task == nil {
						t.Error(out)
						return
					}
				}
				guide := w.assistHelpPlan(e, e.assistTask)
				k := guide.QuestKnowledge
				if k == nil || !strings.Contains(k.Next, "1000 石币") || !strings.Contains(k.Next, "保留团票") {
					t.Errorf("missing advice %+v", k)
					return
				}
				if isResident(e) {
					if !strings.Contains(k.Next, "下一件寄放") || !strings.Contains(k.Next, "腾 1 格") || !strings.Contains(k.Next, "预计 50 石币") {
						t.Error(k.Next)
					}
				} else if a := w.samugirStoreCatalog(e); a.Purpose != k.Next || !strings.Contains(a.Purpose, "自行逐件确认") || (name == "fly") != (k.Phase == "flight") {
					t.Error(a.Purpose)
				}
				runGemTest(t, w, e, 0)
				if guide.matches(w.assistHelpPlan(e, &playerAssistTask{plan: activities.Plan{ID: "samugir-store"}})) {
					t.Error("stale travel advice")
				}
				if !w.hasItem(e, 13041) || w.hasItem(e, 13061) || !w.hasItem(e, 2415) || !w.hasItem(e, 2697) {
					t.Error("inventory")
				}
				if isResident(e) {
					if e.floor != 1000 || w.hasItem(e, 2421) || len(parsePool(e.char.Pool)) != 2 || e.char.Gold != 49950 {
						t.Error("resident store", e.floor, e.char.Gold)
						return
					}
					before = residentScriptItemCounts(e)
					w.saveAIActor(e)
				} else if e.floor != 1009 || e.x != 14 || e.y != 14 || e.char.Gold != 50000 || !w.hasItem(e, 2421) {
					t.Error(e.floor, e.x, e.y, e.char.Gold)
				}
			}
			if name != "resident" {
				c := newChar(t, db, "storeback", 1200, 96, 75)
				w.Enter(c, &fakeClient{})
				exChar(w, int(c.ID), run)
			} else {
				// Run without a background resident tick between snapshot and reload.
				w = New(g, db, w.log, 1)
				defer close(w.saves)
				defer w.Flush(8 * time.Second)
				run(nil)
				if t.Failed() || !w.Flush(8*time.Second) {
					t.Fatal("resident save")
				}
				next := New(g, db, w.log, 1)
				defer close(next.saves)
				defer next.Flush(8 * time.Second)
				if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				gemLibrary(t, next)
				next.EnableAIResidentExpeditions()
				a := next.aiActors.profiles[aiCompanionProfiles]
				next.startAIResident(a)
				e := a.entity
				if e == nil || e.floor != 1000 {
					t.Fatal("resident landing")
				}
				pool := parsePool(e.char.Pool)
				if len(pool) != 2 || pool[0].ID != 13066 || pool[1].ID != 2421 || next.hasItem(e, 2421) || e.char.Gold != 49950 || next.freeBagSlots(e) < 6 || !maps.Equal(before, residentScriptItemCounts(e)) {
					t.Fatalf("resident reload before=%v after=%v free=%d", before, residentScriptItemCounts(e), next.freeBagSlots(e))
				}
				if mineStart(t, next, e) {
					runGemTest(t, next, e, 0)
					if next.countItem(e, 2474) != 1 || e.char.Gold != 48950 || len(parsePool(e.char.Pool)) != 2 {
						t.Error("mining", e.floor, e.char.Gold)
					}
				}
			}
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
