package world

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/petfusion"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 融合的栏位都是 omitempty：一般宠物的存档不变，蛋的栏位存得回来（#584）。
func TestPetFusionFieldsSaveRoundTrip(t *testing.T) {
	b, err := json.Marshal(&Pet{TempNo: 1, Name: "乌力"})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, "fused") || strings.Contains(s, "egg") {
		t.Fatalf("ordinary pets should not save fusion fields: %s", s)
	}
	egg := &Pet{TempNo: 1045, Fused: 1, Egg: &PetEgg{Target: 1001, Feeds: 40, Last: 1_700_000_000, Nutrient: [4]int{0, 25, 0, 0}}}
	if b, err = json.Marshal(egg); err != nil {
		t.Fatal(err)
	}
	var back Pet
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Fused != 1 || back.Egg == nil || *back.Egg != *egg.Egg {
		t.Fatalf("egg round trip: %s → %+v", b, back)
	}
}

// repoFeatureNPCs 让融合测试也能在 STONEAGE_TEST_DATA 指向原版数据时跑：原版没有本服补的融合 NPC
// （gamedata/npc/add80/sa50/petfusion、bone），就从仓库的 gamedata/npc 读出写了 feature= 的那几个放进世界。
func repoFeatureNPCs(t *testing.T, w *World) {
	t.Helper()
	have := false
	w.Do(func() { have = len(w.featureNPCs) > 0 })
	if have {
		return
	}
	dir := filepath.Join("..", "..", "..", "gamedata", "npc")
	if _, err := os.Stat(filepath.Join(dir, "add80", "sa50", "petfusion", "petfusion.create")); err != nil {
		t.Skip("repository gamedata/npc (pet fusion NPCs) is not checked out")
	}
	defs, err := data.LoadNPCs(dir)
	if err != nil {
		t.Fatal(err)
	}
	var extra []*data.NPC
	for i := range defs {
		if defs[i].Feature != "" {
			extra = append(extra, &defs[i])
		}
	}
	w.Do(func() {
		for i, n := range extra {
			if w.game.Floors[n.Floor] == nil {
				continue
			}
			e := &entity{id: 3_000_000 + i, kind: "npc", name: n.Name, sprite: n.Sprite, floor: n.Floor, x: n.X, y: n.Y, dir: n.Dir, npc: n}
			w.addToFloor(e)
			w.featureNPCs = append(w.featureNPCs, e)
		}
		w.updateFeatureNPCs()
	})
}

// enablePetFusion 打开 rules.petFusion 并显示融合的 NPC；clock 是假的时钟（之后用 advance 往前拨）。
func enablePetFusion(t *testing.T, w *World) (advance func(time.Duration)) {
	t.Helper()
	repoFeatureNPCs(t, w)
	clock := time.Unix(1_800_000_000, 0)
	w.Do(func() {
		w.Rules.PetFusion = true
		w.now = func() time.Time { return clock }
		w.updateFeatureNPCs()
	})
	return func(d time.Duration) { w.Do(func() { clock = clock.Add(d) }) }
}

