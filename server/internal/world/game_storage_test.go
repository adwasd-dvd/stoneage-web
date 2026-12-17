package world

import (
	"encoding/json"
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestStorageKnowledge(t *testing.T) {
	w, db, g := setup(t)
	var n *entity
	w.Do(func() { n = w.samugirClerk() })
	if n == nil {
		t.Fatal("missing Samugir counter")
	}
	c, _ := besideNPC(t, w, db, "寄放查验", n)
	for _, id := range []string{"pis_1009_14_13", "pis_2009_17_34", "pis_3009_18_40", "pis_4009_15_13"} {
		if poolCost(findNPC(t, w, "PoolItemShop", id).npc.Arg) != villageItemCost {
			t.Error(id)
		}
	}
	exChar(w, int(c.ID), func(e *entity) {
		for _, i := range []int{9, 10, 11, 12} {
			e.setEventDone(i)
		}
		e.char.Level, e.char.Trans, e.char.Gold = 15, 0, 49
		if petPoolCost(e) != 110 || poolLimit(e) != 5 || itemPoolLimit(e) != 10 {
			t.Error("base")
		}
		e.char.Trans = 9
		if poolLimit(e) != 15 || itemPoolLimit(e) != 30 {
			t.Error("cap")
		}
		e.char.Trans = 0
		it := &Item{ID: 0, Name: "私有名称"}
		pool := []*Item{it, {ID: 2421, Name: it.Name}, {ID: 1052, Name: it.Name}}
		e.char.Pool = poolString(pool)
		before := e.char.Pool
		check := func(free int, afford bool, want string) {
			a := w.samugirStoreCatalog(e)
			p := w.assistHelpPlan(e, &playerAssistTask{start: proto.AssistTaskControl{ID: samugirStoreID}, plan: activities.Plan{ID: "samugir-store"}})
			raw, err := json.Marshal(p.assistHelpFacts)
			k := p.QuestKnowledge
			if err != nil || k == nil || k.Storage == nil || k.Storage.Free != free || k.Storage.Affordable != afford || k.Storage.Gold != 50 || !strings.Contains(a.Purpose, want) || strings.Contains(string(raw), it.Name) || !strings.Contains(string(raw), "item-pool") {
				t.Errorf("%s %+v %v", raw, a, err)
			}
		}
		check(7, false, "石币不足")
		if e.char.Pool != before || e.char.Gold != 49 {
			t.Error("read modified state")
		}
		e.char.Gold = 50
		check(7, true, "普通寄放剩 7 格")
		original := n.npc
		changed := *original
		changed.Arg = "cost:51"
		n.npc = &changed
		blocked := w.questKnowledgeFor(e, samugirStoreID)
		n.npc = original
		if blocked.Storage != nil || !strings.Contains(blocked.Next, "核对") {
			t.Errorf("stale offer %+v", blocked)
		}
		other, def := *n, *n.npc
		other.npc = &def
		def.Arg = "cost:51"
		if s := w.ordinaryItemStorage(e, &other); s == nil || s.Gold != 51 || s.Affordable {
			t.Errorf("quote %+v", s)
		}
		for len(pool) < 10 {
			pool = append(pool, it)
		}
		e.char.Pool = poolString(pool)
		check(0, true, "寄放已满")
		e.char.Pool = "[null]"
		if w.ordinaryItemStorage(e, n) != nil {
			t.Error("invalid pool")
		}
		e.char.Pool = before
		for i := data.EquipSlots; i < len(e.inv); i++ {
			e.inv[i] = it
		}
		if w.drawItem(e, 1, parsePool(before)) || e.char.Pool != before {
			t.Error("full bag")
		}
		e.inv[data.EquipSlots] = nil
		if !w.drawItem(e, 1, parsePool(before)) || e.inv[data.EquipSlots].ID != 2421 || parsePool(e.char.Pool)[1].ID != 1052 || e.char.Gold != 50 {
			t.Error("same name, selection or order")
		}
		if poolable(&data.ItemDef{CanPetMail: true, DropAtLogout: true}) || !poolable(g.Items[0]) {
			t.Error("protected")
		}
	})
}
