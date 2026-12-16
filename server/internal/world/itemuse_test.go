package world

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// itemByFunc 找一种 usefunc 是 fn、参数含 sub 的道具（种类要是"其他"或"料理"，地图上才会用）。
func itemByFunc(t *testing.T, g *data.Game, fn, sub string) *data.ItemDef {
	t.Helper()
	var best *data.ItemDef
	for _, d := range g.Items {
		if d.UseFunc == fn && strings.Contains(d.Argument, sub) && (d.Type == data.ItemOther || d.Type == data.ItemDish) &&
			(best == nil || d.ID < best.ID) {
			best = d
		}
	}
	if best == nil {
		t.Skipf("没有 %s（%s）的道具", fn, sub)
	}
	return best
}

// bagSlot 放一个道具进道具栏，回传格位。
func bagSlot(w *World, id int, def *data.ItemDef) int {
	slot := -1
	w.Do(func() {
		e := w.players[id]
		slot = w.addItem(e.inv, w.newItem(def))
	})
	return slot
}

// 回复道具对宠物用（ITEM_useRecovery_Field）："X的耐久力回复N"；只回气力的道具对宠物没有作用、不用掉。
func TestItemRecoveryPet(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "feeder", 10, 60)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	w.Do(func() { w.players[id].pets.Pets[ps].HP = 1 })
	def := itemByFunc(t, g, "ITEM_useRecovery", "体")
	slot := bagSlot(w, id, def)
	cl.take()
	w.ItemUse(id, slot, ps+1)
	if !strings.Contains(fmtMsgs(cl.take()), "的耐久力回复") {
		t.Fatal("应说宠物的耐久力回复了多少")
	}
	w.Do(func() {
		if w.players[id].pets.Pets[ps].HP <= 1 {
			t.Error("宠物的 HP 应回复")
		}
	})
	mp := itemByFunc(t, g, "ITEM_useRecovery", "气")
	if strings.Contains(mp.Argument, "体") || strings.Contains(mp.Argument, "全") {
		t.Skip("找不到只回气力的道具")
	}
	s2 := bagSlot(w, id, mp)
	w.ItemUse(id, s2, ps+1)
	w.Do(func() {
		if w.players[id].inv[s2] == nil {
			t.Error("对宠物用只回气力的道具不应用掉")
		}
	})
}

// 技能罐头（ITEM_useSkillCanned）：对人用说"仅限宠物使用"；对宠物用开选技能栏的窗口，选了就学会、道具消失。
func TestSkillCanned(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "canner", 10, 60)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	def := itemByFunc(t, g, "ITEM_useSkillCanned", "")
	sk := g.Battle.Skills[data.Atoi(def.Argument)]
	if sk == nil {
		t.Skip("罐头的技能不在 petskill.txt")
	}
	slot := bagSlot(w, id, def)
	cl.take()
	w.ItemUse(id, slot, 0)
	if !strings.Contains(fmtMsgs(cl.take()), "仅限宠物使用") {
		t.Fatal("对人用应说仅限宠物使用")
	}
	w.ItemUse(id, slot, ps+1)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || win.Kind != "petskillslot" || win.Text != strconv.Itoa(ps) {
		t.Fatalf("应开选技能栏的窗口：%+v", win)
	}
	w.NpcWindowReply(id, 0, win.Seq, 0, "1")
	if !strings.Contains(fmtMsgs(cl.take()), "学习"+sk.Name) {
		t.Error("应学会技能")
	}
	w.Do(func() {
		e := w.players[id]
		if e.pets.Pets[ps].Skills[1] != sk.ID || e.inv[slot] != nil {
			t.Errorf("技能应在第 2 栏、道具消失：%v", e.pets.Pets[ps].Skills)
		}
	})
}