// 融合的 NPC（三个村的助手与博士弟子）和加加村的猎人、法师都写了 feature=petFusion：设定关着时看不到也不能说话。
func TestPetFusionNPCsFollowTheFlag(t *testing.T) {
	w, db, _ := setup(t)
	repoFeatureNPCs(t, w)
	var fusion, explain, bone []*entity
	w.Do(func() {
		for _, n := range w.featureNPCs {
			switch {
			case n.npc.Function == "PetFusion":
				fusion = append(fusion, n)
			case strings.Contains(n.npc.Arg, "博士"):
				explain = append(explain, n)
			case n.floor == 3000:
				bone = append(bone, n)
			}
			if !n.hidden() {
				t.Errorf("%s (%d) should be hidden while petFusion is off", n.name, n.floor)
			}
		}
	})
	if len(fusion) != 3 || len(explain) != 3 || len(bone) != 2 {
		t.Fatalf("fusion %d, explainers %d, bone NPCs %d; want 3, 3, 2", len(fusion), len(explain), len(bone))
	}
	floors := map[int]bool{}
	for _, n := range fusion {
		floors[n.floor] = true
		if n.npc.Function != "PetFusion" || n.npc.Feature != "petFusion" {
			t.Fatalf("fusion NPC data: %+v", n.npc)
		}
	}
	if !floors[2000] || !floors[4000] || !floors[7000] {
		t.Fatalf("fusion NPC floors: %v", floors)
	}
	c, cl := besideNPC(t, w, db, "fusionoff", fusion[0])
	if win, _ := exTalk(w, cl, int(c.ID), fusion[0]); win != nil {
		t.Fatalf("hidden NPC answered: %+v", win)
	}
	enablePetFusion(t, w)
	w.Do(func() {
		for _, n := range w.featureNPCs {
			if n.hidden() || n.sprite != n.npc.Sprite {
				t.Errorf("%s (%d) should show once petFusion is on", n.name, n.floor)
			}
			for _, o := range w.floors[n.floor] {
				if o != n && o.npc != nil && !o.hidden() && o.x == n.x && o.y == n.y {
					t.Errorf("%s shares (%d,%d,%d) with %s", n.name, n.floor, n.x, n.y, o.name)
				}
			}
		}
	})
}

// 加加村：猎人给龙骨（身上没有时），法师把龙骨换成龙骨粉末（tier 4–5 营养剂的材料）。
func TestPetFusionBoneNPCs(t *testing.T) {
	w, db, _ := setup(t)
	enablePetFusion(t, w)
	var hunter, mage *entity
	w.Do(func() {
		for _, n := range w.featureNPCs {
			switch {
			case n.floor == 3000 && strings.Contains(n.npc.Args[0], "bone1.arg"):
				hunter = n
			case n.floor == 3000 && strings.Contains(n.npc.Args[0], "bone.arg"):
				mage = n
			}
		}
	})
	if hunter == nil || mage == nil {
		t.Fatal("missing 加加村 bone NPCs")
	}
	c, cl := besideNPC(t, w, db, "bonehunter", hunter)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level = 10 })
	win, _ := exTalk(w, cl, id, hunter)
	if win == nil || !strings.Contains(win.Text, "骨头") {
		t.Fatalf("hunter offer: %+v", win)
	}
	for win != nil && exCount(w, id, 1622) == 0 {
		button := BtnYes
		if win.Buttons&BtnYes == 0 {
			button = BtnOK
		}
		win, _ = exReply(w, cl, id, hunter, win, button)
	}
	if exCount(w, id, 1622) != 1 {
		t.Fatal("hunter should give 龙骨 1622")
	}
	w.Do(func() { w.placeOnFloor(w.players[id], mage.floor, mage.x+1, mage.y, 2) })
	cl.take()
	win, _ = exTalk(w, cl, id, mage)
	for win != nil && exCount(w, id, 1586) == 0 {
		button := BtnYes
		if win.Buttons&BtnYes == 0 {
			button = BtnOK
		}
		win, _ = exReply(w, cl, id, mage, win, button)
	}
	if exCount(w, id, 1586) != 1 || exCount(w, id, 1622) != 0 {
		t.Fatalf("mage should swap 龙骨 for 龙骨粉末: %d %d", exCount(w, id, 1586), exCount(w, id, 1622))
	}
}

