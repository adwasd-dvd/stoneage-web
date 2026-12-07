package world

import (
	"context"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestWarpManKrakenPetReward(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "WarpMan", "kraken88_06")
	c, cl := besideNPC(t, w, db, "kraken-reward", n)
	id := int(c.ID)
	en := g.Battle.Enemies[1802]
	if en == nil || en.TempNo != 908 {
		t.Fatalf("小水怪敌人配置错误：%+v", en)
	}
	w.Do(func() {
		p := w.players[id]
		p.char.Level = 91
		p.setEventDone(81)
		p.setEventDone(88)
		for i := range p.pets.Pets {
			p.pets.Pets[i] = &Pet{}
		}
	})
	confirm := func(phrase string) {
		t.Helper()
		w.Talk(id, n.id)
		win, ok := find[*proto.NpcWindow](cl.take())
		if !ok || win.Buttons != BtnYesNo || !strings.Contains(win.Text, phrase) {
			t.Fatalf("小水怪任务对话不符：%+v", win)
		}
		w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	}
	confirm("少这么一只珍兽")
	if msg, ok := find[*proto.ChatMsg](cl.take()); !ok || !strings.Contains(msg.Text, "宠物栏已满") {
		t.Fatalf("满宠物栏应给出原因：%+v", msg)
	}
	var premature bool
	w.Do(func() {
		p := w.players[id]
		premature = p.eventNow(89)
		p.pets.Pets[0] = nil
	})
	if premature {
		t.Fatal("满宠物栏时不能推进任务")
	}
	confirm("少这么一只珍兽")
	if _, ok := find[*proto.Pets](cl.take()); !ok {
		t.Fatal("领取后应刷新宠物栏")
	}
	w.Do(func() { w.players[id].pets.Pets[1] = nil })
	confirm("快离开这里吧")
	flushSaves(w)
	saved, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	bag := parsePets(saved.Pets)
	pet := bag.Pets[0]
	if !hasFlag(saved.NowEvents, 89) || pet == nil || pet.TempNo != 908 || pet.EventPet || pet.VariableAI != 10000 {
		t.Fatalf("应保存任务 89 和一只可交还的普通小水怪：旗标 %q，宠物 %+v", saved.NowEvents, pet)
	}
	for _, extra := range bag.Pets[1:] {
		if extra != nil && extra.TempNo == 908 {
			t.Fatal("不能重复领取小水怪")
		}
	}
}

func TestNPCEnemySpiritEventFlag(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "NPCEnemy", "spirit30019_42_87.arg")
	c, cl := besideNPC(t, w, db, "spirit-event", n)
	id := int(c.ID)
	giveItem(w, id, 19292)
	w.Do(func() {
		p := w.players[id]
		p.char.Level = 80
		p.setEventDone(177)
		w.npcEnemyDying(p, n, nil)
	})
	if floor, ok := find[*proto.EnterFloor](cl.take()); !ok || floor.Floor != 30022 || floor.X != 43 || floor.Y != 7 {
		t.Fatalf("火山巨岩战后入口异常：%+v", floor)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if err != nil || !hasFlag(saved.NowEvents, 178) || hasFlag(saved.EndEvents, 178) {
		t.Fatalf("应该只保存任务 178 进行中：%q / %q，%v", saved.NowEvents, saved.EndEvents, err)
	}
}

func TestWarpManKrakenNPCPoint(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "WarpMan", "kraken88_08")
	c, cl := besideNPC(t, w, db, "kraken-npcpoint", n)
	id := int(c.ID)
	before := n.floor
	w.Do(func() {
		p := w.players[id]
		p.char.Level = 91
		p.setEventDone(81)
		p.setEventNow(88)
	})
	w.Talk(id, n.id)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || !strings.Contains(win.Text, "还给大水怪") {
		t.Fatalf("应显示交付小水怪的选项：%+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	msgs := cl.take()
	if _, ok := find[*proto.EnterFloor](msgs); ok {
		t.Fatal("NPCPOINT 不应传送玩家")
	}
	if gone, ok := find[*proto.ObjDisappear](msgs); !ok || len(gone.IDs) != 1 || gone.IDs[0] != n.id {
		t.Fatalf("附近玩家应看到 NPC 离开：%+v", gone)
	}
	var moved bool
	w.Do(func() {
		moved = w.floors[before][n.id] == nil && w.floors[100][n.id] == n && n.x == 0 && n.y == 0
	})
	if !moved {
		t.Fatal("交付后 NPC 应移动到地图 100 (0,0)")
	}
}
