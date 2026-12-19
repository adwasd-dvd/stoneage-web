package world

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/petfusion"
)

// AI residents use pet fusion (#584, PR 4/4) through the same world functions
// players use: the fusion NPC's windows, the nutrient shop and the nutrient
// item on the egg. The chain is written as #571 script contracts, one per
// segment. Before each segment the resident checks the contract; what has a
// remedy is prepared (buy or catch a parent, walk to the nutrient shop), and
// a shortfall without one is kept in the history while the resident goes back
// to other work. Waiting for the next feed is never a reason to stand still.
//
// The whole chain needs rules.petFusion and rules.residentPetFusion; both are
// off by default. A resident has at most one egg at a time.

const (
	residentFusionShopFloor  = 1310 // 营养剂名人的家
	residentFusionTownFloor  = 1300 // 霍特尔村
	residentFusionAlchemy    = 1997 // 融合宠研究中心（磨药师）
	residentFusionMinLevel   = 20   // the shop trip crosses the open field
	residentFusionBudget     = 10   // nutrients the resident must afford before it starts an egg
	residentFusionStartStock = 2    // nutrients carried before going to the fusion NPC
	residentFusionCarry      = 10   // nutrients bought on one trip at most
	residentFusionKeepFree   = 2    // bag slots left free after buying nutrients
	residentFusionRetry      = 30 * time.Minute
	// residentFusionWalkRetries is how many blocked walks in a row a fusion
	// segment tolerates before it records the shortfall and pauses.
	residentFusionWalkRetries = 3
	residentFusionWaypoint    = 8 // field route waypoint spacing: the walker searches short legs within 8 tiles of their ends
	// residentFusionNutrientName matches every nutrient (all of them are
	// "…的<颜色>药<粉丸汤丹散酒露>" and use ITEM_useFusionEditBase).
	residentFusionNutrientName = "*的?药?"
)

func residentFusionContract(req activities.ContractRequires, consumes activities.ContractConsumes, produces activities.ContractProduces) *activities.ScriptContract {
	return &activities.ScriptContract{Status: activities.ContractPending, Evidence: "按 #584 的原版规则与本服数据推断",
		Requires: req, Consumes: consumes, Produces: produces}
}

var (
	residentFusionParentsScript = activities.Script{
		ID: "native-fusion-parents", Title: "融合 · 备齐父母宠物", Category: activities.SegmentCategory,
		Purpose: "从闲置宠物里挑主宠和副宠；不够时向附近居民买，或去抓 1 级宠物。",
		Code:    [][]string{{"pet_fusion", "parents"}},
		Contract: residentFusionContract(activities.ContractRequires{FreePetSlots: 1}, activities.ContractConsumes{Minutes: 10},
			activities.ContractProduces{Pets: []string{"可融合的闲置宠物 ×2"}}),
	}
	residentFusionNutrientScript = activities.Script{
		ID: "native-fusion-nutrients", Title: "融合 · 买 1–3 级营养剂", Category: activities.SegmentCategory,
		Purpose: "从村子走到霍特尔村的营养剂名人的家，买三级营养剂，再返回记录点。",
		Floor:   residentFusionShopFloor, Anchor: activities.Point{16, 17},
		Code: [][]string{{"pet_fusion", "nutrients"}},
		Contract: residentFusionContract(activities.ContractRequires{CharLevel: residentFusionMinLevel, Gold: 2000, FreeBag: 1 + residentFusionKeepFree},
			activities.ContractConsumes{Minutes: 25, Gold: 2000},
			activities.ContractProduces{Items: []activities.ContractItem{{Name: residentFusionNutrientName}}}),
	}
	residentFusionBoneScript = activities.Script{
		ID: "native-fusion-bone", Title: "融合 · 龙骨粉末与 4–5 级营养剂", Category: activities.SegmentCategory,
		Purpose: "加加村猎人给龙骨、法师磨成龙骨粉末，再到融合宠研究中心请磨药师做高级营养剂。",
		Floor:   residentFusionAlchemy, Anchor: activities.Point{18, 26},
		Code: [][]string{{"pet_fusion", "bone"}},
		Contract: residentFusionContract(activities.ContractRequires{Gold: 1000,
			Items: []activities.ContractItem{{ID: 1586, Name: "龙骨粉末"}, {ID: 1580, Name: "新月芽"}}},
			activities.ContractConsumes{Minutes: 30, Gold: 1000, Items: []activities.ContractItem{{ID: 1586, Name: "龙骨粉末"}, {ID: 1580, Name: "新月芽"}}},
			activities.ContractProduces{Items: []activities.ContractItem{{ID: 1560, Name: "力量的黑药汤"}}}),
	}
	residentFusionExchangeScript = activities.Script{
		ID: "native-fusion-exchange", Title: "融合 · 找助手换宠物蛋", Category: activities.SegmentCategory,
		Purpose: "到玛丽娜丝渔村、卡鲁它那村或伊甸园的融合助手，选主宠与副宠，换到宠物蛋。",
		Floor:   fishingVillage, Anchor: activities.Point{85, 86},
		Entries: []activities.ScriptEntry{{Floor: fishingVillage, Anchor: activities.Point{85, 86}},
			{Floor: 4000, Anchor: activities.Point{67, 72}}, {Floor: 7000, Anchor: activities.Point{78, 119}}},
		Code: [][]string{{"pet_fusion", "exchange"}},
		Contract: residentFusionContract(activities.ContractRequires{
			Items: []activities.ContractItem{{Name: residentFusionNutrientName, Count: residentFusionStartStock}}},
			activities.ContractConsumes{Minutes: 5},
			activities.ContractProduces{Pets: []string{"宠物蛋"}}),
	}
	residentFusionFeedScript = activities.Script{
		ID: "native-fusion-feed", Title: "融合 · 每小时喂一次营养剂", Category: activities.SegmentCategory,
		Purpose: "在线时每满一小时喂一次，喂满 40 次孵化；超过 2.5 小时没喂品质会变差。",
		Code:    [][]string{{"pet_fusion", "feed"}},
		Contract: residentFusionContract(activities.ContractRequires{
			Items: []activities.ContractItem{{Name: residentFusionNutrientName}}},
			activities.ContractConsumes{Minutes: 60, Items: []activities.ContractItem{{Name: residentFusionNutrientName}}},
			activities.ContractProduces{Pets: []string{"融合宠（第 40 次喂完）"}}),
	}
	residentFusionTravelScript = activities.Script{
		ID: "native-fusion-travel", Title: "融合 · 用羽毛前往融合村", Category: activities.SegmentCategory,
		Purpose: "记录点所在的村子没有融合助手时，在本村买前往融合村的羽毛（每个村子都卖），用羽毛过去，换完蛋回记录点。",
		Code:    [][]string{{"pet_fusion", "travel"}},
		Contract: residentFusionContract(activities.ContractRequires{
			Items: []activities.ContractItem{{Name: "feather:" + strconv.Itoa(fishingVillage), Count: 1}}},
			activities.ContractConsumes{Minutes: 5, Items: []activities.ContractItem{{Name: "feather:" + strconv.Itoa(fishingVillage), Count: 1}}},
			activities.ContractProduces{At: &activities.ContractPlace{Floor: fishingVillage}}),
	}
	residentFusionSegments = []*activities.Script{&residentFusionParentsScript, &residentFusionNutrientScript,
		&residentFusionExchangeScript, &residentFusionFeedScript}
	// residentFusionScript is the whole chain. Its contract is combined from
	// the segments; the higher-tier nutrient segment is an optional upgrade.
	residentFusionScript = activities.Script{
		ID: "native-pet-fusion", Title: "宠物融合", Category: "养宠",
		Purpose:  "挑父母宠物 → 买营养剂 → 融合助手换蛋（本村没有就用羽毛去融合村，长期养宠的可把记录点改过去） → 在线每小时喂一次、共 40 次 → 孵化，自用或试养后出售。",
		Code:     [][]string{{"pet_fusion"}},
		Segments: []string{"native-fusion-parents", "native-fusion-nutrients", "native-fusion-exchange", "native-fusion-feed"},
		Contract: activities.CombineContracts([]*activities.ScriptContract{residentFusionParentsScript.Contract,
			residentFusionNutrientScript.Contract, residentFusionExchangeScript.Contract, residentFusionFeedScript.Contract}),
	}
)

