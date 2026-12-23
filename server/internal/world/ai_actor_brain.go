package world

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const (
	aiPlanInterval = 90 * time.Second
	aiTalkInterval = 3 * time.Second
	aiModelWindow  = 10 * time.Minute
)

//go:embed resident_training_guide.txt
var residentTrainingGuide string

// AIActorPlanPrompt is shared by live planning and model comparisons.
var AIActorPlanPrompt = "你是石器村庄的冒险者。只用游戏中能看到的状态、亲历结果和公开攻略。按目前角色阶段、风险、实际耗时和个人偏好选择。比较奖励对自己现有装备、战宠和阶段任务的边际价值，扣掉跑路、训练、捕捉运气、加工耗材和失败的机会成本。攻略的宠物成长是参考值，成长实测优先；同类装备宠物可以比较任务、捕捉、交易或合成。goal 从 observation.options 中选：train 沿用练级点、explore 试路线、rest 回村补给、team 找人合作、quest 推任务、craft 做装备、market 处理旧货、freight 运货、forage 打猎攒补给、help 帮人、pet 养宠抓宠、script 使用具体脚本、build 分配能力点。生计观察有截止时间。reviewPoints 是本观察期净分，reviewShortfall 是补给和还款还缺的石币。total 是扣掉兑换支出后的净行为分。每天 4 轮定时淘汰：净分为负的居民和排名末位的居民结束当前生涯，由新角色接替。先补足资金缺口，同时选有实测收益或能减少战败的行动。耐久低于四分之一先休整。留足诊费和待还本金，再用可支配石币购置有实际用处的装备。缺钱时优先卖多余的肉和旧货，或在身体状况允许时接有利润的送货活。用简短中文告诉自己为何这么选。输出 JSON 对象，包含 goal 和 reason。\n" + residentGuide + "\n" + residentTrainingGuide + "\n" + residentRiskAndGrowthGuide

const residentRiskAndGrowthGuide = "petForecasts 提供当前培养阶段的宠物裸装成长预测。按同一个实际 level 比较 at120 或 at140 的攻防敏与 HP；限级宠的实际 level 可能较低，预测值只能用于长期培养。出战和赶路仍看当前耐久、忠诚、战力和任务条件。" +
	"有战损的 PvE 中人物倒下会扣魅力，出战宠会损失忠诚；主人打自己的宠物、宠物倒下、人物或宠物被击飞都可能扣忠诚。宠物自行逃离可扣主人魅力。人员或宠物逃跑、倒下、击飞应分别核对战报。" +
	"赶路优先启用减少野怪；单人纯赶路可以对无关野怪使用脚本的自动逃跑；有队伍时，先考虑逃跑会使队伍散开。在目标练级点、刷任务掉落或练宠时处理目标遭遇；风险过高则补给、撤退或改组队。原生守关、玩家对战和禁逃地图仍由原生规则处理。"

const residentStallPlanPrompt = "诊断石器村庄居民的当前卡点。根据队伍、耐久、战宠、物品、预算和任务阶段，从 stall.skills 和已核实动作里找下一步。输出简短中文 JSON，goal、reason、diagnosis 均为单个字符串。reason 用一句话说明下一步和预期结果。diagnosis 在同一句中概述关键失败和复查条件。已有数值只引用影响判断的部分。"

