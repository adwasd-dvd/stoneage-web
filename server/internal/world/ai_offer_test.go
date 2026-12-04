package world

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

type fixedOfferModel string

func (m fixedOfferModel) Reply(context.Context, string, string) (string, error) {
	return string(m), nil
}

func openTestAIQuote(t *testing.T, w *World, cl *fakeClient, id int, n *entity, question string) *proto.NpcWindow {
	t.Helper()
	cl.take()
	w.Talk(id, n.id)
	menu, ok := findWindow(cl.take(), "select")
	if !ok {
		t.Fatal("AI menu missing")
	}
	w.NpcWindowReply(id, n.id, menu.Seq, 0, "2")
	input, ok := findWindow(cl.take(), "wideinput")
	if !ok {
		t.Fatal("AI input missing")
	}
	w.NpcWindowReply(id, n.id, input.Seq, BtnOK, question)
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if win, ok := findWindow(cl.take(), "widemessage"); ok {
			if win.Buttons != BtnYesNo {
				t.Fatalf("expected confirmation, got %q", win.Text)
			}
			return win
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("AI quote confirmation missing")
	return nil
}

func TestAIBulkCheckout(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "ItemShop", "ss_1001_17_13")
	c, cl := besideNPC(t, w, db, "aibulk", n)
	id := int(c.ID)
	d := NewAIDialogue(fixedOfferModel(`{"reply":"可以批购。","action":"bulk","itemId":0,"quantity":3,"discount":10}`), n.floor, n.name, "普通商店。")
	if err := d.SetOfferPolicy(AIOfferPolicy{Bulk: &AIBulkPolicy{Minimum: 3, MaxDiscount: 15}}); err != nil {
		t.Fatal(err)
	}
	var total int
	w.Do(func() {
		w.UseAIDialogue(context.Background(), d)
		w.players[id].char.Gold = 10000
		total = max(1, w.shopGoods(n.npc.Arg)[0].price*90/100) * 3
	})
	win := openTestAIQuote(t, w, cl, id, n, "批发三件能打折吗？")
	if !strings.Contains(win.Text, fmt.Sprint(total)) {
		t.Fatalf("wrong quote: %s", win.Text)
	}
	w.Do(func() {
		if p := w.players[id]; p.char.Gold != 10000 || w.countItem(p, 0) != 0 {
			t.Error("quoting alone changed inventory")
		}
	})
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	w.Do(func() {
		if p := w.players[id]; p.char.Gold != 10000-total || w.countItem(p, 0) != 3 {
			t.Errorf("purchase did not settle exactly once: %d gold, %d items", p.char.Gold, w.countItem(p, 0))
		}
	})
	next := openTestAIQuote(t, w, cl, id, n, "再买三件。")
	if next.Seq == win.Seq {
		t.Fatal("different quotes reused sequence")
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	w.Do(func() { w.players[id].char.Gold = total - 1 })
	w.NpcWindowReply(id, n.id, next.Seq, BtnYes, "")
	w.Do(func() {
		if p := w.players[id]; p.char.Gold != total-1 || w.countItem(p, 0) != 3 {
			t.Errorf("purchase went through after balance changed")
		}
	})
}

func TestAIGuardPayment(t *testing.T) {
	for _, action := range []string{"passGold", "passItem"} {
		t.Run(action, func(t *testing.T) {
			w, db, g := setup(t)
			n := findNPC(t, w, "NPCEnemy", "sb_dbt.arg")
			c, cl := besideNPC(t, w, db, "aigate"+action, n)
			id := int(c.ID)
			h := data.Hometowns[0]
			step, ok := walkableStep(g, g.Floors[h.Floor], h.X, h.Y)
			if !ok {
				t.Fatal("no walkable test destination")
			}
			dest := [3]int{h.Floor, h.X + MOVE[step][0], h.Y + MOVE[step][1]}
			d := NewAIDialogue(fixedOfferModel(fmt.Sprintf(`{"reply":"可以通行。","action":"%s"}`, action)), n.floor, n.name, "允许为当前任务提供免战通行。")
			const event, itemID = 299, 2
			if err := d.SetOfferPolicy(AIOfferPolicy{Pass: &AIPassPolicy{Gold: 50, ItemID: itemID, ItemCount: 1, Event: event, To: dest}}); err != nil {
				t.Fatal(err)
			}
			w.Do(func() {
				w.UseAIDialogue(context.Background(), d)
				p := w.players[id]
				p.setEventNow(event)
				p.char.Gold = 100
				if w.addItem(p.inv, w.newItem(g.Items[itemID])) < 0 {
					t.Error("fixture inventory full")
				}
			})
			win := openTestAIQuote(t, w, cl, id, n, "可以交换免战通行吗？")
			w.NpcWindowReply(id, n.id, win.Seq, BtnNo, "")
			w.Do(func() {
				if p := w.players[id]; p.eventDone(event) || p.char.Gold != 100 || w.countItem(p, itemID) != 1 {
					t.Error("declining changed payment or flags")
				}
			})
			win = openTestAIQuote(t, w, cl, id, n, "我想交换免战通行。")
			w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
			w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
			wantGold, wantItems := 100, 1
			if action == "passGold" {
				wantGold = 50
			} else {
				wantItems = 0
			}
			w.Do(func() {
				p := w.players[id]
				if p.char.Gold != wantGold || w.countItem(p, itemID) != wantItems ||
					p.eventNow(event) || !p.eventDone(event) || [3]int{p.floor, p.x, p.y} != dest || p.fight != nil {
					t.Errorf("incorrect pass result: gold=%d items=%d done=%v pos=%d/%d/%d", p.char.Gold, w.countItem(p, itemID), p.eventDone(event), p.floor, p.x, p.y)
				}
			})
		})
	}
}
