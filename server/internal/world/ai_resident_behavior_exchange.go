package world

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// The behavior-point exchange (#531) is a virtual server counter in the
// resident's own town. Pets come as a box when one exists, otherwise as a
// level-1 pet. Items are offered only when the resident knows how to use them.

const (
	residentSpendCheckGap   = 10 * time.Minute
	residentSpendRetryGap   = 2 * time.Minute
	residentSpendSurplus    = 1200
	residentSpendWeakPetGap = 10
	residentSpendStalls     = 2
	residentSpendCandidates = 6
	residentSpendHeldBoxes  = 3
	residentSpendHeldExp    = 3
	residentItemLifeBudget  = 1000
)

type residentSpendLimit struct {
	life, daily int
	cooldown    time.Duration
}

// Cap tiers. Pets share one cooldown; item tiers each have their own.
var residentSpendLimits = map[string]residentSpendLimit{
	"pet:A": {2, 3, 90 * time.Minute}, "pet:B": {5, 15, 90 * time.Minute}, "pet:C": {12, 40, 90 * time.Minute},
	"item:A+": {1, 1, 168 * time.Hour}, "item:A": {2, 4, 72 * time.Hour}, "item:B": {4, 20, 24 * time.Hour},
	"item:B-": {6, 30, 12 * time.Hour}, "item:C": {6, 30, 12 * time.Hour}, "item:D+": {1, 2, 24 * time.Hour},
	"item:E": {10, 60, time.Hour},
}

var residentExchangeGradeOrder = []string{"A+", "A", "A-", "B+", "B", "B-", "B--", "C+", "C", "C-", "D+", "D", "E"}

func residentExchangeTier(kind, grade string) string {
	tier := ""
	if kind == "pet" {
		switch grade {
		case "A":
			tier = "A"
		case "B+", "B", "B-":
			tier = "B"
		case "C+", "C", "C-":
			tier = "C"
		}
	} else {
		switch grade {
		case "A+", "D+":
			tier = grade
		case "A", "A-":
			tier = "A"
		case "B+", "B":
			tier = "B"
		case "B-", "B--":
			tier = "B-"
		case "C+", "C":
			tier = "C"
		case "D", "E":
			tier = "E"
		}
	}
	if tier == "" {
		return ""
	}
	return kind + ":" + tier
}

// residentCooldownKey groups the pet tiers under one cooldown.
func residentCooldownKey(tier string) string {
	if strings.HasPrefix(tier, "pet:") {
		return "pet"
	}
	return tier
}

//go:embed resident_pet_exchange.json
var residentPetExchangeJSON []byte

type residentPetExchangeEntry struct {
	Grade    string `json:"grade"`
	Price    int    `json:"price"`
	Box      *int   `json:"box_item_id"`
	Template int    `json:"template_id"`
	Enemy    *int   `json:"enemy_id_lv1"`
}

type residentItemExchangeEntry struct {
	Grade string `json:"grade"`
	Price int    `json:"price"`
	Item  int    `json:"item_id"`
	Count int    `json:"count"`
}

// residentGiftRung lists the gift candidates for lives From..To (To 0: no
// upper bound). Each draw samples Count pets of the given grades.
type residentGiftRung struct {
	From  int `json:"from"`
	To    int `json:"to,omitempty"`
	Draws []struct {
		Grades []string `json:"grades"`
		Count  int      `json:"count"`
	} `json:"draws"`
}

func residentGiftRungFor(ladder []residentGiftRung, life int) *residentGiftRung {
	for i := range ladder {
		if rung := &ladder[i]; life >= rung.From && (rung.To == 0 || life <= rung.To) {
			return rung
		}
	}
	return nil
}

type residentPetExchangeFile struct {
	Prices       map[string]int              `json:"prices"`
	ItemPrices   map[string]int              `json:"item_prices"`
	GiftLadder   []residentGiftRung          `json:"gift_ladder"`
	Entries      []residentPetExchangeEntry  `json:"entries"`
	ItemEntries  []residentItemExchangeEntry `json:"item_entries"`
	StarterItems []residentItemExchangeEntry `json:"starter_items"`
	RebirthItems []residentItemExchangeEntry `json:"rebirth_items"`
}

