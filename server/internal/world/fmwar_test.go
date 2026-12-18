package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// foundFamily：让 name 这个角色成立一个家族（30 级、成人礼、手续费），回传角色与连线。
func foundFamily(t *testing.T, w *World, db store.Store, g *data.Game, fmName, name string) (int, *fakeClient) {
	t.Helper()
	c, cl := petOwner(t, w, db, name, 30, 60)
	id := int(c.ID)
	givePet(t, w, id, petEnemy(t, g, 1), 5) // 守护兽
	w.Do(func() {
		w.players[id].char.Gold = 25000
		w.players[id].setEventDone(4)
	})
	w.Family(id, "A|"+fmName+"|0|0|主旨|0")
	if !strings.Contains(fmtMsgs(cl.take()), "恭喜你成立了新的家族") {
		t.Fatalf("%s 应成立家族 %s", name, fmName)
	}
	w.Do(func() {
		defer w.famLock()()
		fm, _, _ := w.fmOf(w.players[id])
		fm.Setup = true // 正式成立（省掉招 10 个人）
	})
	return id, cl
}

// 庄园争夺战：没有庄园的家族族长对有主人的庄园下战书 → 排定明天的时间 → 到时间可进场、开打 → 场上倒下的人送出场、
// 一边没人了另一边赢；客队赢就接管庄园。
func TestManorWar(t *testing.T) {
	w, db, g := setup(t)
	a, cla := foundFamily(t, w, db, g, "甲家族", "甲族长")
	b, clb := foundFamily(t, w, db, g, "乙家族", "乙族长")
	var fmA, fmB *family
	w.Do(func() {
		defer w.famLock()()
		fmA, _, _ = w.fmOf(w.players[a])
		fmB, _, _ = w.fmOf(w.players[b])
		w.claimManor(fmA, 0) // 甲家族占着萨姆吉尔庄园
	})
	n := manorNPC(t, w, 1040, "ManorSman", "")
	w.Do(func() { w.placeOnFloor(w.players[b], n.floor, n.x+1, n.y, 1) })
	cla.take()
	clb.take()
	w.Talk(b, n.id)
	win, ok := find[*proto.NpcWindow](clb.take())
	if !ok || win.Seq != manorAskSeq {
		t.Fatalf("应问挑战资格：%+v", win)
	}
	w.NpcWindowReply(b, n.id, manorAskSeq, BtnYes, "")
	if win, ok = find[*proto.NpcWindow](clb.take()); !ok || win.Seq != manorConfirmSeq {
		t.Fatalf("应确认挑战：%+v", win)
	}
	w.NpcWindowReply(b, n.id, manorConfirmSeq, BtnYes, "")
	if win, ok = find[*proto.NpcWindow](clb.take()); !ok || win.Seq != manorTimeSeq {
		t.Fatalf("应选时间：%+v", win)
	}
	w.NpcWindowReply(b, n.id, manorTimeSeq, 0, "1")
	if !strings.Contains(fmtMsgs(clb.take()), "设定完成") {
		t.Fatal("应回设定完成")
	}
	if !strings.Contains(fmtMsgs(cla.take()), "战书") {
		t.Error("庄园的主人应收到战书的通知")
	}
	var x *fmWar
	w.Do(func() {
		defer w.famLock()()
		x = w.fam.wars[1]
		if x == nil || x.Flag != warScheduled || x.Host != fmA.ID || x.Guest != fmB.ID || x.Manor != 0 {
			t.Fatalf("排程不对：%+v", x)
		}
		if time.Unix(x.At, 0).Hour() != 20 || time.Unix(x.At, 0).Before(w.now()) {
			t.Errorf("应是明天 20:00：%s", time.Unix(x.At, 0))
		}
	})
	// 拨到进场、开打：两边各一个人进对战场
	place := w.warPlaces()[1]
	if place == nil || place.floor == 0 {
		t.Fatal("应有对战场的位置（向导的 WARP1）")
	}
	w.Do(func() {
		w.famLock()()
		x.At = w.now().Unix()
		w.tickWars()
		if x.Flag != warPrepare {
			t.Fatalf("到时间应可进场：%d", x.Flag)
		}
		w.warpTo(w.players[a], place.enter[0][0], place.enter[0][1], place.enter[0][2])
		w.warpTo(w.players[b], place.enter[1][0], place.enter[1][1], place.enter[1][2])
		x.At = w.now().Unix() - int64(x.Prepare+1)*60
		w.tickWars()
		if x.Flag != warFighting || x.Count0 != [2]int{1, 1} {
			t.Fatalf("应开打、记下两边人数：%d %v", x.Flag, x.Count0)
		}
		if !w.warOpponents(w.players[a], w.players[b]) {
			t.Error("开打中两边应能直接决斗")
		}
	})
	if !strings.Contains(fmtMsgs(clb.take()), "开战") {
		t.Error("应收到开战的通知")
	}
	// 乙族长输了（倒下）→ 送出场 → 乙家族没人了 → 甲家族赢，庄园还是甲的
	w.Do(func() {
		loser := w.players[b]
		dest := data.Hometowns[0]
		pending := &heroTokenWarp{user: loser, arrival: loser.tileArrival, floor: dest.Floor, x: dest.X, y: dest.Y}
		w.warLose(loser)
		otherLine := &World{fam: w.fam, warPlace: w.warPlaces()}
		if otherLine.pendingWarExit(loser) {
			t.Error("another line does not process this war's exits")
		}
		w.finishHeroWarp(pending)
		if loser.floor != place.floor || loser.tileArrival != pending.arrival {
			t.Error("hero token bypassed pending war exit")
		}
		w.tickWars()
		w.famLock()()
		if w.players[b].floor != place.exit[0] || w.players[b].warOut {
			t.Errorf("输的人应被送到离场点 %v：%d", place.exit, w.players[b].floor)
		}
		if x.Flag != warDone || x.Winner != fmA.ID || w.fam.manors[0].Owner != fmA.ID {
			t.Fatalf("应是甲家族赢、庄园不变：flag %d winner %d owner %d", x.Flag, x.Winner, w.fam.manors[0].Owner)
		}
	})
	if !strings.Contains(fmtMsgs(clb.take()), "战败离场") {
		t.Error("输的人应看到战败离场")
	}
	// 再来一场：只有乙家族的人在场上 → 乙家族赢 → 接管庄园
	w.Do(func() {
		w.famLock()()
		w.resetWar(x)
		x = w.warOf(1)
		*x = fmWar{ID: 1, Manor: 0, Host: fmA.ID, Guest: fmB.ID, HostName: fmA.Name, GuestName: fmB.Name, At: w.now().Unix() - 120, Prepare: 1, Flag: warPrepare}
		w.fam.warHome[1] = w
		w.warpTo(w.players[b], place.enter[1][0], place.enter[1][1], place.enter[1][2])
		w.tickWars() // 开打：Count0 = 0 / 1
		w.tickWars() // 甲没人 → 乙赢
		if x.Flag != warDone || x.Winner != fmB.ID || w.fam.manors[0].Owner != fmB.ID {
			t.Fatalf("乙家族应赢下庄园：flag %d winner %d owner %d", x.Flag, x.Winner, w.fam.manors[0].Owner)
		}
		if w.players[b].floor != place.exit[0] {
			t.Error("打完场上的人应送出场")
		}
	})
}

