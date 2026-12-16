package world

import (
	"context"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// setupQuestChains is setup with the reference-pack overlays the server applies,
// including the quest-chain sources of #542.
func setupQuestChains(t *testing.T) (*World, store.Store) {
	t.Helper()
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set live and reference game data")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	if _, err := game.RestoreQuestChainSources(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(context.Background())
	go w.Run(ctx)
	t.Cleanup(func() { cancel(); db.Close() })
	return w, db
}

func npcAt(t *testing.T, w *World, floor, x, y int, name string) *entity {
	t.Helper()
	var found *entity
	w.Do(func() {
		for _, e := range w.floors[floor] {
			if e.npc != nil && e.x == x && e.y == y && e.npc.Name == name {
				found = e
			}
		}
	})
	if found == nil {
		t.Fatalf("no %s on %d (%d,%d)", name, floor, x, y)
	}
	return found
}

// moveBeside stands the player on a walkable tile next to the NPC, facing it.
func moveBeside(w *World, cl *fakeClient, id int, n *entity) {
	w.Do(func() {
		f := w.game.Floors[n.floor]
		for dir, m := range MOVE {
			if x, y := n.x-m[0], n.y-m[1]; w.game.Tiles.Walkable(f, x, y) {
				w.placeOnFloor(w.players[id], n.floor, x, y, dir)
				return
			}
		}
	})
	cl.take()
}

// answerWindows confirms every window the NPC opens (是, 下一页, 确定).
func answerWindows(w *World, cl *fakeClient, id int, n *entity, msgs []proto.Message) []proto.Message {
	var all []proto.Message
	for range 12 {
		all = append(all, msgs...)
		win, ok := find[*proto.NpcWindow](msgs)
		if !ok {
			break
		}
		button := BtnOK
		switch {
		case win.Buttons&BtnYes != 0:
			button = BtnYes
		case win.Buttons&BtnNext != 0:
			button = BtnNext
		}
		w.NpcWindowReply(id, n.id, win.Seq, button, "")
		msgs = cl.take()
	}
	return all
}

func talkThrough(w *World, cl *fakeClient, id int, n *entity) []proto.Message {
	moveBeside(w, cl, id, n)
	w.Talk(id, n.id)
	return answerWindows(w, cl, id, n, cl.take())
}

// sayKeyWord answers a checkpoint's question with the KeyWord of the event that hands out item.
func sayKeyWord(t *testing.T, w *World, cl *fakeClient, id int, n *entity, item int) {
	t.Helper()
	for _, block := range strings.Split(n.npc.Arg, "EventEnd") {
		if !strings.Contains(block, "GetItem:"+strconv.Itoa(item)) {
			continue
		}
		key, ok := data.ArgField(block, "KeyWord")
		if !ok {
			t.Fatalf("%s has no KeyWord for %d", n.npc.Name, item)
		}
		moveBeside(w, cl, id, n)
		w.Do(func() { w.players[id].chatAt = time.Time{} }) // a runner answers at walking pace, not test speed
		w.Chat(id, "near", key, 0, 3)
		answerWindows(w, cl, id, n, cl.take())
		return
	}
	t.Fatalf("%s never hands out %d", n.npc.Name, item)
}

func itemChange(t *testing.T, w *World, cl *fakeClient, id int, n *entity, choice int) {
	t.Helper()
	moveBeside(w, cl, id, n)
	w.Talk(id, n.id)
	start, ok := find[*proto.NpcWindow](cl.take())
	if !ok {
		t.Fatalf("%s opens no window", n.npc.Name)
	}
	w.NpcWindowReply(id, n.id, start.Seq, BtnYes, "")
	menu, ok := find[*proto.NpcWindow](cl.take())
	if !ok || menu.Kind != "select" {
		t.Fatalf("%s shows no menu: %+v", n.npc.Name, menu)
	}
	w.NpcWindowReply(id, n.id, menu.Seq, 0, strconv.Itoa(choice))
	need, ok := find[*proto.NpcWindow](cl.take())
	if !ok {
		t.Fatalf("%s lists no ingredients", n.npc.Name)
	}
	w.NpcWindowReply(id, n.id, need.Seq, BtnYes, "")
	cl.take()
}

func give(w *World, id int, items map[int]int) {
	for item, n := range items {
		for range n {
			giveItem(w, id, item)
		}
	}
}

func wantItems(t *testing.T, w *World, id int, step string, want map[int]int) {
	t.Helper()
	for item, n := range want {
		if got := exCount(w, id, item); got != n {
			t.Fatalf("%s: item %d count %d, want %d", step, item, got, n)
		}
	}
}

// 伊甸环岛 EOT E 线：E-5 的 1489 经过补回的 E-6、E-7、E-8 换到 1492，
// 原有的 E-9 换成 1493，补回的 E-10 换成 1494，原有的 E-11 再换成 1495。
func TestQuestChainEdenIslandTour(t *testing.T) {
	w, db := setupQuestChains(t)
	c, cl := besideNPC(t, w, db, "eot-runner", npcAt(t, w, 7300, 49, 111, "检查员(E-6)"))
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level = 80 })
	giveItem(w, id, 1489)
	for _, step := range []struct {
		floor, x, y int
		name        string
		item        int
	}{
		{7300, 49, 111, "检查员(E-6)", 1490},
		{7301, 79, 65, "检查人员(E-7)", 1491},
		{7350, 37, 34, "检查人员(E-8)", 1492},
		{60300, -1, -1, "检查人员(E-9)", 1493},
		{7400, 30, 124, "检查人员(E-10)", 1494},
		{705, -1, -1, "检查人员(E-11)", 1495},
	} {
		var n *entity
		if step.x < 0 {
			w.Do(func() {
				for _, e := range w.floors[step.floor] {
					if e.npc != nil && e.npc.Name == step.name {
						n = e
					}
				}
			})
			if n == nil {
				t.Fatalf("no %s", step.name)
			}
		} else {
			n = npcAt(t, w, step.floor, step.x, step.y, step.name)
		}
		sayKeyWord(t, w, cl, id, n, step.item)
		wantItems(t, w, id, step.name, map[int]int{step.item - 1: 0, step.item: 1})
	}
}