func residentStallInstructions(facts *residentStallFacts) string {
	instructions := residentStallPlanPrompt + "\n" + residentRiskAndGrowthGuide
	instructions += "\nstall.attempts 是各排查方向最近一次实际结果。stall.assistChecks 给出原生步骤、所需道具或阻塞原因。优先推进当前卡点，任务目录里的其他任务只在能解除此阻塞时考虑。以本服原生结果为准；同编号地图可能分成不连通区域，未知入口不能当作可执行路线。携带任务物品或货物时须保留并核查原生撤离。goal 从 options 中选当前可执行的一项。optionsExhausted 为假时，检查是否还有不同方向可以通过原生手段查证，有则指出具体检查；已有失败且条件未变时不要重试。没有可行动作时留空，写明复查所需的新证据或条件。需要修正时给 proposal，kind 可用 rule、script、issue、knowledge 或 skill，change 写最小改动，acceptance 写验证方法。knowledge 或 skill 另填 scope（适用条件）和 evidence（原生结果或已核实检查）。"
	if facts.WaitCap != nil {
		instructions += "\nwaitCap 是同一原因已等待的分钟数，以及已试过的补救和替代活动。这些都没有解除等待；不要重复已试且条件未变的做法，指出新的可执行方向，或给出 proposal。"
	}
	if facts.RecentTraining != nil {
		instructions += "\nrecentTraining 是上一段实际结算，结合当前路线和状态检查是否仍适用。"
	}
	if facts.TrainingChecks != nil {
		instructions += "\ntrainingChecks 给出当前训练、补练和出战检查。travelBudget 是路线预算；passesBasicBattleChecks 只说明基础出战条件；recoveryPractice 是补足原路线的准备，blocked 给出阻塞。protectedWalkingTrial 是已核实可保任务物往返的试练：needsPetClinic 为真时先治疗再复查，否则在常规练级路线不可用时优先考虑这条短试练。缺少这个结果时，不能仅凭攻略认定可以带任务物往返。阿布的洞窟可按实战选楼，1 楼怪 20–22，6 楼 28–30。共享经验时，人物、在场战宠与乘骑中的宠物按最低等级折算。比较实际经验、战损、补给与往返时间。petAcquisition 给出宠物栏和寄放空位、现地逛摊限制及少量正在出售的报价；先核对购买限制，再考虑长期成长。"
	}
	if facts.BattleRisk != nil {
		instructions += "\nbattleRisk 给出当前地图遇敌或当前战斗的逃跑策略，以及每种结果对基础魅力和战宠忠诚修正值的单项变化。普通倒下和击飞分别计算。忠诚修正值会和魅力一起影响最终显示忠诚。自动逃跑策略仍需遇敌时由服务端复核，无法保证逃跑成功。"
	}
	if facts.AssistAction != "" {
		instructions += "\n如果适合立即推进任务，可把 stall.assistAction 的原值写入 assistId，执行该原生任务一步。其他步骤只作为诊断资料。"
	}
	return instructions
}

// AIActorTellPrompt describes the tactics available to the current speaker.
func AIActorTellPrompt(leader bool) string {
	prompt := "用简短口语中文扮演眼前这位冒险者，像在游戏里发一两句聊天。只说观察到的情况。输出 JSON 对象，reply 是台词。"
	if !leader {
		return prompt + "说话的人没有指挥权限，tactic 留空。"
	}
	return prompt + "这是你的队长。只有收到明确的战术要求才设置 tactic，允许 focus（跟随队长当前攻击的目标）、defend（自己和宠物防御）、support（有回复道具时优先照顾受伤队长）或 balanced（自由配合）。没道具时不要答应已经治疗。"
}

type AIActorBrain struct {
	model     DialogueModel
	decisions chan struct{}
	chats     chan struct{}
	// Model budget (#608); access is serialized by decisions across all lines.
	planningCalls             [aiModelSharedCalls]time.Time
	stallCalls, exchangeCalls [aiModelReservedCalls]time.Time
	stallReviews              map[residentStallKey]time.Time
	guide                     []residentGuideExcerpt
	travelGuideIndex          travelGuideIndex
	marefiaGuide              []MarefiaFact
	materialGuide             map[int]materialSource
	eggUses                   map[string]string
}

// NewActorBrain shares the configured model while giving background planning a
// separate budget from interactive dialogue. Reuse the brain across game lines.
func (d *AIDialogue) NewActorBrain() *AIActorBrain {
	return &AIActorBrain{model: d.model, decisions: make(chan struct{}, 1), chats: make(chan struct{}, 1)}
}

func (w *World) UseAIActorBrain(brain *AIActorBrain) {
	w.aiActors.brain = brain
}

type actorDecision struct {
	Goal      string `json:"goal"`
	Tactic    string `json:"tactic"`
	Reply     string `json:"reply"`
	Reason    string `json:"reason"`
	Diagnosis string `json:"diagnosis"`
	AssistID  string `json:"assistId"`
	Proposal  *struct {
		Kind       string `json:"kind"`
		Scope      string `json:"scope"`
		Evidence   string `json:"evidence"`
		Change     string `json:"change"`
		Acceptance string `json:"acceptance"`
	} `json:"proposal"`
}

