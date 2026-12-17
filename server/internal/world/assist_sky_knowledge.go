package world

import "fmt"

func skyWalk(id string) bool {
	for _, s := range skyStages {
		if id == s.route || id == s.onward {
			return true
		}
	}
	return false
}

func skyIndex(floor int) (int, bool) {
	if floor < 30691 || floor > 30699 || floor == 30695 {
		return 0, false
	}
	return (floor - 30691) % 5, true
}

// Reserve for the remaining rewards, including the one-time random feather.
// This is a resident planning rule, not a condition on the player's NPCs.
func (w *World) skyReserve(e *entity, i int) int {
	need := 0
	if !e.eventDone(71) {
		need++
	}
	for j := i; j < len(skyStages); j++ {
		if !w.hasItem(e, 19641+j) {
			need++
		}
	}
	return need
}

// king/event69_14..22. The random feather is not a route selector.
func (w *World) skyGuide(e *entity) (string, *questKnowledge) {
	if e.inv == nil {
		return "", nil
	}
	k := &questKnowledge{Quest: "精灵王后传 · 天空岛", Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	stop := func(phase, hint string) (string, *questKnowledge) { k.Phase, k.Next = phase, hint; return "", k }
	if e.floor == 30695 && e.eventNow(72) && e.eventDone(71) && !e.eventDone(72) {
		return stop("dark", "已到暗之界，先找柯黑穆肯（31,15）过门，再选门后的迷宫路线。最终领奖留一个宠物空位。")
	}
	i, ok := skyIndex(e.floor)
	if !ok {
		return "", nil
	}
	if !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) {
		return stop("prepare", "请先核对成人礼和精灵王后传前置进度。")
	}
	if !e.eventDone(71) {
		if e.floor != 30691 || !e.eventNow(71) || e.eventDone(72) {
			return stop("prepare", "请先核对天空岛委托和领羽毛进度。")
		}
		_, seal := w.sealGuide(e)
		if seal == nil {
			return "", nil
		}
		seal.Quest = k.Quest
		return "", seal
	}
	if !e.eventNow(72) && !e.eventDone(72) {
		return stop("prepare", "先找地精灵玛蕾菲雅核对天空岛委托。")
	}
	s := skyStages[i]
	ring := w.hasItem(e, 19641+i)
	if e.floor >= 30696 && !ring {
		k.NeedFree = 1
		if k.FreeBag < 1 {
			return stop("space", "先整理一格背包，再领"+s.element+"魔戒，暂时不要离开奖励房。")
		}
		return stop("ring", fmt.Sprintf("先找%s（%d,%d）领取%s魔戒，领完刷新再去%s之界。", s.giver.name, s.giver.x, s.giver.y, s.element, s.next))
	}
	if e.eventDone(72) {
		return stop("done", "天空岛委托已完成。重访时请核对各界戒指，无需重复交任务。")
	}
	id := s.route
	hint := fmt.Sprintf("当前在%s之界，带路到站后手动挑战%s（%d,%d）。", s.element, s.guard.name, s.guard.x, s.guard.y)
	if e.floor >= 30696 {
		id = s.onward
		hint = fmt.Sprintf("已持有%s魔戒，经出口（%d,%d）前往%s之界。", s.element, s.exit[0], s.exit[1], s.next)
	} else if !ring {
		hint += "胜后找同名守护领戒指再离开。"
	}
	if need := w.skyReserve(e, i); need > k.FreeBag {
		hint += fmt.Sprintf("余下戒指建议共留%d格背包。", need)
	}
	if e.pets.freeCount() == 0 {
		hint += "最终领奖还需一个宠物空位。"
	}
	d := w.importedAssistRoutes[id]
	if d.script == nil || !d.script.IncludesFloor(e.floor) {
		return stop("unconfirmed", "当前目录未核到本界带路段，请手动核对地图。")
	}
	k.Phase, k.Next = "route", hint
	return id, k
}