// 庄园商店：买到补回的通行证，商店警卫收下通行证放行。
func TestQuestChainManorShopPass(t *testing.T) {
	w, db := setupQuestChains(t)
	seller := npcAt(t, w, 1040, 32, 38, "通行证贩卖员")
	c, cl := besideNPC(t, w, db, "pass-buyer", seller)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level, e.char.Gold = 20, 5000 })
	w.Talk(id, seller.id)
	menu, ok := find[*proto.ShopWindow](cl.take())
	if !ok {
		t.Fatal("pass seller opens no shop")
	}
	w.NpcWindowReply(id, seller.id, menu.Seq, 0, "1")
	buy, ok := find[*proto.ShopWindow](cl.take())
	if !ok || len(buy.Items) != 1 || buy.Items[0].Name != "家族商店通行证" {
		t.Fatalf("pass seller must sell the pass: %+v", buy)
	}
	w.NpcWindowReply(id, seller.id, buy.Seq, 0, "1|1")
	cl.take()
	wantItems(t, w, id, "buy", map[int]int{19330: 1})

	guard := npcAt(t, w, 1040, 28, 32, "商店警卫")
	talkThrough(w, cl, id, guard)
	var floor int
	w.Do(func() { floor = w.players[id].floor })
	if floor != 1046 {
		t.Fatalf("the guard must let the pass holder into 1046, player on %d", floor)
	}
	wantItems(t, w, id, "guard", map[int]int{19330: 0})
}

// 莫非的弟子：补回的等级一精工做出焰红之斧1，原有的等级二精工再收它。
func TestQuestChainFlameRedEquipment(t *testing.T) {
	w, db := setupQuestChains(t)
	first := npcAt(t, w, 3200, 55, 46, "莫非的弟子")
	c, cl := besideNPC(t, w, db, "smith", first)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level, e.char.Gold = 90, 10000; e.setEventDone(4) })
	give(w, id, map[int]int{20278: 1, 1724: 1, 11839: 2, 1683: 1})
	itemChange(t, w, cl, id, first, 1)
	wantItems(t, w, id, "level one", map[int]int{20278: 0, 1893: 1})

	give(w, id, map[int]int{1724: 2, 11839: 3, 1683: 2})
	itemChange(t, w, cl, id, npcAt(t, w, 31801, 38, 7, "莫非的弟子"), 1)
	wantItems(t, w, id, "level two", map[int]int{1893: 0, 1919: 1})
}

