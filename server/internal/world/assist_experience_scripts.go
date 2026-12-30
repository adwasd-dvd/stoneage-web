package world

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	experienceScriptLimit    = 64
	experienceScriptLifetime = 24 * time.Hour
	experienceProofWindow    = 10 * time.Minute
)

// Line-local totals since world startup, independent of version eviction.
// A checkout alone says nothing about resuming the source script.
type experienceScriptStatus struct {
	Enabled bool                  `json:"enabled"`
	Usage   experienceScriptUsage `json:"usage"`
}

type experienceScriptUsage struct {
	Published  uint64              `json:"published"`
	Revised    uint64              `json:"revised"`
	Reverified uint64              `json:"reverified"`
	Player     experienceCheckouts `json:"player"`
	Resident   experienceCheckouts `json:"resident"`
}

type experienceCheckouts struct {
	Purchased uint64 `json:"purchased"`
	Rejected  uint64 `json:"rejected"`
}

// A version is a native village_supply order with a single fixed shop
// purchase. It contains game facts only and lives on the world loop.
type experienceScriptSpec struct {
	Source                   string
	SourceVersion            [32]byte
	Floor, X, Y              int
	Destination, Item, Price int
}

type experienceScript struct {
	quote                                 TravelFact
	spec                                  experienceScriptSpec
	program                               activities.Script
	verified                              time.Time
	purchases, failures, residentFailures int
}

type experienceScriptDraft struct {
	spec       experienceScriptSpec
	purchased  time.Time
	life       int64
	trans      int
	checkpoint *residentScriptRun
}

// This wire format is pinned by reviewed native routes and saved
// checkpoints. New evidence must not change those existing digests.
func experienceSourceVersion(p *activities.Script) [32]byte {
	return scriptSourceDigest(p, nil)
}

// Flight lessons also bind relative jumps to their exact source lines.
// Keep the field present even for nil lines to preserve the lesson format.
func flightLessonVersion(p *activities.Script) [32]byte {
	return scriptSourceDigest(p, &p.SourceLines)
}

func scriptSourceDigest(p *activities.Script, lines *[]int) [32]byte {
	// Only declared source behavior is used. Contract observations and
	// interpreter caches may change independently of the program.
	body, _ := json.Marshal(struct {
		ID                  string
		StartFeather, Floor int
		StartItem           string
		RequiredItems       []int
		Entries             []activities.ScriptEntry
		Requires            activities.ContractRequires
		Code                [][]string
		SourceLines         *[]int `json:",omitempty"`
	}{p.ID, p.StartFeather, p.Floor, p.StartItem, p.RequiredItems, p.Entries, p.Requirements(), p.Code, lines})
	return sha256.Sum256(body)
}

func (s experienceScriptSpec) key() string {
	return fmt.Sprintf("%s/%d/%d", s.Source, s.Floor, s.Destination)
}

func (s experienceScriptSpec) version() string {
	body, _ := json.Marshal(s)
	digest := sha256.Sum256(body)
	return fmt.Sprintf("experience-supply-%x", digest[:12])
}

// experienceScriptOrder validates the generated order against current game
// rules and accepts only the observed ordinary shop offering the exact feather.
func (w *World) experienceScriptOrder(s experienceScriptSpec) (supplyLine, bool) {
	item := activities.ContractItem{Name: fmt.Sprintf("feather:%d", s.Destination)}
	if s.Price <= 0 || s.Floor == s.Destination || w.game.Floors[s.Destination] == nil {
		return supplyLine{}, false
	}
	for _, shop := range w.floors[s.Floor] {
		if shop.x != s.X || shop.y != s.Y || shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			if good.def == nil || good.def.ID != s.Item || good.price != s.Price || good.fame > 0 ||
				!contractItemMatches(good.def, item) {
				continue
			}
			return supplyLine{category: supplyItem, shop: shop, good: good, count: 1, item: item, need: 1}, true
		}
	}
	return supplyLine{}, false
}

