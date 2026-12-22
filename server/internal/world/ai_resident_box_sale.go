package world

import "time"

type residentBoxSale struct {
	shop        *entity
	slot, price int
}

func sameBoxSale(a, b *residentBoxSale) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// Native gift boxes create a pet without a catcher. An absent owner by
// itself is never sufficient evidence: require the ordinary box's one-level
// enemy, its original skills and appearance, plus five measured growth steps.
func (w *World) ordinaryBoxProspect(p *Pet) bool {
	if p == nil || p.Owner != 0 || p.GetLevel != 0 || p.Level != 6 || !measuredResidentGrowth(p) || w.game.Battle == nil {
		return false
	}
	template := w.game.Battle.Temps[p.TempNo]
	enemy := w.game.Battle.Enemies[p.EnemyID]
	if template == nil || enemy == nil || enemy.TempNo != p.TempNo || enemy.LvMin != 1 || enemy.LvMax != 1 || p.Name != enemy.Name || p.Sprite != template.Image || p.Skills != template.Skills {
		return false
	}
	for _, id := range []int{25824, 25844, 25847, 26037, 26039} {
		for _, candidate := range w.petBoxEnemies(w.game.Items[id]) {
			if candidate == enemy {
				return true
			}
		}
	}
	return false
}

// Only the weakest redundant prospect can finance storage. Retain the better
// one, any standout grower, and never use the last compatible mount.
func (w *World) quoteResidentBoxSale(e *entity) *residentBoxSale {
	r := e.aiActor.resident
	if e.aiActor.commission.ID != 0 || r.disposition.Style == "养宠" || (!r.training.gateLayover && r.intent.Goal != "train") || e.pets.freeCount() != 0 || w.residentDiscretionaryGold(e) >= petPoolCost(e) || poolFree(e) < 0 {
		return nil
	}
	lo, hi := -1, 0
	weakest := 0
	for i, p := range e.pets.Pets {
		if !w.ordinaryBoxProspect(p) || !w.residentPetBufferSpare(e, i) || w.residentFusionWantsParent(e, p) {
			continue
		}
		ext := w.petExt(p)
		if len(ext.Real) != 4 || len(ext.Grow) != 4 {
			continue
		}
		score := visiblePetGrowthValue(ext.Real)
		hi = max(hi, score)
		if score*100 >= visiblePetGrowthValue(ext.Grow)*105 || e.pets.Ride < 0 && w.game.Ride != nil && w.mountSprite(e, w.petSprite(p)) != 0 {
			continue
		}
		if lo < 0 || score < weakest {
			lo, weakest = i, score
		}
	}
	if lo < 0 || weakest >= hi {
		return nil
	}
	shop := w.residentPetBuyer(e, r.circuit.petShopFloor, lo, false)
	if shop == nil {
		return nil
	}
	price := w.petSellCost(e, shop, e.pets.Pets[lo])
	if price+e.char.Gold < w.residentProtectedGold(e)+petPoolCost(e) {
		return nil
	}
	return &residentBoxSale{shop, lo, price}
}

func (w *World) stepResidentBoxSale(e *entity, t *residentPetBufferTrip) bool {
	r := e.aiActor.resident
	sale := t.sale
	if e.floor == r.circuit.villageFloor {
		w.walkAIResident(e, r.circuit.enterPetShop[r.doorOffset])
		return true
	}
	counter := residentCounter(sale.shop)
	if !counter.reached(e.x, e.y) {
		w.walkAIResident(e, counter)
		return true
	}
	before := e.char.Gold
	w.face(e, sale.shop)
	w.petSell(e, sale.shop, sale.slot)
	if e.pets.Pets[sale.slot] != nil || e.char.Gold-before != sale.price {
		t.leaving = true
		r.nextBackupStorage = w.now().Add(5 * time.Minute)
		return true
	}
	if r.freshCapture == t.roster[sale.slot] {
		r.freshCapture = nil
	}
	t.roster[sale.slot], t.sale = nil, nil
	w.recordAIProfile(e.aiActor, "出售", "出售比较后落选的盒装幼宠，预留治疗及寄放费用")
	w.saveAIActor(e)
	// Recompute before paying. There is now only one vacancy to fill.
	plan, _ := w.residentPetBufferPlan(e)
	t.spare = plan.spare
	return true
}
