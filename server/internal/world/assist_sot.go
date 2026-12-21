package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const sotPrefix = playerQuestPrefix + "sot-"

type sotStop struct {
	key, area, answer string
	floor, x, y       int
}

// sainasu/event/oev2.create and the corresponding exchange files.
// The original full-width answer (including spaces) is significant.
var sotStops = [2][14]sotStop{
	{
		{"0cd", "萨村柜台", "", 1000, 33, 56},
		{"1c", "萨姆吉尔村", "贝洛洛克", 1000, 126, 99},
		{"2c", "柯奥村", "喝酒", 1100, 98, 76},
		{"3c", "柯奥山的小洞窟", "42", 11004, 21, 8},
		{"4c", "玛丽娜丝村", "特级柯尔克石", 2000, 80, 115},
		{"5c", "盗贼的洞窟", "为了健康而推荐的温青菜", 10703, 41, 45},
		{"6c", "阿布的洞窟", "半年前", 10007, 23, 9},
		{"7c", "柯尔克的大坑道", "ＢＡＲ　Ｓｉｌｋｙ　ＣＬＵＢ", 10915, 54, 10},
		{"8c", "柯尔克村", "头盔", 1200, 86, 96},
		{"9c", "霍特尔村", "携带方便的三明治", 1300, 65, 26},
		{"10c", "盗贼的大本营", "鲍尔", 11104, 11, 41},
		{"11c", "虚伪的洞窟", "哥亚山", 10402, 37, 6},
		{"12c", "卡坦村", "83岁", 1400, 110, 81},
		{"edc", "萨村", "", 1000, 108, 28},
	},
	{
		{"0cd", "萨村柜台", "", 1000, 33, 56},
		{"1d", "萨姆吉尔村附近", "千穗", 100, 727, 500},
		{"2d", "霍特尔村附近", "ＢＡＲ　Ｓｉｌｋｙ　ＣＬＵＢ", 100, 670, 245},
		{"3d", "盗贼的大本营", "岩石炖肉", 11103, 45, 16},
		{"4d", "虚伪的洞窟", "西扎卡", 10404, 37, 7},
		{"5d", "卡坦村附近", "妮尔", 100, 290, 96},
		{"6d", "柯尔克坑道", "17", 10602, 39, 3},
		{"7d", "萨姆吉尔附近", "强恩一族", 100, 428, 543},
		{"8d", "柯奥山的小洞窟", "达克尔", 11002, 27, 42},
		{"9d", "柯尔克的大坑道", "查罕吉鲁兄弟", 10912, 35, 4},
		{"10d", "阿布的洞窟", "邦洛洛克斯", 10006, 8, 86},
		{"11d", "盗贼的洞窟", "携带方便的三明治", 10703, 58, 26},
		{"12d", "玛丽娜丝村附近", "83岁", 100, 74, 489},
		{"edd", "渔村", "", 2000, 88, 116},
	},
}

// Both branches use the same stones. Going back to registration with
// even the first stone is a withdrawal request, never a restart.
func sotProgress(e *entity) (branch, next int) {
	if !e.eventDone(17) {
		branch = 1
	}
	for _, it := range e.inv[data.EquipSlots:] {
		if it == nil || it.ID < 2575 || it.ID > 2587 {
			continue
		}
		if next != 0 || it.Pile > 1 {
			return branch, -1
		}
		next = it.ID - 2574
	}
	return
}

func (w *World) sotWalkHint(e *entity, b, next int) string {
	if next == 0 && e.floor == 2000 && w.sotApproachReady() {
		return "可选「" + sotApproachTitle + "」。" + sotApproachHint
	}
	if b == 1 && next == 10 {
		if walk := w.sotAbuWalk(e); walk.ID != "" {
			return "可选「" + walk.Title + "」，无需羽毛。到站刷新后确认答题。"
		}
	}
	if b == 1 && (next == 8 || next == 9) {
		if walk := w.sotCaveWalk(e, next); walk.ID != "" {
			return "可选「" + walk.Title + "」，无需羽毛。到站刷新后单独确认答题。"
		}
	}
	if b == 1 && next >= 1 && next <= 3 && (next == 1 && e.floor == 1000 || nearSOT(e, sotStops[1][next-1], 4)) {
		id := []string{"", sotDFirst, sotDSecond, sotDThird}[next]
		if road := w.importedAssistRoutes[id].program; road != nil && road.Unavailable == "" {
			hint := "可选「" + strings.TrimPrefix(road.Title, "萨岛环岛 SOT-D · ") + "」，无需羽毛。"
			if next == 3 {
				return hint + "到盗贼门前刷新，再确认暗语进三层答题"
			}
			if next == 2 {
				hint += "愿藏守桥时请手动挑战，打赢后继续。"
			}
			return hint + "到站后刷新再确认答题"
		}
	}
	if b == 0 && next == 9 {
		if a := w.sotCDetour(e); a.ID != "" {
			hint := "可选「" + a.Title + "」。"
			if notice := w.sotGroupNotice(e, next); notice != "" {
				return hint + notice
			}
			return hint + "可先单独补购一张单人羽毛。"
		}
	}
	if b != 0 || next < 2 || next > 12 || e.floor != sotStops[0][next-1].floor {
		return ""
	}
	id := sotCWalks[next]
	road := w.importedAssistRoutes[id].program
	if road == nil || road.Unavailable != "" {
		return ""
	}
	title := strings.TrimPrefix(road.Title, "萨岛环岛 SOT-C · ")
	if next == 10 {
		return fmt.Sprintf("可选「%s」，无需羽毛。到盗贼旁刷新并确认第十站，再说暗语进基地", title)
	}
	if next == 9 {
		return fmt.Sprintf("可选「%s」，无需羽毛。愿藏守桥时请手动挑战，打赢后继续", title)
	}
	if next == 6 {
		return fmt.Sprintf("可选「%s」，无需羽毛。到七层手动挑战查罕三兄弟，过关后刷新答题", title)
	}
	return fmt.Sprintf("可选「%s」，无需羽毛。到%s后刷新再选第%d站答题", title, sotStops[0][next].area, next)
}