// 完整流程（假时钟）：选主宠与副宠 → 一次换成宠物蛋 → 一小时喂一次、40 次孵化；中间超过 2.5 小时没喂会变差；上线重新计时。
func TestPetFusionThroughHatch(t *testing.T) {
	w, db, g := setup(t)
	advance := enablePetFusion(t, w)
	n := findNPC(t, w, "PetFusion", "petfusion.arg")
	c, cl := besideNPC(t, w, db, "fuser", n)
	id := int(c.ID)
	uri := petEnemy(t, g, 1)
	main, sub := enemyPet(t, w, uri.ID, 100, c.ID), enemyPet(t, w, uri.ID, 30, c.ID)
	main.Skills = [7]int{1, 601, -1, -1, -1, -1, -1}
	keep := enemyPet(t, w, uri.ID, 5, c.ID)
	w.Do(func() {
		p := w.players[id]
		w.addPet(p, main)
		w.addPet(p, sub)
		w.addPet(p, keep)
		p.pets.Battle = 1
		w.petsChanged(p)
	})
	cl.take()

	win, _ := exTalk(w, cl, id, n)
	if win == nil || win.Buttons != BtnYesNo || !strings.Contains(win.Text, "准备好要进行融合") {
		t.Fatalf("start window: %+v", win)
	}
	win, _ = exReply(w, cl, id, n, win, BtnYes)
	if win == nil || win.Kind != "petfusion" || !strings.Contains(win.Text, "最多只能三只") {
		t.Fatalf("pet select window: %+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "1|1")
	if msgs := chatTexts(cl); !strings.Contains(msgs, "同一只宠物不能选两次") {
		t.Fatalf("same slot twice: %q", msgs)
	}
	// 失败时父母、出战格都不动
	w.Do(func() {
		p := w.players[id]
		if p.pets.Pets[0] != main || p.pets.Pets[1] != sub || p.pets.Battle != 1 {
			t.Fatalf("a refused fusion changed the pets: %v battle %d", p.pets.Pets, p.pets.Battle)
		}
	})
	win, _ = exTalk(w, cl, id, n) // 失败后窗口就关了，重新说话
	win, _ = exReply(w, cl, id, n, win, BtnYes)
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "1|2|0")
	if msgs := chatTexts(cl); !strings.Contains(msgs, "拿到宠物蛋") {
		t.Fatalf("fusion message: %q", msgs)
	}
	var egg *Pet
	eggSlot := -1
	w.Do(func() {
		p := w.players[id]
		for i, pet := range p.pets.Pets {
			switch {
			case pet == main || pet == sub:
				t.Errorf("parent still in slot %d", i)
			case pet != nil && pet.Egg != nil:
				egg, eggSlot = pet, i
			}
		}
		if p.pets.Pets[2] != keep || p.pets.Battle != -1 {
			t.Errorf("other pets and the battle slot: %v battle %d", p.pets.Pets, p.pets.Battle)
		}
	})
	if egg == nil {
		t.Fatal("no egg")
	}
	eggTemp := g.Battle.Temps[g.Battle.Enemies[2055].TempNo]
	if egg.Egg.Feeds != 40 || egg.Trans != 2 || egg.Fused != 1 || egg.Slot != 7 || egg.Level != 1 || egg.Sprite != eggTemp.Image ||
		egg.Egg.Target < 989 || egg.Egg.Target > 1033 || egg.Skills[1] != -1 || egg.Owner != c.ID {
		t.Fatalf("egg: %+v %+v", egg, egg.Egg)
	}

	// 蛋只能休息，不能骑
	w.PetState(id, eggSlot, "battle")
	w.PetRide(id, eggSlot)
	w.Do(func() {
		p := w.players[id]
		if p.pets.Battle == eggSlot || p.pets.Ride == eggSlot || p.pets.Standby != 0 {
			t.Errorf("egg went into battle or was ridden: %+v", p.pets)
		}
	})

	nutrient := g.Items[1548] // 力量的白药汤：宠物蛋一级加攻
	if nutrient == nil || nutrient.UseFunc != "ITEM_useFusionEditBase" {
		t.Fatalf("nutrient item: %+v", nutrient)
	}
	feed := func() string {
		slot := -1
		giveItem(w, id, 1548)
		w.Do(func() {
			p := w.players[id]
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				if p.inv[i] != nil && p.inv[i].ID == 1548 {
					slot = i
				}
			}
		})
		cl.take()
		w.ItemUse(id, slot, eggSlot+1)
		return chatTexts(cl)
	}
	if msg := feed(); !strings.Contains(msg, "宠物蛋需过60分0秒才可喂食") || exCount(w, id, 1548) != 1 {
		t.Fatalf("feeding too early: %q (items %d)", msg, exCount(w, id, 1548))
	}
	advance(time.Hour)
	if msg := feed(); !strings.Contains(msg, "腕力成长率") || !strings.Contains(msg, "还要喂食 39 次") || exCount(w, id, 1548) != 1 {
		t.Fatalf("first feed: %q", msg)
	}
	var alloc [4]int
	w.Do(func() { alloc = egg.Alloc })

	// 2.5 小时没喂：多喂一次（39 → 40，到 40 以上照原版变 30）、成长各 −6
	advance(2*time.Hour + 30*time.Minute + time.Second)
	w.Do(func() { w.tickEggs(w.players[id]) })
	if msg := chatTexts(cl); !strings.Contains(msg, "品质变差") {
		t.Fatalf("neglect: %q", msg)
	}
	w.Do(func() {
		if egg.Egg.Feeds != 30 || egg.Alloc[0] != max(0, alloc[0]-6) {
			t.Errorf("neglect penalty: feeds %d alloc %v → %v", egg.Egg.Feeds, alloc, egg.Alloc)
		}
	})

	// 重新上线：计时从上线算
	advance(10 * time.Hour)
	var stored store.Character
	w.Do(func() {
		p := w.players[id]
		stored = p.char
		stored.Pets = p.pets.String()
		w.leave(p)
	})
	cl2 := &fakeClient{}
	w.Enter(stored, cl2)
	var now int64
	w.Do(func() {
		p := w.players[id]
		egg = p.pets.Pets[eggSlot]
		now = w.now().Unix()
		w.placeOnFloor(p, n.floor, n.x+1, n.y, 2)
	})
	if egg == nil || egg.Egg == nil || egg.Egg.Last != now {
		t.Fatalf("login should reset the feeding timer: %+v", egg)
	}
	cl = cl2
	cl.take()
	for i := 0; i < 30; i++ {
		advance(time.Hour)
		feed()
	}
	var pet *Pet
	w.Do(func() { pet = w.players[id].pets.Pets[eggSlot] })
	if pet == nil || pet.Egg != nil || pet.TempNo != egg.Egg.Target || pet.Trans != 2 || pet.Fused != 1 || pet.Owner != c.ID {
		t.Fatalf("hatched pet: %+v (egg target %d)", pet, egg.Egg.Target)
	}
	sum := 0
	for _, a := range pet.Alloc {
		if a < 1 || a > 60 {
			t.Fatalf("hatched growth out of range: %v", pet.Alloc)
		}
		sum += a
	}
	if sum > 145 || pet.Skills[1] != -1 || pet.HP <= 0 {
		t.Fatalf("hatched pet values: alloc %v skills %v hp %d", pet.Alloc, pet.Skills, pet.HP)
	}
	// 融合宠不能再融合
	w.Do(func() {
		if _, msg := petfusion.Prepare(w.fusionParent(w.players[id], eggSlot), []petfusion.Parent{w.fusionParent(w.players[id], 2)}); msg == "" {
			t.Error("a fused pet must not fuse again")
		}
	})
}

