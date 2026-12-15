package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPetTransOffer(t *testing.T) {
	for _, change := range []string{"target", "marefia", "rename", "cancel"} {
		t.Run(change, func(t *testing.T) {
			w, db, g := setup(t)
			n := transNPC(t, w)
			c, cl := besideNPC(t, w, db, "transoffer", n)
			id := int(c.ID)
			mm := enemyPet(t, w, 1479, 79, c.ID)
			target := enemyPet(t, w, petEnemy(t, g, 2).ID, 100, c.ID)
			exChar(w, id, func(p *entity) {
				p.char.Level = 80
				for _, ev := range []int{4, 69, 70} {
					p.setEventDone(ev)
				}
				w.addPet(p, mm)
				w.addPet(p, target)
				p.inv[data.EquipSlots] = w.newItem(g.Items[19625])
				w.itemsChanged(p)
				w.petsChanged(p)
			})
			selectPet := func() *proto.NpcWindow {
				t.Helper()
				cl.take()
				w.Talk(id, n.id)
				win := transWin(t, cl, "和精灵王重聚")
				w.NpcWindowReply(id, n.id, win.Seq, BtnNext, "")
				win = transWin(t, cl, "准备好要转生")
				w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
				win, _ = find[*proto.NpcWindow](cl.take())
				if win == nil || win.Kind != "petselect" {
					t.Fatalf("select: %+v", win)
				}
				return win
			}
			confirm := func() *proto.NpcWindow {
				t.Helper()
				win := selectPet()
				w.NpcWindowReply(id, n.id, win.Seq, 0, "2")
				return transWin(t, cl, "没错吧")
			}
			win := confirm()
			btn := BtnYes
			switch change {
			case "target", "marefia":
				slot, original := 1, target
				if change == "marefia" {
					slot, original = 0, mm
				}
				w.PetDrop(id, slot)
				exChar(w, id, func(p *entity) {
					copyPet := *original
					if w.addPet(p, &copyPet) != slot {
						t.Fatal("replacement did not occupy same slot")
					}
					w.petsChanged(p)
				})
			case "rename":
				w.PetRename(id, 1, "新名字")
			case "cancel":
				btn = BtnNo
			}
			cl.take()
			w.NpcWindowReply(id, n.id, win.Seq, btn, "")
			check := func(p *entity) {
				a, b := p.pets.Pets[0], p.pets.Pets[1]
				if a == nil || a.Level != 79 || b == nil || b.Trans != 0 || b.Level != 100 || p.eventNow(71) || w.countItem(p, 19625) != 1 {
					t.Errorf("stale or cancelled reply changed assets: MM retained=%v event71=%v stones=%d", a != nil, p.eventNow(71), w.countItem(p, 19625))
				}
			}
			exChar(w, id, check)
			if btn == BtnYes {
				transWin(t, cl, "重新")
			}
			<-w.Leave(id, cl)
			w.Flush(5 * time.Second)
			row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(row, cl)
			exChar(w, id, check)
			old := win.Seq
			if change == "cancel" {
				first := selectPet()
				w.NpcWindowReply(id, n.id, first.Seq, BtnCancel, "0")
				exChar(w, id, check)
				next := selectPet()
				w.NpcWindowReply(id, n.id, first.Seq, 0, "2")
				w.NpcWindowReply(id, n.id, next.Seq, 0, "2x")
				transWin(t, cl, transMsg(petTransSegment(n.npc.Arg), "cancelmsg"))
				exChar(w, id, check)
			}
			win = confirm()
			w.NpcWindowReply(id, n.id, old, BtnYes, "")
			exChar(w, id, check)
			if change == "rename" && !strings.Contains(win.Text, "新名字") {
				t.Fatal("stale display name")
			}
			w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
			transWin(t, cl, "宠物转生成功了")
			exChar(w, id, func(p *entity) {
				if p.pets.Pets[0] != nil || p.pets.Pets[1] == nil || p.pets.Pets[1].Trans != 1 || !p.eventNow(71) || w.countItem(p, 19625) != 0 {
					t.Error("fresh confirmation failed")
				}
			})
		})
	}
}