// 长毛象巴士：面向停着的巴士说话就付车资上车（成为它的队员）；巴士沿路线走，乘客跟着；到站解散。
func TestBusRide(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "Bus", "routename1")
	if n.bus == nil {
		t.Fatal("巴士应有路线")
	}
	c, cl := besideNPC(t, w, db, "乘客", n)
	id := int(c.ID)
	start := [2]int{n.x, n.y}
	w.Do(func() {
		e := w.players[id]
		e.char.Gold = 1000
		e.dir = 1 // 面向左边的巴士（besideNPC 站在它右边一格）
	})
	w.Talk(id, n.id)
	var gold int
	w.Do(func() {
		e := w.players[id]
		gold = e.char.Gold
		if e.party == nil || e.party.leader() != n {
			t.Fatal("应上车（巴士是队长）")
		}
	})
	if gold != 1000-n.bus.stone {
		t.Errorf("应付车资 %d：剩 %d", n.bus.stone, gold)
	}
	if !strings.Contains(fmtMsgs(cl.take()), "上车了") {
		t.Error("应说上车了")
	}
	w.Do(func() {
		w.busStart(n)
		for i := 0; i < 40; i++ {
			w.busLoop(n)
		}
		if n.x == start[0] && n.y == start[1] {
			t.Fatal("巴士应该动了")
		}
		e := w.players[id]
		if max(abs(e.x-n.x), abs(e.y-n.y)) > 2 {
			t.Errorf("乘客应跟着巴士：巴士 (%d,%d) 乘客 (%d,%d)", n.x, n.y, e.x, e.y)
		}
		// 路径要是逐格相邻的（开机 BFS 算好），直接到终点
		r := n.bus.routes[n.bus.cur]
		for i := 1; i < len(r.path); i++ {
			if r.path[i][0] != r.path[i-1][0] || abs(r.path[i][1]-r.path[i-1][1]) > 1 || abs(r.path[i][2]-r.path[i-1][2]) > 1 {
				t.Errorf("巴士路径第 %d 格不相邻：%v → %v", i, r.path[i-1], r.path[i])
			}
		}
		last := r.path[len(r.path)-1]
		if n.bus.reverse {
			last = r.path[0]
		}
		n.x, n.y, n.bus.step = last[1], last[2], len(r.path)-1
		if n.bus.reverse {
			n.bus.step = 0
		}
		w.busWalk(n)
		if n.bus.mode != 3 {
			t.Fatalf("到站应是 mode 3：%d", n.bus.mode)
		}
		n.bus.at = w.now().Add(-5 * time.Second)
		w.busLoop(n)
		if n.bus.mode != 0 || e.party != nil {
			t.Errorf("到站 3 秒后应解散、等下一趟：mode %d party %v", n.bus.mode, e.party != nil)
		}
	})
	arrived := false
	for _, m := range cl.take() {
		if talk, ok := m.(*proto.NpcTalk); ok && strings.Contains(talk.Text, "到") {
			arrived = true
		}
	}
	if !arrived {
		t.Error("到站应说到了（msg_end）")
	}
}