// residentFusionPlan is a resident's commitment to make an egg. The egg
// itself lives in the pet bag; this only remembers the decision and why the
// last attempt stopped.
type residentFusionPlan struct {
	Since   time.Time `json:"since,omitzero"`
	Reason  string    `json:"reason,omitempty"`
	RetryAt time.Time `json:"retryAt,omitzero"`
	Blocked string    `json:"blocked,omitempty"`
	// RecordChecked: the record-point segment was weighed for this egg.
	RecordChecked bool `json:"recordChecked,omitempty"`
}

func (p residentFusionPlan) saved(now time.Time) *residentFusionPlan {
	if p.Since.IsZero() && !now.Before(p.RetryAt) {
		return nil
	}
	return &p
}

// residentFusionTrip is a nutrient shop trip in progress.
type residentFusionTrip struct {
	want      int
	floor     int
	waypoints []aiWaypoint
	step      int
}

// ResidentFusionMetrics are the aggregate fusion counts for research
// reporting. Nothing here names a resident.
type ResidentFusionMetrics struct {
	Started         int            `json:"started"`
	EggsStarted     int            `json:"eggs_started"`
	Feeds           int            `json:"feeds"`
	Penalties       int            `json:"penalties"`
	Hatched         int            `json:"hatched"`
	Sold            int            `json:"sold"`
	NutrientsBought int            `json:"nutrients_bought"`
	ParentsBought   int            `json:"parents_bought"`
	Skips           map[string]int `json:"skips,omitempty"`
}

type residentFusionStatus struct {
	Stage     string `json:"stage"`
	FeedsLeft int    `json:"feedsLeft,omitempty"`
	Nutrients int    `json:"nutrients"`
	FeedIn    int    `json:"feedInSeconds,omitempty"`
	Blocked   string `json:"blocked,omitempty"`
}

type residentFusionEvent int

const (
	fusionEventEgg residentFusionEvent = iota
	fusionEventFeed
	fusionEventPenalty
	fusionEventHatch
	fusionEventSold
)

// residentFusionOn: both flags, and residents that run their own plans.
func (w *World) residentFusionOn() bool {
	return w.Rules.PetFusion && w.Rules.ResidentPetFusion && w.aiActors != nil && w.aiActors.adaptiveTraining
}

func residentFusionResident(e *entity) bool {
	return e != nil && e.aiActor != nil && e.aiActor.resident != nil
}

// noteResidentFusionEvent counts a fusion event of a resident. The world
// functions call it, so a resident's count follows the same rules as players.
func (w *World) noteResidentFusionEvent(e *entity, ev residentFusionEvent) {
	if !residentFusionResident(e) || w.aiActors == nil {
		return
	}
	m := &w.aiActors.fusion
	switch ev {
	case fusionEventEgg:
		m.EggsStarted++
	case fusionEventFeed:
		m.Feeds++
	case fusionEventPenalty:
		m.Penalties++
		w.recordAIProfile(e.aiActor, "宠物融合", "宠物蛋超过 2.5 小时没喂，品质变差（成长各 −6）")
	case fusionEventHatch:
		m.Hatched++
	case fusionEventSold:
		m.Sold++
	}
}

func (m ResidentFusionMetrics) snapshot() ResidentFusionMetrics {
	m.Skips = maps.Clone(m.Skips)
	return m
}

// residentFusionEgg is the bag slot of the resident's incubating egg, or -1.
func residentFusionEgg(e *entity) int {
	for i, p := range e.pets.Pets {
		if p.incubating() && !p.Away {
			return i
		}
	}
	return -1
}

// residentHasFusionEgg includes an egg left at the pet shop: one egg at a time.
func residentHasFusionEgg(e *entity) bool {
	return slices.ContainsFunc(e.pets.Pets[:], (*Pet).incubating) || slices.ContainsFunc(e.pets.Pool, (*Pet).incubating)
}

func residentFusionNutrient(def *data.ItemDef) bool {
	return def != nil && def.UseFunc == "ITEM_useFusionEditBase" && !strings.HasPrefix(strings.TrimSpace(def.Argument), "消")
}

func residentFusionNutrientPower(def *data.ItemDef) int {
	return def.Mods[data.ModHP][0] + def.Mods[data.ModAtk][0] + def.Mods[data.ModDef][0] + def.Mods[data.ModQuick][0]
}

// residentFusionNutrients counts the nutrients in the bag and the strongest one.
func (w *World) residentFusionNutrients(e *entity) (count, best int) {
	best = -1
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		def := w.itemDef(e.inv[slot])
		if !residentFusionNutrient(def) {
			continue
		}
		count += e.inv[slot].count()
		if best < 0 || residentFusionNutrientPower(def) > residentFusionNutrientPower(w.itemDef(e.inv[best])) {
			best = slot
		}
	}
	return count, best
}

// feedResidentEgg feeds the egg as soon as it can be fed: the priority
// interrupt that keeps the 2.5-hour penalty away. It uses the item exactly as
// a player does, wherever the resident is, unless it is fighting or trading.
func (w *World) feedResidentEgg(e *entity) bool {
	if !w.residentFusionOn() || e.busy() {
		return false
	}
	slot := residentFusionEgg(e)
	if slot < 0 {
		return false
	}
	egg := e.pets.Pets[slot]
	if petfusion.FeedWait(egg.Egg.Last, w.now().Unix()) > 0 {
		return false
	}
	_, item := w.residentFusionNutrients(e)
	if item < 0 {
		return false
	}
	name, feeds := w.itemDef(e.inv[item]).Name, egg.Egg.Feeds
	w.itemUse(e, item, slot+1)
	pet := e.pets.Pets[slot]
	switch {
	case pet != egg || pet.Egg == nil:
		w.recordAIProfile(e.aiActor, "宠物融合", fmt.Sprintf("喂满 40 次，宠物蛋孵化成〈%s〉（成长 %v）。先试养比较，再决定自用或出售",
			pet.displayName(), pet.Alloc))
		e.aiActor.resident.fusion = residentFusionPlan{}
		if w.residentBattlePetAvailable(e, slot) && w.petAt(e, e.pets.Battle) == nil {
			e.pets.Battle = slot
			w.petsChanged(e)
		}
	case pet.Egg.Feeds < feeds:
		if left := pet.Egg.Feeds; left%10 == 0 || left <= 3 {
			w.recordAIProfile(e.aiActor, "宠物融合", fmt.Sprintf("给宠物蛋喂了%s，还要喂 %d 次", name, left))
		}
	default:
		return false // refused; the world said why
	}
	e.aiActor.goal = "喂宠物蛋"
	w.saveAIActor(e)
	return true
}

