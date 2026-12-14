package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// 决斗：对方没开"决斗"不行；开了就两边各在一边、没有求救；打倒对方：对方扣 10% DP、自己加；打完"决斗"开关关掉。
func TestDuel(t *testing.T) {
	w, db, _ := setup(t)
	ca, cla := petOwner(t, w, db, "duelist", 10, 60)
	cb, clb := petOwner(t, w, db, "target", 10, 60)
	a, b := int(ca.ID), int(cb.ID)
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		eb.x, eb.y = ea.x+MOVE[ea.dir][0], ea.y+MOVE[ea.dir][1]
		ea.char.DP, eb.char.DP = 1000, 2000
		ea.pets.Battle, eb.pets.Battle = -1, -1
	})
	w.Duel(a)
	if !strings.Contains(fmtMsgs(cla.take()), "无人可以对战。") {
		t.Fatal("对方没开决斗应不行")
	}
	w.SetFlags(b, fsParty|fsDuel)
	w.Duel(a)
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		if ea.fight == nil || eb.fight == nil || !ea.fight.room.pvp || eb.fight.slot != battle.SideOffset || !ea.fight.b.PvP {
			t.Errorf("应开打 PvP：%+v %+v", ea.fight, eb.fight)
			return
		}
		room := ea.fight.room
		// 打倒对方
		f := room.b.F[eb.fight.slot]
		f.HP, f.KilledBy = 0, ea.fight.slot
		w.duelDeaths(room)
		if ea.fight.dp != 200 || eb.fight.dp != -200 {
			t.Errorf("对方扣 10%%、自己加一样多：%d %d", ea.fight.dp, eb.fight.dp)
		}
		w.endBattle(room, 0)
		if ea.char.DP != 1200 || eb.char.DP != 1800 || eb.fs&fsDuel != 0 {
			t.Errorf("DP 应结算、决斗开关关掉：%d %d %d", ea.char.DP, eb.char.DP, eb.fs)
		}
	})
	if m, ok := find[*proto.DuelResult](cla.take()); !ok || m.Delta != 200 || m.DP != 1200 {
		t.Errorf("应送 DP 结果：%+v", m)
	}
	if m, ok := find[*proto.BattleEnd](clb.take()); !ok || m.Result != "lose" {
		t.Errorf("对方应是输：%+v", m)
	}
}

// 同格时开选单和确认目标都按当前的族战资格判断，不改个人决斗开关。
func TestFamilyWarDuelSelection(t *testing.T) {
	w, db, g := setup(t)
	a, cl := foundFamily(t, w, db, g, "主家", "主将")
	b, _ := foundFamily(t, w, db, g, "客家", "客将")
	c, _ := petOwner(t, w, db, "客兵", 30, 60)
	w.Family(int(c.ID), "J|0|2|客家|0")
	w.Family(b, "M|客兵|1|1")
	d, _ := petOwner(t, w, db, "主兵", 30, 60)
	w.Family(int(d.ID), "J|0|1|主家|0")
	w.Family(a, "M|主兵|1|1")
	var war *fmWar
	w.Do(func() {
		defer w.famLock()()
		war = w.warOf(15)
		*war = fmWar{ID: 15, Manor: -1, Host: 1, Guest: 2, At: w.now().Unix(), Flag: warFighting}
		w.placeOnFloor(w.players[a], 142, 15, 8, 0)
		w.placeOnFloor(w.players[int(d.ID)], 142, 15, 8, 0)
		for _, id := range []int{b, int(c.ID)} {
			w.placeOnFloor(w.players[id], 142, 15+MOVE[0][0], 8+MOVE[0][1], 4)
			w.players[id].fs &^= fsDuel
		}
	})
	choose := func() string {
		t.Helper()
		cl.take()
		w.Duel(a)
		win, ok := find[*proto.NpcWindow](cl.take())
		if !ok || win.Seq != duelSelectSeq || win.Kind != "select" {
			t.Fatalf("missing duel selection: %+v", win)
		}
		lines := strings.Split(strings.TrimSpace(win.Text), "\n")
		if len(lines) == 4 {
			if strings.HasPrefix(lines[2], "客兵 ") && strings.HasPrefix(lines[3], "客将 ") {
				return "1"
			}
			if strings.HasPrefix(lines[3], "客兵 ") && strings.HasPrefix(lines[2], "客将 ") {
				return "2"
			}
		}
		t.Fatalf("unexpected choices: %q", win.Text)
		return ""
	}
	pick := choose()
	w.NpcWindowReply(a, 0, duelSelectSeq, BtnCancel, pick)
	pick = choose()
	w.Do(func() {
		w.joinPartyMain(w.players[int(c.ID)], w.players[int(d.ID)])
	})
	w.NpcWindowReply(a, 0, duelSelectSeq, 0, pick)
	w.Do(func() {
		if w.players[a].fight != nil {
			t.Error("temporary eligibility transferred to an allied leader")
		}
		w.leaveParty(w.players[int(c.ID)], false)
	})
	pick = choose()
	w.Do(func() {
		w.players[int(c.ID)].x += 5
	})
	w.NpcWindowReply(a, 0, duelSelectSeq, 0, pick)
	w.Do(func() {
		if w.players[a].fight != nil {
			t.Error("accepted distant target")
		}
		w.players[int(c.ID)].x -= 5
	})
	pick = choose()
	w.Do(func() {
		defer w.famLock()()
		war.Flag = warNone
	})
	w.NpcWindowReply(a, 0, duelSelectSeq, 0, pick)
	w.Do(func() {
		defer w.famLock()()
		if w.players[a].fight != nil {
			t.Error("accepted stale selection after war ended")
		}
		war.Flag = warFighting
	})
	pick = choose()
	w.NpcWindowReply(a, 0, duelSelectSeq, 0, pick)
	w.Do(func() {
		al, other, target := w.players[a], w.players[b], w.players[int(c.ID)]
		if al.fight == nil || !al.fight.room.familyWar || target.fight == nil || target.fight.room != al.fight.room || other.fight != nil {
			t.Error("expected family duel against selected opponent only")
		}
		if target.fs&fsDuel != 0 || other.fs&fsDuel != 0 {
			t.Error("changed personal duel flags")
		}
	})
}