// 加加村的猎人给龙骨，法师换成龙骨粉末，药粉提炼师用它做药粉；敌人 540 掉的麻黄藻给药丸提炼师。
func TestQuestChainDragonBonePowder(t *testing.T) {
	w, db := setupQuestChains(t)
	hunter := npcAt(t, w, 3000, 82, 57, "猎人")
	c, cl := besideNPC(t, w, db, "alchemist", hunter)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level, e.char.Gold = 30, 5000 })
	talkThrough(w, cl, id, hunter)
	wantItems(t, w, id, "hunter", map[int]int{1622: 1})
	talkThrough(w, cl, id, npcAt(t, w, 3000, 107, 114, "法师"))
	wantItems(t, w, id, "mage", map[int]int{1622: 0, 1586: 1})

	var refiner *entity
	w.Do(func() {
		for _, e := range w.floors[1997] {
			if e.npc != nil && e.npc.Name == "药粉提炼师" {
				refiner = e
			}
		}
	})
	if refiner == nil {
		t.Fatal("no 药粉提炼师 on 1997")
	}
	giveItem(w, id, 1566)
	itemChange(t, w, cl, id, refiner, 1)
	wantItems(t, w, id, "refiner", map[int]int{1586: 0, 1566: 0, 1546: 1})

	var drops bool
	w.Do(func() {
		for _, item := range w.game.Battle.Enemies[540].Items {
			drops = drops || item == 1571
		}
	})
	if !drops {
		t.Fatal("enemy 540 must drop 麻黄藻")
	}
}

// 阿喇吉给酸坏的水果酒，哥达门口的警卫凭它放行；布鲁斯把它酿成高级烧酒，阿喇吉收下。
func TestQuestChainSourFruitWine(t *testing.T) {
	w, db := setupQuestChains(t)
	brewer := npcAt(t, w, 1000, 117, 101, "阿喇吉")
	c, cl := besideNPC(t, w, db, "wine-runner", brewer)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level = 60 })
	talkThrough(w, cl, id, brewer)
	wantItems(t, w, id, "阿喇吉", map[int]int{2020: 1})

	bruce := npcAt(t, w, 3100, 55, 89, "布鲁斯")
	talkThrough(w, cl, id, bruce)
	wantItems(t, w, id, "布鲁斯 shovel", map[int]int{2020: 1, 2027: 1})
	giveItem(w, id, 2022)
	talkThrough(w, cl, id, bruce)
	wantItems(t, w, id, "布鲁斯 brew", map[int]int{2020: 0, 2022: 0, 2027: 0, 2023: 1})
	talkThrough(w, cl, id, brewer)
	wantItems(t, w, id, "阿喇吉 reward", map[int]int{2023: 0, 11968: 1})

	talkThrough(w, cl, id, brewer)
	wantItems(t, w, id, "second wine", map[int]int{2020: 0})
	giveItem(w, id, 2020)
	talkThrough(w, cl, id, npcAt(t, w, 8231, 41, 7, "警卫"))
	var floor int
	w.Do(func() { floor = w.players[id].floor })
	if floor != 8232 {
		t.Fatalf("the guard must let the wine holder through, player on %d", floor)
	}
}

// 打工名人克拉克给推荐函，霍特雷敦收下推荐函交出捕捉说明书。
func TestQuestChainPartTimerReferral(t *testing.T) {
	w, db := setupQuestChains(t)
	clerk := npcAt(t, w, 5543, 37, 31, "打工名人克拉克")
	c, cl := besideNPC(t, w, db, "part-timer", clerk)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level = 90; e.setEventDone(4) })
	talkThrough(w, cl, id, clerk)
	wantItems(t, w, id, "克拉克", map[int]int{19696: 1})

	var trainer *entity
	w.Do(func() {
		for _, e := range w.floors[5577] {
			if e.npc != nil && e.npc.Name == "霍特雷敦" && strings.Contains(e.npc.Arg, "GetItem:19697") {
				trainer = e
			}
		}
	})
	if trainer == nil {
		t.Fatal("no 霍特雷敦 accepting the referral")
	}
	talkThrough(w, cl, id, trainer)
	wantItems(t, w, id, "霍特雷敦", map[int]int{19696: 0, 19697: 1})
}