func (w *World) sotEntry(e *entity) proto.AssistScript {
	b, next := sotProgress(e)
	line := []string{"C", "D"}[b]
	a := proto.AssistScript{ID: fmt.Sprintf("%s%s-%d", sotPrefix, line, next), Title: "萨岛环岛 SOT-" + line, Category: "任务", Folder: "版本任务 › 1.82", Native: true}
	if next < 0 {
		a.Reason = "请先整理重复的萨岛检查石"
		return a
	}
	s := sotStops[b][next]
	action := fmt.Sprintf("第 %d 站答题「%s」", next, s.answer)
	if next == 0 {
		action = "报名领检查石"
	} else {
		a.MaterialIDs = []int{2574 + next}
		a.Materials = []string{"交出当前萨岛检查石换下一颗"}
		if next == 13 {
			action = "交石领奖"
			a.Materials[0] = "交出最后一颗萨岛检查石，领取宠物和物品"
		}
	}
	a.Title += " · " + action
	dest := fmt.Sprintf("%s（地图 %d，%d,%d）", s.area, s.floor, s.x, s.y)
	a.Progress = fmt.Sprintf("%s 线 · %s", line, dest)
	if next > 0 && next < 13 {
		a.Progress = fmt.Sprintf("%s 线第 %d/12 站 · %s", line, next, dest)
	}
	a.Purpose = "单站执行。请先到" + dest + "所在地图，自动走到检查点。跨图请另选带路。"
	if next == 0 {
		a.Purpose += sotBranchHint
	}
	if b == 0 && next == 1 {
		a.Purpose += w.sotCPrizeHint(e)
	}
	a.Steps = []string{"前往" + dest, action}
	slot := w.sotFlightSlot(e, b, next)
	switch {
	case b == 1 && next == 11 && e.floor != s.floor:
		a.Reason = sotGateHint
		if e.floor == 10007 && e.y < 39 && !sotVictoryLanding(e) {
			a.Reason = "已在关北侧，请步行回（29,37），再选「查罕关后到第十一站」。"
		}
		if leg := w.sotEleventhWalkOffer(e); leg.ID != "" {
			a.Reason = "可选「" + leg.Title + "」，无需羽毛。"
		} else if isResident(e) && e.bus == nil && w.sotChallengeReady(e) && w.sotThievesExits() {
			a.Reason = ""
		} else if e.floor == fishingElderHouse {
			a.Reason = "持第十一站检查石走出记录点，回渔村选「渔村重返查罕关前」，到关前手动挑战。"
		} else if e.floor != 10007 {
			a.Reason = "请先到第十站或" + dest
		}
	case b == 1 && next >= 12 && (e.party != nil || e.bus != nil):
		a.Reason = "请单人完成萨岛环岛"
	case next == 13 && e.pets.freeCount() < 1:
		a.Reason = "领奖前请留一个宠物空位"
	case b == 0 && next == 9 && e.floor == 1302 && sotCHolds(e, 9) && w.sotCHotelDoors():
		a.Purpose = "离开商店，前往霍特尔村第九站换石。不会购买羽毛。"
	case slot >= 0:
		it := e.inv[slot]
		f := sotFlightFor(b, next, it.ID)
		kind := "单人"
		if it.ID == f.group {
			kind = "全体"
		}
		name := f.name + kind + "羽毛"
		a.MaterialIDs = append(a.MaterialIDs, it.ID)
		a.Materials = append(a.Materials, "消耗一张"+name)
		a.Purpose = "消耗一张" + name + "飞到霍特尔村并换石。保留羽毛请另选「第八站到第九站」步行。"
		if b == 0 && next == 9 && f.floor != 1300 {
			a.Purpose = "只消耗一张" + name + "，保留检查石。落地刷新后可补购或选带路。也可选择「第八站到第九站」步行，无需羽毛。" + sotCLastFareHint
			a.Materials = []string{name}
			a.Steps = []string{"使用" + name, "另选带路"}
			return a
		}
		if b == 1 && next >= 12 {
			a.Purpose = "只消耗一张" + name + "飞到" + f.name + "，保留检查石。到村刷新后单独选择补购或带路。"
			if walk := w.sotFinalWalk(e, next); walk.ID != "" {
				a.Purpose += "也可选「" + walk.Title + "」保留羽毛。"
			}
			a.Materials = []string{name}
			a.Steps = []string{"使用" + name, "到村后刷新"}
			return a
		}
		if b == 1 && next == 10 {
			a.Purpose = "只消耗一张" + name + "飞到玛丽娜丝渔村，保留检查石。到村刷新后可单独确认补购或前往第十站。" + w.sotWalkHint(e, b, next)
			a.Materials = []string{name}
			a.Steps = []string{"使用" + name, "在渔村刷新并选择带路"}
			return a
		}
		if b == 1 && next == 7 {
			a.Purpose = "只消耗一张" + name + "飞回萨村，保留检查石。刷新后选萨村到第七站。"
			a.Materials = []string{name}
			a.Steps = []string{"使用" + name, "在萨村刷新并选择带路"}
			return a
		}
		if b == 1 && next == 6 {
			a.Purpose = "只消耗一张" + name + "飞回萨村，保留检查石。刷新后选萨村到坑道，免费入坑。"
			a.Materials = []string{name}
			a.Steps = []string{"使用" + name, "在萨村刷新并选择带路"}
			return a
		}
		if b == 1 && next == 5 {
			a.Purpose = "只消耗一张" + name + "飞到卡坦村，保留检查石。刷新后选卡坦村到第五站带路。"
			if w.sotOutReady(e) {
				a.Purpose += "也可另选「出井到卡坦」步行，保留羽毛。"
			}
			a.Materials = []string{name}
			a.Steps = []string{"使用" + name, "在卡坦村刷新后选择带路"}
			return a
		}
		if b == 1 && next == 4 {
			a.Purpose = "消耗一张" + name + "飞到卡坦村，免费下井，经迷幻洞窟到虚伪的洞窟答题换石。"
			if f.floor == 1000 {
				a.Purpose = "本段只消耗一张" + name + "飞回萨村，保留检查石。刷新后选萨村到卡坦带路，过桥再下井。"
				a.Materials = []string{name} // Keep the stone in ConfirmItems, but do not list it as spent.
				a.Steps = []string{"使用" + name, "在萨村刷新并选择带路"}
				return a
			}
		} else if b == 1 {
			a.Purpose = "消耗一张" + name + "飞到霍特尔村，出村到第二站答题换石。" + w.sotWalkHint(e, b, next)
		} else if next == 13 {
			a.Purpose = "消耗一张" + name + "飞回萨村，步行到领奖处交石。保留羽毛请自行返回萨村。"
		}
		a.Steps[0] = "使用" + name + "，到" + dest
	case b == 1 && next >= 12 && (e.floor != s.floor || next == 13 && !nearSOT(e, s, 12) && w.sotFinalReady(sotDPrizeVillage)):
		a.Reason = "请先到" + dest
		if leg := w.sotFinalWalk(e, next); leg.ID != "" {
			a.Reason = "可选「" + leg.Title + "」，无需羽毛。到站刷新后单独确认。"
			if next == 13 && e.floor == 2000 && w.sotReturnGroup(e, sotShop(next, e.floor)) {
				a.Progress += "。" + w.sotGroupNotice(e, next)
			} else if next == 13 && w.sotReturnOffer(e).shop != nil {
				a.Reason = "可选「补购返程羽毛」，花 2000 石币买一张单人羽毛。" + a.Reason
			}
		}
	case b == 1 && next == 7 && e.floor != s.floor:
		a.Reason = "请单人到第七站附近，或在第六站备好萨村羽毛。"
		if e.floor == 1000 && w.sotSeventhReady() && e.party == nil && e.bus == nil {
			a.Reason = "可选「萨村到第七站」，到站刷新后确认答题。"
		}
	case b == 1 && next == 6 && e.floor != s.floor:
		a.Reason = "请单人到柯尔克坑道二层，或在第五站备好萨村羽毛并核对免费入口。"
		if e.floor == 1000 && w.sotMineReady(e) {
			a.Reason = "可选「萨村到坑道」，单人免费入坑，到达后刷新。"
		}
		if e.floor == 10601 && w.sotInsideReady() && e.party == nil && e.bus == nil {
			a.Reason = "可选「坑道到第六站」，到站刷新后确认答题。"
		}
	case b == 1 && next == 5 && e.floor != s.floor:
		a.Reason = "请先到卡坦村附近第五站"
		if w.sotFifthReady() {
			if w.sotOutReady(e) {
				a.Reason = "可选「出井到卡坦」，无需羽毛。到村刷新再选第五站带路。"
			}
			if e.floor == 1400 {
				a.Reason = "可选「卡坦村到第五站」，到站后刷新确认答题。"
			}
		}
	case b == 1 && next == 4 && (e.floor == 1400 || e.floor == 10402):
		a.Purpose = "免费通过卡坦村水井，经迷幻洞窟到虚伪的洞窟答题换石。"
		if e.party != nil || e.bus != nil || !w.sotWellReady(e) {
			a.Reason = "请单人核对水井看守与洞窟免费出口"
		}
	case b == 1 && next == 4 && e.floor != s.floor:
		a.Reason = "请到卡坦村下井，或在第三站备好卡坦羽毛。"
		if e.floor == 1000 && w.sotBridgeAvailable() {
			a.Reason += "可选「萨村到卡坦」，遇愿藏手动挑战，胜利后继续。"
		}
	case b == 1 && next == 2 && e.floor == 1300:
		a.Purpose = "从霍特尔村出村到第二站答题换石。"
		if e.party != nil || e.bus != nil {
			a.Reason = "请单人前往第二站"
		}
	case b == 1 && next == 2 && nearSOT(e, sotStops[1][1], 4):
		a.Reason = "从第一站回萨村换出口，或带上霍特尔羽毛。" + w.sotWalkHint(e, b, next)
	case sotThiefLeg(b, next) && e.floor != s.floor:
		a.Purpose = "单人从萨伊那斯（442,127）向东对盗贼说「在卡坦有梦德」，进入基地四层答题换石。"
		if b == 1 {
			a.Purpose = "单人从萨伊那斯（442,127）向东对盗贼说「在卡坦有梦德」，进入基地三层答题换石。"
		}
		if e.floor == 100 {
			a.Steps = append([]string{"向盗贼说暗语进基地"}, a.Steps...)
		}
		if e.party != nil || e.bus != nil {
			a.Reason = "请单人步行前往盗贼的大本营"
		} else if e.floor == 100 && atSOTThief(e) {
			if w.sotThief() == nil {
				a.Reason = "盗贼入口配置已变化，请手动核对"
			}
		} else if e.floor < 11101 || e.floor >= s.floor {
			a.Reason = "请先到萨伊那斯（442,127）面向盗贼"
			if hint := w.sotWalkHint(e, b, next); hint != "" {
				a.Reason += "。" + hint
			}
		}
	case e.floor != s.floor:
		a.Reason = "请先到" + dest
		if hint := w.sotWalkHint(e, b, next); hint != "" {
			a.Reason += "。" + hint
		}
	case b == 0 && next == 6 && e.y >= 39 && (!isResident(e) || !w.sotChallengeReady(e)):
		a.Reason = "请到阿布的洞窟七层（29,40），向北挑战查罕三兄弟。获胜传送后刷新再答题。"
	case e.party != nil:
		a.Reason = "请单人参加萨岛环岛"
	// Later exchanges consume the single held stone before giving one item.
	case next == 0 && w.freeBagSlots(e) < 1:
		a.Reason = "请留一个道具空位"
	}
	if spec := sotShop(next, e.floor); b == 1 && next != 13 && sotPurchaseID(next, e.floor) != "" && e.floor == spec.floor && !w.hasItem(e, spec.item) {
		if notice := w.sotGroupNotice(e, next); notice != "" {
			a.Progress += "。" + notice
		} else if w.sotReturnOffer(e).shop != nil {
			a.Reason = "可选「补购返程羽毛」，花 2000 石币买一张单人羽毛。" + a.Reason
		} else if next < 12 {
			a.Reason += "建议先备好回" + spec.village + "的羽毛。"
		}
	}
	return a
}