// residentFusionSpare: a pet the resident can give to the fusion NPC
// without losing its battle pet, mount or anything it protects from sale.
func (w *World) residentFusionSpare(e *entity, slot int) bool {
	r := e.aiActor.resident
	p := e.pets.Pets[slot]
	if p == nil || w.residentPetSaleProtected(e, slot) || p.Rare > 0 || p == r.practicePet || p == r.abuPracticePet {
		return false
	}
	return petfusion.Refuse(w.fusionParent(e, slot)) == ""
}

func (w *World) residentFusionSpares(e *entity) []int {
	var spares []int
	for slot := range e.pets.Pets {
		if w.residentFusionSpare(e, slot) {
			spares = append(spares, slot)
		}
	}
	return spares
}

func growthSum(a [4]int) int { return a[0] + a[1] + a[2] + a[3] }

// residentFusionChoice picks main, sub 1 and an optional sub 2 among the
// spare pets: the egg with the largest growth (petfusion.Growth). The second
// sub is added only when it does not lower the egg's growth.
func (w *World) residentFusionChoice(e *entity, spares []int) (petfusion.Plan, []int, bool) {
	var best petfusion.Plan
	var slots []int
	for _, m := range spares {
		for _, s := range spares {
			if s == m {
				continue
			}
			plan, msg := petfusion.Prepare(w.fusionParent(e, m), []petfusion.Parent{w.fusionParent(e, s)})
			if msg != "" || w.game.Battle.Temps[plan.Result] == nil || w.fusionEnemy(plan.Result) == nil {
				continue
			}
			if slots == nil || growthSum(plan.Work) > growthSum(best.Work) {
				best, slots = plan, []int{m, s}
			}
		}
	}
	if slots == nil {
		return best, nil, false
	}
	for _, s := range spares {
		if slices.Contains(slots, s) {
			continue
		}
		plan, msg := petfusion.Prepare(w.fusionParent(e, slots[0]), []petfusion.Parent{w.fusionParent(e, slots[1]), w.fusionParent(e, s)})
		if msg == "" && plan.Result == best.Result && growthSum(plan.Work) > growthSum(best.Work) {
			best, slots = plan, []int{slots[0], slots[1], s}
			break
		}
	}
	return best, slots, true
}

// residentFusionShop is the nutrient shop NPC and the strongest nutrient it sells.
func (w *World) residentFusionShop() (*entity, shopGood, bool) {
	for _, n := range w.floors[residentFusionShopFloor] {
		if n.npc == nil || n.hidden() || !ordinaryAIShop(n) {
			continue
		}
		var best shopGood
		found := false
		for _, g := range w.npcShopGoods(n) {
			if g.price < 0 || !residentFusionNutrient(g.def) {
				continue
			}
			if !found || residentFusionNutrientPower(g.def) > residentFusionNutrientPower(best.def) ||
				residentFusionNutrientPower(g.def) == residentFusionNutrientPower(best.def) && g.price < best.price {
				best, found = g, true
			}
		}
		if found {
			return n, best, true
		}
	}
	return nil, shopGood{}, false
}

// residentFusionNPC is a visible fusion NPC on the floor.
func (w *World) residentFusionNPC(floor int) *entity {
	for _, n := range w.floors[floor] {
		if n.npc != nil && n.npc.Function == "PetFusion" && !n.hidden() {
			return n
		}
	}
	return nil
}

// residentFusionNPCReachable: a fusion NPC on this map, in the resident's
// own village (the record point leads back there), or in a fusion village
// it can reach with a feather (the travel segment's remedy).
func (w *World) residentFusionNPCReachable(e *entity) bool {
	if w.residentFusionNPC(e.floor) != nil || w.residentFusionNPC(e.aiActor.resident.circuit.villageFloor) != nil {
		return true
	}
	village, _, _ := w.residentFusionFeather(e)
	return village != 0
}

// residentFusionVillages are the villages with a fusion NPC (#587).
var residentFusionVillages = []int{fishingVillage, 4000, 7000}

// residentFusionFeather is the fusion village a resident from a village
// without one goes to: a feather to it already in the bag, or else the
// cheapest one its own village's shops sell (every village sells feathers
// to the others, and one back to itself).
func (w *World) residentFusionFeather(e *entity) (village, slot int, offer residentSupplyPurchase) {
	if w.automaticWarpBlocked(e) {
		return 0, -1, residentSupplyPurchase{}
	}
	c := e.aiActor.resident.circuit
	for _, v := range residentFusionVillages {
		if w.residentFusionNPC(v) == nil {
			continue
		}
		wanted := "feather:" + strconv.Itoa(v)
		if s, item := w.residentScriptNamedItem(e, wanted); item != nil {
			return v, s, residentSupplyPurchase{}
		}
		o := w.residentFeatherOffer(e, c.villageFloor, wanted, w.residentDiscretionaryGold(e))
		if o.shop != nil && (offer.shop == nil || o.good.price < offer.good.price) {
			village, offer = v, o
		}
	}
	return village, 0, offer
}

