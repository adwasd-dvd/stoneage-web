package world

import (
	"context"
	"io"
	"log/slog"
	"maps"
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

func TestAngelMissionEarthCompletionAndReward(t *testing.T) {
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack and original game data")
	}
	_, db, base := setup(t)
	game := *base
	game.NPCs = maps.Clone(base.NPCs)
	game.NPCs[1000] = append([]data.NPC(nil), base.NPCs[1000]...)
	if err := game.ApplyAngelMissionData(pack); err != nil {
		t.Fatal(err)
	}
	w := New(&game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	go w.Run(ctx)
	t.Cleanup(cancel)
	boss := findNPC(t, w, "NPCEnemy", "file:add80/sa75/angel/earth.arg")
	carf := findNPC(t, w, "ExChangeMan", "file:add80/eden2/fight/fight-carf")
	kuga := findNPC(t, w, "ExChangeMan", "file:add80/eden2/fight/fight-kuga")
	guard := findNPC(t, w, "WarpMan", "file:add80/sa75/angel/earth_10_6.arg")
	reward := findNPC(t, w, "ExChangeMan", "file:sa75/angel/angelitem")
	if reward.floor != 1000 || reward.x != 73 || reward.y != 72 {
		t.Fatalf("reward NPC is misplaced: %d (%d,%d)", reward.floor, reward.x, reward.y)
	}
	for _, block := range strings.Split(reward.npc.Arg, "EventEnd") {
		if list, ok := data.ArgField(block, "GetRandItem"); ok {
			for _, item := range strings.Split(list, ",") {
				if game.Items[data.Atoi(item)] == nil {
					t.Errorf("original reward item %s is missing", item)
				}
			}
		}
	}
	hero, hc := besideNPC(t, w, db, "hero-earth", kuga)
	angel, ac := besideNPC(t, w, db, "angel-earth", reward)
	heroID, angelID := int(hero.ID), int(angel.ID)
	var m store.AngelMission
	var err error
	w.Do(func() {
		h, a := w.players[heroID], w.players[angelID]
		h.char.Level = 100
		h.char.EndEvents = "4,81,102"
		m, err = w.offerAngelMission(a, h, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	w.NpcWindowReply(angelID, 0, angelAskSeq, BtnYes, "")
	tokenSlot := -1
	w.Do(func() {
		h, a := w.players[heroID], w.players[angelID]
		w.placeOnFloor(a, h.floor, h.x-1, h.y, 5)
		h.fs |= fsTrade
		for slot, item := range a.inv {
			if item != nil && item.ID == heroTokenID && item.AngelMissionID == m.ID {
				tokenSlot = slot
				break
			}
		}
	})
	if tokenSlot < 0 {
		t.Fatal("accepting the assignment did not issue a hero token")
	}
	w.Trade(angelID, "request", 0, 0)
	w.Trade(angelID, "item", tokenSlot, 1)
	w.Trade(angelID, "lock", 0, 0)
	w.Trade(heroID, "lock", 0, 0)
	w.Trade(angelID, "ok", 0, 0)
	w.Trade(heroID, "ok", 0, 0)
	w.Do(func() {
		h := w.players[heroID]
		if !w.passCheck(h, "HERO_I_NOW=1") {
			t.Error("the original trade did not hand off the assigned hero token")
		}
		h.inv[data.EquipSlots+1] = &Item{ID: 2414}
		w.face(h, kuga)
	})
	visit := func(n *entity) {
		w.Do(func() {
			h := w.players[heroID]
			w.placeOnFloor(h, n.floor, n.x+1, n.y, 2)
			w.face(h, n)
		})
		hc.take()
	}
	visit(kuga)
	confirmAngelDialogue(t, w, heroID, kuga, hc, seqExReqMain)
	visit(carf)
	handInAngelTrophy(t, w, heroID, carf, hc)
	visit(kuga)
	confirmAngelDialogue(t, w, heroID, kuga, hc, seqExReqMain)
	cookAngelEarthDishes(t, w, heroID, hc)
	visit(kuga)
	handInAngelTrophy(t, w, heroID, kuga, hc)
	visit(carf)
	confirmAngelDialogue(t, w, heroID, carf, hc, seqExReqMain)
	w.Do(func() {
		h := w.players[heroID]
		if !h.eventDone(224) || !h.eventDone(225) || !h.eventNow(226) {
			t.Error("Kuga and Carf did not advance the original prerequisite events")
		}
	})
	teethBeforeBoss := collectAngelEarthTeeth(t, w, heroID, hc)
	visit(guard)
	w.Talk(heroID, guard.id)
	if win, _ := find[*proto.NpcWindow](hc.take()); win != nil {
		w.NpcWindowReply(heroID, guard.id, win.Seq, BtnYes, "")
	}
	if arrival, _ := find[*proto.EnterFloor](hc.take()); arrival == nil || arrival.Floor != 158 {
		t.Fatalf("earth entrance did not admit the qualified hero: %+v", arrival)
	}
	visit(boss)
	talkYes(t, w, heroID, hc, boss)
	// The same character that farmed the teeth must beat the boss
	// using client actions. Do not set enemy HP or force an end callback.
	var end *proto.BattleEnd
	for turn := 0; turn < battle.Slots*3 && end == nil; turn++ {
		target := -1
		w.Do(func() {
			ft := w.players[heroID].fight
			if ft == nil || ft.room.npc != boss {
				return
			}
			for _, foe := range ft.b.F {
				if foe != nil && foe.Enemy() && foe.Alive() {
					target = foe.Slot
					break
				}
			}
		})
		if target < 0 {
			t.Fatal("missing earth boss encounter or opponent")
		}
		w.BattleCommand(heroID, "attack", target, -1)
		end, _ = find[*proto.BattleEnd](hc.take())
	}
	if end == nil || end.Result != "win" {
		t.Fatalf("earth boss did not settle as a win: %+v", end)
	}
	teethAfterBoss := teethBeforeBoss - 5
	for _, loot := range end.Items {
		if loot == game.Items[2890].Name {
			teethAfterBoss++
		}
	}
	w.Do(func() {
		h := w.players[heroID]
		if h.floor != 159 || w.countItem(h, 2894) != 1 || w.countItem(h, 2890) != teethAfterBoss {
			t.Errorf("boss victory did not exchange five teeth for a trophy: floor=%d trophies=%d teeth=%d (want %d)",
				h.floor, w.countItem(h, 2894), w.countItem(h, 2890), teethAfterBoss)
		}
		w.placeOnFloor(h, carf.floor, carf.x+1, carf.y, 2)
		w.face(h, carf)
	})
	hc.take()
	handInAngelTrophy(t, w, heroID, carf, hc)
	m, err = db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: hero.ID})
	if err != nil || m.State != store.AngelMissionHeroComplete {
		t.Fatalf("Carf did not settle the mission: %+v, %v", m, err)
	}
	count, err := db.AngelHeroCompletions(t.Context(), store.AngelMissionActor{ID: hero.ID})
	if err != nil || count != 1 {
		t.Fatalf("Carf did not record one completed mission: %d, %v", count, err)
	}
	w.Do(func() {
		h := w.players[heroID]
		if w.countItem(h, 2894) != 0 || !h.eventDone(226) || h.eventNow(226) {
			t.Error("settlement did not consume the trophy and close event 226")
		}
		for _, id := range []int{heroID, angelID} {
			p := w.players[id]
			w.placeOnFloor(p, reward.floor, reward.x+1, reward.y, 2)
			w.face(p, reward)
		}
	})
	for _, claim := range []struct {
		id, token int
		client    *fakeClient
		rewards   []int
	}{
		{heroID, heroTokenID, hc, []int{2903, 2904, 2905, 2906, 2907}},
		{angelID, angelTokenID, ac, []int{2386, 20130, 20128, 18548, 19692, 19549}},
	} {
		claim.client.take()
		w.Talk(claim.id, reward.id)
		window, _ := find[*proto.NpcWindow](claim.client.take())
		if window == nil || !strings.Contains(window.Text, "除去魔兽") {
			t.Fatalf("reward dialogue missing for %d: %+v", claim.id, window)
		}
		w.NpcWindowReply(claim.id, reward.id, window.Seq, BtnYes, "")
		w.Talk(claim.id, reward.id)
		w.Do(func() {
			p := w.players[claim.id]
			n := 0
			for _, item := range claim.rewards {
				n += w.countItem(p, item)
			}
			if n != 1 || w.countItem(p, claim.token) != 0 {
				t.Errorf("reward exchange for %d: got %d rewards and %d tokens", claim.id, n, w.countItem(p, claim.token))
			}
		})
	}
	m, err = db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: hero.ID})
	if err != nil || !m.AngelClaimed || !m.HeroClaimed {
		t.Fatalf("both claims must be persisted: %+v, %v", m, err)
	}
	w.Do(func() {
		clock := w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return time.Unix(m.Deadline+1, 0) }
		w.tickAngelMissionSweep()
		_, expired, _, _, ok := w.exSelect(w.players[heroID], reward, 0)
		if !ok || !strings.Contains(expired, "HERO_OUT=1") {
			t.Error("the original reward NPC must select the expired dialogue after the account server sweep")
		}
	})
	w.Do(func() { w.players[heroID].gm = true })
	hc.take()
	w.GmCommand(heroID, "/angelinfo hero-earth")
	info, _ := find[*proto.ChatMsg](hc.take())
	if info == nil || !strings.Contains(info.Text, "勇者 hero-earth:hero-earth") {
		t.Fatalf("GM query could not find the original account assignment: %+v", info)
	}
	w.GmCommand(heroID, "/angelclean "+strconv.FormatInt(m.ID, 10))
	if cleared, err := db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: hero.ID}); err != nil || cleared.ID != 0 {
		t.Fatalf("GM cleanup did not release the assignment: %+v, %v", cleared, err)
	}
	if count, err := db.AngelHeroCompletions(t.Context(), store.AngelMissionActor{ID: hero.ID}); err != nil || count != 1 {
		t.Fatalf("clearing an assignment removed its prior completion: %d, %v", count, err)
	}
	// Carry the actual Carf credit through logout, expiry and assignment
	// cleanup. Supply only the unrelated prerequisites for the king.
	king := transNPC(t, w)
	starter := enemyPet(t, w, petEnemy(t, &game, 2).ID, 100, hero.ID)
	starter.Trans = 2
	w.Do(func() {
		p := w.players[heroID]
		p.gm = false
		p.char.Level, p.char.Trans = 140, 5
		for _, bank := range [][]int{transNeedEvents, transSixEvents} {
			for _, flag := range bank {
				p.setEventDone(flag)
			}
		}
		if w.addPet(p, starter) < 0 {
			t.Error("missing space for two-rebirth starter")
		}
		for range 15 {
			w.addItem(p.inv, w.newItem(game.Items[transShard]))
		}
		w.publishPets(p)
		w.itemsChanged(p)
		w.placeOnFloor(p, king.floor, king.x+1, king.y, 2)
	})
	<-w.Leave(heroID, hc)
	saved, err := db.GetCharacter(t.Context(), hero.AccountID, hero.ID)
	if err != nil || saved.Trans != 5 || saved.Floor != king.floor {
		t.Fatalf("before sixth rebirth: trans=%d floor=%d err=%v", saved.Trans, saved.Floor, err)
	}
	w.Enter(saved, hc)
	w.Do(func() {
		p := w.players[heroID]
		n, err := w.angelHeroCompletions(p)
		if err != nil || n != 1 || transFindPet(p, transSixPetOK) < 0 || w.countItem(p, transShard) != 15 || w.Rules.CancelAngelTrans >= 1 {
			t.Errorf("on re-entry: credits=%d fragments=%d waiver=%d err=%v", n, w.countItem(p, transShard), w.Rules.CancelAngelTrans, err)
		}
	})
	hc.take()
	w.Talk(heroID, king.id)
	start := transWin(t, hc, "")
	w.NpcWindowReply(heroID, king.id, start.Seq, BtnNext, "")
	confirm := transWin(t, hc, "下定决心")
	w.NpcWindowReply(heroID, king.id, confirm.Seq, BtnOK, "")
	if win := transWin(t, hc, ""); win.Seq != seqTransEnd {
		t.Fatalf("unexpected sixth-rebirth reply: %d", win.Seq)
	}
	w.Do(func() {
		p := w.players[heroID]
		if p.char.Trans != 6 || p.char.Level != 1 || w.countItem(p, transShard) != 0 || transFindPet(p, transSixPetOK) >= 0 {
			t.Errorf("after sixth rebirth: trans=%d level=%d fragments=%d", p.char.Trans, p.char.Level, w.countItem(p, transShard))
		}
	})
	<-w.Leave(heroID, hc)
	final, err := db.GetCharacter(t.Context(), hero.AccountID, hero.ID)
	if err != nil || final.Trans != 6 || final.Level != 1 {
		t.Fatalf("sixth rebirth not saved: trans=%d level=%d err=%v", final.Trans, final.Level, err)
	}

}