// 庄园骑宠采用原版庄园和家族阵营，也兼容已学的同意书。
func TestManorRide(t *testing.T) {
	w, db, g := setup(t)
	if g.Ride.ManorIndex(100372) != 0 || g.Ride.ManorIndex(100373) != 1 || g.Ride.ManorIndex(100329) != -1 {
		t.Fatalf("Pointpetlist 应是蓝暴 100372、红暴 100373：%v", g.Ride.ManorPets)
	}
	if !g.Ride.ManorOK(0, 1041, 0) || g.Ride.ManorOK(0, 1041, 1) || g.Ride.ManorOK(0, 1000, 0) {
		t.Error("要在庄园楼层、守护精灵 0")
	}
	if g.Ride.ManorSprite(100000, 0) != 101008 || g.Ride.ManorSprite(100000, 1) != 101009 {
		t.Errorf("小矮子骑蓝暴应是 101008：%d", g.Ride.ManorSprite(100000, 0))
	}
	c, _ := petOwner(t, w, db, "庄主", 30, 60)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		p := &Pet{Sprite: 100372, Level: 1}
		if !strings.HasPrefix(w.rideInfo(e, p), "need:") || !strings.Contains(w.rideInfo(e, p), "骑乘书") {
			t.Errorf("没用骑乘书应说要骑乘书：%s", w.rideInfo(e, p))
		}
		e.fm = famView{Index: 7, Duty: fmDutyMember, Floor: 1041, Sprite: 0}
		if blue, red := w.mountSprite(e, 100372), w.mountSprite(e, 100373); blue != 101008 || red != 0 {
			t.Errorf("光明庄园只允许对应的蓝暴：%d / %d", blue, red)
		}
		e.fm.Sprite = 1
		if blue, red := w.mountSprite(e, 100372), w.mountSprite(e, 100373); blue != 0 || red != 101009 {
			t.Errorf("黑暗庄园只允许对应的红暴：%d / %d", blue, red)
		}
		e.fm.Duty = fmDutyApply
		if s := w.mountSprite(e, 100373); s != 0 {
			t.Errorf("申请中成员不能骑庄园宠：%d", s)
		}
		e.fm = famView{}
		e.pets.Licence[0] |= 1 << 9 // 巴朵兰恩骑乘书：只学了红暴
		if s := w.mountSprite(e, 100372); s != 0 {
			t.Errorf("学了红暴不能骑蓝暴：%d", s)
		}
		if s := w.mountSprite(e, 100373); s != 101009 {
			t.Errorf("学了红暴应能骑红暴：%d", s)
		}
		e.pets.Licence[0] |= 1 << 8 // 左迪洛斯骑乘书
		if s := w.mountSprite(e, 100372); s != 101008 || w.rideInfo(e, p) != "ok" {
			t.Errorf("用了左迪洛斯骑乘书、没有家族也能骑蓝暴：%d %s", s, w.rideInfo(e, p))
		}
	})
}

