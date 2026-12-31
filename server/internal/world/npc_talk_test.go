package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// The fixture uses the real World dispatcher and NPC handlers, but no map
// assets. A separate pack-backed test must prove the live counter is walkable.
func npcTalkFixture2799() (*World, *entity, *entity, *entity, *fakeClient, *fakeClient, *time.Time) {
	now := time.Unix(100, 0)
	client, neighbor := &fakeClient{}, &fakeClient{}
	p := &entity{id: 1, floor: 2000, x: 69, y: 63, dir: 1, client: client, visible: map[int]bool{42: true, 43: true}}
	p.char.Gold = 437
	p.inv = &inventory{}
	shop := &entity{id: 42, floor: 2000, x: 71, y: 63, dir: 5, name: fishingDepartmentStore, npc: &data.NPC{
		Floor: 2000, Name: fishingDepartmentStore, Source: "scipt_plus/test2nd/test2nd.create", Function: "ItemShop",
		Arg: "EVENT|main_msg:买卖|buy_msg:hi|other_msg:走私的|hint_msg:仅提示|sellonly_msg:活动说明|ItemList:123",
	}}
	other := &entity{id: 43, floor: 2000, x: 71, y: 64, dir: 1, npc: &data.NPC{Function: "TrainingTransport"}}
	bystander := &entity{id: 2, floor: 2000, x: 68, y: 63, client: neighbor, visible: map[int]bool{1: true}}
	w := &World{now: func() time.Time { return now }, rnd: rand.New(rand.NewPCG(1, 1)), game: &data.Game{
		FishingMarket: &data.FishingMarket{}, Items: map[int]*data.ItemDef{
			123: {ID: 123, Name: "测试商品", Cost: 49}, smartBean6Item: {ID: smartBean6Item, Name: "真人专属"},
		},
	}, players: map[int]*entity{1: p, 2: bystander}, floors: map[int]map[int]*entity{
		2000: {1: p, 2: bystander, 42: shop, 43: other},
	}}
	return w, p, shop, other, client, neighbor, &now
}

func npcTalkPackets2799(msgs []proto.Message) []proto.Message {
	var out []proto.Message
	for _, m := range msgs {
		switch m.(type) {
		case *proto.NpcTalk, *proto.NpcWindow, *proto.ShopWindow, *proto.ChatMsg, *proto.EnterFloor:
			out = append(out, m)
		}
	}
	return out
}

func TestTargetedShopTalk2799(t *testing.T) {
	for _, tc := range []struct {
		name, text, wantMode, wantSay string
	}{
		{"legacy", "", "menu", ""},
		{"counter_hi", "hi", "buy", ""},
		{"hint_only", "走私的", "", "仅提示"},
		{"event_fallback", "陌生词", "", "活动说明"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, p, n, _, cl, observer, _ := npcTalkFixture2799()
			before := *p.inv
			w.talkFromClient(p, n.id, tc.text)
			msgs := npcTalkPackets2799(cl.take())
			if len(msgs) != 1 || p.char.Gold != 437 || *p.inv != before || p.dir != 5 {
				t.Fatalf("wrong talk effects: %v; gold=%d dir=%d", msgs, p.char.Gold, p.dir)
			}
			if tc.wantMode != "" {
				m, ok := msgs[0].(*proto.ShopWindow)
				if !ok || m.ID != n.id || m.Mode != tc.wantMode || p.window == nil || p.window.npc != n.id {
					t.Fatalf("wrong target or shop window: %#v", msgs[0])
				}
				if tc.wantMode == "buy" && (len(m.Items) != 2 || m.Items[0].Name != "测试商品" || m.Items[0].Price != 49 || m.Items[1].Price != smartBean6Price) {
					t.Fatalf("catalog or price changed: %#v", m.Items)
				}
			} else if m, ok := msgs[0].(*proto.NpcTalk); !ok || m.ID != n.id || m.Text != tc.wantSay || p.window != nil {
				t.Fatalf("want one private hint and no window, got %#v", msgs[0])
			}
			if msgs := npcTalkPackets2799(observer.take()); len(msgs) != 0 {
				t.Fatalf("targeted words reached a bystander: %v", msgs)
			}
		})
	}
	t.Run("resident_keeps_same_catalog_exclusion", func(t *testing.T) {
		w, p, n, _, cl, _, _ := npcTalkFixture2799()
		p.aiActor = &aiActorProfile{}
		r := w.talkToNPC(p, n.id, "hi")
		m, _ := find[*proto.ShopWindow](cl.take())
		if !r.Window || m == nil || len(m.Items) != 1 || m.Items[0].Name != "测试商品" {
			t.Fatalf("resident gained human goods or lost native window: %+v %+v", r, m)
		}
	})
}

