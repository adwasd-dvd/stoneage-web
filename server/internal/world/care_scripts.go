package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// Village care scripts (#530 phase 3): the clinic visit and the stylist's
// charm treatment, which raises every pet's loyalty through the native
// formula. Players start them from the assist panel and residents start
// them through the shared executor's internal entry. Both run the same
// steps below.

type careKind int

const (
	careClinic careKind = iota + 1
	careCharm
	careSupply // the village resupply script (supply_scripts.go)
)

// careMaxRun ends a care script that has not finished in this time. A
// visit from the outskirts door takes about a minute.
const careMaxRun = 10 * time.Minute

var clinicCareScript = activities.Script{
	ID: "native-village-clinic", Title: "回村医院治疗", Category: "补给",
	Purpose:    "从村里、医院或村外门口 18 格内走进本村医院，免费回复全部宠物，并在已确认的诊费内请护士回复耐久和气力。诊费不够时宠物仍会回复，但只要人物耐久或气力没有回满，脚本就以“额度不足”结束。",
	RunMinutes: 5, Code: [][]string{{"village_clinic"}},
	Contract: &activities.ScriptContract{
		Status:   activities.ContractPending,
		Evidence: "诊费按护士的原生报价（等级 × 每级价钱），宠物回复免费；居民从治疗储备支付。人物耐久和气力只有付了诊费才回满：额度不足时宠物照常回复，脚本以 insufficient_budget 结束并写明缺耐久还是气力，不算完成。居民按自己的预算规则只在值得时付气力，只核对耐久",
		Consumes: activities.ContractConsumes{Minutes: 5},
		Produces: activities.ContractProduces{CharHPPercent: 100, Pet: &activities.ContractPet{HPPercent: 100}},
	},
}

var charmCareScript = activities.Script{
	ID: "native-charm-recovery", Title: "找美容师提高魅力（提宠物忠诚）", Category: "养宠",
	Purpose:    "走到本村医院的美容师处，按原生报价每次提高 5 点魅力。魅力越高，宠物忠诚越高。",
	RunMinutes: 5, Code: [][]string{{"charm_recovery"}},
	Contract: &activities.ScriptContract{
		Status:   activities.ContractPending,
		Evidence: "每次费用为等级 × 10 × (魅力 ÷ 3) × (转生 + 1)，只在已确认的石币额度内支付",
		Requires: activities.ContractRequires{Gold: 1},
		Consumes: activities.ContractConsumes{Minutes: 5},
		Produces: activities.ContractProduces{Charm: 5},
	},
}

var careScripts = []*activities.Script{&clinicCareScript, &charmCareScript, &villageSupplyScript}

type playerAssistCare struct {
	kind    careKind
	circuit *aiResidentCircuit
	side    int
	started time.Time
	front   bool // approach the stylist from the tile it faces
	visits  int
	spent   int
	treated bool
	purpose string // resident: why the charm is worth buying
	supply  *playerAssistSupply
}

func careScriptKind(id string) careKind {
	switch id {
	case clinicCareScript.ID:
		return careClinic
	case charmCareScript.ID:
		return careCharm
	case villageSupplyScript.ID:
		return careSupply
	}
	return 0
}

func careScriptFor(kind careKind) *activities.Script {
	switch kind {
	case careCharm:
		return &charmCareScript
	case careSupply:
		return &villageSupplyScript
	}
	return &clinicCareScript
}

// careCircuit is the village the script serves: a resident's own village,
// or for a player the village whose house, square or clinic they stand in,
// or whose outskirts door is within 18 tiles.
func (w *World) careCircuit(e *entity) (*aiResidentCircuit, int) {
	if e.aiActor != nil && e.aiActor.resident != nil {
		r := e.aiActor.resident
		return r.circuit, r.doorOffset
	}
	for _, c := range []*aiResidentCircuit{w.fishingResidentCircuit(), &samugirCircuit} {
		if e.floor == c.homeFloor || e.floor == c.villageFloor || e.floor == c.clinicFloor {
			return c, 0
		}
	}
	for _, c := range []*aiResidentCircuit{w.fishingResidentCircuit(), &samugirCircuit} {
		if _, reason := careApproach(e, c, 0); e.floor == fishingOutskirts && reason == "" {
			return c, 0
		}
	}
	return nil, 0
}

func (w *World) careNurse(c *aiResidentCircuit) *entity {
	var nurse *entity
	for _, n := range w.floors[c.clinicFloor] {
		if n.npc != nil && n.npc.Function == "WindowHealer" && !n.hidden() &&
			(nurse == nil || chebyshevPoint(n, c.nurse) < chebyshevPoint(nurse, c.nurse)) {
			nurse = n
		}
	}
	return nurse
}

