package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	residentTrainingWindow     = 3 * time.Minute
	residentLowYieldLimit      = 10 * time.Minute
	residentLowYieldScoreCost  = 6
	residentPetLossWindow      = 45 * time.Minute
	residentTrainingWithdrawal = "战力不足，已及时撤退"
	residentTrainingPetLoss    = "反复出现战宠或骑宠倒下"
)

// Personal payout and advancement stay on the sample. Peer comparisons
// require the pre-multiplier measurements used by the forum. Old samples
// without these fields are still valid for the owner's own history.
type residentPracticeBase struct {
	XPPerMinute float64 `json:"xpPerMinute"`
	Score       float64 `json:"score"`
	Pace        int     `json:"pace"`
}

type residentTrainingSample struct {
	Base          *residentPracticeBase    `json:"practiceBase,omitempty"`
	Level         int                      `json:"level"`
	Score         float64                  `json:"score"`
	Until         time.Time                `json:"until"`
	Avoid         bool                     `json:"avoid,omitempty"`
	Team          bool                     `json:"team,omitempty"`
	MaxHP         int                      `json:"maxHP,omitempty"`
	Floor         int                      `json:"floor,omitempty"`
	Shared        bool                     `json:"shared,omitempty"`
	Spot          *residentPracticeSpot    `json:"spot,omitempty"`
	UnsafeUntil   time.Time                `json:"unsafeUntil,omitzero"`
	UnsafeLevel   int                      `json:"unsafeLevel,omitempty"`
	UnsafeParty   int                      `json:"unsafeParty,omitempty"`
	UnsafeLoadout *residentTrainingLoadout `json:"unsafeLoadout,omitempty"`
	UnsafePetLoss bool                     `json:"unsafePetLoss,omitempty"`
	PetDownAt     time.Time                `json:"petDownAt,omitzero"`
	MeasuredAt    time.Time                `json:"measuredAt,omitzero"`
	Minutes       float64                  `json:"minutes,omitempty"`
	AbuSolo       *residentAbuSoloProof    `json:"abuSolo,omitempty"`
	// ExpRate is rules.expRate when the window was measured. Saves from
	// before #547 lack it and were all measured at rate 1.
	ExpRate float64 `json:"expRate,omitempty"`
}

type residentAbuSoloProof struct {
	Level int
	At    time.Time
}

// No positive location advantage from mixed windows or legacy payouts.
// Keep negative evidence so an unprofitable trip stays discouraged.
func (s residentTrainingSample) locationScore(pace int) float64 {
	if s.Base != nil && pace > 0 && s.Base.Pace == pace {
		return s.Base.Score
	}
	return min(0, s.Score)
}

// rateOneXP converts XP measured in this sample back to expRate 1, so a
// proof keeps meaning the same number of kills after the rate changes.
func (s residentTrainingSample) rateOneXP(xp float64) float64 {
	if s.ExpRate <= 0 {
		return xp
	}
	return xp / s.ExpRate
}

func (s residentTrainingSample) abuSoloProof() *residentAbuSoloProof {
	if s.Floor == 10006 && s.Spot != nil && s.Spot.PartySize == 1 && s.Score > 0 && !s.Avoid &&
		!s.MeasuredAt.IsZero() && s.rateOneXP(s.Spot.XPPerMinute*max(1, s.Minutes)) >= residentAbuSoloProofXP {
		return &residentAbuSoloProof{Level: s.Level, At: s.MeasuredAt}
	}
	return s.AbuSolo
}

type residentPracticeSpot struct {
	X, Y, PartySize int
	Monsters        []string
	Fast            bool
	XPPerMinute     float64
}

func residentIsNewcomer(e *entity) bool {
	return e.char.Trans == 0 && e.char.Level < 8
}

func (w *World) residentLocalTrainingEstimate(e *entity) (float64, bool) {
	now := w.now()
	pace := w.residentIdleSpeed(now)
	var best residentTrainingSample
	for _, sample := range e.aiActor.resident.training.known {
		if sample.Floor != e.floor || sample.Team != (e.party != nil) || sample.Spot == nil ||
			sample.Avoid || abs(sample.Level-e.char.Level) >= 3 ||
			!now.Before(sample.Until) || w.residentRecentTrainingDanger(e, sample) ||
			max(abs(e.x-sample.Spot.X), abs(e.y-sample.Spot.Y)) > 85 {
			continue
		}
		if sample.MeasuredAt.After(best.MeasuredAt) ||
			sample.MeasuredAt.Equal(best.MeasuredAt) && sample.locationScore(pace) > best.locationScore(pace) {
			best = sample
		}
	}
	if best.Spot == nil {
		return 2, false
	}
	return min(6, max(-5, best.locationScore(pace))), best.locationScore(pace) > 0 && best.Spot.XPPerMinute > 0
}

type residentTrainingScore struct {
	Baseline     bool    `json:"baseline,omitempty"`
	Stage        string  `json:"stage,omitempty"`
	Experience   float64 `json:"xp"`
	Wins         int     `json:"wins,omitempty"`
	Levels       int     `json:"levels"`
	Deaths       int     `json:"deaths"`
	Defeats      int     `json:"defeats"`
	Escapes      int     `json:"escapes"`
	PetLevels    int     `json:"petLevels"`
	PetDowns     int     `json:"petDowns"`
	LowYieldCost int     `json:"lowYieldCost,omitempty"`
	CasualtyCost int     `json:"casualtyCost,omitempty"`
	SupplyValue  int     `json:"supplyValue,omitempty"`
	SupplyCost   float64 `json:"supplyCost,omitempty"`
	Elapsed      float64 `json:"minutes"`
	Dry          bool    `json:"dry"`
	PerMinute    float64 `json:"perMinute"`
}

