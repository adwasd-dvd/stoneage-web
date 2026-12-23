package world

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"
)

// EnablePersonalAgents is called at startup, before the world starts.
func (w *World) EnablePersonalAgents() error {
	if w.aiActors == nil || w.residentLedgerMode() != residentLedgerOn {
		return errors.New("personal agents require a resident roster and active work ledger")
	}
	w.aiActors.personalAgents = true
	return nil
}

// PersonalInstructions and PersonalObservation are a narrow model interface. No
// chat, credentials, arbitrary script lines or hidden facts cross it.
const PersonalInstructions = "你是石器时代的一名玩家。选 options 中完整的 长期愿望/当前行动，或 keep 保持现有计划。train 练级，team 和附近成员组队，explore 探索。按性格、愿望权重、阶段进展和以往得失自主取舍。遇到近期单练失败考虑结伴，组队失败则换方法。RecentTeam 是近期组队记录，不是邀请。论坛实测仅供参考。上一世的经验可以参考，不能继承物品、任务或资格。仅输出 goal。"

type PersonalObservation struct {
	Style                                  string
	Level, FreeSlots, PetSlots, Generation int
	RecentTeam, KnownRoute                 bool
	Guides                                 int
	Long                                   []personalWish
	Middle                                 string
	Experience                             personalLessons
	Options                                []string
}
type personalWish struct {
	ID              string
	Weight, Percent int
}
type personalLessons struct {
	SoloWins, TeamWins, SoloLoss, TeamLoss int
	LastFailure                            string
	LifeReviews                            int
	SkillUses                              int
}

// Only portable advice is inherited. Never put action handles, identifiers
// of other players, balances, checkpoints or consent in this record.
type personalMemory struct {
	Lessons personalLessons
	Focus   string
}
type personalOffer struct {
	intent      residentIntent
	actor       *entity
	ledger      *residentWorkLedger
	life        residentExperienceLife
	until       time.Time
	floor       int
	observation PersonalObservation
	used        bool
}

func (q PersonalObservation) Valid() bool {
	if len(q.Long) == 0 || len(q.Long) > 4 || len(q.Options) > 13 || !slices.Contains(q.Options, "keep") {
		return false
	}
	for _, w := range q.Long {
		if residentWishTemplateByID(w.ID) == nil {
			return false
		}
	}
	for _, opt := range q.Options {
		if opt == "keep" {
			continue
		}
		id, action, ok := strings.Cut(opt, "/")
		if !ok || !slices.Contains([]string{"team", "train", "explore"}, action) || !slices.ContainsFunc(q.Long, func(x personalWish) bool { return x.ID == id }) {
			return false
		}
	}
	return true
}

const personalReview = "个人生涯选择"

// An ordinary bid may wait up to one provider timeout. The main loop
// keeps handling emergencies, supplies and higher-priority bids throughout.
func (w *World) requestPersonalPlan(e *entity) bool {
	if !w.aiActors.personalAgents || w.aiActors.brain == nil || !w.personalFree(e) {
		return false
	}
	p, now := e.aiActor, w.now()
	if p.planning {
		return now.Before(p.personalWait)
	}
	if now.Before(p.nextPersonal) || !w.planAIActor(e, personalReview) {
		return false
	}
	p.nextPersonal = now.Add(aiModelWindow)
	p.personalWait = now.Add(10 * time.Second)
	return true
}

func ordinaryPractice(b residentBid) bool {
	return (b.Goal == "team" || b.Goal == "train" || b.Goal == "explore") && b.Quest == "" && b.Script == "" &&
		b.trainee == nil && b.trainingPets == (trainingPair{}) && b.practiceFeather == nil && b.practiceGoals == ([PetSlots]*Pet{}) &&
		b.fundedDispatch == nil && b.freightProof == nil && b.freightFiller == nil
}

func (w *World) personalOccupied(e *entity) bool {
	r := e.aiActor.resident
	return e.assistTask != nil || r.script != nil || r.sharedAssist != nil || r.returning || r.scriptCheckpoint != nil ||
		r.prepTrip != nil || r.afterSupply != nil || r.petBuffer != nil || r.bagBuffer != nil || w.residentWorkResumePending(e)
}

