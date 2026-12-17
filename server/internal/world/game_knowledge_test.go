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
		if len(refs) != 4 {
			t.Error("counters", len(refs))
		}
		for _, f := range refs {
			key := "#" + strconv.Itoa(f.ItemID)
			hits := brain.QueryGuide(key)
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