func (w *World) stepSOT(e *entity, t *playerAssistTask) {
	if isSOTPurchase(t.start.ID) {
		w.stepSOTReturnPurchase(e, t)
		return
	}
	a := w.sotEntry(e)
	if t.start.ID == sotCHotelOnly {
		a = w.sotCHotelOnlyEntry(e)
	}
	if t.sotAttempted && t.start.ID == sotPrefix+"D-11" {
		if a.ID == t.start.ID && sotVictoryLanding(e) {
			w.finishPlayerAssistTask(e, "done", "已通过查罕三兄弟，保留检查石")
		} else {
			w.finishPlayerAssistTask(e, "stopped", "未到胜利落点，保留检查石")
		}
		return
	}
	if a.ID != t.start.ID || a.Reason != "" {
		w.finishPlayerAssistTask(e, "stopped", "请重新检查萨岛分线和检查石。"+a.Reason)
		return
	}
	b, next := sotProgress(e)
	s := sotStops[b][next]
	if sotThiefLeg(b, next) && e.floor != s.floor {
		w.stepSOTThief(e, t)
		return
	}
	if b == 0 && next == 9 && e.floor == 1302 && sameIntSet(t.start.ConfirmItems, []int{2583}) {
		w.sotHotelShopDoor(e, t, 15, 21, 1300)
		return
	}
	// A detour authorizes travel only. A manual move to Hottar must
	// never turn the stale confirmation into an exchange.
	if b == 0 && next == 9 && e.floor == 1300 && len(t.start.ConfirmItems) > 1 && !sameIntSet(t.start.ConfirmItems, []int{2583, 13072}) && !sameIntSet(t.start.ConfirmItems, []int{2583, 13052}) {
		w.finishPlayerAssistTask(e, "stopped", "已改变路线，请重新确认第九站")
		return
	}
	// A player may have used the feather manually after confirming.
	// Arrival cancels any remaining authorization to use a feather.
	if f, ok := sotFlights[[2]int{b, next}]; ok && !(b == 1 && next >= 12) && e.floor == f.floor && len(t.start.ConfirmItems) > 1 {
		t.start.ConfirmItems = []int{2574 + next}
	}
	if b == 1 && (next == 2 || next == 4 || next == 5 || next == 6 || next == 7 || next == 10 || next >= 12) && !sameIntSet(t.start.ConfirmItems, a.MaterialIDs) {
		w.finishPlayerAssistTask(e, "stopped", "羽毛或检查石已变，请重新确认")
		return
	}
	if b == 1 && next == 4 && (e.floor == 1400 || e.floor == 10402) {
		w.stepSOTWell(e, t)
		return
	}
	if b == 1 && next == 2 && e.floor == 1300 {
		w.stepSOTHotelExit(e, t)
		return
	}
	if _, ok := sotFlights[[2]int{b, next}]; ok && (len(a.MaterialIDs) > 1 || len(t.start.ConfirmItems) > 1) {
		slot := w.sotFlightSlot(e, b, next)
		if slot < 0 || !sameIntSet(t.start.ConfirmItems, a.MaterialIDs) {
			w.finishPlayerAssistTask(e, "stopped", "羽毛或检查石已变，请重新确认")
			return
		}
		f := sotFlightFor(b, next, e.inv[slot].ID)
		w.itemUse(e, slot, 0)
		if e.floor != f.floor || e.x != f.x || e.y != f.y {
			w.finishPlayerAssistTask(e, "stopped", "未能飞到"+f.name+"，请核对羽毛和检查石")
			return
		}
		// The flight is spent. A checkpoint or a return to the departure point must never
		// carry authorization to use another feather.
		t.start.ConfirmItems = []int{2574 + next}
		if b == 0 && next == 9 && (f.floor != 1300 || t.start.ID == sotCHotelOnly) || b == 1 && next >= 12 {
			w.finishPlayerAssistTask(e, "done", "已到"+f.name+"，保留检查石。刷新后单独选择补购或带路。")
			return
		}
		if b == 1 && next == 10 {
			w.finishPlayerAssistTask(e, "done", "已到渔村，保留检查石。刷新后可单独补购或选渔村到第十站。")
			return
		}
		if b == 1 && next == 7 {
			w.finishPlayerAssistTask(e, "done", "已回萨村，保留检查石。刷新后选萨村到第七站。")
			return
		}
		if b == 1 && next == 6 {
			w.finishPlayerAssistTask(e, "done", "已回萨村，保留检查石。刷新后选萨村到坑道。")
			return
		}
		if b == 1 && next == 5 {
			w.finishPlayerAssistTask(e, "done", "已飞抵卡坦村，保留检查石。刷新后选第五站带路。")
		}
		if b == 1 && next == 4 && f.floor == 1000 {
			w.finishPlayerAssistTask(e, "done", "已回萨村，保留检查石。刷新后选萨村到卡坦带路。")
		}
		return
	}
	if b == 0 && next == 6 && e.y >= 39 || b == 1 && next == 11 && e.floor == 10007 {
		guard := sotBattle.guard(w, e, sotBattle.point)
		if !isResident(e) || !sotGuardian(guard) || !sotBattle.challenge(w, e, guard, &t.sotAttempted) {
			w.finishPlayerAssistTask(e, "stopped", "查罕三兄弟尚未通过，保留检查石")
		}
		return
	}
	route := s.route()
	goal := aiWaypoint{x: s.x, y: s.y, radius: 1}
	// A reconnect can place the player on the checker. Native dialogue
	// requires a distinct tile, even when the NPC is walkable.
	if e.x == s.x && e.y == s.y {
		for _, delta := range MOVE {
			x, y := s.x+delta[0], s.y+delta[1]
			if w.aiWalkable(e.floor, x, y) {
				w.walkPlayerAssistRoute(e, t, route, aiWaypoint{x: x, y: y})
				return
			}
		}
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "请走到萨岛检查员旁边再继续")
		return
	}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, route, goal)
		return
	}
	n := w.residentActivityNPC(route)
	if n == nil {
		w.finishPlayerAssistTask(e, "stopped", "找不到对应萨岛检查员")
		return
	}
	if next == 0 && isResident(e) && !w.residentSOTDeparture(e) {
		w.finishPlayerAssistTask(e, "stopped", "萨岛报名条件变化，请核对路线和补给")
		return
	}
	// The native exchange saves synchronously before the resident's next
	// planner tick. Hold intermediate snapshots until the claim marker,
	// prize and removal of the last stone can be saved together.
	claim := next == 13 && isResident(e)
	if claim {
		p := e.aiActor
		previous := p.inSceneryTalk
		p.inSceneryTalk = true
		defer func() { p.inSceneryTalk = previous; w.saveAIActor(e) }()
	}
	before := e.pets.freeCount()
	w.exchangeIslandStop(e, t, n, route, s.answer, next == 0)
	branch, after := sotProgress(e)
	if next == 13 && after == 0 && e.pets.freeCount() == before-1 {
		if claim {
			w.awardResidentMilestone(e, sotCompleted(b), 0)
		}
		w.finishPlayerAssistTask(e, "done", "萨岛环岛十二站领奖完成")
		return
	}
	if next == 13 || branch != b || after != next+1 {
		w.finishPlayerAssistTask(e, "stopped", "萨岛检查石未按预期更换，请检查对话条件")
		return
	}
	dest := sotStops[b][after]
	if hint := w.sotWalkHint(e, b, after); hint != "" {
		w.finishPlayerAssistTask(e, "done", "已完成本站。刷新后"+hint)
		return
	}
	w.finishPlayerAssistTask(e, "done", fmt.Sprintf("已完成本站。下一站去%s（地图 %d，%d,%d），刷新脚本按检查石继续", dest.area, dest.floor, dest.x, dest.y))
}