func chebyshevPoint(n *entity, p aiWaypoint) int {
	return max(abs(n.x-p.x), abs(n.y-p.y))
}

func (w *World) careStylist(c *aiResidentCircuit) *entity {
	var stylist *entity
	for _, n := range w.floors[c.clinicFloor] {
		if n.npc != nil && n.npc.Function == "Charm" && !n.hidden() && (stylist == nil || n.id < stylist.id) {
			stylist = n
		}
	}
	return stylist
}

// careApproach is the leg toward the clinic from where the character
// stands: leave the house, come in from the outskirts door or enter the
// clinic from the square.
func careApproach(e *entity, c *aiResidentCircuit, side int) (aiWaypoint, string) {
	switch e.floor {
	case c.homeFloor:
		return c.leaveHome[side], ""
	case c.villageFloor:
		return c.enterClinic[side], ""
	case fishingOutskirts:
		door := c.returnVillage[side]
		if door.exitFloor == c.villageFloor && max(abs(e.x-door.x), abs(e.y-door.y)) <= 18 {
			return door, ""
		}
	}
	return aiWaypoint{}, "请先回到村里或医院，再运行这个脚本"
}

// careStartBlock is the reason the script cannot start for this character
// now, or "".
func (w *World) careStartBlock(e *entity, kind careKind) string {
	c, side := w.careCircuit(e)
	if c == nil {
		return "请先回到渔村或萨姆吉尔村，再运行这个脚本"
	}
	if e.floor != c.clinicFloor {
		if _, reason := careApproach(e, c, side); reason != "" {
			return reason
		}
	}
	switch kind {
	case careClinic:
		if w.careNurse(c) == nil {
			return "本村医院没有可用的护士"
		}
		if e.aiActor == nil && !w.residentNeedsClinic(e) {
			return "人物和宠物都不需要治疗"
		}
	case careCharm:
		if w.careStylist(c) == nil {
			return "本村医院没有美容师"
		}
		if e.char.Charm >= 100 {
			return "魅力已满"
		}
	}
	return ""
}

// careGoldQuote is the native price of the visit: the nurse's fee for the
// HP and MP missing now, or the stylist's fees up to full charm.
func (w *World) careGoldQuote(e *entity, kind careKind) int {
	c, _ := w.careCircuit(e)
	if c == nil {
		return 0
	}
	if kind == careClinic {
		nurse := w.careNurse(c)
		if nurse == nil {
			return 0
		}
		hp, mp := w.maxHPMP(e)
		return healerCost(e, nurse, e.char.HP >= 0 && e.char.HP < hp, e.char.MP < mp)
	}
	probe := e.char
	total := 0
	for probe.Charm < 100 {
		total += charmCost(&probe)
		probe.Charm = min(100, probe.Charm+5)
	}
	return total
}

func (w *World) playerCareEntry(e *entity, kind careKind) proto.AssistScript {
	script := careScriptFor(kind)
	entry := proto.AssistScript{ID: script.ID, Title: script.Title, Category: script.Category, Purpose: script.Purpose,
		Native: true, Contract: "契约" + script.Contract.Status}
	entry.Steps = []string{"从房子、村里或村外门口 18 格内走进本村医院"}
	if kind == careClinic {
		entry.Steps = append(entry.Steps, "免费回复全部宠物", "按原生报价请护士回复耐久和气力；未确认诊费或额度不够时，人物耐久或气力不回复，脚本以“额度不足”结束")
	} else {
		entry.Steps = append(entry.Steps, "向美容师支付原生费用，每次魅力 +5", "魅力满 100 或已确认的额度用完时结束")
	}
	entry.GoldBudget = min(w.careGoldQuote(e, kind), e.char.Gold)
	entry.Reason = w.careStartBlock(e, kind)
	if kind == careCharm && entry.Reason == "" {
		fee := charmCost(&e.char)
		if e.char.Gold < fee {
			entry.Reason = fmt.Sprintf("美容一次需要 %d 石币，还缺 %d 石币", fee, fee-e.char.Gold)
			entry.GoldBudget = 0
		}
	}
	if entry.Reason != "" {
		entry.Missing = []string{entry.Reason}
	}
	return entry
}

func (w *World) startCareTask(e *entity, task *playerAssistTask, kind careKind, command proto.AssistTaskControl) assistTaskResult {
	if kind == careSupply {
		return w.startSupplyTask(e, task, command)
	}
	if reason := w.careStartBlock(e, kind); reason != "" {
		return task.rejectStart(e, assistReasonUnavailable, reason)
	}
	c, side := w.careCircuit(e)
	task.care = &playerAssistCare{kind: kind, circuit: c, side: side, started: w.now()}
	if command.ConfirmGold {
		task.goldRemaining = max(0, min(command.GoldLimit, e.char.Gold))
	}
	if kind == careCharm && min(task.goldRemaining, e.char.Gold) < charmCost(&e.char) {
		return task.rejectStart(e, assistReasonBudget, fmt.Sprintf("美容一次需要 %d 石币，请确认费用后再运行", charmCost(&e.char)))
	}
	return assistTaskResult{}
}

