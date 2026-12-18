package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	southToTam  = "south-jaja-tam"
	southSeven  = "south-38"
	southEight  = "south-35"
	southPermit = playerQuestPrefix + "forestry-permit"
	southHerb   = playerQuestPrefix + foobaPlan
	southFather = playerQuestPrefix + foobaFatherPlan
	southGoaya  = playerQuestPrefix + "goaya"
	southFlight = playerQuestPrefix + marlonFlightID
	southCommon = "哥亚山领宠要交贝壳，送信另办。呼拔拔收走全部同种骨头，想留的先寄放。红虎在奇喀喀领食物，抓到后亲自核对宠物再交。龙洞用三玉和笛子换枪、铠或衣，三选一。"
	sevenGuide  = "南岛七连从塔姆塔姆村做护身符，再做哥亚山、强恩、加加伐木、呼拔拔、红虎、龙洞。" + southCommon
	eightGuide  = "南岛八连先到乌鲁力办采伐证，接着做加加伐木、呼拔拔、龙洞。回加加后做护身符、哥亚山、牧场、强恩、红虎。牧场交宠换证后领 450 石币，保留介绍信。" + southCommon
)

type southAdvice struct {
	id, hint string
	choices  []string
}

func southStop(h string) southAdvice                   { return southAdvice{hint: h} }
func southNext(id, h string) southAdvice               { return southAdvice{id: id, hint: h} }
func southOptions(h string, ids ...string) southAdvice { return southAdvice{hint: h, choices: ids} }

func (w *World) southHandoffs(e *entity, entries []proto.AssistScript) []proto.AssistHandoff {
	if e.inv == nil || e.pets == nil {
		return nil
	}
	var out []proto.AssistHandoff
	for _, g := range []string{southSeven, southEight} {
		a := w.southNext(e, g)
		for _, s := range entries {
			if a.id != "" && s.Native && s.ID == a.id {
				if s.Reason != "" {
					a.hint += " " + s.Reason
				} else if s.GoldBudget > 0 {
					a.hint += fmt.Sprintf(" 本段预算 %d 石币，请先核对寄放余票与报价。", s.GoldBudget)
				}
				break
			}
		}
		out = append(out, proto.AssistHandoff{Group: g, Script: a.id, Hint: a.hint})
		for _, id := range a.choices {
			out = append(out, proto.AssistHandoff{Group: g + "-choice", Script: id})
		}
	}
	return out
}