// Rank a reachable leg from the current stone and event branch.
func (w *World) residentSOT(e *entity) (proto.AssistScript, float64) {
	if !w.residentIslandQuestReady(e) || residentHasFreight(e) || e.party != nil || e.bus != nil {
		return proto.AssistScript{}, 0
	}
	b, next := sotProgress(e)
	if next == 0 && e.floor == 2000 && !w.now().Before(w.aiActors.nextSOTSignup) {
		return w.residentNorthSignup(e, b)
	}
	if next == 0 && nearSOT(e, sotStops[b][0], 30) && !w.now().Before(w.aiActors.nextSOTSignup) {
		r := e.aiActor.resident
		signup := [...]string{sotCSignup, sotDSignup}[b]
		goal := aiWaypoint{x: 33, y: 56, radius: 1}
		if (r.lastScript != signup || !w.now().Before(r.lastScriptUntil)) && !w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: signup}) && (goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 64)) > 0) && w.residentSOTDeparture(e) {
			return w.sotEntry(e), 5.5
		}
	}
	if next <= 0 {
		return proto.AssistScript{}, 0
	}
	if b == 0 && next == 9 && w.sotCClinicAvailable(e) && !w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sotCClinic}) {
		return proto.AssistScript{ID: sotCClinic, Title: "萨岛环岛 · 柯尔克治疗及返回检查站"}, 5.5
	}
	if b == 1 && next == 11 && e.floor == 10007 && len(w.sotRejoinPath(e)) > 0 {
		return proto.AssistScript{ID: sotRejoinQuest, Title: "萨岛环岛 · 步行回查罕关后集合点"}, 5.5
	}
	if b == 1 && e.floor == fishingElderHouse {
		if _, ok := w.residentSOTHomeExit(e, next); ok && !w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sotHomeExit}) {
			return proto.AssistScript{ID: sotHomeExit, Title: "萨岛环岛 · 休整后出门续走"}, 5.5
		}
	}
	stop := sotStops[b][next]
	local := e.floor == stop.floor && max(abs(e.x-stop.x), abs(e.y-stop.y)) <= 30
	// A native flight saves its landing before the walk to the checker.
	// A new bid on the arrival map confirms only the stone.
	if b == 0 && !local && e.floor == stop.floor && (next == 1 && w.sotCPathReady(2) || next == 9 || next == 13) {
		local = len(w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: stop.x, y: stop.y, radius: 1}, 160)) > 0
	}
	thief := sotThiefLeg(b, next) && (atSOTThief(e) || e.floor >= 11101 && e.floor <= stop.floor)
	hotel := b == 1 && next == 2 && e.floor == 1300 && w.sotHotelExitReady()
	bridge := b == 1 && next == 4 && w.sotBridgeReady(e)
	well := b == 1 && next == 4 && (e.floor == 1400 || e.floor == 10402)
	var walk proto.AssistScript
	if b == 0 {
		walk = w.residentSOTCWalk(e, next)
		if next == 1 && local && w.northAbuStage(e) && e.eventDone(2) && w.hasItem(e, 2415) && w.sotFeather(e, sotFlights[[2]int{0, 13}]) < 0 {
			buy := w.sotReturnEntry(e)
			goal := sotShop(1, 1000).goal
			if buy.ID != sotCReserveBuy || !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) == 0 {
				return proto.AssistScript{}, 0
			}
			walk = buy
		}
		if next == 9 && walk.ID == "" {
			walk = w.sotCNinthBid(e)
		}
	} else if b == 1 && next <= 3 {
		walk = w.residentSOTOpening(e, next)
	} else if b == 1 && next == 5 {
		walk = w.residentSOTFifthWalk(e)
	} else if b == 1 && next == 6 {
		walk = w.residentSOTSixthWalk(e)
	} else if b == 1 && next == 7 {
		walk = w.residentSOTSeventhWalk(e)
	} else if b == 1 && (next == 8 || next == 9) {
		walk = w.sotCaveWalk(e, next)
	} else if b == 1 && next == 10 && w.sotFlightSlot(e, b, next) < 0 {
		walk = w.sotAbuWalk(e)
	} else if b == 1 && next == 11 {
		walk = w.sotEleventhWalkOffer(e)
	} else if b == 1 && next >= 12 && w.sotFlightSlot(e, b, next) < 0 {
		if next == 13 && e.pets.freeCount() < 1 {
			return proto.AssistScript{}, 0
		}
		walk = w.sotFinalWalk(e, next)
	}
	if (bridge || walk.ID != "") && b == 1 && sotPurchaseID(next, e.floor) != "" && e.floor == sotShop(next, e.floor).floor {
		goal := sotShop(next, e.floor).goal
		if buy := w.sotReturnEntry(e); buy.ID != "" && (goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) > 0) {
			walk = buy
		}
	}
	if walk.ID == "" && !local && !bridge && !well && !hotel && !thief && !((b == 0 && next == 6 || b == 1 && next == 11) && w.sotChallengeReady(e)) && w.sotFlightSlot(e, b, next) < 0 {
		return proto.AssistScript{}, 0
	}
	a := w.sotEntry(e)
	if walk.ID != "" {
		a = walk
	} else if bridge {
		a = proto.AssistScript{ID: sotBridgeQuest, Title: "萨岛环岛 D · 萨村到卡坦"}
	}
	r := e.aiActor.resident
	if a.Reason != "" || (r.lastScript == a.ID || r.lastScript != "" && r.lastScript == sotWalkForBid(a.ID)) && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: a.ID}) {
		return proto.AssistScript{}, 0
	}
	return a, 5.5
}

