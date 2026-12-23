package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// Public stage facts only. Never send a learned trace, author, NPC dialogue
// or a ledger title. A prior exchange is evidence, not current permission.
type questKnowledge struct {
	JOT           *JOTStopFact   `json:"jot,omitempty"`
	Storage       *storageStatus `json:"storage,omitempty"`
	SceneryLevel  int            `json:"sceneryLevel,omitempty"`
	SceneryFloor  int            `json:"sceneryFloor,omitempty"`
	Dark          *darkKnowledge `json:"dark,omitempty"`
	Caves         *caveKnowledge `json:"caves,omitempty"`
	Quest         string         `json:"quest"`
	Phase         string         `json:"phase"`
	Next          string         `json:"next"`
	Level         int            `json:"level"`
	RequiredLevel int            `json:"requiredLevel"`
	FreeBag       int            `json:"freeBag"`
	NeedFree      int            `json:"requiredFreeBag"`
	Jade          int            `json:"ritualJade"`
	Need          int            `json:"requiredJade"`
	PastExchange  bool           `json:"observedSameStageExchange,omitempty"`
}

// 居民脚本攻略 §成人礼, flows.json and jaruga/event/event04_{1,2}.
// The messenger requires NOWEV=4 AND no jade, not merely fewer than 15.
func (w *World) questKnowledgeFor(e *entity, id string) *questKnowledge {
	if e.inv == nil {
		return nil
	}
	name := strings.TrimPrefix(id, playerQuestPrefix)
	if playerQuestPrefix+name == mineID {
		a := w.mineEntry(e)
		k := &questKnowledge{Quest: a.Title, Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
		if w.hasItem(e, 2474) {
			k.Phase, k.Next = "done", "已持有采石鉴定书"
			return k
		}
		k.NeedFree, _ = w.mineRequirements(e)
		k.Phase, k.Next = "collect", a.Steps[0]+"。"+miningSpaceGuide
		if k.NeedFree == 0 {
			k.Phase, k.Next = "submit", a.Steps[1]
		}
		if a.Reason != "" {
			k.Phase, k.Next = "unconfirmed", a.Reason+"。"+k.Next
		}
		return k
	}
	if name == kugaVisitID {
		name = kugaPlan
	}
	if name == skyQuest || name == darkTrialQuest || skyWalk(name) {
		if skyWalk(name) && w.importedAssistRoutes[name].script == nil {
			return nil
		}
		_, k := w.skyGuide(e)
		return k
	}
	if sealWalk(name) {
		if w.importedAssistRoutes[name].script == nil {
			return nil
		}
		_, k := w.sealGuide(e)
		return k
	}
	if name == flowerDeparture {
		name = shellFlowerPlan
	}
	if name == shellFlowerPlan && e.assistTask == nil {
		if hint := w.northFlowerHint(e); hint != "" {
			return &questKnowledge{Quest: residentShellFlowerScript.Title, Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "prepare", Next: hint + "交出贝壳后需重新取得才能进入英雄岛。"}
		}
	}
	if name == sotDReturnGate {
		p := w.importedAssistRoutes[name].program
		if p == nil || p.Unavailable != "" || !w.sotDWalkAllowed(e, name) {
			return nil
		}
		live := e.assistTask != nil && e.assistTask.start.ID == name || isResident(e) && e.aiActor.resident.script != nil && e.aiActor.resident.script.entryID == name
		if !live && e.floor != fishingVillage {
			return nil
		}
		return &questKnowledge{Quest: "萨岛环岛 D · 渔村重返查罕关前", Phase: "route", Next: "保留第十一站检查石，步行到阿布七层（29,40），向北挑战查罕。胜利后在（29,37）继续前往盗贼洞窟，不要重新报名。", Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	}
	if name == sotApproach && w.sotApproachReady() {
		return &questKnowledge{Quest: sotApproachTitle, Phase: "route", Next: sotApproachHint, Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	}
	if abuVisitWalk(name) {
		for _, route := range w.withAbuVisits(nil) {
			if route.ID != name || w.importedAssistRoutes[name].program == nil {
				continue
			}
			return &questKnowledge{Quest: "阿布之泉", Phase: "route", Next: route.Title + " " + w.abuHint(e, name), Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
		}
		return nil
	}
	if wellWalk(name) {
		if w.importedAssistRoutes[name].program == nil {
			return nil
		}
		step := "从卡坦村经水井免费步行至商人。"
		if name == wellReturnID {
			step = "从商人旁步行返回卡坦。"
		}
		return &questKnowledge{Quest: "迷幻洞窟", Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "route", Next: step + w.wellHint(e)}
	}
	if sceneryLevel(name) != 0 {
		return w.sceneryKnowledge(e, name)
	}
	if shinzoGuideID(name) {
		return w.shinzoKnowledge(e, name)
	}
	if full := playerQuestPrefix + name; full == dragonReturnID || dragonChoice(full) != nil {
		return w.dragonKnowledge(e, full)
	}
	if strings.HasPrefix(name, "sot-") {
		return w.sotKnowledge(e, playerQuestPrefix+name)
	}
	if full := playerQuestPrefix + name; full == jotA || full == jotB {
		return w.jotKnowledge(e, full)
	}
	if playerQuestPrefix+name == gemsID {
		return w.gemKnowledge(e)
	}
	if name == "ranch-blue" {
		return w.ranchKnowledge(e, nil)
	}
	if heroGuidePlan(name) || classicGuidePlan(name) {
		return w.activityKnowledge(e, name)
	}
	switch name {
	case "meng-cave":
		if t := e.assistTask; t != nil && t.start.ID == mengID && t.meng != nil {
			return w.mengKnowledge(e, proto.AssistScript{Title: t.plan.Title})
		}
		return w.mengKnowledge(e, w.mengEntry(e))
	case "sadon":
		a, p := w.sadonEntry(e)
		return w.sadonKnowledge(e, a, p)
	case "samugir-store":
		return w.samugirStoreKnowledge(e, w.samugirStoreEntry(e))
	case "marju-approach":
		return w.marjuApproachKnowledge(e)
	case princessTraining, princessEscort, princessKidd, princessRing, lovePower, loveHeart, krakenPlan, kugaPlan, saltPlan, "forestry-permit", foobaPlan, foobaFatherPlan, marlonFlightID:
		return w.activityKnowledge(e, name)
	case "cedar-bracelet":
		return w.cedarKnowledge(e, nil)
	}
	if name == "jan-family" {
		return w.janKnowledge(e, nil)
	}
	if playerQuestPrefix+name == haroID {
		return w.haroKnowledge(e)
	}
	if name == "goaya-mail" {
		return w.mailKnowledge(e)
	}
	if darkKnowledgeID(name) {
		if name != darkChainID && name != residentRebirthScript.ID && e.pets != nil && hasMatureMarefia(e) {
			return &questKnowledge{Quest: "漆黑洞窟 · 宠物转生", Phase: "pet-approach", Level: e.char.Level, RequiredLevel: transMinLevel, FreeBag: w.freeBagSlots(e), Next: w.petCaveAdvice(e)}
		}
		return w.darkKnowledgeFor(e)
	}
	if name != "adult-rite" {
		if id == caveCampaignID {
			return w.caveKnowledgeFor(e, activities.Plan{})
		}
		for _, p := range caveCampaignPlans {
			if name == p.ID {
				return w.caveKnowledgeFor(e, p)
			}
		}
		return nil
	}
	p, ok := playerAssistPlan(playerQuestPrefix + "adult-rite")
	if !ok {
		return nil
	}
	k := &questKnowledge{Quest: p.Title, Level: e.char.Level, RequiredLevel: p.Level, FreeBag: w.freeBagSlots(e), Jade: w.exBagEntries(e, p.Item), Need: p.Quantity}
	switch {
	case e.eventDone(p.Event):
		k.Phase, k.Next = "done", "已完成，核对四大精灵洞窟进度"
		return k
	case k.Jade > 0 && !e.eventNow(p.Event):
		k.Phase, k.Next = "unconfirmed", "已有仪玉但缺少成人礼接取记录，保留仪玉并核对任务进度"
		return k
	case k.Jade >= p.Quantity:
		k.Phase = "submit"
	case k.Jade > 0:
		k.Phase, k.Next = "partial", "仪玉不足且使者不能重复发放，保留仪玉并交回核对"
		return k
	case !e.eventNow(p.Event):
		k.Phase = "accept"
	default:
		k.Phase = "collect"
	}
	for _, s := range p.Stage {
		if s.Phase != k.Phase {
			continue
		}
		k.Next, k.NeedFree = s.Title, s.FreeBag
		k.PastExchange = w.observedQuestExchange(p, activities.Step{Phase: s.Phase, Task: s.Title, Target: s.Target})
		return k
	}
	return nil
}

func (w *World) observedQuestExchange(p activities.Plan, step activities.Step) bool {
	ref, ok := learnedActivityForStep(p, step)
	if !ok {
		return false
	}
	for _, r := range w.learnedJourneys {
		if r.Activity != nil && !r.Guard && *r.Activity == ref {
			return true
		}
		for _, leg := range r.Workflow {
			if leg.Action == ref {
				return true
			}
		}
	}
	return false
}

// Imported multi-command scripts have no activityID. Only bind reviewed
// quest entries, never a title or destination.
// These aliases supply context only and must not select an execution plan.
func importedQuestGuide(id string) string {
	if skyWalk(id) || sealWalk(id) || wellWalk(id) || id == sotDReturnGate {
		return id
	}
	if shinzoGuideID(id) || sceneryLevel(id) != 0 {
		return id
	}
	switch id {
	case "assa-2a151398db0c", "assa-16f84ffaed51":
		return caveCampaignID
	case "assa-b56fcaf57f55": // Wind harp, events 41 and 42
		return "genou-cave"
	case "assa-32f1609ed750":
		return darkChainID
	case "assa-114cadd8aeaf":
		return "ruri-cave"
	case "assa-d0e242f3bb75":
		return "shinku-cave"
	case "assa-77ca1d09d63c", "assa-3143e36e1501", "assa-935237e0480d":
		return "hekisei-cave"
	}
	return ""
}

func (run *residentScriptRun) questGuideID() string {
	if run.activityID != "" {
		return run.activityID
	}
	if darkKnowledgeID(run.entryID) {
		return run.entryID
	}
	id := importedQuestGuide(run.entryID)
	if id != caveCampaignID {
		return id
	}
	// A legacy campaign can enter a different cave than the native planner
	// would pick. Keep its innermost reviewed stage across transport calls.
	if guide := campaignFrameGuide(run.script); guide != "" {
		return guide
	}
	for i := len(run.stack) - 1; i >= 0; i-- {
		if guide := campaignFrameGuide(run.stack[i].script); guide != "" {
			return guide
		}
	}
	return id
}

func campaignFrameGuide(p *activities.Script) string {
	if p == nil {
		return ""
	}
	switch p.ID {
	case "assa-1c76024fa10f":
		return "genou-cave"
	case "assa-07330a6304a9":
		return "ruri-cave"
	case "assa-fb7fb4b839f0":
		return "shinku-cave"
	}
	switch id := importedQuestGuide(p.ID); id {
	case "genou-cave", "ruri-cave", "shinku-cave", "hekisei-cave":
		return id
	}
	return ""
}

func (w *World) currentQuestKnowledge(e *entity) *questKnowledge {
	if t := e.assistTask; t != nil && t.start.ID == mmKatanApproach && (t.state == "running" || t.state == "paused") {
		return w.katanApproachKnowledge(e)
	}

	if t := e.assistTask; t != nil && (t.start.ID == compassWalk || t.start.ID == giiruFirst || t.start.ID == giiruSecond) {
		return w.giiruRunningKnowledge(e, t)
	}
	if t := e.assistTask; t != nil && (skyWalk(t.start.ID) || sealWalk(t.start.ID) || t.start.ID == sotApproach || abuVisitWalk(t.start.ID) || wellWalk(t.start.ID) || t.rebirth != nil || t.mine != nil || t.caveCampaign || t.plan.ID != "" || t.shinzoGuide() != "" || t.sceneryGuide() != "") {
		return w.assistQuestKnowledge(e, t)
	}
	r := e.aiActor.resident
	if r.sharedAssist == nil && e.assistTask == nil && r.script == nil && r.intent.Goal == "pet" && w.now().Before(r.intent.Until) {
		if b := residentSelectedBid(r.intent); b.marefiaLeg == mmKatanApproach && b.trainee != nil {
			if pet, leg := w.residentMarefiaLeg(e); leg == mmKatanApproach && pet == b.trainee {
				return w.katanApproachKnowledge(e)
			}
		}
	}
	if r.marlon != nil || r.marlonPrep != nil || residentSelectedBid(r.intent).Quest == marlonQuest {
		if k := w.residentSouthKnowledge(e); k != nil {
			return k
		}
	}
	if run := r.script; run != nil {
		if id := run.questGuideID(); id != "" {
			return w.questKnowledgeFor(e, id)
		}
	}
	if r.sharedAssist == nil && e.assistTask == nil && residentSelectedBid(r.intent).Quest == flowerDeparture && w.northFlowerReady(e) && (w.planFlowerDeparture(e).value > 0 || e.floor == 2000 && w.hasItem(e, 13061)) {
		return w.questKnowledgeFor(e, flowerDeparture)
	}
	if l := r.workLedger; w.residentLedgerMode() == residentLedgerOn && l != nil && l.Life == e.char.ID && l.Ended == nil {
		bid := l.current.Bid
		id := importedQuestGuide(bid.Script)
		if bid.Script == caveCampaignID || darkKnowledgeID(bid.Script) {
			id = bid.Script
		} else if id == "" {
			id = bid.Quest
		}
		// A new decision can precede end-of-tick ledger settlement. Only
		// attach a guide while the same script and objective are still live.
		if id != "" {
			current := w.residentCurrentWork(e)
			if current.Key != "" && current.Key == l.current.Key && current.Bid.Script == bid.Script && current.Bid.Quest == bid.Quest {
				if k := w.questKnowledgeFor(e, id); k != nil {
					return k
				}
				return w.residentGiiruKnowledge(e)
			}
		}
	}
	if e.floor == 1200 && e.eventDone(9) && r.script == nil && r.sharedAssist == nil && e.assistTask == nil && r.lastScript == mengID && w.now().Before(r.lastScriptUntil) && (r.intent.Goal == "" || !w.now().Before(r.intent.Until) || residentSelectedBid(r.intent).Quest == mengID) {
		return w.questKnowledgeFor(e, mengID)
	}
	if r.script == nil && r.sharedAssist == nil && e.assistTask == nil && e.floor >= 32001 && e.floor <= spiritKingFloor && e.char.Level >= transMinLevel && e.char.Trans < transMax {
		return w.questKnowledgeFor(e, darkChainID)
	}
	if e.floor == adultRiteHall && e.eventNow(4) && !e.eventDone(4) {
		return w.questKnowledgeFor(e, "adult-rite")
	}
	if k := w.residentSouthKnowledge(e); k != nil {
		return k
	}
	if k := w.residentGiiruKnowledge(e); k != nil {
		return k
	}
	return w.residentNorthKnowledge(e)
}

func (k questKnowledge) summary() string {
	if k.Dark != nil && k.Dark.GuardianStop != "" && k.Phase == "prepare" {
		return k.Dark.GuardianStop + " 转生前还需核对以下条件。" + k.Next
	}
	if k.Dark != nil || k.SceneryLevel > 0 {
		return k.Next
	}
	if k.Caves != nil {
		return k.caveSummary()
	}
	if k.Phase == "done" || k.Phase == "partial" || k.Phase == "unconfirmed" {
		return k.Next
	}
	if k.Level < k.RequiredLevel {
		return fmt.Sprintf("%s脚本要求 %d 级，当前 %d 级。", k.Quest, k.RequiredLevel, k.Level)
	}
	if k.FreeBag < k.NeedFree {
		return fmt.Sprintf("%s前需 %d 格背包空位，当前 %d 格，还差 %d 格。", k.Next, k.NeedFree, k.FreeBag, k.NeedFree-k.FreeBag)
	}
	return k.Next + "。"
}

// Only the live task can establish catch provenance. A ledger reference
// can recover the durable certificate but never authorize a pet exchange.
func (w *World) ranchKnowledge(e *entity, task *playerAssistTask) *questKnowledge {
	if e.inv == nil || e.pets == nil {
		return nil
	}
	var t *ranchTrip
	if task == nil {
		t = w.newRanchTrip(e)
	} else {
		t = task.ranch
	}
	k := &questKnowledge{Quest: ranchTitle, Level: e.char.Level, RequiredLevel: 30, FreeBag: w.freeBagSlots(e), Phase: "unconfirmed"}
	if task != nil && !w.now().Before(t.until) {
		k.Next = "牧场打工超时，请保留宠物和证明，核对进度"
		return k
	}
	if gap := w.ranchGap(e, t); gap != "" {
		k.Next = gap
		return k
	}
	blue := w.countItem(e, 2596) > 0
	switch {
	case t.entering && e.floor == 20401:
		k.Phase, k.Next = "flight", "交回信后核对卡鲁它那村羽毛，单人或集体一根，飞抵后步行入场"
	case t.entering && e.floor != 201:
		k.Phase, k.Next = "enter", "从卡鲁它那村南门步行至牧场"
	case t.certified && blue:
		k.Phase, k.Next = "settle", "保留蓝手环，向牧场主人交调查证明书领 450 石币，无需再抓宠"
	case t.certified:
		k.Phase, k.Next = "restore", "保留调查证明书，凭打工介绍信找材料洞窟管理员补领蓝手环，无需再抓宠"
	case t.offered:
		k.Next = "换证尚未完成，保留宠物，核对确认窗口和实际进度"
	case t.caught != nil:
		k.Phase, k.Next = "exchange", "带本轮捕获的克克洛斯返回牧场，核对栏位后再确认换证"
	case w.countItem(e, 2593) == 0:
		k.Phase, k.Next = "letter", "向牧场主人领取打工介绍信，预留一个宠物空位"
	case !blue:
		k.Phase, k.Next = "ring", "找长男进入材料洞窟，凭打工介绍信领取蓝手环"
	case w.ranchCaptureUnsafe(e, task):
		k.Next = "捕捉区域有风险或缺少补给，先撤回"
	default:
		k.Phase, k.Next = "capture", "凭蓝手环上楼，到捕捉区（27,20）捕获一只 25 至 27 级克克洛斯"
	}
	return k
}

// mailStage only returns engine-authored text. Never forward a dialogue
// result or the free-form detail attached to a paused task.
func (w *World) mailKnowledge(e *entity) *questKnowledge {
	k := &questKnowledge{Quest: "哥亚山送信", Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "unconfirmed"}
	p, reason := w.mailStage(e)
	if reason != "" {
		k.Next = reason
		if e.eventDone(8) {
			k.Phase = "done"
		}
		return k
	}
	if !w.mailReady() {
		k.Next = "哥亚山楼梯或送信对话已变化，请核对路线"
		return k
	}
	step := mailStages[p]
	k.Phase, k.Next, k.NeedFree = step.phase, step.next, step.free
	if n := w.mailPickup(e); n > 0 {
		k.NeedFree += n
		k.Next = fmt.Sprintf("先到卡鲁它那村（71,97）找玛丽娜丝的商人免费领取 %d 枚贝壳，再%s", n, step.next)
	}
	k.Next += "，保留贝壳"
	return k
}

// Requote the trip from the current bag. The Goaya quote already subtracts
// the outbound feather, even when both flights use the same item ID.
func (w *World) janKnowledge(e *entity, task *playerAssistTask) *questKnowledge {
	if e.inv == nil {
		return nil
	}
	a, p := w.janEntry(e)
	k := &questKnowledge{Quest: a.Title, Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "unconfirmed", Next: a.Reason}
	if e.eventDone(21) {
		k.Phase, k.Next = "done", "已向吉德交信"
		return k
	}
	if a.Reason != "" {
		if e.floor == 20401 && !e.eventDone(8) && !e.eventNow(20) && !e.eventDone(20) && e.party == nil {
			k.Next = "从哥亚山一层出发请先交回信，也可自行到奇喀喀村开始"
		}
		return k
	}
	departure := w.janDepartureFloor(e)
	from := departure != 0
	if task != nil {
		j := task.jan
		if j.phase != p || j.departureFloor != departure || from && !w.janDepartureMatches(e, task, a, p) {
			k.Next = "请重新核对强恩任务进度和去返程羽毛"
			return k
		}
		if j.challenged && (e.floor != 20607 || e.x != 36 || e.y != 31) {
			k.Next = "请先确认山贼挑战结果，未通过时先整备"
			return k
		}
		if !from && p < janFinish && (countIntValue(task.start.ConfirmItems, janTicket(e)) != 1 || a.GoldBudget > task.goldRemaining || isResident(e) && w.residentDiscretionaryGold(e) < a.GoldBudget) {
			k.Next = "返程羽毛或费用已变化，请重新确认"
			return k
		}
	}
	if !from && p < janFinish && !w.janFeatherValid(janTicket(e)) {
		k.Next = "请核对奇喀喀村返程羽毛落点"
		return k
	}
	k.Phase = [...]string{"", "flower", "accept", "ornament", "climb", "daughter", "reward", "letter", "home", "finish"}[p]
	k.Next = janSteps[p]
	if from {
		k.Phase, k.Next = "flight", "去程用一根单人或集体羽毛飞往奇喀喀村"
		if a.GoldBudget == 0 {
			k.Next += "，另有返程羽毛，无需购买"
		}
	}
	if a.GoldBudget > 0 {
		buy := fmt.Sprintf("核对后在奇喀喀村（63,46）花 %d 石币买一根返程羽毛", a.GoldBudget)
		if from {
			k.Next += "，到村后" + buy
		} else {
			k.Next = buy + "，再" + k.Next
		}
	}
	return k
}

// Only reviewed native plans reach this adapter. Use current items and
// landing state, since old event flags may outlive the permit or medicine.
func (w *World) activityKnowledge(e *entity, name string) *questKnowledge {
	plan, ok := playerAssistPlan(playerQuestPrefix + name)
	if !ok {
		return nil
	}
	return w.activityPlanKnowledge(e, plan)
}

func (w *World) activityPlanKnowledge(e *entity, plan activities.Plan) *questKnowledge {
	if e.inv == nil || e.pets == nil {
		return nil
	}
	name := plan.ID
	k := &questKnowledge{Quest: plan.Title, RequiredLevel: plan.Level, Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	if gap := w.dreamGuideGap(e, plan); gap != "" && (name == "dream-light" || !e.eventDone(plan.Event)) {
		k.Phase, k.Next = "unconfirmed", gap
		return k
	}
	if w.nativeActivityComplete(e, plan) {
		k.Phase = "done"
		if heroGuidePlan(name) || classicGuidePlan(name) {
			k.Next = plan.Title + "阶段已完成，无需重复执行"
		}
		switch name {
		case princessTraining:
			k.Next = kiddScript.Purpose
		case princessEscort:
			k.Next = "已领伊蕾丝，练到 50 级再找吉德，交付前请确认宠物栏"
		case princessKidd:
			k.Next = ringScript.Purpose
		case princessRing:
			k.Next = "已持有水魔法戒指"
		case lovePower, loveHeart:
			k.Next = plan.Title + "已完成，手环只能领取一次"
		case krakenPlan:
			k.Next = "已找到小水怪。带上不可思议的贝壳去找水怪克拉肯，交宠前请核对宠位。"
			if e.eventDone(89) {
				k.Next = "已经帮助小水怪回家。"
			}
		case kugaPlan:
			k.Next = w.kugaAfterEigior(e)
		case saltPlan:
			k.Next = "已向比兹打听岩盐。回地城可找沙尔特了解寻药委托，交药前确认哈罗的香草用途。"
			if e.eventDone(87) {
				k.Next = "寻药已完成。先核对采盐证和岩盐，勿重复交香草。"
			}
		case shellFlowerPlan:
			if !w.hasItem(e, 2415) {
				k.Next = w.flowerRecoveryHint(e)
			}
		case "compass-summit":
			k.Next = "已到十楼。本段到此结束，尚未核对是否兑奖"
		case heroWaterStonePlan:
			k.Next = "涛之圣石阶段已完成"
			if e.eventNow(64) && !e.eventDone(64) && !w.hasItem(e, 18557) {
				k.Next += "，四圣石委托仍在进行且未携带涛之圣石，核对寄存后可向米兰达补领"
			}
		case "forestry-permit":
			k.Next = "已领采伐许可证，办证到此结束。英雄岛涛之圣石需要这张证，交给赛尚换手环会消耗它"
		case foobaPlan:
			k.Next = "已有麻痹解药。想换阿萨Lv3鸣子可另选送药给小孩的父亲，会消耗一份解药"
			if w.hasItem(e, 1264) {
				k.Next = "已有阿萨Lv3鸣子和麻痹解药，保留剩余解药，无需重复送药"
			}
		case foobaFatherPlan:
			k.Next = "已有阿萨Lv3鸣子，无需重复送药"
		case marlonFlightID:
			k.Next = "已到奇喀喀村，接下来选第一段找马伦，无需再次用羽毛"
		}
		return k
	}
	if classicGuidePlan(name) {
		return w.classicGuide(e, plan, k)
	}
	step, ok := w.playerActivityStep(e, plan)
	if !ok || step.Blocked != "" {
		k.Phase, k.Next, k.NeedFree = "unconfirmed", step.Blocked, step.BagNeed
		if !ok {
			if heroGuidePlan(name) && name != heroWaterStonePlan {
				k.Next = w.heroGuideGap(e, plan)
				return k
			}
			switch name {
			case heroWaterStonePlan:
				k.Next = "请核对英雄岛前传、四圣石委托和当前所在位置，暂未找到涛之圣石的可行步骤"
			case princessTraining, princessEscort, princessKidd, princessRing, lovePower, loveHeart, kugaPlan, saltPlan:
				k.Next = w.playerAssistUnavailable(e, plan)
			case "forestry-permit":
				k.Next = "请核对采伐委托和所在位置，初次办证从乌鲁力村找樵夫巴尔开始"
			case foobaFatherPlan:
				k.Next = "请核对麻痹解药和所在位置，缺药可先查看逃走的呼拔拔制药任务"
			default:
				k.Next = "请核对任务起点和所需道具"
			}
		}
		if name == foobaPlan {
			progress := w.foobaProgress(e)
			if !strings.HasPrefix(k.Next, progress) {
				k.Next = progress + "。" + k.Next
			}
		}
		return k
	}
	k.Phase, k.Next = step.Phase, step.Task
	if heroGuidePlan(name) {
		k.NeedFree = step.BagNeed
		if k.Phase == "" {
			k.Phase = "progress"
		}
		switch step.Target.NPC {
		case "poru/team03":
			if step.DialogueEvent == 57 && step.DialogueType == "exchange" {
				k.Next += "。会交出任务加美和仙人钓竿，先核对交付对象"
			}
		case "poru/mary01":
			k.Next += "。" + fourGuide
		case "poru/mary12":
			k.Next += "。会消耗对应钥匙，同类只带一把"
		}
	}
	switch name {
	case heroWaterStonePlan:
		if step.PlanID == "forestry-permit" {
			k.Next += "。许可证要留给米兰达，别换手环"
		}
		if step.PlanID == heroWaterStonePlan && step.Phase == "submit" && step.Target.Action == "exchange" {
			k.Next += "。会交出任务宠和对应材料，先核对交付对象"
		}
	case "forestry-permit":
		if step.Target.Action == "feather" {
			switch step.Target.To {
			case 3300:
				k.Phase, k.Next = "departure", "核对乌鲁力村羽毛后出发，另留加加村羽毛送介绍信"
			case 3000:
				k.Phase, k.Next = "delivery", "核对加加村羽毛，保留介绍信交给赛尚领证"
			}
		}
	case foobaPlan:
		k.Next = w.foobaProgress(e) + "。" + step.Task
		if step.Phase != "submit" {
			k.NeedFree = w.foobaSpace(e)
		}
	case marlonFlightID:
		k.Next = "从乌鲁力村或药剂师家用一张奇喀喀羽毛，单人或集体均可。先留一个宠物空位和一个背包空位"
	}
	return k
}

func (w *World) cedarKnowledge(e *entity, task *playerAssistTask) *questKnowledge {
	wood := w.countItem(e, 2468)
	k := &questKnowledge{Quest: "加加伐木", Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "unconfirmed"}
	switch {
	case w.cedarHeroNeedsPermit(e):
		k.Next = "英雄岛涛之圣石还需要采伐许可证，请留证，先不要向赛尚换手环"
	case task != nil && wood < task.cedarWood:
		k.Next = "木材已移出，请重新确认"
	default:
		if gap := w.cedarGap(e, wood); gap != "" {
			k.Next = gap
			return k
		}
		if wood == 14 {
			k.Phase, k.Next = "submit", "到加加村（114,69）找赛尚，交出许可证和 14 份良质的木材换杉的手环和 20000 石币。想去英雄岛请留证"
		} else {
			k.Phase, k.Next, k.NeedFree = "collect", cedarProgress(wood)+"，在加加村外（548,372）原地遇敌", 14-wood
		}
	}
	return k
}

// Rebuild from the same entry as the selector. Neither the reward choice
// nor a previously confirmed flight is permission to take the return trip.
func (w *World) dragonKnowledge(e *entity, id string) *questKnowledge {
	k := &questKnowledge{Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "unconfirmed"}
	if id == dragonReturnID {
		a := w.dragonReturnEntry(e)
		k.Quest, k.Next = a.Title, a.Reason
		if a.Reason == "" {
			k.Phase, k.Next = "return", "已兑换，返程需单独确认消耗一张加加村单人羽毛，不自动购票"
		}
		return k
	}
	d := dragonChoice(id)
	var trip *gemTrip
	if t := e.assistTask; t != nil && t.start.ID == id && t.gems != nil {
		k.Quest = "龙洞任务 · 换" + d.name
		trip = t.gems
		if _, why := w.dragonTripCheck(e, trip); why != "" {
			k.Next = why
			return k
		}
		if trip.legs[0].route.Action == "feather" {
			if _, why := w.dragonTicket(e); why != "" {
				k.Next = why
				return k
			}
		}
	} else {
		a, planned := w.dragonEntry(e, d)
		k.Quest, k.Next = a.Title, a.Reason
		if planned == nil {
			return k
		}
		trip = planned
	}
	var missing []string
	if !w.hasItem(e, 2505) {
		missing = append(missing, "一楼领龙之魅笛")
	}
	for i, site := range dragonSites {
		if !w.hasItem(e, dragonInputs[i]) {
			missing = append(missing, fmt.Sprintf("%d楼找%s之龙取玉", site.floor-20800, site.name))
		}
	}
	k.Phase, k.Next = trip.legs[0].route.Action, trip.legs[0].title
	if k.Phase == "walk" {
		k.Next = "沿本层路线继续"
		if to := trip.legs[0].route.To; to >= 20801 && to <= 20807 {
			k.Next = fmt.Sprintf("前往龙洞%d楼", to-20800)
		} else if to == wuliVillageFloor && e.floor == wuliClinicFloor {
			k.Next = "从乌鲁力医院步行回村，无需羽毛"
		} else if to == 200 {
			k.Next = "从乌鲁力村出发前往龙洞入口"
		}
	}
	k.NeedFree = len(missing)
	if k.NeedFree > 0 {
		k.Next += "。待办：" + strings.Join(missing, "、")
	}
	k.Next += "。七楼交三玉和笛子，三选一换" + d.name
	return k
}

// Active trips retain the confirmed ticket types and the exact corridor.
// Only a fresh start can substitute a different feather for the same village.
func (w *World) gemKnowledge(e *entity) *questKnowledge {
	k := &questKnowledge{Quest: "四宝玉", Phase: "unconfirmed", Level: e.char.Level, RequiredLevel: 60, FreeBag: w.freeBagSlots(e)}
	var trip *gemTrip
	if t := e.assistTask; t != nil && t.start.ID == gemsID && t.gems != nil {
		trip = t.gems
		if k.Next = w.gemTripGap(e, trip); k.Next != "" {
			return k
		}
	} else {
		a, plan := w.gemEntry(e)
		if a.Reason != "" || plan == nil {
			k.Next = a.Reason
			return k
		}
		trip = plan
	}
	n := w.gemScholarNow()
	if n == nil || n.floor != trip.scholar {
		k.Next = "学者位置改变，请重新确认行程"
		return k
	}
	used := map[int]int{}
	for _, leg := range trip.legs {
		if leg.route.Action == "request" && e.eventNow(45) {
			k.Next = "委托已变化，请核对结晶石"
			return k
		}
		if leg.route.Action == "request" || leg.route.Action == "submit" {
			if leg.route.At[0] != n.x || leg.route.At[1] != n.y {
				k.Next = "学者位置变化，请重新确认"
				return k
			}
		}
		if leg.feather == 0 {
			continue
		}
		used[leg.feather]++
		if w.countItem(e, leg.feather) < used[leg.feather] || !playerFeatherFits(e, w.game.Items[leg.feather], leg.route.To) {
			k.Next = "缺少已确认的" + w.assistFloorName(leg.route.To) + "羽毛，请重新确认行程"
			return k
		}
	}
	l := trip.legs[0]
	k.Phase, k.Next = l.route.Action, l.title
	var pending []string
	if !w.hasItem(e, 2764) {
		pending = append(pending, "结晶石")
	}
	for _, site := range gemSites {
		if !w.hasItem(e, site.item) {
			pending = append(pending, site.name+"宝玉")
		}
	}
	k.NeedFree = len(pending)
	if len(pending) > 0 {
		k.Next += "。尚缺" + strings.Join(pending, "、")
	}
	k.Next += "。到" + w.assistFloorName(trip.scholar) + "找学者交四玉和结晶石换月光的手镯"
	return k
}

func (w *World) jotKnowledge(e *entity, id string) *questKnowledge {
	if e.pets == nil {
		return nil
	}
	k := &questKnowledge{Quest: "南岛环岛", Phase: "unconfirmed", Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	var r jotRun
	var budget int
	if t := e.assistTask; t != nil && t.jot != nil {
		if t.start.ID != id {
			return nil
		}
		r = *t.jot
		budget, k.Next = w.jotRunGap(e, t)
		if k.Next != "" {
			return k
		}
		if r.fly && (!jotPendingFlight(r.branch, r.next, e.floor, e.x, e.y) || len(r.flights) == 0 || !w.jotTicketValid(r.flights[0])) {
			k.Next = "请在答题点重新确认返村羽毛"
			return k
		}
		if r.buy && preferredQuestFeather(e, 13063, 13043) >= 0 {
			r.buy = false
		}
		if r.buy && e.floor != 3000 {
			k.Next = "请回加加村补货"
			return k
		}
		if !r.fly && !r.buy {
			stop := jotRoutes[r.branch][r.next]
			floor := stop.floor
			if r.point < len(stop.path) {
				floor = stop.path[r.point].floor
			}
			if floor != e.floor {
				k.Next = "已离开环岛路线，请按任务石重新开始"
				return k
			}
		}
		if k.Next = w.jotPreparation(e, r, budget, ""); k.Next != "" {
			return k
		}
	} else {
		entry, planned := w.jotEntry(e)
		if entry.ID != id {
			return nil
		}
		if entry.Reason != "" {
			k.Next = entry.Reason
			return k
		}
		r, budget = planned, entry.GoldBudget
	}
	if e.aiActor != nil && budget > w.residentDiscretionaryGold(e) {
		k.Next = "扣除保留资金后不足以支付羽毛补货费用，请先补足可用石币"
		return k
	}
	k.Quest += " · " + []string{"A", "B"}[r.branch]
	k.NeedFree = r.slots()
	station := jotFact(r.branch, r.next)
	k.JOT = &station
	k.Phase, k.Next = "route", w.jotProgressText(r)
	if r.fly {
		kind := "单人"
		if r.flights[0] == 13043 {
			kind = "集体"
		}
		k.Phase, k.Next = "flight", "先用加加村"+kind+"羽毛返村，再前往"+k.Next
	} else if r.buy {
		k.Phase, k.Next = "restock", "先在加加村补一根单人羽毛，再前往"+k.Next
	}
	if budget > 0 {
		k.Next += fmt.Sprintf("。剩余行程含备用需补买 %d 根，共 %d 石币", budget/jotPrice, budget)
	}
	return k
}

// Use native station facts only. The script title contains the answer.
func (w *World) sotKnowledge(e *entity, id string) *questKnowledge {
	if e.pets == nil {
		return nil
	}
	b, n := sotProgress(e)
	k := &questKnowledge{Quest: "萨岛环岛 " + []string{"C", "D"}[b], Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "unconfirmed"}
	t := e.assistTask
	live := t != nil && t.sot && t.start.ID == id
	if n < 0 {
		k.Next = "请先整理重复的萨岛检查石"
		return k
	}
	if isSOTPurchase(id) {
		a := w.sotReturnEntry(e)
		if a.ID != id || live && (t.goldRemaining != sotReturnPrice || e.window != nil || !t.sotHadGroup && w.sotReturnGroup(e, sotShop(n, e.floor))) {
			k.Next = "请重新核对检查石、已有羽毛和补购条件"
			return k
		}
		spec := sotShop(n, e.floor)
		k.Phase, k.NeedFree = "purchase", 1
		k.Next = a.Progress + fmt.Sprintf("第 %d 段在%s向%s补买一张单人羽毛需 %d 石币，保留检查石", n, spec.village, spec.name, a.GoldBudget)
		return k
	}
	a := w.sotEntry(e)
	if id == sotCHotelOnly {
		a = w.sotCHotelOnlyEntry(e)
	}
	if a.ID != id {
		if !live {
			return nil
		}
		k.Next = "分线或检查石已变，请刷新萨岛环岛"
		return k
	}
	if a.Reason != "" {
		k.Next = a.Progress + "。" + a.Reason
		return k
	}
	if live && !sameIntSet(t.start.ConfirmItems, a.MaterialIDs) {
		k.Next = "羽毛或检查石已变，请重新核对"
		return k
	}
	k.Next = a.Progress
	switch {
	case len(a.MaterialIDs) > 1:
		k.Phase = "flight"
		f := sotFlightFor(b, n, a.MaterialIDs[1])
		kind := "单人"
		if a.MaterialIDs[1] == f.group {
			kind = "集体"
		}
		k.Next += "。本段先用一张" + f.name + kind + "羽毛"
		if b == 0 && n == 9 && f.floor == 1000 {
			k.Next += "。" + sotCLastFareHint
		}
	case n == 0:
		k.Phase, k.NeedFree = "signup", 1
		k.Next += "。报名领取检查石。" + sotBranchHint
	case n == 13:
		k.Phase = "prize"
		k.Next += "。留一格宠栏，交最后一颗检查石领奖"
	default:
		k.Phase = "station"
		k.Next += "。按当前检查石完成本站，勿重新报名"
		if b == 0 && n == 1 {
			k.Next += "。" + w.sotCPrizeHint(e)
		}
	}
	return k
}
