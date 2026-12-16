package world

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestFifthAnswer(t *testing.T) {
	w, db, g := setup(t)
	for _, tc := range []struct{ option, previous, want int }{{21, 0, 2516}, {21, 2515, 2516}, {21, 2516, 2516}, {19, 0, 2515}, {20, 0, 2516}} {
		t.Run(fmt.Sprintf("%d-%d", tc.option, tc.previous), func(t *testing.T) {
			n := findNPC(t, w, "ExChangeMan", fmt.Sprintf("giiru/event/ev28_%d", tc.option))
			c, cl := besideNPC(t, w, db, fmt.Sprintf("ans%d%d", tc.option, tc.previous), n)
			id := int(c.ID)
			exChar(w, id, func(p *entity) {
				p.setEventNow(28)
				if tc.previous != 0 {
					p.inv[42] = w.newItem(g.Items[tc.previous])
					w.itemsChanged(p)
				}
			})
			cl.take()
			ask := func(button int) {
				t.Helper()
				win, _ := exTalk(w, cl, id, n)
				if win == nil || win.Seq != seqExAccMain {
					t.Fatalf("expected question: %+v", win)
				}
				win, _ = exReply(w, cl, id, n, win, button)
				if button == BtnYes {
					if win == nil || win.Seq != seqExAccThankNew {
						t.Fatalf("expected confirmation: %+v", win)
					}
					exReply(w, cl, id, n, win, BtnOK)
				}
			}
			check := func(want int) {
				t.Helper()
				for _, item := range []int{0, 2515, 2516} {
					count := 0
					if item == want && want != 0 {
						count = 1
					}
					if have := exCount(w, id, item); have != count {
						t.Errorf("item %d: have %d, want %d", item, have, count)
					}
				}
			}
			ask(BtnNo)
			check(tc.previous)
			ask(BtnYes)
			check(tc.want)
			<-w.Leave(id, cl)
			if !w.Flush(5 * time.Second) {
				t.Fatal("save timeout")
			}
			row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(row, &fakeClient{})
			if g.Items[tc.want].DropAtLogout {
				check(0)
			} else {
				check(tc.want)
			}
		})
	}
}

// Both definitions are absent from the current pack. A legacy inventory
// may still contain the hand-in item, and must not lose it on confirmation.
func TestExchangeMissingFixedReward(t *testing.T) {
	w, db, g := setup(t)
	if g.Items[2745] != nil {
		t.Fatal("review restored quest reward")
	}
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/event20_2")
	c, cl := besideNPC(t, w, db, "letter", n)
	id := int(c.ID)
	exChar(w, id, func(p *entity) {
		p.char.Level = 80
		for _, bit := range []int{20, 21, 160} {
			p.setEventDone(bit)
		}
		p.setEventNow(161)
		p.inv[42] = &Item{ID: 2744}
	})
	cl.take()
	win, _ := exTalk(w, cl, id, n)
	if win == nil || win.Seq != seqExAccMain {
		t.Fatalf("expected offer: %+v", win)
	}
	win, _ = exReply(w, cl, id, n, win, BtnYes)
	if win == nil || win.Seq != seqExAccThankNew {
		t.Fatalf("expected confirmation: %+v", win)
	}
	_, msgs := exReply(w, cl, id, n, win, BtnOK)
	if exCount(w, id, 2744) != 1 || exCount(w, id, 2745) != 0 || !strings.Contains(fmtMsgs(msgs), "未扣除") {
		t.Fatalf("missing reward cost letter: %s", fmtMsgs(msgs))
	}
}

func TestExchangeFixedPreflight(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "giiru/event/ev28_21")
	c, cl := besideNPC(t, w, db, "preflight", n)
	exChar(w, int(c.ID), func(p *entity) {
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			p.inv[i] = w.newItem(g.Items[2515])
		}
		p.inv[data.EquipSlots].Pile = 2
		if w.exItemRoom(p, "DelItem:2515*1|GetItem:2516*1", 0, "") {
			t.Error("partial stack cannot make room")
		}
		if !w.exItemRoom(p, "DelItem:2515*2|GetItem:2516*1", 0, "") {
			t.Error("whole stack makes room")
		}
		p.char.Gold = 100
		for _, bad := range []string{"2516,", "2516,missing", "2516,2745", "2516*0", "2516*1x"} {
			def := *n.npc
			def.Arg = "EventNo:-1|TYPE:REQUEST|EVENT:ITEM=2515|DelStone:50|DelItem:2515|GetItem:" + bad + "|EventEnd"
			testNPC := *n
			testNPC.npc = &def
			cl.take()
			_, block, _, group, ok := w.exSelect(p, &testNPC, 0)
			if !ok || w.exEventAdd(p, &testNPC, 0, exState{}, block, group) || p.char.Gold != 100 || w.countItem(p, 2515) != data.BagSlots+1 || !strings.Contains(fmtMsgs(cl.take()), "未扣除") {
				t.Errorf("unsafe fixed reward %q", bad)
			}
		}
	})
}
