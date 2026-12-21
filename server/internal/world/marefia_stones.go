package world

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"

	"sa/server/internal/data"
)

// ITEM_useOtherEditBase updates the four packed CHAR_ALLOCPOINT fields only
// below level 74. The current values cannot reconstruct a feeding history.
const mmStoneRule = "一、二代 MM 的体力、攻击、防御、敏捷成长点各到 50 才算满石。建议在 70 级暂停练级，最晚在 73 级用成长项链，74 级起使用仍会消耗，但不再增加成长点。混合项链可能降低其他项。"

var mmStoneQuestion = regexp.MustCompile(`^(一代|二代)?(?i:MM|玛[蕾雷]菲[雅亚])(满石|吃石|怎么吃石|怎么满石|几级前吃石|成长项链|满石条件|灵石|灵石哪里打|打灵石)$`)

// Keep individual values confined to the owner's handoff.
func mmStoneProgress(m *Pet) string {
	a := m.Alloc
	if a == [4]int{50, 50, 50, 50} {
		return "已满石，四项成长点均为 50。"
	}
	stats := fmt.Sprintf("成长点（体/攻/防/敏）%d/%d/%d/%d。", a[0], a[1], a[2], a[3])
	if m.Level >= 74 {
		return stats + "未满石，使用成长项链只会消耗道具。"
	}
	return stats + "若要满石，升到 74 级前先把四项补到 50。"
}

// MarefiaStoneFact links a hunting area to an optional local walking script.
// The color order also matches the first eligible exchange at the grandmother.
type MarefiaStoneFact struct {
	Script  string           `json:"script"`
	Gate    MarefiaStoneGate `json:"gate"`
	Name    string           `json:"name"`
	Item    int              `json:"item"`
	Floor   int              `json:"floor"`
	X       int              `json:"x"`
	Y       int              `json:"y"`
	Enemy   int              `json:"enemy"`
	Carrier string           `json:"carrier"`
	Pure    int              `json:"pure"`
	Stat    string           `json:"stat"`
}