func cookAngelEarthDishes(t *testing.T, w *World, heroID int, client *fakeClient) {
	t.Helper()
	pet := givePet(t, w, heroID, petEnemy(t, w.game, 1), 1)
	type product struct {
		shop        *entity
		line, price int
	}
	stock := map[int]product{}
	const budget = 20000
	w.Do(func() {
		h := w.players[heroID]
		h.pets.Pets[pet].Skills[0] = 201
		h.char.Gold = budget
		for _, floor := range []int{2009, 5542} {
			for _, n := range w.floors[floor] {
				if n.npc == nil || n.npc.Function != "ItemShop" || n.hidden() {
					continue
				}
				for i, good := range w.npcShopGoods(n) {
					previous, found := stock[good.def.ID]
					if !found || previous.shop.floor == floor && previous.shop.id > n.id {
						stock[good.def.ID] = product{n, i + 1, good.price}
					}
				}
			}
		}
	})
	recipes := []struct {
		result int
		items  []int
	}{
		{12907, []int{12145, 12213, 12217, 12089}},
		{12640, []int{12143, 12207, 12087, 12179}},
		{12742, []int{12143, 12051, 2345, 12195, 12063}},
		{12748, []int{12128, 12108, 12188, 12176, 12180}},
		{12822, []int{12143, 12119, 12183, 12158}},
	}
	retain := map[int]bool{heroTokenID: true, 2414: true}
	for _, recipe := range recipes {
		retain[recipe.result] = true
	}
	for _, recipe := range recipes {
		for _, ingredient := range recipe.items {
			if def := w.game.Items[ingredient]; def == nil || !def.CanMergeFrom {
				t.Fatalf("ingredient %d is unavailable for native cooking", ingredient)
			}
			if _, sold := stock[ingredient]; !sold {
				t.Fatalf("ingredient %d is missing from the original markets", ingredient)
			}
		}
		cooked := false
		for attempt := 1; attempt <= 128 && !cooked; attempt++ {
			for _, ingredient := range recipe.items {
				g := stock[ingredient]
				before := 0
				w.Do(func() {
					h := w.players[heroID]
					before = h.char.Gold
					w.placeOnFloor(h, g.shop.floor, g.shop.x+1, g.shop.y, 2)
				})
				client.take()
				w.Talk(heroID, g.shop.id)
				if menu, _ := find[*proto.ShopWindow](client.take()); menu == nil || menu.Seq != seqShopStart {
					t.Fatalf("shop %s did not open its regular menu: %+v", g.shop.name, menu)
				}
				w.NpcWindowReply(heroID, g.shop.id, seqShopStart, BtnOK, "1")
				if list, _ := find[*proto.ShopWindow](client.take()); list == nil || list.Seq != seqShopBuy || len(list.Items) < g.line {
					t.Fatalf("shop %s did not display ingredient %d at line %d", g.shop.name, ingredient, g.line)
				}
				w.NpcWindowReply(heroID, g.shop.id, seqShopBuy, BtnOK, strconv.Itoa(g.line)+"|1")
				w.Do(func() {
					h := w.players[heroID]
					if w.countItem(h, ingredient) != 1 || h.char.Gold != before-g.price {
						t.Errorf("shop %s did not sell one ingredient %d for %d", g.shop.name, ingredient, g.price)
					}
				})
			}
			var slots []string
			w.Do(func() {
				h := w.players[heroID]
				for s := data.EquipSlots; s < len(h.inv); s++ {
					if item := h.inv[s]; item != nil && slices.Contains(recipe.items, item.ID) {
						slots = append(slots, strconv.Itoa(s))
					}
				}
				h.lastMerge = 0
			})
			if len(slots) != len(recipe.items) {
				t.Fatalf("recipe %d bought %d of %d ingredients", recipe.result, len(slots), len(recipe.items))
			}
			w.PetSkillUse(heroID, pet, 0, strings.Join(slots, "|"))
			client.take()
			w.Do(func() {
				h := w.players[heroID]
				for slot := data.EquipSlots; slot < len(h.inv); slot++ {
					if item := h.inv[slot]; item != nil && !retain[item.ID] {
						h.inv[slot] = nil
					}
				}
				cooked = w.countItem(h, recipe.result) > 0
			})
			if cooked {
				t.Logf("cooked %s in %d attempts", w.game.Items[recipe.result].Name, attempt)
			}
		}
		if !cooked {
			t.Fatalf("native cooking never produced %d from %v", recipe.result, recipe.items)
		}
	}
	w.Do(func() {
		t.Logf("spent %d stones on cooking ingredients", budget-w.players[heroID].char.Gold)
	})
}

