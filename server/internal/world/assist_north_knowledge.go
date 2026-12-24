package world

import (
	"strings"

	"sa/server/internal/proto"
)

// North manuscripts 34 and 37 share the three commissions but depart
// in different directions. The notes never authorize starting a task.
func (w *World) mengKnowledge(e *entity, a proto.AssistScript) *questKnowledge {
	k := &questKnowledge{Quest: a.Title, Level: e.char.Level, RequiredLevel: 30, FreeBag: w.freeBagSlots(e), Phase: "prepare", Next: a.Reason}
	if t := e.assistTask; t != nil && t.start.ID == mengID && t.meng != nil && !e.eventDone(9) {
		m := t.meng
		if len(m.legs) == 0 || e.party != nil || m.signature != w.mengHash(e) || m.legs[0].route.Floor != e.floor {
			k.Phase, k.Next = "unconfirmed", "委托、物资或位置变化，请重新确认梦德路线。"
		} else {
			k.Phase, k.Next = "route", m.legs[0].title
			if residentHasFreight(e) || w.automaticWarpBlocked(e) {
				for _, leg := range m.legs {
					if leg.route.Action == "feather" {
						k.Phase, k.Next = "unconfirmed", "返程飞行受限，请先核对携带物。"
						break
					}
				}
			}
		}
		return k
	}
	switch {
	case e.eventDone(9):
		k.Phase = "done"
		switch {
		case !e.eventDone(10) || !e.eventDone(11) || !e.eventDone(12):
			k.Phase, k.Next = "unconfirmed", "柯尔克已领奖，三村记录不全，先核对进度。"
		case e.eventNow(13):
			k.Next = "梦德已领奖，萨顿委托进行中，请查看萨顿家秘药。"
		case e.eventDone(13):
			k.Next = "梦德和萨顿均已交付。"
		case w.hasItem(e, 2474) && !e.eventDone(37) && !e.eventNow(37) && !e.eventDone(38) && !w.hasItem(e, 2687):
			k.Next = "北岛十连备选路线需渔村、柯奥单人羽毛，飞到柯奥后留四格接萨顿。"
			home, block := w.checkReturnHome(e)
			switch {
			case e.party != nil:
				k.Next += "请先单独行动。"
			case block != returnHomeAllowed:
				k.Next += block.message()
			case home.Floor != 2006 && home.Floor != 7407 && home.Floor != 7119 && home.Floor != 7203 && home.Floor != 7305:
				k.Next += "当前记录点不在渔村或伊甸四城，请先核对路线。"
			default:
				k.Next += "回记录点前请核对寄放余票和费用。"
			}
		case e.eventDone(38) && w.hasItem(e, 2415) && !w.hasItem(e, 2474) && w.countItem(e, 2471) < 8:
			k.Next = "北岛六连后续路线为回萨村寄放，再核对超特级矿证书。"
		default:
			k.Next = "梦德三村均已领奖。"
		}
	case a.Reason != "" && (e.eventDone(10) || e.eventDone(11) || e.eventDone(12) || w.hasItem(e, 2419) || w.hasItem(e, 2420)):
		var left []string
		if !e.eventDone(11) {
			left = append(left, "卡坦")
		}
		if !e.eventDone(10) {
			left = append(left, "霍特尔")
		}
		k.Phase = "partial"
		k.Next = a.Reason + "。请核对" + strings.Join(append(left, "柯尔克"), "、") + "的谢礼，保留保护石。"
	case a.Reason == "" && len(a.Steps) > 0:
		k.Phase, k.Next = "route", a.Steps[0]
	}
	return k
}

func (w *World) sadonKnowledge(e *entity, a proto.AssistScript, p sadonPhase) *questKnowledge {
	k := &questKnowledge{Quest: a.Title, Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "prepare", Next: a.Reason}
	if e.eventDone(13) {
		k.Phase = "done"
		if w.north34Counter(e) {
			k.Next = "萨顿已交件，下一段可选水田家送信。" + w.north34MailHint(e)
		}
		return k
	}
	if !e.eventNow(13) {
		k.RequiredLevel = sadonMinLevel
	}
	_, k.NeedFree, _ = w.sadonInventory(e)
	switch {
	case a.Reason != "":
		k.Phase = "unconfirmed"
	case e.assistTask != nil && e.assistTask.start.ID == sadonID && !e.assistTask.sadonMatches(p, a.MaterialIDs, e.fight != nil):
		k.Phase, k.Next = "unconfirmed", "传家宝或足迹进度有变，请重新确认。"
	case p == sadonBegin:
		k.Phase, k.Next = "accept", sadonSteps[p]
	case p == sadonReturn:
		k.Phase, k.Next = "submit", sadonSteps[p]
	case p >= sadonReplace && p <= sadonThree:
		k.Phase, k.Next = "continue", sadonSteps[p]
	}
	return k
}

const sadonApproachRecheck = "暂停前寻路失败。暂停后已核实老人萨顿在原坐标，接取条件满足，已重新找到到他身旁的路。这是同地图步行，不涉及过图。retry 只恢复走近萨顿的原步骤，到达后仍由引擎复核接取条件。"

func (w *World) sadonApproachConfirmed(e *entity, t *playerAssistTask, p assistHelpPlan) bool {
	k := p.QuestKnowledge
	if t.start.ID != sadonID || t.sadon != sadonBegin || k == nil || k.Phase != "accept" || e.fight != nil || t.sadonBattle {
		return false
	}
	n := w.sadonNPC(0)
	if n == nil || n.floor != e.floor || t.route.NPC != sadonPeople[0].file || t.route.Action != "exchange" || t.route.To != 0 || t.route.At[0] != n.x || t.route.At[1] != n.y {
		return false
	}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	return t.goal == goal && !goal.reached(e.x, e.y) && p.Checkpoint == w.assistHelpCheckpoint(e, t)
}
