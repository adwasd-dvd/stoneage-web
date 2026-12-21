package world

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// TravelFact identifies a fare by both item and destination. Public references
// are offline. Only an existing server quote can supply a current offer.
type TravelFact struct {
	Source      string `json:"source"`
	ItemID      int    `json:"itemId"`
	Destination int    `json:"destination"`
	Village     string `json:"village,omitempty"`
	LandingX    int    `json:"landingX"`
	LandingY    int    `json:"landingY"`
	Group       bool   `json:"group"`
	ShopFloor   int    `json:"shopFloor"`
	ShopX       int    `json:"shopX"`
	ShopY       int    `json:"shopY"`
	Seller      string `json:"seller,omitempty"`
	UnitGold    int    `json:"unitGold"`
}

func travelFact(id int, arg string, floor, x, y, gold int) *TravelFact {
	f := strings.Fields(arg)
	if len(f) != 4 || (f[0] != "0" && f[0] != "1") || id <= 0 || floor <= 0 || gold <= 0 {
		return nil
	}
	var at [3]int
	for i, v := range f[1:] {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return nil
		}
		at[i] = n
	}
	if at[0] == 0 {
		return nil
	}
	return &TravelFact{ItemID: id, Destination: at[0], LandingX: at[1], LandingY: at[2], Group: f[0] == "1", ShopFloor: floor, ShopX: x, ShopY: y, UnitGold: gold}
}

// TravelReferences lists reviewed counters. It cannot
// inspect a player, determine stock or grant permission to buy or fly.
func TravelReferences() []TravelFact {
	out := make([]TravelFact, 0, 4)
	for _, s := range []sotFeatherShop{sotShop(9, 1000), sotShop(12, 2000), sotShop(9, 1400), sotShop(9, 1302)} {
		if f := travelFact(s.item, s.argument, s.floor, s.x, s.y, sotReturnPrice); f != nil {
			f.Source, f.Village, f.Seller = "8801-reference", s.village, s.name
			out = append(out, *f)
		}
	}
	// From the fishing village the group ticket reaches the same tile as
	// the local single ticket. Availability and party checks stay in the engine.
	for _, f := range []*TravelFact{
		travelFact(13045, "1 5000 45 53", fishingVillage, 67, 62, 7500),
		travelFact(13065, "0 5000 45 53", 5001, 25, 12, 2000),
	} {
		f.Source, f.Village, f.Seller = "8801-reference", "福尔德", "巫女"
		out = append(out, *f)
	}
	return out
}

var travelAliases = strings.NewReplacer("福尔德村", "福尔德", "福村", "福尔德", "单体羽毛", "单人羽毛", "全体羽毛", "集体羽毛", "萨村", "萨姆吉尔", "渔村", "玛丽娜丝", "玛丽娜斯", "玛丽娜丝", "霍村", "霍特尔")

// Only an explicit cave + ticket question should bypass the campaign guide.
// A missing travel ticket is not evidence that the player has accepted the quest.
func caveTicketQuestion(q string) bool {
	q = strings.ReplaceAll(q, "碧清", "碧青")
	for _, prefix := range []string{"只差碧青", "碧青洞窟", "碧青", "四大精灵洞窟连做只差碧青"} {
		if rest, ok := strings.CutPrefix(q, prefix); ok {
			rest = strings.TrimLeft(rest, "，,、：:")
			switch rest {
			case "缺福尔德羽毛", "还缺福尔德羽毛", "缺福尔德羽毛怎么办", "福尔德羽毛", "福尔德羽毛在哪买", "福尔德羽毛哪里买", "缺福尔德羽毛在哪买", "缺福尔德羽毛哪里买":
				return true
			}
		}
	}
	return false
}

// A reference may describe the counters but must not quote an offline price
// to the planner. Only the live purchase path can offer a transaction.
func fordCounter(f TravelFact, kind string) string {
	where := "福尔德村内"
	if f.ShopFloor == fishingVillage {
		where = "渔村"
	}
	return fmt.Sprintf("%s%s（%d，%d,%d）卖%s羽毛 #%d", where, f.Seller, f.ShopFloor, f.ShopX, f.ShopY, kind, f.ItemID)
}

func fordCaveReference() string {
	var counters []string
	for _, f := range TravelReferences() {
		if f.Destination == 5000 {
			counters = append(counters, fordCounter(f, f.ticketKind()))
		}
	}
	return "福尔德羽毛任选其一，" + strings.Join(counters, "，") + "。以当前柜台为准。"
}

