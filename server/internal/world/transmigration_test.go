package world

import (
	"context"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// transNPC 是漆黑的洞窟地下 20 楼（32021）的精灵王。
func transNPC(t *testing.T, w *World) *entity {
	t.Helper()
	n := findNPC(t, w, "Transmigration", "giiru/event/sikkoku/ten.arg")
	if n.floor != 32021 || n.x != 31 || n.y != 28 {
		t.Fatalf("精灵王应在 32021 (31,28)：%d (%d,%d)", n.floor, n.x, n.y)
	}
	return n
}

// enemyPet 用敌人编号做一只宠物（等级、主人另设）。
func enemyPet(t *testing.T, w *World, enemyID, level int, owner int64) *Pet {
	t.Helper()
	en := w.game.Battle.Enemies[enemyID]
	if en == nil {
		t.Fatalf("没有敌人 %d", enemyID)
	}
	var pet *Pet
	w.Do(func() { pet = w.petFromEnemy(en) })
	pet.Level, pet.Owner = level, owner
	return pet
}

func transWin(t *testing.T, cl *fakeClient, want string) *proto.NpcWindow {
	t.Helper()
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || !strings.Contains(win.Text, want) {
		t.Fatalf("窗口应含「%s」：%+v", want, win)
	}
	return win
}

// 第 1 转：条件 → startmsg → mainmsg → 转生（数值照 NPC_TransmigrationStatus）→ yesmsg1 → yesmsg2 → 传回出生村。
func TestTransmigrationFirst(t *testing.T) {
	w, db, _ := setup(t)
	n := transNPC(t, w)
	c, cl := besideNPC(t, w, db, "tensei", n)
	id := int(c.ID)
	guardian := enemyPet(t, w, 1373, 50, c.ID) // 转生地：模板 693
	w.Do(func() {
		p := w.players[id]
		p.char.Level, p.char.Exp = 140, 12345
		p.char.Vital, p.char.Str, p.char.Tgh, p.char.Dex = 100, 150, 50, 100
		for _, ev := range []int{39, 40, 42, 46, 1, 2, 300} {
			p.setEventDone(ev)
		}
		p.setEventNow(70)
		w.addPet(p, guardian)
		// 第 1 转也收走身上全部魔界之门的碎片，仓库里的不动（npc/npc_transmigration.c:844-858，#83）
		shard := w.game.Items[transShard]
		if shard == nil {
			t.Fatalf("没有道具 %d", transShard)
		}
		p.inv[data.EquipSlots+2] = w.newItem(shard)
		p.inv[49] = w.newItem(shard)
		p.char.Items, p.char.Pets = p.inv.String(), p.pets.String()
		p.char.Pool = poolString([]*Item{w.newItem(shard)})
	})
	cl.take()

	w.Talk(id, n.id)
	win := transWin(t, cl, "帖拉所依朵来到我这里")
	w.NpcWindowReply(id, n.id, win.Seq, BtnNext, "")
	win = transWin(t, cl, "下定决心要进行转生")
	if win.Buttons != BtnOK|BtnCancel {
		t.Fatalf("mainmsg 应是确定 / 取消：%+v", win)
	}
	if !w.Flush(5 * time.Second) {
		t.Fatal("initial save timeout")
	}
	rec := &saveRecorder{Store: db}
	w.Do(func() {
		w.db = rec
		w.players[id].client = &transSaveClient{Client: cl, w: w, t: t}
	})
	w.NpcWindowReply(id, n.id, win.Seq, BtnOK, "")
	win = transWin(t, cl, "你被一片光芒包围")
	if win.Buttons != BtnNext {
		t.Fatalf("yesmsg1 后面还有 yesmsg2，应是下一页：%+v", win)
	}
	w.Do(func() {
		c := w.players[id].char
		// 任务 2 个（1、2）、等级 130：ans = int(400/12 + 2/4 + (130−85)/4) = 45，按 100:150:50:100 分、四舍五入
		if c.Trans != 1 || c.Level != 1 || c.Exp != 0 || c.Points != 10 {
			t.Errorf("转生后应 1 转、1 级、经验 0、点数 10：%d 转 %d 级 经验 %d 点数 %d", c.Trans, c.Level, c.Exp, c.Points)
		}
		if got := [4]int{c.Vital, c.Str, c.Tgh, c.Dex}; got != [4]int{11, 17, 6, 11} {
			t.Errorf("新的基本状态应为 [11 17 6 11]：%v", got)
		}
		if c.TransEq != 2<<16+130 {
			t.Errorf("TRANSEQUATION 应记任务 2、等级 130：%x", c.TransEq)
		}
		p := w.players[id]
		if p.eventDone(39) || !p.eventDone(48) || !p.eventDone(300) || !p.eventNow(70) {
			t.Errorf("旗标应清掉（256 以下）、补上 48、保留 300 与进行中的 70：%q / %q", c.EndEvents, c.NowEvents)
		}
		var temps []int
		for _, pet := range p.pets.Pets {
			if pet != nil {
				temps = append(temps, pet.TempNo)
			}
		}
		if len(temps) != 1 || temps[0] != w.game.Battle.Enemies[1377].TempNo {
			t.Errorf("应交出守护兽、拿到萨姆吉尔第 1 转送的转生乌力斯坦（敌人 1377）：模板 %v", temps)
		}
		if got := w.countItem(p, transShard); got != 0 {
			t.Errorf("第 1 转应收走身上全部魔界之门的碎片：还剩 %d", got)
		}
		if pool := parsePool(c.Pool); len(pool) != 1 || pool[0].ID != transShard {
			t.Errorf("仓库里的碎片原版不收：%+v", pool)
		}
	})
	w.Do(func() { w.players[id].client = cl })
	if !w.Flush(5 * time.Second) {
		t.Fatal("save timeout")
	}
	rec.mu.Lock()
	found := false
	for i, row := range rec.saves {
		if row.ID != c.ID {
			continue
		}
		found = true
		inv := parseInventory(row.Items)
		pet := parsePets(row.Pets).Pets[0]
		pool := parsePool(row.Pool)
		if row.Trans != 1 || row.Level != 1 || row.Points != 10 || row.Fame != c.Fame+600 ||
			!hasFlag(row.EndEvents, 48) || hasFlag(row.EndEvents, 39) || !hasFlag(row.NowEvents, 70) ||
			pet == nil || pet.TempNo != w.game.Battle.Enemies[1377].TempNo ||
			inv[data.EquipSlots+2] != nil || inv[49] != nil ||
			len(pool) != 1 || pool[0] == nil || pool[0].ID != transShard {
			t.Errorf("mixed save %d: trans=%d level=%d fame=%d event48=%t carried shard=%t", i, row.Trans, row.Level, row.Fame, hasFlag(row.EndEvents, 48), inv[49] != nil)
		}
	}
	rec.mu.Unlock()
	if !found {
		t.Fatal("no rebirth save")
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnNext, "")
	win = transWin(t, cl, "意识越来越模糊")
	if win.Buttons != BtnOK {
		t.Fatalf("最后一页应是确定：%+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnOK, "")
	w.Do(func() {
		p := w.players[id]
		if h := data.Hometowns[0]; p.floor != h.Floor || p.x != h.X || p.y != h.Y {
			t.Errorf("应传回萨姆吉尔的村长家 %v：%d (%d,%d)", h, p.floor, p.x, p.y)
		}
	})
	<-w.Leave(id, cl)
	if !w.Flush(5 * time.Second) {
		t.Fatal("logout timeout")
	}
	row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(row, cl)
	w.Do(func() {
		p := w.players[id]
		pet := p.pets.Pets[0]
		if p.char.Trans != 1 || p.char.Level != 1 || !p.eventDone(48) || pet == nil || pet.TempNo != w.game.Battle.Enemies[1377].TempNo || w.countItem(p, transShard) != 0 || p.floor != data.Hometowns[0].Floor {
			t.Error("inconsistent rebirth after re-entry")
		}
	})
}

// 条件不足说 nonemsg、点数没分配完不转、取消说 nomsg；GM /tensei 不看条件。
func TestTransmigrationRefuse(t *testing.T) {
	w, db, _ := setup(t)
	n := transNPC(t, w)
	c, cl := besideNPC(t, w, db, "notyet", n)
	id := int(c.ID)
	w.Do(func() { w.players[id].char.Level = 79 })
	w.Talk(id, n.id)
	transWin(t, cl, "你好像还没有达成")

	guardian := enemyPet(t, w, 1373, 50, c.ID)
	w.Do(func() {
		p := w.players[id]
		p.char.Level, p.char.Points = 80, 3
		for _, ev := range []int{39, 40, 42, 46} {
			p.setEventDone(ev)
		}
		p.inv[49] = w.newItem(w.game.Items[transShard])
		w.addPet(p, guardian)
	})
	w.Talk(id, n.id)
	win := transWin(t, cl, "来到我这里")
	w.NpcWindowReply(id, n.id, win.Seq, BtnNext, "")
	win = transWin(t, cl, "下定决心")
	w.NpcWindowReply(id, n.id, win.Seq, BtnOK, "")
	transWin(t, cl, "点数没加完")

	w.Do(func() { w.players[id].char.Points = 0 })
	w.Talk(id, n.id)
	win = transWin(t, cl, "来到我这里")
	w.NpcWindowReply(id, n.id, win.Seq, BtnNext, "")
	win = transWin(t, cl, "下定决心")
	w.NpcWindowReply(id, n.id, win.Seq, BtnCancel, "")
	transWin(t, cl, "欢迎随时来我这里")
	w.Do(func() {
		p := w.players[id]
		if p.pets.Pets[0] != guardian || w.countItem(p, transShard) != 1 || !p.eventDone(39) || p.eventDone(48) {
			t.Error("refusal or cancellation consumed assets or changed events")
		}
		if c := p.char; c.Trans != 0 || c.Level != 80 {
			t.Errorf("取消了不应转生：%d 转 %d 级", c.Trans, c.Level)
		}
	})

	// 已经 6 转：maxmsg
	w.Do(func() { w.players[id].char.Trans = 6 })
	w.Talk(id, n.id)
	transWin(t, cl, "最强的力量")
}

type unavailableHeroCredits struct {
	store.Store
	calls int
}

func (s *unavailableHeroCredits) AngelHeroCompletions(context.Context, store.AngelMissionActor) (int, error) {
	s.calls++
	// Even a positive partial result cannot authorize a sixth rebirth on error.
	return 1, context.DeadlineExceeded
}

func TestTransmigrationSixthRequiresHeroCompletion(t *testing.T) {
	w, db, game := setup(t)
	king := transNPC(t, w)
	carf := findNPC(t, w, "ExChangeMan", "file:add80/eden2/fight/fight-carf")
	hero, client := besideNPC(t, w, db, "sixth hero", king)
	heroID := int(hero.ID)
	home := data.Hometowns[0]
	angel := newChar(t, db, "sixth angel", home.Floor, home.X, home.Y)
	elder := enemyPet(t, w, petEnemy(t, game, 2).ID, 100, hero.ID)
	elder.Trans = 2
	w.Do(func() {
		p := w.players[heroID]
		p.char.Level, p.char.Trans = 140, 5
		for _, bank := range [][]int{transNeedEvents, transSixEvents} {
			for _, flag := range bank {
				p.setEventDone(flag)
			}
		}
		w.addPet(p, elder)
		for slot := data.EquipSlots; slot < data.EquipSlots+16; slot++ {
			p.inv[slot] = &Item{ID: transShard}
		}
	})
	client.take()
	w.Talk(heroID, king.id)
	missing, _ := find[*proto.ChatMsg](client.take())
	if missing == nil || missing.Text != "你没有执行过精灵召唤的任务!" {
		t.Fatalf("sixth rebirth without hero credit: %+v", missing)
	}
	w.Do(func() {
		p := w.players[heroID]
		if p.char.Trans != 5 || transFindPet(p, transSixPetOK) < 0 || w.countItem(p, transShard) != 16 {
			t.Error("refusal changed rebirth count, pet or fragments")
		}
	})
	offline := &unavailableHeroCredits{Store: db}
	for _, flag := range []int{-1, 0, 1, 2} {
		w.Do(func() {
			w.db = offline
			w.Rules.CancelAngelTrans = flag
			offline.calls = 0
		})
		w.Talk(heroID, king.id)
		w.Do(func() {
			w.db = db
			p := w.players[heroID]
			if p.char.Trans != 5 || transFindPet(p, transSixPetOK) < 0 || w.countItem(p, transShard) != 16 {
				t.Errorf("flag %d changed pet, shards or rebirth count", flag)
			}
			if flag < 1 {
				if p.window == nil || p.window.npc != king.id || p.window.seq != seqTransStart || p.window.buttons != BtnOK || offline.calls != 1 {
					t.Errorf("flag %d: window=%v queries=%d", flag, p.window != nil, offline.calls)
				}
			} else if offline.calls != 0 {
				t.Errorf("waived check queried hero credits for flag %d", flag)
			}
		})
		if flag < 1 {
			msg, _ := find[*proto.ChatMsg](client.take())
			if msg == nil || msg.Text != "暂时无法确认你的精灵召唤任务记录。" {
				t.Fatalf("flag %d: missing database failure message: %+v", flag, msg)
			}
		} else {
			if win := transWin(t, client, ""); win.Seq != seqTransStart || win.Buttons != BtnNext {
				t.Fatalf("CANCELANGLETRANS=%d did not waive the original requirement: %+v", flag, win)
			}
			w.Do(func() { w.players[heroID].window = nil })
		}
	}
	w.Do(func() { w.Rules.CancelAngelTrans = 0 })

	m, err := db.OfferAngelMission(t.Context(), store.AngelMission{
		AngelID: angel.ID, HeroID: hero.ID, Mission: 1,
	}, [2]store.AngelMissionEvents{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	const limit = 48 * time.Hour
	if err := db.AcceptAngelMission(t.Context(), m.ID, store.AngelMissionActor{ID: angel.ID}, now.Unix(), now.Add(limit).Unix(), "[]"); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		local := *game
		local.AngelMissions = map[int]data.AngelMission{1: {ID: 1, Limit: limit}}
		w.game = &local
		w.Rules.CancelAngelTrans = 0
		p := w.players[heroID]
		for _, flag := range []int{102, 224, 225} {
			p.setEventDone(flag)
		}
		p.setEventNow(226)
		p.inv[data.EquipSlots+16] = &Item{ID: heroTokenID, AngelMissionID: m.ID}
		p.inv[data.EquipSlots+17] = &Item{ID: 2894}
		w.placeOnFloor(p, carf.floor, carf.x+1, carf.y, 2)
	})
	client.take()
	handInAngelTrophy(t, w, heroID, carf, client)
	if count, err := db.AngelHeroCompletions(t.Context(), store.AngelMissionActor{ID: hero.ID}); err != nil || count != 1 {
		t.Fatalf("native mission turn-in did not grant hero credit: %d, %v", count, err)
	}
	if count, err := db.AngelHeroCompletions(t.Context(), store.AngelMissionActor{ID: angel.ID}); err != nil || count != 0 {
		t.Fatalf("the angel gained credit for acting as the hero: %d, %v", count, err)
	}
	if err := db.ClearAngelMission(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	w.Do(func() { w.placeOnFloor(w.players[heroID], king.floor, king.x+1, king.y, 2) })
	client.take()
	w.Talk(heroID, king.id)
	start := transWin(t, client, "")
	w.NpcWindowReply(heroID, king.id, start.Seq, BtnNext, "")
	confirm := transWin(t, client, "下定决心")
	w.NpcWindowReply(heroID, king.id, confirm.Seq, BtnOK, "")
	if win := transWin(t, client, ""); win.Seq != seqTransEnd {
		t.Fatalf("sixth rebirth did not reach the native result: %+v", win)
	}
	w.Do(func() {
		p := w.players[heroID]
		if p.char.Trans != 6 || p.char.Level != 1 || w.countItem(p, transShard) != 0 {
			t.Errorf("sixth rebirth did not settle: rebirth=%d level=%d fragments=%d", p.char.Trans, p.char.Level, w.countItem(p, transShard))
		}
		if reward := game.Battle.Enemies[transSixPet]; reward == nil ||
			transFindPet(p, func(pet *Pet) bool { return pet.TempNo == reward.TempNo }) < 0 {
			t.Error("the spirit king did not grant the original sixth-rebirth pet")
		}
		if transFindPet(p, transSixPetOK) >= 0 {
			t.Error("the spirit king did not take the offered starter pet")
		}
	})
}

// 宠物转生：带着自己的 79 级玛蕾菲雅 → 选 80 级以上的宠物 → 按两者的成长重算、变回 1 级、转生 +1，玛蕾菲雅与灵石交出。
func TestPetTransmigration(t *testing.T) {
	w, db, g := setup(t)
	n := transNPC(t, w)
	c, cl := besideNPC(t, w, db, "pettrans", n)
	id := int(c.ID)
	marefia := enemyPet(t, w, 1479, 79, c.ID)
	target := enemyPet(t, w, petEnemy(t, g, 2).ID, 100, c.ID) // 乌力乌力
	target.Alloc = [4]int{22, 23, 11, 23}
	const stoneSlot = 49
	slot := -1
	w.Do(func() {
		p := w.players[id]
		p.char.Level = 80
		for _, ev := range []int{4, 69, 70} {
			p.setEventDone(ev)
		}
		w.addPet(p, marefia)
		slot = w.addPet(p, target)
		p.inv[stoneSlot] = &Item{ID: 19625}
		p.char.Items = p.inv.String()
		p.char.Pets = p.pets.String()
	})
	cl.take()

	w.Talk(id, n.id)
	win := transWin(t, cl, "和精灵王重聚")
	w.NpcWindowReply(id, n.id, win.Seq, BtnNext, "")
	win = transWin(t, cl, "准备好要转生")
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	win, _ = find[*proto.NpcWindow](cl.take())
	if win == nil || win.Kind != "petselect" {
		t.Fatalf("应开选宠物的窗口：%+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, 0, "2")
	win = transWin(t, cl, "["+target.Name+"]没错吧")
	if !w.Flush(5 * time.Second) {
		t.Fatal("initial save timeout")
	}
	rec := &saveRecorder{Store: db}
	w.Do(func() {
		w.db = rec
		w.players[id].client = &transSaveClient{Client: cl, w: w, t: t}
	})
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	transWin(t, cl, "宠物转生成功了")

	total1 := 0
	for _, a := range marefia.Alloc {
		total1 += max(1, a)
	}
	want := petTransAns(min(150, total1), 79, 100, target.Rank, 0) // 乌力乌力的成长 22+23+11+23 = 79
	w.Do(func() {
		p := w.players[id]
		pet := p.pets.Pets[slot]
		if pet == nil || pet.Level != 1 || pet.Trans != 1 || pet.Exp != 0 || pet.Slot != 7 {
			t.Fatalf("宠物应变回 1 级、转生 1 次、技能栏 7：%+v", pet)
		}
		if sum := pet.Alloc[0] + pet.Alloc[1] + pet.Alloc[2] + pet.Alloc[3]; sum < want-12 || sum > want+8 {
			t.Errorf("新的成长总和应约为 %d（各项 −2..+2、整数除法）：%v", want, pet.Alloc)
		}
		for _, q := range p.pets.Pets {
			if q != nil && q.TempNo == transPetRebel {
				t.Error("玛蕾菲雅应交出")
			}
		}
		if p.inv[stoneSlot] != nil || !p.eventNow(71) {
			t.Errorf("灵石应收走、设进行中的 71：%+v %q", p.inv[stoneSlot], p.char.NowEvents)
		}
	})
	w.Do(func() { w.players[id].client = cl })
	if !w.Flush(5 * time.Second) {
		t.Fatal("save timeout")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	found := false
	for i, c := range rec.saves {
		if int(c.ID) != id {
			continue
		}
		found = true
		pets := parsePets(c.Pets)
		q := pets.Pets[slot]
		stone := parseInventory(c.Items)[stoneSlot] != nil
		if stone || pets.Pets[0] != nil || q == nil || q.Trans != 1 || q.Level != 1 || !hasFlag(c.NowEvents, 71) {
			t.Errorf("incomplete rebirth save %d: stone=%t MM=%t event71=%t", i, stone, pets.Pets[0] != nil, hasFlag(c.NowEvents, 71))
		}
	}
	if !found {
		t.Error("no rebirth save")
	}
}

// GM /tensei：不看任务与宠物条件，照精灵王的算法转生（要 80 级以上）。
func TestGMTensei(t *testing.T) {
	w, db, _ := setup(t)
	w.GMs = map[string]bool{"gmt": true}
	gm := newChar(t, db, "gmt", 1000, 47, 82)
	cl := &gmClient{account: "gmt"}
	w.Enter(gm, cl)
	id := int(gm.ID)
	w.Do(func() {})
	cl.take()
	run := func(text string) string {
		w.GmCommand(id, text)
		w.Do(func() {})
		m, ok := find[*proto.ChatMsg](cl.take())
		if !ok {
			t.Fatalf("%s 没有回应", text)
		}
		return m.Text
	}
	if r := run("/tensei"); !strings.Contains(r, "80 级以上") {
		t.Errorf("1 级不能转生：%s", r)
	}
	run("/lv 100")
	if r := run("/tensei"); !strings.Contains(r, "转生为 1 转") {
		t.Errorf("/tensei 应转生：%s", r)
	}
	w.Do(func() {
		if c := w.players[id].char; c.Trans != 1 || c.Level != 1 || c.Points != 10 || !w.players[id].eventDone(48) {
			t.Errorf("/tensei 后应 1 转、1 级、点数 10、补上事件 48：%d 转 %d 级 %d 点 %q", c.Trans, c.Level, c.Points, c.EndEvents)
		}
	})
}

// 任务面板的转生提示（jobdaily_h5.txt 9101 / 9102）：80 级起，四个洞窟没做齐列"转生的条件"，做齐了列"漆黑洞窟·找精灵王转生"；6 转之后都不列。
func TestTransQuestHints(t *testing.T) {
	w, db, _ := setup(t)
	n := transNPC(t, w)
	c, _ := besideNPC(t, w, db, "hint", n)
	id := int(c.ID)
	ids := func() map[int]proto.QuestEntry {
		out := map[int]proto.QuestEntry{}
		w.Do(func() {
			for _, q := range w.questLog(w.players[id]) {
				out[q.ID] = q
			}
		})
		return out
	}
	if q := ids(); q[9101].ID != 0 || q[9102].ID != 0 {
		t.Fatalf("1 级不应列转生提示：%v", q)
	}
	w.Do(func() {
		p := w.players[id]
		p.char.Level = 80
		p.setEventDone(39)
		p.setEventDone(40)
	})
	if q := ids(); q[9101].State != "未完成" || q[9102].ID != 0 || !strings.Contains(q[9101].Hint, "碧青") {
		t.Fatalf("80 级缺洞窟应列转生的条件：%v", q)
	}
	w.Do(func() {
		p := w.players[id]
		p.setEventDone(42)
		p.setEventDone(46)
	})
	if q := ids(); q[9101].ID != 0 || q[9102].State != "进行中" || !strings.Contains(q[9102].Hint, "守门人") {
		t.Fatalf("四个洞窟做齐应列找精灵王：%v", q)
	}
	w.Do(func() { w.players[id].char.Trans = 6 })
	if q := ids(); q[9101].ID != 0 || q[9102].ID != 0 {
		t.Fatalf("6 转之后不应再列：%v", q)
	}
}

// 融合宠与宠物蛋不能转生（_FUSIONBEIT_TRANS，本服 FUSIONBEIT 设定为 0，#584）；等级、玛蕾菲雅都满足也一样。
func TestPetTransmigrationRefusesFusedPets(t *testing.T) {
	w, db, g := setup(t)
	n := transNPC(t, w)
	c, _ := besideNPC(t, w, db, "fusedtrans", n)
	marefia := enemyPet(t, w, 1479, 79, c.ID)
	fused := enemyPet(t, w, petEnemy(t, g, 2).ID, 100, c.ID)
	fused.Fused = 1
	w.Do(func() {
		p := w.players[int(c.ID)]
		w.addPet(p, marefia)
		slot := w.addPet(p, fused)
		if got := w.petTransmigrate(p, slot, petTransSegment(n.npc.Arg)); !strings.Contains(got, "融合过的宠物") {
			t.Fatalf("融合宠应被挡下：%q", got)
		}
		if fused.Trans != 0 || fused.Level != 100 {
			t.Fatalf("融合宠不应被改动：%+v", fused)
		}
	})
}

// Feed the actual NPC and box rewards into the king without assigning an owner in the test.
func TestMarefiaRewardOwnership(t *testing.T) {
	w, db, _ := setup(t)
	king := transNPC(t, w)
	c, cl := besideNPC(t, w, db, "mare-owner", king)
	id := int(c.ID)
	for _, tc := range []struct {
		enemy            string
		box, temp, trans int
	}{{"1479", 24800, 718, 0}, {"2547", 24818, 401, 1}} {
		for _, box := range []bool{false, true} {
			w.Do(func() {
				p := w.players[id]
				p.char.Level = 80
				for _, flag := range []int{4, 69, 70} {
					p.setEventDone(flag)
				}
				if box {
					p.inv[data.EquipSlots] = w.newItem(w.game.Items[tc.box])
					w.itemUse(p, data.EquipSlots, 0)
				} else {
					w.exGetPet(p, tc.enemy, 0)
				}
				m := p.pets.Pets[0]
				if m == nil || m.TempNo != tc.temp || m.Owner != c.ID {
					t.Errorf("wrong owner for %d (box=%v)", tc.temp, box)
					return
				}
				m.Level = 79
				if w.marefia(p, tc.trans) != m {
					t.Error("king failed to select reward")
				}
			})
			cl.take()
			w.Talk(id, king.id)
			transWin(t, cl, "和精灵王重聚")
			w.Do(func() { w.players[id].pets.Pets[0] = nil })
		}

		// Round-trip the NPC reward through the legacy pet bag before talking.
		for _, owner := range []int64{0, c.ID + 1} {
			w.Do(func() {
				p := w.players[id]
				w.exGetPet(p, tc.enemy, 0)
				m := p.pets.Pets[0]
				if m == nil || m.TempNo != tc.temp {
					t.Errorf("missing reward %d", tc.temp)
					return
				}
				m.Level, m.Owner = 79, owner
				p.char.Pets = p.pets.String()
				p.pets = parsePets(p.char.Pets)
			})
			if t.Failed() {
				return
			}
			cl.take()
			w.Talk(id, king.id)
			want := owner
			if owner == 0 {
				transWin(t, cl, "和精灵王重聚")
				want = c.ID
			} else {
				messages := cl.take()
				msg, ok := find[*proto.ChatMsg](messages)
				_, opened := find[*proto.NpcWindow](messages)
				if !ok || !strings.Contains(msg.Text, "并不是你的") || opened {
					t.Errorf("foreign pet %d must be rejected without opening the window", tc.temp)
				}
			}
			w.Do(func() {
				p := w.players[id]
				for _, m := range []*Pet{p.pets.Pets[0], parsePets(p.char.Pets).Pets[0]} {
					if m == nil || m.TempNo != tc.temp || m.Owner != want {
						t.Errorf("pet %d with original owner %d: expected owner %d in memory and save", tc.temp, owner, want)
					}
				}
				p.pets.Pets[0] = nil
			})
		}
	}
}

// Drain before petsChanged and itemsChanged queue their saves so an earlier snapshot cannot be coalesced away.
type transSaveClient struct {
	Client
	w *World
	t *testing.T
}

func (c *transSaveClient) Send(m proto.Message) {
	switch m.(type) {
	case *proto.Inventory, *proto.Pets:
		if !c.w.Flush(5 * time.Second) {
			c.t.Error("rebirth save barrier timeout")
		}
	}
	c.Client.Send(m)
}

func TestTransmigrationSixthShards(t *testing.T) {
	w, db, g := setup(t)
	n := transNPC(t, w)
	c, cl := besideNPC(t, w, db, "sixth", n)
	id := int(c.ID)
	elder := enemyPet(t, w, petEnemy(t, g, 2).ID, 100, c.ID)
	elder.Trans = 2
	w.Do(func() {
		// Isolate the carried-shards gate. The default hero-credit check
		// is exercised by TestTransmigrationSixthRequiresHeroCompletion.
		w.Rules.CancelAngelTrans = 1
		p := w.players[id]
		p.char.Trans, p.char.Level = 5, 100
		for _, events := range [][]int{transNeedEvents, transSixEvents} {
			for _, ev := range events {
				p.setEventDone(ev)
			}
		}
		w.addPet(p, elder)
		for i := 0; i < 14; i++ {
			p.inv[data.EquipSlots+i] = w.newItem(g.Items[transShard])
		}
		p.char.Pool = poolString([]*Item{w.newItem(g.Items[transShard])})
		p.char.Items, p.char.Pets = p.inv.String(), p.pets.String()
	})
	cl.take()
	w.Talk(id, n.id)
	w.Do(func() {
		p := w.players[id]
		if p.window == nil || p.window.seq != seqTransStart || p.window.buttons != BtnOK ||
			w.countItem(p, transShard) != 14 || p.pets.Pets[0] != elder || p.char.Trans != 5 {
			t.Error("warehouse shard counted or refusal changed assets")
		}
		p.inv[49] = w.newItem(g.Items[transShard])
		w.itemsChanged(p)
	})
	cl.take()
	w.Talk(id, n.id)
	win := transWin(t, cl, "")
	w.NpcWindowReply(id, n.id, win.Seq, BtnNext, "")
	win = transWin(t, cl, "")
	if win.Buttons != BtnOK|BtnCancel {
		t.Fatal("missing sixth confirmation")
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnOK, "")
	<-w.Leave(id, cl)
	row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(row, cl)
	w.Do(func() {
		p := w.players[id]
		pet := p.pets.Pets[0]
		pool := parsePool(p.char.Pool)
		if p.char.Trans != 6 || p.char.Level != 1 || p.char.Points != 60 || pet == nil || pet.EnemyID != transSixPet || w.countItem(p, transShard) != 0 ||
			len(pool) != 1 || pool[0] == nil || pool[0].ID != transShard {
			t.Errorf("sixth rebirth after re-entry: trans=%d level=%d shards=%d", p.char.Trans, p.char.Level, w.countItem(p, transShard))
		}
		for _, events := range [][]int{transSetEnd, transSixEvents} {
			for _, ev := range events {
				if !p.eventDone(ev) {
					t.Errorf("missing event %d", ev)
				}
			}
		}
	})
}