func collectAngelEarthTeeth(t *testing.T, w *World, heroID int, client *fakeClient) int {
	t.Helper()
	const floorID, fangID = 150, 2890
	var area *data.EncountArea
	w.Do(func() {
		floor := w.game.Floors[floorID]
		for y := 0; y < floor.H && area == nil; y++ {
			for x := 0; x < floor.W; x++ {
				if a := w.game.Battle.AreaAt(floorID, x, y); a != nil &&
					a.Index == 1082 && w.game.Tiles.Walkable(floor, x, y) {
					area = a
					w.placeOnFloor(w.players[heroID], floorID, x, y, 2)
					break
				}
			}
		}
	})
	if area == nil {
		t.Fatal("no walkable cell in the original earth fang encounter")
	}
	client.take()
	// The fang carrier has low encounter weight and a 30/1000 drop rate.
	const huntSamples = 4096
	count := 0
	for round := 1; round <= huntSamples; round++ {
		w.Do(func() {
			h := w.players[heroID]
			// Give the fixture a decisive speed and health advantage. Enemy
			// selection, attack resolution, loot and payout use the live rules.
			h.char.Vital, h.char.Str, h.char.Tgh, h.char.Dex, h.char.HP = 10000, 10000, 1000, 10000, -1
			// Replay the same encounter sample regardless of preceding dialogue,
			// crafting or world ticks. Every battle still rolls its own loot.
			w.rnd = rand.New(rand.NewPCG(uint64(round), 77))
			w.startBattle(h, area)
			if h.fight == nil {
				t.Error("could not enter the native earth fang encounter")
				return
			}
			for attempts := 0; h.fight != nil && attempts < battle.Slots*3; attempts++ {
				room := h.fight.room
				for _, foe := range room.b.F {
					if foe != nil && foe.Enemy() && foe.Alive() {
						h.fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
						break
					}
				}
				w.resolveTurn(room)
			}
			count = w.countItem(h, fangID)
			for slot := data.EquipSlots; slot < len(h.inv); slot++ {
				if item := h.inv[slot]; item != nil && item.ID != heroTokenID && item.ID != 2414 && item.ID != fangID {
					h.inv[slot] = nil
				}
			}
		})
		messages := client.take()
		if end, _ := find[*proto.BattleEnd](messages); end == nil || end.Result != "win" {
			for _, message := range messages {
				if turn, ok := message.(*proto.BattleTurn); ok {
					for _, ev := range turn.Events {
						t.Logf("fang hunt event %s %s %d→%d damage=%d result=%s hp=%d actorHp=%d fly=%d",
							ev.Kind, ev.Skill, ev.Actor, ev.Target, ev.Damage, ev.Result, ev.HP, ev.ActorHp, ev.Fly)
					}
				}
			}
			t.Fatalf("earth fang encounter did not settle: %+v", end)
		}
		if count >= 5 {
			t.Logf("collected %d earth fangs in %d native encounters", count, round)
			return count
		}
	}
	t.Fatalf("acquired %d of five earth fangs in %d native battles", count, huntSamples)
	return 0
}