func (s residentTrainingScore) settle(elapsed time.Duration) residentTrainingScore {
	s.Elapsed = elapsed.Minutes()
	s.Dry = elapsed >= residentTrainingWindow && s.Experience == 0
	// Wins can boost the training score in proportion to actual progress
	// toward the next level. Repeated minimum-XP wins earn almost nothing.
	winBonus := min(float64(min(4, s.Wins)), max(0, s.Experience))
	s.PerMinute = (s.progressPoints() + winBonus - float64(s.cost()+s.LowYieldCost) - s.SupplyCost) / max(1, s.Elapsed)
	return s
}

func (s residentTrainingScore) progressPoints() float64 {
	_, petLevelBonus, _ := residentTrainingWeights(s.Stage)
	return .28*s.Experience + float64(8*s.Levels+min(3, s.PetLevels)*petLevelBonus)
}

// A combat outside a grinding window still advances the career. Keep its
// payout separate from measured route efficiency and the window's win bonus.
// rawExp is the award before expRate, so a minimum-XP win stays minimal at any rate.
func (w *World) creditResidentUnmeasuredBattle(e *entity, res *proto.BattleEnd, rawExp, levelBefore int) {
	if res.Result != "win" {
		return
	}
	score := residentTrainingScore{Stage: w.residentCareer(e).Name}
	if rawExp > 1 || res.LevelUp > 0 {
		score.battle(res.Exp, w.game.Battle.NextLevelExp(levelBefore), res.LevelUp, res.Result, false)
	}
	for _, pet := range res.Pets {
		// Very young pets can grow quickly from easy fights. Reserve this
		// credit for pets already relevant to the resident's current build.
		if pet.Level >= min(30, max(8, e.char.Level/2)) {
			score.PetLevels += pet.LevelUp
		}
	}
	points := score.progressPoints()
	if points <= 0 {
		return
	}
	e.aiActor.resident.training.points += points
	if score.Levels > 0 || score.PetLevels > 0 {
		w.recordAIProfile(e.aiActor, "战斗成长", fmt.Sprintf("人物升 %d 级，宠物升 %d 级，获得 %d 经验 · +%.1f 行为分",
			score.Levels, score.PetLevels, res.Exp, points))
	}
}

func residentTrainingWeights(stage string) (death, petLevel, petDown int) {
	switch stage {
	case "站稳新手期":
		return 9, 3, 1
	case "培养主力与装备":
		return 7, 3, 2
	case "打磨转生底子", "准备转生", "六转后的冒险":
		return 10, 2, 2
	default:
		return 7, 2, 1
	}
}

func (s residentTrainingScore) cost() int {
	if s.CasualtyCost != 0 {
		return s.CasualtyCost
	}
	death, _, pet := residentTrainingWeights(s.Stage)
	return death*s.Deaths + 2*s.Defeats + pet*s.PetDowns
}

func (w *World) chargeResidentBattleLoss(e *entity, outcome residentTrainingScore) {
	r := e.aiActor.resident
	if w.aiActors != nil && w.aiActors.petFirstCampaign {
		e.aiActor.mmDeaths += outcome.Deaths
	}
	outcome.Stage = w.residentCareer(e).Name
	cost := outcome.cost()
	if cost == 0 {
		return
	}
	if run := r.sharedAssist; run != nil && run.entity == e && run.transferObjective != "" && (outcome.Deaths > 0 || outcome.Defeats > 0) {
		// A surviving pet can win after its owner falls. End the transfer
		// before another world tick, even if no battle_lost pause was sent.
		run.lastResult = assistTaskResult{State: assistTaskPaused, Reason: assistReasonBattleLost, Detail: "赶路战损，交回任务"}
		if outcome.Deaths > 0 {
			r.returning = true
		}
		w.cancelResidentSharedAssist(e, run, "赶路战损，交回任务")
	}
	r.training.points -= float64(cost)
	if b := r.ledger.Score; b != nil {
		now := w.now()
		for range outcome.Deaths {
			b.apply(now, residentScoreEvent{Kind: scoreDeath, Points: b.deathPoints(now)})
		}
		b.apply(now, residentScoreEvent{Kind: scoreDefeat, Points: -2 * float64(outcome.Defeats)})
		b.apply(now, residentScoreEvent{Kind: scorePetDown, Points: -float64(outcome.PetDowns)})
	}
	if r.script != nil {
		r.script.deaths += outcome.Deaths
		// Genou can save the return to town before the next script tick.
		// Keep the original deadline even if there is no experience slot.
		if outcome.Deaths > 0 && r.script.activityID == "genou-cave" && r.script.deathHoldUntil.IsZero() {
			if r.nativeRouteFees == nil {
				r.nativeRouteFees = make(map[string]time.Time)
			}
			until := w.now().Add(residentScriptDeathHold)
			if until.After(r.nativeRouteFees[genouDeathHoldKey]) {
				r.nativeRouteFees[genouDeathHoldKey] = until
			}
			r.script.deathHoldUntil = r.nativeRouteFees[genouDeathHoldKey]
		}
		// Save before the next decision. A defeated run cannot checkpoint,
		// and the bounded experience table may not have room for it.
		if outcome.Deaths > 0 && r.script.cavePets != nil && residentRebirthCavePlan(r.script.activityID) {
			if r.nativeRouteFees == nil {
				r.nativeRouteFees = make(map[string]time.Time)
			}
			key := petCaveHoldPrefix + r.script.activityID
			if until := w.now().Add(residentScriptDeathHold); until.After(r.nativeRouteFees[key]) {
				r.nativeRouteFees[key] = until
			}
		}
		r.script.casualtyCost += cost
	}
	if !r.training.start.IsZero() {
		r.training.outcome.CasualtyCost += cost
	}
	w.recordAIProfile(e.aiActor, "战斗扣分", fmt.Sprintf("人物倒下 %d，战败 %d，宠物倒下 %d · -%d 分",
		outcome.Deaths, outcome.Defeats, outcome.PetDowns, cost))
}

