package world

import (
	"sa/server/internal/proto"
	"strings"
	"testing"
	"time"
)

func checkNorthWell(t *testing.T, w *World, e *entity) {
	if t.Failed() {
		return
	}
	gold, free := e.char.Gold, w.freeBagSlots(e)
	if e.x != 68 || e.y != 90 {
		t.Error("axe landing", e.x, e.y)
		return
	}
	a := w.playerTrainingEntry(e, w.importedAssistRoutes[wellRouteID])
	k := w.questKnowledgeFor(e, wellRouteID)
	if !strings.Contains(a.Purpose, "26 石币") || k == nil || !strings.Contains(k.Next, "可跳过") {
		t.Error(a.Purpose, k)
		return
	}
	if isResident(e) {
		if msg := w.assignResidentScript(e, wellRouteID); e.assistTask == nil {
			t.Errorf("well: %s", msg)
			return
		}
	} else if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: wellRouteID}); task == nil {
		t.Error(res)
		return
	}
	task := e.assistTask
	if help := w.assistHelpPlan(e, task); help.QuestKnowledge == nil || help.QuestKnowledge.Next != k.Next {
		t.Error("missing help facts")
	}
	if isResident(e) {
		if note := w.currentQuestKnowledge(e); note == nil || note.Next != k.Next {
			t.Error("missing active resident facts")
		}
	}
	now := w.now()
	w.now = func() time.Time { return now }
	w.Rules.EncounterRate = 0
	for i := 0; i < 3000 && task.state == "running"; i++ {
		now = now.Add(200 * time.Millisecond)
		e.stepTokens = 2
		w.advanceAssistTask(e, task)
		if isResident(e) {
			w.stepResidentSharedAssist(e)
		}
	}
	if task.state != "done" || e.floor != 10408 || e.x != 28 || e.y != 25 {
		t.Error(task.state, task.detail, e.floor, e.x, e.y)
	}
	if e.char.Gold != gold || w.freeBagSlots(e) != free || w.hasItem(e, 11950) {
		t.Error("unexpected trade")
	}
	if isResident(e) {
		if e.assistTask == nil || e.assistTask.start.ID != wellReturnID {
			t.Error("no free exit")
			return
		}
		checkWellExit(t, w, e, &now)
	}
}

func finishPlayerWell(t *testing.T, w *World, id int, cl *fakeClient, reload func(), gold int, buy bool) {
	reload()
	want := 0
	if buy {
		n := findNPC(t, w, "ItemShop", "ss_10408_28_24")
		cl.take()
		w.Talk(id, n.id)
		menu, ok := find[*proto.ShopWindow](cl.take())
		if !ok || menu.Mode != "menu" {
			t.Fatal("no shop")
		}
		w.NpcWindowReply(id, n.id, menu.Seq, 0, "1")
		goods, ok := find[*proto.ShopWindow](cl.take())
		if !ok || len(goods.Items) < 18 || goods.Items[17].Name != "双子草" || goods.Items[17].Price != 26 {
			t.Fatal("bad counter")
		}
		w.NpcWindowReply(id, n.id, goods.Seq, 0, "18|1")
		gold -= 26
		want = 1
		reload()
	}
	exChar(w, id, func(e *entity) {
		if e.floor != 10408 || e.char.Gold != gold || w.countItem(e, 11950) != want || !w.hasItem(e, 2448) || strings.Contains(w.wellHint(e), "已有") != buy {
			t.Error("well save")
			return
		}
		if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: wellReturnID}); task == nil {
			t.Error(res)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		checkWellExit(t, w, e, &now)
	})
	reload()
	exChar(w, id, func(e *entity) {
		if e.floor != 1400 || e.char.Gold != gold || w.countItem(e, 11950) != want || !w.hasItem(e, 2448) {
			t.Error("well return")
		}
	})
}

func TestWellKnowledge(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "herb", 10408, 28, 25)
	w.Enter(c, &fakeClient{})
	n := findNPC(t, w, "ItemShop", "ss_10408_28_24")
	exChar(w, int(c.ID), func(e *entity) {
		f := wellHerb()
		var brain AIActorBrain
		for _, q := range []string{"#11950", "双子草多少钱？", "迷幻洞窟怎么去"} {
			hits := brain.QueryGuide(q)
			if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, "宠物加工（混乱 10）") {
				t.Error(q, hits)
			}
		}
		def := w.game.Items[f.ItemID]
		if !def.CanMergeFrom || len(def.Ings) != 1 || def.Ings[0].Name != f.Ingredient || def.Ings[0].Value != f.Value || !w.game.Atoms[f.Ingredient] {
			t.Error("material", def.Ings, def.CanMergeFrom, w.game.Atoms[f.Ingredient])
		}
		if def.Memo != f.Memo || def.Name != f.Name || def.UseFunc != "" || def.Cost != f.UnitGold {
			t.Error("changed herb", def.Memo, def.Cost)
		}
		e.char.Gold = 25
		if !strings.Contains(w.wellHint(e), "石币不足") {
			t.Error(w.wellHint(e))
		}
		old := n.npc
		defer func() { n.npc = old }()
		cp := *old
		n.npc = &cp
		cp.Arg = "ItemList:11950|buy_rate:2"
		if !strings.Contains(w.wellHint(e), "52 石币") {
			t.Error(w.wellHint(e))
		}
		cp.Arg = "ItemList:11951"
		if !strings.Contains(w.wellHint(e), "未确认") {
			t.Error(w.wellHint(e))
		}
		n.npc = old
		for w.freeBagSlots(e) > 0 {
			if w.addItem(e.inv, w.newItem(w.game.Items[2448])) < 0 {
				t.Error("bag")
				return
			}
		}
		if !strings.Contains(w.wellHint(e), "已满") {
			t.Error("full bag")
		}
	})
}

func TestWellHerbProcessing(t *testing.T) {
	f := wellHerb()
	w, g, id, ps, _ := mergeSetup(t, "wellmerge", f.SkillID)
	var a, b *Item
	exChar(w, id, func(e *entity) {
		a, b = w.newItem(g.Items[f.ItemID]), w.newItem(g.Items[11951])
		e.inv[9], e.inv[10] = a, b
	})
	w.PetSkillUse(id, ps, 0, "9|10")
	exChar(w, id, func(e *entity) {
		for _, it := range e.inv {
			if it == a || it == b {
				t.Error("unprocessed material")
				return
			}
		}
	})
}
