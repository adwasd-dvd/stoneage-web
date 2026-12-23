package world

import (
	"os"
	"regexp"
	"slices"
	"strings"
)

const residentGuideExcerptRunes = 300

type residentGuideExcerpt struct {
	Title    string `json:"section"`
	Text     string `json:"excerpt"`
	legacy   bool
	document bool
}

// LoadResidentGuide adds a public reference before the shared brain starts.
func (b *AIActorBrain) LoadResidentGuide(path string, legacy bool) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	excerpts := indexResidentGuide(string(raw))
	for i := range excerpts {
		excerpts[i].legacy = legacy
		excerpts[i].document = true
	}
	b.travelGuideIndex.add(excerpts)
	b.guide = append(b.guide, excerpts...)
	return nil
}

func indexResidentGuide(doc string) []residentGuideExcerpt {
	var excerpts []residentGuideExcerpt
	var paragraph []string
	title, excludedDepth := "", 0
	excluded := func(s string) bool {
		return strings.Contains(s, "封包") || strings.Contains(s, "外挂") || strings.Contains(s, "GM指令")
	}
	flush := func() {
		if len(paragraph) == 0 {
			return
		}
		text := []rune(strings.Join(paragraph, "\n"))
		for len(text) > 0 {
			end := min(len(text), residentGuideExcerptRunes)
			excerpts = append(excerpts, residentGuideExcerpt{Title: title, Text: string(text[:end])})
			if end == len(text) {
				break
			}
			text = text[end-32:]
		}
		paragraph = paragraph[:0]
	}
	for line := range strings.SplitSeq(doc, "\n") {
		line = strings.TrimSpace(line)
		label := strings.TrimLeft(line, "#")
		if depth := len(line) - len(label); depth > 0 && strings.HasPrefix(label, " ") {
			flush()
			title = strings.TrimSpace(label)
			if excludedDepth != 0 && depth <= excludedDepth {
				excludedDepth = 0
			}
			if excludedDepth == 0 && excluded(title) {
				excludedDepth = depth
			}
			continue
		}
		if line == "" || line == "---" || excluded(line) {
			flush()
			continue
		}
		if excludedDepth == 0 && title != "" {
			paragraph = append(paragraph, line)
		}
	}
	flush()
	return excerpts
}

