package world

import (
	"fmt"

	"sa/server/internal/activities"
)

const mmKatanApproach = "mm-journey-katan-camp"
const mmKatanApproachHint = "先从渔村步行到萨伊那斯练宠地（365,440）。到站再选卡坦，核对战力和补给，过桥时可能需要挑战愿藏。"
const mmPoruPractice = "mm-journey-poru-practice"

func mmPracticeWalk(id string) bool {
	return id == mmPoruReturn || id == mmKatanApproach || id == mmFourthWalk || id == mmFinalWalk || id == mmRedWalk || id == mmDeepWalk || id == mmDanaWalk || id == mmFordWalk || id == mmKelReturn || id == mmKelPractice || id == mmPoruPractice
}

const mmKelPractice = "mm-journey-kel-practice"

func (w *World) withMarefiaJourney(programs []*activities.Script) []*activities.Script {
	n := len(programs)
	w.classicWalkBuilder(&programs, "MM · ", "渔村羽毛落点到祖母，手动核对消耗后再镶嵌")(mmSocketWalk, "渔村祖母镶嵌灵石", fishingVillage, []classicWalkPoint{{64, 58, 0}, {48, 48, 0}})
	if len(programs) > n {
		programs[n].Folder = "玛蕾菲雅 › 灵石"
		programs[n].Purpose = "仅带路到渔村（49,47）祖母旁。预览返程后再确认用票，镶嵌消耗一颗灵石，由你手动对话，结果随机。"
	}
	n = len(programs)
	w.classicWalkBuilder(&programs, "MM · ", "柯尔克解限后从村内进入坑道第三层，抵达练宠点停止")(mmKelPractice, "20–24 级 · 柯尔克到坑道练宠点", 1200, []classicWalkPoint{
		{48, 37, 0}, {kelPracticeExit.x, kelPracticeExit.y, kelPracticeExit.exitFloor}, {kelPracticeAnchor.x, kelPracticeAnchor.y, 0},
	})
	if len(programs) > n {
		programs[n].Folder = "玛蕾菲雅 › 带MM看风景脚本"
	}
	n = len(programs)
	w.classicWalkBuilder(&programs, "MM · ", "一代米兰达解限后走到波拉岛练宠点")(mmPoruPractice, "25–29 级 · 米兰达机场到波拉岛练宠点", 5542, []classicWalkPoint{{31, 22, 0}, {poruPracticeExit.x, poruPracticeExit.y, poruPracticeExit.exitFloor}, {poruPracticeAnchor.x, poruPracticeAnchor.y, 0}})
	if len(programs) > n {
		programs[n].Folder = "玛蕾菲雅 › 带MM看风景脚本"
	}
	path := marinasExitWalk()
	for _, pt := range residentPetMarinusTrail {
		path = append(path, classicWalkPoint{pt.x, pt.y, 0})
	}
	n = len(programs)
	w.classicWalkBuilder(&programs, "MM · ", mmKatanApproachHint)(mmKatanApproach, "一代 15 级 · 渔村到练宠地接卡坦", fishingVillage, path)
	if len(programs) > n {
		programs[n].Folder = "玛蕾菲雅 › 带MM看风景脚本"
	}
	return w.withPoruReturn(programs)
}

func journeyPet(e *entity) (int, *Pet, string) {
	var m *Pet
	slot := -1
	for i, p := range e.pets.Pets {
		if p == nil || (p.TempNo != transPetRebel && p.TempNo != transPetRebl2) || p.Owner != e.char.ID {
			continue
		}
		if m != nil {
			return -1, nil, "有多只本人的 MM，请按目标宠物手选原分段。"
		}
		slot, m = i, p
	}
	if m != nil && (m.Away || m.Guard || m.HP <= 0 || m.CommissionID != 0 || m.MailItem != nil) {
		return -1, nil, "请先收回本人 MM，检查体力、守护、委托和邮件状态。"
	}
	return slot, m, ""
}

// Rebuild from native pet state. A finished walk is never evidence of a cap change.
func (w *World) marefiaJourney(e *entity) (string, string) {
	return w.mmJourneyChoice(e, true)
}

