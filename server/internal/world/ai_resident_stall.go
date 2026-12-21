package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	residentStallAttempts      = 25
	residentStallConfirm       = 2 * time.Minute
	residentStallReviewGap     = 30 * time.Minute
	residentTrainingRouteStall = "找不到可达且适级的练级区"
)

type residentStallAttempt struct {
	Direction string `json:"direction"`
	Result    string `json:"result"`
	// Detail names the measured values behind Result, such as the closest
	// pet and the gate it missed. Result stays a stable category for reports.
	Detail string `json:"detail,omitempty"`
}

type residentStallKey struct {
	Kind  string
	Floor int
	AreaX int
	AreaY int
}

type residentStall struct {
	waitReceipt     *residentWaitReceipt // only on the copy sent for a wait review
	key             residentStallKey
	x, y, level, xp int
	attempts        [residentStallAttempts]residentStallAttempt
	count           int
	exhausted       bool
	dreamRecall     bool // Exhaustion depends on an active protected delivery.
	firstAttempt    time.Time
	lastAttempt     time.Time
	nextReview      time.Time
}

func (s residentStall) ongoing(e *entity, now time.Time) bool {
	return !s.lastAttempt.IsZero() && s.key.Floor == e.floor && s.level == e.char.Level && s.xp == e.char.Exp &&
		now.Sub(s.lastAttempt) <= 2*time.Minute
}

func (w *World) noteResidentStall(e *entity, kind string, attempts ...residentStallAttempt) {
	if !w.aiActors.adaptiveTraining {
		return
	}
	now := w.now()
	s := &e.aiActor.resident.stall
	if s.key.Kind != kind || !s.ongoing(e, now) {
		*s = residentStall{
			key: residentStallKey{Kind: kind, Floor: e.floor, AreaX: e.x / 16, AreaY: e.y / 16},
			x:   e.x, y: e.y, level: e.char.Level, xp: e.char.Exp,
			firstAttempt: now,
		}
	}
	for _, attempt := range attempts {
		if attempt.Direction == "" || attempt.Result == "" {
			continue
		}
		i := slices.IndexFunc(s.attempts[:s.count], func(previous residentStallAttempt) bool {
			return previous.Direction == attempt.Direction
		})
		if i >= 0 {
			s.attempts[i] = attempt
		} else if s.count < len(s.attempts) {
			s.attempts[s.count] = attempt
			s.count++
		}
	}
	s.lastAttempt = now
}

// An accepted native action owns its bounded recovery window. Keep the
// previous failure evidence, but resume diagnosis only if it still applies
// after the action finishes or expires.
func residentTrainingRecoveryActive(e *entity, now time.Time) bool {
	r := e.aiActor.resident
	if r.returning && (e.floor == fordeClinicEntrance.exitFloor ||
		e.floor == 5000 && r.destination == fordeClinicEntrance && len(r.path) != 0) {
		return true
	}
	if retreat := r.jiajiaCrystalRetreat; retreat != nil && now.Before(retreat.Until) {
		return true
	}
	if task := e.assistTask; task != nil && now.Before(task.residentUntil) {
		return true
	}
	if gather := r.fordeGather; gather != nil && e.floor == 5000 && now.Before(gather.until) {
		return true
	}
	if assembly := r.supportAssembly; assembly != nil && assembly.floor == e.floor && now.Before(assembly.until) {
		return true
	}
	if gate := r.supportGate; gate != nil && now.Before(gate.until) {
		return true
	}
	t := &r.training
	if trip := t.fordePractice; trip != nil && (e.floor == 5000 || e.floor == trip.door.exitFloor) &&
		(trip.walkingBack || now.Before(trip.until)) {
		return true
	}
	if trial := t.abuTrial; trial != nil {
		if trial.onWayHome {
			return e.floor == fishingOutskirts || residentDungeonAt(e.floor) == &residentDungeons[1]
		}
		return now.Before(trial.until) && (e.floor == residentAbuTrialFloor ||
			e.floor == fishingVillage && t.gateTransport.floor != 0)
	}
	return false
}