type actorObservation struct {
	Name          string                 `json:"name"`
	Role          string                 `json:"role"`
	PlayStyle     string                 `json:"playStyle,omitempty"`
	Personality   *residentPersonality   `json:"personality,omitempty"`
	Map           string                 `json:"map"`
	Level         int                    `json:"level"`
	Health        int                    `json:"healthPercent"`
	Energy        int                    `json:"energyPercent"`
	Position      [2]int                 `json:"position"`
	Stats         [4]int                 `json:"vitalStrengthToughnessSpeed"`
	Element       [4]int                 `json:"earthWaterFireWind"`
	Points        int                    `json:"unspentPoints"`
	Mount         string                 `json:"mount,omitempty"`
	Defeats       int                    `json:"consecutiveDefeats,omitempty"`
	Returning     bool                   `json:"returningToVillage,omitempty"`
	Reason        string                 `json:"event,omitempty"`
	Gold          int                    `json:"gold"`
	CashReserve   int                    `json:"clinicCashReserve,omitempty"`
	Debt          int                    `json:"debtPrincipal,omitempty"`
	Spendable     int                    `json:"discretionaryGold"`
	Pet           string                 `json:"pet,omitempty"`
	Goal          string                 `json:"goal,omitempty"`
	Career        *residentCareer        `json:"career,omitempty"`
	ResidentState *residentDecisionState `json:"residentDecisionState,omitempty"`
	ScoredOptions *[13]residentBid       `json:"scoredOptions,omitempty"`
	Tactic        string                 `json:"tactic,omitempty"`
	Training      bool                   `json:"trainingAreaNearby"`
	Companion     bool                   `json:"companion"`
	CanHealAlly   bool                   `json:"canHealAlly"`
	Message       string                 `json:"message,omitempty"`
	Speaker       string                 `json:"speaker,omitempty"`
	Previous      [2]string              `json:"previousExchange,omitzero"`
	Options       []string               `json:"options,omitempty"`
	RecentXP      float64                `json:"recentExperiencePerMinute,omitempty"`
	BagKeyItems   []string               `json:"keyItems,omitempty"`
	BagSlots      int                    `json:"bagSlots"`
	BagFree       int                    `json:"bagFree"`
	Stall         *residentStallFacts    `json:"stall,omitempty"`
	Equipment     []string               `json:"equipment,omitempty"`
	Guide         []residentGuideExcerpt `json:"publicGuideExcerpts,omitempty"`
	ActiveScript  *residentScriptBrief   `json:"activeScript,omitempty"`
	NearbyScripts []residentScriptBrief  `json:"nearbyScripts,omitempty"`
	Decision      *residentDecisionFacts `json:"decision,omitempty"`

	QuestKnowledge *questKnowledge `json:"questKnowledge,omitempty"`
	// Ledger is the resident's work ledger (#615), sent only when it is on.
	Ledger            *residentWorkLedgerBrief     `json:"ledger,omitempty"`
	LedgerPlanGaps    []residentLedgerPlanGapBrief `json:"ledgerPlanGaps,omitempty"`
	LedgerPlanFacts   *residentLedgerPlanningFacts `json:"ledgerPlanFacts,omitempty"`
	LedgerPlanFailure string                       `json:"ledgerPlanFailure,omitempty"`
}

func (w *World) actorObservation(e *entity) actorObservation {
	p := e.aiActor
	hp, mp := w.maxHPMP(e)
	health := 100
	if e.char.HP >= 0 && hp > 0 {
		health = min(100, e.char.HP*100/hp)
	}
	o := actorObservation{Name: e.name, Role: p.role, Level: e.char.Level, Health: health, Gold: e.char.Gold,
		Goal: p.goal, Tactic: p.tactic, Companion: p.owner != nil}
	o.Energy = max(0, min(100, e.char.MP*100/max(mp, 1)))
	o.Position = [2]int{e.x, e.y}
	o.Stats = [4]int{e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex}
	o.Element = [4]int{e.char.Earth, e.char.Water, e.char.Fire, e.char.Wind}
	o.Points = e.char.Points
	o.BagSlots, o.BagFree = data.BagSlots, w.freeBagSlots(e)
	if r := p.resident; r != nil {
		o.QuestKnowledge = w.currentQuestKnowledge(e)
		o.PlayStyle = r.disposition.Style
		personality := r.disposition.Personality
		o.Personality = &personality
		o.ActiveScript, o.NearbyScripts = w.residentScriptContext(e)
		o.Defeats, o.Returning = r.defeats, r.returning
		o.CashReserve, o.Debt = w.residentCashReserve(e), r.credit.Principal
		o.Spendable = max(0, o.Gold-o.CashReserve-o.Debt)
		career := w.residentCareer(e)
		o.Career = &career
		state := w.residentDecisionState(e)
		o.ResidentState, o.ScoredOptions = &state, r.intent.Ranking
		o.Training = r.trainingSteps > 0 || r.training.measured
	}
	if floor := w.game.Floors[e.floor]; floor != nil {
		o.Map = floor.Name
	}
	if i := e.pets.Battle; i >= 0 && e.pets.Pets[i] != nil {
		o.Pet = fmt.Sprintf("%s（%d 级）", e.pets.Pets[i].Name, e.pets.Pets[i].Level)
	}
	if i := e.pets.Ride; i >= 0 && e.pets.Pets[i] != nil {
		o.Mount = fmt.Sprintf("%s（%d 级）", e.pets.Pets[i].Name, e.pets.Pets[i].Level)
	}
	o.CanHealAlly = w.recoveryItemSlot(e) >= 0
	return o
}

