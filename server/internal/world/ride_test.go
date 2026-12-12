package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// petByTemp 找模板编号为 tempNo 的可捕获敌人。
func petByTemp(t *testing.T, g *data.Game, tempNo int) *data.Enemy {
	return petEnemy(t, g, tempNo)
}

func TestInlayEquipmentRideKeepsOriginalSprite(t *testing.T) {
	w, db, g := setup(t)
	const petSprite, mountSprite = 100348, 104112
	for _, row := range []struct {
		pet, mount int
		code       string
	}{
		{100307, 104100, "Cb"}, {petSprite, mountSprite, "Ca"}, {100360, 104137, "Cc"},
		{104124, 104125, "Cd"}, {100904, 100444, "Ce"}, {100370, 100425, "Cf"}, {100369, 100424, "Cg"},
	} {
		if code, image := g.Ride.EquipmentRide(100000, row.pet); code != row.code || image != row.mount {
			t.Fatalf("原版精工骑乘表不符，宠物 %d：%q %d", row.pet, code, image)
		}
	}
	gear := g.Items[1780]
	if gear == nil || gear.TypeCode != "INSLAY" || data.EquipSlot(gear.Type) != data.SlotArm {
		t.Fatal("需要本服实际精工武器")
	}
	c, client := petOwner(t, w, db, "inlay rider", 120, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, petByTemp(t, g, 242), 1)
	const bagSlot = data.EquipSlots
	w.Do(func() {
		e := w.players[id]
		e.inv[bagSlot] = w.newItem(gear)
		e.inv[bagSlot].Inlay = "Ca"
		if w.mountSprite(e, petSprite) != 0 || !strings.Contains(w.rideInfo(e, e.pets.Pets[slot]), "精工装备") {
			t.Error("背包内的精工武器不提供资格，宠物详情应说明条件")
		}
	})
	w.ItemMove(id, bagSlot, data.SlotArm)
	client.take()
	w.Do(func() {
		e := w.players[id]
		e.inv[data.SlotArm].Inlay = "NULL|NULL|NULL|NULL|NULL|Ca"
		if w.mountSprite(e, petSprite) != 0 {
			t.Error("原版不会读取第六个镶嵌位")
		}
		e.inv[data.SlotArm].Inlay = "NULL|NULL|NULL|NULL|Ca"
		w.itemsChanged(e)
	})
	pets, _ := find[*proto.Pets](client.take())
	if pets == nil || len(pets.Pets) != 1 || !pets.Pets[0].Rideable {
		t.Fatalf("装备符合条件时应刷新宠物骑乘按钮：%+v", pets)
	}
	w.PetRide(id, slot)
	msgs := client.take()
	sprite, _ := find[*proto.ObjSprite](msgs)
	if sprite == nil || sprite.Sprite != mountSprite {
		t.Fatalf("应使用原版骑乘图号：%+v", sprite)
	}
	w.ItemMove(id, data.SlotArm, bagSlot)
	w.Do(func() {
		e := w.players[id]
		if e.pets.Ride != slot || e.sprite != mountSprite || w.mount(e) == nil {
			t.Error("原版骑上后卸下武器仍保持当前骑乘和形象")
		}
	})
	w.Leave(id, client)
	if !w.Flush(2 * time.Second) {
		t.Fatal("未能保存骑宠状态")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	reconnected := &fakeClient{}
	w.Enter(saved, reconnected)
	self, _ := find[*proto.Self](reconnected.take())
	if self == nil || self.Sprite != mountSprite {
		t.Fatalf("重登后应恢复原骑乘图号：%+v", self)
	}
	w.PetRide(id, -1)
	w.PetRide(id, slot)
	w.Do(func() {
		if e := w.players[id]; e.pets.Ride >= 0 || e.pets.RideInlaySprite != 0 {
			t.Error("主动下马后，未佩戴有资格的装备不能重新上马")
		}
	})
}

// 格鲁西斯（红虎 100329）：形象 100000 的人物不必证书就能骑，骑乘形象 101004（CommonRideNoList[0][0]）。
func TestRideTiger(t *testing.T) {
	w, db, g := setup(t)
	tiger := petByTemp(t, g, 193)
	c, cl := petOwner(t, w, db, "rider", 20, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, tiger, 1)
	cl.take()

	// 忠诚度不到 100 不能骑
	w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = -100 * 100 })
	w.PetRide(id, slot)
	if m, _ := find[*proto.ChatMsg](cl.take()); m == nil || !strings.Contains(m.Text, "忠小于100") {
		t.Fatalf("忠诚度不够应拒绝：%+v", m)
	}
	w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = 100 * 100 })
	w.PetRide(id, slot)
	msgs := cl.take()
	p, _ := find[*proto.Pets](msgs)
	sp, _ := find[*proto.ObjSprite](msgs)
	if p == nil || p.Ride != slot || p.Pets[0].State != "ride" || !p.Pets[0].Rideable || sp == nil || sp.Sprite != 101004 {
		t.Fatalf("应骑上老虎、形象 101004：%+v %+v", p, sp)
	}

	// 骑着打仗：骑宠并进人物，挨打时分摊伤害
	var f *battle.Fighter
	w.Do(func() {
		e := w.players[id]
		en := enemyFighter(w, tiger, 1, battle.EnemySlot(0))
		w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
		f = e.fight.b.F[0]
	})
	st, _ := find[*proto.BattleStart](cl.take())
	if f.Ride == nil || st == nil || st.Fighters[0].Sprite != 101004 || st.Fighters[0].RideMaxHp <= 0 || st.Fighters[0].FallSprite != 100000 {
		t.Fatalf("战斗中应骑着：%+v", st)
	}
	split := false
	for turn := 0; turn < 40 && !split; turn++ {
		w.BattleCommand(id, "guard", -1, -1)
		msgs := cl.take()
		if tu, ok := find[*proto.BattleTurn](msgs); ok {
			for _, ev := range tu.Events {
				split = split || ev.Target == 0 && ev.PetDamage > 0
			}
		}
		if _, ok := find[*proto.BattleEnd](msgs); ok {
			break
		}
	}
	if !split {
		t.Error("骑着挨打应由骑宠分摊伤害")
	}
}

