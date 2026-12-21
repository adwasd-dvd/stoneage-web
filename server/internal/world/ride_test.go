package world

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// petByTemp 找模板编号为 tempNo 的可捕获敌人。
func petByTemp(t *testing.T, g *data.Game, tempNo int) *data.Enemy {
	return petEnemy(t, g, tempNo)
}

func TestInlayEquipmentRideKeepsOriginalSprite(t *testing.T) {
	w, db, g := setup(t)
	// The blue dog template and the ride table must move together (#685).
	// Keep the original Ca exercise on legacy data and always exercise Cg.
	dog := g.Battle.Temps[1421]
	if dog == nil || (dog.Image != 104104 && dog.Image != 104052) {
		t.Fatalf("未知的拉鲁拉哥模板：%+v", dog)
	}
	rewired := dog.Image == 104052
	for _, row := range []struct {
		pet, mount int
		code       string
	}{
		{100307, 104100, "Cb"}, {100348, 104112, "Ca"}, {100360, 104137, "Cc"},
		{104124, 104125, "Cd"}, {100904, 100444, "Ce"}, {100370, 100425, "Cf"}, {100369, 100424, "Cg"},
	} {
		if rewired {
			switch row.code {
			case "Ca", "Cb", "Cc":
				row.code, row.mount = "", 0
				if g.Ride.Rideable(row.pet) {
					t.Errorf("缺少专属骑乘图的宠物 %d 仍可骑乘", row.pet)
				}
			case "Cd":
				if code, image := g.Ride.EquipmentRide(100000, row.pet); code != "" || image != 0 || g.Ride.Rideable(row.pet) {
					t.Error("旧蓝狗图号仍提供骑乘资格")
				}
				row.pet, row.mount = 104052, 104053
			}
		}
		if code, image := g.Ride.EquipmentRide(100000, row.pet); code != row.code || image != row.mount {
			t.Fatalf("精工骑乘表不符，宠物 %d：%q %d，预期 %q %d", row.pet, code, image, row.code, row.mount)
		}
	}
	if !rewired {
		checkInlayRide(t, w, db, g, "inlay rider", 242, 100348, 104112, "Ca")
	} else {
		checkInlayRide(t, w, db, g, "old dog rider", 1421, 104052, 104053, "Cd")
	}
	checkInlayRide(t, w, db, g, "hawk rider", 293, 100369, 100424, "Cg")
}

func checkInlayRide(t *testing.T, w *World, db store.Store, g *data.Game, name string, temp, petSprite, mountSprite int, code string) {
	t.Helper()
	gear := g.Items[1780]
	if gear == nil || gear.TypeCode != "INSLAY" || data.EquipSlot(gear.Type) != data.SlotArm {
		t.Fatal("需要本服实际精工武器")
	}
	c, client := petOwner(t, w, db, name, 120, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, enemyOfTemp(t, g, temp), 1)
	const bagSlot = data.EquipSlots
	w.Do(func() {
		e := w.players[id]
		if temp == 1421 {
			e.pets.Pets[slot].Sprite = 104104 // legacy saved dog
		}
		if w.petSprite(e.pets.Pets[slot]) != petSprite || e.pets.Licence != [3]uint32{} {
			t.Error("expected unlicensed pet with matching display")
		}
		e.inv[bagSlot] = w.newItem(gear)
		e.inv[bagSlot].Inlay = code
		if w.mountSprite(e, petSprite) != 0 || !strings.Contains(w.rideInfo(e, e.pets.Pets[slot]), "精工装备") {
			t.Error("背包内的精工武器不提供资格，宠物详情应说明条件")
		}
	})
	w.ItemMove(id, bagSlot, data.SlotArm)
	client.take()
	w.Do(func() {
		e := w.players[id]
		e.inv[data.SlotArm].Inlay = "NULL|NULL|NULL|NULL|NULL|" + code
		if w.mountSprite(e, petSprite) != 0 {
			t.Error("原版不会读取第六个镶嵌位")
		}
		e.inv[data.SlotArm].Inlay = "NULL|NULL|NULL|NULL|" + code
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
	if !strings.Contains(rideQueryList(t, w, id, client), fmt.Sprintf("%d  有资格  骑乘中", petSprite)) {
		t.Fatal("query missed mounted inlay")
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
	w.Do(func() {
		e := w.players[id]
		if e.pets.Ride != slot || w.mount(e) == nil || !w.petInfo(e, slot).Rideable || e.pets.Licence != [3]uint32{} || temp == 1421 && e.pets.Pets[slot].Sprite != 104104 {
			t.Error("reconnect lost mount or changed licence or stored sprite")
		}
	})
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

// Only the three retired entries and the new Cd marker are needed to
// exercise logins against both sides of the table change in one process.
func TestInlayEquipmentRideRetiredOnLogin(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "ride"), 0700); err != nil {
		t.Fatal(err)
	}
	table := func(text string) *data.Ride {
		if err := os.WriteFile(filepath.Join(dir, "ride", "familyridefunction.lua"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return data.LoadRide(dir)
	}
	original := table(`EquipagePetlist = {{100307,"Cb"},{100348,"Ca"},{100360,"Cc"}}
EquipageRideNoList = {{104100,104112,104137}}`)
	candidate := table(`EquipagePetlist = {{104052,"Cd"}}
EquipageRideNoList = {{104053}}`)
	for _, tc := range []struct {
		temp, image int
		code        string
	}{{141, 104100, "Cb"}, {242, 104112, "Ca"}, {272, 104137, "Cc"}} {
		t.Run(tc.code, func(t *testing.T) {
			w, db, g := setup(t)
			old, next := original, candidate
			if g.Battle.Temps[1421].Image == 104052 {
				next = g.Ride
			} else {
				old = g.Ride
			}
			switchTable := func(r *data.Ride) { w.Do(func() { clone := *g; clone.Ride = r; w.game = &clone }) }
			switchTable(old)
			c, cl := petOwner(t, w, db, "old rider", 120, 100)
			id := int(c.ID)
			slot := givePet(t, w, id, enemyOfTemp(t, g, tc.temp), 1)
			w.Do(func() {
				e := w.players[id]
				item := w.newItem(g.Items[1780])
				item.Inlay = tc.code
				e.inv[data.SlotArm] = item
				e.pets.Battle = slot
				e.pets.Licence[1] = 1
			})
			w.PetRide(id, slot)
			w.Leave(id, cl)
			if !w.Flush(2 * time.Second) {
				t.Fatal("save timed out")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			bag := parsePets(saved.Pets)
			if bag.Ride != slot || bag.Battle != slot || bag.RideInlaySprite != tc.image {
				t.Fatalf("old rider was not mounted: %d %d %d", bag.Ride, bag.Battle, bag.RideInlaySprite)
			}
			switchTable(next)
			w.Enter(saved, &fakeClient{})
			w.Do(func() {
				e := w.players[id]
				if e.pets.Ride != -1 || e.pets.RideInlaySprite != 0 || w.mount(e) != nil || w.petInfo(e, slot).Rideable {
					t.Error("retired mount still active on login")
				}
				if e.pets.Battle != slot || e.pets.Pets[slot].TempNo != tc.temp || e.pets.Licence != bag.Licence {
					t.Error("battle slot, pet or licence changed")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
