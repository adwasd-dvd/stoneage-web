package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	giiruFirst    = "giiru-compass-first"
	giiruSecond   = "giiru-compass-second"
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
	if brothers || e.floor >= 31701 && e.floor <= 31706 {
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
	case e.floor == 5100 || e.floor == 5106:
		return stop("仅凭达那位置无法判断登塔进度。已登塔请手选五兄弟，否则从福村开始。")
	case e.floor == 31601:
		return next(giiruFirst, "一楼（17,65）起步，到三楼地之守护者前停下。")
	case e.floor == 31602:
		return next(giiruSecond, "二楼（5,52）起步，到三楼地之守护者前停下。")
	case e.floor == 31610:
		a := next(giiruBrothers, "十楼可保留勾玉。备达那羽毛，留宠位，继续五兄弟。")
		if _, ticket := w.playerHeldFeather(e, 5106); ticket == nil {
			a.hint += "缺达那羽毛，请核对寄放余票与报价。"
		}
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
	if id != a.id && id != a.option && id != antelopeID && id != rexID && !garunaTask(id) {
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
	if id == antelopeID || id == rexID || garunaTask(id) {
		a.hint = s.Purpose
	}
	if s.Reason != "" {
		a.hint = s.Reason
	}
	return &questKnowledge{Quest: s.Title, Next: a.hint, Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "prepare"}
}

// The first two floors have no quest flag. Follow only the walk and exit
// coordinates of compassWalk (lines 90–141), stopping before combat.
func (w *World) withGiiruWalks(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !slices.ContainsFunc(programs, func(s *activities.Script) bool { return s.ID == compassWalk && s.Unavailable == "" }) {
		return programs
	}
	add := w.classicWalkBuilder(&programs, "方位之祀 · ", "1.82 方位之祀，福村到三楼地之守护者")
	second := []classicWalkPoint{{5, 52, 0}, {6, 57, 0}, {9, 60, 0}, {13, 62, 0}, {29, 61, 0}, {36, 54, 0}, {39, 43, 0}, {39, 35, 0}, {31, 24, 0}, {28, 20, 0}, {28, 8, 0}, {30, 6, 0}, {41, 6, 0}, {48, 11, 0}, {48, 14, 0}, {53, 18, 0}, {57, 18, 0}, {61, 10, 0}, {61, 6, 0}, {61, 5, 0}, {61, 4, 0}, {61, 3, 31603}, {49, 5, 0}, {49, 29, 0}, {44, 36, 0}, {38, 36, 0}, {34, 32, 0}, {32, 31, 0}, {31, 31, 0}}
	first := []classicWalkPoint{{17, 65, 0}, {17, 57, 0}, {20, 56, 0}, {24, 56, 0}, {30, 62, 0}, {38, 62, 0}, {42, 56, 0}, {45, 47, 0}, {39, 41, 0}, {39, 27, 0}, {39, 14, 0}, {34, 9, 0}, {35, 7, 0}, {35, 6, 0}, {36, 5, 31602}}
	add(giiruFirst, "一楼到三楼地之守护者", 31601, append(first, second...))
	add(giiruSecond, "二楼到三楼地之守护者", 31602, second)
	return programs
}

func (w *World) giiruRunningKnowledge(e *entity, t *playerAssistTask) *questKnowledge {
	if t.state != "running" && t.state != "paused" {
		return nil
	}
	k := &questKnowledge{Quest: t.plan.Title, Phase: "route", Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	switch t.start.ID {
	case antelopeID:
		if t.gems == nil || len(t.gems.legs) == 0 {
			return nil
		}
		k.Next = t.gems.legs[0].title
	case garunaBon, garunaParu:
		if t.ore == nil {
			return nil
		}
		switch t.ore.stage {
		case oreStart:
			k.Next = "按已选方向接委托，领取贝壳。"
		case oreMeet:
			k.Next = "带贝壳去矿坑五层见面。"
		case oreTake:
			k.Next = "向已选族长接信。"
		case oreSend:
			k.Next = "把信送给另一位族长，取得回信。"
		case oreReply:
			k.Next = "把回信交给发信的族长。"
		case oreShell:
			k.Next = fmt.Sprintf("找原委托人补买贝壳，需 %d 石币。", t.ore.cost)
		case oreBuy:
			k.Next = fmt.Sprintf("购买缺少的另一种矿石，需 %d 石币。", t.ore.cost)
		case oreCombine:
			k.Next = "交两种矿石合成卡鲁娜矿石，保留贝壳。"
		}
		if t.ore.fromKui {
			k.Next = "使用福村单人羽毛从库伊家返回福村。"
		}
	case rexID:
		if t.rex == rexFlight {
			k.Next = "用达那单人羽毛到达那村，再去矿山，保留贝壳和卡鲁娜矿石。"
		} else if t.rex > 0 && int(t.rex) < len(rexSteps) {
			k.Next = rexSteps[t.rex]
		}
	case compassWalk, giiruFirst, giiruSecond:
		k.Quest = "方位之祀"
		k.Next = "到三楼地之守护者前停下。"
	case compassPrizeID:
		k.Quest = "方位之祀"
		k.Next = "交四种勾玉各一枚，随机领取奖励。"
	default:
		return nil
	}
	if k.Next == "" {
		return nil
	}
	return k
}
