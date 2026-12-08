package world

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestNativeEquipmentDragRequiresInventoryBetweenSlots(t *testing.T) {
	w, db, _ := setup(t)
	c, client := petOwner(t, w, db, "equipment drag", 80, 100)
	id := int(c.ID)
	const bag = data.EquipSlots
	const first, second = data.SlotDeco1, data.SlotDeco2
	giveItem(w, id, 1975)
	w.ItemMove(id, bag, first)

	check := func(wantMessage string, wantFirst, wantSecond int) {
		t.Helper()
		if wantMessage != "" {
			messages := client.take()
			rejection, _ := find[*proto.ChatMsg](messages)
			inventory, _ := find[*proto.Inventory](messages)
			if rejection == nil || rejection.Text != wantMessage || inventory == nil {
				t.Fatalf("missing refusal or inventory refresh, expected %q", wantMessage)
			}
		}
		w.Do(func() {
			e := w.players[id]
			for slot, want := range map[int]int{first: wantFirst, second: wantSecond} {
				for _, inv := range []*inventory{e.inv, parseInventory(e.char.Items)} {
					got := 0
					if it := inv[slot]; it != nil {
						got = it.ID
					}
					if got != want {
						t.Errorf("slot %d contains item %d, want %d", slot, got, want)
					}
				}
			}
		})
	}

	client.take()
	w.ItemMove(id, first, second)
	check("无法移动该项物品。", 1975, 0)
	w.ItemMove(id, first, bag)
	check("", 0, 0)
	w.ItemMove(id, bag, second)
	check("", 0, 1975)

	giveItem(w, id, 1350)
	w.ItemMove(id, bag, first)
	check("", 1350, 1975)
	w.Leave(id, client)
	if !w.Flush(3 * time.Second) {
		t.Fatal("could not save equipped items")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, client)
	client.take()
	w.ItemMove(id, second, first)
	check("无法交换此两项物品。", 1350, 1975)
}

func TestNativePetLevelRingsOnEquipmentAndReload(t *testing.T) {
	w, db, game := setup(t)
	const bag = data.EquipSlots
	for _, ring := range []int{1975, 20130} {
		t.Run(fmt.Sprint(ring), func(t *testing.T) {
			def := game.Items[ring]
			if def == nil || def.AttachFunc != "ITEM_WearEquip" || def.DetachFunc != "ITEM_ReWearEquip" {
				t.Fatalf("native equipment callbacks missing for ring %d", ring)
			}
			c, client := petOwner(t, w, db, fmt.Sprintf("ring%d", ring), 20, 100)
			id := int(c.ID)
			giveItem(w, id, ring)
			check := func(want bool) {
				t.Helper()
				w.Do(func() {
					e := w.players[id]
					fighter := w.playerFighter(e, 0)
					if fighter.PickAllPets != want || w.canCareForPet(e, &Pet{Level: 41}) != want ||
						!w.canCareForPet(e, &Pet{Level: 40}) {
						t.Errorf("incorrect ring eligibility, expected active=%v", want)
					}
				})
			}
			check(false)
			w.ItemMove(id, bag, data.SlotDeco1)
			check(true)
			w.ItemMove(id, data.SlotDeco1, bag)
			check(false)
			w.ItemMove(id, bag, data.SlotDeco2)
			w.Leave(id, client)
			if !w.Flush(3 * time.Second) {
				t.Fatal("could not save the equipped ring")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, client)
			check(true)

			w.Do(func() {
				e := w.players[id]
				target := enemyFighter(w, petEnemy(t, game, 1), 26, 10)
				target.HP = 1
				w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
				fighter := e.fight.b.F[e.fight.slot]
				if battle.CaptureRate(fighter, target) <= 0 {
					t.Error("the ring did not lift the wild-capture level gate")
				}
				target.Seed.Capture = false
				if battle.CaptureRate(fighter, target) != 0 {
					t.Error("ring bypassed the native capturable flag")
				}
				target.Seed.Capture, target.Seed.TempNo = true, 962
				if e.fight.b.CanCapture(fighter, target) {
					t.Error("ring bypassed the receipt requirement")
				}
				w.setDur(e, e.fight, e.inv[:], data.SlotDeco2, def, 0, false)
				if fighter.PickAllPets || battle.CaptureRate(fighter, target) != 0 {
					t.Error("destroyed ring still granted the capture privilege")
				}
				w.endBattle(e.fight.room, 0)
			})
			check(false)
		})
	}
}

