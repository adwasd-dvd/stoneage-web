package world

import (
	"fmt"
	"sa/server/internal/proto"
)

const (
	giiruGroup    = "giiru-39"
	giiruBrothers = playerQuestPrefix + "five-brothers"
	giiruGuard    = playerQuestPrefix + "compass-guardians"
	giiruSummit   = playerQuestPrefix + "compass-summit"
	giiruGuide    = "吉鲁岛五连从福尔德村（47,32）登方位之祀。三楼和六楼各交四种勾玉，九楼重集，十楼可留勾玉或另选兑奖。备达那、福村羽毛，五兄弟交智慧晶石时五选一，再做黄金羚羊。小猪送信合矿保留贝壳，缺另一种矿石要 3000 石币。达那采矿换最上层入场许可证后停止。"
)

type giiruAdvice struct{ id, hint, option string }

func (w *World) giiruHandoffs(e *entity, entries []proto.AssistScript) []proto.AssistHandoff {
	if e.inv == nil {
		return nil
	}
	a := w.giiruNext(e)
	for _, s := range entries {
		if a.id != "" && s.Native && s.ID == a.id {
			if s.Reason != "" {
				a.hint += " " + s.Reason
			} else if s.GoldBudget > 0 {
				a.hint += fmt.Sprintf(" 预算 %d 石币，确认前核对寄放余票和报价。", s.GoldBudget)
			}
			break
		}
	}
	out := []proto.AssistHandoff{{Group: giiruGroup, Script: a.id, Hint: a.hint}}
	if a.option != "" {
		out = append(out, proto.AssistHandoff{Group: giiruGroup + "-optional", Script: a.option})
	}
	return out
}