// Start with the angel reward already in the bag. This checks the current
// manual path independently of the reward draw and regional trainer rules.
func TestSkillCannedAngelMercy(t *testing.T) {
	w, db, g := setup(t)
	def := g.Items[2386]
	if sk := w.cannedSkill(def); sk == nil || sk.ID != 626 || sk.Func != "PETSKILL_ShowMercy" {
		t.Fatal("expected the Show Mercy manual")
	}
	c, cl := petOwner(t, w, db, "canmercy", 10, 60)
	id := int(c.ID)
	ps := givePet(t, w, id, enemyOfTemp(t, g, 1), 5)
	slot := bagSlot(w, id, def)
	w.Do(func() {
		w.players[id].pets.Pets[ps].Skills[1] = -1
	})
	open := func() int {
		t.Helper()
		cl.take()
		w.ItemUse(id, slot, ps+1)
		win, ok := find[*proto.NpcWindow](cl.take())
		if !ok || win.Kind != "petskillslot" || win.Text != strconv.Itoa(ps) {
			t.Fatal("missing skill slot picker for the selected pet")
		}
		return win.Seq
	}
	seq := open()
	w.NpcWindowReply(id, 0, seq, 0, "-1")
	w.Do(func() {
		e := w.players[id]
		if w.countItem(e, 2386) != 1 || e.pets.Pets[ps].Skills[1] != -1 {
			t.Error("cancel changed the manual or skill")
		}
	})
	seq = open()
	var learned string
	w.NpcWindowReply(id, 0, seq, 0, "1")
	w.Do(func() {
		e := w.players[id]
		if w.countItem(e, 2386) != 0 || e.pets.Pets[ps].Skills[1] != 626 {
			t.Error("expected one manual consumed and Show Mercy in the second slot")
		}
		learned = e.pets.String()
	})
	w.NpcWindowReply(id, 0, seq, 0, "0")
	w.Do(func() {
		if w.players[id].pets.String() != learned {
			t.Error("replayed confirmation changed the pet")
		}
	})
}

// 智慧之果（ITEM_Addexp）：设定百分比与时间、存起来；同样的百分比累加时间；打赢的经验照比例增加。
func TestAddExp(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "wise", 10, 60)
	id := int(c.ID)
	def := itemByFunc(t, g, "ITEM_Addexp", "增")
	power, minutes := argNum(def.Argument, "增", 0), argNum(def.Argument, "分", 0)
	slot := bagSlot(w, id, def)
	cl.take()
	w.ItemUse(id, slot, 0)
	if !strings.Contains(fmtMsgs(cl.take()), "学习经验的能力提升了") {
		t.Fatal("应说学习经验的能力提升了")
	}
	w.ItemUse(id, bagSlot(w, id, def), 0)
	w.Do(func() {
		e := w.players[id]
		if e.addExp.power != power || e.addExp.secs != 2*minutes*60 || e.char.AddExp == "" {
			t.Errorf("同样的百分比应累加时间：%+v", e.addExp)
		}
		if got := e.addExp.boost(100); got != 100+power {
			t.Errorf("经验应加 %d%%：%d", power, got)
		}
		// 每 300 秒扣一次
		before := e.addExp.secs
		w.tickAddExp(e)
		if e.addExp.secs != before-300 {
			t.Errorf("每 300 秒应扣 300：%d", e.addExp.secs)
		}
	})
}

// 体质（ITEM_Constitution）：把点数换回可分配点数；点数不够时"物品无效。"、不用掉。
func TestConstitution(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "body", 10, 60)
	id := int(c.ID)
	def := itemByFunc(t, g, "ITEM_Constitution", ":")
	slot := bagSlot(w, id, def)
	var before int
	w.Do(func() { e := w.players[id]; before = e.char.Points })
	cl.take()
	w.ItemUse(id, slot, 0)
	msgs := fmtMsgs(cl.take())
	w.Do(func() {
		e := w.players[id]
		if strings.Contains(msgs, "你的身体感到变化。") {
			if e.char.Points <= before {
				t.Error("应多出可分配的点数")
			}
		} else if !strings.Contains(msgs, "物品无效。") {
			t.Errorf("应说身体感到变化或物品无效：%s", msgs)
		}
	})
}

// 传送道具（ITEM_useWarp）：到参数的地点，用掉；有次数的飞行道具（ITEM_useWarpForNum）飞到记录的地点并记下现在的位置。
func TestItemWarp(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "flyer", 10, 60)
	id := int(c.ID)
	def := itemByFunc(t, g, "ITEM_useWarp", " ")
	p := strings.Fields(def.Argument)
	floor := data.Atoi(p[1])
	if g.Floors[floor] == nil {
		t.Skipf("没有 %d 号地图", floor)
	}
	slot := bagSlot(w, id, def)
	cl.take()
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		if e.floor != floor {
			t.Errorf("应传送到 %d：%d", floor, e.floor)
		}
	})

	num := itemByFunc(t, g, "ITEM_useWarpForNum", " ")
	if num.Uses < 2 {
		t.Skip("飞行道具的次数不到 2")
	}
	w.Do(func() { w.placeOnFloor(w.players[id], 100, 600, 450, 0) })
	s2 := bagSlot(w, id, num)
	cl.take()
	w.ItemUse(id, s2, 0)
	if !strings.Contains(fmtMsgs(cl.take()), "飞行纪录点(萨伊那斯,600,450)") {
		t.Error("应记下现在的位置")
	}
	w.Do(func() {
		it := w.players[id].inv[s2]
		if it == nil || it.Uses != num.Uses-1 || !strings.HasPrefix(it.Arg, "0 100 600 450") && !strings.Contains(it.Arg, " 100 600 450") {
			t.Errorf("道具应改写成新的地点、次数减一：%+v", it)
		}
	})
}

