package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// A historic landmark in a file name need not be a command. Derive the
// panel description from the compiled walk, leaving IDs and source names
// intact for the interpreter, saved plans and resident experience.
var manorLocations = map[int]string{
	1000: "萨村", 1040: "萨庄", 2000: "渔村", 2030: "渔庄", 3000: "加加村", 3030: "加加庄",
	7012: "伊甸园记录点", 5030: "伊甸庄",
	7112: "地城召唤员附近", 7119: "地城记录点", 6030: "地庄",
	7200: "水城", 7203: "水城记录点", 7030: "水庄",
	7300: "火城", 7305: "火城记录点", 8030: "火庄",
	7400: "风城", 7407: "风城记录点", 9030: "风庄",
}

func describeManorWalk(d residentTrainingDestination, entry *proto.AssistScript) {
	p, r := d.program, d.script
	if p == nil || p.Category != "交通" || !strings.HasPrefix(p.Folder, "庄园交通 › ") || r == nil || r.TravelBudget != 0 || r.Destination.Encounter != 0 || len(r.Steps) == 0 {
		return
	}
	from, to := manorLocations[p.Floor], manorLocations[r.Destination.Floor]
	if from == "" || to == "" {
		return
	}
	var pause string
	for _, step := range r.Steps {
		switch step.Action {
		case activities.RouteWalk, activities.RouteWarp:
		case activities.RoutePause:
			if pause != "" || p.ID != "s2-d8a33a4ed7aa" || !strings.Contains(step.Note, "训兽戒指") {
				return
			}
			pause = "途中暂停，请自行决定是否换训兽戒指，再点「继续」。"
		default:
			return
		}
	}
	entry.Title = fmt.Sprintf("%s → %s（步行）", from, to)
	if pause != "" {
		entry.Title = from + " → " + to + "（途中暂停）"
	}
	end := r.Destination
	entry.Purpose = fmt.Sprintf("从%s %d（%d,%d）步行到%s %d（%d,%d），经地图出口通行，到站即停。%s", from, p.Floor, p.Anchor[0], p.Anchor[1], to, end.Floor, end.At[0], end.At[1], pause)
}
