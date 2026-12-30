package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// A resident checks a program's requirements before it starts it (#530 phase
// 3): whatever is missing and has a known remedy is prepared first (缺什么补
// 什么); a shortfall without one skips the program, with the reason kept in
// the resident's history, instead of starting and failing on the way.
type residentScriptRemedyKind string

const (
	remedyBuy       residentScriptRemedyKind = "buy" // the cheapest shop on this map, else in the home village
	remedyStock     residentScriptRemedyKind = "stock"
	remedyWithdraw  residentScriptRemedyKind = "withdraw"  // the item storage counter on this map
	remedySwapPet   residentScriptRemedyKind = "swap_pet"  // a carried pet that meets the requirement
	remedyClinic    residentScriptRemedyKind = "clinic"    // return to town for treatment and supplies
	remedyPractice  residentScriptRemedyKind = "practice"  // a short Abu stint for pet level or loyalty
	remedySell      residentScriptRemedyKind = "sell"      // sell bag junk at a shop for free bag slots (or for gold, #683)
	remedyTrip      residentScriptRemedyKind = "trip"      // fly to another village, buy, fly back (#683)
	remedyTransport residentScriptRemedyKind = "transport" // the training transport instead of a feather (#683)
)

type residentScriptRemedy struct {
	stockProgram *activities.Script // only for the balance after a verified storage trip
	kind         residentScriptRemedyKind
	shortfall    scriptShortfall
	npc          *entity
	good         shopGood
	count        int
	petSlot      int
	practice     residentAbuPractice
	// remedySell: the piles planned for sale and what the goal keeps.
	sell []*Item
	keep []activities.ContractItem
	// The option's gold and estimated minutes (prep_planner.go), the trip
	// in another village, the transport stop, and for a sale made for gold
	// what it brings.
	gold    int
	minutes float64
	trip    *prepTrip
	stop    trainingTransportStop
	earn    int
}

func (r residentScriptRemedy) describe() string {
	switch r.kind {
	case remedyStock:
		return "到渔村道具寄放店整理背包并取回任务物资"
	case remedyBuy:
		return fmt.Sprintf("到「%s」买「%s」×%d（%d 石币）", r.npc.name, r.good.def.Name, r.count, r.count*r.good.price)
	case remedyWithdraw:
		return fmt.Sprintf("到「%s」取回寄放的「%s」", r.npc.name, r.shortfall.Item.Label())
	case remedySwapPet:
		return "换上符合条件的宠物"
	case remedyClinic:
		return "回村治疗宠物并补给"
	case remedyPractice:
		return fmt.Sprintf("在阿布补练宠物到 Lv.%d", r.practice.target)
	case remedySell:
		if r.earn > 0 {
			return fmt.Sprintf("到「%s」卖掉 %d 堆杂物，换约 %d 石币", r.npc.name, len(r.sell), r.earn)
		}
		return fmt.Sprintf("到「%s」卖杂物，腾出 %d 格背包", r.npc.name, r.count)
	case remedyTrip:
		return fmt.Sprintf("飞往%s的「%s」买「%s」×%d，连路费 %d 石币", r.trip.place, r.npc.name, r.good.def.Name, r.count, r.gold)
	case remedyTransport:
		return "搭乘练级传送前往" + r.stop.name + "，省下羽毛"
	}
	return string(r.kind)
}

// residentScriptPreparation lists the remedies for a program's shortfalls in
// order, or the first shortfall that has none.
func (w *World) residentScriptPreparation(e *entity, p *activities.Script) ([]residentScriptRemedy, *scriptShortfall) {
	if e.floor == fishingVillage && (e.char.Pool != "" || p.Requirements().FreeBag > 0 && w.freeBagSlots(e) < max(2, p.Requirements().FreeBag)) {
		if plan, ok := w.planResidentStock(e, p); ok {
			cost := plan.fee
			for _, line := range plan.purchases {
				cost += line.gold
			}
			return []residentScriptRemedy{{kind: remedyStock, npc: plan.clerk, gold: cost}}, nil
		}
	}
	req := p.Requirements()
	return w.residentShortfallRemedies(e, w.residentRemedySource(e), p.Title, w.scriptShortfalls(e, p), req.Items, req.Pet)
}

