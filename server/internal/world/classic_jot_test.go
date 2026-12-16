package world

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// Stop at the removal notification, after GetPet, before DelItem. Let
// outstanding writes finish to model a disconnect between those callbacks.
type jotClient struct {
	fakeClient
	onStone func()
}

func (c *jotClient) Send(m proto.Message) {
	c.fakeClient.Send(m)
	if msg, ok := m.(*proto.ChatMsg); ok && c.onStone != nil && strings.HasPrefix(msg.Text, "交出") {
		check := c.onStone
		c.onStone = nil
		check()
	}
}

// Exercise the shipped dialogue chain. Place the participant beside each
// checkpoint; only the feather trip and walk to the shop use real movement.
func TestJOTCheckpoints(t *testing.T) {
	for _, branch := range []string{"A", "B"} {
		for _, ai := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/resident=%t", branch, ai), func(t *testing.T) {
				replayJOT(t, branch, ai)
			})
		}
	}
}
func replayJOT(t *testing.T, branch string, ai bool) {
	t.Helper()
	w, db, g := setup(t)
	c := newChar(t, db, "jot", 3000, 85, 94)
	cl := &jotClient{}
	if !ai {
		w.Enter(c, cl)
	}
	w.Do(func() {
		var e *entity
		if ai {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.EnableAIResidentExpeditions()
			e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3000, 85, 94)
			e.client = cl
		} else {
			e = w.players[int(c.ID)]
		}
		e.char.Level, e.char.Gold = 95, 50000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if branch == "B" {
			e.setEventDone(2)
		}
		if e.eventDone(2) != (branch == "B") {
			t.Error("wrong prerequisite")
			return
		}
		w.addItem(e.inv, w.newItem(g.Items[13063]))
		w.itemsChanged(e)
		npc := func(name string) *entity {
			for _, ns := range w.floors {
				for _, n := range ns {
					if n.npc != nil && slices.Contains(n.npc.Args, "file:jaruga/event/oev_"+name) {
						return n
					}
				}
			}
			return nil
		}
		talk := func(name, word string) bool {
			n := npc(name)
			if n == nil {
				t.Errorf("missing NPC %s", name)
				return false
			}
			w.placeOnFloor(e, n.floor, n.x, n.y+1, 3)
			w.face(e, n)
			if ai {
				e.captureResidentNPC()
				defer func() { e.residentNPC = nil }()
			}
			w.exchangeTalk(e, n, word)
			for range 6 {
				win := e.window
				if win == nil {
					break
				}
				if win.npc != n.id {
					t.Error("unexpected window")
					return false
				}
				button := activityReply(activities.Step{Target: activities.Route{Action: "exchange"}, DialogueType: "request"}, 0, win)
				if button == 0 {
					break
				}
				w.npcWindowReply(e.id, n.id, win.seq, button, "")
			}
			e.window = nil
			return true
		}
		if !talk("0", "") || w.countItem(e, 2552) != 1 {
			t.Error("no initial proof")
			return
		}
		answers := []string{"近藏", "逃走呼拔拔的骨头", "美容师", "20000", "萨顿", "吉萨拉奇", "毒香菇", "贝鲁卡", "吉德", "阿民", "科巴尔特", "克克尔"}
		returns := []int{3, 4, 10, 12}
		suffix, end := "", "ed1"
		if branch == "B" {
			answers = []string{"卡拉卡利", "在卡坦有梦德", "硬的枪", "美容师", "吉鲁岛", "吉萨拉奇", "布伊比", "卡鲁那", "卡达鲁卡斯", "卡娜", "睡眠不足", "卡克尔"}
			returns = []int{11, 12}
			suffix, end = "b", "edb"
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for i, word := range answers {
			name := fmt.Sprintf("%d%s", i+1, suffix)
			if name == "10b" && (!talk(name, "卡那") || w.countItem(e, 2561) != 1 || w.hasItem(e, 2562)) {
				t.Error("obsolete B10 answer advanced")
				return
			}
			if name == "4" && (!talk(name, "5000") || w.countItem(e, 2555) != 1 || w.hasItem(e, 2556)) {
				t.Error("obsolete answer advanced")
				return
			}
			if !talk(name, word) || w.hasItem(e, 2552+i) || w.countItem(e, 2553+i) != 1 {
				t.Errorf("checkpoint %s failed", name)
				return
			}
			if !slices.Contains(returns, i+1) {
				continue
			}
			slot, _ := w.residentScriptNamedItem(e, "feather:3000")
			w.itemUse(e, slot, 0)
			if e.floor != 3000 || w.hasItem(e, 13063) {
				t.Errorf("feather failed at %s", name)
				return
			}
			var shop *entity
			for _, n := range w.floors[3000] {
				if n.npc != nil && n.npc.Function == "ItemShop" && n.x == 94 && n.y == 94 {
					shop = n
				}
			}
			if shop == nil {
				t.Error("no vendor")
				return
			}
			gold := e.char.Gold
			if ai {
				for range 30 {
					if residentCounter(shop).reached(e.x, e.y) {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.walkAIResident(e, residentCounter(shop))
				}
				if !w.residentScriptShop(e, "buyitem", []string{"feather:3000", "1"}) {
					t.Error("no purchase")
					return
				}
			} else {
				path := w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: 93, y: 94}, 20)
				for _, dir := range path {
					e.stepTokens = 2
					w.movePlayer(e, e.x, e.y, dir)
				}
				w.face(e, shop)
				w.shopTalk(e, shop, "买")
				if e.window == nil {
					t.Error("no shop")
					return
				}
				w.npcWindowReply(e.id, shop.id, e.window.seq, 0, "1|1")
				e.window = nil
			}
			if ai && !w.residentScriptShop(e, "buyitem", []string{"feather:3000", "1"}) {
				t.Error("already-stocked purchase failed")
				return
			}
			if w.countItem(e, 13063) != 1 || gold-e.char.Gold != 2000 {
				t.Errorf("wrong purchase at %s", name)
				return
			}
		}
		before := e.pets.freeCount()
		free := w.freeBagSlots(e)
		roster := e.pets.Pets
		for i, pet := range roster {
			if pet == nil {
				e.pets.Pets[i] = &Pet{TempNo: 191, Level: 1, HP: 1}
			}
		}
		if !talk(end, "") || w.countItem(e, 2564) != 1 || w.freeBagSlots(e) != free {
			t.Error("full pet roster consumed proof")
			return
		}
		e.pets.Pets = roster
		read := func() store.Character {
			if !w.Flush(8 * time.Second) {
				t.Error("flush")
				return store.Character{}
			}
			if ai {
				raw, err := db.GetKV(t.Context(), e.aiActor.key)
				if err != nil {
					t.Error(err)
					return store.Character{}
				}
				var state aiActorSave
				if err := json.Unmarshal([]byte(raw), &state); err != nil {
					t.Error(err)
				}
				return state.Character
			}
			c, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Error(err)
			}
			return c
		}
		old := read()
		if old.Gold != 50000-2000*len(returns) || old.Items != e.inv.String() {
			t.Error("proof or feather not saved")
			return
		}
		cl.onStone = func() {
			mid := read()
			if mid.Pets != old.Pets || mid.Items != old.Items {
				t.Error("stored partial payment or reward")
			}
		}
		if !talk(end, "") || cl.onStone != nil || e.pets.freeCount() != before-1 || w.hasItem(e, 2564) || w.freeBagSlots(e) != free {
			t.Error("incomplete final reward")
			return
		}
		settled := read()
		if settled.Pets != e.pets.String() || settled.Items != e.inv.String() || settled.Gold != old.Gold {
			t.Error("incomplete stored reward")
		}
		e.inv, e.pets = parseInventory(settled.Items), parsePets(settled.Pets)
		if !talk(end, "") || e.pets.freeCount() != before-1 || e.inv.String() != settled.Items {
			t.Error("duplicate final reward")
		}
	})
	if !w.Flush(8*time.Second) || w.Panics() != 0 {
		t.Error("world failed")
	}
}