// Manuscript 39 uses a pet nickname and deposited prizes as its cursor.
// Ordinary prizes cannot prove an exchange. Only offer it at the statue.
func (w *World) giiruNext(e *entity) giiruAdvice {
	stop := func(h string) giiruAdvice { return giiruAdvice{hint: h} }
	next := func(id, h string) giiruAdvice { return giiruAdvice{id: id, hint: h} }
	if e.assistOffer != nil {
		return stop("有未恢复的断点，先核对物品和本次授权。")
	}
	if t := e.assistTask; t != nil && (t.state == "running" || t.state == "paused") {
		return stop("已有脚本执行或暂停，请先处理当前脚本。")
	}
	stored := map[int]int{}
	for _, it := range parsePool(e.char.Pool) {
		if it != nil {
			stored[it.ID] += it.count()
		}
	}
	if e.eventDone(27) || w.hasItem(e, 2527) || stored[2527] > 0 {
		if stored[2527] > 0 {
			return stop("最上层入场许可证已寄放，先核对寄放店，不再换证。")
		}
		if !e.eventDone(27) || !w.hasItem(e, 2527) {
			return stop("请核对采矿权记录和已有入场证，不自动补票。")
		}
		if !e.eventDone(28) || !e.eventDone(31) || !e.eventDone(54) || !hasGarunaProduct(e) || (!e.eventDone(25) && !e.eventDone(26)) {
			return stop("已换证，不再入场。其他委托请按分段核对。")
		}
		return stop("已换证，吉鲁岛五连到此停止。入场须另选。登塔兑奖无永久记录，请另核对。")
	}
	mail := e.eventNow(23) || e.eventNow(24) || e.eventNow(25) || e.eventNow(26)
	hunt := !e.eventDone(54) && (e.eventNow(29) || e.eventDone(29) || e.eventNow(30) || e.eventDone(30) || e.eventNow(54))
	brothers := !e.eventDone(31) && (e.eventNow(28) || e.eventDone(28) || e.eventNow(31))
	active := 0
	for _, v := range []bool{mail, hunt, brothers, e.eventNow(27)} {
		if v {
			active++
		}
	}
	if active > 1 {
		return stop("有多个在办委托，先按原分段核对。")
	}
	if e.eventDone(31) && !e.eventDone(28) || e.eventDone(54) && !e.eventDone(31) {
		return stop("已有独立任务记录，先核对五兄弟与还镜进度。")
	}
	for _, id := range []int{2517, 2547, 2548, 2549, 2499, 2500, 2501, 2502, 2503, 2504, 2506, 2533, 2534, 2535, 2536} {
		if stored[id] > 0 || id != 2534 && w.countItem(e, id) > 1 {
			return stop(fmt.Sprintf("请核对物品 %d 的寄放或重复记录，勿重复取件。", id))
		}
	}
	if !e.eventNow(27) && (w.hasItem(e, 2533) || w.hasItem(e, 2534) || w.hasItem(e, 2535) || w.hasItem(e, 2536)) {
		return stop("已有矿石或采矿证件但没有在办记录，请先核对。")
	}
	if w.hasItem(e, 2517) && (!e.eventDone(28) || e.eventDone(31)) || e.eventNow(31) && (!e.eventDone(28) || !w.hasItem(e, 2517)) {
		return stop("智慧晶石与领取记录不符，请先核对五兄弟任务。")
	}
	if e.eventNow(27) || hasGarunaProduct(e) {
		if active > 0 && !e.eventNow(27) {
			return stop("已有成品和未结委托，请先核对。")
		}
		return next(rexID, "到达那采矿。换最上层入场许可证后停手，不消耗入场证。")
	}
	if mail || e.eventDone(54) || e.eventDone(23) || e.eventDone(24) || e.eventDone(25) || e.eventDone(26) {
		if brothers || hunt {
			return stop("原委托尚未结束，请手选送信或原分段。")
		}
		if (w.hasItem(e, 2499) || w.hasItem(e, 2502)) && !e.eventNow(25) || (w.hasItem(e, 2500) || w.hasItem(e, 2501)) && !e.eventNow(26) {
			return stop("信件与任务进度不符，请先核对。")
		}
		if stored[2414] > 0 && !w.hasItem(e, 2414) {
			return stop("寄放店有贝壳，请先核对，勿重复购买。")
		}
		bon := e.eventNow(23) || e.eventNow(26) || e.eventDone(26)
		paru := e.eventNow(24) || e.eventNow(25) || e.eventDone(25)
		if bon && paru || e.eventDone(23) && e.eventDone(24) {
			return stop("两条送信记录冲突，手选原委托。")
		}
		const msg = "小猪送信，按信件方向继续，合矿保留贝壳。"
		if paru || !bon && w.hasItem(e, 2503) && !w.hasItem(e, 2504) {
			return next(garunaParu, msg)
		}
		if !bon && !w.hasItem(e, 2503) && !w.hasItem(e, 2504) {
			return giiruAdvice{garunaBon, msg + "可另选帕鲁发信。", garunaParu}
		}
		return next(garunaBon, msg)
	}
	if e.eventDone(31) || hunt {
		return next(antelopeID, "黄金羚羊，备达那与福村羽毛，留一个宠位，还原镜领取摩娜西普。")
	}
	if brothers || e.floor >= 31701 && e.floor <= 31706 || e.floor == 5100 || e.floor == 5106 {
		return next(giiruBrothers, "五兄弟交智慧晶石前留一个宠位，五只任选其一。")
	}
	gems := 0
	for id := 2528; id <= 2531; id++ {
		if stored[id] > 0 || w.countItem(e, id) > 1 {
			return stop("请核对寄放或重复的勾玉，每种只带一枚。")
		}
		if w.hasItem(e, id) {
			gems++
		}
	}
	switch {
	case e.floor == 31610:
		a := next(giiruBrothers, "十楼可保留勾玉。备达那羽毛，留宠位，继续五兄弟。")
		if gems == 4 {
			a.option = compassPrizeID
			a.hint += "另选石像兑奖会消耗四枚勾玉。"
		}
		return a
	case e.floor == 31609:
		return next(giiruSummit, "九楼集齐四种勾玉去十楼，不自动兑奖。")
	case e.floor >= 31603 && e.floor <= 31608:
		return next(giiruGuard, "三楼和六楼各交四种勾玉。")
	case e.floor == 5000 && gems == 0:
		return giiruAdvice{compassWalk, "福村（47,32）登塔，留五格并备药。若已登塔可另选五兄弟。", giiruBrothers}
	default:
		return stop("从福村（47,32）登塔。若已登塔，请按分段核对五兄弟。到寄放店取达那与福村羽毛，勿清空背包。")
	}
}

func (w *World) residentGiiruKnowledge(e *entity) *questKnowledge {
	r := e.aiActor.resident
	if r.script != nil || r.sharedAssist != nil || e.assistTask != nil || r.intent.Goal != "quest" || !w.now().Before(r.intent.Until) {
		return nil
	}
	id := residentSelectedBid(r.intent).Quest
	switch id {
	case "five-brothers", "compass-guardians", "compass-summit":
		id = playerQuestPrefix + id
	case compassWalk, compassPrizeID, antelopeID, garunaBon, garunaParu, rexID:
	default:
		return nil
	}
	a := w.giiruNext(e)
	if id != a.id && id != a.option {
		return nil
	}
	if k := w.questKnowledgeFor(e, id); k != nil {
		return k
	}
	var s proto.AssistScript
	switch id {
	case antelopeID:
		s, _ = w.antelopePlan(e)
	case garunaBon, garunaParu:
		s, _ = w.oreEntry(e, id)
	case rexID:
		s, _ = w.rexEntry(e)
	case compassPrizeID:
		s = w.compassPrizeEntry(e)
		a.hint = "确认交四种勾玉各一枚，随机领取奖励。"
	case compassWalk:
		s.Title = "方位之祀登塔"
	default:
		return nil
	}
	if s.Reason != "" {
		a.hint = s.Reason
	}
	return &questKnowledge{Quest: s.Title, Next: a.hint, Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "prepare"}
}
