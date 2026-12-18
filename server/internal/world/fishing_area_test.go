package world

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestFishingAreaUsesPackClinicShopsAndRecordPoint(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set original and fishing area data directories")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	samugir := game.Floors[1000]
	samugirHospital := game.Floors[1005]
	samugirNPCs := game.NPCs[1000]
	samugirDoor, _ := game.WarpAt(1000, 80, 66)
	assertArenaNPCs := func() {
		for _, floor := range []int{1000, 2000, 3000, 4000} {
			var seller, guide, ranking bool
			for _, npc := range game.NPCs[floor] {
				if npc.Function == "SignBoard" && strings.HasPrefix(npc.Name, "竞技场前") {
					t.Errorf("arena information sign still loaded on %d", floor)
				}
				seller = seller || npc.Name == "门票贩卖员"
				guide = guide || npc.Name == "斗技场向导" && npc.Function == "WarpMan"
				ranking = ranking || npc.Name == "强者表" && npc.Function == "Duelranking"
			}
			if !seller || !guide || !ranking {
				t.Errorf("arena ticket seller, guide or ranking missing on %d", floor)
			}
		}
	}
	assertArenaNPCs()
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	const helmet, spiritMedicine = 20890, 1511
	if _, ok := game.FishingMarket.Prices[helmet]; ok || game.FishingMarket.BasePrice(helmet, game.Items[helmet].Cost) != 89000 {
		t.Error("the live helmet inherited the reference pack's pet skill can price")
	}
	if price, ok := game.FishingMarket.Prices[spiritMedicine]; !ok || price != 160 {
		t.Error("a matching reference medicine no longer retains its regional price")
	}
	assertArenaNPCs()
	door, ok := game.WarpAt(1000, 80, 66)
	if !ok || door != samugirDoor || game.Floors[1000] != samugir || game.Floors[1005] != samugirHospital ||
		!reflect.DeepEqual(game.NPCs[1000], samugirNPCs) {
		t.Fatal("applying the fishing area changed Samugir")
	}
	if _, ok := game.WarpAt(2000, 73, 92); ok {
		t.Error("old fishing clinic entrance still exists")
	}
	if _, ok := game.WarpAt(2000, 66, 81); ok {
		t.Error("invalid old pack entrance remained active")
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	visitor := newChar(t, db, "fishing-arena-test", 2000, 87, 77)
	visitor.Level, visitor.Gold = 21, 500
	client := &fakeClient{}
	w.Enter(visitor, client)
	w.MapReq(int(visitor.ID), 2000, 108, 82, 109, 86)
	if msg, ok := find[*proto.MapData](client.take()); !ok || msg.Walk != "2000" {
		t.Fatalf("east exit must advertise only the walkable portal: %+v", msg)
	}
	companion := newChar(t, db, "fishing-party-test", 2000, 70, 64)
	peerClient := &fakeClient{}
	w.Enter(companion, peerClient)
	w.Do(func() {
		p := w.players[int(visitor.ID)]
		var seller *entity
		var rankings int
		for _, n := range w.floors[2000] {
			switch n.name {
			case "门票贩卖员":
				seller = n
			case "强者表":
				if n.npc != nil && n.npc.Function == "Duelranking" {
					rankings++
				}
			}
		}
		if rankings != 2 {
			t.Errorf("expected both original duel ranking boards, got %d", rankings)
		}
		if seller == nil || seller.x != 87 || seller.y != 78 {
			t.Error("arena seller was removed or moved")
			return
		}
		w.talkNPC(p, seller)
		if win := p.window; win != nil && win.npc == seller.id && win.buttons&BtnYes != 0 {
			w.npcWindowReply(p.id, seller.id, win.seq, BtnYes, "")
		}
		if win := p.window; win != nil && win.npc == seller.id && win.buttons&BtnOK != 0 {
			w.npcWindowReply(p.id, seller.id, win.seq, BtnOK, "")
		}
		if w.exBagEntries(p, 2598) != 1 || p.char.Gold != 437 {
			t.Errorf("original paid ticket purchase failed: gold %d, tickets %d", p.char.Gold, w.exBagEntries(p, 2598))
		}
		var found int
		for _, n := range w.floors[2000] {
			if n.npc == nil || n.npc.Source != "scipt_plus/test2nd/test2nd.create" || n.npc.Function != "ItemShop" {
				continue
			}
			found++
			w.placeOnFloor(p, 2000, n.x-1, n.y, 0)
			client.take()
			w.talkNPC(p, n)
			menu, ok := find[*proto.ShopWindow](client.take())
			if !ok || menu.ID != n.id || menu.Mode != "menu" || len(menu.Items) != 0 {
				t.Errorf("clicking %s did not open the regular shop menu", n.name)
				continue
			}
			w.npcWindowReply(int(visitor.ID), n.id, menu.Seq, 0, "1")
			list, ok := find[*proto.ShopWindow](client.take())
			if !ok || list.ID != n.id || list.Mode != "buy" || len(list.Items) == 0 {
				t.Errorf("choosing buy did not open the purchase list for %s", n.name)
				continue
			}
			if p.char.Gold != 437 {
				t.Errorf("opening %s's purchase list changed the balance", n.name)
			}
			w.npcWindowReply(int(visitor.ID), n.id, list.Seq, 0, "0")
			menu, ok = find[*proto.ShopWindow](client.take())
			if !ok || menu.Mode != "menu" {
				t.Errorf("leaving the purchase list did not return to %s's menu", n.name)
				continue
			}
			w.npcWindowReply(int(visitor.ID), n.id, menu.Seq, 0, "2")
			sell, ok := find[*proto.ShopWindow](client.take())
			if !ok || sell.ID != n.id || sell.Mode != "sell" {
				t.Errorf("choosing sell did not open the sell list for %s", n.name)
				continue
			}
			w.npcWindowReply(int(visitor.ID), n.id, sell.Seq, 0, "0")
			menu, ok = find[*proto.ShopWindow](client.take())
			if !ok || menu.Mode != "menu" {
				t.Errorf("leaving the sell list did not return to %s's menu", n.name)
				continue
			}
			w.npcWindowReply(int(visitor.ID), n.id, menu.Seq, 0, "3")
			if _, ok := find[*proto.ShopWindow](client.take()); ok || p.window != nil {
				t.Errorf("choosing exit did not close %s's menu", n.name)
			}
			w.shopTalk(p, n, "hi")
			keywordList, ok := find[*proto.ShopWindow](client.take())
			if !ok || keywordList.ID != n.id || !reflect.DeepEqual(keywordList.Items, list.Items) {
				t.Errorf("clicking and saying the original keyword give different goods for %s", n.name)
			}
		}
		if found != 1 {
			t.Errorf("tested %d special fishing shops, want 1", found)
		}
		for _, floor := range []int{1000, 2000, 3000, 4000} {
			var shops int
			for _, n := range w.floors[floor] {
				if n.npc == nil || n.npc.Function != "ItemShop" ||
					(n.npc.Source != "genout/shop_nuke1.create" && n.name != "羽毛店商人") {
					continue
				}
				shops++
				goods := w.npcShopGoods(n)
				if len(goods) != 18 || goods[0].price != 2000 ||
					!strings.HasPrefix(goods[0].def.Argument, "0 "+strconv.Itoa(floor)+" ") {
					t.Errorf("unexpected feather selection for %s on %d", n.name, floor)
					continue
				}
				dests := map[string]bool{}
				for i, good := range goods[1:] {
					mode := strings.Fields(good.def.Argument)
					price := 7500
					if i >= 12 {
						price = 8000
					}
					if len(mode) != 4 || mode[0] != "1" || mode[1] == strconv.Itoa(floor) ||
						dests[good.def.Argument] || good.price != price || good.fame != -1 {
						t.Errorf("feather %d on %d has wrong destination, mode or price", good.def.ID, floor)
					}
					dests[good.def.Argument] = true
				}
			}
			if shops != 1 {
				t.Errorf("floor %d has %d feather shops, want 1", floor, shops)
			}
		}
		var transport *entity
		for _, npc := range w.floors[2000] {
			if npc.npc != nil && npc.npc.Function == "TrainingTransport" {
				transport = npc
				break
			}
		}
		if transport == nil || transport.x != 71 || transport.y != 64 || transport.name != "练级传送员" || transport.npc.Sprite != 16067 {
			t.Error("training transport did not replace the duplicate merchant")
			return
		}
		blocked := w.trainingTransportBlock(p, trainingTransportStops[4])
		if !strings.Contains(blocked, "达到 25 级后即可前往") || strings.ContainsRune(blocked, '\uFFFD') {
			t.Errorf("training transport level prompt is invalid: %q", blocked)
		}
		for _, stop := range trainingTransportStops {
			if _, ok := w.trainingTransportLanding(stop); !ok {
				t.Errorf("training stop %s does not land in its active encounter area", stop.name)
			}
		}
		w.placeOnFloor(p, 2000, 70, 64, 0)
		p.char.Level = 34 // Reproduce the reported boundary: six unlocked destinations must not hide later pages.
		client.take()
		w.talkNPC(p, transport)
		choices, ok := find[*proto.NpcWindow](client.take())
		if !ok || choices.Seq != trainingTransportMenu || !strings.Contains(choices.Text, "阿布洞窟一楼") ||
			!strings.Contains(choices.Text, "奇努伊海底通路（34 级起）") || choices.Buttons&BtnNext == 0 {
			t.Errorf("level-34 menu did not expose the next page after its first six destinations: %+v", choices)
			return
		}
		w.npcWindowReply(p.id, transport.id, choices.Seq, BtnNext, "")
		next, ok := find[*proto.NpcWindow](client.take())
		if !ok || !strings.Contains(next.Text, "福尔德南岸（38 级起）【未解锁】") || next.Buttons&BtnPrev == 0 {
			t.Errorf("training transport did not show its next page: %+v", next)
			return
		}
		w.npcWindowReply(p.id, transport.id, next.Seq, 0, "1")
		if p.window != nil || p.floor != 2000 {
			t.Error("training transport accepted a destination above the visitor's level")
			return
		}
		w.talkNPC(p, transport)
		choices, ok = find[*proto.NpcWindow](client.take())
		if !ok {
			t.Fatal("training transport did not reopen after a locked destination")
		}
		w.npcWindowReply(p.id, transport.id, choices.Seq, BtnNext, "")
		next, ok = find[*proto.NpcWindow](client.take())
		if !ok {
			t.Fatal("training transport did not reopen its second page")
		}
		w.npcWindowReply(p.id, transport.id, next.Seq, BtnPrev, "")
		choices, ok = find[*proto.NpcWindow](client.take())
		if !ok || !strings.Contains(choices.Text, "选择练级地点（1/3）") {
			t.Errorf("training transport did not return to first page: %+v", choices)
			return
		}
		w.npcWindowReply(p.id, transport.id, choices.Seq, 0, "7")
		if p.window != nil || p.floor != 2000 {
			t.Error("training transport accepted a selection outside the visible page")
		}
		w.talkNPC(p, transport)
		client.take()
		w.npcWindowReply(p.id, transport.id, choices.Seq, 0, "4")
		confirm, ok := find[*proto.NpcWindow](client.take())
		if !ok || confirm.Seq != trainingTransportConfirm || !strings.Contains(confirm.Text, "阿布洞窟一楼") {
			t.Errorf("training menu did not confirm the selected stop: %+v", confirm)
			return
		}
		w.placeOnFloor(p, 2000, 67, 63, 0)
		w.npcWindowReply(p.id, transport.id, confirm.Seq, BtnYes, "")
		if p.floor != 2000 {
			t.Error("training transport accepted a confirmation after the visitor walked away")
		}
		w.placeOnFloor(p, 2000, 70, 64, 0)
		w.talkNPC(p, transport)
		w.npcWindowReply(p.id, transport.id, choices.Seq, 0, "4")
		client.take()
		w.npcWindowReply(p.id, transport.id, confirm.Seq, BtnYes, "")
		landed, ok := find[*proto.EnterFloor](client.take())
		if !ok || landed.Floor != 10001 || landed.X != 34 || landed.Y != 17 || p.char.Gold != 437 {
			t.Errorf("training transport did not land at the selected encounter for free: %+v", landed)
		}
		w.placeOnFloor(p, 2000, 70, 64, 0)
		client.take()
		w.talkNPC(p, transport)
		choices, ok = find[*proto.NpcWindow](client.take())
		if !ok {
			t.Error("training transport did not reopen its location menu")
			return
		}
		w.npcWindowReply(p.id, transport.id, choices.Seq, 0, "4")
		confirm, ok = find[*proto.NpcWindow](client.take())
		if !ok || !strings.Contains(confirm.Text, "阿布洞窟一楼") || strings.ContainsRune(confirm.Text, '\uFFFD') {
			t.Errorf("training transport confirmation text is invalid: %+v", confirm)
			return
		}
		w.npcWindowReply(p.id, transport.id, confirm.Seq, BtnNo, "")
		client.take()
		if p.floor != 2000 || p.char.Gold != 437 {
			t.Error("declining the transport changed the visitor's location or currency")
		}
		member := w.players[int(companion.ID)]
		w.placeOnFloor(member, 2000, 70, 64, 0)
		member.char.Level = 15
		w.joinPartyMain(member, p)
		visitAbu := func() {
			w.talkNPC(p, transport)
			w.npcWindowReply(p.id, transport.id, trainingTransportMenu, 0, "4")
			w.npcWindowReply(p.id, transport.id, trainingTransportConfirm, BtnYes, "")
		}
		visitAbu()
		if p.floor != 2000 || member.floor != 2000 {
			t.Errorf("level gate moved party: leader floor %d, member floor %d", p.floor, member.floor)
		}
		member.char.Level = 16
		client.take()
		peerClient.take()
		visitAbu()
		for _, recipient := range []*fakeClient{client, peerClient} {
			landing, ok := find[*proto.EnterFloor](recipient.take())
			if !ok || landing.Floor != 10001 || landing.X != 34 || landing.Y != 17 {
				t.Errorf("party client missed the Abu encounter landing: %+v", landing)
			}
		}
		if p.party == nil || member.party != p.party {
			t.Error("transport separated the eligible party")
		}
		w.leaveParty(member, true)
		rates := map[int]int{
			1234: 35, 1235: 55, 1236: 90, 1237: 115, 1238: 150, 1239: 195,
			1734: 45, 2138: 150, 1572: 25, 1583: 75, 21679: 100, 21680: 200,
			21684: 800, 21720: 800,
		}
		for _, floor := range []int{1004, 2004, 3004, 4004} {
			var counter *entity
			for _, n := range w.floors[floor] {
				if n.npc != nil && isVillageMeatCounter(n) {
					counter = n
					break
				}
			}
			if counter == nil {
				t.Errorf("no native meat counter on floor %d", floor)
				continue
			}
			for id, want := range rates {
				if got, ok := w.npcSellPrice(counter, game.Items[id]); !ok || got != want {
					t.Errorf("floor %d hunting drop %d buyback = %d/%v, want %d", floor, id, got, ok, want)
				}
			}
			bagSlot := w.addItem(p.inv, w.newItem(game.Items[1583]))
			if bagSlot < 0 {
				t.Error("could not reserve a test inventory slot")
				continue
			}
			w.placeOnFloor(p, floor, counter.x-1, counter.y, 0)
			client.take()
			w.shopSellList(p, counter)
			window, ok := find[*proto.ShopWindow](client.take())
			if !ok {
				t.Errorf("the meat counter on %d did not send a sell menu", floor)
			} else {
				found := false
				for _, item := range window.Items {
					if item.Slot == bagSlot && item.Price == 75 && !item.Sealed {
						found = true
					}
				}
				if !found {
					t.Errorf("the sell menu on %d did not show the 75-stone algae quote", floor)
				}
			}
			gold := p.char.Gold
			if !w.shopSell(p, counter, strconv.Itoa(bagSlot)+"|1") || p.inv[bagSlot] != nil || p.char.Gold != gold+75 {
				t.Errorf("floor %d did not settle the sale at the displayed price", floor)
			}
		}
		for _, npcs := range w.floors {
			for _, n := range npcs {
				if n.npc == nil || n.npc.Function != "ItemShop" {
					continue
				}
				for _, good := range w.npcShopGoods(n) {
					if quote := rates[good.def.ID]; quote > 0 && good.price < quote {
						t.Errorf("%s sells hunting drop %d below the new buyback quote", n.name, good.def.ID)
					}
				}
			}
		}
	})
	w.Do(func() {
		if err := w.LoadAIActors(ctx, 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Elder = -1
		e := w.placeAIActor(p, 2000, 65, 58)
		if e == nil {
			t.Error("could not place a fishing resident")
			return
		}
		e.char.Gold = 5000
		for _, n := range w.floors[2000] {
			if n.name != "巫女" || n.npc == nil {
				continue
			}
			for i, good := range w.npcShopGoods(n) {
				if good.def.ID == 13062 && good.price == 2000 {
					w.placeOnFloor(e, 2000, 67, 63, 0)
					if !w.shopBuy(e, n, strconv.Itoa(i+1)+"|1") || e.char.Gold != 3000 {
						t.Error("native home feather purchase did not charge 2000 stone")
					}
					break
				}
			}
		}
		if e.char.Gold != 3000 {
			t.Error("pack witch did not sell the 2000-stone feather")
		}
		c := p.resident.circuit
		if c.enterClinic[0] != (aiWaypoint{x: 66, y: 82, exitFloor: 2005}) {
			t.Error("resident kept the old clinic door")
		}
		w.placeOnFloor(e, 2000, 65, 82, 0)
		e.stepTokens = 2
		w.walkAIResident(e, c.enterClinic[0])
		if e.floor != 2005 {
			t.Errorf("could not enter native clinic from pack entrance: floor %d", e.floor)
			return
		}
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp / 2
		for i := 0; i < 24 && chebyshev(e, &entity{x: 11, y: 8}) > 2; i++ {
			e.stepTokens = 2
			w.walkAIResident(e, c.nurse)
		}
		w.residentClinic(e)
		if e.char.HP >= 0 && e.char.HP < hp {
			t.Error("pack clinic did not heal through the native nurse")
		}
		for i := 0; i < 24 && e.floor == 2005; i++ {
			e.stepTokens = 2
			w.walkAIResident(e, c.leaveClinic[0])
		}
		if e.floor != 2000 {
			t.Error("resident could not leave the pack clinic")
		}
		w.startResidentScript(e, &activities.Script{ID: "blocked", Title: "复测", Code: [][]string{{"walkpos", "999", "999"}}})
		w.aiActors.scriptReviews = make(map[residentScriptFrame]time.Time)
		for range residentScriptRetries {
			w.retryResidentScript(e, "目标坐标不在当前地图上", "")
		}
		h := w.elderPos(e)
		if p.resident.script != nil || e.floor != h.Floor || e.x != h.X || e.y != h.Y {
			t.Error("blocked script did not return to the native record point")
		}
		w.placeOnFloor(e, 2005, 11, 9, 0)
		// Failed path searches are spaced by the resident scheduler. Its
		// first recovery replaces the entity after the walk has unwound.
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		miss := func() {
			now = now.Add(5 * time.Second)
			w.walkAIResident(e, aiWaypoint{x: 999, y: 999})
		}
		before := e.char.Gold
		for range 4 {
			miss()
		}
		if !w.finishResidentReentry(e) || p.entity == nil || p.entity == e {
			t.Error("repeated misses did not trigger safe reentry")
			return
		}
		e = p.entity
		if e.floor != 2005 || e.x != 11 || e.y != 9 || e.char.Gold != before {
			t.Error("clinic reentry changed position or balance")
			return
		}
		for range 4 {
			miss()
		}
		if e.floor != h.Floor || e.x != h.X || e.y != h.Y {
			t.Error("repeatedly blocked ordinary navigation did not return to the record point")
		}
		e.inv = &inventory{}
		for range 3 {
			w.addItem(e.inv, w.newItem(game.Items[1583]))
		}
		offer := w.residentMeatOffer(e, fishingCircuit.marketFloor, false)
		if offer.shop == nil || offer.count != 1 || offer.total != 75 {
			t.Errorf("expected the resident to sell surplus algae and keep two: %+v", offer)
			return
		}
		counter := residentCounter(offer.shop)
		w.placeOnFloor(e, offer.shop.floor, counter.x, counter.y, 0)
		gold := e.char.Gold
		if !w.sellResidentMeat(e) || e.char.Gold != gold+75 ||
			w.exBagEntries(e, 1583) != 2 || w.sellResidentMeat(e) {
			t.Error("resident did not settle the surplus sale and keep its crafting reserve")
		}
	})
}