// 玛丽娜丝的委托书贩售员仍卖料理委托书，委托管理员收下做好的料理付报酬。
func TestQuestChainMarinaCookingRequest(t *testing.T) {
	w, db := setupQuestChains(t)
	seller := npcAt(t, w, 2009, 20, 12, "委托书贩售员")
	c, cl := besideNPC(t, w, db, "cook", seller)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level, e.char.Gold = 20, 5000 })
	moveBeside(w, cl, id, seller)
	w.Talk(id, seller.id)
	menu, ok := find[*proto.ShopWindow](cl.take())
	if !ok {
		t.Fatal("request seller opens no shop")
	}
	w.NpcWindowReply(id, seller.id, menu.Seq, 0, "1")
	buy, ok := find[*proto.ShopWindow](cl.take())
	if !ok || len(buy.Items) != 12 || buy.Items[6].Name != "玛村料理委托书Ａ" {
		t.Fatalf("request seller must list the cooking requests: %+v", buy)
	}
	w.NpcWindowReply(id, seller.id, buy.Seq, 0, "7|1")
	cl.take()
	wantItems(t, w, id, "buy", map[int]int{20051: 1})

	give(w, id, map[int]int{12582: 5})
	var gold int
	w.Do(func() { gold = w.players[id].char.Gold })
	talkThrough(w, cl, id, npcAt(t, w, 2009, 18, 12, "委托管理员"))
	wantItems(t, w, id, "委托管理员", map[int]int{20051: 0, 12582: 0})
	var paid int
	w.Do(func() { paid = w.players[id].char.Gold - gold })
	if paid != 350 {
		t.Fatalf("the manager must pay 350 for request A, paid %d", paid)
	}
}

// 皮洛给断掉的钥匙，造斧专家哈恩修好，皮洛收回修好的钥匙给玉。
func TestQuestChainBrokenKey(t *testing.T) {
	w, db := setupQuestChains(t)
	piro := npcAt(t, w, 3300, 65, 68, "皮洛")
	c, cl := besideNPC(t, w, db, "key-runner", piro)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level = 20; e.setEventDone(4) })
	talkThrough(w, cl, id, piro)
	wantItems(t, w, id, "皮洛", map[int]int{1837: 1})
	talkThrough(w, cl, id, npcAt(t, w, 20508, 12, 11, "造斧专家哈恩"))
	wantItems(t, w, id, "哈恩", map[int]int{1837: 0, 1838: 1})
	talkThrough(w, cl, id, piro)
	wantItems(t, w, id, "皮洛 reward", map[int]int{1838: 0, 1839: 1})
}

// 哈尔利给委托信，萨姆吉尔的医生给爱困草，咍罗山的医生磨成药粉，哈尔利收下委托信和药粉。
func TestQuestChainHarleyLetter(t *testing.T) {
	w, db := setupQuestChains(t)
	harley := npcAt(t, w, 3000, 112, 65, "哈尔利")
	c, cl := besideNPC(t, w, db, "letter-runner", harley)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level = 20 })
	talkThrough(w, cl, id, harley)
	wantItems(t, w, id, "哈尔利", map[int]int{1982: 1})
	talkThrough(w, cl, id, npcAt(t, w, 1005, 11, 13, "萨姆吉尔的医生"))
	wantItems(t, w, id, "萨姆吉尔的医生", map[int]int{1982: 1, 1983: 1})
	talkThrough(w, cl, id, npcAt(t, w, 20105, 16, 20, "咍罗山的医生"))
	wantItems(t, w, id, "咍罗山的医生", map[int]int{1982: 1, 1983: 0, 1984: 1})
	talkThrough(w, cl, id, harley)
	wantItems(t, w, id, "哈尔利 reward", map[int]int{1982: 0, 1984: 0, 1985: 1})
}