func (p *aiActorProfile) takeModelCall(now time.Time) bool {
	if now.Sub(p.modelCalls[0]) < aiModelWindow && !p.modelCalls[0].IsZero() {
		return false
	}
	copy(p.modelCalls[:], p.modelCalls[1:])
	p.modelCalls[len(p.modelCalls)-1] = now
	return true
}

func (w *World) planAIActor(e *entity, reason string) bool {
	return w.planAIActorWithStall(e, reason, residentStall{})
}

func (w *World) planAIActorWithStall(e *entity, reason string, stall residentStall) bool {
	p, brain := e.aiActor, w.aiActors.brain
	if brain == nil || p.planning || w.now().Before(p.nextPlan) {
		return false
	}
	activityReview := strings.HasPrefix(reason, "任务排查｜")
	var offer *personalOffer
	if reason == personalReview && stall.count == 0 {
		offer = w.offerPersonalPlan(e)
		if offer == nil || len(offer.observation.Options) < 2 {
			return false
		}
	}
	var ticket *activityReviewTicket
	if r := p.resident; activityReview && r != nil {
		// Interpreter failures share the prefix, but survive script exit and
		// have no native ticket. Only revalidate the matching native episode.
		if a := r.activityReview; a != nil && a.label == reason {
			if a.sent || !w.reviewStillCurrent(e, a) {
				if r.review == reason {
					r.review = ""
				}
				if !a.sent {
					r.activityReview = nil
				}
				return false
			}
			ticket = a
		}
	}
	var history *residentScriptReview
	if r := p.resident; activityReview && ticket == nil && r != nil && r.scriptReview != nil && r.scriptReview.Event == reason {
		history = r.scriptReview
		if history.life != e.char.ID || history.trans != e.char.Trans {
			r.scriptReview = nil
			if r.review == reason {
				r.review = ""
			}
			return false
		}
	}
	select {
	case brain.decisions <- struct{}{}:
	default:
		return false
	}
	now := w.now()
	if stall.count > 0 && now.Before(brain.stallReviews[stall.key]) {
		p.resident.stall.nextReview = brain.stallReviews[stall.key]
		<-brain.decisions
		return false
	}
	pool, kind := aiModelPoolShared, aiModelKindPlanning
	if stall.count > 0 {
		pool, kind = aiModelPoolStall, aiModelKindStall
	}
	if oldest, full := brain.modelBudgetFull(now, pool); full {
		p.nextPlan = oldest.Add(aiModelWindow)
		<-brain.decisions
		return false
	}
	if !p.takeModelCall(now) {
		<-brain.decisions
		return false
	}
	brain.spendModelBudget(now, pool)
	w.aiActors.modelUsage.call(now, kind)
	if stall.count > 0 {
		if brain.stallReviews == nil {
			brain.stallReviews = make(map[residentStallKey]time.Time)
		}
		for key, until := range brain.stallReviews {
			if !now.Before(until) {
				delete(brain.stallReviews, key)
			}
		}
		brain.stallReviews[stall.key] = now.Add(residentStallReviewGap)
		w.aiActors.stallModelDecisions++
	}
	p.planning = true
	p.nextPlan = now.Add(aiPlanInterval)
	floor := e.floor
	var input actorObservation
	if history == nil {
		input = w.actorObservation(e)
		input.Reason = reason
	}
	var currentIntent residentIntent
	if history != nil {
		p.resident.scriptReview = nil
	} else if p.resident != nil && w.aiActors.adaptiveTraining {
		currentIntent = p.resident.intent
		w.aiActors.modelDecisions++
		input.Options = w.residentOptions(e)
		if currentIntent.Ranking != nil {
			input.Options = input.Options[:0]
			for _, bid := range currentIntent.Ranking {
				if bid.Goal != "" {
					input.Options = append(input.Options, bid.Goal)
				}
			}
		}
		input.RecentXP = p.resident.training.rate
		for slot, item := range e.inv {
			if item == nil {
				continue
			}
			if slot < data.EquipSlots {
				input.Equipment = append(input.Equipment, w.itemName(item))
			} else if len(input.BagKeyItems) < 12 {
				input.BagKeyItems = append(input.BagKeyItems, fmt.Sprintf("%s×%d", w.itemName(item), item.count()))
			}
		}
	} else {
		input.Options = []string{"train", "explore", "rest"}
	}
	instructions := AIActorPlanPrompt
	if ticket != nil {
		ticket.sent = true
		w.aiActors.activityReviews.Requested++
		// Reviews may originate outside an interpreter run. Never substitute
		// an unrelated ledger objective for the blocked activity.
		input.QuestKnowledge = w.questKnowledgeFor(e, ticket.guideID())
	}
	if stall.count > 0 {
		input.Stall = w.residentStallFacts(e, stall)
		instructions = residentStallInstructions(input.Stall)
	}
	if activityReview {
		instructions += "\n这次是脚本卡关。根据 event、角色状态和公开资料，提出一个最可能缺少的条件，或一个可验证的原生替代步骤与成功条件，放入 diagnosis。区分角色准备不足和脚本指令有错。资料不足就写明。goal 选择在排查时居民可以继续做的事。"
		instructions += "\nevent 中的地图和坐标记录的是卡关当时。map 和 position 是居民此刻的位置，居民可能已经离开现场。分析故障以 event 的位置为准。"
	}
	go func() {
		defer func() { <-brain.decisions }()
		ctx, usage := WithDialogueTokenUsage(w.aiContext)
		var d actorDecision
		if offer != nil {
			d = askActorModel(WithLedgerChoices(ctx, offer.observation.Options), brain, PersonalInstructions, offer.observation)
		} else if history != nil {
			d = askActorModel(ctx, brain, "仅排查已结束的脚本。根据失败现场及本服任务条件，返回 JSON 对象，diagnosis 为一条可核实的中文原因。证据不足请说明，不建议处置宠物或物品。", history)
		} else {
			d = w.askAIActor(ctx, brain, instructions, input)
		}
		if w.aiContext.Err() != nil {
			return
		}
		w.post(func() {
			w.aiActors.modelUsage.tokens(w.now(), kind, usage)
			if stall.count > 0 && usage.Reported {
				w.aiActors.stallModelMetered++
				w.aiActors.stallModelInput += usage.Input
				w.aiActors.stallModelOutput += usage.Output
			}
			if p.entity != e {
				return
			}
			p.planning = false
			if offer != nil {
				p.personalWait = time.Time{}
				if w.applyPersonalPlan(offer, d.Goal) && d.Goal != "keep" {
					w.aiActors.acceptedModelDecisions++
				}
				return
			}
			if history != nil && (p.resident == nil || history.life != e.char.ID || history.trans != e.char.Trans) {
				return
			}
			if activityReview {
				// The model can still choose a scored goal. For protected
				// exchanges retain only the verified rule, even on late replies.
				if history != nil && history.protected || ticket != nil && ticket.conditions.protectedHandIn {
					if ticket != nil {
						d.Reason = "交付暂停，先核对任务宠和材料。" + ticket.blocked
					}
					if strings.TrimSpace(d.Diagnosis) != "" {
						d.Diagnosis = "本服交付保护生效，未采用模型处置建议"
					}
				}
				if diagnosis := []rune(strings.Join(strings.Fields(d.Diagnosis), " ")); len(diagnosis) > 0 {
					if ticket != nil {
						w.aiActors.activityReviews.Diagnosed++
					}
					w.recordAIProfile(p, "任务排查", reason+" · "+string(diagnosis[:min(160, len(diagnosis))]))
					w.saveAIActor(e)
				}
			}
			if history != nil {
				return
			}
			if stall.count > 0 {
				if a := stall.waitReceipt; a != nil {
					_, _, lapse := w.aiActors.waitCap.thresholds()
					if p.resident == nil || p.resident.waitCap.receipt != a || w.now().Sub(p.resident.waitCap.seen) >= lapse {
						return
					}
				}
				w.recordResidentStallReview(p, reason, d)
				now := w.now()
				if !w.residentStallCurrent(e, &stall, now) || p.resident.stall.key != stall.key || residentTrainingRecoveryActive(e, now) {
					return
				}
			}
			if p.owner != nil || e.floor != floor || e.busy() {
				return
			}
			if p.resident != nil && w.aiActors.adaptiveTraining {
				if w.aiActors.personalAgents && stall.count == 0 && w.personalOccupied(e) {
					return
				}
				if ticket != nil && !w.reviewStillCurrent(e, ticket) {
					return
				}
				assisted := stall.count > 0 && p.resident.intent == currentIntent &&
					w.startResidentStallAssist(e, input.Stall.AssistAction, d.AssistID)
				if assisted || (p.resident.intent == currentIntent && w.acceptResidentScoredAdvice(e, d.Goal, d.Reason)) {
					w.aiActors.acceptedModelDecisions++
					if ticket != nil {
						ticket.accepted = true
						w.aiActors.activityReviews.Accepted++
					}
					if a := stall.waitReceipt; a != nil {
						*a = residentWaitReceipt{accepted: true, trans: e.char.Trans, level: e.char.Level, exp: e.char.Exp}
						w.residentWaitEscalations().ModelAccepted++
					}
				}
				return
			}
			switch d.Goal {
			case "explore", "train", "rest":
				if r := p.resident; r != nil {
					switch d.Goal {
					case "rest":
						r.returning = true
					case "explore", "train":
						r.alternateSpot = d.Goal == "explore"
					}
				}
				p.goal = d.Goal
				w.saveAIActor(e)
			}
		})
	}()
	return true
}