// 设定关着时营养剂没有作用，也不收走。
func TestPetFusionFeedNeedsTheFlag(t *testing.T) {
	w, db, g := setup(t)
	repoFeatureNPCs(t, w)
	n := findNPC(t, w, "PetFusion", "petfusion.arg")
	c, cl := besideNPC(t, w, db, "feedoff", n)
	id := int(c.ID)
	egg := enemyPet(t, w, petEnemy(t, g, 1).ID, 1, c.ID)
	egg.Egg = &PetEgg{Target: 1001, Feeds: 40}
	w.Do(func() { w.addPet(w.players[id], egg) })
	giveItem(w, id, 1548)
	cl.take()
	slot := -1
	w.Do(func() {
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if it := w.players[id].inv[i]; it != nil && it.ID == 1548 {
				slot = i
			}
		}
	})
	w.ItemUse(id, slot, 1)
	if exCount(w, id, 1548) != 1 || egg.Egg.Feeds != 40 {
		t.Fatalf("nutrient used while petFusion is off: items %d feeds %d", exCount(w, id, 1548), egg.Egg.Feeds)
	}
}

func TestParseFusionSlots(t *testing.T) {
	for sel, want := range map[string][]int{"1|2": {0, 1}, "1|2|3": {0, 1, 2}, "5|4|0": {4, 3}, "1|2|": {0, 1}, "1|2|-1": {0, 1}} {
		if got, ok := parseFusionSlots(sel); !ok || !slices.Equal(got, want) {
			t.Errorf("%q → %v %v, want %v", sel, got, ok, want)
		}
	}
	for _, sel := range []string{"", "1", "0|1", "1|6", "a|2", "1|2|9"} {
		if got, ok := parseFusionSlots(sel); ok {
			t.Errorf("%q should be refused, got %v", sel, got)
		}
	}
}