// A spent consumable has replacement value even if it was picked up for
// free. Charge only the actual encounter area or its field recovery.
func (w *World) recordResidentTrainingSupply(e *entity, item *data.ItemDef, count int, area *data.EncountArea) {
	if e.aiActor == nil || e.aiActor.resident == nil || item == nil || item.Cost <= 0 ||
		item.UseFunc != "ITEM_useRecovery" || count <= 0 ||
		!strings.ContainsAny(item.Argument, "体气全") {
		return
	}
	trial := &e.aiActor.resident.training
	if !trial.start.IsZero() && area != nil && trial.area == area.Index && trial.floor == area.Floor {
		trial.outcome.SupplyValue += item.Cost * count
	}
}

func (s *residentTrainingScore) battle(exp, needed, levels int, result string, died bool) {
	if needed > 0 {
		s.Experience += 100 * float64(exp) / float64(needed)
	}
	s.Levels += levels
	switch {
	case died:
		s.Deaths++
	case result == "lose":
		s.Defeats++
	case result == "escape":
		s.Escapes++
	case result == "win" && exp > 0:
		s.Wins++
	}
}

type residentDannaTrainingPass struct {
	rebirth, level, exp int
	loadout             residentTrainingLoadout
}

type residentTrainingTrial struct {
	fordePractice     *residentFordePractice
	nextFordePractice time.Time

	dannaPass        *residentDannaTrainingPass
	area             int
	floor            int
	anchor           aiWaypoint
	start            time.Time
	exp, losses      int
	switches         int
	rate             float64
	measured         bool
	assigned         bool
	known            map[int]residentTrainingSample
	outcome          residentTrainingScore
	latest           *residentTrainingScore
	locationPace     int
	latestLocation   *residentTrainingScore // paired with latest, even after begin resets the yield accumulator
	points           float64
	spot             *residentPracticeSpot
	spotXP           int
	forumYield       residentBBSYield
	mixed            bool
	mixedPace        bool // idle acceleration changed during the window
	mixedParty       bool // party size changed during the window
	despawned        bool // the resident left the world during the window
	latestShare      *residentTrainingSample
	lowYield         time.Duration
	lowArea          int
	lowPending       time.Duration
	lowPendingXP     int
	oneXPArea        int
	oneXPWins        int
	nextAdvice       time.Time
	replacementFloor int
	replacement      aiWaypoint
	lastAdvice       string
	noPracticeFloor  int
	noPracticeAt     aiWaypoint
	noPracticeUntil  time.Time
	gateLayover      bool
	gateTransport    trainingTransportStop
	abuTrial         *residentAbuTrial
	nextAbuTrial     time.Time
	gateRecheck      time.Time
	gateRest         aiWaypoint
	// Gate hysteresis (#647): the last walk back through the village gate
	// and how many came soon after the one before.
	gateEnteredAt time.Time
	gateBounces   int
	gateHoldState residentGateState
	gateProbe     time.Time
	// Entry script that crossed the east gate during this hold.
	gateScriptID string
}

func (trial *residentTrainingTrial) begin(now time.Time) {
	trial.start, trial.exp, trial.losses = now, 0, 0
	trial.outcome = residentTrainingScore{}
	trial.spot, trial.spotXP, trial.mixed = nil, 0, false
	trial.forumYield = residentBBSYield{}
	trial.mixedPace, trial.mixedParty, trial.despawned = false, false, false
}

