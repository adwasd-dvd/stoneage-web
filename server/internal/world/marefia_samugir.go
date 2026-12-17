package world

import "sa/server/internal/activities"

const mmSamugir = "mm-samugir-10"

// Return from the supervised outdoor camp along the existing Samugir
// training trail. Skip its southern detour and enter via the public gate.
func (w *World) withSamugirScenery(programs []*activities.Script) []*activities.Script {
	if w.game == nil {
		return programs
	}
	gate, ok := w.game.WarpAt(fishingOutskirts, 638, 492)
	if !ok || gate.Free != "" || gate.Period != "" || gate.ToFloor != 1000 || gate.ToX != 50 || gate.ToY != 117 {
		return programs
	}
	if floor, next := w.marefiaScenery(transPetRebel, 10, 1000); floor != 1000 || next != 15 {
		return programs
	}
	var path []classicWalkPoint
	for i := len(residentPetSamugirTrail) - 1; i >= 1; i-- {
		pt := residentPetSamugirTrail[i]
		path = append(path, classicWalkPoint{pt.x, pt.y, 0})
	}
	path = append(path, classicWalkPoint{638, 492, 1000}, classicWalkPoint{50, 116, 0}, classicWalkPoint{56, 109, 0})
	n := len(programs)
	w.classicWalkBuilder(&programs, "MM · ", "一代 ptalk01 10 级，村外练宠路回萨姆吉尔村")(mmSamugir, "一代 10 级 · 练宠地步行回萨姆吉尔村 · 到景点", fishingOutskirts, path)
	if len(programs) > n {
		programs[n].Folder = "玛蕾菲雅 › 带MM看风景脚本"
	}
	return programs
}