func TestItemWarpUsesNativePartyRules(t *testing.T) {
	w, db, game := setup(t)
	captain, leaderClient := petOwner(t, w, db, "warp-captain", 50, 60)
	member, memberClient := petOwner(t, w, db, "warp-member", 50, 60)
	leaderID, memberID := int(captain.ID), int(member.ID)
	single := itemByFunc(t, game, "ITEM_useWarp", "0 2000 ")
	group := itemByFunc(t, game, "ITEM_useWarp", "1 2000 ")
	recording := itemByFunc(t, game, "ITEM_useWarpForNum", " ")
	leaderSingle := bagSlot(w, leaderID, single)
	memberGroup := bagSlot(w, memberID, group)
	leaderGroup := bagSlot(w, leaderID, group)
	leaderRecording := bagSlot(w, leaderID, recording)
	const source, destination = 100, 2000
	point := strings.Fields(group.Argument)
	x, y := data.Atoi(point[2]), data.Atoi(point[3])
	w.Do(func() {
		leader, follower := w.players[leaderID], w.players[memberID]
		w.placeOnFloor(leader, source, 600, 450, 1)
		w.placeOnFloor(follower, source, 601, 450, 3)
		w.joinPartyMain(follower, leader)
		leader.inv[data.EquipSlots+10] = &Item{ID: 2609}
		follower.inv[data.EquipSlots+10] = &Item{ID: 2704}
		follower.inv[data.EquipSlots+11] = &Item{ID: 2517} // Wisdom crystal survives item warps.
		leader.inv[leaderRecording].Arg = fmt.Sprintf("0 %d %d %d", destination, x, y)
		leader.inv[leaderRecording].Uses = 2
	})
	leaderClient.take()
	memberClient.take()
	w.ItemUse(leaderID, leaderSingle, 0)
	w.ItemUse(memberID, memberGroup, 0)
	w.ItemUse(leaderID, leaderRecording, 0)
	if !strings.Contains(fmtMsgs(leaderClient.take()), "只能单人使用。") ||
		!strings.Contains(fmtMsgs(memberClient.take()), "队员无法使用。") {
		t.Error("each party role should receive the original rejection")
	}
	w.Do(func() {
		leader, follower := w.players[leaderID], w.players[memberID]
		if leader.floor != source || follower.floor != source || !leader.isLeader() || !follower.isFollower() ||
			leader.inv[leaderSingle] == nil || follower.inv[memberGroup] == nil {
			t.Error("a rejected single-use feather must retain the party, location and item")
		}
		if item := leader.inv[leaderRecording]; item == nil || item.Arg != "0 100 600 450" || item.Uses != 1 {
			t.Errorf("the recording item must spend a use and record the source before the original party rejection: %+v", item)
		}
	})

	w.ItemUse(leaderID, leaderGroup, 0)
	w.Do(func() {
		leader, follower := w.players[leaderID], w.players[memberID]
		if leader.party == nil || leader.party != follower.party || leader.inv[leaderGroup] != nil ||
			!w.hasItem(follower, 2517) || w.hasItem(leader, 2609) || w.hasItem(follower, 2704) {
			t.Error("the group warp should consume the leader's feather and remove only the native disallowed items")
		}
	})
	flushSaves(w)
	for index, actor := range []struct{ account, char int64 }{{captain.AccountID, captain.ID}, {member.AccountID, member.ID}} {
		got, err := db.GetCharacter(t.Context(), actor.account, actor.char)
		if err != nil || got.Floor != destination || got.X != x || got.Y != y || got.Dir != 1+2*index {
			t.Errorf("member %d did not persist the arrival and original direction: %d (%d,%d) dir=%d err=%v",
				index, got.Floor, got.X, got.Y, got.Dir, err)
		}
		items := parseInventory(got.Items)
		if items[data.EquipSlots+10] != nil || index == 1 && (items[data.EquipSlots+11] == nil || items[data.EquipSlots+11].ID != 2517) {
			t.Errorf("member %d did not persist the native inventory changes", index)
		}
	}
}