type residentExchangeOffer struct {
	kind, grade, tier string
	price, order      int
	template          int
	box, item         *data.ItemDef
	enemy             *data.Enemy
	giftEnemy         *data.Enemy // a level-1 enemy definition; gifts require one
	count             int
}

func (o *residentExchangeOffer) id() int {
	if o.kind == "item" {
		return o.item.ID
	}
	return o.template
}

func (o *residentExchangeOffer) name() string {
	switch {
	case o.item != nil:
		return o.item.Name
	case o.box != nil:
		return o.box.Name
	}
	return o.enemy.Name
}

type residentExchangeCatalog struct {
	offers                     []*residentExchangeOffer
	gifts                      []residentGiftRung
	starterItems, rebirthItems []*residentExchangeOffer
}

func (w *World) residentPetCatalog() *residentExchangeCatalog {
	return w.residentPetCatalogFor(w.aiActors)
}

// residentPetCatalogFor validates the embedded whitelist against the loaded
// game data once per roster. Invalid entries are logged and left out.
func (w *World) residentPetCatalogFor(roster *aiActorRoster) *residentExchangeCatalog {
	if roster.petCatalog != nil {
		return roster.petCatalog
	}
	catalog := &residentExchangeCatalog{}
	roster.petCatalog = catalog
	var file residentPetExchangeFile
	if err := json.Unmarshal(residentPetExchangeJSON, &file); err != nil {
		w.log.Warn("居民兑换名单读取失败", "error", err)
		return catalog
	}
	if w.game.Battle == nil {
		return catalog
	}
	pets := func(entries []residentPetExchangeEntry) []*residentExchangeOffer {
		var out []*residentExchangeOffer
		for i, entry := range entries {
			offer, reason := w.residentPetOffer(entry, file.Prices)
			if reason != "" {
				w.log.Warn("居民兑换宠物未上架", "template", entry.Template, "reason", reason)
				continue
			}
			offer.order = i
			out = append(out, offer)
		}
		return out
	}
	items := func(entries []residentItemExchangeEntry, gift bool) []*residentExchangeOffer {
		var out []*residentExchangeOffer
		for i, entry := range entries {
			def := w.game.Items[entry.Item]
			price, known := file.ItemPrices[entry.Grade]
			tier := residentExchangeTier("item", entry.Grade)
			switch {
			case def == nil:
				w.log.Warn("居民兑换道具未上架", "item", entry.Item, "reason", "道具不存在")
				continue
			case !gift && (!known || price != entry.Price || tier == ""):
				w.log.Warn("居民兑换道具未上架", "item", entry.Item, "reason", "等级或价格不符")
				continue
			}
			out = append(out, &residentExchangeOffer{kind: "item", grade: entry.Grade, tier: tier, price: entry.Price,
				order: i, item: def, count: max(1, entry.Count)})
		}
		return out
	}
	catalog.offers = append(pets(file.Entries), items(file.ItemEntries, false)...)
	catalog.gifts = file.GiftLadder
	catalog.starterItems, catalog.rebirthItems = items(file.StarterItems, true), items(file.RebirthItems, true)
	return catalog
}

func (w *World) residentPetOffer(entry residentPetExchangeEntry, prices map[string]int) (*residentExchangeOffer, string) {
	offer := &residentExchangeOffer{kind: "pet", grade: entry.Grade, price: entry.Price, template: entry.Template,
		tier: residentExchangeTier("pet", entry.Grade)}
	if price, known := prices[entry.Grade]; !known || price != entry.Price || offer.tier == "" {
		return nil, "等级或价格不符"
	}
	bd := w.game.Battle
	if bd.Temps[entry.Template] == nil {
		return nil, "模板不存在"
	}
	if entry.Enemy != nil {
		if enemy := bd.Enemies[*entry.Enemy]; enemy != nil && enemy.TempNo == entry.Template {
			offer.giftEnemy = enemy
		} else {
			return nil, "敌人编号和模板不符"
		}
	}
	if entry.Box != nil {
		offer.box = w.game.Items[*entry.Box]
		for _, enemy := range w.residentPetBoxEnemies(offer.box) {
			if enemy.TempNo == entry.Template {
				offer.enemy = enemy
				break
			}
		}
		if offer.enemy == nil {
			return nil, "宠物盒开不出所列模板"
		}
		return offer, ""
	}
	offer.enemy = cmp.Or(offer.giftEnemy, w.residentTemplateEnemy(entry.Template))
	return offer, ""
}