func handInAngelTrophy(t *testing.T, w *World, heroID int, npc *entity, client *fakeClient) {
	t.Helper()
	confirmAngelDialogue(t, w, heroID, npc, client, seqExAccMain)
	win, _ := find[*proto.NpcWindow](client.take())
	if win == nil || win.Buttons != BtnOK {
		t.Fatalf("NPC %s did not open the settlement confirmation: %+v", npc.name, win)
	}
	w.NpcWindowReply(heroID, npc.id, win.Seq, BtnOK, "")
}

func confirmAngelDialogue(t *testing.T, w *World, heroID int, npc *entity, client *fakeClient, sequence int) {
	t.Helper()
	w.Talk(heroID, npc.id)
	for range 8 {
		win, _ := find[*proto.NpcWindow](client.take())
		valid := false
		exChar(w, heroID, func(e *entity) {
			valid = win != nil && e.window != nil && e.window.seq == sequence && e.window.clientSeq() == win.Seq
		})
		if !valid {
			t.Fatalf("NPC %s did not open dialogue %d: %+v", npc.name, sequence, win)
		}
		if win.Buttons&BtnYes != 0 {
			w.NpcWindowReply(heroID, npc.id, win.Seq, BtnYes, "")
			if sequence == seqExReqMain {
				if ack, _ := find[*proto.NpcWindow](client.take()); ack != nil && ack.Buttons&BtnOK != 0 {
					w.NpcWindowReply(heroID, npc.id, ack.Seq, BtnOK, "")
				}
			}
			return
		}
		w.NpcWindowReply(heroID, npc.id, win.Seq, BtnNext, "")
	}
	t.Fatalf("NPC %s never reached the confirmation page", npc.name)
}