var sotBattle = &sceneryBattle{
	floor: 10007, approach: activities.Point{29, 40}, point: activities.Point{29, 39},
	name: "查罕·乌尔夫", foes: []string{"294", "295", "296", "297", "298"},
}

func sotGuardian(n *entity) bool {
	if n == nil || n.npc == nil || n.npc.Function != "NPCEnemy" || n.name != sotBattle.name || n.floor != 10007 || n.x != 29 || n.y != 39 || !slices.Contains(n.npc.Args, "file:100/sb_uiy1.arg") {
		return false
	}
	arg := n.npc.Arg
	return !strings.Contains(arg, "NEWNPCENEMY") && !strings.Contains(arg, "steal:") && !strings.Contains(arg, "additem:") &&
		npcArgNum(arg, "dieact") == 1 && npcArgNum(arg, "warpfl") == 10007 && npcArgNum(arg, "warpx") == 29 && npcArgNum(arg, "warpy") == 37 && slices.Equal(enemyNo(arg, 64), sotBattle.foes)
}

func (w *World) sotChallengeReady(e *entity) bool {
	return e.floor == 10007 && e.x == 29 && e.y == 40 && e.party == nil && sotGuardian(sotBattle.guard(w, e, sotBattle.point)) && sotBattle.ready(w, e)
}