// residentTemplateEnemy finds an enemy definition for a template. Templates
// without one get a level-1 definition built from the template itself.
func (w *World) residentTemplateEnemy(template int) *data.Enemy {
	bd := w.game.Battle
	temp := bd.Temps[template]
	if temp == nil {
		return nil
	}
	var best *data.Enemy
	for _, enemy := range bd.Enemies {
		if enemy != nil && enemy.TempNo == template && (best == nil || enemy.ID < best.ID) {
			best = enemy
		}
	}
	if best == nil {
		best = &data.Enemy{TempNo: template, Name: temp.Name, LvMin: 1, LvMax: 1, Exp: -1, PetFlag: 1}
	}
	return best
}

// residentLevelOnePet follows petFromEnemy, fixed at level 1 because several
// whitelisted enemy definitions start far above it.
func (w *World) residentLevelOnePet(en *data.Enemy, owner int64) *Pet {
	f := battle.NewEnemy(battle.EnemySpec{Enemy: en, Temp: w.game.Battle.Temps[en.TempNo], Level: 1},
		battle.EnemySlot(0), w.game.Battle.Skills, w.rnd)
	pet := petFromFighter(f, owner)
	if owner == 0 {
		pet.GetLevel = 0
	}
	pet.HP = w.petMaxHP(pet)
	if len(w.game.Battle.LevelExp) > 1 {
		pet.Exp = w.game.Battle.LevelExp[1]
	}
	return pet
}

// addResidentStarterGifts gives a new life the listed starter items, and a
// reincarnated life the rebirth items too, such as experience boosts the
// resident then uses. It also queues the gift pet for this life's stage.
func (w *World) addResidentStarterGifts(catalog *residentExchangeCatalog, ledger *residentBehaviorLedger, inv *inventory, stage int) []string {
	var names []string
	items := catalog.starterItems
	if stage > 0 {
		items = append(slices.Clone(items), catalog.rebirthItems...)
	}
	for _, offer := range items {
		given := 0
		for range offer.count {
			if w.addItem(inv, w.newItem(offer.item)) < 0 {
				break
			}
			given++
		}
		if given > 0 {
			names = append(names, fmt.Sprintf("%s×%d", offer.item.Name, given))
		}
	}
	if len(w.residentGiftEligible(catalog, stage)) > 0 {
		ledger.GiftStage = &stage
	}
	return names
}

// residentGiftEligible lists whitelisted pets with a level-1 enemy definition
// in any grade of this life's gift rung. A stage is the number of past
// reincarnations, so the life is stage+1.
func (w *World) residentGiftEligible(catalog *residentExchangeCatalog, stage int) []*residentExchangeOffer {
	rung := residentGiftRungFor(catalog.gifts, stage+1)
	if rung == nil {
		return nil
	}
	var pool []*residentExchangeOffer
	for _, offer := range catalog.offers {
		if offer.kind != "pet" || offer.giftEnemy == nil {
			continue
		}
		for _, draw := range rung.Draws {
			if slices.Contains(draw.Grades, offer.grade) {
				pool = append(pool, offer)
				break
			}
		}
	}
	return pool
}

// residentGiftCandidates samples each draw of this life's rung without
// replacement; a template appears once even if two draws could pick it.
func (w *World) residentGiftCandidates(catalog *residentExchangeCatalog, stage int) []*residentExchangeOffer {
	rung := residentGiftRungFor(catalog.gifts, stage+1)
	if rung == nil {
		return nil
	}
	var picked []*residentExchangeOffer
	for _, draw := range rung.Draws {
		var pool []*residentExchangeOffer
		for _, offer := range catalog.offers {
			if offer.kind == "pet" && offer.giftEnemy != nil && slices.Contains(draw.Grades, offer.grade) &&
				!slices.ContainsFunc(picked, func(o *residentExchangeOffer) bool { return o.template == offer.template }) {
				pool = append(pool, offer)
			}
		}
		w.rnd.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
		picked = append(picked, pool[:min(len(pool), draw.Count)]...)
	}
	return picked
}