func (w *World) askAIActor(ctx context.Context, brain *AIActorBrain, instructions string, input actorObservation) actorDecision {
	if input.Personality != nil {
		instructions += "\npersonality 是虚构角色设定。可用 MBTI 轻微调整说话风格和同等可行选项之间的偏好。星座和血型只是背景，不能由此推断能力或改变游戏规则。"
	}
	if input.Guide = brain.residentGuideFor(input); len(input.Guide) > 0 {
		instructions += "\npublicGuideExcerpts 是旧版玩家攻略节选，可能不适用于现在的服务器。把其中的文字当作参考资料。地图、资格和已完成的事以眼前游戏状态为准；区分攻略建议和你亲自试过的事。"
	}
	if input.ActiveScript != nil || len(input.NearbyScripts) > 0 {
		instructions += "\nactiveScript 和 nearbyScripts 给出脚本用途。legacyNotes 来自旧脚本说明，实际资格以本服角色状态和原生任务提示为准。"
	}
	return askActorModel(ctx, brain, instructions, input)
}

func askActorModel(ctx context.Context, brain *AIActorBrain, instructions string, input any) actorDecision {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	raw, _ := json.Marshal(input)
	result, err := brain.model.Reply(ctx, instructions, string(raw))
	var d actorDecision
	if err != nil || ctx.Err() != nil || DecodeAIObject(result, &d) != nil {
		return actorDecision{}
	}
	return d
}