// residentShortfallRemedies is the shared remedy planner for a resident: a
// contract program's shortfalls and a native quest's route gaps (#660) go
// through it alike. keep is what the goal itself needs (a bag remedy never
// sells it); pet is the contract's pet requirement, if any. Every item is
// planned against what is left of the budget after the items before it, so
// one preparation trip covers them all (#683); gold the budget does not
// cover becomes an earning goal (residentEarnRemedy). The start map, level,
// quest progress and gates have no remedy: the resident leaves the program
// to the decision layer instead of starting it.
func (w *World) residentShortfallRemedies(e *entity, src remedySource, purpose string, missing []scriptShortfall, keep []activities.ContractItem, pet *activities.ContractPet) ([]residentScriptRemedy, *scriptShortfall) {
	if len(missing) == 0 {
		return nil, nil
	}
	keep = append(slices.Clone(keep), goalItems(missing)...)
	var remedies []residentScriptRemedy
	petHandled := false
	buySlots := 0
	earn := func(short int, what string) *scriptShortfall {
		remedy, blocked := w.residentEarnRemedy(e, short, purpose, what, keep)
		if blocked != nil {
			return blocked
		}
		remedies = append(remedies, remedy)
		return nil
	}
	if order := w.villagePrepOrder(e, src, missing); len(order.lines) > 0 {
		var gap *scriptShortfall
		if order.gold > src.budget {
			short := order.gold - src.budget + max(0, w.residentProtectedGold(e)-e.char.Gold)
			_, gap = w.residentEarnRemedy(e, short, purpose, "备齐「"+w.contractItemName(missing[0].Item)+"」等物品", keep)
		}
		if order.gold <= src.budget || gap != nil {
			if free := w.freeBagSlots(e); free < order.slots {
				return nil, &scriptShortfall{Kind: shortfallBag, Reason: assistReasonBagFull, Have: free, Need: order.slots,
					Detail: fmt.Sprintf("采购背包空位不足：需要 %d 格，现有 %d 格", order.slots, free)}
			}
			if gap != nil {
				return nil, gap
			}
			return order.lines, nil
		}
		// There is a sale available. Keep the original mixed order, including
		// purchases the resident can already make before selling junk.
	}
	for _, s := range missing {
		switch s.Kind {
		case shortfallItem:
			remedy, cheapest, ok := choosePrep(w.itemOptions(e, s, src), src.budget)
			switch {
			case ok:
				if remedy.kind == remedyBuy {
					// itemOptions checks each purchase against the original bag.
					// Reserve those slots across the whole supply order.
					buySlots += remedy.count
					if free := w.freeBagSlots(e); buySlots > free {
						return nil, &scriptShortfall{Kind: shortfallBag, Reason: assistReasonBagFull, Have: free, Need: buySlots,
							Detail: fmt.Sprintf("采购背包空位不足：需要 %d 格，现有 %d 格", buySlots, free)}
					}
				}
				src.budget -= remedy.gold
				remedies = append(remedies, remedy)
			case cheapest.kind != "":
				// Every source costs more than the budget: earn the
				// difference first (#683).
				// Spendable gold floors at zero. Include any unfunded reserve
				// and principal once when converting the gap to a cash target.
				reserveGap := max(0, w.residentProtectedGold(e)-e.char.Gold)
				if blocked := earn(cheapest.gold-max(0, src.budget)+reserveGap, "买「"+w.contractItemName(s.Item)+"」"); blocked != nil {
					return nil, blocked
				}
				return remedies, nil
			default:
				return nil, w.explainBlocked(s, "附近没有可取回或买得起的来源")
			}
		case shortfallGold:
			if blocked := earn(s.Need-s.Have, ""); blocked != nil {
				return nil, blocked
			}
			return remedies, nil
		case shortfallBag:
			remedy, ok := w.bagRemedy(e, s.Need, src, keep)
			if !ok {
				return nil, w.explainBlocked(s, "附近没有收购背包杂物的商店")
			}
			remedies = append(remedies, remedy)
		case shortfallPet, shortfallPetLevel, shortfallPetLoyalty, shortfallPetHP:
			if petHandled {
				continue
			}
			petHandled = true
			if pet == nil {
				blocked := s
				return nil, &blocked
			}
			remedy, why := w.residentPetRemedy(e, *pet, missing)
			if why != "" {
				return nil, w.explainBlocked(s, why)
			}
			remedies = append(remedies, remedy)
		default:
			// Start map, level range, quest progress, free slots and other
			// gate conditions are not prepared here: the resident chooses
			// another program instead.
			blocked := s
			return nil, &blocked
		}
	}
	return remedies, nil
}