func (w *World) observeResidentPracticeBattle(e *entity, area int, enemies []*battle.Fighter) {
	if e.aiActor == nil || e.aiActor.resident == nil || e.fight == nil {
		return
	}
	r := e.aiActor.resident
	if run := r.script; run != nil && run.arrival != nil && run.isPatrolEncounter(e.fight.room.practiceArea) {
		run.huntBattles++
		for _, foe := range enemies {
			if run.huntTarget(foe) && foe.Seed != nil && foe.Seed.Capture {
				run.huntSightings++
				break
			}
		}
	} else if run != nil && run.entryID == residentCaptureScript.ID {
		target := w.game.Battle.AreaAt(run.entryFloor, run.huntAnchor.x, run.huntAnchor.y)
		if e.floor != run.entryFloor || target == nil || target.Index != area {
			run.huntTravelBattles++
		} else {
			run.huntBattles++
			for _, foe := range enemies {
				if foe.Level == 1 && foe.Seed != nil && foe.Seed.Capture && foe.Name == run.catchNames {
					run.huntSightings++
					break
				}
			}
		}
	}
	trial := &r.training
	switch {
	case trial.start.IsZero():
		w.bumpSpotDiag("battles_no_window")
		w.bumpSpotDiag("no_window:" + string(residentActivityOf(e)))
		w.observeResidentBBSFieldBattle(e, area, enemies)
		return
	case trial.area != area:
		w.bumpSpotDiag("battles_other_area")
		return
	}
	w.bumpSpotDiag("battles_in_window")
	size := len(e.fight.room.members)
	speed := w.residentIdleSpeed(w.now())
	trial.forumYield.bounds.observe(e.char.Level, speed)
	fast := speed > 1
	if trial.spot == nil {
		trial.spot = &residentPracticeSpot{X: e.x, Y: e.y, PartySize: size, Fast: fast}
	}
	if trial.spot.PartySize != size {
		trial.mixed, trial.mixedParty = true, true
	}
	if trial.spot.Fast != fast {
		trial.mixed, trial.mixedPace = true, true
	}
	for _, enemy := range enemies {
		if len(trial.spot.Monsters) >= 3 {
			break
		}
		if enemy.Name != "" && !slices.Contains(trial.spot.Monsters, enemy.Name) {
			trial.spot.Monsters = append(trial.spot.Monsters, enemy.Name)
		}
	}
}

func (w *World) residentPracticeMessage(sample residentTrainingSample) string {
	f, spot := w.game.Floors[sample.Floor], sample.Spot
	if f == nil || spot == nil || sample.Base == nil || len(spot.Monsters) == 0 {
		return ""
	}
	mode := "单刷"
	if spot.PartySize > 1 {
		mode = fmt.Sprintf("%d 人组队", spot.PartySize)
	}
	pace := "正常速度"
	if spot.Fast {
		pace = "空服加速"
	}
	return fmt.Sprintf("%s (%d,%d) 遇到%s。Lv.%d %s，基础 %.1f、本人实得 %.0f 经验/分（%s）",
		f.Name, spot.X, spot.Y, strings.Join(spot.Monsters, "、"), sample.Level, mode, sample.Base.XPPerMinute, spot.XPPerMinute, pace)
}

// Training samples include walking, waiting for encounters and battle time.
func (w *World) residentTrainingGoal(e *entity, fallback aiWaypoint) aiWaypoint {
	r := e.aiActor.resident
	trial := &r.training
	now := w.now()
	if trial.start.IsZero() {
		if trial.assigned {
			trial.begin(now)
			return trial.anchor
		}
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.ProbMax <= 0 {
			return fallback
		}
		trial.anchor, trial.area, trial.floor = fallback, area.Index, e.floor
		trial.assigned = true
		trial.begin(now)
		if at := w.game.Battle.AreaAt(e.floor, fallback.x, fallback.y); at == nil || at.Index != area.Index {
			trial.anchor = aiWaypoint{x: e.x, y: e.y, radius: 1}
		}
		if record, known := trial.known[area.Index]; known && record.Avoid && now.Before(record.Until) {
			w.chooseResidentTrainingSpot(e, trial)
		}
		return trial.anchor
	}
	elapsed := now.Sub(trial.start)
	if elapsed < residentTrainingWindow && trial.losses < 2 &&
		(trial.lowArea != trial.area || trial.lowYield+elapsed < residentLowYieldLimit) {
		return trial.anchor
	}
	w.bumpSpotDiag("settle:window_end")
	w.settleResidentTraining(e, trial)
	if trial.latest.LowYieldCost > 0 {
		trial.assigned = false
		trial.start = time.Time{}
		w.saveAIActor(e)
		return trial.anchor
	}
	w.chooseResidentTrainingSpot(e, trial)
	trial.begin(now)
	w.saveAIActor(e)
	return trial.anchor
}