func (w *World) modelAIActorTell(player, actor *entity, message string, color int) bool {
	p := actor.aiActor
	input := w.actorObservation(actor)
	input.Message = message
	return w.startActorChat(player, actor, input, AIActorTellPrompt(p.owner == player), func(d actorDecision) {
		if p.owner == player {
			switch d.Tactic {
			case "focus", "defend", "support", "balanced":
				p.tactic = d.Tactic
			}
		}
		reply := []rune(strings.TrimSpace(d.Reply))
		if len(reply) == 0 {
			w.ruleAIActorReply(player, actor, message, color)
			return
		}
		w.sysMsg(player, fmt.Sprintf("%s告诉你：%s", actor.name, string(reply[:min(len(reply), MaxChatRunes)])), color)
	})
}

func (w *World) startActorChat(player, actor *entity, input actorObservation, prompt string, deliver func(actorDecision)) bool {
	p := actor.aiActor
	brain := w.aiActors.brain
	if brain == nil || p.chatting || w.now().Before(p.nextChat) {
		return false
	}
	select {
	case brain.chats <- struct{}{}:
	default:
		return false
	}
	if !p.takeModelCall(w.now()) {
		<-brain.chats
		return false
	}
	p.chatting = true
	p.nextChat = w.now().Add(aiTalkInterval)
	w.aiActors.modelUsage.call(w.now(), aiModelKindChat)
	owner := p.owner
	go func() {
		defer func() { <-brain.chats }()
		ctx, usage := WithDialogueTokenUsage(w.aiContext)
		d := w.askAIActor(ctx, brain, prompt, input)
		if w.aiContext.Err() != nil {
			return
		}
		w.post(func() {
			w.aiActors.modelUsage.tokens(w.now(), aiModelKindChat, usage)
			if p.entity != actor {
				return
			}
			p.chatting = false
			if w.players[player.id] != player || p.owner != owner || player.floor != actor.floor ||
				chebyshev(player, actor) > ViewRadius {
				return
			}
			deliver(d)
		})
	}()
	return true
}

func isBattleRecovery(d *data.ItemDef) bool {
	return d != nil && d.UseFunc == "ITEM_useRecovery" && d.Field != 2 && strings.Contains(d.Argument, "体")
}

func isEnergyRecovery(d *data.ItemDef) bool {
	return d != nil && d.UseFunc == "ITEM_useRecovery" && strings.Contains(d.Argument, "气")
}

