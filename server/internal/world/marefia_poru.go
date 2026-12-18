package world

import (
	"fmt"
	"slices"
	"strconv"

	"sa/server/internal/activities"
)

const mmPoruReturn = "mm-journey-poru-return"
const poruReturnAdvice = "一代 MM 25–29 级且上限 30 时，中途回村先整理背包、补药。有单人羽毛（13065）可手动去福村，再到奇努伊（40,79），单人花 1000 石币坐加美航空，落地后按进度继续，直接回波拉岛练宠点，无需重复看风景。"

func poruRaised(e *entity, m *Pet) bool {
	return m != nil && !m.Away && m.Owner == e.char.ID && m.TempNo == transPetRebel && m.Level >= 25 && m.Level < 30 && m.LimitLevel == 30
}

// The original airport walk passes the practice point just before entering
// the scenery building. Rebuild only its walking prefix, without any dialogue.
func (w *World) withPoruReturn(programs []*activities.Script) []*activities.Script {
	for _, p := range programs {
		if p.ID != mmAirportWalk || p.Unavailable != "" || p.Floor != 5543 {
			continue
		}
		var path []classicWalkPoint
		outside := false
		for _, op := range p.Code {
			if len(op) != 3 {
				break
			}
			switch op[0] {
			case "set", "waitmap":
				continue
			case "chmap":
				if outside || !slices.Equal(op, []string{"chmap", "30", "13"}) {
					return programs
				}
				path = append(path, classicWalkPoint{30, 13, 5540})
				outside = true
			case "walkpos":
				x, ex := strconv.Atoi(op[1])
				y, ey := strconv.Atoi(op[2])
				if ex != nil || ey != nil {
					return programs
				}
				path = append(path, classicWalkPoint{x, y, 0})
				if outside && x == poruPracticeAnchor.x && y == poruPracticeAnchor.y {
					n := len(programs)
					w.classicWalkBuilder(&programs, "MM · ", poruReturnAdvice)(mmPoruReturn, "25–29 级 · 下机后返回波拉岛练宠点", 5543, path)
					if len(programs) > n {
						programs[n].Folder = "玛蕾菲雅 › 带MM看风景脚本"
					}
					return programs
				}
			default:
				return programs
			}
		}
	}
	return programs
}

func (w *World) poruJourney(e *entity) (string, string) {
	switch e.floor {
	case 5542:
		if w.importedAssistRoutes[mmPoruPractice].script != nil {
			return mmPoruPractice, poruPracticeAdvice
		}
		return "", poruPracticeAdvice
	case 5540, 5543:
		if e.floor == 5540 && max(abs(e.x-poruPracticeAnchor.x), abs(e.y-poruPracticeAnchor.y)) <= 10 {
			return "", "已到波拉岛练宠点，检查补给并练到 30 级。"
		}
		d := w.importedAssistRoutes[mmPoruReturn]
		if d.script != nil {
			if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
				return mmPoruReturn, "直接走到波拉岛练宠点（226,430），练到 30 级。"
			}
		}
		return "", "检查下机路线，目标是波拉岛 5540（226,430）。"
	case fishingVillage, fishingElderHouse, 5000, 31301, 40, 6000:
		if e.party != nil || residentHasFreight(e) || w.automaticWarpBlocked(e) {
			return "", "先检查队伍、货物和传送限制。"
		}
		n, _ := w.mirandaPlane()
		if block := w.mirandaBoardingBlock(e, n); block != "" {
			return "", block
		}
		if w.freeBagSlots(e) == 0 {
			return "", "背包已满，先整理背包，给战斗掉落留空位。"
		}
		if e.char.Gold < 1000 {
			return "", "先备齐去米兰达的 1000 石币机票钱。"
		}
		if w.residentRecoverySlotFor(e, true, false, 1) < 0 {
			if at, q := w.poruSupplyLanding(e); at != nil {
				return "", fmt.Sprintf("可手动使用福尔德单人羽毛（13065），到福村再点继续，补药 %d 份需 %d 石币，另留 1000 石币乘机。", q.doses, q.total())
			}
			return "", "先备好恢复体力的药，再乘机返岛。"
		}
		if w.importedAssistRoutes[mmPoruReturn].script == nil {
			return "", "下机后的返岛路线不可用，暂勿使用羽毛或购票。"
		}
		if e.floor == 6000 {
			return flightHint(e)
		}
		d := w.importedAssistRoutes[flightStop]
		if d.script == nil {
			return "", "请先检查福村乘机和返岛路线。"
		}
		if e.floor == fishingVillage || e.floor == fishingElderHouse {
			if w.airportFeatherSlot(e) >= 0 {
				return "", "可手动使用福尔德单人羽毛（13065）。到福村后按进度继续，单人登机需 1000 石币。"
			}
			return "", poruReturnAdvice
		}
		if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
			return flightStop, "步行至奇努伊，单人确认登机，票价 1000 石币。"
		}
	}
	return "", poruReturnAdvice
}

func (w *World) residentPoruReturn(e *entity) *Pet {
	slot, m, block := journeyPet(e)
	if block != "" || !poruRaised(e, m) || m.EnemyID != 1479 || e.floor == 5542 || e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle) || !w.marefiaRouteReady(e, mmPoruReturn, 5543, 5540) {
		return nil
	}
	// Only spend the last ticket without medicine if a fresh order is
	// feasible at its destination. All later legs require actual recovery.
	if w.residentRecoverySlotFor(e, true, false, 1) < 0 {
		landing, _ := w.poruSupplyLanding(e)
		if landing == nil || w.residentMMFordSupply(landing) != m {
			return nil
		}
		return m
	}
	at := *e
	at.floor, at.x, at.y = 5540, poruPracticeAnchor.x, poruPracticeAnchor.y
	if w.residentPetPracticeOffer(&at) != slot {
		return nil
	}
	return m
}

// Quote from the projected inventory, never spend the ticket for a preview.
func (w *World) poruSupplyLanding(e *entity) (*entity, mmFordOrder) {
	if e.floor != fishingVillage && e.floor != fishingElderHouse {
		return nil, mmFordOrder{}
	}
	i := w.airportFeatherSlot(e)
	if i < 0 {
		return nil, mmFordOrder{}
	}
	landing, bag := *e, *e.inv
	bag[i] = nil
	landing.inv = &bag
	landing.floor, landing.x, landing.y = 5000, 45, 53
	q, ok := w.mmFordQuote(&landing)
	if !ok || q.doses == 0 || q.cap != 30 {
		return nil, mmFordOrder{}
	}
	return &landing, q
}
