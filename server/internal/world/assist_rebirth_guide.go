package world

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Reconcile 玩家资料库 and 居民脚本攻略 with flows.json, guardianStop and
// transRequirements. Encounter group 754 also exists on 6F. Only 8F/12F are scripted stops.
// These notes are for readers only. They never grant eligibility or consent.
const (
	petFirstKing       = "带一只本人的 79 级 MM 走漆黑，满石可选。将要转的 80 级以上宠设为战宠，在精灵王处核名再确认。超过 79 级的 MM 会被清除，切勿带去。"
	petThenCharacter   = "交出 MM 后，目标宠回到 1 级，另行核对人物转生和守护兽。只转人时先寄放 MM。五转要交齐地、水、火、风四只守护兽。宠位不足时可先转宠，再走一次漆黑补抓。"
	petBeforeCharacter = petFirstKing + petThenCharacter
	marefiaCharacter   = "人物转生不用再领玛蕾菲雅。请先寄存79级玛蕾菲雅，带着它见精灵王会进入宠转对话。人物一至五转要对应守护兽，六转另需指定二转长老宠和碎片。"

	marefiaBox      = "免任务再拿一只玛蕾菲雅：可以，前提是有宠物包并留一个宠位。一代包（24800）、二代包（24818）同名，看说明区分。每包一只普通1级宠。开包不补任务进度，转宠仍须成人礼、找新藏、祖母领宠。"
	marefiaRepeat   = "任务奖励另算：一代找祖母不能重领，人物转生也保留记录，补项链不发宠。二代水晶柱每轮限领一次，宠物转生不重置。人物转生后需重新满足灵体任务条件，至少80级，交火的守护、绿珀石和绿蓝红黄四种水晶石。"
	marefiaAfterPet = "二代同一轮不能重复领。任务已领过，须等人物转生后重新满足灵体任务条件才能再领。人物至少80级，到水晶柱交火的守护、绿珀石和绿蓝红黄四种水晶石。宠物转生不重置，开宠物包也不算任务领宠。"

	petRebirthStart = "人物完成成人礼，渔村祖父（50,48）接「找新藏」。新藏领金珠，打里昂蛙王换黑玉，交还新藏再对话一次。渔村祖母（49,47）领玛蕾菲雅，按代数和等级到景点放出对话收回，逐段解锁至79级。"
	petRebirthNext  = "材料宠：玛蕾菲雅必须停在79级！超过79级见精灵王会被移除。只带一只自己的玛蕾菲雅。一转可用模板718或401，二转只认401（二代）。到漆黑洞窟地下20楼找精灵王（31,28）。"
	petRebirthCost  = "人物至少80级，须已完成成人礼、新藏任务和祖母领宠。目标宠至少80级，解除骑乘、未融合、非玛蕾菲雅。核名后确认。成功交出玛蕾菲雅，目标宠回1级，最多转生两次。灵石非必需，会清除背包对应灵石和灵项链。"
	petRebirthGuide = petRebirthStart + petRebirthNext + petRebirthCost

	sixthPrep    = "六转另需完成英雄岛前传「寻找失踪的孙女」（任务日志称萨姆吉尔任务）、泪之石和雷尔任务（含两段），带至少 15 个魔界之门碎片和一只二转长老宠（乌力乌力、凯比、克克尔或威伯）。"
	shardWarning = "每次转生都会收走背包里全部魔界之门碎片，确认前核对交付宠物。"
)

var sixthQuestNames = map[int]string{63: "英雄岛前传 · 寻找失踪的孙女", 136: "泪之石", 175: "雷尔上段", 176: "雷尔下段"}

func pendingSixthQuests(e *entity) []string {
	var pending []string
	for _, ev := range transSixEvents {
		if !e.eventDone(ev) {
			pending = append(pending, sixthQuestNames[ev])
		}
	}
	return pending
}

func (w *World) rebirthDeliveryNote(e *entity) string {
	if e.char.Trans == transMax-1 {
		parts := []string{"六转准备"}
		if pending := pendingSixthQuests(e); len(pending) > 0 {
			parts = append(parts, "待完成 "+strings.Join(pending, "、"))
		} else {
			parts = append(parts, "四项前置任务已完成")
		}
		if slot := transFindPet(e, transSixPetOK); slot < 0 {
			parts = append(parts, "缺二转长老宠（乌力乌力、凯比、克克尔或威伯）")
		} else {
			parts = append(parts, fmt.Sprintf("二转长老宠在宠物栏第 %d 格", slot+1))
		}
		n := w.countItem(e, transShard)
		shards := fmt.Sprintf("背包魔界之门碎片 %d/15", n)
		if n < 15 {
			shards += fmt.Sprintf("，还差 %d 个", 15-n)
		}
		return strings.Join(append(parts, shards), " · ") + "。" + shardWarning
	}
	return shardWarning
}

