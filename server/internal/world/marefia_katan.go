package world

import (
	"sa/server/internal/activities"
	"slices"
)

const katanSceneryID = "mm-katan-15"
const katanOutsideID = "s2-dbbdab93d932"

// The north bank and the village gate are from the original 15-level walk.
// Both executors pathfind between the retained waypoints.
func (w *World) withKatanScenery(programs []*activities.Script) []*activities.Script {
	var road *activities.Script
	for _, p := range programs {
		if p.ID == katanSceneryID || slices.Contains(p.Aliases, katanSceneryID) {
			return programs
		}
		if p.ID == katanOutsideID {
			road = p
		}
	}
	if road == nil || road.Unavailable != "" || road.Floor != 1000 || road.Contract == nil || road.Contract.Produces.At == nil ||
		road.Contract.Produces.At.Floor != 100 || road.Contract.Produces.At.Anchor != katanBattle.approach ||
		len(road.Code) == 0 || !slices.Equal(road.Code[len(road.Code)-1], []string{"end"}) {
		return programs
	}
	p := *road
	p.ID, p.Aliases, p.SourceLines = katanSceneryID, nil, nil
	p.Title = "MM · 一代15级（萨村到卡坦） · 到景点"
	p.Purpose = "从萨村过愿藏桥到卡坦。遇到愿藏须手动挑战，打赢后继续。"
	p.Code = append(slices.Clone(road.Code[:len(road.Code)-1]),
		[]string{"walkpos", "472", "297"}, []string{"walkpos", "472", "296"}, []string{"walkpos", "472", "291"},
		[]string{"walkpos", "429", "267"}, []string{"walkpos", "393", "235"}, []string{"walkpos", "356", "210"},
		[]string{"walkpos", "324", "199"}, []string{"walkpos", "292", "185"}, []string{"walkpos", "264", "178"},
		[]string{"walkpos", "259", "172"}, []string{"chmap", "259", "170"}, []string{"waitmap", "1400", "3"}, []string{"walkpos", "72", "107"}, []string{"end"})
	c := *road.Contract
	c.Status, c.Evidence = activities.ContractPending, "带MM看风景 15 级，过愿藏桥到卡坦。"
	c.Produces.At = &activities.ContractPlace{Floor: 1400, Anchor: activities.Point{72, 107}}
	p.Contract = &c
	route, err := w.compileScript2Route(&p, nil)
	if err != nil || route.Destination.Floor != 1400 || route.Destination.At != c.Produces.At.Anchor {
		return programs
	}
	return append(programs, &p)
}