func TestAngelMissionRemainingNativeTurnIns(t *testing.T) {
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack and original game data")
	}
	missions, err := data.LoadAngelMissions(filepath.Join(pack, "mission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		npc            string
		mission, event int
		done           string
		items          []int
	}{
		{"file:add80/eden2/kraken/kraken88_01", 2, 225, "81,88,89,224", []int{2895}},
		{"file:eden3/fire/npc_20", 3, 225, "110,111,224", []int{2896}},
		{"file:eden3/prince/king", 4, 224, "81,112,113,114,115", []int{2897, 2889, 2888}},
	} {
		t.Run(strconv.Itoa(c.mission), func(t *testing.T) {
			w, db, game := setup(t)
			npc := findNPC(t, w, "ExChangeMan", c.npc)
			hero, client := besideNPC(t, w, db, "hero-turn-in", npc)
			home := data.Hometowns[0]
			angel := newChar(t, db, "angel-turn-in", home.Floor, home.X, home.Y)
			m, err := db.OfferAngelMission(t.Context(), store.AngelMission{
				AngelID: angel.ID, HeroID: hero.ID, Mission: c.mission,
			}, [2]store.AngelMissionEvents{})
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().Unix()
			if err := db.AcceptAngelMission(t.Context(), m.ID, store.AngelMissionActor{ID: angel.ID}, now, now+3600, "[]"); err != nil {
				t.Fatal(err)
			}
			heroID := int(hero.ID)
			w.Do(func() {
				localGame := *game
				localGame.AngelMissions = missions
				w.game = &localGame
				p := w.players[heroID]
				p.char.Level = 100
				p.char.EndEvents, p.char.NowEvents = c.done, strconv.Itoa(c.event)
				p.inv[data.EquipSlots] = &Item{ID: heroTokenID, AngelMissionID: m.ID}
				for i, item := range c.items {
					p.inv[data.EquipSlots+1+i] = &Item{ID: item}
				}
				w.face(p, npc)
			})
			client.take()
			handInAngelTrophy(t, w, heroID, npc, client)
			w.Do(func() {
				p := w.players[heroID]
				if !p.eventDone(c.event) || p.eventNow(c.event) {
					t.Errorf("NPC did not complete event %d", c.event)
				}
				for _, item := range c.items {
					if w.countItem(p, item) != 0 {
						t.Errorf("NPC did not consume item %d", item)
					}
				}
			})
			got, err := db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: hero.ID})
			if err != nil || got.State != store.AngelMissionHeroComplete {
				t.Fatalf("NPC did not complete mission %d: %+v, %v", c.mission, got, err)
			}
		})
	}
}