type sotFlight struct {
	name                       string
	single, group, floor, x, y int
}

var sotFlights = map[[2]int]sotFlight{
	{1, 12}: {"玛丽娜丝", 13062, 13042, 2000, 65, 58},
	{1, 13}: {"玛丽娜丝", 13062, 13042, 2000, 65, 58},
	{1, 10}: {"玛丽娜丝", 13062, 13042, 2000, 65, 58},
	{1, 7}:  {"萨姆吉尔", 13061, 13041, 1000, 92, 99},
	{1, 6}:  {"萨姆吉尔", 13061, 13041, 1000, 92, 99},
	{1, 5}:  {"卡坦", 13070, 13050, 1400, 74, 104},
	{1, 4}:  {"卡坦", 13070, 13050, 1400, 74, 104},
	{0, 9}:  {"霍特尔", 13072, 13052, 1300, 27, 23},
	{1, 2}:  {"霍特尔", 13072, 13052, 1300, 27, 23},
	{0, 13}: {"萨姆吉尔", 13061, 13041, 1000, 92, 99},
}

// Prefer the single-person feather even if a party feather is earlier in
// the bag. Residents reserve party feathers for group travel.
func (w *World) sotFlightSlot(e *entity, b, next int) int {
	f, ok := sotFlights[[2]int{b, next}]
	if !ok {
		return -1
	}
	if b == 1 && (next == 2 && !w.sotHotelExitReady() || next == 4 && !w.sotWellReady(e) || next == 5 && !w.sotFifthReady() || next == 6 && !w.sotMineReady(e) || next == 7 && !w.sotSeventhReady() || next == 10 && !w.sotAbuReady(sotDMarina)) {
		return -1
	}
	from := sotStops[b][next-1]
	// A later training recall can take a stranded D5 resident back to
	// the home point. Resume there once supplied, keeping the same stone.
	home := b == 1 && next == 6 && e.floor == 2006 && !noWarpFloors[e.floor]
	if (!home && !nearSOT(e, from, 2)) || e.party != nil || e.bus != nil || residentHasFreight(e) || w.residentTrainingFeatherHazard(e) {
		return -1
	}
	if b == 1 && next == 12 {
		if w.sotFinalReady(sotDMarinaFinal) {
			if slot := w.sotFeather(e, f); slot >= 0 {
				return slot
			}
		}
		if w.sotFinalReady(sotDSaFinal) {
			return w.sotFeather(e, sotFlights[[2]int{0, 13}])
		}
		return -1
	}
	if b == 1 && next == 13 && !w.sotFinalReady(sotDPrizeVillage) {
		return -1
	}
	if slot := w.sotFeather(e, f); slot >= 0 {
		return slot
	}
	if b == 0 && next == 9 {
		return w.sotCDetourSlot(e)
	}
	if b == 1 && next == 4 && w.sotBridgeAvailable() && (!isResident(e) || w.sotBridgeCanPass(e)) {
		return w.sotFeather(e, sotFlights[[2]int{0, 13}])
	}
	return -1
}