func TestManorRideTracksFamilyChanges(t *testing.T) {
	w, db, g := setup(t)
	id, client := foundFamily(t, w, db, g, "乘骑家族", "庄园骑手")
	trainer := findNPC(t, w, "Riderman", "riderman.conf")
	var slot int
	w.Do(func() {
		defer w.famLock()()
		e := w.players[id]
		fm, _, _ := w.fmOf(e)
		fm.Sprite = 0
		w.claimManor(fm, 0)
		w.famSync(e)
		slot = w.addPet(e, &Pet{Sprite: 100372, Name: "左迪洛斯", Level: 1})
		w.placeOnFloor(e, trainer.floor, trainer.x+1, trainer.y, 2)
	})
	list := func() string {
		client.take()
		w.Talk(id, trainer.id)
		menu, _ := find[*proto.NpcWindow](client.take())
		if menu == nil {
			t.Fatal("骑乘训练师未开启")
		}
		w.NpcWindowReply(id, trainer.id, menu.Seq, 0, "3")
		answer, _ := find[*proto.NpcWindow](client.take())
		if answer == nil {
			t.Fatal("训练师没有发送可骑乘宠物清单")
		}
		return answer.Text
	}
	if !strings.Contains(rideQueryList(t, w, id, client), "100372  有资格  随身") {
		t.Fatal("query missed manor qualification")
	}
	if got := list(); !strings.Contains(got, "左迪洛斯") || strings.Contains(got, "巴朵兰恩") {
		t.Fatalf("光明庄园的训练师清单应包含蓝暴但不包含红暴：%s", got)
	}
	w.PetRide(id, slot)
	w.Do(func() {
		defer w.famLock()()
		e := w.players[id]
		if e.pets.Ride != slot || e.sprite != 101008 {
			t.Error("拥有光明庄园时应能通过正常按钮骑乘")
		}
		w.fam.manors[0] = manorState{}
		w.famSync(e)
		if e.pets.Ride != -1 || e.sprite != w.weaponSprite(e) {
			t.Error("失去庄园资格后人物应下马并恢复原形象")
		}
	})
	if !strings.Contains(rideQueryList(t, w, id, client), "100372  无资格  随身") {
		t.Fatal("query retained lost manor")
	}
	if got := list(); strings.Contains(got, "左迪洛斯") {
		t.Fatalf("失去庄园后的训练师清单仍显示蓝暴：%s", got)
	}
}