// stepResidentFusionTravel is the travel segment: its contract needs a
// feather to the fusion village; the remedy buys one in the resident's own
// village, then the resident uses it like a player.
func (w *World) stepResidentFusionTravel(e *entity) bool {
	r := e.aiActor.resident
	c := r.circuit
	village, slot, offer := w.residentFusionFeather(e)
	if village == 0 {
		w.blockResidentFusion(e, &residentFusionTravelScript, scriptShortfall{Kind: shortfallItem, Reason: assistReasonBudget,
			Item: activities.ContractItem{Name: "feather:" + strconv.Itoa(fishingVillage), Count: 1}, Need: 1,
			Detail: "本村没有融合助手，也买不到（或买不起）前往融合村的羽毛"})
		return false
	}
	req := residentFusionTravelScript.Requirements()
	req.Items = []activities.ContractItem{{Name: "feather:" + strconv.Itoa(village), Count: 1}}
	for _, s := range w.contractShortfalls(e, req) {
		if s.Kind != shortfallItem || offer.shop == nil {
			w.blockResidentFusion(e, &residentFusionTravelScript, s)
			return false
		}
		// Remedy: buy the feather at the village shop.
		e.aiActor.goal = "融合 · 买前往融合村的羽毛"
		switch e.floor {
		case c.villageFloor:
			counter := residentCounter(offer.shop)
			if !counter.reached(e.x, e.y) {
				return w.walkResidentFusion(e, counter, &residentFusionTravelScript, offer.shop.name+"的柜台")
			}
			w.face(e, offer.shop)
			if w.shopBuyUnits(e, offer.shop, offer.good, 1, offer.good.price, true) {
				w.itemsChanged(e)
				w.recordAIProfile(e.aiActor, "宠物融合", fmt.Sprintf("本村没有融合助手，在%s花 %d 石币买了%s", offer.shop.name, offer.good.price, offer.good.def.Name))
				w.saveAIActor(e)
				return true
			}
			w.blockResidentFusion(e, &residentFusionTravelScript, scriptShortfall{Kind: shortfallGold, Reason: assistReasonBudget,
				Detail: fmt.Sprintf("买不了%s（%d 石币）", offer.good.def.Name, offer.good.price)})
			return false
		case c.homeFloor:
			return w.walkResidentFusion(e, c.leaveHome[r.doorOffset], &residentFusionTravelScript, "家门口")
		}
		if !noWarpFloors[e.floor] && w.returnHome(e) {
			w.recordResidentTravel(e, "去买融合村的羽毛，先返回记录点")
			return true
		}
		w.blockResidentFusion(e, &residentFusionTravelScript, scriptShortfall{Kind: shortfallStart, Reason: assistReasonPath,
			Detail: "当前位置回不了村，买不到羽毛"})
		return false
	}
	def := w.itemDef(e.inv[slot])
	from := e.floor
	if !noWarpFloors[e.floor] {
		w.useWarp(e, slot, def)
	}
	if e.floor == from {
		w.blockResidentFusion(e, &residentFusionTravelScript, scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable,
			Detail: def.Name + "在这里用不了"})
		return false
	}
	r.path = nil
	e.aiActor.goal = "融合 · 前往融合村"
	w.recordResidentTravel(e, "本村没有融合助手，用"+def.Name+"前往融合村")
	w.saveAIActor(e)
	return true
}

// residentFusionWantsRecord: a resident that keeps raising pets considers
// moving its record point to the fusion village it came to (the generic
// 切换记录点 step decides whether it can).
func (w *World) residentFusionWantsRecord(e *entity) bool {
	r := e.aiActor.resident
	return e.floor != r.circuit.villageFloor && r.disposition.Style == "养宠" && !r.fusion.RecordChecked
}

// stepResidentFusionRecord runs the 切换记录点 remedy for fusion. A
// shortfall is recorded and the resident keeps its record point and uses
// feathers.
func (w *World) stepResidentFusionRecord(e *entity) bool {
	r := e.aiActor.resident
	acting, done, s := w.stepResidentRecordPoint(e, e.floor, "要长期养融合宠，搬到有融合助手的村子")
	if s != nil {
		s.Detail += "，先保留原来的记录点，用羽毛往返"
		w.noteResidentScriptSkip(e, &residentRecordPointScript, s)
	}
	if done || s != nil {
		r.fusion.RecordChecked = true
	}
	return acting
}

// residentFusionOpportunity is the "pet" goal's fusion option: a way to get a
// pet, chosen when the resident has spare pets or wants a better one, and
// weighed by its play style and personality.
func (w *World) residentFusionOpportunity(e *entity, state residentDecisionState) (float64, string) {
	r, now := e.aiActor.resident, w.now()
	if !w.residentFusionOn() || w.game.Battle == nil || !r.fusion.Since.IsZero() || now.Before(r.fusion.RetryAt) ||
		residentHasFusionEgg(e) || e.char.Level < residentFusionMinLevel || !w.residentFusionNPCReachable(e) {
		return 0, ""
	}
	_, good, ok := w.residentFusionShop()
	if !ok || w.residentDiscretionaryGold(e) < good.price*residentFusionBudget {
		return 0, ""
	}
	spares := w.residentFusionSpares(e)
	plan, _, planned := w.residentFusionChoice(e, spares)
	need := 0
	if !planned {
		need = max(1, 2-len(spares))
		if e.pets.freeCount() < need {
			return 0, ""
		}
	}
	value := 1.0
	var why []string
	if planned {
		why = append(why, fmt.Sprintf("闲置的%s与%s可以融合", e.pets.Pets[plan.Main.Slot].displayName(), e.pets.Pets[plan.Subs[0].Slot].displayName()))
		value += .5
		if battle := w.petAt(e, e.pets.Battle); battle == nil || growthSum(plan.Work) > growthSum(battle.Alloc) {
			value += 1.2
			why = append(why, fmt.Sprintf("预计蛋的成长 %d，高于目前战宠", growthSum(plan.Work)))
		}
	} else {
		value -= .4 * float64(need)
		why = append(why, fmt.Sprintf("还缺 %d 只可融合的宠物，先买或抓", need))
	}
	switch r.disposition.Style {
	case "养宠":
		value += 1.2
		why = append(why, "喜欢养宠")
	case "经商":
		value += .6
		why = append(why, "孵出来的宠物试养后也能卖")
	}
	if mbti := r.disposition.Personality.MBTI; len(mbti) == 4 && mbti[1] == 'N' {
		value += .3
	}
	if r.disposition.Risk >= 3 {
		value += .2
	}
	return value, "宠物融合 · " + strings.Join(why, "，") + fmt.Sprintf(" · 营养剂每份 %d 石币，要喂 40 次", good.price)
}

// startResidentFusion commits to making an egg and takes the first step.
func (w *World) startResidentFusion(e *entity, reason string) bool {
	r := e.aiActor.resident
	if !w.residentFusionOn() || residentHasFusionEgg(e) || w.now().Before(r.fusion.RetryAt) {
		return false
	}
	if r.fusion.Since.IsZero() {
		r.fusion = residentFusionPlan{Since: w.now(), Reason: reason}
		w.aiActors.fusion.Started++
		w.recordAIProfile(e.aiActor, "宠物融合", "开始融合 · "+reason+" · 链路："+residentFusionScript.Purpose)
		w.saveAIActor(e)
	}
	return w.stepResidentFusion(e)
}

// blockResidentFusion records a shortfall without a remedy and frees the
// resident for other work. Without an egg the plan is dropped; with one, the
// resident keeps the egg and looks again after the retry delay.
func (w *World) blockResidentFusion(e *entity, segment *activities.Script, s scriptShortfall) {
	r := e.aiActor.resident
	w.noteResidentScriptSkip(e, segment, &s)
	if w.aiActors.fusion.Skips == nil {
		w.aiActors.fusion.Skips = make(map[string]int)
	}
	w.aiActors.fusion.Skips[segment.ID+":"+string(s.Kind)]++
	r.fusion.RetryAt, r.fusion.Blocked = w.now().Add(residentFusionRetry), segment.Title+" · "+s.Detail
	if residentFusionEgg(e) < 0 {
		r.fusion.Since, r.fusion.Reason = time.Time{}, ""
	}
	r.fusionTrip = nil
	if e.aiActor.goal != "" && strings.HasPrefix(e.aiActor.goal, "融合") {
		e.aiActor.goal = ""
	}
	w.saveAIActor(e)
}