// An optional stone return must not veto an explicitly selected practice walk.
func (w *World) mmJourneyChoice(e *entity, offerReturn bool) (string, string) {
	if e.pets == nil || e.inv == nil {
		return "", "请先读取宠物和背包。"
	}
	slot, m, block := journeyPet(e)
	if block != "" {
		return "", block
	}
	if w.groundMarefia(e) {
		return "", "本人 MM 已放出。点它对话，确认上限并收回后再继续。"
	}
	if m == nil {
		if e.eventDone(70) {
			return "", "已领过 MM，请先带上本人的玛蕾菲雅。"
		}
		return w.shinzoHandoff(e)
	}
	progress := fmt.Sprintf("MM %d/%d · ", m.Level, m.LimitLevel)
	if m.Level >= 65 {
		progress += mmStoneProgress(m) + w.mmStoneNext(e, m)
		if offerReturn && w.mmPlayerReturn(e) {
			return mmSocketWalk, progress + "选回渔村，核对羽毛后确认。落地再点按进度继续。"
		}
		if offerReturn && e.floor == fishingVillage && w.importedAssistRoutes[mmSocketWalk].script != nil && w.mmPlayerStone(e) != 0 {
			if max(abs(e.x-49), abs(e.y-47)) <= 1 {
				return "", progress + "已在祖母旁，请手动对话。"
			}
			return mmSocketWalk, progress
		}
	}
	if m.Level >= 79 {
		return "", progress + w.petCaveAdvice(e)
	}
	if e.floor == 999 || e.party != nil && e.party.leader() != nil && e.party.leader().bus != nil {
		return "", progress + "请等航班到站。"
	}
	if offerReturn && e.floor == 3000 && m.Level == 40 && m.LimitLevel == 40 && m.TempNo == transPetRebel && m.EnemyID == 1479 && w.airportFeatherSlot(e) >= 0 && !w.hasItem(e, 13063) {
		if reason := w.forestShortage(e); reason != "" {
			progress += reason
		}
		if a, q := w.kelEntry(e); a.ID != "" && q.forest {
			return a.ID, progress + a.Purpose
		}
	}
	if a, _ := w.blueEntry(e); a.ID != "" {
		return a.ID, progress + a.Purpose
	}
	if a, q := w.mmFordSupplyEntry(e); a.ID != "" {
		// Already supplied players may take the cave walk directly. The
		// optional shopping order remains available from the catalog.
		if fordStockCap(q.cap) && e.floor == 5000 && (!offerReturn || !isResident(e) && q.feather == 0 && q.energy == 0 && w.kelDoses(e) >= campDoses) {
			if q.stored {
				progress += fordStoredAdvice
			}
			return mmFordWalk, progress + practiceTripFor(q.cap).training()
		}
		return a.ID, progress + a.Purpose
	}
	if m.Level < m.LimitLevel {
		switch {
		case fordStage(e, m):
			// The final practice has no scenery dialogue or drop/pickup.
			if m.LimitLevel != 79 {
				grown := *m
				grown.Level = m.LimitLevel
				if !w.canCareForPet(e, &grown) {
					return "", progress + fmt.Sprintf("练满后无法收回 MM。请先将人物升到 %d 级或检查收宠装备。", grown.Level-20)
				}
				if reason := petDropRestriction(e, slot); reason != "" {
					return "", progress + reason
				}
			}
			id, hint := w.fordHint(e, m)
			return id, progress + hint
		case kelReturnStage(e, m):
			progress += w.kelShortage(e, m)
			// Keep restocking in the recommended journey. A player already
			// in Samugir can explicitly choose the mine walk without shopping.
			if a, _ := w.kelMedicine(e); a.ID != "" && (offerReturn || e.aiActor != nil || e.floor != 1000) {
				return a.ID, progress + a.Purpose
			}
			if a, _ := w.kelEntry(e); a.ID != "" {
				return a.ID, progress + a.Purpose
			}
			switch e.floor {
			case 1000, 100, 10101, 10102, 10103:
				if e.floor == 10103 && max(abs(e.x-kelPracticeAnchor.x), abs(e.y-kelPracticeAnchor.y)) <= 2 {
					return "", progress + fmt.Sprintf("已到坑道练宠点。检查补给，练到 %d 级后再继续。", m.LimitLevel)
				}
				if route := w.importedAssistRoutes[mmKelReturn].script; route != nil && (e.floor == 1000 || route.IncludesFloor(e.floor)) {
					if _, _, ok := w.nativeTrainingRouteStep(e, w.importedAssistRoutes[mmKelReturn], -1); ok {
						return mmKelReturn, progress + kelPracticeRoad
					}
				}
			}
			if e.floor == 1000 {
				return "", progress + "已在萨村，检查路线起点（93,101）。" + kelPracticeRoad
			}
			if w.kelFlightBlocked(e) {
				return "", progress + kelNoFlight + kelPracticeRoad
			}
			if w.samugirPracticeTicket(e) >= 0 {
				return "", progress + "可手动使用萨村单人羽毛（13061）。" + kelPracticeRoad
			}
			return "", progress + "请先自行前往萨村。" + kelPracticeRoad
		case poruRaised(e, m):
			id, hint := w.poruJourney(e)
			return id, progress + hint
		case kelPracticeStage(e, m):
			if e.floor == 1200 && w.importedAssistRoutes[mmKelPractice].script != nil {
				return mmKelPractice, progress + kelPracticeAdvice
			}
			return "", progress + kelPracticeAdvice
		case katanPracticeStage(e, m):
			return "", progress + w.katanReturnAdvice(e)
		}
		return "", progress + fmt.Sprintf("请带这只 MM 练到 %d 级后再看风景。", m.LimitLevel)
	}
	floor, next := w.marefiaScenery(m.TempNo, m.Level, e.floor)
	if floor == 0 || next <= m.Level || m.Level != m.LimitLevel {
		return "", progress + "请核对宠物等级上限和当前对话。"
	}
	if !w.canCareForPet(e, m) {
		return "", progress + fmt.Sprintf("请勿放出 MM。先将人物升到 %d 级或检查收宠装备。", m.Level-20)
	}
	if !w.sceneryPetAvailable(e, slot, m.Level) {
		return "", progress + "请先检查 MM 是否可放出，解除占用后继续。"
	}
	if floor == 1400 && m.Level == 15 && m.TempNo == transPetRebel && w.importedAssistRoutes[mmKatanFromCamp].script != nil {
		if hint := w.katanApproachHint(e); hint != "" {
			return mmKatanApproach, progress + hint
		}
	}
	if m.Level == 65 && w.freeBagSlots(e) < 3 {
		return "", progress + "先留三个道具空位接花。"
	}
	if floor == e.floor {
		if hint := w.petDropBlock(e, slot); hint != "" {
			return "", progress + hint
		}
		return "", progress + sceneryAdvice(m.TempNo, m.Level, floor, next)
	}
	if m.Level == 60 && floor == 31901 || m.Level == 65 && floor == 30703 {
		id, hint := w.mmCaveRoad(e, m.Level, floor)
		if m.Level == 60 && (e.floor == 30104 || w.beforeQuarry(e)) {
			hint = w.quarryWarning(e) + hint
		}
		return id, progress + hint
	}
	if m.Level == 25 && m.TempNo == transPetRebel && e.floor != 5543 && e.floor != 5540 {
		if e.floor == 31301 || e.floor == 40 {
			d := w.importedAssistRoutes[flightStop]
			if d.script != nil && d.script.IncludesFloor(e.floor) {
				if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
					return flightStop, progress + "继续走到奇努伊乘机点，单人确认登机。"
				}
			}
		}
		if e.floor == 10103 {
			if e.party != nil || residentHasFreight(e) || w.automaticWarpBlocked(e) || noWarpFloors[e.floor] {
				return "", progress + "先检查队伍、货物和传送限制，暂勿使用羽毛。"
			}
			if def := w.game.Items[13065]; w.hasItem(e, 13065) && def != nil && def.UseFunc == "ITEM_useWarp" && def.Argument == "0 5000 45 53" && def.Field != 1 {
				return "", progress + "可手动使用福尔德单人羽毛（13065），到福村后继续前往乘机点。"
			}
		}
		id, hint := flightHint(e)
		return id, progress + hint
	}
	if m.Level == 30 && m.TempNo == transPetRebel && floor == 4000 && e.floor != 3000 && e.floor != 200 {
		if hint := w.kaluHealthBlock(e); hint != "" {
			return "", progress + hint
		}
		if a, _ := w.kaluEntry(e); a.ID != "" {
			return a.ID, progress + a.Purpose
		}
		leg, _ := w.kaluFeather(e)
		switch leg {
		case mmKaluDirect:
			return "", progress + "可手动使用卡鲁它那单人羽毛（13064），落地后继续。"
		case mmKaluViaJaja:
			return "", progress + "可手动使用加加村单人羽毛（13063），落地后继续。"
		}
		if !w.hasItem(e, 13044) && w.storedKaluTicket(e) {
			return "", progress + "寄放店有去卡鲁它那或加加村的羽毛，请先取票再继续。"
		}
		return "", progress + "请先到加加村（3000）或卡鲁它那（4000），检查单人羽毛和传送限制。"
	}
	hint := fmt.Sprintf("目标地图 %d，请先到对应路线起点。", floor)
	if trip := fordTripFor(m.Level); trip != nil && floor == trip.dest && m.TempNo == transPetRebel {
		hint = trip.advice
		if !trip.allowed(e) || e.party != nil {
			return "", progress + hint
		}
		if e.floor == trip.site().floor {
			if w.kelFlightBlocked(e) {
				return "", progress + kelNoFlight + hint
			}
			if trip.ticket(w, e) >= 0 && w.importedAssistRoutes[trip.walk].script != nil {
				return "", progress + fmt.Sprintf("可手动使用%s单人羽毛（%d）。", trip.village, trip.item) + hint
			}
			return "", progress + hint
		}
	}
	if kinzoDestination(m.Level, floor) {
		hint = kinzoAdvice
		if e.floor == 10103 && m.TempNo == transPetRebel && (m.Level == 35 || m.Level == 40) {
			if w.kelFlightBlocked(e) {
				return "", progress + kelNoFlight + kinzoAdvice
			}
			if w.jajaFeather(e) < 0 {
				return "", progress + w.kelReturnShortage(e, 1) + "请自行到加加村。" + kinzoAdvice
			}
			return "", progress + "换回主战宠，检查体力和补给，手动使用加加村单人羽毛（13063）或自行到加加村。" + kinzoAdvice
		}
	}
	for _, p := range w.assistPrograms {
		if sceneryLevel(p.ID) != m.Level {
			continue
		}
		route := w.importedAssistRoutes[p.ID].script
		if route == nil || len(route.Steps) == 0 {
			continue
		}
		if kinzoLevel(p.ID) != 0 && kinzoWrongBank(e, p.ID) {
			continue
		}
		// A shared map alone does not establish that a route is reachable.
		resume := (fordResume(p.ID, e.floor) || p.ID == mmAirportWalk && e.floor == 5540 || p.ID == mmKaluWalk && e.floor == 200 || kinzoCrossing(p.ID) != 0 && e.floor == 200 && e.y <= 507) && route.IncludesFloor(e.floor)
		if p.Floor != e.floor && !resume {
			continue
		}
		if resume || kinzoLevel(p.ID) != 0 {
			if _, _, ok := w.nativeTrainingRouteStep(e, w.importedAssistRoutes[p.ID], -1); !ok {
				continue
			}
		}
		k := w.sceneryKnowledge(e, p.ID)
		if k == nil {
			continue
		}
		if k.Phase == "gate" {
			hint = k.Next
		}
		if k.Phase == "travel" {
			return p.ID, progress + k.Next
		}
	}
	return "", progress + hint
}

func (w *World) kaluHealthBlock(e *entity) string {
	below := max(35, e.assist.healHP)
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*100 < hp*below {
		return fmt.Sprintf("请先将人物体力恢复到 %d%%，再使用羽毛前往卡鲁它那。", e.assistResumePercent(below))
	}
	return ""
}

// Check the whole current map: walking to a shop can take a dropped
// spirit out of sight, but it still needs to be picked up before travel.
func (w *World) groundMarefia(e *entity) bool {
	for _, o := range w.floors[e.floor] {
		if g := o.ground; g != nil && g.owner == e.char.ID {
			if p := g.pet; p != nil && p.Owner == e.char.ID && (p.TempNo == transPetRebel || p.TempNo == transPetRebl2) {
				return true
			}
		}
	}
	return false
}