const (
	caveGuideStart       = "先完成成人礼，单独行动。按进度补做玄黄、琉璃、深红、碧青。"
	genouFirstTripGuide  = "玄黄守门人要求人物满 70 级。未接威尔委托时，从渔村用票出发要备 2 枚卡坦羽毛，首程用 1 枚，留 1 枚。"
	genouSecondTripGuide = "已接威尔委托后，从渔村再飞卡坦去找姆哈萨只需 1 枚卡坦羽毛。"
	caveGuideEnd         = "各洞按当前进度核对羽毛。重登后继续玄黄单洞或四洞连做，用票前须本人重新确认。四洞完成后，转人物选「漆黑洞穴连做」。先转宠则另行核对 MM 和目标宠。"
)

var rebirthGuide = []residentGuideExcerpt{
	{Title: "01 成人仪式", Text: "30 级起，可从渔村出发找仪式审判官。领 15 个仪玉前留 15 格背包，交回后接「四大精灵洞窟连做」。"},
	{Title: "02 四大精灵洞窟", Text: caveGuideStart + genouFirstTripGuide + genouSecondTripGuide + caveGuideEnd},
	{Title: "03 漆黑洞穴连做", Text: "人物转生需 80 级并完成四洞。可从吉鲁岛西侧入洞。一至五转可在漆黑 4、6 楼手动遇敌。缺守护兽时连做在 8 楼暂停，错过可去 12 楼补抓。一至四转依次交地、水、火、风守护兽，五转各一只。留足宠物空位。连做已含精灵王对话。"},
	{Title: "人物转生 · 交付前", Text: "已备齐交付宠物可选「精灵王人物转生」。先分配属性点，最终守门人前离队。" + sixthPrep + shardWarning},
}

func rebirthGuideFor(o actorObservation) []residentGuideExcerpt {
	if o.Message != "" {
		return rebirthTopic(o.Message)
	}
	if o.ActiveScript != nil {
		return rebirthTopic(o.ActiveScript.Title)
	}
	if o.Career != nil && o.Career.Name == "六转后的冒险" {
		return nil
	}
	if notes := rebirthTopic(o.Goal + " " + o.Reason); len(notes) > 0 {
		return notes
	}
	for _, s := range o.NearbyScripts {
		if notes := rebirthTopic(s.Title); len(notes) > 0 {
			return notes
		}
	}
	if o.Career != nil {
		return rebirthTopic(o.Career.Name)
	}
	return nil
}