func (w *World) explainBlocked(s scriptShortfall, why string) *scriptShortfall {
	s.Detail += "，" + why
	return &s
}

func contractItemMatches(def *data.ItemDef, item activities.ContractItem) bool {
	if def == nil {
		return false
	}
	if item.ID > 0 {
		return def.ID == item.ID
	}
	return scriptItemMatches(def, def.Name, item.Name)
}

func (w *World) poolItemCount(e *entity, item activities.ContractItem) int {
	count := 0
	for _, it := range parsePool(e.char.Pool) {
		if it != nil && contractItemMatches(w.itemDef(it), item) {
			count += it.count()
		}
	}
	return count
}

// residentPetRemedy uses the #536 remedies: a carried pet that already meets
// the requirement, the clinic for a hurt pet, or a short Abu practice stint
// when a few native levels close the level or loyalty gap.
func (w *World) residentPetRemedy(e *entity, want activities.ContractPet, missing []scriptShortfall) (residentScriptRemedy, string) {
	first := missing[0]
	for _, s := range missing {
		if s.Kind == shortfallPet || s.Kind == shortfallPetLevel || s.Kind == shortfallPetLoyalty || s.Kind == shortfallPetHP {
			first = s
			break
		}
	}
	if slot := w.carriedPetMeeting(e, want); slot >= 0 {
		return residentScriptRemedy{kind: remedySwapPet, shortfall: first, petSlot: slot}, ""
	}
	pet := w.petAt(e, e.pets.Battle)
	gaps := w.petShortfalls(e, want, pet)
	onlyHP := len(gaps) > 0
	for _, s := range gaps {
		onlyHP = onlyHP && s.Kind == shortfallPetHP
	}
	if onlyHP {
		if noWarpFloors[e.floor] || e.aiActor.resident.returning {
			return residentScriptRemedy{}, "当前地图不能回村治疗"
		}
		return residentScriptRemedy{kind: remedyClinic, shortfall: first}, ""
	}
	if pet == nil || want.Name != "" && !strings.Contains(pet.Name, want.Name) {
		return residentScriptRemedy{}, "没有可补练成符合条件的宠物"
	}
	target, ok := w.residentContractPracticeTarget(e, pet, want)
	if !ok {
		return residentScriptRemedy{}, fmt.Sprintf("差距超过 %d 级补练范围", residentPracticeLevels)
	}
	plan, why := w.inspectResidentAbuPetPractice(e, false)
	if why != "" {
		return residentScriptRemedy{}, "无法补练：" + why
	}
	plan.target, plan.nextRoute, plan.forSeaLoyalty, plan.recovery = target, nil, false, false
	return residentScriptRemedy{kind: remedyPractice, shortfall: first, practice: plan}, ""
}