// 变身镜（ITEM_metamo）：变成自己的宠物，时间到了变回来；骑着时不能变。
func TestMetamo(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "mirror", 10, 60)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	var def *data.ItemDef
	for _, d := range g.Items {
		if d.UseFunc == "ITEM_metamo" && (d.Type == data.ItemOther || d.Type == data.ItemDish) && argNum(" "+d.Argument, " ", 0) > 0 {
			def = d
			break
		}
	}
	if def == nil {
		t.Skip("没有变身镜")
	}
	slot := bagSlot(w, id, def)
	cl.take()
	w.ItemUse(id, slot, ps+1)
	var petSprite int
	w.Do(func() {
		e := w.players[id]
		petSprite = e.pets.Pets[ps].Sprite
		if e.sprite != petSprite {
			t.Fatalf("应变成宠物的样子：%d %d", e.sprite, petSprite)
		}
	})
	if !strings.Contains(fmtMsgs(cl.take()), "变身成") {
		t.Error("应说变身成什么")
	}
	w.Do(func() {
		start := time.Now()
		w.now = func() time.Time { return start.Add(time.Hour) }
		w.tickPlayers()
		if e := w.players[id]; e.sprite == petSprite || e.metamo != nil {
			t.Error("时间到了应变回来")
		}
	})
	if !strings.Contains(fmtMsgs(cl.take()), "变身失效了。") {
		t.Error("应说变身失效了")
	}
}

func TestProfessionPointItem(t *testing.T) {
	w, db, g := setup(t)
	def := g.Items[24161]
	if def == nil || def.UseFunc != "ITEM_AddPRSkillPoint" || def.Argument != "5" {
		t.Fatal("expected skill point item 24161 (+5)")
	}
	c, cl := petOwner(t, w, db, "pointitem", 10, 60)
	id := int(c.ID)
	slot := bagSlot(w, id, def)
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil || e.char.ProfessionPoints != 0 {
			t.Error("unemployed character spent the item or gained points")
		}
		e.char.Profession = professionFighter
		w.useProfessionPoints(e, slot, def.Argument)
		if e.inv[slot] == nil || e.char.ProfessionPoints != 0 {
			t.Error("unmigrated profession must keep the item")
		}
		e.char.Profession = professionNone
		w.joinProfession(e, professionFighter)
		for _, arg := range []string{"", "5x", "0", "-1", "9223372036854775807"} {
			w.useProfessionPoints(e, slot, arg)
			if e.inv[slot] == nil || e.char.ProfessionPoints != 1 {
				t.Errorf("invalid argument %q changed state", arg)
			}
		}
	})
	cl.take()
	w.ItemUse(id, slot, 0)
	w.ItemUse(id, slot, 0)
	if strings.Count(fmtMsgs(cl.take()), "增加5点职业技能点数。") != 1 {
		t.Error("expected one +5 message")
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ProfessionPoints != 6 || !hasFlag(saved.EndEvents, legacyProfessionSkillsEvent) || parseInventory(saved.Items)[slot] != nil {
		t.Error("expected +5 and one item consumed after reload")
	}
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		if e.char.ProfessionPoints != 6 || e.inv[slot] != nil {
			t.Error("relogin lost points or restored item")
		}
	})
}