func rebirthTopic(text string) []residentGuideExcerpt {
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(text, word) {
				return true
			}
		}
		return false
	}
	if has("MM", "玛蕾菲雅", "玛雷菲雅", "mm") && has("交易", "转手", "买来", "买的", "换主人", "购买", "买MM", "买 MM") {
		return []residentGuideExcerpt{{Title: "MM 交易与转宠", Text: "当面交易后 MM 归买家，保留等级与成长点。买家转宠还须达到 80 级，完成成人礼、找新藏和祖母领宠。只做四洞不能代替后两项。" + petRebirthNext}}
	}
	if has("满级以后", "满级之后", "140级以后", "140级之后", "140 级以后", "140 级之后", "成人礼到MM", "成人礼到 MM") {
		return []residentGuideExcerpt{
			rebirthGuide[0], rebirthGuide[1],
			{Title: "03 领 MM 和培养", Text: petRebirthStart + "给祖母的奖励留一个宠位和一个道具位。一代 10 级先去萨姆吉尔，15 级卡坦，20 级柯尔克。放出对话后收回，复查等级上限。灵石交给渔村祖母镶项链，再给 MM 使用。" + mmStoneRule},
			{Title: "04 先转宠再转人", Text: petBeforeCharacter},
		}
	}
	if has("先转宠", "先宠后人", "先给宠物转生", "先转人还是转宠") {
		return []residentGuideExcerpt{{Title: "先转宠再转人", Text: petBeforeCharacter}, {Title: "宠物转生条件", Text: petRebirthCost}}
	}
	// Match explicit character subjects, or a character stage preceding
	// a pet prerequisite. A later bare 转生 can still refer to the pet.
	petAt := len(text)
	stages := text
	for _, word := range []string{"宠物转生", "宠转", "宠物一转", "宠物二转", "宠物能转生", "宠物怎么转生", "宠物能否转生", "宠物可以转生", "怎样转宠", "怎么转宠", "去哪转宠", "如何转宠", "宠物如何转生", "宠物要怎么转生", "宠物的转生", "宠物能不能转生"} {
		stages = strings.ReplaceAll(stages, word, "")
		if i := strings.Index(text, word); i >= 0 && i < petAt {
			petAt = i
		}
	}
	petTopic := petAt < len(text)
	// A level question can mention the player without asking about character
	// rebirth. Only count stages outside the matched pet expressions.
	character := has("人物", "角色")
	if petTopic && character && has("级") && !has("区别", "前置") {
		character = false
		for _, stage := range []string{"转生", "一转", "二转", "三转", "四转", "五转", "六转", "6转", "6 转"} {
			if strings.Contains(stages, stage) {
				character = true
				break
			}
		}
	}
	if petTopic && !character {
		prefix := text[:petAt]
		for _, stage := range []string{"转生", "一转", "二转", "三转", "四转", "五转", "六转", "6转", "6 转"} {
			if strings.Contains(prefix, stage) {
				character = true
				break
			}
		}
	}
	// Short labels are ambiguous inside longer map names, e.g. 帕拉火洞窟.
	shortCave := false
	subject := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "请问"))
	for _, alias := range []string{"红洞", "蓝洞", "地洞", "风洞", "水洞", "火洞", "黑洞"} {
		if strings.HasPrefix(subject, alias) {
			shortCave = true
			break
		}
	}
	mentionsMM := has("玛蕾菲雅", "玛雷菲雅", "马雷菲亚") || strings.Contains(strings.ToUpper(text), "MM")
	atCap := mentionsMM && has("79级", "79 级")
	petOnly := !character && !has("六转", "6转", "6 转", "三转", "四转", "五转")
	acquiringMM := mentionsMM &&
		has("重复获取", "重复领", "重新获取", "重新领", "再领", "再拿", "再获得", "宠物包", "不做任务", "不用做任务", "不完成任务", "免任务", "补领", "怎么领", "怎么获得", "怎么获取")
	marefiaNotes := []residentGuideExcerpt{{Title: "玛蕾菲雅领取", Text: marefiaBox + marefiaRepeat}}
	switch {
	// Asking how to get another MM after rebirth differs from asking
	// whether the next character rebirth requires an MM.
	case acquiringMM && (character || has("六转", "6转", "6 转")) && has("需要", "要不要", "必须", "要再领", "要再拿", "前置") && !has("怎么", "如何", "哪里", "去哪"):
		return []residentGuideExcerpt{{Title: "人物转生与玛蕾菲雅", Text: marefiaCharacter}}
	case has("伊甸精灵王", "六转后", "六转以后", "6转后") && !acquiringMM:
		return nil
	case petOnly && (petTopic || atCap && has("之后", "然后", "下一步", "接下来", "转生", "怎么办")):
		// A bare acquisition question can mention rebirth only as context.
		destinations := text
		for _, phrase := range []string{"去哪再领", "去哪再拿", "去哪领", "去哪补领"} {
			destinations = strings.ReplaceAll(destinations, phrase, "")
		}
		destination := strings.Contains(destinations, "去哪")
		if acquiringMM && !destination && !has("消耗", "扣掉", "交出", "找谁", "几级", "多少级", "等级", "条件", "精灵王", "去哪转", "怎么转", "下一步", "转完", "怎么做") {
			return marefiaNotes
		}
		answer := petRebirthGuide
		if atCap {
			answer = petRebirthNext + petRebirthCost
		}
		if acquiringMM {
			answer += marefiaBox + marefiaAfterPet
		}
		return []residentGuideExcerpt{{Title: "宠物转生", Text: answer}}
	case acquiringMM && has("怎么", "如何", "哪里", "去哪", "怎样", "哪儿"):
		return marefiaNotes
	case has("六转", "6转", "6 转"):
		return []residentGuideExcerpt{{Title: "人物六转", Text: "80 级并完成四洞后，从吉鲁岛西侧或漆黑洞内前往精灵王。六转不用补抓守护兽。"}, rebirthGuide[3]}
	case petTopic:
		return []residentGuideExcerpt{{Title: "人物和宠物转生", Text: "人物一至五转需要对应守护兽，无需先做宠物转生。六转才要求一只指定的二转长老宠。"}, rebirthGuide[2], rebirthGuide[3]}
	case character && has("一转", "二转", "三转", "四转", "五转", "转生"):
		return rebirthGuide[2:]
	case shortCave && strings.HasPrefix(subject, "黑洞") || has("漆黑洞穴", "漆黑洞窟", "漆黑的洞窟", "转生守护兽", "人物转生", "转生用宠", "漆黑守护兽") || has("守护兽") && has("转生", "漆黑", "一转", "二转", "三转", "四转", "五转"):
		return rebirthGuide[2:]
	case shortCave || has("四大精灵洞", "四大洞", "四洞", "风之洞窟", "地之洞窟", "火之洞窟", "水之洞窟", "风之竖琴", "大地之羽", "碧青", "碧清", "玄黄", "琉璃洞", "深红洞"):
		return rebirthGuide[1:3]
	case has("成人礼", "成人仪式", "成年礼"):
		return rebirthGuide[:2]
	case acquiringMM:
		return marefiaNotes
	case has("转生"):
		return rebirthGuide[1:]
	}
	return nil
}