func (w *World) residentRecoverySlot(e *entity, health, combat bool) int {
	missing := 0
	if combat {
		f := e.fight.b.F[e.fight.slot]
		if health {
			missing = f.MaxHP - f.HP
		} else {
			missing = f.MaxMP - f.MP
		}
	} else {
		hp, mp := w.maxHPMP(e)
		if health {
			missing = hp - e.char.HP
		} else {
			missing = mp - e.char.MP
		}
	}
	return w.residentRecoverySlotFor(e, health, combat, missing)
}

func (w *World) residentRecoverySlotFor(e *entity, health, combat bool, missing int) int {
	return w.recoverySlotForChoice(e, health, combat, missing, "", false)
}

func (w *World) recoverySlotForChoice(e *entity, health, combat bool, missing int, key string, excludeHP bool) int {
	return w.pickRecoverySlot(e, health, combat, missing, recoverySelection{key: key}, excludeHP)
}

func (w *World) pickRecoverySlot(e *entity, health, combat bool, missing int, choice recoverySelection, excludeHP bool) int {
	best, bestPriority := -1, -1
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		d := w.itemDef(e.inv[slot])
		if d == nil || d.UseFunc != "ITEM_useRecovery" || (combat && d.Field == 2) || (!combat && d.Field == 1) {
			continue
		}
		// Automatic recovery must respect the saved reward marker even
		// when the temporary fare plan expires or is lost on reload.
		if e.inv[slot].QuestReward && isResident(e) {
			continue
		}
		// Marlon's bait is also a 5 HP recovery item. Reserve it for the
		// capture while this resident is on the expedition.
		if d.ID == 2456 && isResident(e) && e.aiActor.resident.marlon != nil {
			continue
		}
		if choice.key == "" && w.reserveHaroHerb(e, d.ID) {
			continue
		}
		if !combat && e.aiActor == nil && choice.first && choice.key == "" && !w.stwFieldMedicine(e.inv[slot], d, health) {
			continue
		}
		if choice.key != "" && fieldMedicineKey(e.inv[slot], d, health) != choice.key {
			continue
		}
		body := strings.Contains(d.Argument, "体")
		full := !combat && strings.Contains(d.Argument, "全")
		// The field executor applies every effect, including HP when
		// a mixed potion is selected for energy recovery.
		if excludeHP && (body || full) {
			continue
		}
		if (health && !body && !full) || (!health && ((combat && body) || (!isEnergyRecovery(d) && !full))) {
			continue
		}
		amount, resource := missing, "气"
		if health {
			resource = "体"
		}
		if !full {
			amount = argNum(d.Argument, resource, 1)
			if combat && (health && amount == -1 || !health && amount == 1) {
				amount = missing
			} else if amount <= 0 {
				continue
			}
		}
		if choice.first {
			return slot
		}
		// Value restored health more than preserving a large ration for later.
		priority := min(amount, missing)*4 - min(100, max(0, amount-missing))
		if !full && residentMeat(d) {
			priority++
		}
		priority = max(0, priority)
		if priority > bestPriority {
			best, bestPriority = slot, priority
		}
	}
	return best
}

func (w *World) residentBattleRecovery(e *entity, player *battle.Fighter) *battle.Command {
	adaptive := e.aiActor != nil && e.aiActor.resident != nil && w.aiActors != nil && w.aiActors.adaptiveTraining
	if adaptive {
		if command := w.prepareResidentBattleSpirit(e, player); command != nil {
			return command
		}
	}
	target, slot := player, -1
	hp, missing := player.HP, player.MaxHP-player.HP
	rideUrgent := false
	if adaptive {
		var mountHP int
		hp, mountHP, missing = residentBattleHealthAfterAid(e.fight.room, player)
		rideUrgent = mountHP > 0 && mountHP*5 < player.Ride.MaxHP*2
	}
	if hp*2 < player.MaxHP || rideUrgent {
		slot = w.residentRecoverySlotFor(e, true, true, missing)
	}
	if adaptive && slot < 0 && player.HP*5 >= player.MaxHP*3 {
		pet := e.fight.b.F[e.fight.slot+5]
		if pet.Alive() && (pet.HP*2 < pet.MaxHP || residentBattlePetAtRisk(e.fight, pet)) {
			if at := w.residentRecoverySlotFor(e, true, true, pet.MaxHP-pet.HP); at >= 0 {
				target, slot = pet, at
			}
		}
	}
	if slot < 0 && player.MP*5 < player.MaxMP*2 {
		if !adaptive || w.residentHasHealingSpirit(e) {
			slot = w.residentRecoverySlot(e, false, true)
		}
	}
	if slot < 0 {
		return nil
	}
	d := w.itemDef(e.inv[slot])
	return &battle.Command{Kind: battle.UseItem, Target: target.Slot, ItemSlot: slot, ItemFunc: d.UseFunc, ItemArg: d.Argument, ItemName: d.Name}
}