// 落马：骑宠 HP 到 0 就退出战斗，人换回原来的形象，战斗结束后下来。
func TestRideFall(t *testing.T) {
	w, db, g := setup(t)
	tiger := petByTemp(t, g, 193)
	c, cl := petOwner(t, w, db, "faller", 20, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, tiger, 1)
	w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = 100 * 100 })
	w.PetRide(id, slot)
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[slot].HP = 1
		en := enemyFighter(w, tiger, 30, battle.EnemySlot(0))
		en.Atk, en.FixAtk = 500, 500
		w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
	})
	cl.take()
	fell := false
	for turn := 0; turn < 20 && !fell; turn++ {
		w.BattleCommand(id, "guard", -1, -1)
		if tu, ok := find[*proto.BattleTurn](cl.take()); ok {
			for _, ev := range tu.Events {
				fell = fell || ev.Fall
			}
		}
	}
	if !fell {
		t.Fatal("骑宠 HP 1 应很快落马")
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight != nil {
			w.abandonBattle(e)
		}
		if e.pets.Ride != -1 || e.sprite != w.weaponSprite(e) || e.pets.Pets[slot].HP != 1 {
			t.Errorf("落马后应下来：ride %d sprite %d hp %d", e.pets.Ride, e.sprite, e.pets.Pets[slot].HP)
		}
	})
}

// 骑宠证书（ITEM_useLearnRideCode）与证书骑宠：帖拉所伊朵（机暴 100374）要 RIDE_PET0 才能骑。
func TestRideLicence(t *testing.T) {
	w, db, g := setup(t)
	robo := petByTemp(t, g, 304)
	c, cl := petOwner(t, w, db, "licensee", 20, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, robo, 1)
	w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = 100 * 100 })
	w.PetRide(id, slot)
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p != nil && p.Ride == slot {
		t.Fatal("没有证书不能骑机暴")
	}
	book := 0
	for itemID, d := range g.Items {
		if d.UseFunc == "ITEM_useLearnRideCode" && strings.HasPrefix(d.Argument, "RIDE_PET0|") {
			book = itemID
		}
	}
	if book == 0 {
		t.Skip("没有 RIDE_PET0 的证书")
	}
	giveItem(w, id, book)
	var bag int
	w.Do(func() {
		for i, it := range w.players[id].inv {
			if it != nil && it.ID == book {
				bag = i
			}
		}
	})
	w.ItemUse(id, bag, 0)
	if m, _ := find[*proto.ChatMsg](cl.take()); m == nil || !strings.Contains(m.Text, "学习了新的骑宠") {
		t.Fatalf("用了证书应学会：%+v", m)
	}
	w.PetRide(id, slot)
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p == nil || p.Ride != slot {
		t.Fatalf("有证书应能骑：%+v", p)
	}
	w.Do(func() {
		if s := w.players[id].sprite; s != 101305 {
			t.Errorf("形象 100000 骑机暴是 101305，实际 %d", s)
		}
	})
}