type MarefiaStoneGate struct {
	Village  string `json:"village"`
	Floor    int    `json:"floor"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	MinLevel int    `json:"minLevel"`
}

func MarefiaStoneReferences() []MarefiaStoneFact {
	return []MarefiaStoneFact{
		{"mm-stone-earth", MarefiaStoneGate{"乌鲁力", 200, 359, 671, 65}, "地灵石", 19625, 21001, 23, 10, 1661, "绿人龙", 19629, "防御"},
		{"mm-stone-water", MarefiaStoneGate{"奇喀喀", 200, 73, 696, 65}, "水灵石", 19626, 21201, 23, 22, 1662, "蓝人龙", 19630, "体力"},
		{"mm-stone-fire", MarefiaStoneGate{"达那", 30502, 45, 41, 65}, "火灵石", 19627, 30001, 10, 10, 1663, "红人龙", 19631, "攻击"},
		{"mm-stone-wind", MarefiaStoneGate{"卡坦", 100, 278, 325, 70}, "风灵石", 19628, 11201, 10, 10, 1664, "黄人龙", 19632, "敏捷"},
	}
}

const MarefiaSocketAdvice = "出发前可在渔村（67,62）向巫女购买单人羽毛 #13062（2000 石币）。打到石后，在辅助的「按进度继续」里确认用票回村，再去祖母旁手动镶嵌。已有材料可选「自动镶嵌与智能喂养」，逐次确认，不代打石。选择「MM · 专训」的满石目标，70 级起未满石先停练，逐次确认单人票、镶嵌和不减项的喂养。守人要求先离队。带任务项链 #19624 才能遇到对应精灵王人龙。每只基础携石率 15%，受掉率倍率影响。完成成人礼、新藏和祖母领宠任务后，到渔村 2000（49,47）附近找祖母，转宠后的任务进度可能影响对话。留一个空位，已有灵项链时先处理。祖母按地、水、火、风顺序取第一种灵石一颗，随机镶嵌，纯项链占 1/9。使用前核对实际增减，最迟 73 级使用。"

const mmStoneTitle = "玛蕾菲雅满石"

func stoneGuide(q string, nearby bool) (residentGuideExcerpt, bool) {
	name := materialQuestion(strings.TrimRight(strings.Join(strings.Fields(norm.NFKC.String(q)), ""), "？?。！!"))
	all := mmStoneQuestion.MatchString(name) || name == "满石" || name == "灵石" || name == "打灵石"
	var lines []string
	for _, s := range MarefiaStoneReferences() {
		if all || name == s.Name || name == "#"+strconv.Itoa(s.Item) || name == "#"+strconv.Itoa(s.Pure) {
			if nearby {
				if !all {
					return residentGuideExcerpt{Title: mmStoneTitle, Text: fmt.Sprintf("成人礼后人物满%d级，单人带 #19624 到 %d（%d,%d）附近打%s，每只基础 15%% 携%s。渔村祖母随机镶嵌，纯项链占 1/9，加%s 2 点。最迟 73 级使用，先核对减项。", s.Gate.MinLevel, s.Floor, s.X, s.Y, s.Carrier, s.Name, s.Stat)}, true
				}
				lines = append(lines, fmt.Sprintf("%s %d", s.Name, s.Floor))
				continue
			}
			lines = append(lines, fmt.Sprintf("%s #%d 从%s出发，成人礼后人物满 %d 级，单人经守人 %d（%d,%d），到 %d（%d,%d）附近打%s，纯项链 #%d 加%s 2 点。", s.Name, s.Item, s.Gate.Village, s.Gate.MinLevel, s.Gate.Floor, s.Gate.X, s.Gate.Y, s.Floor, s.X, s.Y, s.Carrier, s.Pure, s.Stat))
		}
	}
	if len(lines) == 0 {
		return residentGuideExcerpt{}, false
	}
	if nearby {
		return residentGuideExcerpt{Title: mmStoneTitle, Text: "单人带任务项链 #19624 打" + strings.Join(lines, "、") + "。渔村祖母随机镶嵌，先核对减项。最迟 73 级把四项成长各补至 50。搜「MM满石」看坐标。"}, true
	}
	return residentGuideExcerpt{Title: mmStoneTitle, Text: mmStoneRule + strings.Join(lines, "") + MarefiaSocketAdvice}, true
}

// Evaluate actual rolls after clamping. Both the player's hint and the
// resident's decision reject any loss, even when the total would increase.
type necklaceEffect [4]int

func necklaceChange(p *Pet, it *Item) (result necklaceEffect) {
	mods := necklaceMods(it)
	for k, old := range p.Alloc {
		result[k] = clamp(old+mods[k], 0, 50) - old
	}
	return result
}

func (effect necklaceEffect) safeGain() int {
	total := 0
	for _, delta := range effect {
		if delta < 0 {
			return -1
		}
		total += delta
	}
	return total
}

func (effect necklaceEffect) String() string {
	var parts []string
	for k, name := range []string{"体", "攻", "防", "敏"} {
		if effect[k] != 0 {
			parts = append(parts, fmt.Sprintf("%s%+d", name, effect[k]))
		}
	}
	if len(parts) == 0 {
		return "四项无变化"
	}
	return strings.Join(parts, "、")
}

func (w *World) mmStoneNext(e *entity, m *Pet) string {
	if m.Level >= 74 || m.Alloc == [4]int{50, 50, 50, 50} {
		return ""
	}
	best, gain, held := -1, -2, false
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		if it == nil || !(it.ID >= 19629 && it.ID <= 19632 || it.ID >= 19672 && it.ID <= 19687) {
			continue
		}
		held = true
		if d := w.itemDef(it); d == nil || d.UseFunc != "ITEM_useOtherEditBase" || d.Field == 1 || e.char.Trans == 0 && e.char.Level < d.Level {
			continue
		}
		if n := necklaceChange(m, it).safeGain(); n > gain {
			best, gain = slot, n
		}
	}
	if best >= 0 {
		it := e.inv[best]
		detail := fmt.Sprintf("背包的%s（#%d）%s。", w.itemDef(it).Name, it.ID, necklaceChange(m, it))
		if gain > 0 {
			return detail + fmt.Sprintf("可净增 %d 点且无减项，核对目标和属性后手动使用。", gain)
		}
		return detail + "没有可安全增加成长的选择，先保留并整理，携带时祖母不会再镶嵌。"
	}
	if held {
		return "请先核对灵项链使用条件，携带时祖母不会再镶嵌。"
	}
	if !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) {
		return "找祖母镶嵌须完成成人礼、新藏和祖母领宠任务。"
	}
	if w.hasItem(e, 19624) && !w.hasItem(e, 19625) && !w.hasItem(e, 19626) && !w.hasItem(e, 19627) && !w.hasItem(e, 19628) {
		return "在游戏知识库搜「MM满石」查看四种灵石的猎场。"
	}
	// The grandmother's earlier event branches can preempt both a
	// replacement necklace and a socket, even with the stone in the bag.
	if n := w.shinzoContactAt(2000, shinzoGrandmaContact); n != nil {
		_, block, _, _, ok := w.exSelect(e, n, 0)
		if ok {
			if item, _ := data.ArgField(block, "GetItem"); item == "19624" && !w.hasItem(e, 19624) {
				return "先找渔村祖母补任务项链 #19624。"
			}
			cost, _ := data.ArgField(block, "DelItem")
			if _, random := data.ArgField(block, "GetRandItem"); random {
				for _, s := range MarefiaStoneReferences() {
					if cost == strconv.Itoa(s.Item)+"*1" {
						return "留一个空位，到渔村 2000（49,47）找祖母，先镶嵌" + s.Name + "，结果随机。"
					}
				}
			}
		}
	}
	return "当前未确认祖母能补项链或镶嵌，先核对转宠任务进度和对话。"
}

// Keep the optional stone itinerary separate from the ordinary journey.
// A suggestion never uses a necklace, reserves a pet or purchases a ticket.
func (w *World) mmStoneHandoff(e *entity) (string, string) {
	if e.aiActor != nil || e.pets == nil || e.inv == nil {
		return "", ""
	}
	_, m, why := journeyPet(e)
	if why != "" || m == nil || m.Level < 65 || m.incubating() || w.groundMarefia(e) {
		return "", ""
	}
	info := mmStoneProgress(m)
	if m.Alloc == [4]int{50, 50, 50, 50} || m.Level >= 74 {
		return "", info
	}
	info += "建议在 70 级暂停练级。"
	if e.party != nil {
		return "", info + "请先离队，再核对灵石路线。"
	}
	if !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) || !w.hasItem(e, 19624) {
		return "", info + w.mmStoneNext(e, m)
	}
	for _, it := range e.inv[data.EquipSlots:] {
		if it == nil {
			continue
		}
		if it.ID >= 19625 && it.ID <= 19632 || it.ID >= 19672 && it.ID <= 19687 {
			if w.freeBagSlots(e) > 0 && w.mmPlayerStone(e) != 0 && (w.mmPlayerReturn(e) || e.floor == fishingVillage) {
				return w.mmJourneyChoice(e, true)
			}
			return "", info + w.mmStoneNext(e, m)
		}
	}
	if w.freeBagSlots(e) < 2 {
		return "", info + "先整理出两个背包空位。"
	}
	var best stoneHunt
	for _, f := range MarefiaStoneReferences() {
		h := mmHunts[f.Script]
		if m.Alloc[h.stat] >= 50 || !h.ready(w, e) {
			continue
		}
		if e.floor == h.Floor {
			return "", info + "已在猎场，手动遇敌找" + h.Carrier + "打" + h.Name + "。"
		}
		if e.floor == h.start && w.importedAssistRoutes[h.Script].script != nil {
			return h.Script, info + "从" + h.Gate.Village + "前往" + h.Name + "猎场。到站后手动遇敌，拿到灵石后刷新。"
		}
		if best.Item == 0 || m.Alloc[h.stat] < m.Alloc[best.stat] {
			best = h
		}
	}
	if best.Item == 0 {
		return "", info + "核对人物等级，风灵石路线要求人物 70 级，其他三条要求 65 级。"
	}
	return "", info + "建议补" + best.Stat + "，先到" + best.Gate.Village + "刷新" + best.Name + "路线。"
}
