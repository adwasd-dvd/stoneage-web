package world

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

type fixedOfferModel string

func (m fixedOfferModel) Reply(context.Context, string, string) (string, error) {
	return string(m), nil
}

type recordedOfferModel struct {
	fixedOfferModel
	requests chan string
}

func (m recordedOfferModel) Reply(ctx context.Context, instructions, input string) (string, error) {
	m.requests <- input
	return m.fixedOfferModel.Reply(ctx, instructions, input)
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
	model := recordedOfferModel{fixedOfferModel(`{"reply":"可以批购。","action":"bulk","itemId":0,"quantity":3,"discount":10}`), make(chan string, 3)}
	d := NewAIDialogue(model, n.floor, n.name, "普通商店。")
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
	if result, ok := findWindow(cl.take(), "widemessage"); !ok || !strings.Contains(result.Text, "交易未成立") || result.Seq != aiAgainSeq {
		t.Fatalf("expected a reply allowing further negotiation after losing funds: %#v", result)
	}
	w.Do(func() {
		if p := w.players[id]; p.char.Gold != total-1 || w.countItem(p, 0) != 3 {
			t.Errorf("purchase went through after balance changed")
		}
	})
	var saved store.Character
	var receipts []string
	key := d.memoryKey(w.Name, c.ID)
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		var err error
		saved, err = db.GetCharacter(context.Background(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		receipts = matchingAINPCReceipts(saved.AINPCReceipts, key)
		if len(receipts) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(receipts) != 1 || saved.Gold != 10000-total || !strings.Contains(receipts[0], fmt.Sprint(total)) {
		t.Fatalf("expected one saved receipt alongside the payment: %v, gold=%d", receipts, saved.Gold)
	}
	if len(matchingAINPCReceipts(saved.AINPCReceipts, d.memoryKey("other line", c.ID))) != 0 ||
		len(matchingAINPCReceipts(saved.AINPCReceipts, d.memoryKey(w.Name, c.ID+1))) != 0 ||
		len(matchingAINPCReceipts(saved.AINPCReceipts, aiProfileMemoryKey(w.Name, "other-npc", c.ID))) != 0 {
		t.Fatal("receipt leaked outside its line, NPC or player")
	}
	w.Leave(id, cl)
	w.Enter(saved, cl)
	w.Do(func() {
		p := w.players[id]
		w.placeOnFloor(p, n.floor, n.x+1, n.y, 2)
		// Exercise recall after the rolling dialogue window no longer contains the quote.
		p.aiTurns = map[string][]aiTurn{key: {
			{Question: "早上好"}, {Question: "天气怎么样"}, {Question: "最近忙吗"}, {Question: "村里有谁"},
		}}
	})
	expiring := openTestAIQuote(t, w, cl, id, n, "还记得上次买了什么吗？")
	<-model.requests
	<-model.requests
	var recall struct {
		Receipts []string `json:"settledAgreements"`
		Recent   []aiTurn `json:"recent"`
	}
	if err := json.Unmarshal([]byte(<-model.requests), &recall); err != nil ||
		len(recall.Receipts) != 1 || recall.Receipts[0] != receipts[0] ||
		len(recall.Recent) != aiMaxTurns || recall.Recent[0].Question != "早上好" {
		t.Fatalf("expected saved receipt in model input after login: %#v %v", recall, err)
	}
	w.Do(func() { w.players[id].window.aiOffer.expires = w.now() })
	w.NpcWindowReply(id, n.id, expiring.Seq, BtnYes, "")
	if result, ok := findWindow(cl.take(), "widemessage"); !ok || !strings.Contains(result.Text, "报价已过期") || result.Seq != aiAgainSeq {
		t.Fatalf("expected a reply allowing renegotiation after expiry: %#v", result)
	}
	w.Do(func() {
		p := w.players[id]
		if p.char.Gold != saved.Gold || w.countItem(p, 0) != 3 {
			t.Error("an expired confirmation changed the payment or inventory")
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
				if p := w.players[id]; p.eventDone(event) || p.char.Gold != 100 || w.countItem(p, itemID) != 1 || p.char.AINPCReceipts != "" {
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
				if receipts := matchingAINPCReceipts(p.char.AINPCReceipts, d.memoryKey(w.Name, c.ID)); len(receipts) != 1 ||
					!strings.Contains(receipts[0], "免战通行") {
					t.Errorf("expected one receipt for completed pass, got %v", receipts)
				}
			})
		})
	}
}

func TestAIGuardBarterAlternativesBindSelectedItemAndCount(t *testing.T) {
	w, db, game := setup(t)
	n := findNPC(t, w, "NPCEnemy", "sb_dbt.arg")
	c, cl := besideNPC(t, w, db, "aiguardbarter", n)
	id := int(c.ID)
	h := data.Hometowns[0]
	const event = 299
	policy := &AIPassPolicy{Event: event, To: [3]int{h.Floor, h.X, h.Y}, Items: []AIPassItem{{2, 1}, {4, 2}}}
	model := recordedOfferModel{fixedOfferModel(`{"reply":"用莱伊卡可以。","action":"passItem","itemId":4,"quantity":19}`), make(chan string, 2)}
	d := NewAIDialogue(model, n.floor, n.name, "守卫愿意收不同物品，但每次只收其中一种。")
	if err := d.SetOfferPolicy(AIOfferPolicy{Pass: policy}); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		w.UseAIDialogue(context.Background(), d)
		p := w.players[id]
		p.setEventNow(event)
		w.addItem(p.inv, w.newItem(game.Items[2]))
		for range 2 {
			w.addItem(p.inv, w.newItem(game.Items[4]))
		}
		for _, invalidID := range []int{0, 6} {
			if quote, _ := w.quoteAIOffer(p, n, aiDecision{Action: "passItem", ItemID: invalidID}); quote != nil {
				t.Errorf("an ambiguous or unknown choice got a quote: %d", invalidID)
			}
		}
	})
	quote := openTestAIQuote(t, w, cl, id, n, "我可以用莱伊卡斧头交换通行吗？")
	if !strings.Contains(quote.Text, "交付 2 个"+game.Items[4].Name) {
		t.Fatalf("confirmation did not show the configured item and count: %s", quote.Text)
	}
	w.Do(func() { policy.Items[1].Count = 1 })
	w.NpcWindowReply(id, n.id, quote.Seq, BtnYes, "")
	w.Do(func() {
		p := w.players[id]
		if p.eventDone(event) || w.countItem(p, 4) != 2 {
			t.Error("old quote accepted changed terms")
		}
	})
	retry := openTestAIQuote(t, w, cl, id, n, "那现在用一把莱伊卡斧头呢？")
	if !strings.Contains(retry.Text, "交付 1 个"+game.Items[4].Name) {
		t.Fatalf("new confirmation did not reflect the current price: %s", retry.Text)
	}
	w.NpcWindowReply(id, n.id, retry.Seq, BtnYes, "")
	w.Do(func() {
		p := w.players[id]
		if !p.eventDone(event) || w.countItem(p, 2) != 1 || w.countItem(p, 4) != 1 || p.floor != h.Floor {
			t.Error("the negotiated barter did not consume only the chosen item once")
		}
	})
}
