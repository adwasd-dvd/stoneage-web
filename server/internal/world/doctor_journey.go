package world

import (
	"fmt"

	"sa/server/internal/activities"
)

const doctorExit = "doctor-haru-exit"

type doctorCamp struct {
	id string
	doctorLeg
}

var doctorCamps = func() []doctorCamp {
	var camps []doctorCamp
	for _, leg := range doctorTrail {
		if leg.area == 0 {
			continue
		}
		camps = append(camps, doctorCamp{fmt.Sprintf("doctor-abu-%d", leg.floor), leg})
	}
	return camps
}()

// The walk ends before the first encounter at camp. Never change the
// player's battle pet, use a feather, or answer Haru for them.
func (w *World) withDoctorWalks(programs []*activities.Script) []*activities.Script {
	if w.game == nil || w.doctorNPC() == nil {
		return programs
	}
	add := w.classicWalkBuilder(&programs, "恐龙博士 · ", "哈鲁 event15_1，沿居民回村路径与阿布练宠点步行。")
	var path []classicWalkPoint
	for _, p := range doctorExitTrail {
		path = append(path, classicWalkPoint{p.x, p.y, p.to})
	}
	last := doctorExitTrail[len(doctorExitTrail)-1]
	if warp, ok := w.game.WarpAt(last.floor, last.x, last.y); ok && warp.ToFloor == 2000 {
		path = append(path, classicWalkPoint{warp.ToX, warp.ToY, 0})
		add(doctorExit, "哈鲁处返回渔村", 11006, path)
	}
	path = append(abuRoad(), abuLower()[0])
	for i, c := range doctorCamps {
		switch i {
		case 1:
			path = append(path, abuLower()[1:]...)
		case 2:
			path = append(path, abuUpper()[:6]...)
		}
		path = append(path, classicWalkPoint{c.x, c.y, 0})
		add(c.id, fmt.Sprintf("阿布练宠点（练至 %d 级）", c.level), 2000, path)
	}
	return programs
}

func doctorWalk(id string) bool {
	if id == doctorExit {
		return true
	}
	for _, c := range doctorCamps {
		if id == c.id {
			return true
		}
	}
	return false
}

// Reconstruct the next action from the same event bits and pet predicates
// as event15_1. A matching pet never establishes permission to surrender it.
func (w *World) doctorJourney(e *entity) (string, string) {
	if e.eventDone(16) {
		return "", "两项委托均已完成，无需再次交宠。"
	}
	if e.pets == nil || e.inv == nil || w.doctorNPC() == nil {
		return "", "请核对宠物栏、背包和哈鲁是否在场。"
	}
	event, level, name, payment := 15, 10, "鲁尼帖斯", "PET>14-74*1"
	if e.eventDone(15) {
		event, level, name, payment = 16, 16, "贝鲁卡", doctorPayment
	}
	toHaru := func(action string) (string, string) {
		switch e.floor {
		case 11006:
			return "", "到（11,11）找哈鲁，" + action
		case 100:
			if event == 15 && e.eventNow(15) {
				return "", "先回渔村，再选按进度继续。" + action
			}
			fallthrough
		case 2000, 11001, 11002, 11003, 11004, 11005:
			return doctorReturn, "向哈鲁带路。" + action
		default:
			return "", "先回渔村，再选按进度继续。" + action
		}
	}
	if !e.eventNow(event) {
		if e.char.Level < level {
			return "", fmt.Sprintf("人物满 %d 级再找哈鲁接取%s委托。", level, name)
		}
		return toHaru("手动接取" + name + "委托。")
	}
	cond := parseExPet(payment)
	first, count, young := -1, 0, -1
	for i, p := range e.pets.Pets {
		if cond.match(p, "", false) {
			if first < 0 {
				first = i
			}
			count++
		} else if event == 16 && p != nil && p.TempNo == 191 && !p.EventPet && p.Level < 30 {
			if young >= 0 {
				young = PetSlots
			} else {
				young = i
			}
		}
	}
	if first >= 0 {
		p := e.pets.Pets[first]
		msg := fmt.Sprintf("哈鲁按栏位优先选第%d栏%s（%d 级，%s）。请核对交付预览，选错就取消。", first+1, name, p.Level, p.displayName())
		if count > 1 || young >= 0 || p.Owner != e.char.ID || p.Away || p.Guard || p.CommissionID != 0 || p.MailItem != nil || len(p.Items) > 0 {
			return "", "请先核对同种宠物、归属与保护状态。" + msg
		}
		if event == 15 && w.freeBagSlots(e) == 0 {
			return "", "请先留一格背包。" + msg
		}
		return toHaru(msg)
	}
	if e.floor >= 11001 && e.floor <= 11006 {
		return doctorExit, "已接取" + name + "委托，先步行返回渔村。"
	}
	if event == 16 && young >= 0 {
		if young == PetSlots {
			return "", "有多只未满 30 级的贝鲁卡，请先确定培养对象。"
		}
		p := e.pets.Pets[young]
		if p.Owner != e.char.ID || p.Away || p.Guard || p.CommissionID != 0 || p.MailItem != nil || p.HP <= 0 {
			return "", "请先核对贝鲁卡的归属、状态和体力。"
		}
		for _, c := range doctorCamps {
			if p.Level >= c.level {
				continue
			}
			msg := fmt.Sprintf("第%d栏贝鲁卡 %d 级。到阿布洞窟 %d（%d,%d）后手动设为战宠，练至 %d 级再继续。", young+1, p.Level, c.floor, c.x, c.y, c.level)
			if e.floor == c.floor && max(abs(e.x-c.x), abs(e.y-c.y)) <= 3 {
				return "", msg
			}
			if e.floor == 2000 || e.floor == 100 || e.floor >= 10001 && e.floor <= c.floor {
				return c.id, msg
			}
			return "", "先回渔村再继续。" + msg
		}
	}
	if e.pets.free() < 0 {
		return "", "请先留一格宠物栏。"
	}
	if event == 15 {
		return doctorKatanSpot.assistID(), "从渔村或卡坦出发，抓到 15–16 级鲁尼帖斯后回渔村。愿藏守桥时手动挑战。"
	}
	if e.floor == 3300 || e.floor == 200 {
		return doctorCapture, "捕捉 1 级贝鲁卡，抓到后回渔村继续培养。"
	}
	return "", "请先到乌鲁力村（3300）再继续。单人羽毛 13071，飞行前检查货物与传送限制。"
}

const doctorGuide = "辅助里按任务选「恐龙博士 · 按进度继续」。人物 10 级起从渔村找哈鲁（11006，11,11），手动接取第一项。交至少 15 级的鲁尼帖斯，留一格背包领奖。完成后人物满 16 级再接第二项，交至少 30 级的贝鲁卡可得布克布克。可从乌鲁力村抓 1 级贝鲁卡，回渔村后到阿布洞窟一、五、六层依次练至 20、25、30 级。哈鲁按栏位收第一只合格宠物，确认前核对名字、等级与栏位。"