// saveRecorder 记下每一笔 SaveProgress 的道具栏与宠物栏（存档队列的协程里呼叫）。
type saveRecorder struct {
	store.Store
	mu    sync.Mutex
	saves []store.Character
}

func (s *saveRecorder) SaveProgress(ctx context.Context, c store.Character) error {
	s.mu.Lock()
	s.saves = append(s.saves, c)
	s.mu.Unlock()
	return s.Store.SaveProgress(ctx, c)
}

// 喂食（一般喂食、最后一次孵化、消化药）的每一笔存档都是配对的：营养剂扣掉了，蛋的变化也一定在同一笔里（Codex #587）。
func TestPetFusionFeedSavesItemsAndPetsTogether(t *testing.T) {
	w, db, g := setup(t)
	advance := enablePetFusion(t, w)
	rec := &saveRecorder{Store: db}
	w.Do(func() { w.db = rec })
	n := findNPC(t, w, "PetFusion", "petfusion.arg")
	c, cl := besideNPC(t, w, db, "pairsave", n)
	id := int(c.ID)
	egg := enemyPet(t, w, petEnemy(t, g, 1).ID, 1, c.ID)
	egg.Fused = 1
	w.Do(func() {
		egg.Egg = &PetEgg{Target: 1001, Feeds: 2, Last: w.now().Unix()}
		w.addPet(w.players[id], egg)
		w.petsChanged(w.players[id])
	})
	digest := 0
	for id, def := range g.Items {
		if def.UseFunc == "ITEM_useFusionEditBase" && strings.HasPrefix(def.Argument, "消") {
			digest = id
			break
		}
	}
	// use 用一个道具，回传之后每一笔“道具已经扣掉”的存档里的蛋
	use := func(itemID int) []*Pet {
		giveItem(w, id, itemID)
		slot := -1
		w.Do(func() {
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				if it := w.players[id].inv[i]; it != nil && it.ID == itemID {
					slot = i
				}
			}
		})
		w.Flush(5 * time.Second)
		rec.mu.Lock()
		rec.saves = nil
		rec.mu.Unlock()
		w.ItemUse(id, slot, 1)
		if !w.Flush(5 * time.Second) {
			t.Fatal("save queue stuck")
		}
		cl.take()
		rec.mu.Lock()
		defer rec.mu.Unlock()
		var out []*Pet
		for _, s := range rec.saves {
			if s.ID == c.ID && !strings.Contains(s.Items, fmt.Sprintf(`"id":%d,`, itemID)) {
				out = append(out, parsePets(s.Pets).Pets[0])
			}
		}
		if len(out) == 0 {
			t.Fatalf("item %d: no save after use", itemID)
		}
		return out
	}
	if digest > 0 {
		var last int64
		w.Do(func() { last = egg.Egg.Last })
		for _, p := range use(digest) {
			if p == nil || p.Egg == nil || p.Egg.Last >= last {
				t.Errorf("digestion: a save has the item used but the timer unchanged: %+v", p)
			}
		}
	}
	advance(time.Hour)
	for _, p := range use(1548) {
		if p == nil || p.Egg == nil || p.Egg.Feeds != 1 {
			t.Errorf("feed: a save has the item used but the egg unchanged: %+v", p)
		}
	}
	advance(time.Hour)
	for _, p := range use(1548) {
		if p == nil || p.Egg != nil || p.TempNo != 1001 {
			t.Errorf("hatch: a save has the item used but no hatched pet: %+v", p)
		}
	}
}