func TestAngelMissionAutomaticInvitation(t *testing.T) {
	w, db, game := setup(t)
	home := data.Hometowns[0]
	angel := newChar(t, db, "angel-auto", home.Floor, home.X, home.Y)
	hero := newChar(t, db, "hero-auto", home.Floor, home.X, home.Y)
	observer := newChar(t, db, "angel-auto-observer", home.Floor, home.X, home.Y)
	client := &fakeClient{}
	w.Enter(angel, client)
	w.Enter(hero, &fakeClient{})

	w.Do(func() {
		localGame := *game
		localGame.AngelMissions = map[int]data.AngelMission{
			1: {ID: 1, MinLevel: 100, Required: []int{4, 81}},
			2: {ID: 2, MinLevel: 100, Required: []int{4, 82}},
		}
		w.game = &localGame
		a, h := w.players[int(angel.ID)], w.players[int(hero.ID)]
		a.char.Level, a.char.Points, a.char.EndEvents = 30, 2, "4"
		h.char.Level, h.char.EndEvents = 100, "4,81"
		now := w.now
		defer func() { w.now = now }()
		w.now = func() time.Time { return w.started }
		w.tickAngelSummons()
		if w.angelReady || w.angelNext.Sub(w.started) != time.Second {
			t.Error("configured source build must wait one second by default")
		}
		w.now = func() time.Time { return w.started.Add(time.Second) }
		w.tickAngelSummons()
		if w.angelReady {
			t.Error("summons opened with only two players")
		}
	})
	w.Enter(observer, &fakeClient{})
	w.Do(func() {
		now := w.now
		defer func() { w.now = now }()
		w.now = func() time.Time { return w.started.Add(time.Second) }
		w.tickAngelSummons()
		if !w.angelReady || !w.angelNext.Equal(w.now()) {
			t.Error("one divided by three must truncate to a zero-minute interval")
		}
		w.Rules.AngelPlayerTime = 360
		w.tickAngelSummons()
		if !w.angelReady || w.angelNext.Sub(w.now()) != 100*time.Minute {
			t.Error("configured interval should be limited to 100 minutes")
		}
	})
	w.StatUp(int(angel.ID), 0)
	m, err := db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: angel.ID})
	if err != nil || m.ID != 0 {
		t.Fatalf("spending a point with more remaining triggered a summons: %+v, %v", m, err)
	}
	for range 32 {
		w.StatUp(int(angel.ID), 0)
		m, err = db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: angel.ID})
		if err != nil || m.ID != 0 {
			break
		}
		w.Do(func() { w.players[int(angel.ID)].char.Points = 1 })
	}
	if err != nil || m.State != store.AngelMissionOffered || m.HeroID != hero.ID || m.Mission != 1 {
		t.Fatalf("expected the eligible hero and original mission: %+v, %v", m, err)
	}
	window, _ := find[*proto.NpcWindow](client.take())
	if window == nil || window.Seq != angelAskSeq {
		t.Fatalf("automatic summons did not open the invitation window: %+v", window)
	}
}