func (b *AIActorBrain) residentGuideFor(o actorObservation) []residentGuideExcerpt {
	if notes := b.materialAnswer(o.Message); len(notes) > 0 {
		return notes
	}
	if match := marefiaQuestion(o.Message); match != nil {
		// Avoid substituting a generic MM guide for a missing level or conflicting generations.
		if note, ok := marefiaFieldGuide(match, b.marefiaGuide); ok {
			return []residentGuideExcerpt{note}
		}
		return nil
	}
	if note, ok := publicGameGuide(o.Message); ok {
		return []residentGuideExcerpt{note}
	}
	// Follow-up searches may retain only the pet name. Surface both
	// acquisition and eligibility without changing the direct chat handler.
	switch strings.TrimRight(strings.ToUpper(strings.Join(strings.Fields(o.Message), "")), "？?。！!") {
	case "祖母领玛蕾菲雅", "祖母领取玛蕾菲雅", "祖母领宠", "祖母领MM", "玛蕾菲雅领取", "玛蕾菲雅祖母",
		"玛蕾菲雅", "玛雷菲雅", "马雷菲亚", "MM", "一代玛蕾菲雅", "二代玛蕾菲雅", "一代MM", "二代MM":
		return []residentGuideExcerpt{
			{Title: "玛蕾菲雅领取", Text: marefiaBox + marefiaRepeat},
			{Title: "宠物转生", Text: petRebirthGuide},
		}
	}
	stages := heroStageGuides(o.Message)
	if permitGuideQuestion(o) {
		stages = append(stages, residentGuideExcerpt{Title: "南岛 · 采伐许可证", Text: permitGuide})
		stages = slices.DeleteFunc(stages, func(g residentGuideExcerpt) bool { return g.Title == residentHeroWaterStoneScript.Title })
	} else if o.Message == "" && o.ActiveScript != nil && o.ActiveScript.Title == residentHeroWaterStoneScript.Title {
		stages = append(stages, residentGuideExcerpt{Title: residentHeroWaterStoneScript.Title, Text: waterStoneGuide})
	}
	if heroGuideQuestion(o.Message) {
		stages = append(stages, residentGuideExcerpt{Title: heroCampaignTitle, Text: heroGuideBranches})
	}
	if notes := rebirthGuideFor(o); len(notes) > 0 {
		return slices.Concat(notes, stages)
	}
	if len(stages) > 0 {
		return stages
	}
	// A live fare already has its scoped references. Do not mix in
	// keyword matches for other shops or legacy single-ticket prices.
	if o.LedgerPlanFacts != nil && slices.ContainsFunc(o.LedgerPlanFacts.Supply, func(s residentSupplyOption) bool { return s.Reference != nil }) {
		return nil
	}
	if len(b.guide) == 0 {
		return nil
	}
	current := o.Goal + " " + o.Reason
	if o.ActiveScript != nil {
		current += " " + o.ActiveScript.Title
	}
	for _, nearby := range o.NearbyScripts {
		current += " " + nearby.Title
	}
	if o.Career != nil {
		current += " " + o.Career.Name + " " + o.Career.Next
	}
	terms := []string{
		"练级", "柯奥山", "龟洞", "阿布", "海洞", "海主人", "五兄弟", "成人礼", "成年礼", "转生",
		"骑乘", "骑宠", "忠诚", "雷龙", "老虎", "金虎", "马雷菲亚", "玛蕾菲雅", "圣石",
		"送货", "快递", "卖肉", "补给", "回复", "料理", "合成", "精灵", "装备", "交易", "荣誉", "家族",
		"宠物转生", "抓宠", "声望", "交通", "跑环", "哥亚山", "海贼", "马祖",
	}
	type term struct {
		text   string
		weight int
	}
	query := make([]term, 0, len(terms))
	for _, word := range terms {
		switch {
		case strings.Contains(o.Message, word):
			query = append(query, term{word, 10})
		case o.Message == "" && strings.Contains(current, word):
			query = append(query, term{word, 4})
		case o.Message == "" && strings.Contains(o.Map, word):
			query = append(query, term{word, 2})
		}
	}
	type match struct {
		excerpt residentGuideExcerpt
		score   int
	}
	var matches []match
	sections := make(map[string]int)
	for _, excerpt := range b.guide {
		score := 0
		if excerpt.legacy {
			title := excerpt.Title
			if i := strings.LastIndex(title, "（"); i >= 0 {
				title = title[:i]
			}
			if len([]rune(title)) >= 3 && strings.Contains(o.Message+" "+current, title) {
				score += 50
			}
		}
		for _, q := range query {
			if strings.Contains(excerpt.Title, q.text) {
				score += 2 * q.weight
			}
			if strings.Contains(excerpt.Text, q.text) {
				score += q.weight
			}
		}
		if score == 0 {
			continue
		}
		if i, ok := sections[excerpt.Title]; ok {
			if score > matches[i].score {
				matches[i] = match{excerpt, score}
			}
		} else {
			sections[excerpt.Title] = len(matches)
			matches = append(matches, match{excerpt, score})
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int { return b.score - a.score })
	var top []residentGuideExcerpt
	for _, result := range matches[:min(3, len(matches))] {
		top = append(top, result.excerpt)
	}
	return top
}

// Never infer the speaker's progress from the answering resident.
const heroGuideBranches = "到英雄岛后，前传没做完就先帮老爷爷寻找失踪的孙女，完成后再找玛丽娜丝接四圣石委托。"

// A bare follow-up may refer to the previous clause in this message.
// Match the entire question so a new destination or goal keeps its own reply.
var heroGuideFollowup = regexp.MustCompile(
	`^(?:我(?:已|已经|刚|刚刚)?把?)?(?:英雄岛前传|寻找失踪的孙女|四颗?圣石(?:委托)?|英雄岛连做)` +
		`(?:组队)?(?:已经|刚刚|刚)?(?:做完|做过|完成|接到|接|交完|交|过|跑完)了?[，,。]\s*` +
		`(?:那我|那|我)?(?:下一步|接下来|然后)(?:该|要)?` +
		`(?:去哪里|去哪儿?|去?找谁|怎么走|怎么办|怎么做|怎么接|呢)[呢呀啊吗]?[？?。！!]*$`)

// Exclude a question about another action, not a party condition such
// as “不组队的话该去哪”.
var heroOtherAction = regexp.MustCompile(`(?:怎么|如何|去哪儿?|去哪里|在哪儿?|在哪里)(?:去|能|可以)?(?:组队|转宠|抓|捕捉)`)

func heroGuideQuestion(text string) bool {
	if strings.ContainsAny(text, "，,。") && heroGuideFollowup.MatchString(strings.TrimSpace(text)) {
		return true
	}
	for _, part := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("。！？!?；;，,\n", r) }) {
		if !strings.Contains(part, "英雄岛前传") && !strings.Contains(part, "寻找失踪的孙女") && !strings.Contains(part, "四圣石") && !strings.Contains(part, "四颗圣石") && !strings.Contains(part, "英雄岛连做") {
			continue
		}
		if len(rebirthTopic(part)) > 0 || strings.Contains(part, "练级") {
			continue
		}
		if heroOtherAction.MatchString(part) {
			continue
		}
		for _, word := range []string{"怎么走", "怎么去", "怎么做", "怎么接", "怎么过", "怎么跑", "去哪", "在哪", "找谁", "下一步", "接下来", "攻略", "路线", "带路"} {
			if strings.Contains(part, word) {
				return true
			}
		}
	}
	return false
}

