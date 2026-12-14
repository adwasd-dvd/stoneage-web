package world

import (
	"slices"

	"sa/server/internal/activities"
)

const blueSceneryID = "mm-blue-45"
const blueOutsideID = "s2-182c05b12c2c"

// The second collection ends its imported walk at the same gate as 石11.
// Only reproduce the original MM dialogue and the walk to the scenery point.
// In particular, do not invoke 石11's following dungeon route.
func withBlueScenery(programs []*activities.Script) []*activities.Script {
	var road *activities.Script
	for _, p := range programs {
		if p.ID == blueSceneryID || slices.Contains(p.Aliases, blueSceneryID) {
			return programs
		}
		if p.ID == blueOutsideID {
			road = p
		}
	}
	if road == nil || road.Unavailable != "" || road.Floor != 3400 || road.Contract == nil ||
		road.Contract.Produces.At == nil || road.Contract.Produces.At.Floor != 200 ||
		road.Contract.Produces.At.Anchor != (activities.Point{73, 697}) || len(road.Code) == 0 || !slices.Equal(road.Code[len(road.Code)-1], []string{"end"}) {
		return programs
	}
	p := *road
	p.ID, p.Aliases, p.SourceLines = blueSceneryID, nil, nil
	p.Title = "MM · 45级（奇喀喀到碧青洞窟） · 到景点"
	p.Purpose = "从奇喀喀出发，单人通过碧青看门人。人物须满 65 级并完成成人礼。"
	p.Code = append(slices.Clone(road.Code[:len(road.Code)-1]),
		[]string{"w", "0", "0", "北"}, []string{"delay", "500"}, []string{"button", "左键"}, []string{"waitmap", "21201", "3"},
		[]string{"walkpos", "61", "48"}, []string{"walkpos", "61", "50"}, []string{"walkpos", "61", "52"},
		[]string{"walkpos", "61", "54"}, []string{"walkpos", "61", "56"}, []string{"walkpos", "60", "56"}, []string{"end"})
	c := *road.Contract
	c.Requires.CharLevel = max(65, c.Requires.CharLevel)
	c.Requires.Events = append(slices.Clone(c.Requires.Events), 4)
	c.Requires.Gates = append(slices.Clone(c.Requires.Gates), "看门人：LV>64&ENDEV=4")
	c.Status, c.Evidence = activities.ContractPending, "带MM看风景 45 级，对照石11过门和碧青看门人。"
	c.Produces.At = &activities.ContractPlace{Floor: 21201, Anchor: activities.Point{60, 56}}
	p.Contract = &c
	return append(programs, &p)
}
