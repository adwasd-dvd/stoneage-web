package world

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"sa/server/internal/data"
)

func isResidentVendorActor(e *entity) bool {
	return e.aiActor != nil && e.aiActor.resident != nil
}

func vendorSaleCopy(e *entity) *entity {
	copy := *e
	copy.inv = cloneInventory(e.inv)
	bag := *e.pets
	copy.pets = &bag
	return &copy
}

// Commit both players' wallets and inventory together whenever an AI
// resident takes part. Human-to-human stalls keep their native save path.
func (w *World) commitResidentVendorSale(buyer, seller, buyerAfter, sellerAfter *entity, entry *vendorEntry, name string, fee int) bool {
	before, after := [2]*entity{buyer, seller}, [2]*entity{buyerAfter, sellerAfter}
	var raw [2]string
	var snapshots [2]aiActorSave
	for i, e := range before {
		next := after[i]
		next.char.Items, next.char.Pets = next.inv.String(), next.pets.String()
		if !isResidentVendorActor(e) {
			continue
		}
		c := next.char
		c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
		s := w.aiActorSnapshotWithPets(e, c, next.pets)
		other := before[1-i]
		kind, receipt := "摊位买入", fmt.Sprintf("摊位:%d:%d:%d", other.char.ID, entry.kind, entry.itemID)
		goods := fmt.Sprintf("item:%d", entry.itemID)
		if entry.pet != nil {
			receipt = fmt.Sprintf("摊位宠物:%d:%d", other.char.ID, entry.pet.TempNo)
			goods = fmt.Sprintf("pet:%d/%v", entry.pet.TempNo, entry.pet.Born)
		}
		points := 0
		v2 := 3.0 // v2 (#552): a stall deal is +3 with a resident, +5 for selling to a human
		if i == 1 && other.aiActor == nil {
			v2 = 5
		}
		s.scoreSnapshot(w.now(), residentScoreEvent{Kind: scoreTrade, Points: v2, Peer: residentHumanPeer(other), Item: goods})
		if i == 1 {
			kind = "摊位售出"
			if s.TradeMerit != nil && entry.price > fee {
				points = s.settleContribution("经济", receipt, 2, w.now())
				s.TradeMerit.Points += points
			}
		}
		if w.RecordAIHistory {
			delta, balance := c.Gold-e.char.Gold, c.Gold
			s.History = appendAIMilestone(s.History, aiActorMilestone{
				At: w.now().Unix(), Kind: kind, Peer: other.name, Points: points,
				GoldDelta: delta, GoldBalance: &balance,
				Text: fmt.Sprintf("%s，成交 %d 石币，税 %d", name, entry.price, fee),
			})
		}
		s.settleBehaviorScore(w.now())
		data, err := json.Marshal(s)
		if err != nil {
			return false
		}
		snapshots[i], raw[i] = s, string(data)
	}
	done := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		switch {
		case raw[0] != "" && raw[1] != "":
			done <- w.db.CommitResidentExchange(ctx, buyer.aiActor.key, raw[0], seller.aiActor.key, raw[1])
		case raw[0] != "":
			c := sellerAfter.char
			done <- w.db.CommitAITrade(ctx, c.ID, c.Gold, c.Items, c.Pets, buyer.aiActor.key, raw[0])
		default:
			c := buyerAfter.char
			done <- w.db.CommitAITrade(ctx, c.ID, c.Gold, c.Items, c.Pets, seller.aiActor.key, raw[1])
		}
	}
	if err := <-done; err != nil {
		w.log.Warn("摊位结算存档失败", "error", err)
		return false
	}
	for i, e := range before {
		if raw[i] != "" {
			e.aiActor.resident.listedSince = clonedListingTimes(e, after[i].inv)
		}
		e.char, e.inv, e.pets = after[i].char, after[i].inv, after[i].pets
		if p := e.aiActor; raw[i] != "" {
			s := snapshots[i]
			p.history, p.resident.behaviorScore = s.History, s.BehaviorScore
			p.char.Gold = e.char.Gold // The settlement already records this exact delta.
			p.resident.contributions = s.Contributions
			p.resident.installScoreBook(s)
			if s.TradeMerit != nil {
				p.resident.tradeMerit = *s.TradeMerit
			}
		}
	}
	return true
}

