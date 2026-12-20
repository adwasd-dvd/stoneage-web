package world

import (
	"strconv"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 交易：对方没开"交易"不行；开了就直接打开；放道具与石币、两边锁定再确定后交换；取消。
func TestTrade(t *testing.T) {
	w, db, g := setup(t)
	ca, cla := petOwner(t, w, db, "seller", 10, 60)
	cb, clb := petOwner(t, w, db, "buyer", 10, 60)
	a, b := int(ca.ID), int(cb.ID)
	var potion *data.ItemDef
	for _, d := range g.Items {
		if d.UseFunc == "ITEM_useRecovery" && !d.VanishDrop && !strings.HasPrefix(d.Name, "*") && (potion == nil || d.ID < potion.ID) {
			potion = d
		}
	}
	bag := data.EquipSlots
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		eb.x, eb.y = ea.x+MOVE[ea.dir][0], ea.y+MOVE[ea.dir][1]
		ea.inv[bag] = w.newItem(potion)
		ea.char.Gold, eb.char.Gold = 500, 100
	})
	w.Trade(a, "request", 0, 0)
	if !strings.Contains(fmtMsgs(cla.take()), "真是抱歉，对方不愿意跟你交易！") {
		t.Fatal("对方没开交易应被拒绝")
	}
	w.SetFlags(b, fsParty|fsTrade)
	w.Trade(a, "request", 0, 0)
	if _, ok := find[*proto.TradeOpen](clb.take()); !ok {
		t.Fatal("对方应打开交易窗口")
	}
	w.Trade(a, "item", bag, 0)
	w.Trade(a, "gold", 0, 200)
	if msgs := clb.take(); len(msgs) < 2 {
		t.Fatalf("对方应看到道具与石币：%v", fmtMsgs(msgs))
	}
	w.Trade(a, "ok", 0, 0) // 还没锁定，不算
	w.Trade(a, "lock", 0, 0)
	w.Trade(b, "lock", 0, 0)
	w.Trade(a, "ok", 0, 0)
	w.Trade(b, "ok", 0, 0)
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		if ea.trade != nil || eb.trade != nil || ea.inv[bag] != nil || eb.char.Gold != 300 || ea.char.Gold != 300 {
			t.Errorf("应交换完：%v %d %d", ea.inv[bag], ea.char.Gold, eb.char.Gold)
		}
		found := false
		for _, it := range eb.inv {
			found = found || it != nil && it.ID == potion.ID
		}
		if !found {
			t.Error("买家应拿到道具")
		}
	})
	if !strings.Contains(fmtMsgs(cla.take()), "交易ＯＫ！") {
		t.Error("应说交易ＯＫ")
	}
	clb.take()
	// 取消
	w.Trade(a, "request", 0, 0)
	w.Trade(b, "cancel", 0, 0)
	w.Do(func() {
		if w.players[a].trade != nil {
			t.Error("取消后不该还在交易")
		}
	})
	if !strings.Contains(fmtMsgs(cla.take()), "buyer将交易取消了！") {
		t.Error("应说对方取消了")
	}
}

func TestMilestoneMarefiaTrade(t *testing.T) {
	w, db, game := setup(t)
	king := transNPC(t, w)
	seller, _ := petOwner(t, w, db, "mm-seller", 140, 80)
	buyer, _ := petOwner(t, w, db, "mm-buyer", 140, 80)
	a, b := int(seller.ID), int(buyer.ID)
	mm := enemyPet(t, w, 1479, 79, seller.ID)
	mm.Alloc = [4]int{50, 50, 50, 50}
	target := enemyPet(t, w, petEnemy(t, game, 2).ID, 80, buyer.ID)
	target.Alloc = [4]int{22, 23, 11, 23}
	slot := -1
	w.Do(func() {
		s, p := w.players[a], w.players[b]
		p.x, p.y = s.x+MOVE[s.dir][0], s.y+MOVE[s.dir][1]
		slot = w.addPet(s, mm)
		p.setEventDone(4)
		for _, ev := range transNeedEvents {
			p.setEventDone(ev)
		}
		p.char.Gold = 200
	})
	w.SetFlags(b, fsParty|fsTrade)
	w.Trade(a, "request", 0, 0)
	w.Trade(a, "pet", slot, 0)
	w.Trade(b, "gold", 0, 100)
	for _, cmd := range []string{"lock", "ok"} {
		w.Trade(a, cmd, 0, 0)
		w.Trade(b, cmd, 0, 0)
	}
	w.Do(func() {
		p := w.players[b]
		received := w.marefia(p, 0)
		if received == nil || received.Owner != buyer.ID || received.Alloc != mm.Alloc || p.char.Gold != 100 || w.players[a].pets.Pets[slot] != nil {
			t.Error("trade or ownership")
			return
		}
		for _, ev := range []int{0, 69, 70} {
			if ev != 0 {
				p.setEventDone(ev)
			}
			w.transTalk(p, king)
			if p.window == nil || p.window.petTrans == nil {
				t.Error("lost pet route")
				return
			}
			w.petTransReply(p, king, p.window, BtnNext, "")
			if p.window == nil || (p.window.seq == seqPetTransSelect) != (ev == 70) || (ev != 70 && p.window.seq != seqPetTransEnd) || p.char.Trans != 0 || w.marefia(p, 0) != received {
				t.Error("eligibility changed", ev)
			}
			if ev == 70 {
				targetSlot := w.addPet(p, target)
				if targetSlot < 0 {
					t.Error("missing target slot")
					return
				}
				for _, reply := range []struct {
					button int
					input  string
				}{{BtnYes, ""}, {0, strconv.Itoa(targetSlot + 1)}, {BtnYes, ""}} {
					if p.window == nil || p.window.petTrans == nil {
						t.Error("missing confirmation")
						return
					}
					w.petTransReply(p, king, p.window, reply.button, reply.input)
				}
				if target.Trans != 1 || target.Level != 1 || p.pets.Pets[targetSlot] != target || p.char.Trans != 0 || p.char.Level != 140 || !p.eventNow(71) || w.marefia(p, 0) != nil {
					t.Error("pet-only blessing after transfer")
				}
			}
			p.window = nil
		}
	})
}
