package world

import (
	"slices"

	"sa/server/internal/activities"
)

const (
	mmKakUru    = "mm-kak-15-uru"
	mmKakDodo   = "mm-kak-15-dodo"
	mmKakBridge = "mm-kak-15-bridge"
)

// Keep travel and pet dialogue separate, even when the walks are identical.
func withKakScenery(programs []*activities.Script) []*activities.Script {
	byID := make(map[string]*activities.Script, len(programs))
	for _, p := range programs {
		byID[p.ID] = p
		for _, alias := range p.Aliases {
			byID[alias] = p
		}
	}
	for _, trip := range []struct {
		id, source, title string
		floor             int
		end               activities.Point
	}{
		{mmKakUru, "s2-6cfd70ea6cd1", "乌鲁力", 3300, activities.Point{61, 45}},
		{mmKakDodo, "s2-27461c41e988", "多多", 3200, activities.Point{60, 46}},
		{mmKakBridge, "s2-1511014f0fc5-w1621", "近藏桥南", 200, activities.Point{61, 41}},
	} {
		road := byID[trip.source]
		if byID[trip.id] != nil || road == nil || road.ID != trip.source || road.Unavailable != "" || road.Floor != trip.floor || road.Contract == nil || road.Goal != nil || road.Composite() || len(road.Code) == 0 {
			continue
		}
		dest := road.Contract.Produces.At
		if dest == nil || dest.Floor != 3400 || dest.Anchor != trip.end || !slices.Equal(road.Code[len(road.Code)-1], []string{"end"}) || slices.ContainsFunc(road.Code, func(line []string) bool {
			switch scriptArg(line, 0) {
			case "walkpos", "chmap", "waitmap", "end":
				return false
			case "set":
				return scriptArg(line, 1) != "自动逃跑"
			}
			return true
		}) {
			continue
		}
		p := *road
		p.ID, p.Aliases = trip.id, nil
		p.Category, p.Folder = "宠物培养", "带MM看风景脚本"
		p.Title = "MM · 二代15级（" + trip.title + "→奇喀喀）"
		p.Purpose = "从" + trip.title + "出发，到奇喀喀后停止。"
		programs = append(programs, &p)
	}
	return programs
}
