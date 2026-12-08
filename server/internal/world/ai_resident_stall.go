package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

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
}

type residentStallKey struct {
	Kind  string
	Floor int
	AreaX int
	AreaY int
}

type residentStall struct {
	key             residentStallKey
	x, y, level, xp int
	attempts        [residentStallAttempts]residentStallAttempt
	count           int
	exhausted       bool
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
		if attempt.Result == "" || s.count == len(s.attempts) || slices.Contains(s.attempts[:s.count], attempt) {
			continue
		}
		s.attempts[s.count] = attempt
		s.count++
	}
	s.lastAttempt = now
}

func (w *World) reviewResidentStall(e *entity, now time.Time) {
	s := &e.aiActor.resident.stall
	if !s.ongoing(e, now) {
		*s = residentStall{}
		return
	}
	if e.busy() || now.Before(s.nextReview) || s.count < 2 {
		return
	}
	differentDirections := slices.ContainsFunc(s.attempts[1:s.count], func(attempt residentStallAttempt) bool {
		return attempt.Direction != s.attempts[0].Direction
	})
	if !differentDirections || s.count < residentStallAttempts &&
		(!s.exhausted || s.lastAttempt.Sub(s.firstAttempt) < residentStallConfirm || now.Sub(s.lastAttempt) > 45*time.Second) {
		return
	}
	reason := fmt.Sprintf("脱困复查 %d 条不同结果 · %s · 地图 %d (%d,%d)", s.count, s.key.Kind, s.key.Floor, s.x, s.y)
	if w.planAIActorWithStall(e, reason, *s) {
		s.nextReview = now.Add(residentStallReviewGap)
		details := make([]string, 0, min(s.count, 6))
		for _, attempt := range s.attempts[:min(s.count, 6)] {
			details = append(details, attempt.Direction+" · "+attempt.Result)
		}
		w.recordAIProfile(e.aiActor, "脱困尝试", reason+" · "+strings.Join(details, " / "))
		w.saveAIActor(e)
	}
}

type residentStallFacts struct {
	TrialForecast           string                 `json:"trialForecast,omitempty"`
	AssistChecks            []proto.AssistScript   `json:"assistChecks,omitempty"`
	CheckedAvailableOptions bool                   `json:"checkedAvailableOptions"`
	MapID                   int                    `json:"mapId"`
	Attempts                []residentStallAttempt `json:"attempts"`
	RecallBlockers          []string               `json:"recallBlockers,omitempty"`
	BattlePetLoyalty        *int                   `json:"battlePetLoyalty,omitempty"`
	BattlePetHP             *int                   `json:"battlePetHealthPercent,omitempty"`
	TrainingRetrySeconds    int                    `json:"trainingRetrySeconds,omitempty"`
}

// Use the same native progress and position checks as the player assistant.
func (w *World) learnedAssistStageForPlan(e *entity, plan string) proto.AssistScript {
	var best proto.AssistScript
	var observations int
	for _, route := range w.learnedJourneys {
		if route.Activity == nil || route.Activity.Plan != plan || len(route.Trace) == 0 ||
			len(route.Workflow) != 0 || route.Practice != nil || route.playerPosition(e) < 0 {
			continue
		}
		if best.ID != "" && (route.Observations < observations || route.Observations == observations && route.ID >= best.ID) {
			continue
		}
		entry := w.playerJourneyEntry(e, route)
		if entry.Reason == "" {
			best = proto.AssistScript{ID: entry.ID, Title: entry.Title, Purpose: route.Activity.Task, Native: true}
			observations = route.Observations
		}
	}
	return best
}

func (w *World) residentStallFacts(e *entity, stall residentStall) *residentStallFacts {
	facts := &residentStallFacts{CheckedAvailableOptions: stall.exhausted, MapID: e.floor, Attempts: stall.attempts[:stall.count]}
	if campaign, ok := w.playerTrainingDestination(trainingCampaignID); ok {
		entry := w.playerTrainingEntry(e, campaign)
		facts.AssistChecks = append(facts.AssistChecks, proto.AssistScript{ID: entry.ID, Title: entry.Title, Reason: entry.Reason, Purpose: entry.Purpose, Ticket: entry.Ticket})
	}
	for _, plan := range residentActivities {
		if !e.eventNow(plan.Event) || w.nativeActivityComplete(e, plan) {
			continue
		}
		entry := proto.AssistScript{ID: playerQuestPrefix + plan.ID, Title: plan.Title}
		w.describeAssistQuestStep(e, plan, &entry)
		if plan.ID == "five-brothers" {
			facts.TrialForecast = w.residentQuestTrialBlock(e, plan)
		}
		facts.AssistChecks = append(facts.AssistChecks, entry)
		if len(facts.AssistChecks) < 3 {
			if learned := w.learnedAssistStageForPlan(e, plan.ID); learned.ID != "" {
				facts.AssistChecks = append(facts.AssistChecks, learned)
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
		switch proposal.Kind {
		case "rule", "script", "issue", "knowledge", "skill":
			change, acceptance := compact(proposal.Change, 160), compact(proposal.Acceptance, 100)
			if change != "" && acceptance != "" {
				w.aiActors.stallProposals++
				w.recordAIProfile(p, "脱困改进建议", reason+" · "+proposal.Kind+" · "+change+" · 验证："+acceptance)
				diagnosis = change
			}
		}
	}
	if diagnosis != "" {
		w.saveAIActor(p.entity)
	}
}
