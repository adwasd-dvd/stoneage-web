package world

import (
	"fmt"
	"slices"
	"strconv"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Preserve the original walks and their checkpoint identities. The new
// programs stop inside the cave, after one verified free gate.
type stoneHunt struct {
	MarefiaStoneFact
	road    string
	start   int
	landing activities.Point
	stat    int
}

var mmHunts = func() map[string]stoneHunt {
	facts := MarefiaStoneReferences()
	return map[string]stoneHunt{
		facts[0].Script: {facts[0], "s2-c542aedb0301", 3300, activities.Point{4, 3}, 2},
		facts[1].Script: {facts[1], "s2-9097a355440c", 3400, activities.Point{61, 46}, 0},
		facts[2].Script: {facts[2], mmRedWalk, 5106, activities.Point{29, 14}, 1},
		facts[3].Script: {facts[3], "s2-4a224315071e", 1400, activities.Point{29, 79}, 3},
	}
}()

func (s stoneHunt) gates() []string {
	return []string{fmt.Sprintf("守人：LV>%d&ENDEV=4", s.Gate.MinLevel-1)}
}

func (s stoneHunt) keeper(w *World) *entity {
	step := activities.NativeRouteStep{Floor: s.Gate.Floor, At: activities.Point{s.Gate.X, s.Gate.Y}, Action: activities.RouteGate, To: s.Floor}
	n, at, ok := w.script2GateNPC(step, s.gates())
	if !ok || at != s.landing {
		return nil
	}
	return n
}

func (s stoneHunt) ready(w *World, e *entity) bool {
	return e.party == nil && e.char.Level >= s.Gate.MinLevel && e.eventDone(4) && e.inv != nil && w.hasItem(e, 19624)
}

func (s stoneHunt) needsGrowth(e *entity) bool {
	if e.pets == nil {
		return false
	}
	_, m, block := journeyPet(e)
	return block == "" && m != nil && !m.incubating() && m.Level < 74 && m.Alloc[s.stat] < 50
}

func (s stoneHunt) wanted(w *World, e *entity) bool {
	if !s.ready(w, e) || !e.eventDone(69) || !e.eventDone(70) || e.aiActor == nil || e.aiActor.owner != nil || !w.aiActors.adaptiveTraining || w.Rules.EncounterRate <= 0 || residentHasFreight(e) || w.freeBagSlots(e) < 2 {
		return false
	}
	// On the dedicated full-stone itinerary the first visit to Uru
	// is a transfer for the 40–45 trip. Hunting now strands the trainee.
	if w.aiActors.petFirstCampaign && residentCampaignProfile(e) {
		if _, m, why := journeyPet(e); why != "" || m == nil || m.Level < 65 {
			return false
		}
	}
	if !s.needsGrowth(e) {
		return false
	}
	missing := 2 - w.countItem(e, s.Item)
	if missing <= 0 {
		return false
	}
	n := w.shinzoContactAt(2000, shinzoGrandmaContact)
	if n == nil {
		return false
	}
	// The grandmother processes colors in order. A different stone or a
	// pending quest exchange can take precedence even with a spare stone.
	probe, bag := *e, *e.inv
	probe.inv = &bag
	for i := data.EquipSlots; i < len(bag) && missing > 0; i++ {
		if bag[i] == nil {
			bag[i] = &Item{ID: s.Item}
			missing--
		}
	}
	return w.marefiaSocketStone(&probe, n) == s.Item
}

func (w *World) withMarefiaHunts(programs []*activities.Script) []*activities.Script {
	if w.game == nil || w.game.Battle == nil {
		return programs
	}
	source := map[string]*activities.Script{}
	for _, p := range programs {
		source[p.ID] = p
		for _, alias := range p.Aliases {
			source[alias] = p
		}
	}
	for _, fact := range MarefiaStoneReferences() {
		id := fact.Script
		s := mmHunts[id]
		road := source[s.road]
		if source[id] != nil || road == nil || road.ID != s.road || road.Unavailable != "" || road.Floor != s.start || s.keeper(w) == nil {
			continue
		}
		p := &activities.Script{ID: id, Title: "MM · " + s.Gate.Village + "到" + s.Name + "猎场", Category: "素材", Folder: "玛蕾菲雅 › 灵石", Floor: road.Floor, Anchor: road.Anchor, AutoMinLevel: s.Gate.MinLevel, Entries: []activities.ScriptEntry{{Floor: road.Floor, Anchor: road.Anchor}},
			Purpose: fmt.Sprintf("单人携带任务项链 #19624，留两个背包空位，成人礼后人物满 %d 级。过守人到 %d，自己遇敌打%s，拿到%s后再回渔村镶嵌。", s.Gate.MinLevel, s.Floor, s.Carrier, s.Name)}
		p.Contract = &activities.ScriptContract{Status: activities.ContractPending, Evidence: "旧稿公共道路与原生免费守人，止于猎场，不保证掉落。",
			Requires: activities.ContractRequires{At: &activities.ContractPlace{Floor: p.Floor, Anchor: p.Anchor}, CharLevel: s.Gate.MinLevel, FreeBag: 2, Events: []int{4}, Gates: s.gates(), Items: []activities.ContractItem{{ID: 19624, Count: 1}}},
			Produces: activities.ContractProduces{At: &activities.ContractPlace{Floor: s.Floor, Anchor: activities.Point{s.X, s.Y}}}}
		// The long Dana road crosses multiple cave floors before the gate.
		if s.road == mmRedWalk {
			p.RunMinutes = 15
		}
		if !s.buildRoad(p, road) {
			continue
		}
		r, err := w.compileScript2Route(p, nil)
		if err != nil || r.Destination.Floor != s.Floor || r.Destination.At != p.Contract.Produces.At.Anchor {
			continue
		}
		programs = append(programs, p)
	}
	return programs
}

func (s stoneHunt) buildRoad(p, road *activities.Script) bool {
	for _, line := range road.Code {
		switch scriptArg(line, 0) {
		case "walkpos", "waitmap", "chmap":
			p.Code = append(p.Code, line)
		case "set":
			if !slices.Equal(line, []string{"set", "自动逃跑", "1"}) {
				return false
			}
		case "end", "talk":
			if (line[0] == "talk") != (s.road == mmRedWalk) {
				return false
			}
			p.Code = append(p.Code, []string{"talk", strconv.Itoa(s.Gate.X), strconv.Itoa(s.Gate.Y)}, []string{"button", "左键"}, []string{"waitmap", strconv.Itoa(s.Floor), "3"}, []string{"walkpos", strconv.Itoa(s.X), strconv.Itoa(s.Y)}, []string{"end"})
			return true
		default:
			return false
		}
	}
	return false
}

func (s stoneHunt) confirm(w *World, e *entity, button bool) bool {
	n := s.keeper(w)
	if n == nil || !s.ready(w, e) || !s.needsGrowth(e) || n.floor != e.floor || chebyshev(e, n) != 1 {
		return false
	}
	if !button {
		return true
	}
	win := e.window
	return win != nil && win.npc == n.id && win.seq == seqWarpMan && win.buttons == BtnYesNo && win.cost == -1
}