func (f TravelFact) ticketKind() string {
	if f.Group {
		return "集体"
	}
	return "单人"
}

func travelGuide(question string) (residentGuideExcerpt, bool) {
	q := strings.TrimRight(strings.Join(strings.Fields(question), ""), "？?。！!")
	if !strings.Contains(q, "羽毛") && !strings.HasPrefix(q, "#") {
		return residentGuideExcerpt{}, false
	}
	q = travelAliases.Replace(q)
	if caveTicketQuestion(q) {
		return residentGuideExcerpt{Title: "碧青洞窟 · 福尔德羽毛", Text: "接取需65级、完成成人礼及玄黄、琉璃、深红中任意一洞。单独行动，留两格，备奇喀喀羽毛和福尔德羽毛各一张。若飞去奇喀喀接任务，另备一张奇喀喀羽毛。" + fordCaveReference()}, true
	}
	for _, suffix := range []string{"在哪买", "哪里买", "多少钱"} {
		if strings.HasSuffix(q, "羽毛"+suffix) {
			q = strings.TrimSuffix(q, suffix)
			break
		}
	}
	var title string
	var lines []string
	var landing string
	for _, f := range TravelReferences() {
		kind := f.ticketKind()
		switch q {
		case "#" + strconv.Itoa(f.ItemID), f.Village + "羽毛", f.Village + kind + "羽毛":
			title = f.Village + kind + "羽毛"
			if len(lines) > 0 {
				title = f.Village + "羽毛"
			}
			if f.Destination == 5000 {
				landing = fmt.Sprintf("落点为%s（%d，%d,%d）。", f.Village, f.Destination, f.LandingX, f.LandingY)
				lines = append(lines, fmt.Sprintf("%s，参考价 %d 石币。", fordCounter(f, kind), f.UnitGold))
				continue
			}
			lines = append(lines, fmt.Sprintf("道具 #%d，%s（地图 %d，%d,%d）出售，参考单价 %d 石币。%s飞到%s（地图 %d，%d,%d）。", f.ItemID, f.Seller, f.ShopFloor, f.ShopX, f.ShopY, f.UnitGold, kind, f.Village, f.Destination, f.LandingX, f.LandingY))
		}
	}
	if len(lines) == 0 {
		return residentGuideExcerpt{}, false
	}
	text := strings.Join(lines, "") + landing
	return residentGuideExcerpt{Title: title, Text: text + "请以当前柜台和角色可用条件为准。"}, true
}

// Project only the already selected shop line, never the offline price or
// player inventory. The caller owns affordability, eligibility and consent.
func (line supplyLine) travelQuote() *TravelFact {
	d, n := line.good.def, line.shop
	if n == nil || !residentTravelFeather(d) || line.count <= 0 || line.good.fame > 0 {
		return nil
	}
	f := travelFact(d.ID, d.Argument, n.floor, n.x, n.y, line.good.price)
	if f == nil || !validAssistTicket(d, f.Destination) || line.item.Name != "feather:"+strconv.Itoa(f.Destination) {
		return nil
	}
	f.Source = "current-quote"
	return f
}

// Compile reviewed clauses from 玩家资料库 at load time. Other nearby lines
// include local single tickets, unrelated prices and even other destinations.
// No document text or forum prose is copied into a purchase instruction.
const (
	travelBudgetNote = "采购看当前柜台是否出售目标羽毛，并留足药钱。"
	travelWindowNote = "渔村巫女说「使用这根羽毛可以回到这里」时，先检查当前窗口和羽毛落点。"
)

type travelGuideIndex struct{ budget, window bool }

func (idx *travelGuideIndex) add(entries []residentGuideExcerpt) {
	for _, entry := range entries {
		if !entry.document || entry.legacy {
			continue
		}
		switch entry.Title {
		case "合成、采购和背包卡点":
			idx.budget = idx.budget || strings.Contains(entry.Text, travelBudgetNote)
		case "渔村交通和羽毛商店对话":
			idx.window = idx.window || strings.Contains(entry.Text, travelWindowNote)
		}
	}
}

// Returned alongside an existing native quote and its scoped practice
// evidence. An empty list means no applicable reviewed document was found.
type travelReferenceNotes struct {
	Sections []residentGuideExcerpt `json:"matchedGuideSections"`
}