func (w *World) settleResidentTraining(e *entity, trial *residentTrainingTrial) {
	now := w.now()
	elapsed := now.Sub(trial.start)
	trial.rate = float64(trial.exp) / max(1, elapsed.Minutes())
	trial.measured = true
	trial.outcome.Stage = w.residentCareer(e).Name
	if elapsed > 0 && e.char.Level < MaxLevel {
		if trial.lowArea != trial.area {
			trial.lowArea, trial.lowYield, trial.lowPending, trial.lowPendingXP = trial.area, 0, 0, 0
		}
		trial.lowPending += elapsed
		trial.lowPendingXP += trial.exp
		if trial.lowPending >= time.Minute {
			floor := float64(max(1, min(1500, w.game.Battle.NextLevelExp(e.char.Level)/2000)))
			measured := float64(trial.lowPendingXP) / trial.lowPending.Minutes()
			if measured < floor {
				trial.lowYield += trial.lowPending
				if trial.lowYield >= residentLowYieldLimit {
					trial.outcome.LowYieldCost = residentLowYieldScoreCost
					trial.lowYield = 0
					r := e.aiActor.resident
					r.intent, r.nextIntent = residentIntent{}, time.Time{}
					w.recordAIProfile(e.aiActor, "练级效率", fmt.Sprintf("同一练级区累计十分钟低效，实测 %.0f 经验/分、门槛 %.0f，扣 %d 分并换点",
						measured, floor, residentLowYieldScoreCost))
				}
			} else {
				trial.lowYield = 0
			}
			trial.lowPending, trial.lowPendingXP = 0, 0
		}
	}
	if spent := trial.outcome.SupplyValue; spent > 0 {
		unit := max(200, 4*w.residentCashReserve(e))
		// Scale like other resident economy decisions, and bound a single
		// expensive medicine so survival still beats preserving it.
		trial.outcome.SupplyCost = min(4, float64(spent)/float64(unit))
		if trial.outcome.SupplyCost >= 1 {
			w.recordAIProfile(e.aiActor, "练级开销", fmt.Sprintf("本段实际消耗的补品按基础价估值 %d 石币 · 练级净收益扣 %.1f 分",
				spent, trial.outcome.SupplyCost))
		}
	}
	score := trial.outcome.settle(elapsed)
	trial.points += score.PerMinute*max(1, score.Elapsed) + float64(score.CasualtyCost)
	trial.latest = &score
	if trial.known == nil {
		trial.known = make(map[int]residentTrainingSample)
	}
	hp, _ := w.maxHPMP(e)
	sample := residentTrainingSample{
		Level: e.char.Level, Score: score.PerMinute, Until: now.Add(12 * time.Minute), Avoid: trial.losses >= 2 || score.LowYieldCost > 0,
		Team: e.party != nil, MaxHP: hp, Floor: trial.floor, MeasuredAt: now, Minutes: elapsed.Minutes(),
		ExpRate: w.Rules.ExpRate,
	}
	if sample.Floor == 0 {
		sample.Floor = e.floor
	}
	outcome := w.residentSpotOutcome(e, trial)
	w.countResidentSpotOutcome(outcome, trial, elapsed, e.floor)
	// A window that ended with a defeat and settled off its floor (carried
	// home) stays a diagnostic measurement only: it is not shared as a
	// normal practice spot and earns no solo credential (#525).
	offFloorLoss := sample.Floor != e.floor && (trial.losses > 0 || score.Defeats > 0 || score.Deaths > 0)
	if outcome == spotMeasured && !offFloorLoss {
		trial.spot.XPPerMinute = float64(trial.spotXP) / max(1, elapsed.Minutes())
		sample.Spot = trial.spot
		sample.Team = trial.spot.PartySize > 1
	}
	bbsWindow := residentBBSTrainingWindow(e, trial, score, sample, elapsed)
	w.adoptResidentBBSTraining(e, bbsWindow)
	w.noteResidentBBSTraining(e, bbsWindow)
	comparison := score.withoutPracticeProof()
	trial.locationPace = 0
	if bbsWindow.baseXP > 0 && elapsed > 0 {
		pace := w.stableBBSPace(bbsWindow.started, now, bbsWindow.pace)
		if pace > 0 {
			trial.locationPace = pace
			comparison = trial.forumYield.score(score, elapsed)
		}
		sample.Base = &residentPracticeBase{XPPerMinute: bbsWindow.baseXP / max(1, bbsWindow.minutes), Score: bbsWindow.score, Pace: pace}
	}
	if active := e.aiActor.resident.decision.active; active != nil {
		active.observePractice(trial.area, trial.start, now, sample.Base)
		active.experience.observeSample(trial.area, sample)
	}
	trial.latestLocation = &comparison
	previous := trial.known[trial.area]
	if elapsed < time.Minute && !sample.Avoid && now.Before(previous.Until) &&
		(previous.Spot != nil || previous.Minutes >= 2 || previous.Avoid) {
		// A partial sample still contributes to the score, but it should
		// not displace an established route result after a short detour.
		return
	}
	sample.UnsafeUntil, sample.UnsafeLevel, sample.UnsafeParty = previous.UnsafeUntil, previous.UnsafeLevel, previous.UnsafeParty
	sample.UnsafeLoadout = previous.UnsafeLoadout
	sample.UnsafePetLoss = previous.UnsafePetLoss
	sample.PetDownAt = previous.PetDownAt
	// A single defeat carried home neither creates nor refreshes the Abu
	// solo credential (the sample has no Spot), but like a single defeat on
	// the floor it keeps a credential earned earlier; only an Avoid result
	// (two losses or low yield) drops it, as before (#525).
	if sample.Floor == 10006 && !sample.Avoid {
		sample.AbuSolo = sample.abuSoloProof()
		if sample.AbuSolo == nil {
			sample.AbuSolo = previous.abuSoloProof()
		}
	}
	sample.Shared = sample.Base != nil && sample.Base.Pace > 0 && sample.Base.Score > 0 &&
		elapsed >= time.Minute && !score.Dry && !sample.Avoid && sample.Score > 0 &&
		e.aiActor.resident.disposition.Sociability >= 2
	trial.known[trial.area] = sample
	if sample.Shared {
		trial.latestShare = &sample
		w.shareResidentPractice(e, trial.area, sample)
	}
}

// A confirmed loss follows the encounter area even if return-to-town
// interrupts a short training window before it can supply a useful sample.
// residentAreaLoss is one resident's recent fight loss in an encounter area,
// with the strength it fought with.
type residentAreaLoss struct {
	at      time.Time
	loadout residentTrainingLoadout
	party   int
}

// residentSharedLossWindow is how long one resident's loss warns the others.
const residentSharedLossWindow = time.Hour