func TestProfessionPercentItem(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "skillpercent", 80, 60)
	id := int(c.ID)
	for num, arg := range map[int]string{24160: "50", 26058: "1"} {
		if def := g.Items[num]; def == nil || def.UseFunc != "ITEM_AddPRSkillPercent" || def.Argument != arg {
			t.Fatalf("unexpected profession item %d: %+v", num, def)
		}
	}
	slot := bagSlot(w, id, g.Items[26058])
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil {
			t.Error("unemployed character spent item")
		}
		e.char.Profession = professionFighter
	})
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil {
			t.Error("unmigrated character spent item")
		}
		e.char.Profession = professionNone
		w.joinProfession(e, professionFighter)
	})
	for _, raw := range []string{
		"[", "null", "[{}]", `[{"ID":23}]`, `[{"ID":23,"Proficiency":null}]`,
		`[{"ID":23,"Proficiency":9999},{"ID":24,"Proficiency":-1}]`,
		`[{"ID":23,"id":24,"Proficiency":1099}]`,
		`[{"ID":23,"ID":24,"Proficiency":1099}]`,
		`[{"ID":23,"Proficiency":1099,"Proficiency":0}]`,
		"[" + strings.Repeat(`{"ID":23,"Proficiency":1000},`, maxProfessionSkills) + `{"ID":24,"Proficiency":1000}]`,
	} {
		w.Do(func() { w.players[id].char.ProfessionSkills = raw })
		w.ItemUse(id, slot, 0)
		w.Do(func() {
			e := w.players[id]
			if e.inv[slot] == nil || e.char.ProfessionSkills != raw {
				t.Errorf("invalid record %q spent item or changed skills", raw)
			}
		})
	}
	w.Do(func() {
		e := w.players[id]
		game := *w.game
		game.ProfessionSkills = map[int]data.ProfessionSkill{23: {ID: 23, Class: professionFighter, Use: 1, MP: 7}}
		w.game = &game
		e.char.ProfessionSkills = `[{"ID":23,"Proficiency":1099},{"ID":24,"Proficiency":9999},{"ID":25,"Proficiency":10000}]`
	})
	for _, tc := range []struct{ num, value, rank int }{{26058, 1199, 1}, {24160, 6199, 6}} {
		if tc.num == 24160 {
			slot = bagSlot(w, id, g.Items[tc.num])
		}
		cl.take()
		w.ItemUse(id, slot, 0)
		w.ItemUse(id, slot, 0)
		if strings.Count(fmtMsgs(cl.take()), "所有职业技能熟练度上升") != 1 {
			t.Error("expected one success message")
		}
		flushSaves(w)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`[{"ID":23,"Proficiency":%d},{"ID":24,"Proficiency":10000},{"ID":25,"Proficiency":10000}]`, tc.value)
		if saved.ProfessionSkills != want || saved.ProfessionPoints != 1 || parseInventory(saved.Items)[slot] != nil {
			t.Fatalf("item %d saved %s", tc.num, saved.ProfessionSkills)
		}
		w.Leave(id, cl)
		flushSaves(w)
		saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		w.Do(func() {
			e := w.players[id]
			if e.char.ProfessionSkills != want || e.inv[slot] != nil {
				t.Error("relogin changed skills or restored item")
				return
			}
			_, use, ok := w.activeProfessionSkill(e, learnedProfessionSkills(e)[0])
			if !ok || use.Rank != tc.rank {
				t.Errorf("expected active attack rank %d, got %+v", tc.rank, use)
			}
		})
	}
	for _, raw := range []string{"", "[]", `[{"ID":23,"Proficiency":10000}]`} {
		w.Do(func() { w.players[id].char.ProfessionSkills = raw })
		slot = bagSlot(w, id, g.Items[24160])
		w.ItemUse(id, slot, 0)
		w.Do(func() {
			e := w.players[id]
			if e.inv[slot] != nil || e.char.ProfessionSkills != raw {
				t.Errorf("expected consumption without gain for %q", raw)
			}
		})
	}
}

func TestSkillCannedSelection(t *testing.T) {
	for _, scenario := range []string{"moved manual", "replaced pet", "changed skill", "away", "cancel and delayed answer"} {
		t.Run(scenario, func(t *testing.T) {
			w, db, g := setup(t)
			c, cl := petOwner(t, w, db, "canselect", 80, 100)
			id := int(c.ID)
			ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
			other := givePet(t, w, id, petEnemy(t, g, 1), 5)
			slot := bagSlot(w, id, g.Items[1751])
			second := bagSlot(w, id, g.Items[1752])
			open := func(slot int) int {
				t.Helper()
				cl.take()
				w.ItemUse(id, slot, ps+1)
				m, ok := find[*proto.NpcWindow](cl.take())
				if !ok || m.Kind != "petskillslot" {
					t.Fatal("no skill selection")
				}
				return m.Seq
			}
			seq := open(slot)
			firstID, secondID := 1751, 1752
			var current int
			switch scenario {
			case "moved manual":
				w.ItemMove(id, slot, second)
				firstID, secondID = secondID, firstID
			case "replaced pet":
				w.Do(func() { b := w.players[id].pets; b.Pets[ps], b.Pets[other] = b.Pets[other], b.Pets[ps] })
			case "changed skill":
				w.Do(func() { w.players[id].pets.Pets[ps].Skills[1] = 613 })
			case "away":
				w.Do(func() { w.players[id].pets.Pets[ps].Away = true })
			case "cancel and delayed answer":
				w.NpcWindowReply(id, 0, seq, 0, "-1")
				current = open(second)
			}
			var before string
			w.Do(func() { before = w.players[id].pets.String() })
			w.NpcWindowReply(id, 0, seq, 0, "1")
			w.Do(func() {
				e := w.players[id]
				if e.inv[slot] == nil || e.inv[slot].ID != firstID || e.inv[second] == nil || e.inv[second].ID != secondID || e.pets.String() != before {
					t.Error("stale response changed manual or pet")
				}
			})
			if current != 0 {
				w.NpcWindowReply(id, 0, current, 0, "1")
				w.NpcWindowReply(id, 0, current, 0, "0")
				w.Do(func() {
					e := w.players[id]
					if e.inv[slot] == nil || e.inv[second] != nil || e.pets.Pets[ps].Skills[1] != 607 || e.pets.Pets[ps].Skills[0] == 607 {
						t.Error("current answer failed or replayed")
					}
				})
			}
		})
	}
}