func TestManorBooking(t *testing.T) {
	w, db, g := setup(t)
	a, _ := foundFamily(t, w, db, g, "甲族", "甲族长")
	b, cl := foundFamily(t, w, db, g, "乙族", "乙族长")
	c, _ := foundFamily(t, w, db, g, "丙族", "丙族长")
	n := manorNPC(t, w, 1040, "ManorSman", "")
	locked := func(fn func()) { w.Do(func() { defer w.famLock()(); fn() }) }
	var host, guest, other *family
	start := time.Date(2026, 12, 31, 23, 59, 50, 0, time.Local)
	clock := func(now time.Time) { w.Do(func() { w.now = func() time.Time { return now } }) }
	clock(start)
	locked(func() {
		host, _, _ = w.fmOf(w.players[a])
		guest, _, _ = w.fmOf(w.players[b])
		other, _, _ = w.fmOf(w.players[c])
		w.claimManor(host, 0)
	})
	open := func() {
		t.Helper()
		moveBeside(w, cl, b, n)
		w.Talk(b, n.id)
		transWin(t, cl, "资格")
		w.NpcWindowReply(b, n.id, manorAskSeq, BtnYes, "")
		transWin(t, cl, "确定")
		w.NpcWindowReply(b, n.id, manorConfirmSeq, BtnYes, "")
		seq, k := bookingChoice(t, cl, "２１")
		if seq != manorTimeSeq || k != "2" {
			t.Fatal(seq, k)
		}
	}
	submit := func() { w.NpcWindowReply(b, n.id, manorTimeSeq, 0, "2") }
	empty := func() {
		locked(func() {
			if x := w.warOf(1); x.Flag != warNone || w.fam.warHome[1] != nil {
				t.Errorf("unexpected booking %+v", x)
			}
		})
	}
	open()
	locked(func() { guest.Setup = false })
	submit()
	empty()
	locked(func() { guest.Setup = true })
	for _, f := range []*family{host, guest} {
		open()
		locked(func() {
			x := w.warOf(15)
			x.Flag, x.Host, x.Guest, x.At = warScheduled, f.ID, other.ID, start.Add(time.Hour).Unix()
		})
		submit()
		empty()
		locked(func() { w.resetWar(w.warOf(15)) })
	}
	open()
	locked(func() { w.claimManor(guest, 1) })
	submit()
	empty()
	locked(func() { w.claimManor(other, 1) })
	open()
	locked(func() { w.claimManor(other, 0) })
	submit()
	empty()
	locked(func() { w.claimManor(host, 0) })
	open()
	clock(start.Add(22 * time.Hour))
	submit()
	empty()
	clock(start)
	open()
	clock(start.Add(time.Minute))
	submit()
	locked(func() {
		want := time.Date(2027, 1, 1, 21, 0, 0, 0, time.Local)
		if x := w.warOf(1); x.Flag != warScheduled || x.At != want.Unix() {
			t.Errorf("changed date %+v", x)
		}
	})
	w.Family(a, "E|1")
	empty()
	d, _ := foundFamily(t, w, db, g, "新族", "新族长")
	locked(func() {
		next, _, _ := w.fmOf(w.players[d])
		if next.ID != host.ID {
			t.Error("expected ID reuse")
		}
		w.claimManor(next, 0)
	})
	open()
	submit()
	place := w.warPlaces()[1]
	w.Do(func() {
		x := w.warOf(1)
		if x.Flag != warScheduled {
			t.Error("missing new booking")
			return
		}
		x.At = w.now().Unix()
		w.tickWars()
		w.warpTo(w.players[b], place.enter[1][0], place.enter[1][1], place.enter[1][2])
		x.At -= int64(x.Prepare+1) * 60
		w.tickWars()
		if x.Flag != warFighting {
			t.Error("not fighting")
		}
		h, g := w.players[d], w.players[b]
		g.char.HP = 1
		h.pets.Battle, g.pets.Battle = -1, -1
		w.placeOnFloor(h, g.floor, g.x+MOVE[g.dir][0], g.y+MOVE[g.dir][1], (g.dir+4)%8)
	})
	cl.take()
	w.Duel(d)
	w.Do(func() {
		if ft := w.players[d].fight; ft == nil || !ft.room.familyWar {
			t.Error("expected manor duel")
		}
		w.claimManor(other, 0)
		w.tickWars()
		if !w.pendingWarExit(w.players[b]) {
			t.Error("lost pending exit")
		}
	})
	empty()
	var end *proto.BattleEnd
	for i := 0; i < 20 && end == nil; i++ {
		w.BattleCommand(d, "attack", 10, -1)
		w.BattleCommand(b, "none", -1, -1)
		end, _ = find[*proto.BattleEnd](cl.take())
	}
	if end == nil {
		t.Fatal("duel did not finish")
	}
	w.Do(func() {
		w.tickWars()
		if w.fam.manors[0].Owner != other.ID || w.players[b].floor != place.exit[0] || w.players[d].floor != place.exit[0] || len(place.pendingExit) != 0 {
			t.Error("stale battle or stranded player")
		}
	})
	empty()
	// Manual settlement can precede the next tick. Only the guest is present.
	for _, mode := range []string{"end", "clear"} {
		open()
		submit()
		w.Do(func() {
			x := w.warOf(1)
			if x.Flag != warScheduled {
				t.Error("missing booking")
				return
			}
			x.Flag = warFighting
			w.warpTo(w.players[b], place.enter[1][0], place.enter[1][1], place.enter[1][2])
			if mode == "end" {
				w.claimManor(w.fam.list[host.ID], 0)
			}
			w.gmCommand(w.players[c], "/war 1 "+mode)
			if w.fam.manors[0].Owner != host.ID || w.players[b].floor != place.exit[0] {
				t.Errorf("GM %s: transfer or stranded player", mode)
			}
		})
		empty()
	}

}