// stepResidentFusion carries out the next segment that needs the resident.
// It returns false whenever nothing needs doing now, so the resident goes on
// with its other plans.
func (w *World) stepResidentFusion(e *entity) bool {
	r := e.aiActor.resident
	if !w.residentFusionOn() || e.busy() || e.party != nil || e.aiActor.owner != nil || r.script != nil || residentHasFreight(e) {
		return false
	}
	egg := residentFusionEgg(e)
	if egg < 0 && r.fusion.Since.IsZero() {
		r.fusionTrip = nil
		return false
	}
	if r.fusionTrip != nil {
		return w.stepResidentFusionTrip(e)
	}
	if r.returning || r.nativeRouteID != "" || r.trainingRoute != nil || w.now().Before(r.fusion.RetryAt) {
		return false
	}
	stock, _ := w.residentFusionNutrients(e)
	if egg >= 0 {
		// Feeding is the interrupt in feedResidentEgg; here the resident
		// only keeps nutrients in stock for the feeds still to come.
		left := e.pets.Pets[egg].Egg.Feeds
		if len(w.contractShortfalls(e, residentFusionFeedScript.Requirements())) == 0 && stock >= min(2, left) {
			return false
		}
		return w.startResidentFusionTrip(e, left)
	}
	if r.fusion.Since.IsZero() {
		return false
	}
	spares := w.residentFusionSpares(e)
	plan, slots, ok := w.residentFusionChoice(e, spares)
	if !ok {
		return w.residentFusionParentRemedy(e, max(1, 2-len(spares)))
	}
	for _, s := range w.contractShortfalls(e, residentFusionExchangeScript.Requirements()) {
		if s.Kind == shortfallItem {
			// Food first: an egg should not wait for its first meal.
			return w.startResidentFusionTrip(e, petfusion.FeedTimes)
		}
		w.blockResidentFusion(e, &residentFusionExchangeScript, s)
		return false
	}
	return w.stepResidentFusionExchange(e, plan, slots)
}

// residentFusionTemplateFusable: a pet of this name can be a parent.
func (w *World) residentFusionTemplateFusable(name string) bool {
	for _, t := range w.game.Battle.Temps {
		if t != nil && t.Name == name && t.FusionCode >= 0 && t.FusionCode < 29 {
			return true
		}
	}
	return false
}

// residentFusionSeller: a resident on this map selling a pet that can be a
// parent, within the budget left after the nutrients.
func (w *World) residentFusionSeller(e *entity) (*entity, *residentPetOffer) {
	_, good, ok := w.residentFusionShop()
	if !ok {
		return nil, nil
	}
	budget := w.residentDiscretionaryGold(e) - good.price*residentFusionBudget
	var seller *entity
	var offer *residentPetOffer
	for _, other := range w.floors[e.floor] {
		if other == e || !residentFusionResident(other) || other.hidden() || other.busy() || other.party != nil ||
			other.fs&fsTrade == 0 || other.aiActor.resident.script != nil || other.aiActor.resident.returning ||
			!aiTradePartners(e, other) {
			continue
		}
		o := w.residentPetMarketOffer(other)
		if o == nil || o.price > budget || petfusion.Refuse(w.fusionParent(other, o.slot)) != "" || petfusion.Element(o.pet.Attr) < 0 {
			continue
		}
		if offer == nil || o.price < offer.price {
			seller, offer = other, o
		}
	}
	return seller, offer
}

// residentFusionParentRemedy buys a spare pet from a nearby resident through
// the ordinary pet trade, or catches a level-1 pet with the capture script.
func (w *World) residentFusionParentRemedy(e *entity, need int) bool {
	short := scriptShortfall{Kind: shortfallPet, Reason: assistReasonPetRequired, Have: 2 - need, Need: 2,
		Detail: fmt.Sprintf("可融合的闲置宠物 %d 只，需要 2 只", 2-need)}
	if e.pets.freeCount() < 1 {
		short.Detail += "，宠物栏没有空位可以补"
		w.blockResidentFusion(e, &residentFusionParentsScript, short)
		return false
	}
	if seller, offer := w.residentFusionSeller(e); seller != nil {
		if chebyshev(e, seller) > 1 {
			e.aiActor.goal = "融合 · 去向" + seller.name + "买宠物"
			return w.walkResidentFusion(e, aiWaypoint{x: seller.x, y: seller.y, radius: 1}, &residentFusionParentsScript, seller.name+"身边")
		}
		name, price := offer.pet.displayName(), offer.price
		if w.tradeResidentPetOffer(e, seller, offer) {
			w.aiActors.fusion.ParentsBought++
			w.recordAIProfile(e.aiActor, "宠物融合", fmt.Sprintf("向%s买下%s（%d 石币）当融合的父母", seller.name, name, price))
			w.saveAIActor(e)
			return true
		}
	}
	if w.residentCaptureScriptReady(e) {
		if _, name := w.residentBabyHuntOffer(e, 1); name != "" && w.residentFusionTemplateFusable(name) && w.startResidentCaptureScript(e) {
			w.recordAIProfile(e.aiActor, "宠物融合", "还缺父母宠物，去抓 Lv.1 "+name)
			w.stepResidentScript(e)
			return true
		}
	}
	short.Detail += "，附近没有可买的可融合宠物，也没有能抓的 1 级宠物"
	w.blockResidentFusion(e, &residentFusionParentsScript, short)
	return false
}

// tradeResidentPetOffer moves a resident's pet offer to another resident
// through the native trade (the same path stepResidentPetMarket uses).
func (w *World) tradeResidentPetOffer(buyer, seller *entity, o *residentPetOffer) bool {
	t := &trade{aiPet: o, sides: [2]*tradeSide{{e: buyer}, {e: seller}}}
	a, b := t.sides[0], t.sides[1]
	if !w.tradePut(a, b, "gold", 0, o.price) || !w.tradePut(b, a, "pet", o.slot, 0) || !w.tradeSwap(t) {
		return false
	}
	w.sendInventory(seller)
	w.sendInventory(buyer)
	w.petsChanged(seller)
	w.petsChanged(buyer)
	return true
}

// residentFusionWantsParent lets a resident building an egg buy a spare pet
// that can be a parent, which the battle-pet purchase rule would not.
func (w *World) residentFusionWantsParent(e *entity, pet *Pet) bool {
	r := e.aiActor.resident
	if !w.residentFusionOn() || r.fusion.Since.IsZero() || residentHasFusionEgg(e) ||
		pet == nil || pet.Egg != nil || pet.Fused != 0 || pet.Trans >= 2 {
		return false
	}
	t := w.game.Battle.Temps[pet.TempNo]
	return t != nil && t.FusionCode >= 0 && t.FusionCode < 29
}