func (w *World) southNext(e *entity, g string) (advice southAdvice) {
	if e.assistOffer != nil {
		return southStop("有断点，请先核对恢复选项。")
	}
	if a := e.assistTask; a != nil && (a.state == "running" || a.state == "paused") {
		return southStop("请先处理正在执行或暂停的脚本。")
	}
	stored := map[int]int{}
	for _, it := range parsePool(e.char.Pool) {
		if it != nil {
			stored[it.ID] += it.count()
		}
	}
	has := func(i int) bool { return w.hasItem(e, i) }
	any := func(i int) bool { return has(i) || stored[i] > 0 }
	if any(1264) && any(2449) {
		defer func() { advice.hint = "已有鸣子，保留余药，无需重复送药。" + advice.hint }()
	}
	done, now := e.eventDone, e.eventNow
	const dragon = "dragon"
	const tiger = "tiger"
	var active string
	for _, step := range []struct {
		id   string
		open bool
	}{
		{haroID, now(1) && !done(1)}, {southGoaya, now(6) && !done(6)},
		{goayaMailID, !done(8) && (now(7) || done(7) || now(8))},
		{janID, !done(21) && (now(20) || done(20) || now(21) || done(22))},
		{southPermit, !done(19) && (now(18) || now(19))},
		{dragon, now(17) && !done(17)}, {tiger, has(2456)},
		{ranchID, has(2589)}, {southFather, has(2449) && !any(1264)},
	} {
		if step.open {
			if active != "" {
				return southStop("多个委托尚未交付，请手选原分段。")
			}
			active = step.id
		}
	}
	if done(8) && !done(7) || done(21) && (!done(20) || !done(22)) || done(19) && !done(18) {
		return southStop("前置记录与领奖进度不符，请核对原任务。")
	}
	for _, i := range []int{2401, 2424, 2425, 2426, 2449, 2456, 2457, 2458, 2459, 2505, 2487, 2488, 2589} {
		if i == 2449 && (any(1264) || has(2449)) {
			continue
		}
		if stored[i] > 0 || w.countItem(e, i) > 1 {
			return southStop(fmt.Sprintf("请先核对物品 %d 的寄放或重复记录。", i))
		}
	}
	if has(2505) != (now(17) && !done(17)) || done(8) && (has(2424) || has(2425) || has(2426)) || done(1) && has(2401) || done(21) && has(2488) {
		return southStop("随身交付物与委托记录不符，先核对背包和寄放店。")
	}
	if g == southEight && done(17) && e.floor == 20807 && !has(dragonJajaFeather) {
		if stored[dragonJajaFeather] > 0 {
			return southStop("加加羽毛在寄放店。确认记录点后手动返回，去寄放柜取 13063，再飞加加。")
		}
		return southStop("缺加加单人羽毛 13063，请核对记录点和返程方式。")
	}
	order := []string{haroID, southGoaya, goayaMailID, janID, southPermit, southHerb, tiger, dragon}
	if g == southEight {
		order = []string{southPermit, southHerb, dragon, haroID, southGoaya, goayaMailID, ranchID, janID, tiger}
	}
	if active != "" {
		if active == ranchID && g == southSeven {
			return southStop("七连不含牧场，请先单独结算调查证明书。")
		}
		order = []string{active}
	}
	// These repeatable exchanges have no permanent event. Old manuscripts
	// discard their rewards. Keep the unverified legs selectable, without
	// arming either them or the following leg.
	var uncertain southAdvice
	offer := func(a southAdvice) southAdvice {
		if uncertain.hint == "" {
			return a
		}
		if a.id != "" {
			uncertain.choices = append(uncertain.choices, a.id)
		}
		uncertain.choices = append(uncertain.choices, a.choices...)
		uncertain.hint += a.hint
		return uncertain
	}
	for _, id := range order {
		switch id {
		case southPermit:
			if !done(18) || !done(19) {
				if !now(18) && !now(19) {
					switch e.floor {
					case 2000, 2006, 2009, 7407, 7119, 7203, 7305:
						return southStop("先核对寄放店。取乌鲁力单人羽毛 13071 和加加单人羽毛 13063，留好奇喀喀票。飞乌鲁力再办证。")
					}
				}

				if any(2478) || any(2481) {
					return southStop("已有采伐证或杉的手环，请先核对采伐记录。")
				}
				return southNext(southPermit, "单人从乌鲁力办理采伐证。请核对加加羽毛，英雄任务的许可证要保留。")
			}
			if any(2481) {
				continue
			}
			if w.cedarHeroNeedsPermit(e) {
				return southStop("英雄任务需要许可证，先保留。")
			}
			if !has(2478) {
				return southStop("已办过证，核对寄放店的采伐证和杉的手环，不重复办证。")
			}
			return southNext(cedarID, "在加加收集十四份良质木材。赛尚会收走介绍信，先寄放。")
		case southHerb, southFather:
			if any(1264) {
				continue
			}
			if has(2449) {
				return southNext(southFather, "交一份解药给小孩的父亲。")
			}
			if stored[2447] > 0 || stored[2446] > 0 {
				return southStop("寄放店有竖琴或骨头，核对后继续。")
			}
			if has(2446) {
				return southNext(southHerb, "药剂师会收走全部同种骨头，留用的先寄放。")
			}
			uncertain.choices = append(uncertain.choices, southHerb)
			uncertain.hint += "旧稿可能丢弃竖琴和鸣子。未送药选呼拔拔，已交药可选后续。"
			continue
		case dragon:
			if done(17) {
				if e.floor == 20807 {
					return offer(southNext(dragonReturnID, "已领龙洞奖励，可另用一张加加单人羽毛返村。"))
				}
				continue
			}
			return offer(southOptions("自选龙洞奖励，三玉和笛子会一并交出。先核对乌鲁力羽毛和空位。", dragonRewards[0].id, dragonRewards[1].id, dragonRewards[2].id))
		case haroID:
			if !done(1) {
				if e.floor == 3000 && !now(1) && !has(2401) && !w.haroAfterDragon(e) {
					return offer(southNext(southToTam, "从加加（92,97）步行到塔姆塔姆村，抵达后再选草药任务。"))
				}
				if !now(1) && !has(2401) && w.haroFeather(e) < 0 && (stored[13069] > 0 || stored[13049] > 0) {
					return offer(southStop("寄放店有塔姆塔姆羽毛，先取票再出发。"))
				}
				return offer(southNext(haroID, "从塔姆塔姆村出发。龙洞领奖后可从加加步行，留好返程羽毛和香草。"))
			}
		case southGoaya:
			if !done(6) {
				if stored[2414] > 0 && !has(2414) {
					return offer(southStop("寄放店有贝壳，先核对其他用途。"))
				}
				return offer(southNext(southGoaya, "哥亚山先领宠，留一个宠位。交出贝壳后再进英雄岛需另取。"))
			}
		case goayaMailID:
			if !done(8) {
				return offer(southNext(goayaMailID, "哥亚山送信，按信件和月光花进度续办。"))
			}
		case ranchID:
			if has(2589) {
				return southNext(ranchID, "还有调查证明书，请先确认交证领取 450 石币。")
			}
			if stored[2593] > 0 || stored[2596] > 0 {
				return offer(southStop("先核对寄放的介绍信和蓝手环。"))
			}

			uncertain.choices = append(uncertain.choices, ranchID)
			uncertain.hint += "介绍信和强恩记录不能证明工资已领。未领 450 石币选牧场，已领再选后续。重登后已有宠物须手动换证。"
			continue
		case janID:
			if !done(21) {
				return offer(southNext(janID, "强恩一族。核对奇喀喀与返程羽毛、发饰和信件。"))
			}
		case tiger:
			payouts := 0
			for i := 2451; i <= 2455; i++ {
				payouts += w.countItem(e, i) + stored[i]
			}
			if has(2456) && payouts > 0 {
				return southStop("已有葡萄或毒蘑菇又有食物，请核对是否重接红虎。")
			}
			if any(2455) {
				uncertain.hint += "已有马伦的毒蘑菇，请核对是否已按普通分支交宠。"
			} else if payouts > 0 {
				uncertain.hint += "已有葡萄，请核对是否已交宠。"
			}
			tigerLeg := w.southTiger(e)
			if has(2456) {
				return tigerLeg
			}
			for _, p := range e.pets.Pets {
				if marlonPet(p) {
					return offer(tigerLeg)
				}
			}
			if tigerLeg.id != "" {
				uncertain.choices = append(uncertain.choices, tigerLeg.id)
			}
			uncertain.hint += "旧稿可能丢弃葡萄，请核对红虎是否已交宠。若未交宠，" + tigerLeg.hint
			if g == southEight {
				return offer(southStop("已交宠且牧场已结算则八连到此停手。"))
			}
			if done(17) {
				return offer(southStop("已交宠且龙洞已领奖则七连到此停手。"))
			}
			uncertain.hint += "已交宠再选龙洞奖励。"
		}
	}
	return offer(southStop("请核对奖励，不自动重接。"))
}