func (w *World) shareResidentAreaLoss(area int, loss residentAreaLoss) {
	if w.residentAreaLosses == nil {
		w.residentAreaLosses = make(map[int][]residentAreaLoss)
	}
	kept := w.residentAreaLosses[area][:0]
	for _, old := range w.residentAreaLosses[area] {
		if loss.at.Sub(old.at) < residentSharedLossWindow {
			kept = append(kept, old)
		}
	}
	w.residentAreaLosses[area] = append(kept, loss)
}

// residentSharedTrainingDanger reports whether another resident lost a fight
// in this area within the last hour with a strength this resident does not
// clearly improve on, in a party no smaller. Each resident used to learn only
// from its own loss, so a dangerous route such as the Namida undersea kept
// drawing equally strong residents one after another (#523 replay 8).
func (w *World) residentSharedTrainingDanger(e *entity, area int) bool {
	losses := w.residentAreaLosses[area]
	if len(losses) == 0 {
		return false
	}
	now, party := w.now(), residentTrainingPartySize(e)
	current := w.residentTrainingLoadout(e)
	for _, loss := range losses {
		if now.Sub(loss.at) < residentSharedLossWindow && party <= loss.party && !current.clearlyStrongerThan(loss.loadout) &&
			!w.residentTrainingHasSupport(e, loss.loadout) {
			return true
		}
	}
	return false
}

// residentNativeDestinationFloor reports whether a native training route
// ends on this floor.
func residentNativeDestinationFloor(floor int) bool {
	for _, d := range residentTrainingDestinations {
		if d.script != nil && d.script.Destination.Floor == floor {
			return true
		}
	}
	return false
}

func residentTrainingPartySize(e *entity) int {
	size := 1
	if e.party != nil {
		for _, member := range e.party.slots {
			if member != nil && member != e && member.char.Level+8 >= e.char.Level {
				size++
			}
		}
	}
	return size
}

func (w *World) markResidentTrainingDanger(e *entity, area *data.EncountArea, partySize int, loadout *residentTrainingLoadout) {
	w.markResidentTrainingRisk(e, area, partySize, loadout, "战败")
}

func (w *World) observeResidentTrainingPetLoss(e *entity, area *data.EncountArea, loadout *residentTrainingLoadout) {
	if area == nil || loadout == nil {
		return
	}
	trial := &e.aiActor.resident.training
	if trial.known == nil {
		trial.known = make(map[int]residentTrainingSample)
	}
	sample, now := trial.known[area.Index], w.now()
	repeated := !sample.PetDownAt.IsZero() && !now.Before(sample.PetDownAt) && now.Sub(sample.PetDownAt) <= residentPetLossWindow
	sample.PetDownAt = now
	if repeated {
		sample.PetDownAt = time.Time{}
	}
	trial.known[area.Index] = sample
	if repeated {
		w.markResidentTrainingRisk(e, area, 1, loadout, residentTrainingPetLoss)
	}
}

// Battle settlement pauses a lost task before recording downs and risk.
// Only the current goal's outbound leg inherits the native route evidence.
func sharedGiiruTraining(e *entity) *residentSharedAssist {
	r := e.aiActor.resident
	run := r.sharedAssist
	if r.nativeRouteID != "" || run == nil || run.trainingApproach == 0 || run.closed || run.entity != e ||
		run.task == nil || run.task != e.assistTask {
		return nil
	}
	task := run.task
	t := task.training
	if t == nil || t.destination.script == nil || t.destination.script.ID != run.id {
		return nil
	}
	return run
}

func currentSharedApproach(e *entity) *residentSharedAssist {
	run := sharedGiiruTraining(e)
	if run == nil || run.task.training.area != 0 {
		return nil
	}
	return run
}

func residentSharedTrainingApproach(e *entity) *residentSharedAssist {
	run := currentSharedApproach(e)
	if run == nil {
		return nil
	}
	task := run.task
	if task.state != "running" && !(task.state == "paused" && task.reason == assistReasonBattleLost) {
		return nil
	}
	return run
}

func residentRiskRouteID(e *entity) string {
	if run := residentSharedTrainingApproach(e); run != nil {
		return run.id
	}
	return e.aiActor.resident.nativeRouteID
}

func (w *World) markResidentTrainingRisk(e *entity, area *data.EncountArea, partySize int, loadout *residentTrainingLoadout, reason string) {
	w.recordResidentTrainingRisk(e, area, partySize, loadout, reason, false)
}