func TestTargetedTalkDoesNotReachNeighbors2799(t *testing.T) {
	for _, tc := range []struct{ name, word string }{{"neighbor_exact_keyword", "送我练级"}, {"neighbor_talks_without_keyword", "hi"}} {
		t.Run(tc.name, func(t *testing.T) {
			w, p, shop, other, cl, observer, _ := npcTalkFixture2799()
			if tc.word == "hi" {
				shop.npc.Arg = strings.Replace(shop.npc.Arg, "buy_msg:hi", "buy_msg:购买", 1)
				other.npc.Function, other.npc.Args, other.x, other.y = "WindowHealer", []string{"", "", "", "2"}, 70, 63
			}
			// Positive control: same text via the actual nearby Chat branch.
			w.chatLocked(p.id, "near", tc.word, 0, 1)
			var neighborAnswered bool
			for _, m := range cl.take() {
				switch v := m.(type) {
				case *proto.NpcTalk:
					neighborAnswered = neighborAnswered || v.ID == other.id
				case *proto.NpcWindow:
					neighborAnswered = neighborAnswered || v.ID == other.id
				}
			}
			if msg, _ := find[*proto.ChatMsg](observer.take()); !neighborAnswered || msg == nil || msg.Text != tc.word {
				t.Fatal("nearby positive control did not reach the neighbor and the bystander")
			}
			p.window = nil // restore the starting condition after the positive control
			w.talkFromClient(p, shop.id, tc.word)
			msgs := npcTalkPackets2799(cl.take())
			if len(msgs) != 1 {
				t.Fatalf("want just the shop's response, got %v", msgs)
			}
			if m, ok := msgs[0].(*proto.NpcTalk); !ok || m.ID != shop.id || m.Text != "活动说明" || p.window != nil || p.char.Gold != 437 || p.moveEpoch != 0 {
				t.Fatalf("neighbor or wrong native action: %#v", msgs[0])
			}
			if msgs := npcTalkPackets2799(observer.take()); len(msgs) != 0 {
				t.Fatalf("targeted words leaked to bystander: %v", msgs)
			}
		})
	}
}

func TestTargetedTalkRejectsAndReports2799(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*entity, *entity)
	}{
		{"off_axis_at_two", func(p, _ *entity) { p.y++ }},
		{"three_tiles", func(p, _ *entity) { p.x-- }},
		{"other_floor", func(_, n *entity) { n.floor-- }},
		{"hidden", func(_, n *entity) { n.sprite = timeManHidden }},
		{"battle", func(p, _ *entity) { p.fight = &fight{} }},
		{"battle_final_screen", func(p, _ *entity) { p.battleScreenUntil = time.Unix(101, 0) }},
		{"muted", func(p, _ *entity) { p.muteUntil = time.Unix(101, 0) }},
		{"shop_already_open", func(p, n *entity) { p.window = &npcWindow{npc: n.id, kind: "shop"} }},
		{"unseen", func(p, n *entity) { delete(p.visible, n.id) }},
		{"replaced_target", func(_, n *entity) { n.npc = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, p, n, _, cl, _, _ := npcTalkFixture2799()
			tc.mutate(p, n)
			old := p.window
			w.talkFromClient(p, n.id, "hi")
			if msgs := npcTalkPackets2799(cl.take()); len(msgs) != 0 || p.window != old || p.char.Gold != 437 {
				t.Fatalf("refusal created a response or overwrote state: %v", msgs)
			}
		})
	}
	t.Run("mixed_and_directed_duplicates", func(t *testing.T) {
		for _, order := range [][2]string{{"hi", "hi"}, {"hi", ""}, {"", "hi"}} {
			w, p, n, _, cl, _, now := npcTalkFixture2799()
			w.talkFromClient(p, n.id, order[0])
			if m := npcTalkPackets2799(cl.take()); len(m) != 1 {
				t.Fatalf("first click did not work: %v", m)
			}
			p.window = nil // the gap must hold even without a window
			*now = now.Add(500 * time.Millisecond)
			w.talkFromClient(p, n.id, order[1])
			if m := npcTalkPackets2799(cl.take()); len(m) != 0 {
				t.Fatalf("duplicate fired at exactly 500 ms (%q): %v", order, m)
			}
			*now = now.Add(time.Millisecond)
			w.talkFromClient(p, n.id, order[1])
			if m := npcTalkPackets2799(cl.take()); len(m) != 1 {
				t.Fatalf("deliberate new click at 501 ms did not work: %v", m)
			}
		}
	})
	t.Run("old_window_no_response_and_one_shot", func(t *testing.T) {
		w, p, n, other, cl, _, _ := npcTalkFixture2799()
		old := &npcWindow{npc: other.id}
		p.window = old
		if got := w.talkToNPC(p, n.id, ""); got != (npcTalkResult{}) || p.window != old {
			t.Fatalf("old unrelated window counted: %+v", got)
		}
		p.window = nil
		n.npc.Function, n.npc.Text = "TownPeople", ""
		if got := w.talkToNPC(p, n.id, ""); got != (npcTalkResult{Dispatched: true}) || len(npcTalkPackets2799(cl.take())) != 0 {
			t.Fatalf("dispatch or turning counted as a response: %+v", got)
		}
		n.npc.Text = "真实答话"
		if got := w.talkToNPC(p, n.id, ""); got != (npcTalkResult{Dispatched: true, Text: true}) {
			t.Fatalf("TownPeople direct reply not observed: %+v", got)
		}
		cl.take()
		n.x--
		n.npc.Function = "SignBoard"
		if got := w.talkToNPC(p, n.id, ""); got != (npcTalkResult{Dispatched: true, Notice: true}) || p.window != nil {
			t.Fatalf("one-shot notice became a durable window or was missed: %+v", got)
		}
	})
}