func TestManorCalendar(t *testing.T) {
	w, db, g := setup(t)
	id, cl := foundFamily(t, w, db, g, "甲家族", "族长甲")
	read := func() string {
		t.Helper()
		cl.take()
		w.Family(id, "D")
		menu := transWin(t, cl, "家族布告栏")
		if menu.Seq != seqFmSelect || !strings.Contains(strings.Split(menu.Text, "\n")[6], "庄园族战时间表") {
			t.Fatal(menu)
		}
		w.NpcWindowReply(id, 0, menu.Seq, 0, "6")
		win := transWin(t, cl, "庄园族战时间表")
		lines := strings.Split(win.Text, "\n")
		if win.Kind != "widemessage" || len(lines) > 17 {
			t.Fatal(win)
		}
		for _, line := range lines {
			if gbkLen(line) > 58 {
				t.Fatalf("wide row %q", line)
			}
		}
		return win.Text
	}
	if strings.Count(read(), "无挑战排程") != 5 {
		t.Fatal("empty calendar")
	}
	w.Do(func() {
		defer w.famLock()()
		if len(w.fam.wars) != 0 {
			t.Error("read created a reservation")
		}
		w.Name = "甲线"
		other := &World{Name: "乙线"}
		at := time.Date(2026, 12, 31, 23, 55, 0, 0, w.now().Location())
		for i := range manorTable {
			x := w.warOf(i + 1)
			x.Flag, x.HostName, x.GuestName, x.At, x.Prepare = warScheduled, "甲甲甲甲甲甲甲甲", "乙乙乙乙乙乙乙乙", at.Unix(), 15
			w.fam.warHome[i+1] = w
		}
		w.warOf(2).Flag = warPrepare
		w.warOf(3).Flag = warFighting
		w.fam.warHome[3] = other
		x := w.warOf(15)
		x.Flag, x.HostName = warScheduled, "禁止混入"
	})
	text := read()
	for _, want := range []string{"萨姆吉尔庄园　已预约　本线 甲线", "玛丽娜丝庄园　准备中", "加加庄园　族战中　异线 乙线", "卡鲁它那庄园", "50对50", "进场 12月31日 23:55　开战 01月01日 00:10", "攻方 乙乙乙乙乙乙乙乙　守方 甲甲甲甲甲甲甲甲"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "禁止混入") {
		t.Fatal(text)
	}
	w.NpcWindowReply(id, 0, seqManorFirst, BtnNext, "")
	second := transWin(t, cl, "瑞尔亚斯庄园")
	if second.Seq != seqManorLast || second.Buttons != BtnOK|BtnPrev || strings.Count(second.Text, "攻方") != 5 || len(strings.Split(second.Text, "\n")) > 17 || strings.Contains(second.Text, "禁止混入") {
		t.Fatal(second)
	}
	w.NpcWindowReply(id, 0, seqManorLast, BtnPrev, "")
	if back := transWin(t, cl, "萨姆吉尔庄园"); back.Text != text || back.Buttons != BtnOK|BtnNext {
		t.Fatal(back)
	}
	w.Do(func() { defer w.famLock()(); w.warOf(3).Flag = warDone; w.resetWar(w.warOf(2)) })
	if text = read(); strings.Count(text, "无挑战排程") != 2 || strings.Contains(text, "异线") {
		t.Fatal(text)
	}
}