func TestQuestChainCrystalEncounters(t *testing.T) {
	w, _ := setupQuestChains(t)
	for i := range 4 {
		area := w.game.Battle.AreaAt(30022+i, 10, 10)
		if area == nil || area.Index != 1086+i {
			t.Fatalf("missing crystal area on %d", 30022+i)
		}
		for _, hasAmber := range []bool{false, true} {
			who := battle.EncounterCharacter{HasItem: func(id int) bool { return hasAmber && id == 3900 }}
			rng := rand.New(rand.NewPCG(542, 1))
			found := false
			for range 32 {
				for _, spec := range battle.PickEnemies(w.game.Battle, area, rng, who) {
					if spec.Enemy.ID == 2548+i {
						found = true
					}
				}
			}
			if found != hasAmber {
				t.Errorf("area %d with item 3900=%t: crystal enemy present=%t", area.Index, hasAmber, found)
			}
		}
	}
}

func TestQuestChainAlchemyPill(t *testing.T) {
	w, db := setupQuestChains(t)
	refiner := npcAt(t, w, 1997, 17, 25, "药丸提炼师")
	c, cl := besideNPC(t, w, db, "pill", refiner)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { e.char.Level, e.char.Gold = 30, 1000 })
	giveItem(w, id, 1586)
	itemChange(t, w, cl, id, refiner, 2)
	wantItems(t, w, id, "missing algae", map[int]int{1586: 1, 1571: 0, 1551: 0})
	exChar(w, id, func(e *entity) {
		if e.char.Gold != 1000 {
			t.Errorf("charged without algae: %d", e.char.Gold)
		}
		// Exercise the encounter, drop roll and bag delivery without playing combat.
		area := w.game.Battle.AreaAt(20801, 34, 61)
		if area == nil {
			t.Error("missing algae area")
			return
		}
		rng := rand.New(rand.NewPCG(542, 2))
		for range 1024 {
			for _, spec := range battle.PickEnemies(w.game.Battle, area, rng, w.encounterCharacter(e)) {
				if spec.Enemy.ID != 540 {
					continue
				}
				f := battle.NewEnemy(spec, battle.EnemySlot(0), w.game.Battle.Skills, rng)
				if slices.Contains(f.Drops, 1571) {
					w.giveDrops(e, f.Drops, area)
					return
				}
			}
		}
		t.Error("enemy 540 never dropped algae")
	})
	wantItems(t, w, id, "algae drop", map[int]int{1586: 1, 1571: 1, 1551: 0})
	itemChange(t, w, cl, id, refiner, 2)
	wantItems(t, w, id, "level two pill", map[int]int{1586: 0, 1571: 0, 1551: 1})
	exChar(w, id, func(e *entity) {
		if e.char.Gold != 0 {
			t.Errorf("remaining gold: %d", e.char.Gold)
		}
	})
}

func TestQuestChainCrystalDelivery(t *testing.T) {
	// spirit30026_11_14.arg deletes 19304 on delivery but does not require it.
	t.Run("without_19304", func(t *testing.T) { checkCrystalDelivery(t, 0) })
	t.Run("with_19304", func(t *testing.T) { checkCrystalDelivery(t, 1) })
}

