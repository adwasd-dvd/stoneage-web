package world

import (
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const sotApproach = "marina-to-sot-counter"
const sotApproachQuest = sotPrefix + "approach"
const sotApproachTitle = "渔村步行到萨村环岛柜台"
const sotApproachHint = "从渔村（65,58）经北门步行到萨村（33,56），途中可能遇敌。带路不耗羽毛，到站后再确认报名。"

func (w *World) sotApproachGates() bool {
	if w.game == nil {
		return false
	}
	for _, gate := range [][6]int{{2000, 74, 34, 100, 79, 615}, {100, 638, 492, 1000, 50, 117}} {
		a, ok := w.game.WarpAt(gate[0], gate[1], gate[2])
		if !ok || a.Free != "" || a.Period != "" || a.ToFloor != gate[3] || a.ToX != gate[4] || a.ToY != gate[5] {
			return false
		}
	}
	return true
}

// Reuse the two D12 roads, reversing only the outdoor stretch. The
// entrance is a separate tile from the Samugir exit.
func (w *World) withSOTApproach(programs []*activities.Script) []*activities.Script {
	w.sotApproachSource = [32]byte{}
	if !w.sotApproachGates() {
		return programs
	}
	before := len(programs)
	path := append([]classicWalkPoint{{65, 58, 0}}, sotMarinaToWest()...)
	path = append(path, classicWalkPoint{93, 490, 0}, classicWalkPoint{103, 490, 0}, classicWalkPoint{113, 484, 0}, classicWalkPoint{114, 480, 0})
	middle := sotSaToMiddle()
	i := slices.IndexFunc(middle, func(p classicWalkPoint) bool { return p.to == 100 })
	if i < 0 {
		return programs
	}
	road := slices.Concat(middle[i+1:], sotMiddleToWest())
	slices.Reverse(road)
	path = append(path, road...)
	path = append(path, classicWalkPoint{638, 492, 1000}, classicWalkPoint{50, 116, 0}, classicWalkPoint{56, 109, 0}, classicWalkPoint{62, 105, 0}, classicWalkPoint{67, 91, 0}, classicWalkPoint{47, 88, 0}, classicWalkPoint{36, 83, 0}, classicWalkPoint{33, 78, 0}, classicWalkPoint{33, 57, 0})
	w.classicWalkBuilder(&programs, "萨岛环岛 · ", "北岛第九段，渔村北门和萨村西南门，复用十二站道路")(sotApproach, sotApproachTitle, 2000, path)
	if len(programs) > before {
		w.sotApproachSource = experienceSourceVersion(programs[before])
	}
	return programs
}

func (w *World) sotApproachReady() bool {
	d := w.importedAssistRoutes[sotApproach]
	if d.program == nil || d.program.Unavailable != "" || d.script == nil {
		return false
	}
	return w.sotApproachGates() && w.sotApproachSource == experienceSourceVersion(d.program)
}

func (w *World) sotApproachBlock(e *entity, resume bool) string {
	if _, n := sotProgress(e); n != 0 {
		return "已有检查石，请按原路线继续，不要重新报名。"
	}
	if !resume && (e.floor != 2000 || e.x != 65 || e.y != 58) {
		return "请从渔村（65,58）出发。"
	}
	if !w.sotApproachReady() {
		return "环岛步行路线已变化，请重新核对。"
	}
	return ""
}

func (w *World) residentNorthSignup(e *entity, b int) (proto.AssistScript, float64) {
	r := e.aiActor.resident
	if r.lastScript != abuToMarina || !w.now().Before(r.lastScriptUntil) || r.defeats != 0 || !w.northAbuStage(e) || !e.eventDone(2) || !w.hasItem(e, 2415) {
		return proto.AssistScript{}, 0
	}
	if _, next := jotProgress(e); next != 0 || w.residentTripCommitment(e) != "" || w.sotApproachBlock(e, false) != "" || !w.residentSOTDeparture(e) {
		return proto.AssistScript{}, 0
	}
	if w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sotApproachQuest}) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: [...]string{sotCSignup, sotDSignup}[b]}) {
		return proto.AssistScript{}, 0
	}
	return proto.AssistScript{ID: sotApproachQuest, Title: sotApproachTitle}, 5.5
}