func TestManorEntry(t *testing.T) {
	w, db, g := setup(t)
	a, ca := foundFamily(t, w, db, g, "甲族", "甲族长")
	b, cb := foundFamily(t, w, db, g, "乙族", "乙族长")
	guide := findNPC(t, w, "FMWarpMan", "wpm_1040_47_23")
	desk := manorNPC(t, w, 1040, "ManorSman", "")
	start := time.Date(2026, 12, 31, 23, 55, 0, 0, time.Local)
	clock := func(at time.Time) { w.Do(func() { w.now = func() time.Time { return at } }) }
	clock(start)
	var place *warPlace
	w.Do(func() {
		defer w.famLock()()
		place = w.warPlaces()[1]
		w.claimManor(w.fam.list[1], 0)
		*w.warOf(1) = fmWar{ID: 1, Manor: 0, Host: 1, Guest: 2, HostName: "甲族", GuestName: "乙族", At: start.Unix(), Prepare: 15, Flag: warPrepare, last: -1}
		w.fam.warHome[1] = w
	})
	talk := func(id int, cl *fakeClient, n *entity) { moveBeside(w, cl, id, n); w.Talk(id, n.id) }
	ask := func(id int, cl *fakeClient) {
		t.Helper()
		talk(id, cl, guide)
		if win := transWin(t, cl, "进场吗"); win.Seq != fmWarpEnterSeq {
			t.Fatal(win)
		}
	}
	// Place the other participants out of view. Only the two leaders talk to the guide.
	fill := func(count int) {
		w.Do(func() {
			for i := 1; i <= 50; i++ {
				key := -100000 - i
				if i > count {
					delete(w.floors[place.floor], key)
					continue
				}
				w.floors[place.floor][key] = &entity{id: key, kind: "player", floor: place.floor, x: -1000, y: -1000, client: &fakeClient{}, fm: famView{Index: 1}}
			}
		})
	}
	enter := func(id int, cl *fakeClient, want string) {
		t.Helper()
		w.NpcWindowReply(id, guide.id, fmWarpEnterSeq, BtnYes, "")
		seen := false
		for _, m := range cl.take() {
			switch v := m.(type) {
			case *proto.EnterFloor:
				seen = v.Floor == place.floor
			case *proto.NpcWindow:
				if !seen || v.Buttons != BtnOK || !strings.Contains(v.Text, want) {
					t.Fatalf("bad arrival %+v", v)
				}
				w.NpcWindowReply(id, 0, v.Seq, BtnOK, "")
				return
			}
		}
		t.Fatal("missing entry message")
	}
	talk(b, cb, desk)
	transWin(t, cb, "15分钟")
	fill(49)
	ask(a, ca)
	fill(50)
	w.NpcWindowReply(a, guide.id, fmWarpEnterSeq, BtnYes, "")
	transWin(t, ca, "上限")
	talk(a, ca, guide)
	transWin(t, ca, "上限")
	ask(b, cb)
	enter(b, cb, "  15分钟")
	clock(start.Add(time.Minute))
	w.Do(w.tickWars)
	if !strings.Contains(fmtMsgs(cb.take()), "  14分钟") {
		t.Error("wrong exact minute")
	}
	fill(49)
	clock(start.Add(15*time.Minute - time.Nanosecond))
	ask(a, ca)
	enter(a, ca, "   1分钟")
	w.Do(func() {
		if h, v := w.warCount(w.warOf(1), place); h != 50 || v != 1 {
			t.Errorf("unexpected count %d %d", h, v)
		}
	})
	fill(0)
	ask(a, ca)
	clock(start.Add(15 * time.Minute))
	w.NpcWindowReply(a, guide.id, fmWarpEnterSeq, BtnYes, "")
	transWin(t, ca, "失效")
	w.Do(func() {
		if w.players[a].floor != guide.floor {
			t.Error("late entry")
		}
	})
	talk(a, ca, guide)
	transWin(t, ca, "不能再进场")
	w.Do(w.tickWars)
	talk(a, ca, desk)
	transWin(t, ca, "不能再进场")
}