func TestSkillCannedUnavailable(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "cannot", 80, 100)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	for _, num := range []int{26360, 26361, 26362} {
		def := g.Items[num]
		if def == nil || g.Battle.Skills[data.Atoi(def.Argument)] != nil {
			t.Fatalf("check missing skill fixture %d", num)
		}
		slot := bagSlot(w, id, def)
		cl.take()
		w.ItemUse(id, slot, ps+1)
		msgs := cl.take()
		if _, ok := find[*proto.NpcWindow](msgs); ok || !strings.Contains(fmtMsgs(msgs), "未消耗") {
			t.Errorf("%d missing refusal", num)
		}
		w.Do(func() {
			if it := w.players[id].inv[slot]; it == nil || it.ID != num {
				t.Error("manual lost")
			}
		})
	}
}

func TestSkillCannedCombinedMissingMagic(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "book", 80, 100)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	for num := 18887; num <= 18898; num++ {
		def := g.Items[num]
		if def == nil || def.Argument != strconv.Itoa(800+num-18887) {
			t.Fatalf("book %d changed", num)
		}
		var original *Item
		w.Do(func() {
			e := w.players[id]
			e.pets.Pets[ps].Skills[1] = 2
			original = w.newItem(def)
			e.inv[42] = original
		})
		cl.take()
		w.ItemUse(id, 42, ps+1)
		msgs := cl.take()
		if _, ok := find[*proto.NpcWindow](msgs); ok || !strings.Contains(fmtMsgs(msgs), "未消耗") {
			t.Errorf("%d: expected refusal", num)
		}
		w.Do(func() {
			e := w.players[id]
			if e.inv[42] != original || e.pets.Pets[ps].Skills[1] != 2 {
				t.Errorf("%d changed slot", num)
			}
		})
	}
}

func TestSkillCannedCombinedPool(t *testing.T) {
	skill := &data.Skill{ID: 800, Func: "PETSKILL_Combined"}
	book := &data.ItemDef{UseFunc: "ITEM_useSkillCanned", Argument: "800"}
	w := &World{game: &data.Game{Battle: &data.BattleData{Skills: map[int]*data.Skill{800: skill}, Magics: map[int]*data.Magic{21: {ID: 21}}}}}
	for _, tc := range []struct {
		option string
		want   bool
	}{
		{"综合法|1|470|21", false}, {"综合法|2|470|21", true}, {"综合法|1|21", true}, {"综合法|3|470", false}, {"综合法|0|21", true}, {"综合法|1", false},
	} {
		skill.Option = tc.option
		if (w.cannedSkill(book) != nil) != tc.want {
			t.Errorf("unexpected eligibility for %s", tc.option)
		}
	}
}