func (w *World) stepPlayerAssistCare(e *entity, task *playerAssistTask) {
	care := task.care
	if care.kind == careSupply {
		w.stepCareSupply(e, task)
		return
	}
	c := care.circuit
	if e.floor != c.clinicFloor {
		goal, reason := careApproach(e, c, care.side)
		if reason != "" {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, reason)
			return
		}
		task.sendStatus(e, "running", "前往本村医院", false)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, Action: "care"}, goal)
		return
	}
	if care.kind == careClinic {
		w.stepCareClinic(e, task)
	} else {
		w.stepCareCharm(e, task)
	}
}

func (w *World) stepCareClinic(e *entity, task *playerAssistTask) {
	c := task.care.circuit
	nurse := w.careNurse(c)
	if nurse == nil {
		w.finishPlayerAssistTask(e, "stopped", "本村医院没有可用的护士")
		return
	}
	goal := c.nurse
	if !goal.reached(e.x, e.y) {
		task.sendStatus(e, "running", "走到护士身边", false)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, Action: "care"}, goal)
		return
	}
	// What the visit owes. A player's run promises full HP and MP. A
	// resident keeps its own rule for what is worth treating
	// (residentClinicNeeds); MP it does not need is left alone by choice.
	// Hurt pets are always owed: the nurse heals them for free.
	maxHP, maxMP := w.maxHPMP(e)
	resident := e.aiActor != nil && e.aiActor.resident != nil
	needHP, needMP := e.char.HP >= 0 && e.char.HP < maxHP, e.char.MP < maxMP
	mpShort := needMP
	if resident {
		needHP, needMP = w.residentClinicNeeds(e)
	}
	// Capture the decision before HP treatment can change the balance.
	reservedMP := resident && needMP && w.residentReservesMPFee(e, nurse)
	petsWereHurt := w.petsHurt(e)
	gold, mp := e.char.Gold, e.char.MP
	if resident {
		// Fees follow the resident's own budget rule and come from the
		// treatment reserve.
		w.residentClinic(e)
		if w.petsHurt(e) && nearDialogueNPC(e, nurse) && chebyshev(e, nurse) <= healerRange(nurse) {
			// The free pet recovery (menu line 6) costs nothing, so the
			// script takes it for every resident, as it does for a player.
			w.face(e, nurse)
			w.healerReply(e, nurse, healStart, 0, "6")
			e.window = nil
			w.recordAIProfile(e.aiActor, "补给", "在医院使用免费宠物回复")
		}
	} else {
		task.goldRemaining -= w.playerClinicTreatment(e, nurse, task.goldRemaining)
	}
	task.care.treated, task.care.spent = true, gold-e.char.Gold
	// The end state says what was actually restored, and the run is done
	// only when nothing owed is left.
	hpLeft := needHP && e.char.HP >= 0 && e.char.HP < maxHP
	mpLeft := needMP && e.char.MP < maxMP
	petsLeft := w.petsHurt(e)
	var restored []string
	if needHP && !hpLeft {
		restored = append(restored, "耐久")
	}
	if e.char.MP > mp {
		restored = append(restored, "气力")
	}
	pets := ""
	switch {
	case petsLeft:
		pets = "宠物未回复"
	case petsWereHurt:
		pets = "宠物已回复"
	}
	if hpLeft || mpLeft {
		missing := "耐久"
		switch {
		case hpLeft && mpLeft:
			missing = "耐久和气力"
		case mpLeft:
			missing = "气力"
		}
		if pets != "" {
			pets += "；"
		}
		if len(restored) > 0 {
			pets += "人物" + strings.Join(restored, "和") + "已回复；"
		}
		task.reason = assistReasonBudget
		fee := healerCost(e, nurse, hpLeft, mpLeft)
		reason := "超出已确认的额度或现有石币，未回复"
		if resident {
			switch {
			case fee > e.char.Gold:
				reason = fmt.Sprintf("，还差 %d 石币，未回复", fee-e.char.Gold)
			case reservedMP && mpLeft && !hpLeft:
				reason = "，为保留补给金暂缓回复气力"
			default:
				reason = "，本次未完成治疗"
			}
		}
		w.finishPlayerAssistTask(e, "stopped", fmt.Sprintf("%s人物%s的诊费 %d 石币%s", pets, missing, fee, reason))
		return
	}
	if petsLeft {
		task.reason = assistReasonFailed
		w.finishPlayerAssistTask(e, "stopped", "护士没有回复宠物")
		return
	}
	if pets != "" {
		restored = append(restored, "宠物")
	}
	detail := "已到医院，没有需要回复的项目"
	if len(restored) > 0 {
		detail = "已在医院回复" + strings.Join(restored, "、")
	}
	if task.care.spent > 0 {
		detail += fmt.Sprintf("，实付 %d 石币", task.care.spent)
	}
	if mpShort && e.char.MP < maxMP {
		detail += "；气力未满，按居民的预算规则不补"
	}
	w.finishPlayerAssistTask(e, "done", detail)
}