// An existing ledger or checkpoint owns its detour until it returns control.
// The same exclusion applies to both the caller and a prospective teammate.
func (w *World) personalFree(e *entity) bool {
	if e == nil || e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.entity != e || e.aiActor.owner != nil || e.party != nil || e.busy() || e.assistTask != nil || e.window != nil || residentHasFreight(e) {
		return false
	}
	r := e.aiActor.resident
	if w.personalOccupied(e) || r.intent.genou != nil || r.intent.heroDeparture != nil || r.intent.heroRescue != nil ||
		r.intent.heroTakeoff != nil || r.intent.heroStorage != nil || r.intent.heroFeather != nil ||
		r.intent.heroReload != nil || r.intent.heroSlotWait != nil || r.intent.heroFallback != nil ||
		r.intent.heroGate || r.intent.AfterCraft != "" || r.intent.MarketReturn {
		return false
	}
	l := r.workLedger
	return l != nil && w.residentLedgerPlanReady(e, l) && !l.fromPreviousLife(e) && len(l.Stack) == 0 &&
		l.planner.pending == nil && l.planner.training == nil && l.planner.withdrawal == nil && l.planner.revisit == nil && !w.now().Before(r.intent.Until)
}

func (w *World) personalObservation(e *entity) PersonalObservation {
	r := e.aiActor.resident
	l := r.workLedger
	q := PersonalObservation{Style: r.disposition.Style, Level: e.char.Level, FreeSlots: w.freeBagSlots(e), PetSlots: e.pets.freeCount(), Middle: w.residentCareer(e).Name, Options: []string{"keep"}}
	if r.livelihood != nil {
		q.Generation = r.livelihood.Generation
	}
	if l.Agent != nil {
		q.Experience = l.Agent.Lessons
	}
	// Filter by map, pace, party, levels, expiry, independent author and
	// failed verifications through the same knowledge reader as the planner.
	q.Guides = len(w.residentBBSTrainingPosts(e, e.floor))
	_, q.KnownRoute = w.residentLocalTrainingEstimate(e)
	if w.residentBBSEnabled() {
		for _, p := range w.aiActors.bbs.posts {
			if p != nil && p.Board == residentBBSBoardTeam && p.Author != e.aiActor.key && p.Event != nil && p.Event.Floor == e.floor && p.Created <= w.now().Unix() && w.now().Unix()-p.Created < 300 {
				q.RecentTeam = true
				break
			}
		}
	}
	opts := w.residentOptions(e)
	peer := slices.Contains(opts, "team") && w.residentSocialPeer(e) != nil
	for _, wish := range l.Wishes {
		if !l.residentLedgerPlanWishAllowed(wish.ID) {
			continue
		}
		v, _ := residentWishTemplateByID(wish.ID).progress(w, e)
		q.Long = append(q.Long, personalWish{wish.ID, wish.Weight, int(100 * v)})
		if slices.Contains(opts, "rest") || w.residentDiscretionaryGold(e) <= 0 {
			continue
		}
		for _, goal := range []string{"team", "train", "explore"} {
			if !w.residentWorkBlocked(e, residentBid{Goal: goal}) && slices.Contains(opts, goal) && (goal != "team" || peer) {
				q.Options = append(q.Options, wish.ID+"/"+goal)
			}
		}
	}
	return q
}

func (w *World) offerPersonalPlan(e *entity) *personalOffer {
	if !w.aiActors.personalAgents || !w.personalFree(e) {
		return nil
	}
	q := w.personalObservation(e)
	if !q.Valid() {
		return nil
	}
	return &personalOffer{intent: e.aiActor.resident.intent, actor: e, ledger: e.aiActor.resident.workLedger, life: residentExperienceLifeOf(e), until: w.now().Add(30 * time.Second), floor: e.floor, observation: q}
}

func (w *World) applyPersonalPlan(a *personalOffer, goal string) bool {
	if a == nil || a.used {
		return false
	}
	a.used = true
	e := a.actor
	if !w.aiActors.personalAgents || !w.personalFree(e) || e.aiActor.resident.intent != a.intent ||
		e.aiActor.resident.workLedger != a.ledger || residentExperienceLifeOf(e) != a.life || e.floor != a.floor ||
		!w.now().Before(a.until) || !slices.Contains(a.observation.Options, goal) {
		return false
	}
	q := w.personalObservation(e)
	if !reflect.DeepEqual(q, a.observation) {
		return false
	}
	if goal == "keep" {
		if stats := w.aiActors.agentMetrics; stats != nil {
			stats.Accepted++
		}
		return true
	}
	wish, action, _ := strings.Cut(goal, "/")
	if !w.setResidentIntent(e, action, "个人生涯 · "+residentWishTitle(wish)) {
		return false
	}
	if stats := w.aiActors.agentMetrics; stats != nil {
		stats.Accepted++
	}
	l := a.ledger
	if l.Agent == nil {
		l.Agent = &personalMemory{}
	}
	l.Agent.Focus = wish
	l.planner.wish = wish
	l.adjustWish(wish, 5)
	w.rebuildResidentWorkPlan(e, l, w.now())
	w.saveAIActor(e)
	return true
}

