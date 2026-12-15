package world

import (
	"fmt"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestFamilyHelpWindows(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "问路人", 30, 60)
	id := int(c.ID)
	n := findNPC(t, w, "Familyman", "family/familyman.conf")
	moveBeside(w, cl, id, n)
	w.Talk(id, n.id)
	seq, sel := bookingChoice(t, cl, "介绍家族功能")
	w.NpcWindowReply(id, n.id, seq, 0, sel)
	seq, sel = bookingChoice(t, cl, "庄园申请与挑战")
	w.NpcWindowReply(id, n.id, seq, 0, sel)
	check := func(no int, want string) {
		t.Helper()
		win, ok := find[*proto.NpcWindow](cl.take())
		if !ok || win.Seq != no+100 || !strings.Contains(win.Text, want) || strings.Contains(win.Text, "解散的命运") {
			t.Fatalf("page %d: %+v", no, win)
		}
		for _, line := range strings.Split(win.Text, "\n") {
			if gbkLen(line) > 40 {
				t.Errorf("page %d wraps %q", no, line)
			}
		}
	}
	check(4000, "10名")
	w.NpcWindowReply(id, n.id, 4100, BtnNext, "")
	check(4001, "15分钟")
	for no, want := range map[int]string{1011: "满5名", 1022: "50人", 1032: "不能寄放", 1033: "补足人数", 2102: "不能寄放", 5400: "没有庄园", 5401: "个人存款仍保留"} {
		w.Do(func() { w.windowmanOpen(w.players[id], n, no) })
		check(no, want)
	}
	if familyHelpText(1011, "自定义说明") != "自定义说明" {
		t.Error("custom text changed")
	}
}

func TestFamilySetupThreshold(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "创始人", 30, 60)
	id := int(c.ID)
	givePet(t, w, id, petEnemy(t, g, 1), 5)
	w.Do(func() { e := w.players[id]; e.char.Gold = 25000; e.setEventDone(4) })
	w.Family(id, "A|岩石家族|0|0|一起冒险|0")
	if got := fmtMsgs(cl.take()); !strings.Contains(got, "满5名") || strings.Contains(got, "７天") {
		t.Fatal("creation hint")
	}
	shop := findNPC(t, w, "PetShop", "ps_1003_12_13")
	w.Do(func() {
		e := w.players[id]
		gold, guard := e.char.Gold, e.pets.Pets[0]
		if !strings.Contains(w.petPool(e, shop, 0), "家族守护兽无法存入") || e.pets.Pets[0] != guard || e.char.Gold != gold {
			t.Error("guard storage rejection must match help and retain pet and fee")
		}
	})
	schedule := findNPC(t, w, "Scheduleman", "id:15")
	caller := findNPC(t, w, "FMPKCallMan", "wpm_141_26_16")
	verify := func(count int) {
		t.Helper()
		w.Do(func() {
			defer w.famLock()()
			f := w.fam.list[1]
			if f.joinNum() != count || f.Setup != (count >= 5) {
				t.Errorf("count=%d setup=%v", f.joinNum(), f.Setup)
			}
		})
		moveBeside(w, cl, id, schedule)
		w.Talk(id, schedule.id)
		got := fmtMsgs(cl.take())
		if count < 5 && !strings.Contains(got, "4/5") || count >= 5 && !strings.Contains(got, "预约对战") {
			t.Errorf("schedule count %d: %s", count, got)
		}
		moveBeside(w, cl, id, caller)
		w.Talk(id, caller.id)
		seq, choice := bookingChoice(t, cl, "召唤家族成员")
		w.NpcWindowReply(id, caller.id, seq, 0, choice)
		if count < 5 {
			msg := transWin(t, cl, "4/5")
			if msg.Buttons != BtnOK || !strings.Contains(msg.Text, "待审核者不计") || strings.Contains(msg.Text, "招募１０位") {
				t.Errorf("summon hint: %s", msg.Text)
			}
			for _, line := range strings.Split(msg.Text, "\n") {
				if gbkLen(line) > 40 {
					t.Errorf("summon hint wraps: %s", line)
				}
			}
		} else {
			transWin(t, cl, "请先约战")
		}
	}
	for i := 1; i <= 9; i++ {
		name := fmt.Sprintf("成员%d", i)
		m, _ := petOwner(t, w, db, name, 30, 60)
		w.Family(int(m.ID), "J|0|1|岩石家族|0")
		if i == 4 {
			verify(4)
		}
		w.Family(id, fmt.Sprintf("M|%s|%d|1", name, i))
		if i == 4 {
			verify(5)
			w.Family(int(m.ID), "E|1")
			verify(4)
			w.Family(int(m.ID), "J|0|1|岩石家族|0")
			w.Family(id, fmt.Sprintf("M|%s|%d|1", name, i))
			verify(5)
			w.Do(func() { w.gmFamily(w.players[id], "fame", 1000) })
			w.Family(id, "P|0|100|607|563")
			if got := fmtMsgs(cl.take()); !strings.Contains(got, "10名") || !strings.Contains(got, "目前有5名") {
				t.Errorf("manor hint: %s", got)
			}
		}
	}
	w.Family(id, "P|0|100|607|563")
	if !strings.Contains(fmtMsgs(cl.take()), "申请家族据点ＯＫ") {
		t.Fatal("ten formal members should qualify")
	}
}