// playerClinicTreatment heals what the confirmed budget covers and the pets
// for free. It returns the fee paid.
func (w *World) playerClinicTreatment(e, nurse *entity, budget int) int {
	if !nearDialogueNPC(e, nurse) || chebyshev(e, nurse) > healerRange(nurse) {
		return 0
	}
	hp, mp := w.maxHPMP(e)
	health, energy := e.char.HP >= 0 && e.char.HP < hp, e.char.MP < mp
	gold := e.char.Gold
	e.captureResidentNPC()
	defer func() { e.window, e.residentNPC = nil, nil }()
	w.face(e, nurse)
	type option struct {
		seq          int
		health, mana bool
	}
	var options []option
	if health && energy {
		options = append(options, option{healAll, true, true})
	}
	if health {
		options = append(options, option{healHP, true, false})
	}
	if energy {
		options = append(options, option{healMP, false, true})
	}
	for _, o := range options {
		if cost := healerCost(e, nurse, o.health, o.mana); cost <= min(budget, e.char.Gold) {
			w.healerReply(e, nurse, o.seq, BtnYes, "")
			break
		}
	}
	if w.petsHurt(e) {
		w.healerReply(e, nurse, healStart, 0, "6")
	}
	return gold - e.char.Gold
}

func (w *World) stepCareCharm(e *entity, task *playerAssistTask) {
	care := task.care
	stylist := w.careStylist(care.circuit)
	if stylist == nil {
		w.finishPlayerAssistTask(e, "stopped", "本村医院没有美容师")
		return
	}
	resident := e.aiActor != nil && e.aiActor.resident != nil
	purpose := ""
	if resident {
		// Re-check the purpose before each paid visit, like the planner
		// that started the script.
		if purpose = w.residentCharmPurpose(e); purpose == "" {
			w.finishPlayerAssistTask(e, "done", w.careCharmSummary(care, "魅力已够用"))
			return
		}
		care.purpose = purpose
	}
	if e.char.Charm >= 100 {
		w.finishPlayerAssistTask(e, "done", w.careCharmSummary(care, "魅力已满"))
		return
	}
	if cost := charmCost(&e.char); cost > min(task.goldRemaining, e.char.Gold) {
		if care.visits > 0 {
			w.finishPlayerAssistTask(e, "done", w.careCharmSummary(care, "已确认的额度用完"))
			return
		}
		w.pausePlayerAssistTaskFor(e, assistReasonBudget, fmt.Sprintf("美容一次需要 %d 石币，已确认额度不足", cost))
		return
	}
	goal := aiWaypoint{x: stylist.x, y: stylist.y, radius: 1}
	if care.front {
		goal = charmNPCGoal(stylist)
	}
	if !goal.reached(e.x, e.y) {
		task.sendStatus(e, "running", "走到美容师身边", false)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, Action: "charm-pet"}, goal)
		return
	}
	charm := e.char.Charm
	spent, reason := w.buyActivityPracticeCharm(e, stylist, task.goldRemaining)
	if reason != "" {
		if !care.front {
			// The stylist may face a different tile. Approach from the
			// NPC's public interaction side before opening the window.
			care.front = true
			task.path, task.hasRoute = nil, false
			return
		}
		w.pausePlayerAssistTask(e, reason)
		return
	}
	task.goldRemaining -= spent
	care.visits++
	care.spent += spent
	task.sendStatus(e, "running", fmt.Sprintf("魅力 %d → %d", charm, e.char.Charm), false)
	if resident {
		e.aiActor.goal = purpose
		w.recordAIProfile(e.aiActor, "养宠准备", fmt.Sprintf("%s · 在%s实付%d石币，魅力 %d → %d", purpose, stylist.name, spent, charm, e.char.Charm))
		w.saveAIActor(e)
	}
	task.retryAt = w.now().Add(700 * time.Millisecond)
}

func (w *World) careCharmSummary(care *playerAssistCare, why string) string {
	if care.visits == 0 {
		return why
	}
	return fmt.Sprintf("%s · 美容 %d 次，实付 %d 石币", why, care.visits, care.spent)
}