// startResidentFusionTrip checks the nutrient segment's contract and sets out
// for the shop. A shortfall without a remedy is recorded and the resident
// returns to other work.
func (w *World) startResidentFusionTrip(e *entity, feedsLeft int) bool {
	r := e.aiActor.resident
	w.considerResidentFusionBone(e)
	shop, good, ok := w.residentFusionShop()
	if !ok {
		w.blockResidentFusion(e, &residentFusionNutrientScript, scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable,
			Detail: "找不到卖营养剂的商店"})
		return false
	}
	req := residentFusionNutrientScript.Requirements()
	req.Gold = good.price
	for _, s := range w.contractShortfalls(e, req) {
		w.blockResidentFusion(e, &residentFusionNutrientScript, s)
		return false
	}
	stock, _ := w.residentFusionNutrients(e)
	want := min(feedsLeft-stock, residentFusionCarry, w.freeBagSlots(e)-residentFusionKeepFree,
		w.residentDiscretionaryGold(e)/max(1, good.price))
	if want < 1 {
		detail := fmt.Sprintf("可支配石币 %d，买不起一份营养剂（%d）", w.residentDiscretionaryGold(e), good.price)
		kind := shortfallGold
		if w.freeBagSlots(e)-residentFusionKeepFree < 1 {
			detail, kind = fmt.Sprintf("背包空位 %d，买营养剂后要留 %d 格", w.freeBagSlots(e), residentFusionKeepFree), shortfallBag
		}
		w.blockResidentFusion(e, &residentFusionNutrientScript, scriptShortfall{Kind: kind, Reason: assistReasonBudget, Detail: detail})
		return false
	}
	if e.floor != residentFusionShopFloor && e.floor != residentFusionTownFloor {
		if why := w.residentFusionRouteRisk(e); why != "" {
			w.blockResidentFusion(e, &residentFusionNutrientScript, scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable, Detail: why})
			return false
		}
	}
	r.fusionTrip = &residentFusionTrip{want: want}
	w.recordAIProfile(e.aiActor, "宠物融合", fmt.Sprintf("出发去%s买 %d 份%s（每份 %d 石币）", shop.name, want, good.def.Name, good.price))
	return w.stepResidentFusionTrip(e)
}

// considerResidentFusionBone checks the higher-tier segment for residents
// who could pay for it. It is an upgrade over the shop's nutrients, so a
// shortfall is only recorded; the shop trip goes ahead.
func (w *World) considerResidentFusionBone(e *entity) {
	r := e.aiActor.resident
	if r.disposition.Style != "养宠" || w.residentDiscretionaryGold(e) < 3*residentFusionBoneCost {
		return
	}
	if s := w.residentFusionBoneShortfall(e); s != nil {
		w.noteResidentScriptSkip(e, &residentFusionBoneScript, s)
	}
}

// residentFusionBoneCost is the alchemist's fee plus a 新月芽 from the shop.
const residentFusionBoneCost = 3000

// residentFusionBoneShortfall: the alchemists are in the research center,
// and this server's data has only its exits to 玛丽娜丝渔村, no entrance.
func (w *World) residentFusionBoneShortfall(e *entity) *scriptShortfall {
	if !w.residentFusionAlchemyEntrance() {
		return &scriptShortfall{Kind: shortfallGate, Reason: assistReasonPath,
			Detail: "融合宠研究中心（地图 1997）在本服数据里没有入口，磨药师做不了 4–5 级营养剂，改买 1–3 级"}
	}
	for _, s := range w.contractShortfalls(e, residentFusionBoneScript.Requirements()) {
		s.Detail += "，改买 1–3 级营养剂"
		return &s
	}
	return &scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable,
		Detail: "加加村取龙骨、研究中心磨药的路线还没有接上，改买 1–3 级营养剂"}
}

func (w *World) residentFusionAlchemyEntrance() bool {
	for floor := range w.game.Floors {
		if floor == residentFusionAlchemy {
			continue
		}
		if len(w.warpTiles(floor, residentFusionAlchemy)) > 0 {
			return true
		}
	}
	return false
}

// warpTiles lists the free warp tiles on a floor that lead to another floor.
func (w *World) warpTiles(floor, to int) []aiWaypoint {
	if w.aiActors != nil {
		if w.aiActors.warpTiles == nil {
			w.aiActors.warpTiles = make(map[[2]int][]aiWaypoint)
		}
		if tiles, ok := w.aiActors.warpTiles[[2]int{floor, to}]; ok {
			return tiles
		}
	}
	var tiles []aiWaypoint
	if f := w.game.Floors[floor]; f != nil {
		for y := 0; y < f.H; y++ {
			for x := 0; x < f.W; x++ {
				if wp, ok := w.game.WarpAt(floor, x, y); ok && wp.ToFloor == to && wp.Free == "" {
					tiles = append(tiles, aiWaypoint{x: x, y: y, exitFloor: to})
				}
			}
		}
	}
	if w.aiActors != nil {
		w.aiActors.warpTiles[[2]int{floor, to}] = tiles
	}
	return tiles
}

// residentFusionRouteRisk walks the field route in thought and checks every
// encounter area on it with the capture trip's battle estimate.
func (w *World) residentFusionRouteRisk(e *entity) string {
	if e.char.Level < residentFusionMinLevel {
		return fmt.Sprintf("人物等级 %d，走到霍特尔村至少要 %d 级", e.char.Level, residentFusionMinLevel)
	}
	if w.game.Battle == nil {
		return ""
	}
	r := e.aiActor.resident
	start := r.circuit.returnVillage[r.doorOffset]
	if e.floor == fishingOutskirts {
		start = aiWaypoint{x: e.x, y: e.y}
	}
	route, guarded := w.residentFieldRoute(fishingOutskirts, start.x, start.y, residentFusionTownFloor)
	if len(route) == 0 {
		return "村外找不到通往霍特尔村的路"
	}
	if guarded && !w.residentReadyForSea(e) {
		// The same readiness the sea route asks before fighting the guard.
		return "去霍特尔村要先打过桥上的坏心眼的愿藏，战宠还不够（与去海底同一个条件）"
	}
	probe := *e
	player := w.playerFighter(&probe, 0)
	var pet *battle.Fighter
	if slot := e.pets.Battle; w.residentBattlePetAvailable(e, slot) {
		bag, copyPet := *e.pets, *e.pets.Pets[slot]
		bag.Pets[slot], probe.pets = &copyPet, &bag
		if w.petLoyalty(e, &copyPet) >= residentSafeBattleLoyalty {
			pet = w.petFighter(&probe, slot, 5)
		}
	}
	checked := map[int]bool{}
	for _, at := range route {
		area := w.game.Battle.AreaAt(fishingOutskirts, at.x, at.y)
		if area == nil || area.ProbMax <= 0 || checked[area.Index] {
			continue
		}
		checked[area.Index] = true
		if w.Rules.EncounterRate > 0 && !w.residentCaptureFightReady(e, area, player, pet) {
			return "去霍特尔村的路上有打不过的遇敌区"
		}
	}
	return ""
}

