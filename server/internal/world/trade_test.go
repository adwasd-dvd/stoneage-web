package world

import (
	"strings"
	"testing"
	"time"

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
	buyer, cl := petOwner(t, w, db, "mm-buyer", 140, 80)
	a, b := int(seller.ID), int(buyer.ID)
	mm := enemyPet(t, w, 1479, 79, seller.ID)
	mm.LimitLevel, mm.Alloc = 79, [4]int{50, 50, 50, 50}
	target := enemyPet(t, w, petEnemy(t, game, 2).ID, 80, buyer.ID)
	target.Alloc = [4]int{22, 23, 11, 23}
	sellerTarget := enemyPet(t, w, petEnemy(t, game, 2).ID, 80, seller.ID)
	slot, oldSeq := -1, 0
	w.Do(func() {
		s, p := w.players[a], w.players[b]
		w.placeOnFloor(s, king.floor, king.x+1, king.y, 2)
		slot = w.addPet(s, mm)
		s.pets.Battle = w.addPet(s, sellerTarget)
		for _, flag := range []int{4, 69, 70} {
			s.setEventDone(flag)
		}
		if !w.selectPetBlessing(s, battlePetBlessing(s, king, sellerTarget, mm)) {
			t.Error("seller confirmation unavailable")
			return
		}
		oldSeq = s.window.clientSeq()
		s.dir = 0
		w.placeOnFloor(p, s.floor, s.x+MOVE[s.dir][0], s.y+MOVE[s.dir][1], 2)
		p.setEventDone(4)
		for _, ev := range transNeedEvents {
			p.setEventDone(ev)
		}
		s.char.Gold, p.char.Gold = 0, 200
		w.flushQuests(p)
	})
	if t.Failed() {
		return
	}
	w.SetFlags(b, fsParty|fsTrade)
	w.Trade(a, "request", 0, 0)
	w.Trade(a, "pet", slot, 0)
	w.Trade(b, "gold", 0, 100)
	for _, cmd := range []string{"lock", "ok"} {
		w.Trade(a, cmd, 0, 0)
		w.Trade(b, cmd, 0, 0)
	}
	// A reply from before the sale cannot transfer the seller's
	// authorization or cause a fallback to character rebirth.
	w.NpcWindowReply(a, king.id, oldSeq, BtnYes, "")
	w.Do(func() {
		s, p := w.players[a], w.players[b]
		if s.pets.Pets[slot] != nil || s.char.Trans != 0 || s.eventNow(71) || sellerTarget.Trans != 0 ||
			s.char.Gold != 100 || p.char.Gold != 100 || p.eventDone(69) || p.eventDone(70) {
			t.Error("unexpected transfer or stale approval")
		}
	})
	<-w.Leave(b, cl)
	if !w.Flush(5 * time.Second) {
		t.Fatal("trade save")
	}
	reloaded, err := db.GetCharacter(t.Context(), buyer.AccountID, buyer.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(reloaded, cl)
	var confirm, targetSlot int
	w.Do(func() {
		p := w.players[b]
		received := w.marefia(p, 0)
		if received == nil || received.Owner != buyer.ID || received.Alloc != mm.Alloc || received.LimitLevel != 79 || p.char.Gold != 100 {
			t.Error("lost traded MM after reload")
			return
		}
		w.placeOnFloor(p, king.floor, king.x+1, king.y, 2)
		targetSlot = w.addPet(p, target)
		p.pets.Battle = targetSlot
		if targetSlot < 0 || !p.eventDone(4) || p.eventDone(69) || p.eventDone(70) {
			t.Error("unexpected buyer qualification")
			return
		}
		// Exercise the native refusal before and after the buyer completes
		// Shinzo. The remaining flags are fixtures, not a quest replay.
		for _, ev := range []int{69, 70} {
			if w.selectPetBlessing(p, battlePetBlessing(p, king, target, received)) || p.window != nil {
				t.Error("accepted missing quest", ev)
				return
			}
			w.transTalk(p, king)
			if p.window == nil || p.window.petTrans == nil {
				t.Error("lost pet route")
				return
			}
			w.petTransReply(p, king, p.window, BtnNext, "")
			if p.window == nil || p.window.seq != seqPetTransEnd || p.char.Trans != 0 || w.marefia(p, 0) != received {
				t.Error("eligibility changed", ev)
				return
			}
			w.dismissWindow(p)
			p.setEventDone(ev)
		}
		if !w.selectPetBlessing(p, battlePetBlessing(p, king, target, received)) ||
			w.marefia(p, 0) != received || target.Trans != 0 || p.eventNow(71) {
			t.Error("missing fresh buyer confirmation")
			return
		}
		confirm = p.window.clientSeq()
	})
	if t.Failed() {
		return
	}
	w.NpcWindowReply(b, king.id, confirm, BtnYes, "")
	w.Do(func() {
		p := w.players[b]
		if target.Trans != 1 || target.Level != 1 || p.pets.Pets[targetSlot] != target || p.char.Trans != 0 ||
			p.char.Level != 140 || !p.eventNow(71) || w.marefia(p, 0) != nil {
			t.Error("pet-only blessing after transfer")
		}
	})
}