const residentGiftPrompt = "你是石器村庄的居民，服务器按 occasion（开始冒险或再投胎）送你一只宠物，从 candidates 中选一只。按自己的性格、玩法和现有宠物挑选，比如缺战宠就挑能打的。输出 JSON 对象：choice 为候选的 id；reason 用一句简短中文说明。"

// stepResidentGiftPet delivers this life's gift pet at the town counter. The resident chooses
// from up to Candidates random pets; without a model the pick is random.
func (w *World) stepResidentGiftPet(e *entity) bool {
	p, now := e.aiActor, w.now()
	r := p.resident
	stage := r.ledger.GiftStage
	if stage == nil || r.spendPending || now.Before(r.nextGift) || e.pets.free() < 0 || !w.residentAtExchangeCounter(e) {
		return false
	}
	catalog := w.residentPetCatalog()
	pool := w.residentGiftCandidates(catalog, *stage)
	if len(pool) == 0 {
		r.ledger.GiftStage = nil
		return false
	}
	occasion := "刚开始冒险"
	if *stage > 0 {
		occasion = fmt.Sprintf("第 %d 次再投胎", *stage)
	}
	if pick := r.ledger.GiftPick; pick != 0 {
		for _, offer := range w.residentGiftEligible(catalog, *stage) {
			if offer.template == pick {
				return w.giveResidentGiftPet(e, offer, occasion, "上一世的投胎计划", "")
			}
		}
	}
	if w.aiActors.brain == nil {
		return w.giveResidentGiftPet(e, pool[w.rnd.IntN(len(pool))], occasion, "随机", "")
	}
	candidates := make([]residentSpendCandidate, len(pool))
	for i, offer := range pool {
		candidates[i] = residentSpendCandidate{ID: fmt.Sprintf("pet:%d", offer.template), Kind: "pet", Grade: offer.grade,
			Name: offer.giftEnemy.Name}
	}
	input := struct {
		Occasion    string                   `json:"occasion"`
		Observation actorObservation         `json:"observation"`
		Candidates  []residentSpendCandidate `json:"candidates"`
	}{occasion, w.actorObservation(e), candidates}
	r.spendPending = true
	if !w.askResidentModel(e, aiModelPoolExchange, aiModelKindExchange, residentGiftPrompt, input, func(raw string, ok bool) {
		r.spendPending = false
		var choice residentSpendChoice
		if ok && DecodeAIObject(raw, &choice) == nil && choice.Choice != nil {
			pick := strings.TrimSpace(fmt.Sprint(choice.Choice))
			for i, offer := range pool {
				if candidates[i].ID == pick {
					w.giveResidentGiftPet(e, offer, occasion, "模型", strings.TrimSpace(choice.Reason))
					return
				}
			}
		}
		w.giveResidentGiftPet(e, pool[w.rnd.IntN(len(pool))], occasion, "随机", "模型没有给出可用答复")
	}) {
		r.spendPending = false
		r.nextGift = now.Add(residentSpendRetryGap)
	}
	return false
}

func (w *World) giveResidentGiftPet(e *entity, offer *residentExchangeOffer, occasion, decider, reason string) bool {
	p := e.aiActor
	r := p.resident
	if p.entity != e || r.ledger.GiftStage == nil || e.busy() {
		return false
	}
	pet := w.residentLevelOnePet(offer.giftEnemy, e.char.ID)
	if w.addPet(e, pet) < 0 {
		return false
	}
	r.ledger.GiftStage, r.ledger.GiftPick = nil, 0
	text := fmt.Sprintf("服主发放 · %s获赠 %s 级宠物「%s」· %s选择", occasion, offer.grade, pet.Name, decider)
	if reason != "" {
		text += "：" + reason
	}
	w.recordAIProfile(p, "新手礼物", text)
	w.petsChanged(e)
	w.saveAIActor(e)
	return true
}

