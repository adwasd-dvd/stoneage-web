package world

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestGameTravelReferences(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "guide", 2000, 67, 63)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 50000
		var brain AIActorBrain
		refs := TravelReferences()
		if len(refs) != 6 {
			t.Error("counters", len(refs))
		}
		for _, f := range refs {
			key := "#" + strconv.Itoa(f.ItemID)
			hits := brain.QueryGuide(key)
			if f.Destination == 5000 {
				if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, key) || !strings.Contains(hits[0].Excerpt, "5000，45,53") {
					t.Error("ford", hits)
				}
				var quote *TravelFact
				for _, shop := range w.floors[f.ShopFloor] {
					if shop.npc == nil || shop.hidden() || shop.x != f.ShopX || shop.y != f.ShopY || shop.name != f.Seller {
						continue
					}
					for _, good := range w.npcShopGoods(shop) {
						if good.def != nil && good.def.ID == f.ItemID {
							quote = (supplyLine{shop: shop, good: good, count: 1, item: activities.ContractItem{Name: "feather:5000"}}).travelQuote()
						}
					}
				}
				f.Source, f.Seller, f.Village = "current-quote", "", ""
				if quote == nil || *quote != f {
					t.Errorf("Ford counter mismatch %+v %+v", quote, f)
				}
				continue
			}
			notes := brain.residentGuideFor(actorObservation{Message: f.Village + "羽毛在哪买？"})
			if len(hits) != 1 || len(notes) != 1 || notes[0].Text != hits[0].Excerpt || !strings.Contains(notes[0].Text, key) || !strings.Contains(notes[0].Text, "参考单价 2000") {
				t.Error("guide", key)
			}
			next := 9
			if f.ShopFloor == 2000 {
				next = 12
			}
			o := w.sotReplacement(e, sotShop(next, f.ShopFloor))
			if o.shop == nil || o.good.def.ID != f.ItemID || o.good.price != f.UnitGold {
				t.Error("counter", key)
				continue
			}
			line := supplyLine{shop: o.shop, good: o.good, count: 1, item: activities.ContractItem{Name: "feather:" + strconv.Itoa(f.Destination)}}
			q := line.travelQuote()
			if q == nil {
				t.Error("missing quote", key)
				continue
			}
			f.Source, f.Seller, f.Village = "current-quote", "", ""
			if *q != f {
				t.Error("offer", key, *q, f)
			}
			line.good.price++
			if got := line.travelQuote(); got == nil || got.UnitGold != 2001 {
				t.Error("stale reference")
			}
			line.item.Name = "feather:999"
			if line.travelQuote() != nil {
				t.Error("wrong destination")
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
func TestGameTravelPlayerGap(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "travelquote")
	exChar(w, id, func(e *entity) {
		s := scriptShortfall{Kind: shortfallItem, Item: activities.ContractItem{Name: "feather:3000", Count: 1}, Need: 1}
		gaps, order := w.playerGaps(e, []scriptShortfall{s}, nil)
		if len(order) != 1 || len(gaps) != 1 {
			t.Error("quote", len(gaps), len(order))
			return
		}
		f := order[0].travelQuote()
		if f == nil || !strings.Contains(gaps[0].remedy, "#"+strconv.Itoa(f.ItemID)) || !strings.Contains(gaps[0].remedy, "落点地图 3000") {
			t.Error("player", gaps[0].remedy)
		}
	})
}

func TestGameTravelChat(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "guidechat", 1000, 47, 82)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	var actor *entity
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		player := w.players[id]
		actor = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], player.floor, player.x, player.y)
	})
	if actor == nil {
		t.Fatal("resident")
	}
	for _, q := range []string{"渔村羽毛在哪买", "渔村羽毛多少钱？", "#13062"} {
		w.Do(func() {
			w.players[id].nextResidentReply = time.Time{}
			w.players[id].residentConversation = nearbyResidentConversation{}
			actor.aiActor.resident.nextPublicReply = time.Time{}
		})
		cl.take()
		w.Chat(id, "near", q, 0, 3)
		count := 0
		for _, ev := range cl.take() {
			if m, ok := ev.(*proto.ChatMsg); ok && m.FromID == actor.id && m.Channel == "near" && strings.Contains(m.Text, "#13062") && strings.Contains(m.Text, "参考单价 2000") {
				count++
			}
		}
		if count != 1 {
			t.Errorf("near %q got %d guide replies", q, count)
		}
	}
	w.Do(func() { w.aiActorTell(w.players[id], actor, "霍特尔羽毛多少钱？", colorWhite) })
	for _, ev := range cl.take() {
		if m, ok := ev.(*proto.ChatMsg); ok && strings.Contains(m.Text, "#13072") && strings.Contains(m.Text, "参考单价 2000") {
			return
		}
	}
	t.Fatal("missing private guide")
}

