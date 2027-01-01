package world

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// Manuscript 35: buy in Jaja (1009), deposit (1057), return to
// the record point after the seventh floor (171, 2529), draw (2532). Keep the Karuta ticket on deposit until the second return.
func TestSouth35RecordReturn(t *testing.T) {
	if os.Getenv("STONEAGE_SHARED_TEST_LIBRARY") == "" {
		t.Skip("requires scripts")
	}
	w, db, g := setup(t)
	account, err := db.CreateAccount(t.Context(), "jajarecord", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCharacter(t.Context(), store.Character{AccountID: account.ID, Name: "jajarecord", Sprite: 100000, Level: 1, Hometown: 1, Floor: 3000, X: 94, Y: 95})
	if err != nil {
		t.Fatal(err)
	}
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	at := func(x, y int, fn string) int {
		var npc int
		exChar(w, id, func(e *entity) {
			for _, n := range w.floors[e.floor] {
				if n.x == x && n.y == y && n.npc != nil && n.npc.Function == fn && !n.hidden() {
					npc = n.id
					break
				}
			}
		})
		if npc == 0 {
			t.Fatalf("missing %s %d,%d", fn, x, y)
		}
		return npc
	}
	exChar(w, id, func(e *entity) {
		if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 1
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[307], 125, battle.EnemySlot(0)), e.char.ID)
		pet.Skills[0], pet.VariableAI, pet.HP = 626, 10000, w.petMaxHP(pet)
		e.pets.Pets[0], e.pets.Battle = pet, 0
		e.char.Charm = 100
		w.petsChanged(e)
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[13064]), w.newItem(g.Items[13066])})
		w.addItem(e.inv, w.newItem(g.Items[13071]))
		e.dir = 3
	})
	shop := at(94, 94, "ItemShop")
	w.Talk(id, shop)
	w.NpcWindowReply(id, shop, windowWire2799(t, w, id, shop, seqShopStart, -1), 0, "1")
	w.NpcWindowReply(id, shop, windowWire2799(t, w, id, shop, seqShopBuy, -1), 0, "1|1")
	exChar(w, id, func(e *entity) {
		if w.countItem(e, 13063) != 1 || e.char.Gold != 48000 {
			t.Error("buy")
		}
		south35Walk(w, e, aiWaypoint{x: 107, y: 110, exitFloor: 3009})
		if e.floor == 3009 {
			south35Walk(w, e, aiWaypoint{x: 18, y: 41})
		}
		if e.floor != 3009 || e.x != 18 || e.y != 41 {
			t.Errorf("deposit approach %d %d,%d", e.floor, e.x, e.y)
		}
		e.dir = 3
	})
	deposit := at(18, 40, "PoolItemShop")
	cl.take()
	w.Talk(id, deposit)
	w.NpcWindowReply(id, deposit, seqPoolStart, 0, "1")
	list, ok := find[*proto.ShopWindow](cl.take())
	if !ok {
		t.Fatal("deposit list")
	}
	windowWire2799(t, w, id, deposit, seqPoolPool, list.Seq)
	for _, item := range list.Items {
		if item.Info == g.Items[13063].Memo && !item.Sealed && item.Price == 50 {
			w.NpcWindowReply(id, deposit, list.Seq, 0, itoa(item.Slot))
			break
		}
	}
	w.NpcWindowReply(id, deposit, windowWire2799(t, w, id, deposit, seqPoolPool, -1), 0, "0")
	w.NpcWindowReply(id, deposit, seqPoolStart, 0, "4")
	use := func(dest int) {
		var slot int
		exChar(w, id, func(e *entity) { slot, _ = w.playerHeldFeather(e, dest) })
		if slot < 0 {
			t.Fatalf("missing feather to %d panics %d", dest, w.Panics())
		}
		w.ItemUse(id, slot, 0)
	}
	use(3300)
	reward := &dragonRewards[0]
	exChar(w, id, func(e *entity) {
		pool := parsePool(e.char.Pool)
		if e.floor != 3300 || len(pool) != 3 || pool[0].ID != 13064 || pool[1].ID != 13066 || pool[2].ID != 13063 || w.hasItem(e, 13063) || e.char.Gold != 47950 {
			t.Errorf("before hunt %d %d %d", e.floor, len(pool), e.char.Gold)
			return
		}
		if !dragonStart(t, w, e, reward) {
			return
		}
		runGemTest(t, w, e, 0)
		dragonSettlement(t, w, e, reward, 47950)
		if e.floor != 20807 {
			t.Error("missing seventh floor")
		}
		if _, why := w.dragonReturnSlot(e); why == "" {
			t.Error("remote ticket")
		}
		if a := w.southNext(e, southEight); a.id != "" || !strings.Contains(a.hint, "记录点") {
			t.Error(a)
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("dragon")
	}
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
	drawAtRecord := func(slots ...string) {
		t.Helper()
		w.ReturnHome(id)
		exChar(w, id, func(e *entity) {
			if e.floor != 2006 || e.x != 20 || e.y != 16 || w.hasItem(e, 13063) {
				t.Error("return to fishing record")
			}
		})
		reload()
		exChar(w, id, func(e *entity) {
			if e.floor != 2006 {
				t.Errorf("home %d", e.floor)
				return
			}
			south35Walk(w, e, fishingCircuit.leaveHome[0])
			if e.floor == 2000 {
				south35Walk(w, e, aiWaypoint{x: 73, y: 103, exitFloor: 2009})
			}
			if e.floor == 2009 {
				south35Walk(w, e, aiWaypoint{x: 16, y: 34})
			}
			if e.floor != 2009 || e.x != 16 || e.y != 34 {
				t.Errorf("withdraw approach %d %d,%d", e.floor, e.x, e.y)
			}
			e.dir = 5
		})
		draw := at(17, 34, "PoolItemShop")
		w.Talk(id, draw)
		w.NpcWindowReply(id, draw, seqPoolStart, 0, "2")
		for _, slot := range slots {
			w.NpcWindowReply(id, draw, windowWire2799(t, w, id, draw, seqPoolDraw, -1), 0, slot)
		}
		w.NpcWindowReply(id, draw, windowWire2799(t, w, id, draw, seqPoolDraw, -1), 0, "0")
		w.NpcWindowReply(id, draw, seqPoolStart, 0, "4")
	}
	karutaStored := func(e *entity) bool {
		pool := parsePool(e.char.Pool)
		return len(pool) == 2 && pool[0].ID == 13064 && pool[1].ID == 13066 && !w.hasItem(e, 13064)
	}
	drawAtRecord("3")
	use(3000)
	exChar(w, id, func(e *entity) {
		if e.floor != 3000 || e.x != 94 || e.y != 97 || w.hasItem(e, 13063) || !karutaStored(e) {
			t.Errorf("arrival %d %d,%d", e.floor, e.x, e.y)
			return
		}
		a, _ := w.haroEntry(e)
		cmd := proto.AssistTaskControl{ID: haroID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: 2000}
		task, out := w.startAssistTask(e, cmd)
		if task == nil {
			t.Error(out)
			return
		}
		runGemTest(t, w, e, 0)
		hints := 0
		for _, msg := range cl.take() {
			if chat, ok := msg.(*proto.ChatMsg); ok && strings.Contains(chat.Text, "寄放的奇喀喀羽毛") {
				hints++
			}
		}
		if hints != 1 || !strings.Contains(task.detail, "奇喀喀") {
			t.Errorf("hint %s", task.detail)
		}
		dragonSettlement(t, w, e, reward, 45950)
		if !e.eventDone(1) || !w.hasItem(e, 2427) || w.hasItem(e, 13069) {
			t.Error("herb")
		}
	})
	reload()
	exChar(w, id, func(e *entity) {
		dragonSettlement(t, w, e, reward, 45950)
		if !e.eventDone(1) || w.countItem(e, 2427) != 1 || w.hasItem(e, 13063) || !karutaStored(e) {
			t.Error("saved rewards")
		}
	})

	// Manuscript 35, lines 202–231 and 2980–3010.
	drawAtRecord("1", "1")
	use(4000)
	exChar(w, id, func(e *entity) {
		if e.floor != 4000 || w.countItem(e, 13066) != 1 || len(parsePool(e.char.Pool)) != 0 || w.hasItem(e, 13064) || e.char.Gold != 45950 {
			t.Error("flight to Karuta")
			return
		}
		south35Walk(w, e, aiWaypoint{x: 68, y: 58})
		e.dir = 3
	})
	if t.Failed() {
		t.FailNow()
	}
	var before int
	shop = at(68, 57, "ItemShop")
	w.Talk(id, shop)
	w.NpcWindowReply(id, shop, windowWire2799(t, w, id, shop, seqShopStart, -1), 0, "1")
	w.NpcWindowReply(id, shop, windowWire2799(t, w, id, shop, seqShopBuy, -1), 0, "1|1")
	reload()
	exChar(w, id, func(e *entity) {
		if w.countItem(e, 13064) != 1 || e.char.Gold != 43950 || len(parsePool(e.char.Pool)) != 0 {
			t.Error("replacement fare")
			return
		}
		w.Rules.EncounterRate = 0
		before = e.pets.freeCount()
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:goaya", ConfirmItems: []int{2414}, ConfirmTicket: true}); task == nil {
			t.Error(out)
			return
		}
		runGemTest(t, w, e, 0)
		if !e.eventDone(6) || e.pets.freeCount() != before-1 || w.countItem(e, 13064) != 1 || e.char.Gold != 43950 {
			t.Errorf("pet floor=%d gold=%d free=%d tickets=%d", e.floor, e.char.Gold, e.pets.freeCount(), w.countItem(e, 13064))
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	reload()
	exChar(w, id, func(e *entity) {
		if !e.eventDone(6) || e.pets.freeCount() != before-1 || w.countItem(e, 13064) != 1 || e.char.Gold != 43950 {
			t.Error("saved Goaya reward")
			return
		}
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2425, 2424, 2426}}); task == nil {
			t.Error(out)
			return
		}
		runGemTest(t, w, e, 0)
		checkMailReward(t, w, e)
	})
	reload()
	exChar(w, id, func(e *entity) {
		checkMailReward(t, w, e)
		if e.floor != 20401 || e.pets.freeCount() != before-1 || w.countItem(e, 13064) != 1 || e.char.Gold != 43950 {
			t.Errorf("saved mail floor=%d gold=%d", e.floor, e.char.Gold)
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	var slot int
	exChar(w, id, func(e *entity) {
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 1
		a := w.ranchEntry(e)
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: ranchID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true}); task == nil {
			t.Error(out)
			return
		}
		runRanchPayroll(t, w, e, &now, 20401, g.Battle.Skills[626])
		if t.Failed() {
			return
		}
		a, _ = w.janEntry(e)
		cmd := proto.AssistTaskControl{ID: janID, ConfirmTicket: true, ConfirmItems: a.MaterialIDs, GoldLimit: 2000}
		if task, _ := w.startAssistTask(e, cmd); task != nil || w.countItem(e, 13066) != 1 || e.char.Gold != 44400 {
			t.Error("unconfirmed Jan")
			return
		}
		cmd.ConfirmGold = true
		if task, out := w.startAssistTask(e, cmd); task == nil {
			t.Error(out)
			return
		}
		now = janAdvance(t, w, e, 0, 0)
		janCheckTickets(t, w, e, 42400, 0)
		slot = e.pets.free()
		base := clock
		offset := now.Sub(base())
		clock = func() time.Time { return base().Add(offset) }
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(1275, 2))
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("payroll to Jan")
	}
	cl.take()
	classicWalkReplay(t, w, id, 42400)("marlon-jan", 3400, 60, 50)
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/kikukuev")
	cl.take()
	deliverTiger(t, w, cl, id, n, data.EncountArea{}, 42400, true, 0, slot, true)
	reload()
	exChar(w, id, func(e *entity) {
		janCheckTickets(t, w, e, 42400, 0)
		checkSouthCarry(t, w, e, before)
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func checkSouthCarry(t *testing.T, w *World, e *entity, before int) {
	t.Helper()
	grapes := 0
	for i := 2451; i <= 2454; i++ {
		grapes += w.countItem(e, i)
	}
	if grapes != 1 || e.pets.freeCount() != before-1 || w.hasItem(e, 2456) || w.hasItem(e, 2589) || w.hasItem(e, 13064) || len(parsePool(e.char.Pool)) != 0 {
		t.Error("Marlon settlement")
	}
	for _, id := range []int{1206, 2414, 2427, 2593} {
		if countItem(e, id) != 1 {
			t.Errorf("lost item %d", id)
		}
	}
}