// 佩露夏（白虎 100872）：学了白虎证书（RIDE_PET12）后 FamilyRideFunction 仍算得出 104025..104036，
// 但它不在 ridepet 名单里，原版 FamilyRideCheck 为 0、宠物窗口不显示骑乘钮（#664）。正骑着时钮仍在，好下来。
func TestWhiteTigerHasNoRideButton(t *testing.T) {
	w, db, g := setup(t)
	if g.Ride.Rideable(100872) || g.Ride.LicenceIndex(100872) != 12 {
		t.Fatalf("原版 ridepet 不含佩露夏、petlist 第 12 格是佩露夏：%v %d", g.Ride.Rideable(100872), g.Ride.LicenceIndex(100872))
	}
	tiger := petByTemp(t, g, 777)
	if tmp := g.Battle.Temps[tiger.TempNo]; tmp == nil || tmp.Image != 100872 {
		t.Fatalf("模板 777 应是佩露夏 100872：%+v", tmp)
	}
	c, cl := petOwner(t, w, db, "white tiger", 20, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, tiger, 1)
	var pets *proto.Pets
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[slot].VariableAI = 100 * 100
		e.pets.Licence[0] |= 1 << 12
		if s := w.mountSprite(e, 100872); s != 104026 {
			t.Errorf("形象 %d 骑白虎按原版表是 104026，实际 %d", e.char.Sprite, s)
		}
		cl.take()
		w.sendPets(e)
		pets, _ = find[*proto.Pets](cl.take())
	})
	if pets == nil || pets.Pets[0].Rideable || pets.Pets[0].RideInfo != "no" {
		t.Fatalf("佩露夏不应显示骑乘钮：%+v", pets)
	}
	w.Do(func() {
		e := w.players[id]
		e.pets.Ride = slot // 旧存档里已经骑着的
		w.sendPets(e)
		pets, _ = find[*proto.Pets](cl.take())
	})
	if pets == nil || !pets.Pets[0].Rideable {
		t.Fatalf("正骑着的佩露夏应保留骑乘钮以便下来：%+v", pets)
	}
	w.PetRide(id, slot)
	w.Do(func() {
		if e := w.players[id]; e.pets.Ride != -1 || e.sprite != w.weaponSprite(e) {
			t.Errorf("再按一次应下来：ride %d sprite %d", e.pets.Ride, e.sprite)
		}
	})
}

// 骑乘训练师：特级班要先学过高级班（新角色是 140，已经超过），付 20000 石币后能骑所有等级。
func TestRiderman(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "Riderman", "riderman.conf")
	c, cl := besideNPC(t, w, db, "student", n)
	id := int(c.ID)
	w.Do(func() { w.players[id].char.Gold = 30000 })
	w.Do(func() {
		p := w.players[id]
		w.face(p, n)
		p.dir = (p.dir + 4) % 8
	})
	cl.take()
	w.Chat(id, "near", "请教骑乘", 0, 1)
	if win, _ := find[*proto.NpcWindow](cl.take()); win != nil {
		t.Fatal("背对训练师说话不应触发窗口")
	}
	w.Do(func() { w.face(w.players[id], n) })
	w.Chat(id, "near", "请教骑乘", 0, 1)
	win, _ := find[*proto.NpcWindow](cl.take())
	if win == nil || !strings.Contains(win.Text, "骑乘训练师") {
		t.Fatalf("应打开训练师选单：%+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, 0, "4") // 学习骑乘宠物
	win, _ = find[*proto.NpcWindow](cl.take())
	w.NpcWindowReply(id, n.id, win.Seq, 0, "4") // 特级班
	win, _ = find[*proto.NpcWindow](cl.take())
	if win == nil || !strings.Contains(win.Text, "20000") {
		t.Fatalf("应问特级班学费：%+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	win, _ = find[*proto.NpcWindow](cl.take())
	if win == nil || !strings.Contains(win.Text, "完成骑乘特级班") {
		t.Fatalf("应学会特级班：%+v", win)
	}
	w.Do(func() {
		e := w.players[id]
		if learnRide(e) != 200 || e.char.Gold != 10000 {
			t.Errorf("骑乘等级 %d、石币 %d", learnRide(e), e.char.Gold)
		}
	})
	w.Talk(id, n.id)
	start, _ := find[*proto.NpcWindow](cl.take())
	if start == nil {
		t.Fatal("再次报名时应能和训练师对话")
	}
	w.NpcWindowReply(id, n.id, start.Seq, 0, "4")
	menu, _ := find[*proto.NpcWindow](cl.take())
	if menu == nil || !strings.Contains(menu.Text, "特级班") {
		t.Fatal("再次报名时应打开课程菜单")
	}
	w.NpcWindowReply(id, n.id, menu.Seq, 0, "4")
	confirm, _ := find[*proto.NpcWindow](cl.take())
	if confirm == nil {
		t.Fatal("未找到特级班确认")
	}
	w.NpcWindowReply(id, n.id, confirm.Seq, BtnYes, "")
	result, _ := find[*proto.NpcWindow](cl.take())
	if result == nil || !strings.Contains(result.Text, "已经学会特级班") {
		t.Fatalf("已学完特级班应提示无需重复缴费：%+v", result)
	}
}
