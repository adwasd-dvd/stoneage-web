package world

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestAIPlayerNativeTrade(t *testing.T) {
	w, db, g := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "aitrader", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	const initialGold = 5000
	var profile *aiActorProfile
	var itemSlot, aiID, price int
	var initErr error
	w.Do(func() {
		w.RecordAIHistory = true
		initErr = w.LoadAIActors(context.Background(), 1, 2)
		if initErr != nil {
			return
		}
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		p := w.players[id]
		p.char.Gold = initialGold
		profile = w.aiActors.profiles[0]
		n := w.spawnAIActor(profile, p, 1)
		if n == nil {
			return
		}
		aiID = n.id
		def := g.Items[0]
		price = def.Cost
		itemSlot = w.addItem(p.inv, w.newItem(def))
		w.face(p, n)
	})
	if initErr != nil || aiID == 0 || itemSlot < 0 || price <= 0 {
		t.Fatalf("trade fixture failed: actor=%d item=%d price=%d err=%v", aiID, itemSlot, price, initErr)
	}
	open := func() {
		t.Helper()
		cl.take()
		w.Trade(id, "request", 0, 0)
		msg, ok := find[*proto.TradeOpen](cl.take())
		if !ok || msg.ID != aiID {
			t.Fatalf("native trade did not open with the AI: %#v", msg)
		}
	}
	confirm := func() {
		t.Helper()
		w.Trade(id, "lock", 0, 0)
		msg, ok := find[*proto.TradeState](cl.take())
		if !ok || msg.State != "locked" {
			t.Fatalf("AI did not lock: %#v", msg)
		}
		w.Trade(id, "ok", 0, 0)
		w.Trade(id, "ok", 0, 0)
		if _, ok := find[*proto.TradeClose](cl.take()); !ok {
			t.Fatal("trade did not close")
		}
	}
	assertBalances := func(gold, playerItems, actorGold, actorItems int) {
		t.Helper()
		w.Do(func() {
			p, n := w.players[id], w.players[aiID]
			if p.char.Gold != gold || n.char.Gold != actorGold ||
				w.countItem(p, 0) != playerItems || w.countItem(n, 0) != actorItems {
				t.Errorf("incorrect trade result: player gold=%d items=%d; AI gold=%d items=%d",
					p.char.Gold, w.countItem(p, 0), n.char.Gold, w.countItem(n, 0))
			}
		})
		human, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
		if err != nil || human.Gold != gold {
			t.Fatalf("human balance was not committed: %d %v", human.Gold, err)
		}
		raw, err := db.GetKV(context.Background(), profile.key)
		var actor store.Character
		if err != nil || json.Unmarshal([]byte(raw), &actor) != nil || actor.Gold != actorGold {
			t.Fatalf("AI balance was not committed: %d %v", actor.Gold, err)
		}
	}

	payout := max(1, price/3)
	open()
	w.Trade(id, "item", itemSlot, 0)
	offered, ok := find[*proto.TradeGold](cl.take())
	if !ok || offered.Amount != payout {
		t.Fatalf("unexpected AI purchase quote: %#v", offered)
	}
	confirm()
	assertBalances(initialGold+payout, 0, 100-payout, 1)

	open()
	w.Trade(id, "gold", 0, price+1)
	if _, ok := find[*proto.TradeClose](cl.take()); !ok {
		t.Fatal("unexpectedly accepted excess payment")
	}
	assertBalances(initialGold+payout, 0, 100-payout, 1)

	open()
	w.Trade(id, "gold", 0, price)
	item, ok := find[*proto.TradeItem](cl.take())
	if !ok || item.Count != 1 {
		t.Fatalf("AI did not put the quoted item in the trade: %#v", item)
	}
	confirm()
	assertBalances(initialGold+payout-price, 1, 100-payout+price, 0)

	guestChar := newChar(t, db, "aitradeguest", h.Floor, h.X, h.Y)
	guest := &fakeClient{}
	w.Enter(guestChar, guest)
	w.Do(func() {
		p, n := w.players[id], w.players[aiID]
		w.attachCompanion(p, profile)
		w.face(w.players[int(guestChar.ID)], n)
	})
	guest.take()
	w.Trade(int(guestChar.ID), "request", 0, 0)
	if msg, ok := find[*proto.TradeOpen](guest.take()); ok {
		t.Fatalf("a visitor opened trade with another player's companion: %v", msg)
	}
	w.Chat(id, "near", "/companion trade", 0, 1)
	if msg, ok := find[*proto.TradeOpen](cl.take()); !ok || msg.ID != aiID {
		t.Fatalf("the leader could not open trade with their companion: %v", msg)
	}
	w.Trade(id, "item", itemSlot, 0)
	w.Trade(id, "lock", 0, 0)
	w.PartyKick(id, 1)
	if _, ok := find[*proto.TradeClose](cl.take()); !ok {
		t.Fatal("removing the companion did not close the open trade")
	}
	w.Trade(id, "ok", 0, 0)
	assertBalances(initialGold+payout-price, 1, 100-payout+price, 0)
	raw, err := db.GetKV(context.Background(), profile.key)
	var saved aiActorSave
	if err != nil || json.Unmarshal([]byte(raw), &saved) != nil {
		t.Fatalf("read AI history: %v", err)
	}
	trades := slices.DeleteFunc(slices.Clone(saved.History), func(event aiActorMilestone) bool { return event.Kind != "交易" })
	if len(trades) != 2 || !saved.PetCareInitialized {
		t.Fatalf("expected two committed trades and preserved profile data, got %#v", saved.History)
	}
}