func (w *World) travelReferenceFor(f *TravelFact) *travelReferenceNotes {
	if f == nil || f.Source != "current-quote" {
		return nil
	}
	notes := &travelReferenceNotes{Sections: []residentGuideExcerpt{}}
	if w.aiActors == nil || w.aiActors.brain == nil {
		return notes
	}
	idx := w.aiActors.brain.travelGuideIndex
	if idx.budget {
		notes.Sections = append(notes.Sections, residentGuideExcerpt{Title: "合成、采购和背包卡点", Text: travelBudgetNote})
	}
	if idx.window && f.ShopFloor == fishingVillage && f.ShopX == 67 && f.ShopY == 62 {
		notes.Sections = append(notes.Sections, residentGuideExcerpt{Title: "渔村交通和羽毛商店对话", Text: travelWindowNote})
	}
	return notes
}

// travelKnowledgeFor only describes a shop line selected by the caller.
// Keep personal receipts and forum claims tied to their original script step.
func (w *World) travelKnowledgeFor(e *entity, line supplyLine, need, have int) (*TravelFact, *travelReferenceNotes, featherHistory, forumFeatherEvidence) {
	quote := line.travelQuote()
	var history featherHistory
	if quote != nil && need == 1 && have == 0 {
		history = w.featherHistoryFor(e, line)
	}
	return quote, w.travelReferenceFor(quote), history, w.forumFeatherEvidence(e, quote, line, need, have)
}

// The cached pause text can include a price warning. Only live help
// previews can revalidate a positive peer report at confirmation.
func (w *World) nativeTravelKnowledge(f *assistHelpFacts, e *entity, line supplyLine, need, have int) bool {
	var forum forumFeatherEvidence
	f.TravelQuote, f.Reference, f.featherHistory, forum = w.travelKnowledgeFor(e, line, need, have)
	f.ForumFareWarning = forum.warning
	return forum.useNote(f.featherHistory) != ""
}

func (forum forumFeatherEvidence) useNote(history featherHistory) string {
	if !forum.sharedUse || history.FeatherPriceConflict != "" || history.FeatherNeedsRecheck != "" {
		return ""
	}
	return forumFeatherUseNote
}

type forumFeatherEvidence struct {
	warning   string
	sharedUse bool
}

// Cross-script evidence is limited to consumption, not arrival, quest
// success, attribution or purchase authority. Conflicts win in either order.
func (w *World) forumFeatherEvidence(e *entity, q *TravelFact, line supplyLine, need, have int) forumFeatherEvidence {
	if q == nil || need != 1 || have != 0 || line.count != 1 || e.floor != q.ShopFloor || !w.residentSupplySharingEnabled() {
		return forumFeatherEvidence{}
	}
	now := w.now()
	var shared, disputed bool
	for _, post := range w.aiActors.bbs.posts {
		if post.Board != residentExperienceBoard || post.Experience == nil {
			continue
		}
		age := now.Sub(time.Unix(post.Created, 0))
		x := post.Experience
		k := x.Key
		if age < 0 || age >= residentBBSFresh || x.MinCost < 0 || x.MaxCost < x.MinCost || x.MaxCost > residentSupplyExperienceBudget ||
			k.Version != residentSupplyExperienceVersion || k.Floor != e.floor || k.ShopFloor != q.ShopFloor || k.LevelBand != (e.char.Level-1)/5 || k.Item != q.ItemID || k.Count != 1 {
			continue
		}
		source := w.aiActors.scripts[k.Program]
		if source == nil || source.ID != k.Program || source.Unavailable != "" || k.Step < 1 || k.Step > len(source.Code) {
			continue
		}
		op := source.Code[k.Step-1]
		if scriptArg(op, 0) != "useitem" || scriptArg(op, 1) != line.item.Name || residentSupplyRevision(source) != k.Revision {
			continue
		}
		if post.supplyPriceDiffers(q.UnitGold) {
			return forumFeatherEvidence{warning: "论坛有本地图同款羽毛的不同实付记录，请以当前柜台报价为准"}
		}
		if post.Failed > 0 {
			disputed = true
		}
		if post.ID <= 0 || !x.Reliable || post.Succeeded < 2 || post.Failed != 0 {
			continue
		}
		good := 0
		for witness, result := range w.aiActors.bbs.experienceWitnesses[post.ID] {
			// The reader cannot serve as an independent peer.
			if witness != "" && (e.aiActor == nil || witness != e.aiActor.key) && result == ResidentBBSResultGood {
				good++
			}
		}
		shared = shared || good >= 2
	}
	return forumFeatherEvidence{sharedUse: shared && !disputed}
}

func (post *ResidentBBSPost) supplyPriceDiffers(quote int) bool {
	return post.Succeeded > 0 && (post.Experience.MinCost != quote || post.Experience.MaxCost != quote)
}