func TestNativePetLevelRingOnGroundTradeAndVendor(t *testing.T) {
	w, db, game := setup(t)
	seller, sc := petOwner(t, w, db, "high level seller", 80, 100)
	buyer, bc := petOwner(t, w, db, "ring buyer", 20, 100)
	sid, bid := int(seller.ID), int(buyer.ID)
	w.Do(func() {
		s, b := w.players[sid], w.players[bid]
		w.placeOnFloor(b, s.floor, s.x+1, s.y, 1)
		s.dir = 5
		b.char.Gold = 1000
	})
	slot := givePet(t, w, sid, petEnemy(t, game, 1), 41)
	giveItem(w, bid, 20130)
	w.SetFlags(bid, fsTrade)
	w.Trade(sid, "request", 0, 0)
	if _, ok := find[*proto.TradeOpen](bc.take()); !ok {
		t.Fatal("expected a trade with the buyer")
	}
	sc.take()
	w.Trade(sid, "pet", slot, 0)
	if !strings.Contains(fmtMsgs(sc.take()), "无法照顾") {
		t.Fatal("normal trade did not enforce buyer level")
	}
	w.Trade(bid, "cancel", 0, 0)

	w.Vendor(sid, "open", "", nil, nil, nil)
	w.Vendor(sid, "set", "资格测试", []int{1}, []int{slot}, []int{100})
	w.Vendor(bid, "open", "", nil, nil, nil)
	w.Vendor(bid, "buy", "", nil, []int{0}, nil)
	if !strings.Contains(fmtMsgs(bc.take()), "无法照顾") {
		t.Fatal("vendor accepted a pet above the buyer's level limit")
	}
	w.Vendor(sid, "close", "", nil, nil, nil)

	w.ItemMove(bid, data.EquipSlots, data.SlotDeco1)
	w.Trade(sid, "request", 0, 0)
	w.Trade(sid, "pet", slot, 0)
	if _, ok := find[*proto.TradePet](bc.take()); !ok {
		t.Fatal("wearing the ring did not allow the pet to be offered")
	}
	w.Trade(bid, "cancel", 0, 0)
	w.Vendor(sid, "open", "", nil, nil, nil)
	w.Vendor(sid, "set", "资格测试", []int{1}, []int{slot}, []int{100})
	w.Vendor(bid, "open", "", nil, nil, nil)
	w.Vendor(bid, "buy", "", nil, []int{0}, nil)
	if !strings.Contains(fmtMsgs(bc.take()), "买下了") {
		t.Fatal("wearing the ring did not allow the vendor purchase")
	}
	w.Vendor(sid, "close", "", nil, nil, nil)

	w.Do(func() {
		b := w.players[bid]
		pet := b.pets.Pets[0]
		if pet == nil || pet.Level != 41 || b.char.Gold != 900 {
			t.Error("the vendor must settle the correct pet and price")
			return
		}
		w.removePet(b, 0)
		w.putGround(b.floor, b.x, b.y, "pet", pet.Name, pet.Sprite, &ground{pet: pet, owner: b.char.ID})
	})
	w.ItemMove(bid, data.SlotDeco1, data.EquipSlots)
	w.PickUp(bid, -1)
	if !strings.Contains(fmtMsgs(bc.take()), "无法照顾") {
		t.Fatal("bare character picked up a pet over the level cap")
	}
	w.ItemMove(bid, data.EquipSlots, data.SlotDeco1)
	w.PickUp(bid, -1)
	if !strings.Contains(fmtMsgs(bc.take()), "拾获") {
		t.Fatal("wearing the ring did not allow ground pickup")
	}
}