func (w *World) southTiger(e *entity) southAdvice {
	pets := 0
	for _, p := range e.pets.Pets {
		if marlonPet(p) {
			if p.Level != 15 || p.Owner != e.char.ID || p.FreeName != "" && p.FreeName != marlonPetName || p.Guard || p.Away || p.CommissionID != 0 || p.EventPet {
				return southStop("已有其他同种宠物，先核对并保留旧宠。")
			}
			pets++
		}
	}
	bait := w.hasItem(e, 2456)
	if pets > 0 {
		if pets != 1 || bait {
			return southStop("已有同种宠物，请先核对并保留旧宠。")
		}
		if e.floor == 200 && max(abs(e.x-298), abs(e.y-928)) <= 5 {
			return southNext("marlon-return", "仅带路回马伦处，核对本次抓到的宠物。")
		}
		return southStop("请核对本次抓到的 15 级宠物，确认后亲自改名「加特力奴」，找马伦核对栏位再交。")
	}
	if e.pets.freeCount() == 0 {
		return southStop("请先留一个宠位。")
	}
	switch e.floor {
	case 3300, 3305:
		return southNext(southFlight, "从乌鲁力飞奇喀喀，确认消耗对应羽毛。")
	case 3406:
		return southNext("marlon-jan", "从吉德家步行到奇喀喀村内。")
	case 3400:
		if !bait {
			return southNext("marlon-house", "前往马伦家，手动领取食物。")
		}
		if max(abs(e.x-59), abs(e.y-72)) <= 5 {
			return southNext(marlonVillage, "带食物走到村北。")
		}
		return southNext("marlon-field", "从村北去（298,928）抓捕。")
	case 3412:
		if bait {
			return southNext("marlon-exit", "已领食物，出屋。")
		}
		return southStop("请找马伦（15,15）领取食物，若已交宠请核对葡萄。")
	case 200:
		if bait {
			return southStop("在（298,928）附近手动捕获 15 级卡特利奴，成功会消耗食物。")
		}
	}
	return southStop("请先回奇喀喀村，核对是否已交宠。")
}