// Record field settlements, never inferred wins from an intent or a BBS post.
type agentMetrics struct{ Wins, TeamWins, Losses, Experience, STWDoses, ActivePetXP, Accepted int }

func (w *World) reflectPersonalBattle(e *entity, room *battleRoom, won, lost bool, xp int) {
	if room.pvp || room.npc != nil || room.onEnd != nil || (!lost && (!won || xp <= 0)) {
		return
	}
	if stats := w.aiActors.agentMetrics; stats != nil {
		if lost {
			stats.Losses++
		} else {
			stats.Experience += xp
			stats.Wins++
			if len(room.members) > 1 {
				stats.TeamWins++
			}
		}
	}
	if !w.aiActors.personalAgents {
		return
	}
	l := e.aiActor.resident.workLedger
	if l == nil || l.fromPreviousLife(e) {
		return
	}
	if l.Agent == nil {
		l.Agent = &personalMemory{}
	}
	s := &l.Agent.Lessons
	team := len(room.members) > 1
	switch {
	case lost && team:
		s.TeamLoss++
		s.LastFailure = "team"
	case lost:
		s.SoloLoss++
		s.LastFailure = "train"
	case team:
		s.TeamWins++
		if s.LastFailure == "team" {
			s.LastFailure = ""
		}
	default:
		s.SoloWins++
		if s.LastFailure == "train" {
			s.LastFailure = ""
		}
	}
}

// A learned tactic may only break ties among ordinary, currently safe
// training bids. Never promote paid travel, an old objective or a script.
func (w *World) preferPersonalPractice(e *entity, ranking *[13]residentBid) {
	if !w.aiActors.personalAgents || !w.personalFree(e) || slices.Contains(w.residentOptions(e), "rest") {
		return
	}
	m := e.aiActor.resident.workLedger.Agent
	if m == nil || !ordinaryPractice(ranking[0]) || (ranking[0].Goal != "team" && ranking[0].Goal != "train") {
		return
	}
	s := m.Lessons
	want := ""
	if s.TeamWins >= 2 && s.TeamWins > s.TeamLoss && s.LastFailure != "team" {
		want = "team"
	}
	if s.LastFailure == "team" && s.SoloWins > s.SoloLoss {
		want = "train"
	}
	if want == "" || want == ranking[0].Goal {
		return
	}
	for i, b := range ranking {
		if b.Goal == want && ordinaryPractice(b) && !w.residentWorkBlocked(e, b) && b.Rate > 0 && b.Rate >= ranking[0].Rate-.5 && slices.Contains(w.residentOptions(e), want) {
			if want == "team" && w.residentSocialPeer(e) == nil {
				return
			}
			promoteResidentLedgerBid(ranking, i)
			m.Lessons.SkillUses++
			return
		}
	}
}

// A flag-driven quest can be re-evaluated after a clinic or inventory
// detour. Positional scripts, purchases and other special routes keep
// their own validators. Do not manufacture a second checkpoint.
func (w *World) pauseAgentSupply(e *entity, run *residentScriptRun) bool {
	r := e.aiActor.resident
	if !w.aiActors.personalAgents || !r.returning || run != r.script || run == nil || run.activityID != heroWaterStonePlan ||
		run.script == nil || len(run.script.Code) != 1 || run.pc != 0 || len(run.stack) != 0 || run.script != w.aiActors.scripts[run.entryID] ||
		r.scriptCheckpoint != nil || r.sharedAssist != nil || e.assistTask != nil || e.party != nil || e.busy() || e.window != nil ||
		e.aiActor.owner != nil || e.char.HP == 0 || run.help != nil || run.casualtyCost != 0 || r.defeats != 0 || !w.now().Before(run.expires) ||
		!w.suspendResidentScript(e, "圣石途中返村补给") {
		return false
	}
	return true
}