// Avoid spending a resident's Sa feather when a known fight would
// immediately block the only planned route. Recheck on departure.
func (w *World) sotBridgeCanPass(e *entity) bool {
	guard := w.blockingBridgeGuard(100, 472, 297)
	return guard == nil || katanBattle.ready(w, e) && katanBattle.validVictory(guard) && slices.Equal(enemyNo(guard.npc.Arg, 64), katanBattle.foes)
}

// The village is safe to walk in. A resident waiting for a free script
// slot can drift off the landing tile. Check the path to the first walk
// target instead of requiring it to stay beside the feather landing.
func (w *World) sotBridgeReady(e *entity) bool {
	if e.floor != 1000 || e.party != nil || e.bus != nil || w.aiActors.activeScriptTrials >= 6 || !w.sotBridgeAvailable() || !w.sotWellReady(e) || !w.sotBridgeCanPass(e) {
		return false
	}
	goal := aiWaypoint{x: 97, y: 121}
	return goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) > 0
}

func (w *World) sotBridgeAvailable() bool {
	p := w.importedAssistRoutes[sotDFourth].program
	return p != nil && p.Unavailable == ""
}
func sotFlightFor(b, next, id int) sotFlight {
	sa := sotFlights[[2]int{0, 13}]
	if b == 0 && next == 9 {
		k := sotFlights[[2]int{1, 4}]
		if id == k.single || id == k.group {
			return k
		}
		if id == sa.single || id == sa.group {
			return sa
		}
	}
	if b == 1 && (next == 4 || next == 12) && (id == sa.single || id == sa.group) {
		return sa
	}
	return sotFlights[[2]int{b, next}]
}
func (w *World) sotFeather(e *entity, f sotFlight) int {
	for _, id := range []int{f.single, f.group} {
		if id == f.group && isResident(e) {
			break
		}
		d := w.game.Items[id]
		if !playerFeatherFits(e, d, f.floor) || strings.Join(strings.Fields(d.Argument), " ") != fmt.Sprintf("%d %d %d %d", boolInt(id == f.group), f.floor, f.x, f.y) {
			continue
		}
		for slot, it := range e.inv[data.EquipSlots:] {
			if it != nil && it.ID == id {
				return slot + data.EquipSlots
			}
		}
	}
	return -1
}