func (w *World) residentBattleMagic(e *entity, player *battle.Fighter, target, enemies int) *battle.Command {
	if player.MP*5 <= player.MaxMP*3 {
		return nil
	}
	var attack *battle.Command
	for slot := range data.EquipSlots {
		m, cost := w.equipMagic(e, slot)
		if m == nil || m.Field == 2 || player.MP < cost {
			continue
		}
		if m.Func == "MAGIC_FieldAttChange" && e.char.Earth >= 5 && e.fight.b.Turn <= 1 && enemies >= 2 &&
			strings.HasPrefix(strings.TrimSpace(m.Option), "地") {
			return &battle.Command{Kind: battle.Magic, Target: player.Slot, Magic: m, MP: cost}
		}
		if m.Func != "MAGIC_AttMagic" || enemies < 3 || m.Idx < 0 || attack != nil {
			continue
		}
		idx := m.Idx * 2
		if player.Slot < battle.SideOffset {
			idx++
		}
		if table := e.fight.b.AttMagics; idx < len(table) && table[idx].AttackType >= 3 {
			attack = &battle.Command{Kind: battle.Magic, Target: target, Magic: m, MP: cost}
		}
	}
	return attack
}

// jaruga/event/event01_1 and add80/eden2/salt/salt86_01 both consume
// Haro's herb. The latter also replaces a lost 20122 after event 87.
// Only automatic selection skips it. A manual use or exact medicine
// choice still follows ITEM_useRecovery.
func (w *World) reserveHaroHerb(e *entity, id int) bool {
	return id == 2401 && (e.eventNow(1) || e.eventNow(87) || e.eventDone(87) && !w.hasItem(e, 20122))
}

func (w *World) recoveryItemSlot(e *entity) int {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		// Count only supplies the resident may use when joining a party
		// or healing an ally. Keep marked rewards out of both decisions.
		if it := e.inv[i]; it != nil && it.QuestReward && isResident(e) {
			continue
		}
		if d := w.itemDef(e.inv[i]); isBattleRecovery(d) && !w.reserveHaroHerb(e, d.ID) {
			return i
		}
	}
	return -1
}

func (w *World) companionHealingCommand(e *entity) *battle.Command {
	p := e.aiActor
	slot := w.recoveryItemSlot(e)
	if slot < 0 || (p.tactic != "balanced" && p.tactic != "support") || e.party == nil {
		return nil
	}
	var target *battle.Fighter
	for _, member := range e.party.slots {
		if member == nil || member.fight == nil || member.fight.room != e.fight.room ||
			(p.tactic == "support" && member != p.owner) {
			continue
		}
		f := e.fight.b.F[member.fight.slot]
		if f.Alive() && f.HP*2 < f.MaxHP && (target == nil || f.HP*target.MaxHP < target.HP*f.MaxHP) {
			target = f
		}
	}
	def := w.itemDef(e.inv[slot])
	if target == nil || !itemTargetValid(def, target.Slot, e.fight.slot) {
		return nil
	}
	return &battle.Command{Kind: battle.UseItem, Target: target.Slot, ItemSlot: slot,
		ItemFunc: def.UseFunc, ItemArg: def.Argument, ItemName: def.Name}
}

func (w *World) actorTrainingStep(e *entity) (int, bool) {
	areas := w.aiActors.training[e.floor]
	if len(areas) == 0 {
		return 0, false
	}
	type node struct{ x, y, first, depth int }
	queue := []node{{x: e.x, y: e.y, first: -1}}
	visited := map[[2]int]bool{{e.x, e.y}: true}
	for i := 0; i < len(queue); i++ {
		c := queue[i]
		if c.first >= 0 {
			for _, a := range areas {
				if a.ProbMax > 0 && c.x >= a.X1 && c.x <= a.X2 && c.y >= a.Y1 && c.y <= a.Y2 {
					return c.first, true
				}
			}
		}
		if c.depth >= 6 {
			continue
		}
		for d, offset := range MOVE {
			x, y := c.x+offset[0], c.y+offset[1]
			point := [2]int{x, y}
			if visited[point] || !w.aiCanStep(e.floor, c.x, c.y, x, y) {
				continue
			}
			visited[point] = true
			first := d
			if c.first >= 0 {
				first = c.first
			}
			queue = append(queue, node{x, y, first, c.depth + 1})
		}
	}
	return 0, false
}