// Private tells never reuse the public nearby conversation or retain player text.
type petGuideThread struct {
	actor *entity
	until time.Time
}

func marefiaTopic(answer string) bool {
	return answer == marefiaBox+marefiaRepeat || strings.HasPrefix(answer, petRebirthStart+petRebirthNext) || strings.HasPrefix(answer, petRebirthNext+petRebirthCost)
}

// Only continue an implicit subject. A named item, pet or quest starts a new topic.
var marefiaFollowup = regexp.MustCompile(`^(那么|那)?(我记得)?(某种情况下)?` +
	`(作为材料的|材料宠)?(这只|它|这个|那只)?(用掉|消耗|交出|转完|用完)?(了)?(以后|之后|后)?` +
	`(还)?(可以|能不能|能|可不可以|怎么|如何|哪里|去哪)?(在)?(不做任务|不完成任务|不用做任务|免任务)?(的情况下)?` +
	`(再拿|再领|再获得|重领|补领|重复领取|重复领|重复获取|重新获得|重新获取|重新领)(一只|一次)?(吗|么|呢)?$`)

func implicitMarefiaQuestion(text string) bool {
	return marefiaFollowup.MatchString(strings.NewReplacer("，", "", " ", "", ",", "").Replace(strings.TrimRight(strings.TrimSpace(text), "？?。！!")))
}

// Keep the irreversible hand-in and the level cap literal even if the model is offline.
func petRebirthAnswer(text string) string {
	notes := rebirthTopic(text)
	if len(notes) == 2 && notes[0].Text == petBeforeCharacter && notes[1].Text == petRebirthCost {
		return petBeforeCharacter + petRebirthCost
	}
	if len(notes) == 1 && notes[0].Text == marefiaCharacter {
		return marefiaCharacter
	}
	if len(notes) != 1 || (notes[0].Title != "宠物转生" && notes[0].Title != "玛蕾菲雅领取") {
		return ""
	}
	return notes[0].Text
}

func (w *World) showPetRebirthGuide(player, actor *entity, color int, answer string) {
	if answer == petBeforeCharacter+petRebirthCost {
		for _, line := range []string{petFirstKing, petRebirthCost, petThenCharacter} {
			w.sysMsg(player, actor.name+"告诉你："+line, color)
		}
		return
	}
	if answer == marefiaCharacter {
		w.sysMsg(player, actor.name+"告诉你："+answer, color)
		return
	}
	if answer == marefiaBox+marefiaRepeat {
		w.sysMsg(player, actor.name+"告诉你："+marefiaBox, color)
		w.sysMsg(player, actor.name+"告诉你："+marefiaRepeat, color)
		return
	}
	if strings.HasPrefix(answer, petRebirthStart) {
		w.sysMsg(player, actor.name+"告诉你："+petRebirthStart, color)
	}
	w.sysMsg(player, actor.name+"告诉你："+petRebirthNext, color)
	w.sysMsg(player, actor.name+"告诉你："+petRebirthCost, color)
	if strings.HasSuffix(answer, marefiaAfterPet) {
		w.sysMsg(player, actor.name+"告诉你："+marefiaBox, color)
		w.sysMsg(player, actor.name+"告诉你："+marefiaAfterPet, color)
	}
}