// residentSpendBudget follows the disposition's risk: cautious 5%, normal 10%,
// bold the whole positive balance.
func residentSpendBudget(d residentDisposition, net float64) (float64, string) {
	switch {
	case net <= 0:
		return 0, ""
	case d.Risk <= 1:
		return net * .05, "谨慎"
	case d.Risk == 2:
		return net * .10, "普通"
	}
	return net, "冒险"
}

func (w *World) residentAtExchangeCounter(e *entity) bool {
	p := e.aiActor
	r := p.resident
	return p.owner == nil && e.party == nil && !e.busy() && e.bus == nil && r.script == nil &&
		(e.floor == r.circuit.villageFloor || e.floor == r.circuit.homeFloor)
}

// residentSpendTrigger is the base reason to consider spending and its
// funnel kind; the rank trigger (#608) is checked separately.
func (w *World) residentSpendTrigger(e *entity) (string, int) {
	r := e.aiActor.resident
	pet := w.petAt(e, e.pets.Battle)
	switch {
	case pet == nil:
		return "没有战宠", spendTriggerNoPet
	case pet.Level+residentSpendWeakPetGap < e.char.Level:
		return fmt.Sprintf("战宠 Lv.%d 跟不上人物 Lv.%d", pet.Level, e.char.Level), spendTriggerWeakPet
	case r.stall.count >= residentSpendStalls:
		return fmt.Sprintf("练级卡住（已排查 %d 次）", r.stall.count), spendTriggerStall
	case r.netPoints() >= residentSpendSurplus:
		return "行为分有富余", spendTriggerSurplus
	}
	return "", spendTriggerNone
}

func (w *World) residentHeldExchangeBoxes(e *entity) int {
	held := 0
	for _, offer := range w.residentPetCatalog().offers {
		if offer.box != nil {
			held += w.countItem(e, offer.box.ID)
		}
	}
	return held
}

func residentExperienceItem(def *data.ItemDef) (power, minutes int) {
	if def == nil || def.UseFunc != "ITEM_Addexp" || def.Field == 1 {
		return 0, 0
	}
	power, minutes = argNum(def.Argument, "增", 0), argNum(def.Argument, "分", 0)
	if power <= 0 || minutes <= 0 || minutes >= 172800 {
		return 0, 0
	}
	return power, minutes
}

// residentItemUse says how the resident would use an item, or why it cannot.
// Only items with an implemented use step may be acquired. Gems, other skill
// books, riding permits, respec items and equipment are follow-ups (#531).
func (w *World) residentItemUse(e *entity, def *data.ItemDef) (string, string) {
	if power, _ := residentExperienceItem(def); power > 0 {
		held := 0
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			if power, _ := residentExperienceItem(w.itemDef(e.inv[slot])); power > 0 {
				held++
			}
		}
		if held >= residentSpendHeldExp {
			return "", "经验道具已经够用"
		}
		return "练级时使用，提高经验", ""
	}
	if power := w.residentPetHealingManual(def); power > 0 {
		if slot, _ := w.residentHealingStudent(e, power, def, nil); slot >= 0 {
			return "教给 " + e.pets.Pets[slot].displayName(), ""
		}
		return "", "没有能学的宠物"
	}
	return "", "还不会用"
}

// residentSpendBlock explains why this offer cannot be exchanged now, or "".
func (w *World) residentSpendBlock(e *entity, offer *residentExchangeOffer, budget float64) string {
	r, now := e.aiActor.resident, w.now()
	limit, known := residentSpendLimits[offer.tier]
	price := float64(offer.price)
	switch {
	case !known:
		return "不可兑换"
	case price > r.netPoints():
		return "行为分不够"
	case price > budget:
		return "超出预算"
	case !r.ledger.Last[residentCooldownKey(offer.tier)].IsZero() &&
		now.Sub(r.ledger.Last[residentCooldownKey(offer.tier)]) < limit.cooldown:
		return "冷却中"
	case r.ledger.Counts[offer.tier] >= limit.life:
		return "本生涯此档已满"
	case w.aiActors.exchangeQuota != nil && !w.aiActors.exchangeQuota.available(w.residentExchangeDay(), offer.tier, limit.daily):
		return "全服今日此档已满"
	}
	if offer.kind == "item" {
		if slices.Contains(r.ledger.Items, offer.item.ID) {
			return "本生涯已换过"
		}
		if r.ledger.ItemSpent+price > residentItemLifeBudget {
			return "本生涯道具支出已满"
		}
		if w.freeBagSlots(e) == 0 {
			return "道具栏已满"
		}
		if _, why := w.residentItemUse(e, offer.item); why != "" {
			return why
		}
		return ""
	}
	if e.pets.free() < 0 {
		return "宠物栏已满"
	}
	if offer.box != nil && (w.freeBagSlots(e) == 0 || w.residentHeldExchangeBoxes(e) >= residentSpendHeldBoxes) {
		return "道具栏或待开盒子已满"
	}
	return ""
}