// residentContractPracticeTarget is the lowest level within a practice stint at
// which the pet meets the level and loyalty requirement, if any.
func (w *World) residentContractPracticeTarget(e *entity, pet *Pet, want activities.ContractPet) (int, bool) {
	trained := *pet
	for trained.Level < min(pet.Level+residentPracticeLevels, petMaxLevel(pet)) {
		trained.Level++
		trained.addVariableAI(battle.AIFixPetLevelUp)
		if trained.Level >= want.Level && w.petLoyalty(e, &trained) >= want.Loyalty {
			return trained.Level, true
		}
	}
	return 0, false
}

// prepareResidentScriptRemedies carries out the first remedy, together with
// every purchase and sale right after it that the same resupply run can
// make (#683): one trip to the village's shops buys everything the program
// needs there.
func (w *World) prepareResidentScriptRemedies(e *entity, p *activities.Script, remedies []residentScriptRemedy) bool {
	if len(remedies) == 0 {
		return false
	}
	first := remedies[0]
	if first.kind != remedyBuy && first.kind != remedySell {
		return w.prepareResidentScript(e, p, first)
	}
	batch := []residentScriptRemedy{first}
	for _, r := range remedies[1:] {
		if r.kind != remedyBuy && r.kind != remedySell {
			break
		}
		batch = append(batch, r)
	}
	return w.prepareResidentSupply(e, p, batch, true)
}

// Carry the actual resume to every checkout, including foreign shops.
// Native quests keep their deadline even outside the freight cooldown.
func (w *World) supplyResume(e *entity, p *activities.Script) *residentWorkResume {
	r := e.aiActor.resident
	if l := r.workLedger; l != nil && l.Resume != nil && l.Resume.fundedActivity() && l.Resume.Bid.Script == p.ID {
		return l.Resume
	}
	if w.now().Before(r.nextScriptTrial) && w.freightFundedResume(e, p) {
		return r.workLedger.Resume
	}
	return nil
}

func (w *World) validSupplyResume(e *entity, res *residentWorkResume) bool {
	r := e.aiActor.resident
	l := r.workLedger
	p := w.aiActors.scripts[res.Bid.Script]
	if l == nil || l.Resume != res || p == nil {
		return false
	}
	if !res.fundedActivity() {
		return w.freightFundedResume(e, p)
	}
	now := w.now()
	bid := residentSelectedBid(r.intent)
	return w.residentLedgerMode() == residentLedgerOn && !l.fromPreviousLife(e) &&
		!w.staleFundedActivity(res, now) && now.Before(r.intent.Until) && bid.Goal == "quest" &&
		bid.Quest == res.Bid.Quest && bid.Script == p.ID && !w.residentWorkBlocked(e, bid)
}

// prepareResidentSupply runs the shared resupply script with the remedies'
// purchases and sales as its order; the next trial checks the program again.
func (w *World) prepareResidentSupply(e *entity, p *activities.Script, batch []residentScriptRemedy, direct bool) bool {
	lines := make([]supplyLine, 0, len(batch))
	texts := make([]string, 0, len(batch))
	for _, remedy := range batch {
		line := remedy.supplyLine()
		line.stockProgram = remedy.stockProgram
		line.heroEntryFare = p.ID == residentHeroIslandEntryScript.ID && line.item.Name == "feather:1000"
		if plan, ok := playerAssistPlan(playerQuestPrefix + genouQuestID); ok && w.aiActors.activityScripts[genouQuestID] == p {
			line.genouRetryFare = line.item.Name == fmt.Sprintf("feather:%d", plan.StartFeather)
		}
		lines = append(lines, line)
		texts = append(texts, remedy.describe())
	}
	res, receipt := w.supplyResume(e, p), w.freightReceipt(e, p.ID)
	for i := range lines {
		lines[i].freightResume = res
		lines[i].freightReceipt = receipt
	}
	text := strings.Join(texts, "；")
	// A travel fare or a batch cannot prove a single interrupted useitem step.
	var source *activities.Script
	var attempt *residentSupplyExperienceAttempt
	if direct && len(batch) == 1 {
		source = p
		attempt = w.planResidentSupplyExperience(e, p, batch[0])
	}
	bought := func(w *World, e *entity, line supplyLine, spent int) {
		w.noteResidentSupplyExperiencePurchase(e, attempt, line, spent)
		w.recordAIProfile(e.aiActor, "脚本准备", p.Title+" · "+text)
	}
	failed := func(w *World, e *entity, _ string) {
		w.abandonResidentSupplyExperience(e, attempt, "supply_incomplete")
		// Lost authorization says nothing about the availability of the item.
		if res := lines[0].freightResume; res != nil && res.fundedActivity() && !w.validSupplyResume(e, res) {
			return
		}
		w.noteResidentScriptSkip(e, p, w.explainBlocked(batch[0].shortfall, "准备失败："+text))
		e.aiActor.resident.nextScriptTrial = w.now().Add(4 * time.Minute)
	}
	started := w.holdResidentSupply(e, lines, "脚本准备 · "+text, bought, failed, source)
	w.registerResidentSupplyExperience(attempt, started)
	return started
}