func (w *World) experienceLearningEnabled() bool {
	return w.experienceScriptsEnabled && w.residentLedgerMode() == residentLedgerOn
}

// Called only by the shared supply executor's successful native purchase
// callback. A purchase leaves a draft until the source run actually advances.
func (w *World) noteExperiencePurchase(e *entity, p *activities.Script, line supplyLine, spent int) {
	if !w.experienceLearningEnabled() || line.category != supplyItem || line.count != 1 || line.need != 1 ||
		line.shop.floor != e.floor || line.good.price != spent || w.aiActors.scripts[p.ID] != p {
		return
	}
	def := line.good.def
	if !residentTravelFeather(def) || def.UseFunc != "ITEM_useWarp" {
		return
	}
	args := strings.Fields(def.Argument)
	if len(args) != 4 {
		return
	}
	destination, err := strconv.Atoi(args[1])
	if err != nil || !contractItemMatches(def, line.item) || !w.hasItem(e, def.ID) {
		return
	}
	s := experienceScriptSpec{Source: p.ID, SourceVersion: flightLessonVersion(p),
		Floor: e.floor, X: line.shop.x, Y: line.shop.y, Destination: destination, Item: def.ID, Price: spent}
	if _, ok := w.experienceScriptOrder(s); ok {
		d := &experienceScriptDraft{spec: s, purchased: w.now(), life: e.char.ID, trans: e.char.Trans}
		r := e.aiActor.resident
		if r.workLedger != nil {
			if block := r.workLedger.block("script:" + p.ID); block != nil && block.checkpoint.valid(e, p, w.now()) {
				d.checkpoint = block.checkpoint.run
			}
		}
		r.experienceDraft = d
	}
}

// experienceFeatherUse observes the actual native item action in the original
// interpreter, including a resumed checkpoint whose initial bag lacked it.
func (w *World) experienceFeatherUse(e *entity, run *residentScriptRun, item *Item, before, floor int) {
	r := e.aiActor.resident
	d := r.experienceDraft
	if !w.experienceLearningEnabled() || d == nil || d.spec.Source != run.entryID ||
		d.checkpoint != nil && d.checkpoint != run || item.ID != d.spec.Item || floor != d.spec.Floor || e.floor != d.spec.Destination ||
		w.countItem(e, item.ID) >= before || d.life != e.char.ID || d.trans != e.char.Trans ||
		w.now().Sub(d.purchased) >= experienceProofWindow ||
		d.spec.SourceVersion != flightLessonVersion(run.script) {
		return
	}
	run.experienceDraft, r.experienceDraft = d, nil
}

func (w *World) settleExperienceDraft(e *entity, run *residentScriptRun) {
	d := run.experienceDraft
	if !w.experienceLearningEnabled() || d == nil || d.life != e.char.ID || d.trans != e.char.Trans ||
		w.now().Sub(d.purchased) >= experienceProofWindow ||
		w.aiActors.scripts[d.spec.Source] != run.script || run.script.Unavailable != "" ||
		d.spec.SourceVersion != flightLessonVersion(run.script) {
		return
	}
	line, ok := w.experienceScriptOrder(d.spec)
	if !ok {
		return
	}
	key := d.spec.key()
	if w.experienceScripts == nil {
		w.experienceScripts = make(map[string]*experienceScript)
	}
	if prior := w.experienceScripts[key]; prior != nil && prior.spec == d.spec {
		prior.verified, prior.residentFailures = w.now(), 0
		prior.quote = TravelFact{}
		if quote := line.travelQuote(); quote != nil {
			prior.quote = *quote
		}
		w.experienceUsage.Reverified++
		return
	}
	if len(w.experienceScripts) >= experienceScriptLimit && w.experienceScripts[key] == nil {
		for k, prior := range w.experienceScripts {
			if !w.now().Before(prior.verified.Add(experienceScriptLifetime)) {
				delete(w.experienceScripts, k)
			}
		}
		if len(w.experienceScripts) >= experienceScriptLimit {
			return
		}
	}
	if w.experienceScripts[key] == nil {
		w.experienceUsage.Published++
	} else {
		w.experienceUsage.Revised++
	}
	w.experienceScripts[key] = w.flightLesson(d.spec, line, run.script, w.now())
}

