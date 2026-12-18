package world

import (
	"strconv"

	"sa/server/internal/proto"
)

func (k katanCatch) siteID() string { return "quest:katan-site-" + strconv.Itoa(k.temp) }

func fishSiteTarget(id string) *katanCatch {
	for i, k := range katanHunts {
		if k.siteID() == id {
			return &katanHunts[i]
		}
	}
	return nil
}

func (w *World) hasOtherFish(e *entity, target katanCatch) bool {
	for _, other := range katanHunts {
		if other.floor == target.floor || !w.currentFish(e, other) {
			continue
		}
		for _, pet := range e.pets.Pets {
			if katanProspect(pet) && pet.TempNo == other.temp {
				return true
			}
		}
	}
	return false
}

func (w *World) fishSiteEntry(e *entity, k katanCatch) proto.AssistScript {
	return proto.AssistScript{ID: k.siteID(), Title: "卡坦捉鱼 · 步行去抓" + k.pet, Native: true, Category: "任务", Folder: "版本任务 › 1.82",
		Purpose: "从卡坦、阿布一层或另一处鱼点步行，到捕获点停止。", Steps: []string{"愿藏守桥请手动挑战。双向穿过海底洞窟需通行证 2422，缺证请在柯奥（86,107）自行购买。", "抵达后刷新目录，另选抓宠。"}, Reason: w.fishSiteBlock(e, k)}
}

func (w *World) fishSiteBlock(e *entity, k katanCatch) string {
	if why := w.fishCandidateBlock(e, k); why != "" {
		return why
	}
	if e.party != nil || e.bus != nil || e.pets.free() < 0 {
		return "请单人步行，留一格宠物栏"
	}
	if katanProspect(w.petAt(e, e.pets.Battle)) || katanProspect(w.petAt(e, e.pets.Ride)) {
		return "请让待交的鱼休息"
	}
	switch e.floor {
	case 10001, 100, 1100, 10201:
	case 10202:
	case 10203, 200:
		if k.floor == 10201 && w.fishGate(e, false) == nil {
			return "请备好海底洞窟通行证 2422，并核对返程关卡"
		}
	default:
		return "请先到卡坦、阿布一层或柯奥沿线"
	}
	if k.floor == 200 && (e.floor == 1100 || e.floor == 10201) && !w.hasItem(e, 2422) {
		return "请在柯奥（86,107）自行购买通行证 2422，再继续"
	}
	return ""
}

func fishSiteExit(floor int) aiWaypoint {
	switch floor {
	case 10001:
		return aiWaypoint{x: 40, y: 3, exitFloor: 100}
	case 100:
		return aiWaypoint{x: 470, y: 631, exitFloor: 1100}
	case 1100:
		return aiWaypoint{x: 96, y: 62, exitFloor: 10201}
	case 10201:
		return aiWaypoint{x: 18, y: 48, exitFloor: 10202}
	case 10202:
		return aiWaypoint{x: 33, y: 49, exitFloor: 10203}
	case 10203:
		return aiWaypoint{x: 31, y: 46, exitFloor: 200}
	}
	return aiWaypoint{}
}
