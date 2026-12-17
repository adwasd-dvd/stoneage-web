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

// Wounded characters can roll a health hint instead of EVENTRUN29.
// Give the next world tick a chance to retry, also for a blocked drop.
// Never treat a completed walk as proof that the cap changed.
type sceneryTalk struct {
	pet     *Pet
	tries   int
	crowded int
}

func (w *World) trySceneryTalk(e *entity, program *activities.Script, talk *sceneryTalk) (detail string, raised, retry bool) {
	if program == nil || !retryScenery(program.ID) {
		return "未登记的景点", false, false
	}
	d := w.importedAssistRoutes[program.ID]
	level := sceneryLevel(program.ID)
	if d.program != program || e.floor != d.floor || e.x != d.anchor.x || e.y != d.anchor.y {
		return "未在指定景点，未解除 MM 上限", false, false
	}
	stop := e.aiActor.resident.sceneryStop(e.floor)
	resuming := talk == stop.talk || (program.ID == mmKelFromCamp || program.ID == blueSceneryID || kinzoDestination(level, d.floor)) && (talk.crowded > 0 || talk.tries > 0)
	pick := w.pickSceneryPet(e, level, d.floor, resuming)
	crowded := false
	if stop.id == program.ID || stop.talk != nil && kinzoCrossing(program.ID) == level && kinzoLevel(stop.id) == level {
		defer func() { *stop.talk = *talk }()
		if pick.pet != nil {
			_, _, room := w.sceneryDropPosition(e)
			crowded = !room || w.petDropBlock(e, pick.slot) != ""
			// A deferred visit needs the same task evidence as a wake-up.
			if crowded && (program.ID == mmKelFromCamp || program.ID == blueSceneryID || kinzoDestination(level, d.floor)) && !resuming {
				pick = w.pickSceneryPet(e, level, d.floor, true)
			}
		}
	}
	pet := pick.pet
	if pet == nil || talk.pet != nil && talk.pet != pet {
		return "请核对本人 MM 和附近空位，未解除上限", false, false
	}
	talk.pet = pet
	if crowded {
		talk.crowded++
		return stop.name + "周围拥挤，暂缓放宠", false, talk.crowded < sceneryCrowdLimit
	}
	talk.tries++
	detail, raised = w.talkToSceneryPet(e, program, level, pick)
	if raised {
		return detail, true, false
	}
	if detail == "" {
		return "对话条件有变，未解除 MM 上限", false, false
	}
	return detail, false, talk.tries < sceneryTalkLimit
}

func retryScenery(id string) bool {
	return id == blueSceneryID || campScenery(id) || kinzoLevel(id) != 0 || kinzoCrossing(id) != 0
}