// prepareResidentScript carries out one remedy. It returns true while the
// resident is acting on it.
func (w *World) prepareResidentScript(e *entity, p *activities.Script, remedy residentScriptRemedy) bool {
	r := e.aiActor.resident
	switch remedy.kind {
	case remedyStock:
		return w.startResidentStock(e, p)
	case remedyBuy, remedySell:
		return w.prepareResidentSupply(e, p, []residentScriptRemedy{remedy}, true)
	case remedyTrip:
		// Buy the fares at home first, then fly; the trip itself
		// (stepResidentPrepTrip) buys the item and flies back (#683).
		t := remedy.trip
		if len(t.feathers) > 0 {
			var fares []residentScriptRemedy
			for _, line := range t.feathers {
				fares = append(fares, residentScriptRemedy{kind: remedyBuy, shortfall: itemShortfall(line.item, 0),
					npc: line.shop, good: line.good, count: 1})
			}
			return w.prepareResidentSupply(e, p, fares, false)
		}
		funding := w.supplyResume(e, p)
		if funding != nil && !w.validSupplyResume(e, funding) {
			return false
		}
		out := fmt.Sprintf("feather:%d", t.village.villageFloor)
		if !w.residentScriptUseItem(e, []string{out}) || !onCircuit(t.village, e.floor) {
			w.noteResidentScriptSkip(e, p, w.explainBlocked(remedy.shortfall, "准备失败："+remedy.describe()))
			r.nextScriptTrial = w.now().Add(4 * time.Minute)
			return false
		}
		r.prepTrip = &residentPrepTrip{freightResume: funding, freightReceipt: w.freightReceipt(e, p.ID), limit: remedy.good.price * remedy.count, village: t.village, item: remedy.shortfall.Item, need: remedy.shortfall.Need,
			until: w.now().Add(40 * time.Minute)}
		w.recordAIProfile(e.aiActor, "跨村采购", p.Title+" · "+remedy.describe())
		w.recordResidentTravel(e, "为"+p.Title+"飞往"+t.place+"采购")
		return true
	case remedyTransport:
		w.recordAIProfile(e.aiActor, "脚本准备", p.Title+" · "+remedy.describe())
		return w.stepResidentTrainingTransport(e, remedy.npc, remedy.stop)
	case remedyWithdraw:
		goal := residentCounter(remedy.npc)
		if !goal.reached(e.x, e.y) {
			e.aiActor.goal = "脚本准备 · " + remedy.describe()
			w.walkAIResident(e, goal)
			return true
		}
		w.face(e, remedy.npc)
		if !w.withdrawResidentPoolItem(e, remedy.shortfall) {
			w.noteResidentScriptSkip(e, p, w.explainBlocked(remedy.shortfall, "准备失败："+remedy.describe())) // the next offer looks again
			r.nextScriptTrial = w.now().Add(4 * time.Minute)
			return false
		}
		w.recordAIProfile(e.aiActor, "脚本准备", p.Title+" · "+remedy.describe())
		return true
	case remedySwapPet:
		pet := w.petAt(e, remedy.petSlot)
		e.pets.Battle = remedy.petSlot
		e.pets.Standby &^= 1 << remedy.petSlot
		w.petsChanged(e)
		w.recordAIProfile(e.aiActor, "脚本准备", fmt.Sprintf("%s · 换上符合条件的%s（Lv.%d，忠诚 %d）",
			p.Title, pet.displayName(), pet.Level, w.petLoyalty(e, pet)))
		w.saveAIActor(e)
		return true
	case remedyClinic:
		w.recordAIProfile(e.aiActor, "脚本准备", p.Title+" · "+remedy.shortfall.Detail+"，先回村治疗再来")
		r.returning = true
		return w.travelAIResident(e)
	case remedyPractice:
		pet := w.petAt(e, e.pets.Battle)
		r.clearLedgerPetPractice()
		r.abuPracticeTarget, r.abuPracticePet, r.abuPracticeRoute = remedy.practice.target, pet, ""
		r.abuPracticeRouteUntil = w.now().Add(35 * time.Minute)
		w.recordAIProfile(e.aiActor, "脚本准备", fmt.Sprintf("%s · %s，先在阿布把%s练到 Lv.%d",
			p.Title, remedy.shortfall.Detail, pet.displayName(), remedy.practice.target))
		return w.travelAIResident(e)
	}
	return false
}

