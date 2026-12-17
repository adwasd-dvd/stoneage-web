package world

import "sa/server/internal/activities"

const mmKelFromCamp = "mm-kel-from-camp-20"
const mmKelVillage = "s2-54d367b8b318"

func campScenery(id string) bool {
	return id == mmSamugir || id == mmKatanFromCamp || id == mmKelFromCamp
}

// The Samugir route passes just south of camp. Reuse the verified walk
// from there without changing the original departure or copying its turns.
func (w *World) withKelFromCamp(programs []*activities.Script) []*activities.Script {
	if w.game == nil {
		return programs
	}
	for _, p := range programs {
		if p.ID != mmKelVillage {
			continue
		}
		if p.Floor != 1000 || p.Unavailable != "" || p.Composite() || p.Goal != nil || p.Contract == nil || p.StartFeather != 0 {
			return programs
		}
		// A changed prerequisite or fare must never disappear at the join.
		req, cost := p.Requirements(), p.Contract.Consumes
		if req.At == nil || req.At.Floor != 1000 || req.At.Anchor != (activities.Point{93, 101}) ||
			req.CharLevel != 0 || req.MaxLevel != 0 || req.Pet != nil || req.Gold != 0 ||
			req.FreeBag != 0 || req.FreePetSlots != 0 || len(req.Items)+len(req.Events)+len(req.Gates) != 0 ||
			cost.Gold != 0 || len(cost.Items) != 0 {
			return programs
		}
		road, err := w.compileScript2Route(p, nil)
		if err != nil || road.Destination.Floor != 1200 || road.Destination.At != (activities.Point{48, 37}) || road.Destination.Encounter != 0 {
			return programs
		}
		path := []classicWalkPoint{{residentPetTrailAnchor.x, residentPetTrailAnchor.y, 0}}
		for _, step := range road.Steps {
			if (step.Action != activities.RouteWalk && step.Action != activities.RouteWarp) || step.WalkOverride != (activities.Point{}) || step.ProtectPoint {
				return programs
			}
			if len(path) == 1 && !(step.Floor == fishingOutskirts && step.Action == activities.RouteWalk && step.At == (activities.Point{358, 461})) {
				continue
			}
			path = append(path, classicWalkPoint{step.At[0], step.At[1], step.To})
		}
		if len(path) == 1 {
			return programs
		}
		n := len(programs)
		w.classicWalkBuilder(&programs, "MM · ", "从练宠地接上萨村至柯尔克的 20 级看风景路线")(mmKelFromCamp, "20 级 · 练宠地经坑道到柯尔克 · 到景点", fishingOutskirts, path)
		if len(programs) > n {
			programs[n].Contract.Requires.WildLevel = req.WildLevel
			programs[n].Folder = "玛蕾菲雅 › 带MM看风景脚本"
		}
		break
	}
	return programs
}
