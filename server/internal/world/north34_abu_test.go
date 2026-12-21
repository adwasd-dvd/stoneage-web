package world

import (
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"strconv"
	"strings"
	"testing"
)

func buyMarinaReturn(t *testing.T, w *World, cl *fakeClient, id int) {
	buyNorthFare(t, w, cl, id, sotShop(12, 2000), 1)
}
func buyNorthFare(t *testing.T, w *World, cl *fakeClient, id int, spec sotFeatherShop, count int) {
	t.Helper()
	var npc int
	exChar(w, id, func(e *entity) {
		n := w.sotReplacement(e, spec).shop
		if n == nil || e.floor != spec.floor || w.hasItem(e, spec.item) {
			t.Error("no fare needed or unavailable")
			return
		}
		south35Walk(w, e, spec.goal)
		w.face(e, n)
		npc = n.id
	})
	cl.take()
	w.Talk(id, npc)
	menu, ok := find[*proto.ShopWindow](cl.take())
	if !ok || menu.Mode != "menu" {
		t.Fatal("feather shop")
	}
	w.NpcWindowReply(id, npc, menu.Seq, 0, "1")
	list, ok := find[*proto.ShopWindow](cl.take())
	if !ok || len(list.Items) == 0 || list.Items[0].Price != 2000 {
		t.Fatal("fare price")
	}
	w.NpcWindowReply(id, npc, list.Seq, 0, "1|"+strconv.Itoa(count))
	exChar(w, id, func(e *entity) {
		if w.countItem(e, spec.item) != count {
			t.Error("fare", spec.item, w.countItem(e, spec.item), w.freeBagSlots(e))
		}
	})
}

func northAbuPlayer(t *testing.T, w *World, cl *fakeClient, id, home int, reload func(), gold int) {
	t.Helper()
	if home == 2006 {
		w.ReturnHome(id)
		reload()
		exChar(w, id, func(e *entity) {
			south35Walk(w, e, fishingCircuit.leaveHome[0])
			south35Walk(w, e, aiWaypoint{x: 65, y: 58})
		})
	} else {
		slot := -1
		exChar(w, id, func(e *entity) { slot = residentFreightFeatherItemSlot(e, 13062) })
		if slot < 0 {
			t.Fatal("missing Marina fare")
		}
		w.ItemUse(id, slot, 0)
	}
	reload()
	exChar(w, id, func(e *entity) {
		if e.char.Gold != gold || e.floor != 2000 || e.x != 65 || e.y != 58 || w.hasItem(e, 13062) || !walkAbu(t, w, e, abuFromMarina) {
			t.Error("approach", e.floor, e.x, e.y, e.char.Gold)
		}
	})
	if t.Failed() {
		return
	}
	finishAbuPlayer(t, w, cl, id, reload, 2415)
	reload()
	exChar(w, id, func(e *entity) {
		if e.floor != 2000 || !w.hasItem(e, 2448) || w.countItem(e, 2415) != 1 || w.countItem(e, abuWater) != 1 || len(parsePool(e.char.Pool)) != 1+boolInt(home == 2006) {
			t.Error("lost award on return")
		}
	})
	if !t.Failed() {
		northIslandPlayer(t, w, cl, id, reload)
	}
}

func checkAbuKnowledge(t *testing.T, w *World, e *entity) {
	t.Helper()
	check := func(want string) {
		t.Helper()
		entry := w.playerTrainingEntry(e, w.importedAssistRoutes[abuToShop])
		if !strings.Contains(entry.Purpose, want) {
			t.Error(entry.Purpose, want)
		}
	}
	check("100 石币")
	n := w.abuCounter(e)
	if n == nil {
		t.Error("no counter")
		return
	}
	old := n.npc
	cp := *old
	cp.Arg = "ChangeItemCost:101|" + cp.Arg
	n.npc = &cp
	check("未确认")
	n.npc = old
	gold := e.char.Gold
	e.char.Gold = 99
	check("石币不足")
	e.char.Gold = gold
	inv := e.inv
	copyInv := *inv
	e.inv = &copyInv
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			e.inv[i] = w.newItem(w.game.Items[2448])
		}
	}
	check("背包已满")
	e.inv[data.EquipSlots] = w.newItem(w.game.Items[abuWater])
	check("已有")
	e.inv = inv
}