func TestSkillCannedCombinedRecheckAndRetry(t *testing.T) {
	game := *testWorldGame(t)
	book := *game.Battle
	book.Magics = maps.Clone(book.Magics)
	game.Battle = &book
	w, db, g := setupWithGame(t, &game)
	c, cl := petOwner(t, w, db, "retrybook", 80, 100)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	slot := bagSlot(w, id, g.Items[18887])
	w.Do(func() { w.players[id].pets.Pets[ps].Skills[1] = 2 })
	for _, remove := range []bool{true, false} {
		// Simulate a partial table, then a missing dependency at confirmation.
		w.Do(func() { book.Magics[470] = &data.Magic{ID: 470, Func: "MAGIC_Recovery"} })
		cl.take()
		w.ItemUse(id, slot, ps+1)
		win, ok := find[*proto.NpcWindow](cl.take())
		if !ok || win.Kind != "petskillslot" {
			t.Fatal("expected selection")
		}
		if remove {
			w.Do(func() { delete(book.Magics, 470) })
		}
		w.NpcWindowReply(id, 0, win.Seq, 0, "1")
		if remove && !strings.Contains(fmtMsgs(cl.take()), "未消耗") {
			t.Error("missing refusal")
		}
		w.Do(func() {
			e := w.players[id]
			got := e.pets.Pets[ps].Skills[1]
			it := e.inv[slot]
			if remove {
				if got != 2 || it == nil || it.ID != 18887 {
					t.Error("lost manual or original skill")
				}
			} else if got != 800 || it != nil {
				t.Error("retry failed")
			}
		})
	}
}

func TestSkillCannedUnregistered(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "unavailable", 80, 100)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	for _, num := range []int{21594, 21626, 21627} {
		def := g.Items[num]
		if def == nil || g.Battle.Skills[data.Atoi(def.Argument)] == nil {
			t.Fatalf("expected defined skill for %d", num)
		}
		slot := bagSlot(w, id, def)
		var before string
		w.Do(func() { before = w.players[id].pets.String() })
		cl.take()
		w.ItemUse(id, slot, ps+1)
		msgs := cl.take()
		if _, ok := find[*proto.NpcWindow](msgs); ok || !strings.Contains(fmtMsgs(msgs), "未消耗") {
			t.Errorf("no refusal for %d", num)
		}
		w.Do(func() {
			e := w.players[id]
			if it := e.inv[slot]; it == nil || it.ID != num || e.pets.String() != before {
				t.Errorf("changed pet or book for %d", num)
			}
		})
	}
}

func TestSkillCannedCallbackChanged(t *testing.T) {
	game := *testWorldGame(t)
	book := *game.Battle
	book.Skills = maps.Clone(book.Skills)
	game.Battle = &book
	w, db, g := setupWithGame(t, &game)
	c, cl := petOwner(t, w, db, "recheck", 80, 100)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 5)
	slot := bagSlot(w, id, g.Items[1751])
	cl.take()
	w.ItemUse(id, slot, ps+1)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || win.Kind != "petskillslot" {
		t.Fatal("expected selection")
	}
	var before string
	w.Do(func() {
		before = w.players[id].pets.String()
		changed := *book.Skills[609]
		changed.Func = "PETSKILL_Relifeact"
		book.Skills[609] = &changed
	})
	w.NpcWindowReply(id, 0, win.Seq, 0, "1")
	if !strings.Contains(fmtMsgs(cl.take()), "未消耗") {
		t.Error("missing refusal")
	}
	w.Do(func() {
		e := w.players[id]
		if it := e.inv[slot]; it == nil || it.ID != 1751 || e.pets.String() != before {
			t.Error("changed pet or book")
		}
	})
}