func (w *World) recordResidentTrainingRisk(e *entity, area *data.EncountArea, partySize int, loadout *residentTrainingLoadout, reason string, taskClinicOwnsReturn bool) {
	r := e.aiActor.resident
	if area == nil {
		return
	}
	route := residentNativeRouteByID(residentRiskRouteID(e))
	w.rememberResidentFordeFailure(e)
	if run := sharedGiiruTraining(e); run != nil {
		// A surviving pet may win after its owner falls. In that case the
		// task is still running and would otherwise continue the same trip.
		run.trainingApproach = 0
		if run.task.state == "running" {
			detail := "练级途中" + reason + "，交回计划层"
			run.lastResult = assistTaskResult{State: assistTaskPaused, Reason: assistReasonAction, Detail: detail}
			w.cancelResidentSharedAssist(e, run, detail)
		}
	}
	if r.training.known == nil {
		r.training.known = make(map[int]residentTrainingSample)
	}
	retryAfter := 25 * time.Minute
	if loadout != nil {
		retryAfter = 0
	}
	if loadout != nil {
		loss := residentAreaLoss{at: w.now(), loadout: *loadout, party: partySize}
		w.shareResidentAreaLoss(area.Index, loss)
		if route != nil && route.Destination.Encounter != area.Index {
			w.shareResidentAreaLoss(route.Destination.Encounter, loss)
		}
	}
	sample := r.training.known[area.Index]
	sample.UnsafeUntil = w.now().Add(retryAfter)
	sample.UnsafeLevel, sample.UnsafeParty = e.char.Level, partySize
	sample.UnsafeLoadout = loadout
	sample.UnsafePetLoss = reason == residentTrainingPetLoss
	r.training.known[area.Index] = sample
	if route != nil && route.Destination.Encounter != area.Index {
		// A loss en route is evidence against paying for the same journey,
		// even when none of the destination monsters were reached.
		failed := r.training.known[route.Destination.Encounter]
		failed.UnsafeUntil, failed.UnsafeLevel, failed.UnsafeParty = sample.UnsafeUntil, sample.UnsafeLevel, sample.UnsafeParty
		failed.UnsafeLoadout = loadout
		failed.UnsafePetLoss = sample.UnsafePetLoss
		r.training.known[route.Destination.Encounter] = failed
		w.recordAIProfile(e.aiActor, "路线恢复", route.Title+"途中"+reason+"，同等战力暂缓重走这条路线")
	}
	if route := residentDungeonAt(area.Floor); route != nil && route.floor == area.Floor {
		// The first wild fight can happen at an entrance before a
		// training window opens. Avoid returning by the same entrance.
		r.training.known[-route.floor] = residentTrainingSample{UnsafeUntil: sample.UnsafeUntil, UnsafeLevel: sample.UnsafeLevel,
			UnsafeParty: sample.UnsafeParty, UnsafeLoadout: loadout, UnsafePetLoss: sample.UnsafePetLoss}
	}
	r.training.assigned = false
	r.training.replacementFloor = 0
	r.nativeRouteID, r.trainingRoute = "", nil
	if !taskClinicOwnsReturn {
		r.returning = true
	}
	floorName := fmt.Sprint(area.Floor)
	if floor := w.game.Floors[area.Floor]; floor != nil {
		floorName = floor.Name
	}
	if loadout != nil {
		hp, _ := w.maxHPMP(e)
		// On a native expedition's destination floor the neighbouring areas
		// are as strong as the one just lost; replay 9 (#523) showed residents
		// withdrawing and losing again at once. Resupply instead.
		if reason == residentTrainingWithdrawal && e.floor == area.Floor && (e.char.HP < 0 || e.char.HP*5 >= hp*3) &&
			!residentNativeDestinationFloor(area.Floor) {
			if alternative, ok := w.residentNearbyTrainingAnchor(e); ok {
				r.returning = false
				r.training.replacement, r.training.replacementFloor = alternative, e.floor
			}
		}
		w.recordAIProfile(e.aiActor, "危险练级点", floorName+reason+"。先换练级点或改善装备、战宠和队伍，再考虑回来")
		return
	}
	w.recordAIProfile(e.aiActor, "危险练级点", fmt.Sprintf("%s%s，先撤回补给，同等战力下 %.0f 分钟内改去别处", floorName, reason, retryAfter.Minutes()))
}

// A repeatable 1-XP win is a signal from the native experience formula,
// even if the static encounter estimate had recommended this spot.
// xp is the raw award before expRate, so the minimum-award detector works at any rate.
func (w *World) observeResidentOneXP(e *entity, area *data.EncountArea, xp int, result string) {
	t := &e.aiActor.resident.training
	if t.start.IsZero() || area == nil || area.Index != t.area || e.char.Level >= MaxLevel || result != "win" {
		return
	}
	if t.oneXPArea != area.Index || xp != 1 {
		t.oneXPArea, t.oneXPWins = area.Index, 0
	}
	if xp != 1 {
		return
	}
	t.oneXPWins++
	if t.oneXPWins < 3 {
		return
	}
	w.pauseResidentTraining(e)
	sample := t.known[area.Index]
	sample.Avoid, sample.Team, sample.Level = true, e.party != nil, e.char.Level
	sample.Until = w.now().Add(12 * time.Minute)
	t.known[area.Index] = sample
	t.assigned, t.replacementFloor, t.oneXPWins = false, 0, 0
	t.nextAdvice = time.Time{}
	w.recordAIProfile(e.aiActor, "换练级点", "连续三场胜利只拿到 1 经验，换到仍有收益的练级区")
}

func (w *World) chooseResidentTrainingSpot(e *entity, trial *residentTrainingTrial) {
	anchor, area, found := w.betterResidentTrainingSpot(e, trial)
	if found {
		trial.switches++
		name := w.game.Floors[e.floor].Name
		for _, clue := range residentPracticeSpots {
			if clue.x == anchor.x && clue.y == anchor.y {
				name = clue.name
				break
			}
		}
		w.recordAIProfile(e.aiActor, "换练级点", fmt.Sprintf("原地实测 %.1f 经验/分、%+.1f 评分/分，试试%s (%d,%d)",
			trial.rate, trial.latest.PerMinute, name, anchor.x, anchor.y))
		trial.area, trial.anchor = area, anchor
	}
}

