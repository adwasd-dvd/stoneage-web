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
	remedyBuy      residentScriptRemedyKind = "buy"      // the cheapest shop on this map, else in the home village
	remedyWithdraw residentScriptRemedyKind = "withdraw" // the item storage counter on this map
	remedySwapPet  residentScriptRemedyKind = "swap_pet" // a carried pet that meets the requirement
	remedyClinic   residentScriptRemedyKind = "clinic"   // return to town for treatment and supplies
	remedyPractice residentScriptRemedyKind = "practice" // a short Abu stint for pet level or loyalty
	remedySell     residentScriptRemedyKind = "sell"     // sell bag junk at a shop for free bag slots
)

type residentScriptRemedy struct {
	kind      residentScriptRemedyKind
	shortfall scriptShortfall
	npc       *entity
	good      shopGood
	count     int
	petSlot   int
	practice  residentAbuPractice
	// remedySell: the piles planned for sale and what the goal keeps.
	sell []*Item
	keep []activities.ContractItem
}

func (r residentScriptRemedy) describe() string {
	switch r.kind {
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
		return fmt.Sprintf("到「%s」卖杂物，腾出 %d 格背包", r.npc.name, r.count)
	}
	return string(r.kind)
}

// residentScriptPreparation lists the remedies for a program's shortfalls in
// order, or the first shortfall that has none.
func (w *World) residentScriptPreparation(e *entity, p *activities.Script) ([]residentScriptRemedy, *scriptShortfall) {
	req := p.Requirements()
	return w.residentShortfallRemedies(e, w.scriptShortfalls(e, p), req.Items, req.Pet)
}

// residentShortfallRemedies is the shared remedy planner for a resident: a
// contract program's shortfalls and a native quest's route gaps (#660) go
// through it alike. keep is what the goal itself needs (a bag remedy never
// sells it); pet is the contract's pet requirement, if any. Gold, the start
// map, level, quest progress and gates have no remedy: the resident leaves
// the program to the decision layer instead of starting it.
func (w *World) residentShortfallRemedies(e *entity, missing []scriptShortfall, keep []activities.ContractItem, pet *activities.ContractPet) ([]residentScriptRemedy, *scriptShortfall) {
	if len(missing) == 0 {
		return nil, nil
	}
	var remedies []residentScriptRemedy
	petHandled := false
	for _, s := range missing {
		switch s.Kind {
		case shortfallItem:
			remedy, ok := w.itemRemedy(e, s, w.residentRemedySource(e))
			if !ok {
				return nil, w.explainBlocked(s, "附近没有可取回或买得起的来源")
			}
			remedies = append(remedies, remedy)
		case shortfallBag:
			remedy, ok := w.bagRemedy(e, s.Need, w.residentRemedySource(e), append(slices.Clone(keep), goalItems(missing)...))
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
			// Start map, level range, quest progress, gold, free slots and
			// other gate conditions are not prepared here: the resident
			// chooses another program instead.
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

// prepareResidentScript carries out one remedy. It returns true while the
// resident is acting on it.
func (w *World) prepareResidentScript(e *entity, p *activities.Script, remedy residentScriptRemedy) bool {
	r := e.aiActor.resident
	switch remedy.kind {
	case remedyBuy, remedySell:
		// The purchase (or the junk sale) is the shared resupply script with
		// the gap as its order; the next trial checks the program again.
		line := remedy.supplyLine()
		attempt := w.planResidentSupplyExperience(e, p, remedy)
		bought := func(w *World, e *entity, line supplyLine, spent int) {
			w.noteResidentSupplyExperiencePurchase(e, attempt, line, spent)
			w.recordAIProfile(e.aiActor, "脚本准备", p.Title+" · "+remedy.describe())
		}
		failed := func(w *World, e *entity, _ string) {
			w.finishResidentSupplyExperience(e, attempt, false)
			w.noteResidentScriptSkip(e, p, w.explainBlocked(remedy.shortfall, "准备失败："+remedy.describe()))
			e.aiActor.resident.nextScriptTrial = w.now().Add(4 * time.Minute)
		}
		started := w.holdResidentSupply(e, []supplyLine{line}, "脚本准备 · "+remedy.describe(), bought, failed, p)
		w.registerResidentSupplyExperience(attempt, started)
		return started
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
	r := e.aiActor.resident
	if s == nil || s.Kind == shortfallStart {
		return
	}
	w.noteResidentWorkSkip(e, p, s) // #615: gold, item and pet gaps block the program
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
