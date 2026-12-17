package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/data"
)

const marlonFeather = "feather:3400"

// Short-lived authority for a particular home counter, party of pets and ticket.
// Recompute before each transaction. An empty slot never authorizes a new deposit.
type marlonPreparation struct {
	home   int
	x, y   int
	pets   [2]*Pet
	ticket *Item
	offer  residentSupplyPurchase
	fee    int
	until  time.Time
}

func (w *World) planMarlonDeparture(e *entity) (marlonPreparation, bool) {
	r := e.aiActor.resident
	c := r.circuit
	var q marlonPreparation
	// Away from home a Fooba hand-in can lead straight to Marlon.
	// Never use the home circuit to buy a ticket or deposit a pet here.
	away := fromUli(e.floor) && w.hasItem(e, 1264)
	if away && (e.pets.freeCount() < 2 || noWarpFloors[e.floor] || w.marlonFlightGap(e) != "") {
		return q, false
	}
	if !w.aiActors.adaptiveTraining || e.aiActor.owner != nil || e.party != nil || e.busy() || c == nil || (!away && e.floor != c.villageFloor && (r.marlonPrep == nil || e.floor != c.petShopFloor)) ||
		r.marlon != nil || r.captureStorage != nil || r.nativeRouteID != "" || r.trainingRoute != nil ||
		e.bus != nil || residentHasFreight(e) || w.automaticWarpBlocked(e) || (!away && noWarpFloors[c.villageFloor]) ||
		e.char.Level < 30 || e.char.Charm < 50 || w.now().Before(r.nextTravel) || w.now().Before(r.nextMarlon) {
		return q, false
	}
	q.home = c.villageFloor
	if away {
		q.home = e.floor
	}
	landing, bag := *e, *e.pets
	landing.pets = &bag
	landing.floor = 3400
	need := max(0, 2-bag.freeCount())
	if need > 0 {
		if len(bag.Pool)+need > poolLimit(e) || w.residentPetStorageClerk(e) == nil || w.now().Before(r.nextBackupStorage) {
			return q, false
		}
		q.fee = petPoolCost(e)
		for k := 0; k < need; k++ {
			best := -1
			for i, p := range bag.Pets {
				if w.residentPetSaleProtected(&landing, i) || marlonPet(p) || p.AutoSwap || p.Rare > 0 || p.Trans != 0 || p.Fused != 0 || p.Level*2 >= e.char.Level {
					continue
				}
				if best < 0 || p.Level < bag.Pets[best].Level {
					best = i
				}
			}
			if best < 0 {
				return q, false
			}
			q.pets[k] = bag.Pets[best]
			bag.Pets[best] = nil
		}
	}
	budget := w.residentDiscretionaryGold(e) - need*q.fee
	// Preview the roster and bag *after* travel. Only a last feather frees its slot.
	slot, ticket := w.residentScriptNamedItem(e, marlonFeather)
	q.ticket = ticket
	if ticket != nil && ticket.count() == 1 {
		inv := *e.inv
		inv[slot] = nil
		landing.inv = &inv
	}
	if budget < 0 || !w.marlonReady(&landing) {
		return q, false
	}

	def := w.itemDef(q.ticket)
	if q.ticket == nil {
		q.offer = w.residentFeatherOffer(e, q.home, marlonFeather, budget)
		if q.offer.shop == nil || q.offer.good.fame > 0 {
			return q, false
		}
		def = q.offer.good.def
	}
	if def == nil || def.UseFunc != "ITEM_useWarp" {
		return q, false
	}
	args := strings.Fields(def.Argument)
	if len(args) < 4 || data.Atoi(args[1]) != 3400 {
		return q, false
	}
	q.x, q.y = data.Atoi(args[2]), data.Atoi(args[3])
	landing.x, landing.y = q.x, q.y
	return q, w.residentWalkable(&landing, landing.x, landing.y)
}

// Recheck the first walk before spending. A walkable landing can be surrounded.
func (w *World) marlonApproachOpen(e *entity, q marlonPreparation) bool {
	landing := *e
	landing.floor, landing.x, landing.y = 3400, q.x, q.y
	door := marlonFirstDoor(w.hasItem(e, 2456))
	return w.marlonExitOpen(&landing, door)
}

func (w *World) marlonExitOpen(e *entity, door aiWaypoint) bool {
	warp, ok := w.game.WarpAt(e.floor, door.x, door.y)
	return ok && !w.blockedByGround(e.floor, door.x, door.y) && warp.ToFloor == door.exitFloor && warp.Free == "" && (door.reached(e.x, e.y) || len(w.aiResidentPath(e, door)) != 0)
}

