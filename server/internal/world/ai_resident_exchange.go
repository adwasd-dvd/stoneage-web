package world

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"sa/server/internal/data"
)

// Try a spare equipment exchange only if both characters can use what they
// receive. A gift is available when a willing donor has a substantial spare
// upgrade and the recipient cannot afford normal shopping.
func (w *World) stepResidentGearExchange(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if activeWalkGear(e).item != nil || e.floor != r.circuit.villageFloor || e.party != nil || e.fs&fsTrade == 0 || now.Before(r.nextGearExchange) {
		return false
	}
	r.nextGearExchange = now.Add(2 * time.Minute)
	var peer *entity
	var offer, counter int
	for _, other := range w.floors[e.floor] {
		if other == e || other.aiActor == nil || other.aiActor.resident == nil || other.party != nil ||
			other.busy() || activeWalkGear(other).item != nil || other.hidden() || other.fs&fsTrade == 0 || chebyshev(e, other) > 1 ||
			peer != nil && other.id >= peer.id {
			continue
		}
		give, gain := w.residentGearForPeer(e, other)
		if give < 0 {
			continue
		}
		take, received := w.residentGearForPeer(other, e)
		if take >= 0 && (gain > 3*received || received > 3*gain) {
			continue
		}
		if take < 0 && (gain < 10 || w.residentDiscretionaryGold(other) >= 60 ||
			r.disposition.Sociability < 3 && r.familiarity(other.aiActor.key) < 2) {
			continue
		}
		peer, offer, counter = other, give, take
	}
	if peer == nil {
		return false
	}
	t := &trade{aiGear: true, sides: [2]*tradeSide{{e: e}, {e: peer}}}
	a, b := t.sides[0], t.sides[1]
	if !w.tradePut(a, b, "item", offer, 0) || counter >= 0 && !w.tradePut(b, a, "item", counter, 0) || !w.tradeSwap(t) {
		return false
	}
	peer.aiActor.resident.nextGearExchange = r.nextGearExchange
	w.equipResidentLoot(peer)
	w.equipResidentLoot(e)
	w.sendInventory(e)
	w.sendInventory(peer)
	return true
}

func (w *World) residentGearForPeer(giver, peer *entity) (slot, gain int) {
	slot = -1
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := giver.inv[i]
		if it == nil || it.count() != 1 || w.residentSpareGear(giver, i) == nil {
			continue
		}
		def := w.aiTradeItem(giver, i)
		if def == nil || def.DropAtLogout {
			continue
		}
		target := residentGearSlot(peer, def, w.residentItemValue)
		if target < 0 || w.canEquip(peer, it, target) != nil {
			continue
		}
		if value := w.residentItemValue(it) - w.residentItemValue(peer.inv[target]); value >= 5 && value > gain {
			slot, gain = i, value
		}
	}
	return slot, gain
}

func (w *World) persistResidentGearTrade(a, b *tradeSide, invA, invB *inventory) bool {
	now := w.now()
	sides, invs := [2]*tradeSide{a, b}, [2]*inventory{invA, invB}
	var snapshots [2]aiActorSave
	var raw [2][]byte
	for i, side := range sides {
		other := sides[1-i]
		e := side.e
		c := e.char
		c.Items, c.Floor, c.X, c.Y, c.Dir = invs[i].String(), e.floor, e.x, e.y, e.dir
		s := w.aiActorSnapshot(e, c)
		kind, text, points := "交易", "互换可用的备用装备", 3
		if len(b.items) == 0 {
			kind, text, points = "赠送", "赠送一件对方可用的备用装备", 3
			if i == 1 {
				text, points = "收到一件可用的备用装备", 0
			}
		}
		item := a.e.inv[a.items[0][0]]
		receipt := fmt.Sprintf("装备:%d:%d", other.e.char.ID, item.ID)
		v2 := 3.0 // v2 (#552): a resident trade or gift is +3; receiving a gift earns nothing
		if len(b.items) == 0 && i == 1 {
			v2 = 0
		}
		s.scoreSnapshot(now, residentScoreEvent{Kind: scoreTrade, Points: v2, Peer: other.e.aiActor.key, Item: fmt.Sprintf("item:%d", item.ID)})
		points = s.settleContribution("经济", receipt, points, now)
		s.TradeMerit.Points += points
		s.rememberResidentExchange(other.e.aiActor.key, now)
		if w.RecordAIHistory {
			s.History = appendAIMilestone(s.History, aiActorMilestone{At: now.Unix(), Kind: kind, Text: text, Peer: other.e.name, Points: points})
		}
		s.settleBehaviorScore(now)
		data, err := json.Marshal(s)
		if err != nil {
			return false
		}
		snapshots[i], raw[i] = s, data
	}
	first, second := a.e.aiActor.key, b.e.aiActor.key
	done := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		done <- w.db.CommitResidentExchange(ctx, first, string(raw[0]), second, string(raw[1]))
	}
	if err := <-done; err != nil {
		w.log.Warn("保存居民装备交换失败", "error", err)
		return false
	}
	for i, side := range sides {
		p, state := side.e.aiActor, snapshots[i]
		p.history = state.History
		p.resident.tradeMerit = *state.TradeMerit
		p.resident.installScoreBook(state)
		p.resident.contacts, p.resident.contributions = state.Contacts, state.Contributions
		p.resident.behaviorScore = state.BehaviorScore
	}
	return true
}