func (w *World) canResidentOpenVendor(e *entity) bool {
	r := e.aiActor.resident
	return e.floor == r.circuit.villageFloor && !e.busy() && e.party == nil && r.script == nil && !r.returning &&
		!residentHasFreight(e) && e.fs&fsTrade != 0 && !w.now().Before(r.nextVendorOpen)
}

func (w *World) residentVendorStock(e *entity) []vendorEntry {
	entries := make([]vendorEntry, 0, 3)
	if offer := w.residentPetMarketOffer(e); offer != nil {
		entries = append(entries, vendorEntry{kind: 1, slot: offer.slot, price: offer.price})
	}
	// Only gear a player would pay clearly more for than the shop, and only
	// until its listing deadline; the rest goes to the shop (#646).
	for slot := data.EquipSlots; slot < data.ItemSlots && len(entries) < 3; slot++ {
		if _, price, ok := w.residentListable(e, slot); ok && w.residentListingOpen(e, slot) {
			entries = append(entries, vendorEntry{kind: 0, slot: slot, price: price})
		}
	}
	return entries
}

func (w *World) openResidentVendor(e *entity) bool {
	if !w.canResidentOpenVendor(e) {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	if len(w.residentVendorStock(e)) == 0 {
		r.nextVendorOpen = now.Add(8 * time.Minute)
		return false
	}
	if w.residentStallCapReached(e) {
		return false // 摊位已满，不为摆摊白跑
	}
	if ok, walking := w.stepResidentToStallSpot(e); walking {
		return true // 先走到离传送点、NPC 和窄道远一点的空地（#658）
	} else if !ok {
		r.nextVendorOpen = now.Add(2 * time.Minute)
		return false
	}
	r.nextVendorOpen = now.Add(8 * time.Minute)
	active := 0
	for _, other := range w.floors[e.floor] {
		if other.stall == nil {
			continue
		}
		if other.x == e.x && other.y == e.y {
			return false
		}
		if isResidentVendorActor(other) {
			active++
		}
	}
	if active >= 4 {
		return false
	}
	if _, warp := w.game.WarpAt(e.floor, e.x, e.y); warp {
		return false
	}
	var kinds, slots, prices []int
	for _, v := range w.residentVendorStock(e) {
		kinds, slots, prices = append(kinds, v.kind), append(slots, v.slot), append(prices, v.price)
	}
	if len(kinds) == 0 {
		return false
	}
	w.vendorSet(e, "闲置宠装", kinds, slots, prices)
	if e.stall == nil {
		return false
	}
	r.vendorUntil = now.Add(90 * time.Second)
	e.aiActor.goal = "摆摊出售闲置宠物和装备"
	w.recordAIProfile(e.aiActor, "摆摊", fmt.Sprintf("开张，挂出 %d 项商品", len(e.stall.entries)))
	if w.residentBBSEnabled() {
		e.stall.ad = &residentStallAd{due: now.Add(15 * time.Second)}
	}
	w.saveAIActor(e)
	return true
}

func (w *World) residentVendorBrowseBlock(e *entity, now time.Time) string {
	r := e.aiActor.resident
	switch {
	case e.floor != r.circuit.villageFloor:
		return "当前村不是常规逛摊所在村"
	case e.busy() || e.party != nil || r.returning || r.script != nil || residentHasFreight(e):
		return "当前正组队、返程或处理其他事务"
	case e.aiActor.owner != nil || e.assistTask != nil || r.prepTrip != nil || r.afterSupply != nil ||
		w.residentTripCommitment(e) != "" || activeWalkGear(e).item != nil:
		return "正在执行行程"
	case w.fundedQuestInVillage(e) || r.earnGoal != nil && now.Before(r.earnGoal.Until) ||
		r.intent.Goal == "quest" && now.Before(r.intent.Until) || r.intent.heroFeather != nil ||
		r.intent.heroReload != nil || r.intent.genou != nil || r.intent.genouReload != nil:
		return "为任务保留行程和石币"
	case now.Before(r.nextVendorBuy):
		return "逛摊复查尚在冷却"
	}
	return ""
}

func (w *World) shopResidentVendors(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if w.residentVendorBrowseBlock(e, now) != "" {
		return false
	}
	r.nextVendorBuy = now.Add(15 * time.Second)
	budget := w.residentDiscretionaryGold(e)
	if budget <= 0 {
		return false
	}
	var seller *entity
	buyIndex, bestDist, bestPrice, maxSteps := -1, 0, 0, 0
	for _, other := range w.floors[e.floor] {
		steps := w.residentVendorPathLimit(e, other, now)
		if steps == 0 {
			continue
		}
		distance := chebyshev(e, other)
		ad := other.stall.ad
		for i, entry := range other.stall.entries {
			if entry.sold || entry.price <= 0 || entry.price > budget ||
				seller != nil && (distance > bestDist || distance == bestDist &&
					(entry.price > bestPrice || entry.price == bestPrice && other.id >= seller.id)) {
				continue
			}
			if other.char.Gold+entry.price > maxGold(other.char.Trans) || !w.residentVendorWorthBuying(e, other, entry) ||
				ad != nil && ad.post != nil && residentOwnsStallUpgrade(e, entry) {
				continue
			}
			seller, buyIndex, bestDist, bestPrice, maxSteps = other, i, distance, entry.price, steps
		}
	}
	if seller == nil {
		return false
	}
	ad := seller.stall.ad
	advertised := ad != nil && ad.post != nil
	if advertised && ad.steps == nil {
		ad.steps = make(map[string]int)
	}
	key := e.aiActor.key
	if bestDist > 1 {
		goal := aiWaypoint{x: seller.x, y: seller.y, radius: 1}
		if len(w.searchAIResidentPath(e, e.x, e.y, goal, maxSteps)) == 0 {
			if advertised {
				ad.steps[key] = residentAdSteps
			}
			return false
		}
		x, y := e.x, e.y
		w.walkAIResident(e, goal)
		if advertised {
			if x == e.x && y == e.y {
				ad.steps[key] = residentAdSteps
				return false
			}
			ad.steps[key]++
		}
		r.nextVendorBuy = now
		e.aiActor.goal = "逛摊补充装备或战宠"
		if advertised {
			e.aiActor.goal = "按交易公告前往摊位"
		}
		return true
	}
	if advertised {
		ad.steps[key] = residentAdSteps
	}
	e.aiActor.goal = "逛摊补充装备或战宠"
	w.face(e, seller)
	w.vendorOpen(e)
	if e.buying != seller {
		w.vendorLeave(e)
		return false
	}
	gold := e.char.Gold
	w.vendorBuy(e, []int{buyIndex})
	w.vendorLeave(e)
	return e.char.Gold < gold
}

func vendorPetOffer(seller *entity, entry vendorEntry) *residentPetOffer {
	pet := seller.pets.Pets[entry.slot]
	if pet == nil || pet != entry.pet || pet.HP <= 0 || pet.Away || pet.Guard {
		return nil
	}
	return &residentPetOffer{slot: entry.slot, pet: pet, price: entry.price}
}

func (w *World) residentVendorWorthBuying(buyer, seller *entity, entry vendorEntry) bool {
	if entry.kind == 1 {
		offer := vendorPetOffer(seller, entry)
		return offer != nil && w.residentPetWorthBuying(buyer, offer)
	}
	item := seller.inv[entry.slot]
	def := w.itemDef(item)
	if def == nil || w.freeBagSlots(buyer) < 2 || item.ID != entry.itemID || item.count() != entry.pile ||
		def.DropAtLogout || def.VanishDrop || item.QuestReward {
		return false
	}
	slot := residentGearSlot(buyer, def, w.residentItemValue)
	if slot < 0 || w.canEquip(buyer, item, slot) != nil {
		return false
	}
	gain := w.residentItemValue(item) - w.residentItemValue(buyer.inv[slot])
	return gain >= 5 && entry.price <= max(def.Cost, 60+8*gain)
}