// Send the directory step only to the asker, never into the public chat,
// the resident's history, or the model's previousExchange.
func (w *World) showHeroGuide(player, actor *entity, color int, question string) {
	next := heroGuideBranches
	if player.inv != nil {
		entry := w.playerHeroCampaignEntry(player)
		if entry.Purpose != "" {
			next = entry.Purpose
		} else if player.eventDone(64) {
			next = "四圣石委托已完成。"
		}
	}
	w.sysMsg(player, actor.name+"告诉你：打开辅助脚本「"+heroCampaignTitle+"」。"+next, color)
	// Nearby listeners only get the public introduction. Share the same
	// reviewed stage facts as the resident guide, never the raw question.
	for _, g := range heroStageGuides(question) {
		w.sysMsg(player, actor.name+"告诉你："+g.Title+"。"+g.Text, color)
	}
}

// GuideHit is public reference material, never evidence of a character's state.
type GuideHit struct {
	Source  string `json:"source"`
	Section string `json:"section"`
	Excerpt string `json:"excerpt"`
}

// QueryGuide uses the same selection and ordering as a resident answering a player.
func (b *AIActorBrain) QueryGuide(question string) []GuideHit {
	hits := []GuideHit{}
	question = strings.TrimSpace(question)
	if question == "" {
		return hits
	}
	for _, note := range b.residentGuideFor(actorObservation{Message: question}) {
		source := "本版内置攻略"
		if note.legacy {
			source = "旧版脚本攻略"
		} else if note.document {
			source = "玩家资料库"
		}
		hits = append(hits, GuideHit{Source: source, Section: note.Title, Excerpt: note.Text})
	}
	return hits
}

// Source: forestry-permit in flows.json, cedarGap and South Island route 35.
// Keep the original chain's preparation separate from a single permit.
const permitGuide = "本服「采伐许可证」15级起。初办到乌鲁力村找樵夫巴尔（60,75）领委托书。向哈恩领水壶，找科巴尔特取水，回哈恩处换石斧，留2格交巴尔拿介绍信和折断的斧头，再交加加村赛尚（114,69）领证。重办先找乌鲁力年轻人（46,55）重开委托。" +
	"用羽毛赶路时，没到乌鲁力才需去乌鲁力的羽毛，另留加加村羽毛。若票已寄存，先在道具寄放店取。" +
	"南岛第35稿从渔村或伊甸四城记录点起步，原稿建议留15格，居民自动连做伐木起步需16格。单人收集14份良质的木材换手环会消耗证。英雄岛涛之圣石要用这张证，想留证就停在领证。"

func permitGuideQuestion(o actorObservation) bool {
	text := o.Message
	if text == "" {
		if o.ActiveScript != nil {
			text = o.ActiveScript.Title
		} else {
			text = o.Goal + " " + o.Reason
		}
	}
	named := strings.Contains(text, "采伐许可证") || strings.Contains(text, "伐木许可证")
	if strings.Contains(text, "英雄岛") || strings.Contains(text, "涛之圣石") {
		// Mixed topics are only safe when the permit is the explicit object
		// of the final question, not a completed step before the stone.
		return heroPermitQuestion.MatchString(strings.TrimSpace(text))
	}
	return named || (strings.Contains(text, "办证") && (strings.Contains(text, "乌鲁力") || strings.Contains(text, "南岛") || strings.Contains(text, "伐木")))
}

var heroPermitQuestion = regexp.MustCompile(`^(?:请问)?(?:英雄岛)?(?:涛之圣石)?(?:要的|需要的|所需的|的)?(?:采伐|伐木)许可证(?:怎么领|在哪领|怎么办理)[呢吗？?！!。]*$`)

// The two hand-ins belong to different stages of hero-water-stone.
const miningSpaceGuide = "五块超特级矿石需预留 5 格，每已有一块少留一格。缺矿且未持采石权利书时，另留一格和 1000 石币购书。"

const waterStoneGuide = "完成英雄岛前传，向玛丽娜丝接四圣石委托。先做泰坦队的公文任务，训练任务鲁乌到30级，收集5份超特级矿石换采石鉴定书。" + miningSpaceGuide + "给泰坦队长交鲁乌和鉴定书，只带一份鉴定书。再找米兰达接任务，向小队长领迪欧，练到30级。米兰达会收走全部采伐许可证，只带一张，和任务迪欧一起交给她领涛之圣石。两次都会交出宠物，核对后再确认。许可证不要拿去换手环。四圣石委托进行中若已领但遗失涛之圣石，向米兰达补领。"

// AnswerParts separates independent conditions for direct display. Keep the
// original search hits intact for JSON clients and model context.
func (h GuideHit) AnswerParts() []GuideHit {
	if h.Source == "本版内置攻略" {
		box := GuideHit{Source: h.Source, Section: "免任务开包", Excerpt: marefiaBox}
		switch h.Excerpt {
		case marefiaBox + marefiaRepeat:
			return []GuideHit{box, {Source: h.Source, Section: "任务重领", Excerpt: marefiaRepeat}}
		case petRebirthGuide + marefiaBox + marefiaAfterPet, petRebirthNext + petRebirthCost + marefiaBox + marefiaAfterPet:
			h.Excerpt = strings.TrimSuffix(h.Excerpt, marefiaBox+marefiaAfterPet)
			return []GuideHit{h, box, {Source: h.Source, Section: "二代任务重领与灵体材料", Excerpt: marefiaAfterPet}}
		}
	}
	return []GuideHit{h}
}