func TestAngelMissionConditionsUseAssignedRoleAndBoundToken(t *testing.T) {
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack and original game data")
	}
	missions, err := data.LoadAngelMissions(filepath.Join(pack, "mission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, game := setup(t)
	h := data.Hometowns[0]
	angel := newChar(t, db, "angel-condition", h.Floor, h.X, h.Y)
	hero := newChar(t, db, "hero-condition", h.Floor, h.X, h.Y)
	other := newChar(t, db, "other-condition", h.Floor, h.X, h.Y)
	for _, c := range []store.Character{angel, hero, other} {
		w.Enter(c, &fakeClient{})
	}
	offer, err := db.OfferAngelMission(t.Context(), store.AngelMission{
		AngelID: angel.ID, HeroID: hero.ID, Mission: 2, Deadline: 1200,
	}, [2]store.AngelMissionEvents{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AcceptAngelMission(t.Context(), offer.ID, store.AngelMissionActor{ID: angel.ID}, 1000, 2000, "[]"); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		localGame := *game
		localGame.AngelMissions = missions
		w.game = &localGame
		now := w.now
		w.now = func() time.Time { return time.Unix(1600, 0) }
		defer func() { w.now = now }()
		a, b, unrelated := w.players[int(angel.ID)], w.players[int(hero.ID)], w.players[int(other.ID)]
		slot := data.EquipSlots
		a.inv[slot] = &Item{ID: angelTokenID, AngelMissionID: offer.ID}
		b.inv[slot] = &Item{ID: heroTokenID}
		if !w.passCheck(a, "ANGEL_I_NOW=2") || !w.passCheck(b, "HERO_NOW=2") ||
			w.passCheck(a, "HERO_NOW=2") || w.passCheck(b, "HERO_I_NOW=2") {
			t.Error("conditions did not distinguish roles and unbound tokens")
		}
		b.inv[slot].AngelMissionID = offer.ID
		unrelated.inv[slot] = &Item{ID: heroTokenID, AngelMissionID: offer.ID}
		if !w.passCheck(b, "HERO_I_NOW=2") || w.passCheck(unrelated, "HERO_I_NOW=2") ||
			w.passCheck(b, "HERO_I_NOW=1") || w.passCheck(b, "HERO_I_OVER=2") {
			t.Error("bound token did not enforce role, mission and active state")
		}
		b.inv[0], b.inv[slot] = b.inv[slot], nil
		if w.passCheck(b, "HERO_I_NOW=2") {
			t.Error("original condition checks bag slots only")
		}
		b.inv[slot], b.inv[0] = b.inv[0], nil
		w.now = func() time.Time { return time.Unix(2001, 0) }
		w.tickAngelMissionSweep()
		if w.passCheck(b, "HERO_I_NOW=2") || !w.passCheck(b, "HERO_I_OUT=2") {
			t.Error("deadline did not switch NPC checks to the expired branch")
		}
	})
}

func TestAngelMissionInvitationAndTokenIssue(t *testing.T) {
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack and original game data")
	}
	missions, err := data.LoadAngelMissions(filepath.Join(pack, "mission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, game := setup(t)
	h := data.Hometowns[0]
	angel := newChar(t, db, "angel-invite", h.Floor, h.X, h.Y)
	hero := newChar(t, db, "hero-invite", h.Floor, h.X, h.Y)
	gm := newChar(t, db, "gm-invite", h.Floor, h.X, h.Y)
	angelClient, heroClient, gmClient := &fakeClient{}, &fakeClient{}, &fakeClient{}
	w.Enter(angel, angelClient)
	w.Enter(hero, heroClient)
	w.Enter(gm, gmClient)
	id := int(angel.ID)
	w.Do(func() {
		localGame := *game
		localGame.AngelMissions = missions
		w.game = &localGame
		a, h, g := w.players[id], w.players[int(hero.ID)], w.players[int(gm.ID)]
		a.account, h.account, g.gm = "angel-account", "hero-account", true
		a.char.EndEvents, h.char.EndEvents = "4,224", "81,255"
		a.char.NowEvents, h.char.NowEvents = "15,226", "88,229"
		for slot := data.EquipSlots; slot < len(a.inv)-1; slot++ {
			a.inv[slot] = &Item{ID: 2414}
		}
	})
	gmClient.take()
	angelClient.take()
	w.GmCommand(int(gm.ID), "/angelcreate angel-account hero-account 2")
	prompt, _ := find[*proto.NpcWindow](angelClient.take())
	if prompt == nil || prompt.Seq != angelAskSeq || prompt.Buttons != BtnYesNo {
		t.Fatalf("expected the angel to get the original offer: %+v", prompt)
	}
	m, err := db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: hero.ID})
	if err != nil || m.State != store.AngelMissionOffered || m.Mission != 2 {
		t.Fatalf("hero should share the pending assignment: %+v, %v", m, err)
	}
	a, err := db.GetCharacter(t.Context(), angel.AccountID, angel.ID)
	if err != nil || a.EndEvents != "4" || a.NowEvents != "15" {
		t.Fatalf("offering should clear the angel's reserved bank only: %+v, %v", a, err)
	}
	hc, err := db.GetCharacter(t.Context(), hero.AccountID, hero.ID)
	if err != nil || hc.EndEvents != "81" || hc.NowEvents != "88" {
		t.Fatalf("offering should clear the hero's reserved bank only: %+v, %v", hc, err)
	}
	w.NpcWindowReply(id, 0, angelAskSeq, BtnYes, "")
	prompt, _ = find[*proto.NpcWindow](angelClient.take())
	if prompt == nil || prompt.Seq != angelAskSeq {
		t.Fatal("one free slot should keep the offer open")
	}
	m, err = db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: hero.ID})
	if err != nil || m.State != store.AngelMissionOffered {
		t.Fatalf("inventory refusal should preserve pending state: %+v, %v", m, err)
	}
	w.Do(func() {
		p := w.players[id]
		p.inv[len(p.inv)-2] = nil
	})
	w.NpcWindowReply(id, 0, angelAskSeq, BtnYes, "")
	after, err := db.FindAngelMission(t.Context(), store.AngelMissionActor{ID: hero.ID})
	if err != nil || after.State != store.AngelMissionActive || after.ID != m.ID {
		t.Fatalf("acceptance did not activate the original offer: %+v, %v", after, err)
	}
	a, err = db.GetCharacter(t.Context(), angel.AccountID, angel.ID)
	if err != nil {
		t.Fatal(err)
	}
	bag := parseInventory(a.Items)
	if first, second := bag[len(bag)-2], bag[len(bag)-1]; first == nil || second == nil ||
		first.ID != angelTokenID || second.ID != heroTokenID || first.AngelMissionID != m.ID || second.AngelMissionID != m.ID {
		t.Fatalf("offer did not persist exactly two bound tokens: %+v, %+v", first, second)
	}
	w.NpcWindowReply(id, 0, angelAskSeq, BtnYes, "")
	heroState, err := db.GetCharacter(t.Context(), hero.AccountID, hero.ID)
	if err != nil || heroState.Items != hc.Items {
		t.Fatalf("original behavior leaves both tokens with the angel until handoff: %q, %v", heroState.Items, err)
	}
	w.Do(func() {
		if !w.passCheck(w.players[id], "ANGEL_I_NOW=2") || w.passCheck(w.players[int(hero.ID)], "HERO_I_NOW=2") {
			t.Error("original condition should recognize the angel, and await the hero token handoff")
		}
	})
	angelClient.take()
	w.ItemUse(id, len(bag)-2, 0)
	briefing, _ := find[*proto.ChatMsg](angelClient.take())
	if briefing == nil || !strings.Contains(briefing.Text, missions[2].Detail) {
		t.Fatalf("expected the angel's own token to present the assigned mission: %+v", briefing)
	}
	// A counterpart token cannot bypass admission or carry an active visit out.
	for _, inside := range []int{int(hero.ID), id} {
		w.Do(func() {
			visitor := w.players[inside]
			w.placeOnFloor(visitor, ticketFloor, 143, 134, 2)
			visitor.ticketStart = w.now().Unix()
			visitor.ticketEnd = visitor.ticketStart + 180
		})
		angelClient.take()
		w.ItemUse(id, len(bag)-1, 0)
		msg, ok := find[*proto.ChatMsg](angelClient.take())
		if !ok || !strings.Contains(msg.Text, "无法传送") {
			t.Fatal("missing timed map refusal")
		}
		w.Do(func() {
			visitor := w.players[inside]
			a := w.players[id]
			if (a.floor == ticketFloor) != (inside == id) || visitor.ticketEnd != visitor.ticketStart+180 || a.inv[len(bag)-1] == nil || a.inv[len(bag)-1].AngelMissionID != m.ID {
				t.Error("token crossed the ticket boundary or changed the visit")
			}
			w.placeOnFloor(visitor, h.Floor, h.X, h.Y, 2)
		})
	}
	w.Do(func() {
		angelEntity, heroEntity := w.players[id], w.players[int(hero.ID)]
		heroEntity.x, heroEntity.y = angelEntity.x+1, angelEntity.y
	})
	w.ItemUse(id, len(bag)-1, 0)
	w.Do(func() {
		angelEntity, heroEntity := w.players[id], w.players[int(hero.ID)]
		if angelEntity.x != heroEntity.x || angelEntity.y != heroEntity.y {
			t.Error("using the counterpart's token should warp near the bound hero")
		}
		token := angelEntity.inv[len(bag)-2]
		if w.canEquip(heroEntity, token, data.SlotDeco1) == nil {
			t.Error("another player must not equip the angel's token")
		}
	})
	w.ItemMove(id, len(bag)-2, data.SlotDeco1)
	w.Do(func() {
		p := w.players[id]
		if p.inv[data.SlotDeco1] == nil || p.inv[data.SlotDeco1].ID != angelTokenID || !w.encounterBlocked(p) {
			t.Error("equipping the angel token must block encounters")
		}
	})
	w.ItemMove(id, data.SlotDeco1, len(bag)-2)

	heroID := int(hero.ID)
	w.Do(func() {
		a, b := w.players[id], w.players[heroID]
		a.dir = 5
		b.x, b.y = a.x+1, a.y
		b.fs |= fsTrade
	})
	w.Trade(id, "request", 0, 0)
	w.Trade(id, "item", len(bag)-1, 1)
	w.Trade(id, "lock", 0, 0)
	w.Trade(heroID, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	w.Trade(heroID, "ok", 0, 0)
	w.Do(func() {
		a, b := w.players[id], w.players[heroID]
		if !w.passCheck(b, "HERO_I_NOW=2") || !w.passCheck(a, "ANGEL_I_NOW=2") {
			t.Error("native handoff did not deliver the bound hero token")
		}
	})
}