// 宠物窗口的蛋状态（PetInfo.egg / fused）：还要喂几次、还要等几秒、营养值；一般宠物都没有。
func TestPetInfoShowsEggStatus(t *testing.T) {
	w, db, g := setup(t)
	advance := enablePetFusion(t, w)
	n := findNPC(t, w, "PetFusion", "petfusion.arg")
	c, _ := besideNPC(t, w, db, "egginfo", n)
	id := int(c.ID)
	plain := enemyPet(t, w, petEnemy(t, g, 1).ID, 5, c.ID)
	egg := enemyPet(t, w, petEnemy(t, g, 1).ID, 1, c.ID)
	egg.Fused = 1
	w.Do(func() {
		egg.Egg = &PetEgg{Target: 1001, Feeds: 12, Last: w.now().Unix(), Nutrient: [4]int{0, 25, 50, 0}}
		w.addPet(w.players[id], plain)
		w.addPet(w.players[id], egg)
	})
	advance(20 * time.Minute)
	w.Do(func() {
		p := w.players[id]
		if info := w.petInfo(p, 0); info.Egg != nil || info.Fused {
			t.Errorf("ordinary pet shows egg status: %+v", info)
		}
		info := w.petInfo(p, 1)
		if !info.Fused || info.Egg == nil || info.Egg.Feeds != 12 || info.Egg.Wait != 40*60 || !slices.Equal(info.Egg.Nutrient, []int{0, 25, 50, 0}) {
			t.Errorf("egg status: %+v %+v", info, info.Egg)
		}
	})
	advance(2 * time.Hour)
	w.Do(func() {
		if info := w.petInfo(w.players[id], 1); info.Egg == nil || info.Egg.Wait != 0 {
			t.Errorf("feedable egg should wait 0: %+v", info.Egg)
		}
	})
}

// proto/testdata/pets_feedable_egg.json 是一只可以喂的蛋（wait 0）照服务端实际送出的 JSON；
// 客户端测试（client/test/petfusion.test.ts）用同一份解码，确认显示“现在可以喂食”（Codex #588）。
func TestFeedableEggJSONFixture(t *testing.T) {
	msg := &proto.Pets{Battle: -1, Ride: -1, Pets: []proto.PetInfo{{Slot: 1, Name: "宠物蛋", Level: 1, Trans: 2, MaxSkill: 7,
		Skills: []proto.PetSkill{}, State: "rest", Fused: true, Egg: &proto.PetEgg{Feeds: 39, Wait: 0, Nutrient: []int{0, 25, 0, 0}}}}}
	got, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..", "..", "..", "proto", "testdata", "pets_feedable_egg.json")
	if os.Getenv("UPDATE_FIXTURES") == "1" {
		if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != string(got) {
		t.Fatalf("fixture differs from the server's JSON:\n got %s\nwant %s", got, want)
	}
	if strings.Contains(string(got), `"wait"`) {
		t.Fatalf("expected Go to omit wait=0 (the case the client must handle): %s", got)
	}
}