// The delivery can end without a floor or experience change while a
// diagnosis is in flight. Check the same evidence at review and on reply.
func (w *World) residentStallCurrent(e *entity, s *residentStall, now time.Time) bool {
	return s.ongoing(e, now) && (!s.dreamRecall || w.dreamRecallBlocked(e))
}

func (w *World) reviewResidentStall(e *entity, now time.Time) bool {
	s := &e.aiActor.resident.stall
	if !w.residentStallCurrent(e, s, now) {
		*s = residentStall{}
		return false
	}
	if e.busy() || residentTrainingRecoveryActive(e, now) || now.Before(s.nextReview) || s.count < 2 {
		return false
	}
	if s.count < residentStallAttempts &&
		(!s.exhausted || s.lastAttempt.Sub(s.firstAttempt) < residentStallConfirm || now.Sub(s.lastAttempt) > 45*time.Second) {
		return false
	}
	reason := fmt.Sprintf("脱困复查 %d 条不同结果 · %s · 地图 %d (%d,%d)", s.count, s.key.Kind, s.key.Floor, s.x, s.y)
	if w.tryResidentLearnedStallStep(e) {
		s.nextReview = now.Add(residentStallReviewGap)
		w.recordAIProfile(e.aiActor, "脱困助手", reason+" · "+e.assistTask.journey.Title)
		w.saveAIActor(e)
		return true
	}
	if w.planAIActorWithStall(e, reason, *s) {
		s.nextReview = now.Add(residentStallReviewGap)
		details := make([]string, 0, min(s.count, 6))
		for _, attempt := range s.attempts[:min(s.count, 6)] {
			detail := attempt.Direction + " · " + attempt.Result
			if attempt.Detail != "" {
				detail += "（" + attempt.Detail + "）"
			}
			details = append(details, detail)
		}
		w.recordAIProfile(e.aiActor, "脱困尝试", reason+" · "+strings.Join(details, " / "))
		w.saveAIActor(e)
	}
	return false
}

func (w *World) residentActiveAssistPlan(e *entity, plan activities.Plan) bool {
	return (e.eventNow(plan.Event) ||
		slices.ContainsFunc(plan.Stage, func(stage activities.Stage) bool {
			return stage.DialogueEvent > 0 && e.eventNow(stage.DialogueEvent)
		})) && !w.nativeActivityComplete(e, plan)
}