func (w *World) flightLesson(spec experienceScriptSpec, line supplyLine, source *activities.Script, verified time.Time) *experienceScript {
	contract := supplyOrderContract([]supplyLine{line})
	contract.Evidence = "原生柜台实付、羽毛消耗、原脚本完成（单次证据）"
	program := activities.Script{ID: spec.version(), Floor: spec.Floor,
		Title:    "补给经验 · 前往" + w.assistFloorName(spec.Destination) + "的羽毛",
		Category: villageSupplyScript.Category, Purpose: "购买一张羽毛，再自行继续原目标。来源脚本：" + source.Title,
		RunMinutes: villageSupplyScript.RunMinutes, Code: [][]string{{"village_supply"}}, Contract: contract}
	lesson := &experienceScript{spec: spec, program: program, verified: verified}
	if quote := line.travelQuote(); quote != nil {
		lesson.quote = *quote
	}
	return lesson
}

func (w *World) experienceScriptUsable(s *experienceScript) bool {
	if !w.experienceLearningEnabled() || s.residentFailures >= 2 || !w.now().Before(s.verified.Add(experienceScriptLifetime)) {
		return false
	}
	p := w.aiActors.scripts[s.spec.Source]
	return p != nil && p.Unavailable == "" && s.spec.SourceVersion == flightLessonVersion(p)
}

type featherHistory struct {
	FeatherPriceConflict string `json:"featherPriceConflict,omitempty"`
	FeatherNeedsRecheck  string `json:"featherNeedsRecheck,omitempty"`
	PriorFeatherFlight   string `json:"priorSameFeatherPurchaseAndFlight,omitempty"`
}

// A previous flight is evidence about this purchase only. The current
// script independently established its own destination, budget and return
// path before asking. Never infer that the two quests are interchangeable.
func (w *World) featherHistoryFor(e *entity, line supplyLine) featherHistory {
	var facts featherHistory
	if !w.experienceLearningEnabled() || line.category != supplyItem || line.need != 1 || line.count != 1 || line.shop == nil || line.shop.floor != e.floor || line.good.def == nil || !strings.HasPrefix(line.item.Name, "feather:") {
		return facts
	}
	// Different sources may disagree. Keep each category independent of
	// iteration order and never expose a stale price or source identity.
	for _, lesson := range w.experienceScripts {
		s := lesson.spec
		if s.Floor != e.floor || s.X != line.shop.x || s.Y != line.shop.y || s.Item != line.good.def.ID || line.item.Name != "feather:"+strconv.Itoa(s.Destination) {
			continue
		}
		if !w.experienceScriptUsable(lesson) {
			facts.FeatherNeedsRecheck = "有待重新验证的同柜台羽毛记录，不可作为购买依据。"
			continue
		}
		if s.Price != line.good.price {
			facts.FeatherPriceConflict = "有同柜台羽毛历史价格与现价冲突，仅以本次柜台报价为准。"
			continue
		}
		if current, ok := w.experienceScriptOrder(s); ok && current.shop == line.shop {
			facts.PriorFeatherFlight = "历史记录中，曾在同一柜台按相同报价购入一张相同羽毛，飞抵目的地并完成当时的脚本。当前背包仍缺一张。"
		}
	}
	return facts
}