func checkCrystalDelivery(t *testing.T, optionalCount int) {
	t.Helper()
	w, db := setupQuestChains(t)
	pillar := findNPC(t, w, "ExChangeMan", "spirit30026_11_14.arg")
	c, cl := besideNPC(t, w, db, "crystal", pillar)
	id := int(c.ID)
	exChar(w, id, func(e *entity) {
		e.char.Level = 80
		e.setEventDone(178)
	})
	giveItem(w, id, 19292)
	giveItem(w, id, 3900)
	if optionalCount == 1 {
		giveItem(w, id, 19304)
	}
	// Select a drop-bearing enemy per area and resolve combat without travel.
	for i := range 4 {
		if i == 3 {
			wantItems(t, w, id, "before incomplete delivery", map[int]int{19304: optionalCount})
			msgs := talkThrough(w, cl, id, pillar)
			if win, ok := find[*proto.NpcWindow](msgs); !ok || !strings.Contains(win.Text, "还需要集满") {
				t.Fatal("missing incomplete crystal response")
			}
			wantItems(t, w, id, "missing yellow crystal", map[int]int{19292: 1, 3900: 1, 19304: optionalCount, 19305: 1, 19306: 1, 19307: 1, 19308: 0})
			exChar(w, id, func(e *entity) {
				if !e.eventDone(178) || e.eventDone(180) {
					t.Error("incomplete crystals advanced the quest")
				}
				if e.pets.freeCount() != PetSlots {
					t.Error("incomplete crystals awarded a pet")
				}
			})
		}
		area := w.game.Battle.AreaAt(30022+i, 10, 10)
		if area == nil {
			t.Fatalf("missing crystal area on %d", 30022+i)
		}
		exChar(w, id, func(e *entity) {
			rng := rand.New(rand.NewPCG(542, uint64(i+3)))
			for range 1024 {
				for _, spec := range battle.PickEnemies(w.game.Battle, area, rng, w.encounterCharacter(e)) {
					if spec.Enemy.ID != 2548+i {
						continue
					}
					f := battle.NewEnemy(spec, battle.EnemySlot(0), w.game.Battle.Skills, rng)
					if slices.Contains(f.Drops, 19305+i) {
						b := battle.New(rng)
						player := w.playerFighter(e, 0)
						player.Atk, player.Quick = 10000, 1000
						player.HP, player.MaxHP = 10000, 10000
						b.Add(player)
						b.Add(f)
						for turn := 0; turn < 10 && f.HP > 0; turn++ {
							b.Resolve(map[int]battle.Command{player.Slot: {Kind: battle.Attack, Target: f.Slot}})
						}
						if f.HP > 0 || f.KilledBy != player.Slot || !slices.Contains(player.Loot, 19305+i) {
							t.Errorf("enemy %d: hp=%d killer=%d loot=%v", spec.Enemy.ID, f.HP, f.KilledBy, player.Loot)
							return
						}
						over, winner := b.Over()
						if !over || winner != 0 {
							t.Errorf("crystal fight not won: over=%t winner=%d", over, winner)
							return
						}
						room := &battleRoom{b: b, members: []*entity{e}, practiceArea: area}
						e.fight = &fight{room: room, b: b, slot: player.Slot, pet: -1}
						if result := w.endMember(e, winner); result != "win" || e.fight != nil {
							t.Errorf("crystal fight settlement: result=%q active=%t", result, e.fight != nil)
						}
						return
					}
				}
			}
			t.Errorf("no crystal drop in area %d", area.Index)
		})
		wantItems(t, w, id, "crystal drop", map[int]int{19305 + i: 1})
	}
	wantItems(t, w, id, "before complete delivery", map[int]int{19304: optionalCount})
	// Keep the direct delivery case and exercise a retry with all seven items.
	var occupied [PetSlots]*Pet
	if optionalCount == 1 {
		exChar(w, id, func(e *entity) {
			for i := range occupied {
				occupied[i] = &Pet{Name: "占位"}
			}
			e.pets.Pets = occupied
		})
		msgs := talkThrough(w, cl, id, pillar)
		if !slices.ContainsFunc(msgs, func(msg proto.Message) bool {
			win, ok := msg.(*proto.NpcWindow)
			return ok && strings.Contains(win.Text, "宠物已满")
		}) {
			t.Fatal("missing full pet roster response")
		}
		wantItems(t, w, id, "full pet roster", map[int]int{19292: 1, 3900: 1, 19304: 1, 19305: 1, 19306: 1, 19307: 1, 19308: 1})
		exChar(w, id, func(e *entity) {
			if !e.eventDone(178) || e.eventDone(180) || e.pets.Pets != occupied {
				t.Error("full roster changed quest flags or pets")
			}
			e.pets.Pets[0] = nil
		})
	}
	for visit := range 2 {
		talkThrough(w, cl, id, pillar)
		wantItems(t, w, id, "crystal delivery", map[int]int{19292: 0, 3900: 0, 19304: 0, 19305: 0, 19306: 0, 19307: 0, 19308: 0})
		exChar(w, id, func(e *entity) {
			if e.eventDone(178) || !e.eventDone(180) {
				t.Errorf("visit %d: wrong crystal quest flags", visit+1)
			}
			if optionalCount == 1 && visit == 0 {
				// Leave space on the next visit so capacity cannot mask a duplicate.
				for i := 1; i < PetSlots; i++ {
					if e.pets.Pets[i] != occupied[i] {
						t.Errorf("delivery replaced pet in slot %d", i)
					}
					e.pets.Pets[i] = nil
				}
			}
			if pet := e.pets.Pets[0]; pet == nil || pet.EnemyID != 2547 || e.pets.freeCount() != PetSlots-1 {
				t.Errorf("visit %d: expected exactly one spirit from enemy 2547", visit+1)
			}
		})
	}
}