// After the approach releases field care, the guard still requires both
// fighters at 90%. Spend medicine only if health alone blocks this leg.
func (w *World) prepareSOTGuard(e *entity) bool {
	atGuard := e.floor == 10007 && e.x == 29 && e.y == 40
	// C requires the same readiness before it will even leave station five.
	if !atGuard && !nearSOT(e, sotStops[0][5], 4) {
		return false
	}
	if !w.residentIslandQuestAvailable(e) || e.party != nil || e.bus != nil || residentHasFreight(e) || e.aiActor.resident.defeats > 0 || !w.residentBattlePetAvailable(e, e.pets.Battle) || w.residentReadyForDangerRetry(e) {
		return false
	}
	b, n := sotProgress(e)
	if !(b == 0 && n == 6 || atGuard && b == 1 && n == 11) {
		return false
	}
	probe, pets := *e, *e.pets
	pet := *w.petAt(e, e.pets.Battle)
	probe.pets = &pets
	pets.Pets[pets.Battle] = &pet
	probe.char.HP, _ = w.maxHPMP(e)
	pet.HP = w.petMaxHP(&pet)
	if atGuard && !w.sotChallengeReady(&probe) {
		return false
	}
	a, v := w.residentSOT(&probe)
	if v <= 0 || atGuard && a.ID != w.sotEntry(&probe).ID || !atGuard && a.ID != sotCWalkQuest(6) {
		return false
	}
	return w.recoverWithAssist(e, fieldRecovery{healHP: 90, petHP: 90, separateRideHP: true, medicine: true})
}
