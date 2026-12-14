package world

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/activities"
)

// scriptShortfallKind is one structured reason a program cannot start yet
// (docs/脚本契约.md). The resident planner picks a remedy by kind; the
// human assist panel lists the same shortfalls before it starts a program.
type scriptShortfallKind string

const (
	shortfallStart      scriptShortfallKind = "start"       // not on the program's start map
	shortfallLevelLow   scriptShortfallKind = "level_low"   // character level below the range
	shortfallLevelHigh  scriptShortfallKind = "level_high"  // character level above the range
	shortfallPet        scriptShortfallKind = "pet"         // no usable battle pet, or not the species
	shortfallPetLevel   scriptShortfallKind = "pet_level"   // battle pet level
	shortfallPetLoyalty scriptShortfallKind = "pet_loyalty" // battle pet loyalty
	shortfallPetHP      scriptShortfallKind = "pet_hp"      // battle pet HP
	shortfallItem       scriptShortfallKind = "item"        // item count
	shortfallGold       scriptShortfallKind = "gold"        // gold on hand
	shortfallEvent      scriptShortfallKind = "event"       // quest flag (finished or in progress)
	shortfallBag        scriptShortfallKind = "bag"         // free bag slots
	shortfallPetSlot    scriptShortfallKind = "pet_slot"    // free pet slots
	shortfallGate       scriptShortfallKind = "gate"        // another native gate condition
)

type scriptShortfall struct {
	Kind scriptShortfallKind
	// Reason is the shared assist reason code (#537), so the executor, the
	// resident planner and the panel classify a shortfall the same way.
	Reason     assistTaskReason
	Item       activities.ContractItem
	Event      int
	Have, Need int
	Detail     string
}

func (s scriptShortfall) key() string {
	switch s.Kind {
	case shortfallItem:
		if s.Item.ID > 0 {
			return fmt.Sprintf("item:%d", s.Item.ID)
		}
		return "item:" + s.Item.Name
	case shortfallEvent:
		return fmt.Sprintf("event:%d", s.Event)
	case shortfallGate:
		return "gate:" + s.Detail
	}
	return string(s.Kind)
}

// scriptShortfalls checks a program's requirements against a character. The
// same check gates a resident's start and the human assist panel.
func (w *World) scriptShortfalls(e *entity, p *activities.Script) []scriptShortfall {
	var out []scriptShortfall
	if !p.Starts(e.floor) {
		req := p.Requirements()
		floor := p.Floor
		if req.At != nil {
			floor = req.At.Floor
		}
		out = append(out, scriptShortfall{Kind: shortfallStart, Reason: assistReasonPath, Need: floor,
			Detail: "请先到起点地图「" + w.assistFloorName(floor) + "」"})
	}
	return append(out, w.contractShortfalls(e, departureRequirements(e, p))...)
}