func (w *World) pauseResidentTraining(e *entity) {
	trial := &e.aiActor.resident.training
	if trial.start.IsZero() {
		return
	}
	w.bumpSpotDiag("pause:" + spotDiagCaller())
	if trial.losses > 0 || trial.exp > 0 || trial.outcome.Escapes > 0 || trial.outcome.PetLevels > 0 || trial.outcome.PetDowns > 0 || trial.outcome.SupplyValue > 0 || w.now().Sub(trial.start) >= residentTrainingWindow {
		w.settleResidentTraining(e, trial)
	}
	if trial.losses >= 2 || trial.outcome.LowYieldCost > 0 {
		trial.assigned = false
	}
	trial.start = time.Time{}
}

// Practice spots are places players can recommend, not a ranking derived from
// encounter tables. Paths and encounter legality are checked by the world.
var residentPracticeSpots = []struct {
	name        string
	x, y, level int
}{
	{"渔村村口", 118, 663, 1},
	{"渔村东北草地", 156, 628, 5},
	{"萨伊那斯商道", 365, 440, 12},
	{"萨村村口", 633, 492, 1},
	{"萨村西南草地", 581, 540, 7},
}

// A dry window, a mixed window or a restored personal score has no
// comparable positive yield. Retain only the dry signal and costs, never
// character or pet advancement. A fresh observation replaces this fallback.
func (s residentTrainingScore) withoutPracticeProof() residentTrainingScore {
	return residentTrainingScore{Elapsed: s.Elapsed, Dry: s.Dry, PerMinute: min(0, s.PerMinute)}
}

func (trial *residentTrainingTrial) locationComparison(pace int) residentTrainingScore {
	if trial.latestLocation != nil && pace > 0 && pace == trial.locationPace {
		return *trial.latestLocation
	}
	return trial.latest.withoutPracticeProof()
}

func (w *World) betterResidentTrainingSpot(e *entity, trial *residentTrainingTrial) (aiWaypoint, int, bool) {
	best, bestArea, bestPost := aiWaypoint{}, 0, 0
	found := false
	now := w.now()
	pace := w.residentIdleSpeed(now)
	if trial.latest == nil {
		return aiWaypoint{}, 0, false
	}
	currentScore := trial.locationComparison(pace)
	bestGain := 0.35 + 0.15*max(0, currentScore.PerMinute)
	if e.aiActor.resident.alternateSpot {
		bestGain *= 0.7
	}
	var goals []aiWaypoint
	if e.floor == fishingOutskirts {
		for _, clue := range residentPracticeSpots {
			if e.char.Level >= clue.level {
				goals = append(goals, aiWaypoint{x: clue.x, y: clue.y})
			}
		}
	}
	current := w.residentPracticeConditions(e)
	for _, post := range w.residentBBSTrainingPosts(e, e.floor) {
		if post.Training.Area != trial.area && !post.disputedTrainingGain(e.aiActor.key) {
			goals = append(goals, aiWaypoint{x: post.Training.X, y: post.Training.Y})
		}
	}
	for key, reports := range w.aiActors.practiceReports {
		if key[0] != e.floor || key[1] == trial.area {
			continue
		}
		for _, report := range reports {
			sample, spot := report.Sample, report.Sample.Spot
			if report.Author != e.aiActor.key && spot != nil && now.Before(sample.Until) && comparableResidentPractice(current, sample) {
				goals = append(goals, aiWaypoint{x: spot.X, y: spot.Y})
			}
		}
	}
	slices.SortFunc(goals, func(a, b aiWaypoint) int {
		if a.x != b.x {
			return a.x - b.x
		}
		return a.y - b.y
	})
	for _, goal := range slices.Compact(goals) {
		if max(abs(e.x-goal.x), abs(e.y-goal.y)) > 85 {
			continue
		}
		area := w.game.Battle.AreaAt(e.floor, goal.x, goal.y)
		if area == nil || area.Index == trial.area || !w.residentTrainingSpotAllowed(e, area) {
			continue
		}
		post := 0
		// An untried recommendation gets a small exploration allowance;
		// actual past results take precedence when available.
		estimate := 0.55 + 0.7*currentScore.Experience/max(1, currentScore.Elapsed)
		if currentScore.Dry {
			estimate += 1.5 // A dry spot is worth replacing even at a neutral score.
		}
		if record, seen := trial.known[area.Index]; seen && now.Before(record.Until) && abs(record.Level-e.char.Level) < 3 {
			if record.Avoid {
				continue
			}
			estimate = record.locationScore(pace)
		} else {
			shared, ok := w.residentPracticeAdvice(e, area.Index)
			if forum, id, posted := w.residentBBSEstimate(e, e.floor, area.Index); posted {
				// A forum post is one more report, weighed like a peer's.
				if ok {
					shared = (shared + forum) / 2
				} else {
					shared, ok = forum, true
				}
				post = id
			}
			if ok {
				// Different builds may perform differently. Keep an exploration prior.
				estimate = (estimate + shared) / 2
			}
		}
		if !w.aiWalkable(e.floor, goal.x, goal.y) {
			continue
		}
		path := w.searchAIResidentPath(e, e.x, e.y, goal, 85)
		gain := estimate - currentScore.PerMinute - float64(len(path))*0.018
		if len(path) != 0 && gain > bestGain {
			best, bestArea, bestGain, found, bestPost = goal, area.Index, gain, true, post
		}
	}
	if found {
		w.markResidentBBSCandidate(e, e.floor, bestArea, bestPost)
	}
	return best, bestArea, found
}