// withdrawResidentPoolItem takes the item back from the storage counter,
// the same native draw a player makes, until the requirement is met.
func (w *World) withdrawResidentPoolItem(e *entity, s scriptShortfall) bool {
	took := false
	for w.contractItemCount(e, s.Item) < s.Need {
		pool := parsePool(e.char.Pool)
		k := -1
		for i, it := range pool {
			if it != nil && contractItemMatches(w.itemDef(it), s.Item) {
				k = i
				break
			}
		}
		if k < 0 || !w.drawItem(e, k, pool) {
			break
		}
		took = true
	}
	return took
}

// noteResidentScriptSkip keeps why a program was skipped in the resident's
// history, once per program and reason every half hour.
func (w *World) noteResidentScriptSkip(e *entity, p *activities.Script, s *scriptShortfall) {
	if s == nil || s.Kind == shortfallStart {
		return
	}
	w.noteResidentWorkSkip(e, p, s) // #615: gold, item and pet gaps block the program
	w.recordResidentScriptSkip(e, p, s)
}

func (w *World) recordResidentScriptSkip(e *entity, p *activities.Script, s *scriptShortfall) {
	r := e.aiActor.resident
	key := p.ID + "|" + s.key()
	now := w.now()
	if until, ok := r.scriptSkipNotes[key]; ok && now.Before(until) {
		return
	}
	if r.scriptSkipNotes == nil {
		r.scriptSkipNotes = make(map[string]time.Time)
	}
	for k, until := range r.scriptSkipNotes {
		if !now.Before(until) {
			delete(r.scriptSkipNotes, k)
		}
	}
	r.scriptSkipNotes[key] = now.Add(30 * time.Minute)
	if suggestion, ok := w.experienceSuggestion(e, p.ID, *s); ok {
		w.recordAIProfile(e.aiActor, "辅助改进建议", fmt.Sprintf("来源 %s · 地图 %d → %d · %s %s",
			suggestion.Source, suggestion.Floor, suggestion.Destination, suggestion.Reproduce, suggestion.Verify))
	}
	w.recordAIProfile(e.aiActor, "脚本跳过", fmt.Sprintf("%s · %s（%s）", p.Title, s.Detail, s.Kind))
}