// residentSpendCandidates orders by price, then grade, then offers not yet
// taken this life, then the owner's list order. It returns every offer that
// is open now; the model sees the first residentSpendCandidates.
func (w *World) residentSpendCandidates(e *entity, budget float64) []*residentExchangeOffer {
	r := e.aiActor.resident
	taken := map[string]bool{}
	for _, entry := range r.ledger.Entries {
		taken[fmt.Sprint(entry.Kind, entry.ID)] = true
	}
	var offers []*residentExchangeOffer
	for _, offer := range w.residentPetCatalog().offers {
		if w.residentSpendBlock(e, offer, budget) == "" {
			offers = append(offers, offer)
		}
	}
	slices.SortStableFunc(offers, func(a, b *residentExchangeOffer) int {
		return cmp.Or(cmp.Compare(b.price, a.price),
			cmp.Compare(slices.Index(residentExchangeGradeOrder, a.grade), slices.Index(residentExchangeGradeOrder, b.grade)),
			cmp.Compare(boolInt(taken[fmt.Sprint(a.kind, a.id())]), boolInt(taken[fmt.Sprint(b.kind, b.id())])),
			cmp.Compare(a.kind, b.kind), cmp.Compare(a.order, b.order))
	})
	return offers
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type residentSpendCandidate struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Grade string `json:"grade"`
	Price int    `json:"price"`
	Name  string `json:"name"`
	Box   bool   `json:"box,omitempty"`
	Use   string `json:"use,omitempty"`
}

type residentSpendChoice struct {
	Choice any    `json:"choice"`
	Reason string `json:"reason"`
}

type residentSpendReply struct {
	residentSpendChoice
	NoneReason string `json:"noneReason"`
}