func (w *World) tryResidentLearnedStallStep(e *entity) bool {
	if len(w.learnedJourneys) == 0 {
		return false
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*2 < hp {
		return false
	}
	for _, plan := range residentActivities {
		if !w.residentActiveAssistPlan(e, plan) {
			continue
		}
		if entry, ok := w.residentLearnedAssistCheck(e, plan.ID); ok && w.startResidentStallAssist(e, entry.ID, entry.ID) {
			return true
		}
	}
	return false
}

type residentStallTrainingResult struct {
	Minutes      float64 `json:"minutes"`
	Experience   float64 `json:"experience"`
	Wins         int     `json:"wins,omitempty"`
	Defeats      int     `json:"defeats,omitempty"`
	PetDowns     int     `json:"petDowns,omitempty"`
	NoExperience bool    `json:"noExperience,omitempty"`
}

type residentStallFacts struct {
	Skills               []residentPlanningSkill `json:"skills,omitempty"`
	TrainingChecks       *residentTrainingChecks `json:"trainingChecks,omitempty"`
	BattleRisk           *residentBattleRisk     `json:"battleRisk,omitempty"`
	AssistChecks         []proto.AssistScript    `json:"assistChecks,omitempty"`
	AssistAction         string                  `json:"assistAction,omitempty"`
	TrialForecast        string                  `json:"trialForecast,omitempty"`
	MapID                int                     `json:"mapId"`
	Attempts             []residentStallAttempt  `json:"attempts"`
	OptionsExhausted     bool                    `json:"optionsExhausted"`
	RecallBlockers       []string                `json:"recallBlockers,omitempty"`
	BattlePetLoyalty     *int                    `json:"battlePetLoyalty,omitempty"`
	BattlePetHP          *int                    `json:"battlePetHealthPercent,omitempty"`
	TrainingRetrySeconds int                     `json:"trainingRetrySeconds,omitempty"`

	RecentTraining *residentStallTrainingResult `json:"recentTraining,omitempty"`
	WaitCap        *residentWaitCapFacts        `json:"waitCap,omitempty"`
}

func (w *World) residentLearnedAssistCheck(e *entity, planID string) (proto.AssistScript, bool) {
	var best learnedAssistRoute
	if e.party != nil {
		return proto.AssistScript{}, false
	}
	for _, route := range w.learnedJourneys {
		if route.Activity == nil || route.Activity.Plan != planID || len(route.Trace) == 0 ||
			route.MobileContact != nil || !w.canJoinLearnedJourney(e, route) {
			continue
		}
		if best.ID != "" && (route.Observations < best.Observations ||
			route.Observations == best.Observations && route.ID >= best.ID) {
			continue
		}
		if _, _, reason := w.playerLearnedActivityStep(e, *route.Activity, route.Guard); reason == "" {
			best = route
		}
	}
	if best.ID == "" {
		return proto.AssistScript{}, false
	}
	return proto.AssistScript{ID: best.ID, Title: best.Title, Purpose: best.Activity.Task, Native: true}, true
}

func (w *World) residentStallAssistJourney(e *entity, id string) (learnedAssistRoute, bool) {
	r := e.aiActor.resident
	if e.aiActor.owner != nil || e.assistTask != nil || e.window != nil || e.bus != nil || e.busy() ||
		e.party != nil || r.returning || r.script != nil || r.supportAssembly != nil || r.supportGate != nil ||
		residentHasFreight(e) {
		return learnedAssistRoute{}, false
	}
	route, ok := w.learnedJourneys[id]
	if !ok || route.Activity == nil || route.Guard || route.MobileContact != nil ||
		route.Practice != nil || len(route.Workflow) != 0 || len(route.Trace) == 0 ||
		!w.canJoinLearnedJourney(e, route) {
		return learnedAssistRoute{}, false
	}
	plan, _, reason := w.playerLearnedActivityStep(e, *route.Activity, route.Guard)
	return route, reason == "" && !playerAssistNeedsPetConfirmation(e, plan) && len(w.playerAssistSpendItems(e, plan)) == 0
}

func (w *World) startResidentStallAssist(e *entity, offered, chosen string) bool {
	if chosen == "" || chosen != offered {
		return false
	}
	route, ok := w.residentStallAssistJourney(e, chosen)
	if !ok {
		return false
	}
	w.pauseResidentTraining(e)
	task := &playerAssistTask{kind: assistKindJourney, journey: &route, residentUntil: w.now().Add(2 * time.Minute)}
	e.assistTask = task
	w.dropResidentDecisionQuestion(e)
	e.aiActor.goal = "按助手路线继续 · " + route.Title
	task.sendStatus(e, "running", "沿已核实的路线执行一个原生任务步骤", true)
	return true
}

func (w *World) residentStallFacts(e *entity, stall residentStall) *residentStallFacts {
	facts := &residentStallFacts{MapID: e.floor, Attempts: stall.attempts[:stall.count], OptionsExhausted: stall.exhausted}
	facts.WaitCap = w.residentWaitCapFacts(e)
	if e.eventNow(31) {
		if plan, ok := playerAssistPlan(playerQuestPrefix + "five-brothers"); ok {
			facts.TrialForecast = w.residentQuestTrialBlock(e, plan)
		}
	}

	id := trainingCampaignID
	if e.char.Level >= MaxLevel {
		id = petTrainingID
	} else if w.residentPairPractice(e) {
		id = trioTrainingID
	}
	if campaign, ok := w.playerTrainingDestination(id); ok {
		entry := w.playerTrainingEntry(e, campaign)
		facts.AssistChecks = append(facts.AssistChecks, proto.AssistScript{
			ID: entry.ID, Title: entry.Title, Purpose: entry.Purpose, Reason: entry.Reason, Ticket: entry.Ticket,
		})
	}
	for _, plan := range residentActivities {
		if !w.residentActiveAssistPlan(e, plan) {
			continue
		}
		entry := proto.AssistScript{ID: playerQuestPrefix + plan.ID, Title: plan.Title}
		w.describeAssistQuestStep(e, plan, &entry)
		facts.AssistChecks = append(facts.AssistChecks, entry)
		if len(facts.AssistChecks) < 3 {
			if learned, ok := w.residentLearnedAssistCheck(e, plan.ID); ok {
				facts.AssistChecks = append(facts.AssistChecks, learned)
				if facts.AssistAction == "" {
					if _, executable := w.residentStallAssistJourney(e, learned.ID); executable {
						facts.AssistAction = learned.ID
					}
				}
			}
		}
		if len(facts.AssistChecks) >= 3 {
			break
		}
	}

	if remaining := e.aiActor.resident.retryTrainingRoute.Sub(w.now()); remaining > 0 {
		facts.TrainingRetrySeconds = int((remaining + time.Second - 1) / time.Second)
	}
	for _, item := range e.inv {
		def := w.itemDef(item)
		if def != nil && (def.DropAtLogout || def.Type == data.ItemWares) &&
			!slices.Contains(facts.RecallBlockers, def.Name) {
			facts.RecallBlockers = append(facts.RecallBlockers, def.Name)
		}
	}
	if pet := w.petAt(e, e.pets.Battle); pet != nil {
		loyalty := w.petLoyalty(e, pet)
		health := decisionHP(pet.HP, w.petMaxHP(pet))
		facts.BattlePetLoyalty, facts.BattlePetHP = &loyalty, &health
	}
	skills, training := residentStallPlanningSkills(stall, len(facts.RecallBlockers) != 0)
	facts.Skills = skills
	if training {
		facts.TrainingChecks = w.residentReadTrainingChecks(e)
		if score := e.aiActor.resident.training.latest; score != nil && (score.Dry || score.Defeats > 0 || score.PetDowns > 0) {
			facts.RecentTraining = &residentStallTrainingResult{
				Minutes: score.Elapsed, Experience: score.Experience, Wins: score.Wins, Defeats: score.Defeats,
				PetDowns: score.PetDowns, NoExperience: score.Dry,
			}
		}
	}
	if training || len(facts.RecallBlockers) > 0 || len(facts.AssistChecks) > 0 && e.aiActor.resident.intent.Goal == "quest" {
		facts.BattleRisk = w.residentReadBattleRisk(e)
	}
	return facts
}

func (w *World) recordResidentStallReview(p *aiActorProfile, reason string, decision actorDecision) {
	compact := func(text string, limit int) string {
		runes := []rune(strings.Join(strings.Fields(text), " "))
		return string(runes[:min(len(runes), limit)])
	}
	diagnosis := compact(decision.Diagnosis, 160)
	if diagnosis != "" {
		w.recordAIProfile(p, "脱困排查", reason+" · "+diagnosis)
	}
	if proposal := decision.Proposal; proposal != nil {
		change, acceptance := compact(proposal.Change, 160), compact(proposal.Acceptance, 100)
		if change != "" && acceptance != "" {
			detail := proposal.Kind + " · " + change + " · 验证：" + acceptance
			switch proposal.Kind {
			case "knowledge", "skill":
				scope, evidence := compact(proposal.Scope, 100), compact(proposal.Evidence, 120)
				if scope == "" || evidence == "" {
					detail = ""
				} else {
					detail += " · 适用：" + scope + " · 依据：" + evidence
				}
			case "rule", "script", "issue":
			default:
				detail = ""
			}
			if detail != "" && !slices.ContainsFunc(p.history, func(event aiActorMilestone) bool {
				return event.Kind == "脱困改进建议" && strings.HasSuffix(event.Text, " · "+detail)
			}) {
				w.aiActors.stallProposals++
				w.recordAIProfile(p, "脱困改进建议", reason+" · "+detail)
				diagnosis = change
			}
		}
	}
	if diagnosis != "" {
		w.saveAIActor(p.entity)
	}
}
