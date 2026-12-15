package world

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestQuizExchangeTicketDraw(t *testing.T) {
	w, db, g := setup(t)
	for _, floor := range []int{810, 850} {
		t.Run(fmt.Sprint(floor), func(t *testing.T) {
			var n *entity
			w.Do(func() {
				for _, e := range w.floors[floor] {
					if e.npc != nil && e.npc.Function == "ExChangeMan" && e.x == 27 && e.y == 16 {
						n = e
						break
					}
				}
			})
			if n == nil {
				t.Fatal("quiz ticket exchange not loaded")
			}
			pool, _ := data.ArgField(n.npc.Arg, "GetRandItem")
			entries := strings.Split(pool, ",")
			if len(entries) != 13 || entries[1] != "" || g.Items[0] == nil {
				t.Fatalf("review quiz data: %q", pool)
			}
			c, cl := besideNPC(t, w, db, fmt.Sprintf("quiz%d", floor), n)
			id := int(c.ID)
			exChar(w, id, func(e *entity) {
				e.char.Level = 70
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					e.inv[i] = w.newItem(g.Items[2752])
				}
				e.inv[data.ItemSlots-1] = w.newItem(g.Items[2754])
				w.itemsChanged(e)
			})
			cl.take()
			draw := func(index int) []proto.Message {
				t.Helper()
				win, _ := exTalk(w, cl, id, n)
				if win == nil || win.Seq != seqExAccMain {
					t.Fatalf("missing accept: %+v", win)
				}
				win, _ = exReply(w, cl, id, n, win, BtnYes)
				if win == nil || win.Seq != seqExAccThankNew {
					t.Fatalf("missing confirmation: %+v", win)
				}
				var seed uint64
				for rand.New(rand.NewPCG(seed, 0)).IntN(len(entries)) != index {
					seed++
				}
				w.Do(func() { w.rnd = rand.New(rand.NewPCG(seed, 0)) })
				_, msgs := exReply(w, cl, id, n, win, BtnOK)
				return msgs
			}
			msgs := draw(1)
			if exCount(w, id, 2754) != 1 || exCount(w, id, 0) != 0 || !strings.Contains(fmtMsgs(msgs), "未扣除") {
				t.Fatalf("empty draw: ticket=%d axe=%d %s", exCount(w, id, 2754), exCount(w, id, 0), fmtMsgs(msgs))
			}
			// 2754 is removed on logout. Retry in this session and check
			// the permanent reward after the next login.
			draw(len(entries) - 1)
			if exCount(w, id, 2754) != 0 || exCount(w, id, 2695) != 1 || exCount(w, id, 0) != 0 {
				t.Fatal("valid retry must replace the ticket in a full bag")
			}
			<-w.Leave(id, cl)
			if !w.Flush(5 * time.Second) {
				t.Fatal("flush timed out")
			}
			row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl = &fakeClient{}
			w.Enter(row, cl)
			cl.take()
			if exCount(w, id, 2695) != 1 || exCount(w, id, 0) != 0 {
				t.Fatal("wrong reward after login")
			}
		})
	}
}

func TestRandomExchangeValidation(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "quiz/equiz_03")
	c, cl := besideNPC(t, w, db, "prize", n)
	id := int(c.ID)
	exChar(w, id, func(p *entity) {
		w.rnd = rand.New(rand.NewPCG(1, 2))
		want := rand.New(rand.NewPCG(1, 2))
		for range 40 {
			i := want.IntN(4)
			if w.exDrawItem("2754,2754,0,2695") != g.Items[[]int{2754, 2754, 0, 2695}[i]] {
				t.Fatal("random positions changed")
			}
		}
		p.char.Gold = 100
		p.inv[10] = w.newItem(g.Items[2754])
		for _, bad := range []string{"2754x", "-1", "99999999"} {
			def := *n.npc
			def.Arg = "EventNo:-1|TYPE:REQUEST|EVENT:ITEM=2754|DelStone:50|DelItem:2754|GetRandItem:" + bad + "|EventEnd"
			testNPC := *n
			testNPC.npc = &def
			cl.take()
			_, block, _, group, ok := w.exSelect(p, &testNPC, 0)
			if !ok || w.exEventAdd(p, &testNPC, 0, exState{}, block, group) || p.char.Gold != 100 || w.countItem(p, 2754) != 1 || !strings.Contains(fmtMsgs(cl.take()), "未扣除") {
				t.Errorf("unsafe draw %q", bad)
			}
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			p.inv[i] = w.newItem(g.Items[2752])
		}
		if w.exItemRoom(p, "DelItem:2752*1|GetRandItem:2754|GetItem:2695", 0, "") {
			t.Error("one slot cannot hold both rewards")
		}
		p.inv[data.EquipSlots].Pile = 2
		if w.exItemRoom(p, "DelItem:2752*1|GetRandItem:2754", 0, "") {
			t.Error("partial stack made space")
		}
	})
}