// The itinerary explains a decision already made by the resident. Never
// override its bid with the player's preferred order or dragon reward.
func (w *World) residentSouthKnowledge(e *entity) *questKnowledge {
	r := e.aiActor.resident
	if r.script != nil || r.sharedAssist != nil || e.assistTask != nil || e.inv == nil || e.pets == nil {
		return nil
	}
	if trip := r.marlon; trip != nil {
		if !w.now().Before(trip.until) {
			return nil
		}
		k := &questKnowledge{Quest: "马伦的红虎", Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "prepare", Next: "去奇喀喀找马伦领取食物，保留两个宠位。"}
		if trip.caught != nil {
			k.Phase = "unconfirmed"
			k.Next = "先核对本次捕获记录，保留已有宠物。"
			for i, p := range e.pets.Pets {
				if p == trip.caught && marlonPet(p) && p.Level == 15 && p.Owner == e.char.ID {
					k.Phase = "return"
					k.Next = fmt.Sprintf("回马伦处，只核对本次抓到的第 %d 栏宠物，不能用同种旧宠代替。", i+1)
				}
			}
		} else if w.hasItem(e, 2456) {
			k.Phase = "hunt"
			k.Next = "带食物到奇喀喀北门外（298,928）捕获卡特利奴。"
		}
		return k
	}
	if prep := r.marlonPrep; prep != nil {
		if !w.now().Before(prep.until) {
			return nil
		}
		return &questKnowledge{Quest: "马伦的红虎", Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "prepare", Next: "核对寄放宠物、手续费和奇喀喀羽毛，预留两个宠位。"}
	}
	if r.intent.Goal != "quest" || !w.now().Before(r.intent.Until) {
		return nil
	}
	id := residentSelectedBid(r.intent).Quest
	switch id {
	case marlonQuest:
		return &questKnowledge{Quest: "马伦的红虎", Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "prepare", Next: "确认两个空宠位和奇喀喀行程，保留已有宠物。"}
	case "forestry-permit", "goaya", foobaPlan, foobaFatherPlan, marlonFlightID:
		id = playerQuestPrefix + id
	case haroID, goayaMailID, janID, ranchID, cedarID, dragonReturnID:
	default:
		if dragonChoice(id) == nil {
			return nil
		}
	}
	for _, group := range []string{southSeven, southEight} {
		a := w.southNext(e, group)
		if a.id == id || slices.Contains(a.choices, id) {
			return w.questKnowledgeFor(e, id)
		}
	}
	return nil
}

// Use the native post-dragon road for a separate travel-only start from
// Jaja as well. Do not relax the resident's post-dragon eligibility.
func (w *World) withSouthWalk(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !slices.ContainsFunc(programs, func(p *activities.Script) bool { return p.ID == "s2-f3bc5f1b10cd" && p.Unavailable == "" }) {
		return programs
	}
	path := []classicWalkPoint{{92, 97, 0}}
	for _, f := range []int{3000, 200} {
		r := haroRoad[f]
		for _, at := range r.Checkpoints {
			path = append(path, classicWalkPoint{at[0], at[1], 0})
		}
		path = append(path, classicWalkPoint{r.At[0], r.At[1], r.To})
	}
	path = append(path, classicWalkPoint{81, 70, 0})
	w.classicWalkBuilder(&programs, "南岛七连 · ", "稿 38 加加起步，复用草药返程路线")(southToTam, "加加到塔姆塔姆村", 3000, path)
	return programs
}

// A walk never grants permission to hand in a pet. Describe only what
// this leg does, including when the help model is asked about a pause.
func (w *World) southWalkKnowledge(e *entity, id string) *questKnowledge {
	title := "马伦的红虎"
	var next string
	switch id {
	case southToTam:
		title = "南岛七连 · 到塔姆塔姆村"
		next = "步行到塔姆塔姆村（81,70）停止，再确认草药任务。"
	case "marlon-jan":
		next = "从吉德家走到奇喀喀（60,50），再去马伦家。"
	case "marlon-house":
		next = "带路去马伦家，到站后亲自找马伦领取食物。"
	case "marlon-exit":
		next = "带食物走出马伦家，再去村北。"
	case marlonVillage:
		next = "步行到村北（58,49），保留食物。"
	case "marlon-field":
		next = "带食物到（298,928），到站后手动捕获卡特利奴。"
	case "marlon-return":
		next = "仅带路回马伦处。请亲自核对本次捕获的宠物和栏位。"
	default:
		return nil
	}
	return &questKnowledge{Quest: title, Phase: "route", Next: next, Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
}