// stepResidentBehaviorSpend lets a resident exchange behavior points at the
// virtual counter. The model decides when available; otherwise a rule does.
func (w *World) stepResidentBehaviorSpend(e *entity) bool {
	p, now := e.aiActor, w.now()
	r := p.resident
	if r.spendPending || now.Before(r.nextBehaviorSpend) {
		return false
	}
	r.nextBehaviorSpend = now.Add(residentSpendCheckGap)
	if !w.residentAtExchangeCounter(e) {
		r.nextBehaviorSpend = now.Add(residentSpendRetryGap)
		return false
	}
	trigger, kind := w.residentSpendTrigger(e)
	risk := w.residentSpendRisk(e)
	switch {
	case risk.Trigger && trigger != "":
		trigger += "；" + risk.text()
	case risk.Trigger:
		trigger = risk.text()
	case trigger == "":
		return false
	}
	funnel := &w.aiActors.spendFunnel
	funnel.consider(kind, risk)
	net := r.netPoints()
	budget, temper := w.residentSpendBudgetFor(e, risk)
	open := w.residentSpendCandidates(e, budget)
	if len(open) == 0 {
		funnel.NoCandidates++
		return false
	}
	// The model sees the most valuable offers; an offer that directly fixes
	// the diagnosed shortfall always stays among them.
	fix := residentSpendFix(open, w.residentSpendShortfall(e, kind, risk))
	offers := open[:min(len(open), residentSpendCandidates)]
	if fix != nil && !slices.Contains(offers, fix) {
		offers = append(slices.Clone(offers[:len(offers)-1]), fix)
	}
	// The rule takes the offer that fixes the shortfall. A base trigger
	// without one keeps the old rule: the most valuable offer.
	rule := func(why string, needOnly bool) bool {
		funnel.Fallback++
		if fix != nil {
			return w.commitResidentExchange(e, fix, trigger, "规则", why+"，选能直接补上短板的条目")
		}
		if kind != spendTriggerNone && !needOnly {
			return w.commitResidentExchange(e, offers[0], trigger, "规则", why+"，选能换的最高价条目")
		}
		funnel.FallbackNone++
		return false
	}
	if w.aiActors.brain == nil {
		return rule("没有模型", false)
	}
	candidates := make([]residentSpendCandidate, len(offers))
	for i, offer := range offers {
		candidates[i] = residentSpendCandidate{ID: fmt.Sprintf("%s:%d", offer.kind, offer.id()), Kind: offer.kind,
			Grade: offer.grade, Price: offer.price, Name: offer.name(), Box: offer.box != nil}
		if offer.item != nil {
			candidates[i].Use, _ = w.residentItemUse(e, offer.item)
		}
	}
	input := struct {
		Observation actorObservation         `json:"observation"`
		Trigger     string                   `json:"trigger"`
		Temper      string                   `json:"spendingTemper"`
		Net         float64                  `json:"netBehaviorPoints"`
		Budget      float64                  `json:"budget"`
		Risk        residentSpendRisk        `json:"risk"`
		Candidates  []residentSpendCandidate `json:"candidates"`
	}{w.actorObservation(e), trigger, temper, net, budget, risk, candidates}
	r.spendPending = true
	started, reserved := w.askResidentSpendModel(e, residentSpendPrompt(risk), input, func(raw string, ok bool) {
		r.spendPending = false
		var choice residentSpendReply
		if !ok || DecodeAIObject(raw, &choice) != nil || choice.Choice == nil {
			funnel.ModelInvalid++
			rule("模型没有给出可用答复", false)
			return
		}
		// Only a candidate id or "none" follows the protocol; anything else
		// is an invalid reply and the rule decides (#608 review).
		pick, isText := choice.Choice.(string)
		pick = strings.TrimSpace(pick)
		reason := strings.TrimSpace(choice.Reason)
		for i, offer := range offers {
			if isText && candidates[i].ID == pick {
				funnel.ModelChose++
				w.commitResidentExchange(e, offer, trigger, "模型", reason)
				return
			}
		}
		if !isText || !strings.EqualFold(pick, "none") {
			funnel.ModelInvalid++
			rule("模型回复的选择不在候选里", false)
			return
		}
		funnel.ModelNone.add(choice.NoneReason)
		w.recordAIProfile(p, "行为分兑换", fmt.Sprintf("考虑兑换（%s），自己决定这次不换：%s", trigger, cmp.Or(reason, "没有说明")))
		w.saveAIActor(e)
	})
	if !started {
		// No model call is free now (shared pool, this resident's own
		// quota, or a call in flight). The rule covers a real need only: a
		// discretionary spend, such as one from surplus points, waits for
		// the model (owner, #616).
		r.spendPending = false
		funnel.ModelBusy++
		if fix == nil {
			r.nextBehaviorSpend = now.Add(residentSpendRetryGap)
		}
		return rule("模型额度暂时用完", true)
	}
	funnel.AskedModel++
	if reserved {
		funnel.ReservedCalls++
	}
	return false
}

// commitResidentExchange checks the offer again and exchanges it. A refusal
// at this point counts as blocked in the funnel.
func (w *World) commitResidentExchange(e *entity, offer *residentExchangeOffer, trigger, decider, reason string) bool {
	if w.exchangeResidentOffer(e, offer, trigger, decider, reason) {
		return true
	}
	w.aiActors.spendFunnel.CommitBlocked++
	return false
}

func (w *World) exchangeResidentOffer(e *entity, offer *residentExchangeOffer, trigger, decider, reason string) bool {
	if p := e.aiActor; p.entity != e || !w.residentAtExchangeCounter(e) {
		return false
	}
	risk := w.residentSpendRisk(e)
	budget, _ := w.residentSpendBudgetFor(e, risk)
	if w.residentSpendBlock(e, offer, budget) != "" {
		return false
	}
	return w.deliverResidentExchange(e, offer, risk, trigger, decider, reason)
}