// contractShortfalls lists every unmet requirement, each with a structured
// kind. The start place is checked by scriptShortfalls.
func (w *World) contractShortfalls(e *entity, req activities.ContractRequires) []scriptShortfall {
	var out []scriptShortfall
	add := func(s scriptShortfall) {
		if !slices.ContainsFunc(out, func(o scriptShortfall) bool { return o.key() == s.key() }) {
			out = append(out, s)
		}
	}
	if req.CharLevel > 0 && e.char.Level < req.CharLevel {
		add(levelShortfall(e.char.Level, req.CharLevel))
	}
	if req.MaxLevel > 0 && e.char.Level > req.MaxLevel {
		add(scriptShortfall{Kind: shortfallLevelHigh, Reason: assistReasonUnavailable, Have: e.char.Level, Need: req.MaxLevel,
			Detail: fmt.Sprintf("人物等级 %d，超过上限 %d", e.char.Level, req.MaxLevel)})
	}
	if req.Pet != nil {
		for _, s := range w.petShortfalls(e, *req.Pet, w.petAt(e, e.pets.Battle)) {
			add(s)
		}
	}
	for _, item := range req.Items {
		if have := w.contractItemCount(e, item); have < item.Need() {
			gap := itemShortfall(item, have)
			// Keep the original ID-only requirement for matching and supply planning.
			if item.ID > 0 && item.Name == "" {
				if def := w.game.Items[item.ID]; def != nil && def.Name != "" {
					item.Name = fmt.Sprintf("%s（道具 %d）", def.Name, item.ID)
					gap.Detail = itemShortfall(item, have).Detail
				}
			}
			add(gap)
		}
	}
	if req.Gold > 0 && e.char.Gold < req.Gold {
		add(scriptShortfall{Kind: shortfallGold, Reason: assistReasonBudget, Have: e.char.Gold, Need: req.Gold,
			Detail: fmt.Sprintf("石币 %d，需要 %d", e.char.Gold, req.Gold)})
	}
	for _, ev := range req.Events {
		if !e.eventDone(ev) {
			add(eventShortfall(ev, true))
		}
	}
	if free := w.freeBagSlots(e); req.FreeBag > 0 && free < req.FreeBag {
		add(scriptShortfall{Kind: shortfallBag, Reason: assistReasonBagFull, Have: free, Need: req.FreeBag,
			Detail: fmt.Sprintf("背包空位不足：需要 %d 格，现有 %d 格", req.FreeBag, free)})
	}
	if free := e.pets.freeCount(); req.FreePetSlots > 0 && free < req.FreePetSlots {
		add(scriptShortfall{Kind: shortfallPetSlot, Reason: assistReasonAction, Have: free, Need: req.FreePetSlots,
			Detail: fmt.Sprintf("宠物栏空位 %d，需要 %d", free, req.FreePetSlots)})
	}
	for _, gate := range req.Gates {
		for _, s := range w.gateShortfalls(e, gate) {
			add(s)
		}
	}
	return out
}

func levelShortfall(have, need int) scriptShortfall {
	return scriptShortfall{Kind: shortfallLevelLow, Reason: assistReasonUnavailable, Have: have, Need: need,
		Detail: fmt.Sprintf("人物等级 %d，需要 %d", have, need)}
}

func itemShortfall(item activities.ContractItem, have int) scriptShortfall {
	return scriptShortfall{Kind: shortfallItem, Reason: assistReasonMissingItem, Item: item, Have: have, Need: item.Need(),
		Detail: fmt.Sprintf("缺少「%s」（有 %d，需要 %d）", strings.TrimSuffix(item.Label(), fmt.Sprintf(" ×%d", item.Need())), have, item.Need())}
}

func eventShortfall(ev int, finished bool) scriptShortfall {
	detail := fmt.Sprintf("需要先完成任务进度 #%d", ev)
	if !finished {
		detail = fmt.Sprintf("需要正在进行任务进度 #%d", ev)
	}
	return scriptShortfall{Kind: shortfallEvent, Reason: assistReasonUnavailable, Event: ev, Detail: detail}
}

