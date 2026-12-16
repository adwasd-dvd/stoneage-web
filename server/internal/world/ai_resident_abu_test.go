package world

import (
	"encoding/json"
	"fmt"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestNorthCounter(t *testing.T) {
	for _, tc := range []struct {
		floor, x, y, id, idx int
		key, word            string
	}{{10007, 37, 24, 2400, 1, "ss_10007_38_24", "给我力量吧神圣之水啊发出耀眼的光芒吧"}, {10408, 28, 25, 11950, 18, "ss_10408_28_24", "买"}} {
		w, db, _ := setup(t)
		price := map[int]int{2400: 100, 11950: 26}[tc.id]
		c := newChar(t, db, "counter", tc.floor, tc.x, tc.y)
		c.Level, c.Gold = 80, 5000
		cl := &fakeClient{}
		w.Enter(c, cl)
		id := int(c.ID)
		n := findNPC(t, w, "ItemShop", tc.key)
		w.Do(func() {
			p := w.players[id]
			w.placeOnFloor(p, tc.floor, tc.x, tc.y, 0)
			w.face(p, n)
		})
		cl.take()
		if tc.id == 2400 {
			w.Chat(id, "near", "买", 0, 3)
			if _, ok := find[*proto.ShopWindow](cl.take()); ok {
				t.Fatal("ordinary keyword opened the spring")
			}
		}
		w.Chat(id, "near", tc.word, 0, 3)
		menu, ok := find[*proto.ShopWindow](cl.take())
		if !ok || menu.Mode != "buy" || len(menu.Items) < tc.idx || menu.Items[tc.idx-1].Price != price {
			t.Fatal("missing quoted item", tc.floor)
		}
		w.Do(func() {
			player := w.players[id]
			player.char.Gold = price - 1
			if w.shopBuy(player, n, fmt.Sprintf("%d|1", tc.idx)) || player.char.Gold != price-1 || w.countItem(player, tc.id) != 0 {
				t.Error("unaffordable order accepted")
			}
			player.char.Gold = 5000
		})
		w.NpcWindowReply(id, n.id, menu.Seq, 0, fmt.Sprintf("%d|1", tc.idx))
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("save")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, &fakeClient{})
		w.Do(func() {
			p := w.players[id]
			if p.char.Gold != 5000-price || w.countItem(p, tc.id) != 1 {
				t.Error("lost purchase", tc.floor)
			}
		})
	}
}
func TestNorthCounterResident(t *testing.T) {
	w, db, _ := setup(t)
	var key string
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold, p.char.Vital = 32, 4000, 50
		key = p.key
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		offer := w.residentSupplyAt(e, fishingCircuit.gearShopFloor, false)
		if offer.shop == nil {
			t.Error("no spirit shop")
			return
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
		if !w.startResidentSupplyScript(e) {
			t.Error("cannot buy spirit")
			return
		}
		runResidentSupply(t, w, e)
		w.placeOnFloor(e, 10408, 28, 25, 0)
		e.char.Gold = 5000
		if !w.residentScriptShop(e, "buy", []string{"双子草", "1"}) || e.char.Gold != 4974 || w.countItem(e, 11950) != 1 {
			t.Error("herb purchase")
		}
		w.placeOnFloor(e, 10007, 37, 24, 0)
		if w.residentScriptShop(e, "buy", []string{"阿布的水", "1"}) {
			t.Error("ordinary script bypassed password")
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		mp := e.char.MP
		if w.buyAbuWater(e, mp) {
			t.Error("full MP")
		}
		e.char.MP = 0
		e.char.Gold = 99
		if w.buyAbuWater(e, mp) || e.char.Gold != 99 {
			t.Error("insufficient gold")
		}
		e.char.Gold = 4974
		e.window = &npcWindow{kind: "message"}
		win := e.window
		if w.buyAbuWater(e, mp) || win != e.window {
			t.Error("interrupted open window")
		}
		e.window = nil
		e.aiActor.resident.returning = true
		if w.buyAbuWater(e, mp) {
			t.Error("interrupted return")
		}
		e.aiActor.resident.returning = false
		w.placeOnFloor(e, 10007, 36, 24, 0)
		if w.buyAbuWater(e, mp) {
			t.Error("remote purchase")
		}
		w.placeOnFloor(e, 10007, 37, 24, 0)
		w.stepAIResident(e)
		if w.countItem(e, 2400) != 1 || e.char.Gold != 4874 || e.window != nil || w.buyAbuWater(e, mp) {
			t.Errorf("water purchase gold=%d mp=%d max=%d spirit=%t free=%d need=%d adaptive=%t window=%v", e.char.Gold, e.char.MP, mp, w.residentHasHealingSpirit(e), w.freeBagSlots(e), w.energyShortfall(e, mp), w.aiActors.adaptiveTraining, e.window)
		}
	})
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	raw, err := db.GetKV(t.Context(), key)
	var state aiActorSave
	if err != nil || json.Unmarshal([]byte(raw), &state) != nil || state.Gold != 4874 {
		t.Fatal("saved balance", state.Gold)
	}
	inv := parseInventory(state.Items)
	for _, id := range []int{11950, 2400} {
		if w.countItem(&entity{inv: inv}, id) != 1 {
			t.Error("missing saved purchase", id)
		}
	}
}