// Render evidence categories only. Historical prices, identities and model
// text never enter the player's remedy or change the native purchase offer.
func (facts assistHelpFacts) playerFeatherNote() string {
	if facts.TravelQuote == nil {
		return ""
	}
	var notes []string
	if facts.Reference != nil {
		for _, section := range facts.Reference.Sections {
			notes = append(notes, strings.TrimSuffix(section.Text, "。"))
		}
	}
	if facts.PriorFeatherFlight != "" {
		notes = append(notes, "居民曾按现价购票并飞抵该地图")
	}
	if facts.FeatherPriceConflict != "" {
		notes = append(notes, "另有不同价格的记录，请以柜台现价为准")
	}
	if facts.ForumFeatherUse != "" {
		notes = append(notes, facts.ForumFeatherUse)
	}
	if facts.ForumFareWarning != "" {
		notes = append(notes, facts.ForumFareWarning)
	}
	if facts.FeatherNeedsRecheck != "" {
		notes = append(notes, "部分记录待复验")
	}
	if len(notes) == 0 {
		return ""
	}
	return "。" + strings.Join(notes, "。") + "。"
}

func (w *World) experienceScriptEntry(e *entity, s *experienceScript) proto.AssistScript {
	spec := s.spec
	program := &s.program
	entry := proto.AssistScript{ID: program.ID, Title: program.Title, Category: program.Category,
		Native: true, Contract: program.Contract.Evidence, Purpose: program.Purpose,
		Steps:      []string{"在" + w.assistFloorName(spec.Floor) + "前往原生商店柜台", "重验所需羽毛、背包空位与已确认报价后购买"},
		GoldBudget: spec.Price, MaterialIDs: []int{spec.Item}}
	if def := w.game.Items[spec.Item]; def != nil {
		entry.Produces = []string{def.Name + "（前往" + w.assistFloorName(spec.Destination) + "）×1"}
	}
	if !w.experienceScriptUsable(s) {
		entry.Reason = "经验已过期、试用失败或原脚本版本已变化，等待重新验证"
		return entry
	}
	line, ok := w.experienceScriptOrder(spec)
	switch {
	case !ok:
		entry.Reason = "商店或报价已变化，等待重新验证"
	case e.floor != spec.Floor:
		entry.Reason = "请先前往" + w.assistFloorName(spec.Floor)
	case w.contractItemCount(e, line.item) > 0:
		entry.Reason = "已经持有前往该地的羽毛"
	default:
		if missing := w.contractShortfalls(e, program.Requirements()); len(missing) > 0 {
			entry.Reason = describeShortfalls(missing)
		}
	}
	return entry
}

func (w *World) experienceScriptByID(id string) *experienceScript {
	if !w.experienceLearningEnabled() || !strings.HasPrefix(id, "experience-supply-") {
		return nil
	}
	for _, s := range w.experienceScripts {
		if s.program.ID == id {
			return s
		}
	}
	return nil
}

func (w *World) startExperienceSupply(e *entity, task *playerAssistTask, command proto.AssistTaskControl) assistTaskResult {
	s := task.experienceScript
	entry := w.experienceScriptEntry(e, s)
	if entry.Reason != "" {
		return task.rejectStart(e, assistReasonUnavailable, entry.Reason)
	}
	if !command.ConfirmGold || command.GoldLimit != s.spec.Price || !sameIntSet(command.ConfirmItems, entry.MaterialIDs) {
		return task.rejectStart(e, assistReasonConfirmation, "请确认本版脚本的羽毛和石币报价")
	}
	line, _ := w.experienceScriptOrder(s.spec)
	task.goldRemaining = s.spec.Price
	task.care = &playerAssistCare{kind: careSupply, started: w.now(), supply: &playerAssistSupply{lines: []supplyLine{line}}}
	return assistTaskResult{}
}

// Planner-issued supply orders enter through the shared executor too. A
// missing explicit source can be traced only to one active native checkpoint.
func (w *World) experienceSupplySource(e *entity, line supplyLine) *activities.Script {
	ledger := e.aiActor.resident.workLedger
	if ledger == nil || ledger.fromPreviousLife(e) {
		return nil
	}
	var program *activities.Script
	for i := range ledger.Blocked {
		block := &ledger.Blocked[i]
		checkpoint := block.checkpoint
		if checkpoint == nil || !block.blocked(w.now()) || block.NeedItem != line.item || block.NeedCount != line.need {
			continue
		}
		p := w.aiActors.scripts[block.Bid.Script]
		if !checkpoint.valid(e, p, w.now()) {
			continue
		}
		if program != nil {
			return nil
		}
		program = p
	}
	return program
}