func loadTravelNotes(t *testing.T, brain *AIActorBrain, legacy bool) {
	t.Helper()
	path := t.TempDir() + "/guide.md"
	if err := os.WriteFile(path, []byte("### 渔村交通和羽毛商店对话\n"+travelWindowNote+"\n### 合成、采购和背包卡点\n"+travelBudgetNote+"\n### 交通补给\n旧价 2000S"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := brain.LoadResidentGuide(path, legacy); err != nil {
		t.Fatal(err)
	}
}

func TestGameTravelScopedGuide(t *testing.T) {
	brain := &AIActorBrain{}
	w := &World{aiActors: &aiActorRoster{brain: brain}}
	f := TravelFact{Source: "current-quote", ShopFloor: fishingVillage, ShopX: 67, ShopY: 62}
	loadTravelNotes(t, brain, true)
	if len(w.travelReferenceFor(&f).Sections) != 0 {
		t.Fatal("legacy guide matched")
	}
	loadTravelNotes(t, brain, false)
	if len(w.travelReferenceFor(&f).Sections) != 2 {
		t.Fatal("missing fishing village guide")
	}
	f.ShopY++
	if got := w.travelReferenceFor(&f).Sections; len(got) != 1 || got[0].Text != travelBudgetNote {
		t.Fatal("wrong shop matched")
	}
	f.Source = "8801-reference"
	if w.travelReferenceFor(&f) != nil || w.travelReferenceFor(nil) != nil {
		t.Fatal("offline reference supplied a quote")
	}
}

func TestGameTravelFordQuestions(t *testing.T) {
	var brain AIActorBrain
	for q, want := range map[string]string{"福尔德羽毛在哪买？": "both", "福村全体羽毛多少钱": "group", "福尔德村单体羽毛": "solo", "#13045": "group", "#13065": "solo"} {
		h := brain.QueryGuide(q)
		notes := brain.residentGuideFor(actorObservation{Message: q})
		if len(h) != 1 || len(notes) != 1 || notes[0].Text != h[0].Excerpt {
			t.Error(q, h, notes)
			continue
		}
		text := h[0].Excerpt
		if strings.Contains(text, "集体羽毛 #13045，参考价 7500") != (want != "solo") || strings.Contains(text, "单人羽毛 #13065，参考价 2000") != (want != "group") {
			t.Error(q, text)
		}
	}
}

func TestGameTravelCaveCounter(t *testing.T) {
	var b AIActorBrain
	var w World
	for _, q := range []string{"只差碧青、缺福尔德羽毛", "碧清洞窟，福村羽毛在哪买？", "碧青缺福尔德羽毛怎么办"} {
		answer, ok := w.publicFieldGuide(q)
		hits := b.QueryGuide(q)
		if !ok || len(hits) != 1 || hits[0].Excerpt != answer.Text {
			t.Error(q, hits)
			continue
		}
		for _, want := range []string{"65级", "完成成人礼", "任意一洞", "另备一张奇喀喀", "渔村巫女（2000，67,62）卖集体羽毛 #13045", "福尔德村内巫女（5001，25,12）卖单人羽毛 #13065"} {
			if !strings.Contains(answer.Text, want) {
				t.Error(q, answer.Text)
			}
		}
		if strings.Contains(answer.Text, "石币") {
			t.Error("offline quote")
		}
	}
	for _, q := range []string{"碧青已完成，缺福尔德羽毛", "MM碧青缺福尔德羽毛", "碧青缺奇喀喀羽毛", "碧青缺福尔德单体羽毛"} {
		if _, ok := travelGuide(q); ok {
			t.Error(q)
		}
	}
}