// residentFieldRoute is a walking route across a large field to a warp into
// another floor, as waypoints the ordinary walker can reach one at a time
// (its own search stops after a few thousand tiles).
//
// The bridge guard 坏心眼的愿藏 stands on the only bridge between the fishing
// village's coast and 霍特尔村. Players fight it to pass; the route goes
// through its tile and reports that it does, so the resident fights it with
// the same bridge step the sea route uses.
func (w *World) residentFieldRoute(floor, sx, sy, to int) (route []aiWaypoint, guarded bool) {
	return w.residentFieldRouteTo(floor, sx, sy, w.warpTiles(floor, to), to)
}

// For a mobile NPC, the final tile is only a landmark. Stop beside it.
func (w *World) residentFieldRouteTo(floor, sx, sy int, targets []aiWaypoint, to int) (route []aiWaypoint, guarded bool) {
	f := w.game.Floors[floor]
	if f == nil || !f.In(sx, sy) || len(targets) == 0 {
		return nil, false
	}
	goal := make(map[int]bool, len(targets))
	for _, t := range targets {
		goal[t.y*f.W+t.x] = true
	}
	// NPCs stand still; the walker steps around everyone else.
	standing, guards := map[int]bool{}, map[int]bool{}
	for _, o := range w.floors[floor] {
		if residentBridgeGuard(o) && f.In(o.x, o.y) {
			guards[o.y*f.W+o.x] = true
		} else if o.npc != nil && !o.hidden() && f.In(o.x, o.y) {
			standing[o.y*f.W+o.x] = true
		}
	}
	prev := make([]int32, f.W*f.H)
	for i := range prev {
		prev[i] = -2
	}
	start := sy*f.W + sx
	prev[start] = -1
	queue := []int32{int32(start)}
	found := -1
	for i := 0; i < len(queue) && found < 0; i++ {
		at := int(queue[i])
		x, y := at%f.W, at/f.W
		for _, m := range MOVE {
			nx, ny := x+m[0], y+m[1]
			if !f.In(nx, ny) || prev[ny*f.W+nx] != -2 || !w.game.Tiles.ClearStepSides(f, x, y, nx, ny) {
				continue
			}
			k := ny*f.W + nx
			if goal[k] {
				prev[k], found = int32(at), k
				break
			}
			if !w.game.Tiles.Walkable(f, nx, ny) || w.blockedByGround(floor, nx, ny) || standing[k] {
				continue
			}
			if _, warp := w.game.WarpAt(floor, nx, ny); warp {
				continue
			}
			prev[k] = int32(at)
			queue = append(queue, int32(k))
		}
	}
	if found < 0 {
		return nil, false
	}
	var path []int
	for k := found; k >= 0; k = int(prev[k]) {
		path = append(path, k)
		guarded = guarded || guards[k]
	}
	slices.Reverse(path)
	for i := residentFusionWaypoint; i < len(path)-1; i += residentFusionWaypoint {
		route = append(route, aiWaypoint{x: path[i] % f.W, y: path[i] / f.W, radius: 1})
	}
	end := aiWaypoint{x: found % f.W, y: found / f.W, exitFloor: to}
	if to == 0 {
		end.radius = 1
	}
	return append(route, end), guarded
}

// residentBridgeGuard is the NPC enemy guarding the sea bridge (see tryResidentSeaBridge).
func residentBridgeGuard(o *entity) bool {
	return o.npc != nil && o.npc.Function == "NPCEnemy" && o.name == "坏心眼的愿藏"
}

// walkResidentFusion takes one step toward a fusion segment's goal and says
// whether it did. Without a path, or when the walker cannot take the step,
// the resident yields its turn to other work; after
// residentFusionWalkRetries blocked tries in a row the segment's shortfall
// is recorded and fusion pauses, so an unreachable counter or exit never
// holds the resident.
func (w *World) walkResidentFusion(e *entity, goal aiWaypoint, segment *activities.Script, what string) bool {
	r := e.aiActor.resident
	// Standing on the goal's warp tile: the walker steps off and back on to
	// trigger it, so it gets the step even though a search finds no path.
	onExit := goal.exitFloor != 0 && goal.reached(e.x, e.y)
	if onExit || r.destination == goal && len(r.path) > 0 || len(w.aiResidentPath(e, goal)) > 0 {
		floor, x, y := e.floor, e.x, e.y
		w.walkAIResident(e, goal)
		if e.floor != floor || e.x != x || e.y != y {
			r.fusionWalkFails = 0
			return true
		}
		if r.destination == goal && len(r.path) > 0 {
			// The walker kept this goal's path but did not step (no
			// movement token this slot): yield without counting it.
			return false
		}
	}
	// No movement and no path to this goal (a path left from an earlier
	// goal does not count).
	r.fusionWalkFails++
	if r.fusionWalkFails >= residentFusionWalkRetries {
		r.fusionWalkFails = 0
		w.blockResidentFusion(e, segment, scriptShortfall{Kind: shortfallGate, Reason: assistReasonPath,
			Detail: fmt.Sprintf("连续 %d 次走不到%s（地图 %d 的 (%d,%d)）", residentFusionWalkRetries, what, e.floor, goal.x, goal.y)})
	}
	return false
}