func (w *World) beginMarlonDeparture(e *entity) bool {
	r := e.aiActor.resident
	if r.marlonPrep != nil {
		return false
	}
	q, ok := w.planMarlonDeparture(e)
	if !ok || !w.marlonApproachOpen(e, q) {
		return false
	}
	// Check both village legs before committing the first storage fee.
	if q.pets[0] != nil {
		door := r.circuit.enterPetShop[r.doorOffset]
		if !door.reached(e.x, e.y) && len(w.aiResidentPath(e, door)) == 0 {
			return false
		}
	}
	if shop := q.offer.shop; shop != nil {
		goal := residentCounter(shop)
		if !goal.reached(e.x, e.y) && len(w.aiResidentPath(e, goal)) == 0 {
			return false
		}
	}
	q.until = w.now().Add(3 * time.Minute)
	r.marlonPrep = &q
	return w.stepMarlonDeparture(e)
}

func (w *World) stepMarlonDeparture(e *entity) bool {
	r := e.aiActor.resident
	trip := r.marlonPrep
	if trip == nil {
		return false
	}
	stop := func(why string) bool {
		r.marlonPrep = nil
		r.path = nil
		r.nextMarlon = w.now().Add(5 * time.Minute)
		e.aiActor.goal = why
		w.recordAIProfile(e.aiActor, "马伦出发准备", why)
		return true
	}
	q, ok := w.planMarlonDeparture(e)
	if !ok || !w.now().Before(trip.until) || q.home != trip.home || q.ticket != trip.ticket || q.offer != trip.offer {
		return stop("出发条件变化，暂停寄放和购票")
	}
	if pet := q.pets[0]; pet != nil {
		if q.pets != trip.pets || q.fee != trip.fee {
			return stop("寄放候选或费用变化，暂停准备")
		}
		for slot, p := range e.pets.Pets {
			if p != pet {
				continue
			}
			e.aiActor.goal = "马伦出发前寄放闲宠"
			if e.floor == r.circuit.petShopFloor && residentCounter(w.residentPetStorageClerk(e)).reached(e.x, e.y) {
				if !w.marlonExitOpen(e, r.circuit.leavePetShop[r.doorOffset]) {
					return stop("宠物店出口受阻，暂停寄放")
				}
				if !w.marlonApproachOpen(e, q) {
					return stop("奇喀喀通路受阻，暂停寄放")
				}
			}
			stored, why := w.residentPetPoolStep(e, slot)
			if why != "" {
				return stop(why)
			}
			if stored {
				trip.pets = [2]*Pet{trip.pets[1]}
				w.recordAIProfile(e.aiActor, "马伦出发准备", fmt.Sprintf("寄放%s，支付 %d 石币", pet.displayName(), q.fee))
				w.saveAIActor(e)
			}
			return true
		}
		return stop("原宠已不在栏内")
	}
	// Once enough slots are free, retire any remaining deposit permission.
	trip.pets = [2]*Pet{}
	if e.floor == r.circuit.petShopFloor {
		w.walkAIResident(e, r.circuit.leavePetShop[r.doorOffset])
		return true
	}
	if shop := q.offer.shop; shop != nil {
		goal := residentCounter(shop)
		if !goal.reached(e.x, e.y) {
			e.aiActor.goal = "购买奇喀喀村羽毛"
			w.walkAIResident(e, goal)
			return true
		}
		if !w.marlonApproachOpen(e, q) {
			return stop("奇喀喀通路受阻，暂停购票")
		}
		w.face(e, shop)
		for i, good := range w.buyerShopGoods(e, shop) {
			if good != q.offer.good {
				continue
			}
			if !w.shopBuy(e, shop, fmt.Sprintf("%d|1", i+1)) {
				break
			}
			w.recordAIProfile(e.aiActor, "马伦出发准备", fmt.Sprintf("购买奇喀喀村羽毛，支付 %d 石币", good.price))
			_, trip.ticket = w.residentScriptNamedItem(e, marlonFeather)
			trip.offer = residentSupplyPurchase{}
			if trip.ticket == nil {
				return stop("未找到购买的羽毛，暂停出发")
			}
			return true
		}
		return stop("羽毛报价变化或未成交，暂停出发")
	}
	slot, it := w.residentScriptNamedItem(e, marlonFeather)
	if it == nil || it != q.ticket {
		return stop("羽毛变化，暂停出发")
	}
	if !w.marlonApproachOpen(e, q) {
		return stop("奇喀喀通路受阻，保留羽毛")
	}
	w.useWarp(e, slot, w.itemDef(it))
	if e.floor != 3400 {
		return stop("未抵达奇喀喀村，暂停出发")
	}
	r.marlonPrep = nil
	r.path = nil
	w.recordResidentTravel(e, "使用羽毛抵达奇喀喀村，继续马伦委托")
	if !w.startMarlon(e) || r.marlon == nil {
		return stop("到村后条件变化，暂停马伦委托")
	}
	return true
}
