package world

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestProfessionNPCJoinsAndLeaves(t *testing.T) {
	w, db, _ := setup(t)
	clerk := findNPC(t, w, "ExChangeMan", "add80/sa70/class/clean")
	for _, tc := range []struct {
		key                   string
		class, event, mp, res int
		first, last           int
	}{
		{"war2", professionFighter, 145, 100, 0, 2038, 2043},
		{"mag2", professionWizard, 146, 150, 10, 2028, 2032},
		{"arch2", professionHunter, 147, 100, 25, 2033, 2037},
	} {
		t.Run(tc.key, func(t *testing.T) {
			n := findNPC(t, w, "WarpMan", "add80/sa70/class/"+tc.key)
			c, cl := besideNPC(t, w, db, tc.key, n)
			if c.Profession != professionNone {
				t.Fatal("new characters should start without a profession")
			}
			id := int(c.ID)
			w.Do(func() {
				p := w.players[id]
				p.char.Level, p.char.Vital, p.char.Str, p.char.Tgh, p.char.Dex = 80, 50, 70, 80, 57
				p.char.Points = 0
			})
			// Each guild requires both ENDEV=4 and its own completed trial.
			for _, missing := range []int{4, tc.event} {
				w.Do(func() {
					p := w.players[id]
					p.setEventDone(4)
					p.setEventDone(tc.event)
					p.clearEvent(missing)
				})
				w.Talk(id, n.id)
				messages := cl.take()
				talk, ok := find[*proto.NpcTalk](messages)
				if _, opened := find[*proto.NpcWindow](messages); opened || !ok || talk.ID != n.id || talk.Text == "" {
					t.Fatalf("missing event %d: expected guild refusal, got %v", missing, messages)
				}
				w.Do(func() {
					p := w.players[id]
					if p.char.Profession != professionNone || p.eventDone(missing) {
						t.Errorf("missing event %d: guild bypassed prerequisite", missing)
					}
					for item := tc.first; item <= tc.last; item++ {
						if w.hasItem(p, item) {
							t.Errorf("missing event %d: granted item %d", missing, item)
						}
					}
				})
			}
			w.Do(func() {
				p := w.players[id]
				p.char.Points = 1
				p.setEventDone(4)
				p.setEventDone(tc.event)
			})
			accept := func() []proto.Message {
				t.Helper()
				w.Talk(id, n.id)
				win, ok := find[*proto.NpcWindow](cl.take())
				if !ok || win.Seq != seqNewWarpMan || win.Buttons != BtnYesNo {
					t.Fatalf("hire window missing: %+v", win)
				}
				w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
				return cl.take()
			}
			if msg, ok := find[*proto.ChatMsg](accept()); !ok || !strings.Contains(msg.Text, "能力点数") {
				t.Fatalf("expected the unspent point refusal, got %+v", msg)
			}
			var priorRewards int
			w.Do(func() {
				p := w.players[id]
				priorRewards = w.countItem(p, tc.first)
				p.char.Points = 0
			})
			if priorRewards != 0 {
				t.Fatal("refused hire issued starter equipment")
			}
			if status, ok := find[*proto.Status](accept()); !ok || status.Points != 237 || status.MaxMp != tc.mp {
				t.Fatalf("invalid hire status: %+v", status)
			}
			flushSaves(w)
			saved, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
			if err != nil || saved.Profession != tc.class || saved.ProfessionLevel != 1 || saved.ProfessionPoints != 1 ||
				saved.ProfessionResist != [3]int{tc.res, tc.res, tc.res} || saved.Vital != 20 || saved.Str+saved.Tgh+saved.Dex != 0 {
				t.Fatalf("invalid profession save: class %d, level %d, skill points %d, resist %v, err %v",
					saved.Profession, saved.ProfessionLevel, saved.ProfessionPoints, saved.ProfessionResist, err)
			}
			var missing []int
			w.Do(func() {
				p := w.players[id]
				for item := tc.first; item <= tc.last; item++ {
					if w.countItem(p, item) != 1 {
						missing = append(missing, item)
					}
				}
				w.placeOnFloor(p, clerk.floor, clerk.x+1, clerk.y, 2)
			})
			if len(missing) > 0 {
				t.Fatalf("missing starter items: %v", missing)
			}
			cl.take()
			w.Talk(id, clerk.id)
			for _, button := range []int{BtnNext, BtnNext, BtnYes, BtnOK} {
				win, ok := find[*proto.NpcWindow](cl.take())
				if !ok || win.Buttons&button == 0 {
					t.Fatalf("the retirement window did not offer %d: %+v", button, win)
				}
				w.NpcWindowReply(id, clerk.id, win.Seq, button, "")
			}
			flushSaves(w)
			saved, err = db.GetCharacter(context.Background(), c.AccountID, c.ID)
			if err != nil || saved.Profession != 0 || saved.ProfessionLevel != 0 || saved.ProfessionPoints != 0 ||
				saved.ProfessionResist != [3]int{} || hasFlag(saved.EndEvents, tc.event) || !hasFlag(saved.EndEvents, 4) || saved.Points != 237 {
				t.Fatalf("retirement did not clear only the profession: %d, flags %q, points %d, err %v", saved.Profession, saved.EndEvents, saved.Points, err)
			}
		})
	}
}

func TestProfessionWarriorTrialReturnsPet(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "WarpMan", "add80/sa70/class/war.arg")
	c, cl := besideNPC(t, w, db, "warrior-trial", n)
	id := int(c.ID)
	for item := 2099; item <= 2103; item++ {
		if g.Items[item] == nil {
			t.Fatalf("missing trial token %d", item)
		}
		giveItem(w, id, item)
	}
	w.Do(func() {
		p := w.players[id]
		p.char.Level = 80
		p.setEventDone(4)
		p.setEventNow(145)
		w.addPet(p, &Pet{TempNo: 99, Level: 20, Name: "拉奇鲁哥"})
		w.addPet(p, &Pet{TempNo: 99, Level: 22, Name: "另一只拉奇鲁哥"})
	})
	w.Talk(id, n.id)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || !strings.Contains(win.Text, "吉可因就职") {
		t.Fatalf("trial completion window missing: %+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	var result string
	w.Do(func() {
		p := w.players[id]
		if !p.eventDone(145) || p.pets.Pets[0] != nil || p.pets.Pets[1] == nil || w.countItem(p, 2099) != 0 {
			result = fmt.Sprintf("flag %v, pets %+v, token count %d", p.eventDone(145), p.pets.Pets, w.countItem(p, 2099))
		}
	})
	if result != "" {
		t.Fatal(result)
	}
}