// stepResidentFusionTrip walks village → field → 霍特尔村 → the shop, buys,
// and returns to the record point.
func (w *World) stepResidentFusionTrip(e *entity) bool {
	r := e.aiActor.resident
	trip := r.fusionTrip
	c := r.circuit
	e.aiActor.goal = "融合 · 去买营养剂"
	switch e.floor {
	case residentFusionShopFloor:
		shop, good, ok := w.residentFusionShop()
		if !ok {
			r.fusionTrip = nil
			return false
		}
		counter := residentCounter(shop)
		if !counter.reached(e.x, e.y) {
			return w.walkResidentFusion(e, counter, &residentFusionNutrientScript, shop.name+"的柜台")
		}
		w.face(e, shop)
		stock, _ := w.residentFusionNutrients(e)
		count := min(trip.want, w.freeBagSlots(e)-residentFusionKeepFree, w.residentDiscretionaryGold(e)/max(1, good.price))
		if count >= 1 && w.shopBuyUnits(e, shop, good, count, good.price, true) {
			w.itemsChanged(e)
			w.aiActors.fusion.NutrientsBought += count
			w.recordAIProfile(e.aiActor, "宠物融合", fmt.Sprintf("在%s买了 %d 份%s，身上共 %d 份", shop.name, count, good.def.Name, stock+count))
		} else {
			w.recordAIProfile(e.aiActor, "宠物融合", "到了营养剂商店却买不了（石币或背包不够），先回村")
		}
		r.fusionTrip = nil
		if w.returnHome(e) {
			w.recordResidentTravel(e, "买完营养剂，返回记录点")
		}
		w.saveAIActor(e)
		return true
	case residentFusionTownFloor:
		return w.walkResidentFusionTripTo(e, residentFusionShopFloor)
	case fishingOutskirts:
		if trip.floor != e.floor || len(trip.waypoints) == 0 {
			trip.floor, trip.step = e.floor, 0
			trip.waypoints, _ = w.residentFieldRoute(e.floor, e.x, e.y, residentFusionTownFloor)
			if len(trip.waypoints) == 0 {
				w.blockResidentFusion(e, &residentFusionNutrientScript, scriptShortfall{Kind: shortfallGate, Reason: assistReasonPath,
					Detail: "村外找不到通往霍特尔村的路"})
				return false
			}
		}
		for trip.step < len(trip.waypoints)-1 && trip.waypoints[trip.step].reached(e.x, e.y) {
			trip.step++
		}
		goal := trip.waypoints[trip.step]
		if (r.destination != goal || len(r.path) == 0) && len(w.aiResidentPath(e, goal)) == 0 {
			if w.tryResidentSeaBridge(e) {
				e.aiActor.goal = "融合 · 去买营养剂（先打过桥上的守卫）"
				return true
			}
			w.blockResidentFusion(e, &residentFusionNutrientScript, scriptShortfall{Kind: shortfallGate, Reason: assistReasonPath,
				Detail: fmt.Sprintf("去霍特尔村的路在 (%d,%d) 附近走不通", goal.x, goal.y)})
			return false
		}
		return w.walkResidentFusion(e, goal, &residentFusionNutrientScript, "去霍特尔村的下一个路点")
	case c.villageFloor:
		return w.walkResidentFusion(e, c.leaveVillage[r.doorOffset], &residentFusionNutrientScript, "村口")
	case c.homeFloor:
		return w.walkResidentFusion(e, c.leaveHome[r.doorOffset], &residentFusionNutrientScript, "家门口")
	}
	if !noWarpFloors[e.floor] && w.returnHome(e) {
		w.recordResidentTravel(e, "去买营养剂前先返回记录点")
		return true
	}
	w.blockResidentFusion(e, &residentFusionNutrientScript, scriptShortfall{Kind: shortfallStart, Reason: assistReasonPath,
		Detail: "当前位置回不了村，接不上去营养剂商店的路"})
	return false
}

func (w *World) walkResidentFusionTripTo(e *entity, to int) bool {
	tiles := w.warpTiles(e.floor, to)
	if len(tiles) == 0 {
		r := e.aiActor.resident
		r.fusionTrip = nil
		return false
	}
	best := tiles[0]
	for _, t := range tiles[1:] {
		if max(abs(t.x-e.x), abs(t.y-e.y)) < max(abs(best.x-e.x), abs(best.y-e.y)) {
			best = t
		}
	}
	return w.walkResidentFusion(e, best, &residentFusionNutrientScript, fmt.Sprintf("去地图 %d 的入口", to))
}

// stepResidentFusionExchange walks to a fusion NPC and goes through its
// windows like a player: talk, "yes", then the pets as "main|sub1|sub2".
func (w *World) stepResidentFusionExchange(e *entity, plan petfusion.Plan, slots []int) bool {
	r := e.aiActor.resident
	n := w.residentFusionNPC(e.floor)
	if n == nil {
		c := r.circuit
		switch {
		case w.residentFusionNPC(c.villageFloor) == nil:
			return w.stepResidentFusionTravel(e)
		case e.floor == c.homeFloor:
			e.aiActor.goal = "融合 · 去找融合助手"
			return w.walkResidentFusion(e, c.leaveHome[r.doorOffset], &residentFusionExchangeScript, "家门口")
		case !noWarpFloors[e.floor] && w.returnHome(e):
			w.recordResidentTravel(e, "去找融合助手，先返回记录点")
			return true
		}
		w.blockResidentFusion(e, &residentFusionExchangeScript, scriptShortfall{Kind: shortfallStart, Reason: assistReasonPath,
			Detail: "当前位置回不了村，找不到融合助手"})
		return false
	}
	if w.residentFusionWantsRecord(e) && w.stepResidentFusionRecord(e) {
		return true
	}
	if chebyshev(e, n) > 1 {
		e.aiActor.goal = "融合 · 去找融合助手"
		return w.walkResidentFusion(e, aiWaypoint{x: n.x, y: n.y, radius: 1}, &residentFusionExchangeScript, n.name+"身边")
	}
	sel := make([]string, 3)
	for i := range sel {
		sel[i] = "0"
		if i < len(slots) {
			sel[i] = fmt.Sprint(slots[i] + 1)
		}
	}
	names := make([]string, len(slots))
	for i, s := range slots {
		names[i] = e.pets.Pets[s].displayName()
	}
	e.window = nil
	w.talkNPC(e, n)
	if win := e.window; win != nil && win.npc == n.id && win.seq == seqFusionStart {
		w.npcWindowReply(e.id, n.id, win.seq, BtnYes, "")
	}
	if win := e.window; win != nil && win.npc == n.id && win.kind == "petfusion" {
		w.npcWindowReply(e.id, n.id, win.seq, BtnYes, strings.Join(sel, "|"))
	}
	e.window = nil
	egg := residentFusionEgg(e)
	if egg < 0 {
		w.blockResidentFusion(e, &residentFusionExchangeScript, scriptShortfall{Kind: shortfallGate, Reason: assistReasonAction,
			Detail: "融合助手没有收下" + strings.Join(names, "、")})
		return false
	}
	target := ""
	if t := w.game.Battle.Temps[plan.Result]; t != nil {
		target = "，会孵出" + t.Name
	}
	r.fusion = residentFusionPlan{}
	e.aiActor.goal = "融合 · 换到宠物蛋"
	w.recordAIProfile(e.aiActor, "宠物融合", fmt.Sprintf("在%s把%s融合成宠物蛋（成长 %d%s），之后每小时喂一次，共 40 次",
		n.name, strings.Join(names, "、"), growthSum(plan.Work), target))
	if c := r.circuit; e.floor != c.villageFloor && e.floor != c.homeFloor && w.returnHome(e) {
		// Feeding needs no NPC: the resident goes back to its own village.
		w.recordResidentTravel(e, "换完蛋，返回记录点")
	}
	w.saveAIActor(e)
	return true
}

// residentFusionStatusFor is the resident's fusion line on the dashboard.
func (w *World) residentFusionStatusFor(e *entity) *residentFusionStatus {
	r := e.aiActor.resident
	stock, _ := w.residentFusionNutrients(e)
	s := &residentFusionStatus{Nutrients: stock}
	if w.now().Before(r.fusion.RetryAt) {
		s.Blocked = r.fusion.Blocked
	}
	switch slot := residentFusionEgg(e); {
	case r.fusionTrip != nil:
		s.Stage = "买营养剂"
	case slot >= 0:
		egg := e.pets.Pets[slot]
		s.Stage, s.FeedsLeft = "孵蛋", egg.Egg.Feeds
		s.FeedIn = int(max(0, petfusion.FeedWait(egg.Egg.Last, w.now().Unix())))
	case !r.fusion.Since.IsZero():
		s.Stage = "准备融合"
	case s.Blocked != "":
		s.Stage = "暂停"
	default:
		return nil
	}
	return s
}