// Residents select a verified version after their ordinary preparation
// independently selected the same shop, item, quote and permitted budget.
func (w *World) startResidentExperienceSupply(e *entity, p *activities.Script, supply *playerAssistSupply, goal string) bool {
	line := supply.lines[0]
	if line.count != 1 || line.need != 1 || line.shop.floor != e.floor {
		return false
	}
	for _, s := range w.experienceScripts {
		spec := s.spec
		if spec.Source != p.ID || spec.Floor != e.floor || spec.X != line.shop.x || spec.Y != line.shop.y ||
			spec.Item != line.good.def.ID || spec.Price != line.good.price {
			continue
		}
		if !w.experienceScriptUsable(s) || spec.Price > w.residentDiscretionaryGold(e) {
			continue
		}
		command := proto.AssistTaskControl{ID: s.program.ID, ConfirmGold: true, GoldLimit: spec.Price, ConfirmItems: []int{spec.Item}}
		if run, _ := w.holdResidentAssist(e, command, s.program.Title); run != nil {
			run.task.care.supply.lines[0].stockProgram = line.stockProgram
			run.task.care.supply.lines[0].ledgerOrder = line.ledgerOrder
			run.task.care.supply.lines[0].paidBagOrder = line.paidBagOrder
			run.task.care.supply.lines[0].freightResume = line.freightResume
			run.task.care.supply.lines[0].freightReceipt = line.freightReceipt
			run.task.care.supply.onBought = supply.onBought
			run.task.care.supply.onFail = supply.onFail
			e.aiActor.goal = goal
			return true
		}
	}
	return false
}

// Only the native checkout result is evidence about this lesson. An
// interrupted walk, changed quote or failed precondition is not a trial.
func (w *World) noteExperienceCheckout(s *experienceScript, e *entity, paid bool) {
	counts := &w.experienceUsage.Player
	if isResident(e) {
		counts = &w.experienceUsage.Resident
	}
	if paid {
		counts.Purchased++
		s.purchases++
		if isResident(e) {
			s.residentFailures = 0
		}
		return
	}
	counts.Rejected++
	s.failures++
	if isResident(e) {
		s.residentFailures++
	}
}

// EnableExperienceScripts is called during world setup, before the loop.
func (w *World) EnableExperienceScripts() {
	if w.experienceScriptsEnabled {
		return
	}
	w.experienceScriptsEnabled = true
	w.loadFlightLessons()
}

// An unsupported local purchase can be investigated by the planner. The
// suggestion is a diagnostic only and has no executable script ID.
type experienceAssistSuggestion struct {
	Source             string
	Floor, Destination int
	Reproduce, Verify  string
}

func (w *World) experienceSuggestion(e *entity, source string, gap scriptShortfall) (experienceAssistSuggestion, bool) {
	destination, feather := strings.CutPrefix(gap.Item.Name, "feather:")
	to, err := strconv.Atoi(destination)
	if !w.experienceLearningEnabled() || gap.Kind != shortfallItem || !feather || err != nil ||
		w.game.Floors[to] == nil || gap.Need != 1 || w.contractItemCount(e, gap.Item) > 0 {
		return experienceAssistSuggestion{}, false
	}
	_, canBuy := w.itemRemedy(e, gap, w.residentRemedySource(e))
	if canBuy {
		return experienceAssistSuggestion{}, false
	}
	return experienceAssistSuggestion{Source: source, Floor: e.floor, Destination: to,
		Reproduce: "在当前地图、背包没有目的地羽毛时启动原脚本，确认现有补给无法提供可支付的来源。",
		Verify:    "在隔离环境验证商店或取回路径、背包和预算；实际取得羽毛并推进原步骤后再发布。"}, true
}