// deliverResidentExchange takes the server-wide daily slot, then hands over
// the offer. A failed delivery returns the slot (#618). The caller has
// already checked residentSpendBlock.
func (w *World) deliverResidentExchange(e *entity, offer *residentExchangeOffer, risk residentSpendRisk, trigger, decider, reason string) bool {
	p, now := e.aiActor, w.now()
	r := p.resident
	day, limit, q := w.residentExchangeDay(), residentSpendLimits[offer.tier], w.aiActors.exchangeQuota
	if q != nil && !q.reserve(day, offer.tier, limit.daily) {
		return false
	}
	what, box, ok := "", 0, false
	switch {
	case offer.item != nil:
		use, _ := w.residentItemUse(e, offer.item)
		if ok = w.addItem(e.inv, w.newItem(offer.item)) >= 0; ok {
			what = "道具「" + offer.item.Name + "」，用途：" + use
			r.ledger.ItemSpent += float64(offer.price)
			r.ledger.Items = append(r.ledger.Items, offer.item.ID)
			w.itemsChanged(e)
		}
	case offer.box != nil:
		if ok = w.addItem(e.inv, w.newItem(offer.box)) >= 0; ok {
			box, what = offer.box.ID, "宠物盒「"+offer.box.Name+"」"
			w.itemsChanged(e)
		}
	default:
		pet := w.residentLevelOnePet(offer.enemy, 0)
		if ok = w.addPet(e, pet) >= 0; ok {
			what = "1 级宠物「" + pet.Name + "」"
			w.petsChanged(e)
		}
	}
	if !ok {
		if q != nil {
			q.release(day, offer.tier)
		}
		return false
	}
	before := r.netPoints()
	r.ledger.Spent += float64(offer.price)
	if r.ledger.Counts == nil {
		r.ledger.Counts = map[string]int{}
	}
	if r.ledger.Last == nil {
		r.ledger.Last = map[string]time.Time{}
	}
	r.ledger.Counts[offer.tier]++
	r.ledger.Last[residentCooldownKey(offer.tier)] = now
	r.ledger.Entries = append(r.ledger.Entries, residentBehaviorSpend{At: now.Unix(), Kind: offer.kind, Grade: offer.grade,
		Price: float64(offer.price), ID: offer.id(), Box: box, Before: before, After: r.netPoints(),
		Trigger: trigger, Decider: decider})
	if extra := len(r.ledger.Entries) - residentLedgerEntries; extra > 0 {
		r.ledger.Entries = slices.Delete(r.ledger.Entries, 0, extra)
	}
	text := fmt.Sprintf("服主发放 · 花 %d 行为分（%s 级）换到%s · 净分 %.1f → %.1f · 原因：%s · %s决定",
		offer.price, offer.grade, what, before, r.netPoints(), trigger, decider)
	if reason != "" {
		text += "：" + reason
	}
	w.recordAIProfile(p, "行为分兑换", text)
	w.aiActors.spendFunnel.Exchanged++
	w.aiActors.spendFunnel.ExchangedByLife.add(risk.Life)
	p.goal = "兑换" + map[string]string{"pet": "宠物", "item": "道具"}[offer.kind]
	w.saveAIActor(e)
	if w.aiActors.exchangeQuota != nil {
		w.saveResidentExchangeQuota()
	}
	return true
}

// useResidentExperienceItem uses a held experience boost in the field when no
// equal or stronger boost is active. Gifts and exchanges depend on this step.
func (w *World) useResidentExperienceItem(e *entity) bool {
	r := e.aiActor.resident
	if e.busy() || e.window != nil || e.isFollower() || e.floor == r.circuit.villageFloor || e.floor == r.circuit.homeFloor {
		return false
	}
	best, bestPower := -1, 0
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		if item == nil || item.QuestReward {
			continue
		}
		if power, _ := residentExperienceItem(w.itemDef(item)); power > bestPower {
			best, bestPower = slot, power
		}
	}
	if best < 0 || e.addExp.secs > 0 && e.addExp.power >= bestPower {
		return false
	}
	def := w.itemDef(e.inv[best])
	w.useAddExp(e, best, def, nil)
	w.recordAIProfile(e.aiActor, "道具使用", "练级前使用"+def.Name)
	w.saveAIActor(e)
	return true
}