func TestItemWarpAutomaticPassenger(t *testing.T) {
	w, db, g := setup(t)
	a, _ := petOwner(t, w, db, "leader", 50, 60)
	b, _ := petOwner(t, w, db, "follower", 50, 60)
	group := itemByFunc(t, g, "ITEM_useWarp", "1 2000 ")
	slot := bagSlot(w, int(a.ID), group)
	recording := itemByFunc(t, g, "ITEM_useWarpForNum", " ")
	saved := bagSlot(w, int(a.ID), recording)
	w.Do(func() {
		leader, member := w.players[int(a.ID)], w.players[int(b.ID)]
		w.placeOnFloor(leader, 100, 600, 450, 1)
		w.placeOnFloor(member, 100, 601, 450, 3)
		w.joinPartyMain(member, leader)
		member.inv[data.EquipSlots+10] = &Item{ID: 2704}
		if member.party == nil {
			t.Error("party")
			return
		}
		task := &playerAssistTask{state: "running", training: &playerAssistTraining{confirmTicket: true}}
		leader.assistTask = task
		gold := leader.char.Gold
		w.usePlayerTrainingFeather(leader, task, activities.NativeRouteStep{To: 3000})
		if task.state != "paused" || task.detail != automaticWarpAdvice || leader.char.Gold != gold {
			t.Error("training should stop before purchase", task.detail)
		}
		leader.assistTask = nil
		leader.inv[saved].Arg = group.Argument
		leader.inv[saved].Uses = 2
		w.useWarpForNum(leader, saved, recording)
		if leader.inv[saved] == nil || leader.inv[saved].Uses != 2 || leader.inv[saved].Arg != group.Argument {
			t.Error("recording changed")
		}
		w.useWarp(leader, slot, group)
		w.itemUse(leader, slot, 0)
		if leader.floor != 100 || member.floor != 100 || leader.inv[slot] == nil || !w.hasItem(member, 2704) {
			t.Error("passenger lost quest item")
		}
		member.inv[data.EquipSlots+10] = nil
		w.useWarp(leader, slot, group)
		if leader.floor != 2000 || member.floor != 2000 || leader.inv[slot] != nil {
			t.Error("safe flight blocked")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestItemWarpManualLuggage(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "sender", 50, 60)
	member, _ := petOwner(t, w, db, "passenger", 50, 60)
	id, other := int(c.ID), int(member.ID)
	group := itemByFunc(t, g, "ITEM_useWarp", "1 2000 ")
	ticket := bagSlot(w, id, group)
	record := bagSlot(w, id, itemByFunc(t, g, "ITEM_useWarpForNum", " "))
	const last = data.ItemSlots - 1
	w.Do(func() {
		e, p := w.players[id], w.players[other]
		w.placeOnFloor(e, 100, 600, 450, 1)
		w.placeOnFloor(p, 100, 601, 450, 3)
		e.inv[record].Arg = "1 2000 65 58"
		e.inv[record].Uses = 2
		e.inv[last] = w.newItem(g.Items[1528])
		w.joinPartyMain(p, e)
	})
	for _, slot := range []int{ticket, record} {
		cl.take()
		w.ItemUse(id, slot, 0)
		if !strings.Contains(fmtMsgs(cl.take()), "携带货物无法使用。") {
			t.Error("missing cargo refusal", slot)
		}
		w.Do(func() {
			e := w.players[id]
			it := e.inv[record]
			if e.floor != 100 || w.players[other].floor != 100 || e.inv[ticket] == nil || !w.hasItem(e, 1528) || it == nil || it.Arg != "1 2000 65 58" || it.Uses != 2 {
				t.Error("flight changed items or position")
			}
		})
	}
	w.Do(func() {
		e, p := w.players[id], w.players[other]
		p.inv[last], e.inv[last] = e.inv[last], w.newItem(g.Items[2405])
	})
	w.ItemUse(id, ticket, 0)
	w.Do(func() {
		e, p := w.players[id], w.players[other]
		if e.floor != 2000 || p.floor != 2000 || e.inv[ticket] != nil || !w.hasItem(e, 2405) || !w.hasItem(p, 1528) {
			t.Error("passenger luggage or courier box blocked native trip")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestItemWarpRecordingLuggage(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "record", 10, 60)
	id := int(c.ID)
	d := itemByFunc(t, g, "ITEM_useWarpForNum", "0 ")
	if d.Uses < 2 || !strings.HasPrefix(d.Argument, "0 ") {
		t.Fatal("expected native single recording ticket")
	}
	slot := bagSlot(w, id, d)
	luggage := bagSlot(w, id, g.Items[1528])
	var before string
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 100, 600, 450, 0)
		e.inv[slot].Arg = "0 invalid 2 3"
		e.inv[slot].Uses = 2
	})
	cl.take()
	w.ItemUse(id, slot, 0)
	if strings.Contains(fmtMsgs(cl.take()), "携带货物无法使用。") {
		t.Error("malformed record must fail before luggage check")
	}
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot].Uses != 2 || e.inv[slot].Arg != "0 invalid 2 3" {
			t.Error("malformed record changed")
		}
		e.inv[slot] = w.newItem(d)
		before = e.inv.String()
	})
	w.ItemUse(id, slot, 0)
	if !strings.Contains(fmtMsgs(cl.take()), "携带货物无法使用。") {
		t.Error("missing refusal")
	}
	w.Do(func() {
		e := w.players[id]
		if e.floor != 100 || e.inv[slot] == nil || e.inv.String() != before || e.inv[luggage] == nil {
			t.Error("lost charge or cargo")
		}
		e.inv[luggage] = nil
	})
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		it := e.inv[slot]
		if it == nil || it.Arg != "0 100 600 450" || it.Uses != d.Uses-1 || e.floor != data.Atoi(strings.Fields(d.Argument)[1]) {
			t.Error("native recording failed after unloading", it, e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