// petShortfalls checks one pet against the requirement.
func (w *World) petShortfalls(e *entity, want activities.ContractPet, pet *Pet) []scriptShortfall {
	if pet == nil || pet.HP <= 0 && want.HPPercent == 0 {
		return []scriptShortfall{{Kind: shortfallPet, Reason: assistReasonPetRequired, Detail: "没有可出战的宠物"}}
	}
	var out []scriptShortfall
	if want.Name != "" && !strings.Contains(pet.Name, want.Name) {
		out = append(out, scriptShortfall{Kind: shortfallPet, Reason: assistReasonPetRequired,
			Detail: fmt.Sprintf("出战宠物需要是「%s」", want.Name)})
	}
	if want.Level > 0 && pet.Level < want.Level {
		out = append(out, scriptShortfall{Kind: shortfallPetLevel, Reason: assistReasonPetRequired, Have: pet.Level, Need: want.Level,
			Detail: fmt.Sprintf("出战宠物 %s 等级 %d，需要 %d", pet.displayName(), pet.Level, want.Level)})
	}
	if loyalty := w.petLoyalty(e, pet); want.Loyalty > 0 && loyalty < want.Loyalty {
		out = append(out, scriptShortfall{Kind: shortfallPetLoyalty, Reason: assistReasonPetLoyalty, Have: loyalty, Need: want.Loyalty,
			Detail: fmt.Sprintf("出战宠物 %s 忠诚 %d，需要 %d", pet.displayName(), loyalty, want.Loyalty)})
	}
	if hp := 100 * max(0, pet.HP) / max(1, w.petMaxHP(pet)); want.HPPercent > 0 && hp < want.HPPercent {
		out = append(out, scriptShortfall{Kind: shortfallPetHP, Reason: assistReasonPetHP, Have: hp, Need: want.HPPercent,
			Detail: fmt.Sprintf("出战宠物 %s 体力 %d%%，需要 %d%%", pet.displayName(), hp, want.HPPercent)})
	}
	return out
}

// contractItemCount counts a contract item in the bag, the place the native
// gates and the script commands look.
func (w *World) contractItemCount(e *entity, item activities.ContractItem) int {
	if item.ID > 0 {
		return w.countItem(e, item.ID)
	}
	count, _ := w.residentScriptInventory(e, false, item.Name, false)
	return count
}

var (
	gateAtomLevel = regexp.MustCompile(`^LV>(\d+)$`)
	gateAtomItem  = regexp.MustCompile(`^ITEM=(\d+)(?:\*(\d+))?$`)
	gateAtomEvent = regexp.MustCompile(`^(END|NOW)EV=(\d+)$`)
)

// gateShortfalls evaluates a gate with the server's own NPC condition check.
// When it fails, the alternative with the fewest unmet conditions explains
// why, one structured shortfall per condition.
func (w *World) gateShortfalls(e *entity, gate string) []scriptShortfall {
	name, cond := activities.GateCondition(gate)
	if cond == "" || strings.Contains(cond, "ALLFREE") || w.passCheck(e, cond) {
		return nil
	}
	var best []string
	for _, group := range strings.Split(cond, ",") {
		var failed []string
		for _, atom := range strings.Split(group, "&") {
			if !w.condCheck(e, atom) {
				failed = append(failed, atom)
			}
		}
		if best == nil || len(failed) < len(best) {
			best = failed
		}
	}
	var out []scriptShortfall
	for _, atom := range best {
		switch {
		case gateAtomLevel.MatchString(atom):
			need, _ := strconv.Atoi(gateAtomLevel.FindStringSubmatch(atom)[1])
			out = append(out, levelShortfall(e.char.Level, need+1))
		case gateAtomItem.MatchString(atom):
			m := gateAtomItem.FindStringSubmatch(atom)
			id, _ := strconv.Atoi(m[1])
			count, _ := strconv.Atoi(m[2])
			item := activities.ContractItem{ID: id, Count: count}
			if def := w.game.Items[id]; def != nil {
				item.Name = def.Name
			}
			out = append(out, itemShortfall(item, w.countItem(e, id)))
		case gateAtomEvent.MatchString(atom):
			m := gateAtomEvent.FindStringSubmatch(atom)
			ev, _ := strconv.Atoi(m[2])
			out = append(out, eventShortfall(ev, m[1] == "END"))
		default:
			out = append(out, scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable,
				Detail: fmt.Sprintf("「%s」的通行条件 %s 未满足", name, atom)})
		}
	}
	return out
}

func describeShortfalls(list []scriptShortfall) string {
	parts := make([]string, 0, len(list))
	for _, s := range list {
		parts = append(parts, s.Detail)
	}
	return strings.Join(parts, "；")
}
