package world

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

const (
	aiActorIDBase = 500000000
	aiTickGap     = 800 * time.Millisecond
)

type aiActorProfile struct {
	mmCareOnly       bool // isolated acquisition/training trials, never a blessing authorization
	mmTarget         *Pet
	mmBinding        *mmVeteranBinding
	mmBattleFallback bool
	mmPracticeOnly   bool
	mmDeaths         int
	inSceneryTalk    bool

	settlingMountFlight bool

	inSceneryBattle    bool
	meeting            *commissionMeeting
	commission         store.Commission
	key, role          string
	medic              bool
	starterPet         int
	residentSlot       int
	retiring           bool
	char               store.Character
	entity             *entity
	petFollower        *entity
	petCareInitialized bool
	owner              *entity
	nextStep           time.Time
	pacedStep          time.Time // Last default deadline, distinct from a wait set by a behavior.
	goal, tactic       string
	nextPlan, nextChat time.Time
	planning, chatting bool
	suspended          bool
	sparring           bool      // temporary summon resident (#495): never saved, ranked or eliminated
	sparringFor        *entity   // the human the sparring resident was created for
	lingerUntil        time.Time // a released sparring resident waits for its human until then
	modelCalls         [3]time.Time
	resident           *aiResident
	history            []aiActorMilestone
	lastStateLine      aiStateLine // transient, never copied into the save

	genouPaidSnapshot json.RawMessage // bound to char, then resolved on final pet instances
}

type aiActorRoster struct {
	// Optional exclusive step for isolated game-tool drivers. Never run
	// the autonomous planner or change its loadout under an active driver.
	pilot                                                 func(*entity)
	nativeSteps                                           uint64
	stallModelDecisions, stallProposals                   uint64
	stallModelMetered, stallModelInput, stallModelOutput  uint64
	modelUsage                                            aiModelUsage
	scriptHelp                                            ScriptHelpStatus
	activityReviews                                       ActivityReviewStats
	arrivals                                              ArrivalStats
	profiles                                              []*aiActorProfile
	nextTick                                              time.Time
	nextBattleTick                                        time.Time
	brain                                                 *AIActorBrain
	training                                              map[int][]data.EncountArea
	routeSearch                                           aiRouteSearch
	scriptTravel                                          map[int][]activities.Route
	scripts                                               map[string]*activities.Script
	activityScripts                                       map[string]*activities.Script
	scriptStarts                                          map[int][]residentScriptEntry
	bagKeep                                               *residentItemKeep // items programs and plans need (#646)
	scriptReviews                                         map[residentScriptFrame]time.Time
	line                                                  int
	evidenceKey                                           string
	scriptEvidence                                        map[string]residentScriptEvidence
	stwReports                                            []stwReport
	practiceReports                                       map[[2]int][]residentPracticeReport
	verifiedPractice                                      map[string]bool
	bbs                                                   *residentBBS // resident forum (#525); nil when off
	ruleDecisions, modelDecisions, acceptedModelDecisions uint64
	activeScriptTrials                                    int
	nextSOTSignup                                         time.Time
	scriptResume                                          residentScriptResumeStats // #657
	expeditions                                           bool
	adaptiveTraining                                      bool
	fixedLevelingCampaign                                 bool
	petFirstCampaign                                      bool
	mmRecoverBlocked                                      bool // explicit isolated recovery opt-in, never loaded from a save
	mmReplayBatch                                         bool // explicit opt-in for trials and synthetic replays only
	mmUseResidualStones                                   bool
	mmDiscardRejected, mmDiscardSurplus                   bool
	goalSegments                                          bool
	petSwap                                               bool // residents use the assist's automatic pet swap (#623)
	residentRescue                                        bool
	nextPublicResidentChat                                time.Time
	petCatalog                                            *residentExchangeCatalog
	exchangeQuota                                         *ResidentExchangeQuota
	spendFunnel                                           ResidentSpendFunnel // #608, aggregate only
	elimination                                           residentEliminationState
	eliminationZone                                       *time.Location
	eliminationEnabled                                    bool
	scoreV2                                               bool // behavior score v2 (#552)
	eliminationWait                                       time.Time
	sparring                                              []*aiActorProfile // temporary summon residents, outside profiles
	summonSparring                                        bool
	summons                                               ResidentSummonStats
	humanHabits                                           map[string]*humanHabitBand // aggregate human play samples (#495)
	habitSessions                                         map[*entity]*humanHabitSession
	reincarnateAll                                        map[string]bool
	eliminationHours                                      []int
	waitCap                                               residentWaitCapPolicy
	waitEscalations                                       ResidentWaitEscalations
	spotDiag                                              map[string]uint64 // measured-spot outcomes of settled training windows (#525)
	decisionPoint                                         bool
	workLedger                                            residentLedgerMode // #615
	ledgerPlanner                                         bool
	workLedgerStats                                       ResidentWorkLedgerStats // #615, aggregate only
	dangerRetry                                           bool
	decisions                                             ResidentDecisionStats
	trainingReturns                                       map[trainingReturnKey]trainingReturn
	fusion                                                ResidentFusionMetrics // #584, aggregate only
	warpTiles                                             map[[2]int][]aiWaypoint
}

// EnableAIResidentExpeditions lets the regular world loop use proven training routes.
// Call after LoadAIActors and before starting World.Run.
func (w *World) EnableAIResidentExpeditions() {
	if w.aiActors != nil {
		w.aiActors.expeditions = true
		w.aiActors.adaptiveTraining = true
	}
}

// EnableFixedResidentLevelingCampaign opts into the separate two-resident
// leveling exercise. Call after loading the roster, before starting World.Run.
func (w *World) EnableFixedResidentLevelingCampaign() {
	if w.aiActors != nil {
		w.aiActors.fixedLevelingCampaign = true
	}
}

// EnableMMTrainingCampaign opts the existing pair of experimental profiles
// into the MM-first route. Normal resident worlds leave both switches off.
func (w *World) EnableMMTrainingCampaign() {
	if w.aiActors != nil && w.aiActors.fixedLevelingCampaign {
		w.aiActors.petFirstCampaign = true
		for _, p := range w.aiActors.profiles {
			if e := p.entity; e != nil && w.startMMTarget(e) {
				w.saveAIActor(e)
			}
		}
	}
}

type aiActorSave struct {
	Trio      *trioResume       `json:"trioTraining,omitempty"`
	MMBinding *mmVeteranBinding `json:"aiMMBinding,omitempty"`
	store.Character
	SouthFollowUp      *southFollowUp                      `json:"aiSouthFollowUp,omitempty"`
	AbuVisit           string                              `json:"aiAbuVisit,omitempty"`
	Goal               string                              `json:"aiGoal,omitempty"`
	Mount              *string                             `json:"aiMount,omitempty"`
	History            []aiActorMilestone                  `json:"aiHistory,omitempty"`
	TrainingRate       *float64                            `json:"aiTrainingRate,omitempty"`
	TrainingScore      *residentTrainingScore              `json:"aiTrainingScore,omitempty"`
	BehaviorScore      *residentBehaviorScore              `json:"aiBehaviorScore,omitempty"`
	BehaviorLedger     *residentBehaviorLedger             `json:"aiBehaviorLedger,omitempty"`
	Livelihood         *residentLivelihood                 `json:"aiLivelihood,omitempty"`
	ScriptExperience   map[string]residentScriptExperience `json:"aiScriptExperience,omitempty"`
	AssistWorkflow     *residentAssistWorkflowCheckpoint   `json:"aiAssistWorkflow,omitempty"`
	ScriptCheckpoint   *scriptCheckpoint                   `json:"aiScriptCheckpoint,omitempty"` // #657
	QuarryPaidRoute    string                              `json:"aiQuarryPaidRoute,omitempty"`
	GenouPaid          json.RawMessage                     `json:"aiGenouPaid,omitempty"`
	GenouGuardLosses   map[int]genouGuardLoss              `json:"aiGenouGuardLosses,omitempty"`
	GenouTrip          *residentGenouTrip                  `json:"aiGenouTrip,omitempty"`
	HeroDeparture      *residentHeroDeparture              `json:"aiHeroDeparture,omitempty"`
	HeroSaleExit       bool                                `json:"aiHeroSaleExit,omitempty"`
	HeroGateUntil      *time.Time                          `json:"aiHeroGateUntil,omitempty"`
	HeroGuard          *heroGuardLoss                      `json:"aiHeroGuard,omitempty"`
	GuardNotes         map[string]residentGuardNote        `json:"aiGuardNotes,omitempty"`
	NativeRouteFees    map[string]time.Time                `json:"aiNativeRouteFees,omitempty"`
	NextBackupStorage  time.Time                           `json:"aiNextBackupStorage,omitzero"`
	DeferredHunt       *residentDeferredHunt               `json:"aiDeferredHunt,omitempty"`
	Fusion             *residentFusionPlan                 `json:"aiFusion,omitempty"`
	RecordPoint        *residentRecordPoint                `json:"aiRecordPoint,omitempty"`
	CraftExperience    map[string]residentCraftExperience  `json:"aiCraftExperience,omitempty"`
	RestorePetHealth   bool                                `json:"aiRestorePetHealth,omitempty"`
	TrainingPoints     float64                             `json:"aiTrainingPoints,omitempty"`
	HelpPoints         int                                 `json:"aiHelpPoints,omitempty"`
	Milestones         map[string]int                      `json:"aiMilestones,omitempty"`
	Career             *residentCareer                     `json:"aiCareer,omitempty"`
	CareerProgress     *residentCareerProgress             `json:"aiCareerProgress,omitempty"`
	MarefiaPlan        string                              `json:"aiMarefiaPlan,omitempty"`
	Intent             *residentIntent                     `json:"aiIntent,omitempty"`
	Disposition        *residentDisposition                `json:"aiDisposition,omitempty"`
	Contacts           map[string]residentContact          `json:"aiContacts,omitempty"`
	Contributions      []residentContribution              `json:"aiContributions,omitempty"`
	FamilyName         string                              `json:"aiFamilyName,omitempty"`
	TradeMerit         *residentTradeMerit                 `json:"aiTradeMerit,omitempty"`
	Credit             residentCredit                      `json:"aiCredit,omitzero"`
	FreightAccount     residentFreightAccount              `json:"aiFreightAccount,omitzero"`
	FreightRoadSeconds int                                 `json:"aiFreightRoadSeconds,omitempty"`
	PracticeSpots      map[int]residentTrainingSample      `json:"aiPracticeSpots,omitempty"`
	Returning          bool                                `json:"aiReturning,omitempty"`
	GemRestock         *residentGemRestock                 `json:"aiGemRestock,omitempty"`
	YamRoad            *assistRoutePoint                   `json:"aiYamRoad,omitempty"`
	MarjuRoad          *assistRoutePoint                   `json:"aiMarjuRoad,omitempty"`
	JiajiaRetreat      *residentJiajiaCrystalRetreat       `json:"aiJiajiaRetreat,omitempty"`
	FreightWalkHome    bool                                `json:"aiFreightWalkHome,omitempty"`
	TrainingSteps      int                                 `json:"aiTrainingSteps,omitempty"`
	Resupplied         bool                                `json:"aiResupplied,omitempty"`
	Defeats            int                                 `json:"aiDefeats,omitempty"`
	ClinicVisited      bool                                `json:"aiClinicVisited,omitempty"`
	AlternateSpot      bool                                `json:"aiAlternateSpot,omitempty"`
	PetCareInitialized bool                                `json:"aiPetCareInitialized,omitempty"`
	// WorkLedger is the resident's ledger (#615). Older binaries ignore the key.
	WorkLedger *residentWorkLedger `json:"aiWorkLedger,omitempty"`
}

type aiActorTemplate struct {
	key, name, role string
	level, pet      int
	medic           bool
}

var aiActorTemplates = []aiActorTemplate{
	{"sprout", "石芽·AI", "新手向导", 1, 1, false},
	{"fern", "青蕨·AI", "护卫", 5, 2, false},
	{"shore", "听潮·AI", "随队医护", 12, 3, true},
	{"flint", "火石·AI", "前锋", 24, 4, false},
	{"reef", "礁芽·AI", "渔村练级者", 1, 1, false},
	{"tide", "汐禾·AI", "渔村行旅医护", 3, 2, true},
	{"shell", "拾贝·AI", "渔村拾贝人", 2, 3, false},
	{"seabreeze", "海风·AI", "渔村练级者", 4, 4, false},
	{"float", "浮子·AI", "渔村行旅医护", 3, 1, true},
	{"shoal", "浅滩·AI", "渔村练级者", 1, 2, false},
	{"sail", "纸帆·AI", "渔村见习航手", 2, 1, false},
	{"sandbar", "沙洲·AI", "渔村练级者", 5, 4, false},
	{"rope", "小索·AI", "渔村练级者", 2, 2, false},
	{"reed", "苇青·AI", "渔村行旅医护", 3, 3, true},
	{"cloud", "潮云·AI", "渔村练级者", 3, 4, false},
	{"moon", "湾月·AI", "渔村练级者", 2, 1, false},
	{"farshore", "远岸·AI", "渔村练级者", 4, 2, false},
	{"light", "岸灯·AI", "渔村行旅医护", 4, 3, true},
	{"brine", "盐花·AI", "渔村练级者", 1, 1, false},
	{"anchor", "铁锚·AI", "渔村练级者", 5, 4, false},
	{"samugir-maple", "枫梢·AI", "萨姆吉尔练级者", 2, 1, false},
	{"samugir-wood", "青木·AI", "萨姆吉尔行旅医护", 4, 2, true},
}

const (
	aiCompanionProfiles = 4 // Keep the original four profiles' IDs stable.
	DefaultAIResidents  = 8
	MaxAIResidents      = 16
)

// LoadAIActors prepares a durable, line-specific roster before World.Run.
func (w *World) LoadAIActors(ctx context.Context, line, residents int) error {
	return w.loadAIActors(ctx, line, residents, false)
}

func (w *World) LoadUnifiedAIActors(ctx context.Context, line, residents int) error {
	return w.loadAIActors(ctx, line, residents, true)
}

func (w *World) loadAIActors(ctx context.Context, line, residents int, unified bool) error {
	if line < 1 || line > 100000 {
		return fmt.Errorf("invalid AI roster line %d", line)
	}
	if residents < 0 || residents > MaxAIResidents {
		return fmt.Errorf("AI residents must be between 0 and %d", MaxAIResidents)
	}
	var arrivals []struct {
		Key      string
		Template string
		ID       int
	}
	if unified {
		prefix := fmt.Sprintf("ai-player:v1:%d:", line)
		raw, err := w.db.GetKV(ctx, fmt.Sprintf("resident-roster:v1:%d", line))
		if err != nil {
			return err
		}
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &arrivals); err != nil {
				return fmt.Errorf("load merged resident roster: %w", err)
			}
		}
		if len(arrivals) > 48 {
			return fmt.Errorf("too many merged residents: %d", len(arrivals))
		}
		keys, ids := map[string]bool{}, map[int]bool{}
		for _, a := range arrivals {
			if !strings.HasPrefix(a.Key, prefix+"arrival-") || a.ID < 504000000 || a.ID >= 505000000 ||
				keys[a.Key] || ids[a.ID] {
				return fmt.Errorf("invalid merged resident identity: %s", a.Key)
			}
			keys[a.Key], ids[a.ID] = true, true
		}
	}
	roster := &aiActorRoster{line: line, training: make(map[int][]data.EncountArea),
		practiceReports: make(map[[2]int][]residentPracticeReport), verifiedPractice: make(map[string]bool)}
	if residents > 0 || unified {
		quota, err := w.loadResidentExchangeQuota(ctx)
		if err != nil {
			return err
		}
		roster.exchangeQuota = quota
		if err := w.loadResidentElimination(ctx, roster); err != nil {
			return err
		}
	}
	if bd := w.game.Battle; bd != nil {
		for _, area := range bd.Areas {
			if area.ZOrder > 0 {
				roster.training[area.Floor] = append(roster.training[area.Floor], area)
			}
		}
	}
	var medicine *data.ItemDef
	for _, def := range w.game.Items {
		if def.Cost > 0 && !def.DropAtLogout && !strings.HasPrefix(def.Name, "*") && isBattleRecovery(def) &&
			(medicine == nil || def.Cost < medicine.Cost || (def.Cost == medicine.Cost && def.ID < medicine.ID)) {
			medicine = def
		}
	}
	baseCount := aiCompanionProfiles + residents
	fishing := w.fishingResidentCircuit()
	for slot := range baseCount + len(arrivals) {
		i := slot
		imported := slot >= baseCount
		// Place two new Samugir residents early in the selectable roster while
		// keeping the previous template indices and saved character IDs stable.
		switch {
		case imported:
			a := arrivals[slot-baseCount]
			i = slices.IndexFunc(aiActorTemplates, func(t aiActorTemplate) bool { return t.key == a.Template })
			if i < aiCompanionProfiles {
				return fmt.Errorf("unknown template for merged resident %s", a.Key)
			}
		case slot == aiCompanionProfiles+6 || slot == aiCompanionProfiles+7:
			i += 10
		case slot >= aiCompanionProfiles+8:
			i -= 2
		}
		template := aiActorTemplates[i]
		id := aiActorIDBase + line*aiCompanionProfiles + i
		key := fmt.Sprintf("ai-player:v1:%d:%s", line, template.key)
		p := &aiActorProfile{key: key, role: template.role, medic: template.medic, starterPet: template.pet}
		if i >= aiCompanionProfiles {
			index := i - aiCompanionProfiles
			id = aiActorIDBase + 500000 + line*8 + index
			if index >= 16 {
				id = aiActorIDBase + 2400000 + (line-1)*2 + (index - 16)
			} else if index >= 8 {
				id = aiActorIDBase + 1500000 + (line-1)*8 + (index - 8)
			}
			order := slot - aiCompanionProfiles
			p.resident = newAIResident(order % MaxAIResidents)
			p.residentSlot = order
			if order >= 2 {
				p.nextStep = w.now().Add(time.Duration(order) * 2400 * time.Millisecond)
			}
		}
		if imported {
			a := arrivals[slot-baseCount]
			id, key = a.ID, a.Key
			p.key = key
			p.nextStep = w.now().Add(time.Duration(2+slot-baseCount) * time.Second)
		}
		if p.resident != nil {
			p.resident.disposition = newResidentDisposition(p.key)
		}
		saved, err := w.db.GetKV(ctx, key)
		if err != nil {
			return err
		}
		restorePetHealth := false
		if saved != "" {
			var state aiActorSave
			if err := json.Unmarshal([]byte(saved), &state); err != nil {
				return fmt.Errorf("read AI profile %s: %w", template.key, err)
			}
			p.char, p.goal, p.history = state.Character, state.Goal, state.History
			if p.resident != nil && strings.Contains(p.goal, " · 脚本第 ") {
				p.goal = "" // Active legacy scripts are not restored from resident saves.
			}
			for i := range p.history {
				if p.history[i].Seq == 0 {
					p.history[i].Seq = i + 1
				}
			}
			p.petCareInitialized = state.PetCareInitialized
			if p.resident != nil {
				p.mmBinding = state.MMBinding
				restorePetHealth = state.RestorePetHealth
				if state.Disposition != nil && state.Disposition.Style != "" {
					state.Disposition.Personality = state.Disposition.Personality.fillMissing(p.resident.disposition.Personality)
					p.resident.disposition = *state.Disposition
				}
				p.resident.contacts, p.resident.contributions = state.Contacts, state.Contributions
				p.resident.training.latest, p.resident.helpPoints = state.TrainingScore, state.HelpPoints
				p.resident.training.points = state.TrainingPoints
				p.resident.milestones = state.Milestones
				for i := 1; i <= transMax; i++ {
					delete(p.resident.milestones, fmt.Sprintf("rebirth:%d", i))
				}
				if state.CareerProgress != nil {
					p.resident.progress = *state.CareerProgress
				}
				if state.TradeMerit != nil {
					p.resident.tradeMerit = *state.TradeMerit
				}
				if state.BehaviorLedger != nil {
					p.resident.ledger = *state.BehaviorLedger
				}
				if state.BehaviorScore == nil || state.BehaviorScore.Total != state.behaviorTotal() {
					// Existing saves initialize at the existing total. Migration
					// and administrative score resets are not game behavior.
					state.BehaviorScore = &residentBehaviorScore{Total: state.behaviorTotal()}
				}
				p.resident.behaviorScore = state.BehaviorScore
				p.resident.credit = state.Credit
				p.resident.freightAccount = state.FreightAccount
				p.resident.freightRoadSeconds = state.FreightRoadSeconds
				p.resident.livelihood = state.Livelihood
				p.resident.scriptExperience = state.ScriptExperience
				p.resident.guardNotes = state.GuardNotes
				p.resident.assistWorkflow = w.restoreResidentAssistWorkflow(state.AssistWorkflow)
				p.resident.scriptCheckpoint = state.ScriptCheckpoint
				p.resident.trio = state.Trio
				if f := state.SouthFollowUp; f.valid(state.Floor, state.X, state.Y, w.now()) && state.ScriptCheckpoint == nil {
					p.resident.lastScript, p.resident.followUpUntil = f.From, f.Until
					p.resident.lastScriptUntil = f.Until.Add(residentSharedAssistCooldown - residentFollowUpWindow)
				}
				p.resident.abuVisit = state.AbuVisit
				p.resident.restoreTravelFees(&state, w.now())
				if p.owner == nil {
					p.resident.genouGuardLosses = validGenouLosses(state.GenouGuardLosses, p.char.ID, p.char.Trans, w.now())
					p.genouPaidSnapshot = state.GenouPaid
				}
				p.resident.nextBackupStorage = state.NextBackupStorage
				p.resident.deferredHunt = state.DeferredHunt
				if state.Fusion != nil {
					p.resident.fusion = *state.Fusion
				}
				if state.RecordPoint != nil {
					p.resident.recordPoint = *state.RecordPoint
				}
				p.resident.craftExperience = state.CraftExperience
				p.resident.training.known = state.PracticeSpots
				for area, sample := range state.PracticeSpots {
					if sample.shareablePractice() && w.now().Before(sample.Until) {
						roster.rememberPracticeReport([2]int{sample.Floor, area}, residentPracticeReport{key, sample})
						if latest := p.resident.training.latestShare; sample.Spot != nil && (latest == nil || sample.Until.After(latest.Until)) {
							p.resident.training.latestShare = &sample
						}
					}
				}
				for milestone := range state.Milestones {
					if receipt, ok := strings.CutPrefix(milestone, "knowledge:"); ok && strings.HasPrefix(receipt, "练级:") {
						roster.verifiedPractice[receipt] = true
					}
				}
				if d := state.HeroDeparture; d != nil {
					if state.GenouTrip == nil && state.HeroGateUntil == nil && state.Intent == nil && !state.Returning && state.ScriptCheckpoint == nil && d.valid(w.now(), state.NativeRouteFees[heroEntryFareKey]) {
						p.resident.intent = residentIntent{heroDeparture: d}
					}
				} else if a := state.GenouTrip; a != nil {
					if a.Script != "" && state.Intent == nil && state.HeroGateUntil == nil && !state.Returning && state.ScriptCheckpoint == nil && w.now().Before(a.Until) {
						p.resident.intent = residentIntent{genouReload: a}
					}
				} else if until := state.HeroGateUntil; until != nil && state.Intent == nil && !state.Returning && state.ScriptCheckpoint == nil &&
					w.now().Before(*until) && until.Equal(state.NativeRouteFees[heroEntryFareKey]) {
					// No ranking, payment authority or previous intent deadline.
					p.resident.intent = residentIntent{heroGate: true, heroReload: until}
				} else if state.Intent != nil && w.now().Before(state.Intent.Until) && !legacyBagSale(*state.Intent) {
					p.resident.intent = *state.Intent
				} else if state.Returning && state.Intent != nil && state.Intent.MarketReturn && ordinaryMarketTrip(*state.Intent) {
					p.resident.intent = residentIntent{Goal: "market", MarketReturn: true, Until: w.now()}
				}
				if state.TrainingRate != nil {
					p.resident.training.rate, p.resident.training.measured = *state.TrainingRate, true
				}
				p.resident.returning, p.resident.trainingSteps = state.Returning, state.TrainingSteps
				p.resident.gemRestock = state.GemRestock
				p.resident.marjuRoad = state.MarjuRoad
				p.resident.yamRoad = state.YamRoad
				p.resident.jiajiaCrystalRetreat = state.JiajiaRetreat
				p.resident.freightWalkHome = state.FreightWalkHome
				p.resident.resupplied = state.Resupplied
				p.resident.defeats = state.Defeats
				p.resident.clinicVisited, p.resident.alternateSpot = state.ClinicVisited, state.AlternateSpot
				p.resident.workLedger = state.WorkLedger
				p.resident.heroSaleExit = state.HeroSaleExit
			}
		} else if imported {
			return fmt.Errorf("merged resident has no save: %s", key)
		} else {
			p.char = store.Character{Level: template.level, Sprite: data.PlayerSprites[(i*4)%len(data.PlayerSprites)], HP: -1, MP: -1,
				Vital: 5 + template.level, Str: 5 + template.level, Tgh: 5 + template.level/2,
				Dex: 5 + template.level/2, Earth: 5, Water: 5, Elder: -1, Gold: 100}
			// Use an ordinary starter weapon where it exists in this data set.
			inv := &inventory{}
			if def := w.game.Items[0]; def != nil && def.Type <= data.ItemBow {
				inv[data.SlotArm] = w.newItem(def)
			}
			if template.medic && medicine != nil {
				for range 3 {
					w.addItem(inv, w.newItem(medicine))
				}
			}
			p.char.Items = inv.String()
			if p.resident != nil {
				p.char.Hometown = 1
				if i >= aiCompanionProfiles+16 {
					p.char.Hometown = 0
				}
				p.char.Earth, p.char.Water = 10, 0
				p.char.Tgh, p.char.Dex = 10+template.level, 10+template.level
			}
		}
		if p.resident != nil && p.char.Hometown == 0 {
			p.resident.circuit = &samugirCircuit
		} else if p.resident != nil {
			p.resident.circuit = fishing
		}
		if p.resident != nil && p.resident.recordPoint.Village != 0 {
			// Moved its record point at a totem (切换记录点, #592).
			if c := w.residentRecordPointCircuit(p.resident.recordPoint.Village); c != nil {
				p.resident.circuit = c
			}
		}
		if p.resident != nil && p.resident.livelihood != nil && p.resident.livelihood.Generation > 1 {
			gen := p.resident.livelihood.Generation
			if gen > 200 || p.char.ID != residentGenerationID(line, p.residentSlot, gen) || p.char.Name == "" {
				return fmt.Errorf("replacement resident save identity does not match: %s", key)
			}
		} else if imported {
			if p.char.ID != int64(id) || p.char.Name == "" {
				return fmt.Errorf("merged resident save identity does not match: %s", key)
			}
		} else {
			p.char.ID = int64(id)
			if p.char.Name == "" {
				p.char.Name = template.name
			}
		}
		bag := w.loginPets(p.char.Pets)
		paid := loadGenouPaid(p.genouPaidSnapshot, p.char, bag, w.now())
		storedBattle := bag.Battle
		if w.RecordAIHistory && len(p.history) == 0 {
			if saved == "" {
				w.recordAIProfile(p, "创建", fmt.Sprintf("以 Lv.%d 开始冒险", p.char.Level))
			} else {
				w.backfillAIProfile(p, bag)
			}
		}
		// An empty carried roster is valid after storage or an exchange.
		// A replacement bag would also erase stored pets and ride licences.
		// New generations receive their own starter in the succession path.
		if bd := w.game.Battle; saved == "" && !imported && bag.freeCount() == PetSlots && bd != nil {
			if enemy := bd.Enemies[template.pet]; enemy != nil && bd.Temps[enemy.TempNo] != nil {
				bag = parsePets(w.StarterPetBag(template.pet, p.char.ID))
				w.recordAIProfile(p, "初始配置", "发放模板出生宠 "+bag.Pets[0].Name)
			}
		}
		if saved == "" && !imported && p.resident != nil && w.game.Battle != nil {
			inv := parseInventory(p.char.Items)
			if gifts := w.addResidentStarterGifts(w.residentPetCatalogFor(roster), &p.resident.ledger, inv, 0); len(gifts) > 0 {
				w.recordAIProfile(p, "新手礼物", "获赠 "+strings.Join(gifts, "、"))
			}
			p.char.Items = inv.String()
		}
		if !p.petCareInitialized {
			withMount := template.key == "reef" || template.key == "samugir-maple" || template.key == "flint"
			w.initializeAIActorPetCare(p, bag, withMount)
		}
		if restorePetHealth {
			w.restoreResidentPetHealth(p.char, bag)
		}
		if p.resident != nil {
			active, err := w.db.ActiveCommission(ctx, p.key)
			if err != nil {
				return fmt.Errorf("load resident commission: %w", err)
			}
			p.commission = active
			// A cancellation can commit before the next resident profile snapshot.
			for _, pet := range bag.Pets {
				if pet != nil && pet.CommissionID != active.ID {
					pet.CommissionID = 0
				}
			}
			for _, pet := range bag.Pool {
				if pet != nil && pet.CommissionID != active.ID {
					pet.CommissionID = 0
				}
			}
		}
		// Preserve an explicit recall until the interpreter validates the
		// checkpoint. Auto-selecting on load would consume the empty slot.
		if p.resident == nil || !p.resident.scriptCheckpoint.recalledBattlePet(bag, w.now()) {
			chooseAIActorBattlePet(bag, p.resident != nil, &p.char)
		}
		p.mmBattleFallback = p.char.Level == MaxLevel && storedBattle != bag.Battle
		p.char.Pets = bag.String()
		// Load-time care can update the bag. Re-encode only references whose
		// original parsed instances are still carried; do not bind them to a
		// fresh slot occupant or leave a pointer into this provisional bag.
		p.genouPaidSnapshot = paid.saved(p.char, bag, w.now())
		roster.profiles = append(roster.profiles, p)
	}
	roster.workLedgerStats.ResumeInherited = roster.pendingResumes()
	w.aiActors = roster
	return nil
}

func (w *World) saveAIActor(e *entity) {
	p := e.aiActor
	if p.retiring || p.sparring || p.inSceneryTalk || p.settlingMountFlight {
		return
	}
	w.settleResidentFreightAccount(e)
	c := e.char
	c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
	c.Items, c.Pets = residentSavedInventory(e).String(), e.pets.String()
	w.observeResidentCareer(e, p.char, c)
	w.observeAIProgress(e, p.char, c)
	w.observeResidentGold(e, p.char.Gold, c.Gold)
	e.residentGoldReason = ""
	p.char = c
	state := w.aiActorSnapshot(e, c)
	p.genouPaidSnapshot = state.GenouPaid
	p.mmBinding = state.MMBinding
	if p.mmBinding == nil || p.mmBinding.Revoked {
		p.mmTarget = nil
	}
	state.settleBehaviorScore(w.now())
	if p.resident != nil {
		p.resident.behaviorScore = state.BehaviorScore
	}
	archive := len(state.History) != 0 && w.RecordAIHistory
	queueKey := p.key
	if archive {
		// Coalesce saves of the same history, while keeping distinct events
		// queued if the resident's display history rolls over before disk catches up.
		queueKey = fmt.Sprintf("%s:history:%d", p.key, state.History[len(state.History)-1].Seq)
	}
	order := p.commission
	captured := (order.Kind == "capture" || order.Kind == "request") && order.State == "accepted" && e.pets.hasCommissionPet(order.ID)
	var notice string
	if captured && e.book != nil && e.book.find(order.Player) >= 0 {
		msg := fmt.Sprintf("约好的乌力已经抓到了，交货价是%d石币。", order.Gold)
		if order.Kind == "request" {
			msg = "约好的宠物已经留给你了，带上我们说好的东西来换。"
		}
		body, _ := json.Marshal(mailBody{From: e.char.ID, Name: e.name, Date: w.mailDate(), Text: msg + "回信「约见」就能约地点。"})
		notice = string(body)
	}
	w.enqueue(queueKey, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		raw, err := json.Marshal(state)
		if err == nil {
			if archive {
				err = w.db.PutAIProfile(ctx, p.key, string(raw))
			} else {
				err = w.db.PutKV(ctx, p.key, string(raw))
			}
		}
		if err != nil {
			w.log.Warn("保存 AI 玩家失败", "profile", p.key, "error", err)
			return
		}
		if captured {
			changed, err := w.db.ReadyCommission(ctx, order.ID, notice)
			if err != nil {
				w.log.Warn("保存捕宠委托通知失败", "order", order.ID, "error", err)
				return
			}
			if changed {
				go w.Do(func() {
					if p.commission.ID == order.ID && p.commission.State == "accepted" {
						p.commission.State = "ready"
					}
					if online := w.players[int(order.Player)]; online != nil && notice != "" {
						w.deliverStoredMails(online)
					}
				})
			}
		}
	})
}

func (w *World) aiActorSnapshot(e *entity, c store.Character) aiActorSave {
	return w.aiActorSnapshotWithPets(e, c, e.pets)
}

func (w *World) aiActorSnapshotWithPets(e *entity, c store.Character, pets *petBag) aiActorSave {
	p := e.aiActor
	state := aiActorSave{Character: c, Goal: p.goal, PetCareInitialized: p.petCareInitialized,
		History: slices.Clone(p.history), MMBinding: p.savedMMBinding(e)}
	mount := ""
	if w.rideSprite(e) != 0 {
		mount = e.pets.Pets[e.pets.Ride].displayName()
	}
	state.Mount = &mount
	state.FamilyName = e.fm.Name
	if p.resident != nil {
		disposition := p.resident.disposition
		state.Disposition = &disposition
		state.Contacts = maps.Clone(p.resident.contacts)
		state.Contributions = slices.Clone(p.resident.contributions)
		state.TrainingScore, state.HelpPoints = p.resident.training.latest, p.resident.helpPoints
		state.TrainingPoints = p.resident.training.points
		state.BehaviorScore = p.resident.behaviorScore
		state.BehaviorLedger = p.resident.ledger.clone()
		state.ScriptExperience = maps.Clone(p.resident.scriptExperience)
		state.AssistWorkflow = p.resident.assistWorkflow.checkpoint()
		// A running script is saved as a checkpoint too, so a server restart
		// continues it like a roster pause does (#657).
		state.ScriptCheckpoint = p.resident.scriptCheckpoint
		state.Trio = w.trainingResume(e, c.Pets)
		state.AbuVisit = p.resident.abuVisit
		if cp := w.residentScriptCheckpoint(e, p.resident.script, false); cp != nil {
			state.ScriptCheckpoint = cp
		} else if cp := w.residentSharedWalkCheckpoint(e); cp != nil {
			state.ScriptCheckpoint = cp
		}
		state.SouthFollowUp = w.southFollowUp(e, state.ScriptCheckpoint)
		state.NativeRouteFees = maps.Clone(p.resident.nativeRouteFees)
		state.GuardNotes = maps.Clone(p.resident.guardNotes)
		if loss := p.resident.heroGuard; loss.recent(w.now()) && e.eventNow(63) && !e.eventDone(63) {
			state.HeroGuard = loss
		}
		state.QuarryPaidRoute = p.resident.quarryPaidRoute
		if p.owner == nil {
			now := w.now()
			state.GenouGuardLosses = validGenouLosses(p.resident.genouGuardLosses, e.char.ID, e.char.Trans, now)
			if genouAcceptPending(e) {
				state.GenouPaid = p.resident.genouPaid.saved(c, pets, now)
			}
		}
		state.NextBackupStorage = p.resident.nextBackupStorage
		if note := p.resident.deferredHunt; note != nil && w.now().Before(note.Until) {
			state.DeferredHunt = note
		}
		state.Fusion = p.resident.fusion.saved(w.now())
		state.RecordPoint = p.resident.recordPoint.saved()
		state.CraftExperience = maps.Clone(p.resident.craftExperience)
		if p.resident.livelihood != nil {
			livelihood := *p.resident.livelihood
			state.Livelihood = &livelihood
		}
		career := w.residentCareer(e)
		state.Career = &career
		progress := p.resident.progress
		progress.RebirthLevels = slices.Clone(progress.RebirthLevels)
		state.CareerProgress = &progress
		state.MarefiaPlan = w.residentMarefiaPlan(e)
		// A funded bid is authorized by the exact in-memory resume. JSON would
		// retain the order but lose that pointer. Save the ledger (including
		// its deadline) and let it revalidate before issuing another order.
		// Pet exchanges likewise require live pet identities after a warp.
		// Restricted sales must not become open market orders on login.
		// Inside the shop remember only the walk out, including a second reload.
		r := p.resident
		state.HeroSaleExit = r.circuit != nil && c.Floor == r.circuit.marketFloor && (r.heroSaleExit || r.gateBatch != nil && r.gateBatch.direct != nil)
		intent := p.resident.intent
		// A cold load cannot restore the wait that owns a rejected walk.
		// Replan instead of replaying its single bid until the old deadline.
		if c := &p.resident.waitCap; c.freightFull && c.awaitingFreight(e) {
			intent = residentIntent{}
		}
		selected := residentSelectedBid(intent)
		if intent.heroGate || intent.heroFallback != nil || intent.heroDeparture != nil {
			// Never replay a paid fallback's original ranking. The cooldown
			// alone proves neither a held ticket nor a completed flight.
			until := state.NativeRouteFees[heroEntryFareKey]
			if !p.resident.returning && state.ScriptCheckpoint == nil && p.resident.script == nil &&
				!w.now().Before(p.resident.nextPetQuest) && w.now().Before(until) {
				if !intent.heroGate {
					state.HeroDeparture = w.heroDepartureCheckpoint(e, intent, until)
				} else if intent.paidHeroWalk(until) {
					state.HeroGateUntil = &until
				}
			}
		} else if intent.genouReload != nil || intent.genou != nil {
			// A paid trip may use held tickets, never replay the purchase bid.
			if a := intent.genouTrip(); a != nil && !p.resident.returning && state.ScriptCheckpoint == nil && p.resident.script == nil &&
				w.now().Before(a.Until) && !w.now().Before(p.resident.nextPetQuest) && !w.now().Before(p.resident.nativeRouteFees[genouDeathHoldKey]) {
				state.GenouTrip = a
			}
		} else if intent.heroStorage == nil && intent.Goal != "" && w.now().Before(intent.Until) && !selected.bagOnly && !selected.fareSale && selected.fundedDispatch == nil && selected.trainee == nil && selected.Quest != petBlessingQuest {
			state.Intent = &intent
		} else if p.resident.returning && intent.MarketReturn && ordinaryMarketTrip(intent) {
			// Preserve only the purpose of the trip. Never replay an expired bid.
			state.Intent = &residentIntent{Goal: "market", MarketReturn: true, Until: w.now()}
		}
		merit := p.resident.tradeMerit
		merit.Recent = maps.Clone(merit.Recent)
		state.TradeMerit = &merit
		state.Credit = p.resident.credit
		state.FreightAccount = p.resident.freightAccount
		state.FreightRoadSeconds = p.resident.freightRoadSeconds
		state.PracticeSpots = maps.Clone(p.resident.training.known)
		state.Milestones = maps.Clone(p.resident.milestones)
		if p.resident.training.measured {
			rate := p.resident.training.rate
			state.TrainingRate = &rate
		}
		state.Returning, state.TrainingSteps = p.resident.returning, p.resident.trainingSteps
		if trip := p.resident.gemRestock; trip != nil {
			copyTrip := *trip
			state.GemRestock = &copyTrip
		}
		state.MarjuRoad = residentMarjuRoad(e)
		state.YamRoad = residentYamRoad(e)
		if retreat := p.resident.jiajiaCrystalRetreat; retreat != nil {
			checkpoint := *retreat
			state.JiajiaRetreat = &checkpoint
		}
		state.FreightWalkHome = p.resident.freightWalkHome
		state.Resupplied = p.resident.resupplied
		state.Defeats = p.resident.defeats
		state.ClinicVisited, state.AlternateSpot = p.resident.clinicVisited, p.resident.alternateSpot
		// Kept as loaded while the ledger is off, so turning it off loses nothing.
		state.WorkLedger = p.resident.workLedger.clone()
	}
	return state
}

func (w *World) spawnAIActor(p *aiActorProfile, near *entity, maxRadius int) *entity {
	return w.spawnAIActorWhere(p, near, maxRadius, nil)
}

func (w *World) spawnAIActorWhere(p *aiActorProfile, near *entity, maxRadius int, allowed func(int, int) bool) *entity {
	id := int(p.char.ID)
	if p.entity != nil || w.players[id] != nil {
		return nil
	}
	var x, y int
	found := false
	for radius := maxRadius; radius >= 1 && !found; radius-- {
		for dy := -radius; dy <= radius && !found; dy++ {
			for dx := -radius; dx <= radius; dx++ {
				if max(abs(dx), abs(dy)) != radius || !w.aiWalkable(near.floor, near.x+dx, near.y+dy) ||
					allowed != nil && !allowed(near.x+dx, near.y+dy) {
					continue
				}
				x, y, found = near.x+dx, near.y+dy, true
				break
			}
		}
	}
	if !found {
		return nil
	}
	return w.placeAIActor(p, near.floor, x, y)
}

func (w *World) placeAIActor(p *aiActorProfile, floor, x, y int) *entity {
	id := int(p.char.ID)
	if p.entity != nil || w.players[id] != nil {
		return nil
	}
	c := p.char
	e := &entity{aiActor: p, id: id, kind: "player", name: c.Name, sprite: c.Sprite,
		floor: floor, x: x, y: y, dir: c.Dir, client: nopClient{}, char: c, visible: map[int]bool{},
		inv: parseInventory(c.Items), pets: w.loginPets(c.Pets), magic: parseMagic(c.Magic),
		addExp: parseAddExp(c.AddExp), book: parseAddressBook(c.AddressBook), fs: fsTell | fsTrade,
		fmc: parseFmChar(c.Family), stepTokens: StepBurst}
	if r := p.resident; r != nil {
		// Roster wake-up reuses the profile but loginPets replaced both pets.
		r.petBuffer, r.bagBuffer = nil, nil
		r.genouPaid = nil
		if p.owner == nil && genouAcceptPending(e) {
			r.genouPaid = loadGenouPaid(p.genouPaidSnapshot, c, e.pets, w.now())
		}
		if cp := r.scriptCheckpoint; cp != nil && cp.Resident != nil {
			cp.Resident.BattleOrder.bind(e.pets)
			cp.Resident.RideOrder.bind(e.pets)
		}
		r.katanTalk = sceneryTalk{}
		r.kelTalk = sceneryTalk{}
		r.blueTalk = sceneryTalk{}
		r.forestTalk, r.qinuiTalk = sceneryTalk{}, sceneryTalk{}
		r.quarryTalk, r.doorTalk = sceneryTalk{}, sceneryTalk{}
		r.mineTalk = sceneryTalk{}
		r.poolTalk = sceneryTalk{}
		r.kinzoTalk = [2]sceneryTalk{}
		r.sceneryWakeFloor = 0
		if stop := r.sceneryStop(floor); stop.talk != nil && floor == c.Floor && stop.near(c.X, c.Y) && stop.near(x, y) && (x != stop.x || y != stop.y) {
			r.sceneryWakeFloor = floor
		}
		if residentSelectedBid(r.intent).Quest == petBlessingQuest {
			r.intent, r.nextIntent = residentIntent{}, time.Time{}
		}
		e.fs |= fsCard
	}
	for _, pet := range e.pets.Pets {
		w.resetEggTimer(pet) // 和玩家上线一样：离线（含居民暂停）的时间不算喂食计时（#584）
	}
	e.sprite = w.equipSprite(e)
	if e.char.MP < 0 {
		_, e.char.MP = w.maxHPMP(e)
	}
	p.entity, w.players[id] = e, e
	p.mmTarget = p.mmBinding.resolve(e)
	w.startMMTarget(e)
	w.setLuck(e)
	w.loginAttach(e)
	w.placeOnFloor(e, floor, x, y, e.dir)
	w.restoreFollowingPet(e)
	if !w.resumeTrio(e) {
		w.maintainAIActorMount(e)
	}
	w.saveAIActor(e)
	return e
}

func (w *World) aiCanStep(floor, x, y, nx, ny int) bool {
	return w.aiWalkable(floor, nx, ny) && w.game.Tiles.ClearStepSides(w.game.Floors[floor], x, y, nx, ny)
}

// NPC_generateNPC uses the default CHAR_ISOVERED flag. NPC_TownPeopleInit
// leaves it set for dialogue-only villagers. They can be crossed en route
// (some mine passages are one tile wide), but keep destinations clear.
func (e *entity) passableVillager() bool {
	return e.npc != nil && e.npc.Type == "npcgen_man" && e.npc.Function == "TownPeople"
}

func (w *World) aiWalkable(floor, x, y int) bool {
	return w.aiWalkTile(floor, x, y, false, false)
}

func (w *World) aiWalkTile(floor, x, y int, transit, shareResidents bool) bool {
	f := w.game.Floors[floor]
	if f == nil || !w.game.Tiles.Walkable(f, x, y) || w.blockedByGround(floor, x, y) {
		return false
	}
	if _, warp := w.game.WarpAt(floor, x, y); warp {
		return false
	}
	for _, o := range w.floors[floor] {
		if o.x == x && o.y == y && o.kind != "item" && o.kind != "gold" && !o.hidden() && !o.isAIActorPet() &&
			!(transit && o.passableVillager()) && !(shareResidents && isResident(o)) {
			return false
		}
	}
	return true
}

func (w *World) removeAIActor(p *aiActorProfile) {
	if e := p.entity; e != nil {
		// Temporary suspension keeps the profile. Retirement and sparring
		// recall leave no future step to consume a delivered reply.
		if p.retiring || p.sparring {
			w.dropResidentDecisionQuestion(e)
		} else if p.resident != nil && p.resident.workLedger != nil {
			// An undelivered reply belongs to the departing entity. The
			// callback rejects it after re-entry, so never hold the new
			// entity's rule action waiting for it. Keep delivered choices
			// for the normal checkpoint and supply revalidation.
			if q := p.resident.workLedger.planner.pending; q != nil && !q.replied {
				q.waitUntil = time.Time{}
			}
		}
		if p.resident != nil && !p.resident.training.start.IsZero() {
			// Close the window at the moment of leaving, so offline time
			// and battles after a return never join it (#525).
			p.resident.training.despawned = true
			w.pauseResidentTraining(e)
			p.resident.training.despawned = false
		}
		if p.resident != nil && p.resident.script != nil {
			why := "居民即将离任"
			if !p.retiring {
				why = w.trySuspendResidentScript(e, "居民下线")
			}
			if why != "" {
				w.finishResidentScriptWithNote(e, "居民下线", false, "，未保存断点（"+why+"）")
			}
		}
		if p.resident != nil {
			if p.suspended {
				p.resident.trio = w.trainingResume(e, e.pets.String())
			}
			w.releaseResidentSharedAssist(p)
		}
		w.leave(e)
	}
	p.entity, p.owner = nil, nil
	p.tactic, p.planning, p.chatting = "", false, false
}

func (w *World) releaseCompanion(p *aiActorProfile) {
	if p.resident == nil {
		w.removeAIActor(p)
		return
	}
	if p.entity.party != nil {
		w.leaveParty(p.entity, true)
	}
	p.owner, p.tactic = nil, ""
	p.resident.path = nil
	p.resident.recruitmentLearning, p.resident.recruitmentTrace = false, nil
	w.saveAIActor(p.entity)
}

func (w *World) companionCommand(player *entity, dismiss bool) {
	if w.aiActors == nil || player.aiActor != nil {
		w.sysMsg(player, "陪玩功能尚未开启。", colorRed)
		return
	}
	for _, p := range append(slices.Clip(w.aiActors.profiles), w.aiActors.sparring...) {
		if p.owner == player {
			if dismiss && !player.busy() && !p.entity.busy() {
				w.releaseCompanion(p)
				w.sysMsg(player, "已解散陪玩。", colorYellow)
			} else {
				w.sysMsg(player, p.entity.name+" 正在陪你冒险。", colorYellow)
			}
			return
		}
	}
	if dismiss {
		w.sysMsg(player, "当前没有陪玩。", colorYellow)
		return
	}
	if player.busy() || player.isFollower() || noPartyFloor(player.floor) ||
		(player.party != nil && player.party.free() < 0) {
		w.sysMsg(player, "目前无法加入陪玩，请在可组队的区域留出一个空位。", colorRed)
		return
	}
	needsMedic := w.recoveryItemSlot(player) < 0
	if player.party != nil {
		for _, member := range player.party.slots {
			if member != nil && w.recoveryItemSlot(member) >= 0 {
				needsMedic = false
				break
			}
		}
	}
	var best *aiActorProfile
	bestScore := 0
	for _, p := range w.aiActors.profiles {
		if p.owner != nil || (p.resident != nil && p.entity == nil) ||
			(p.entity != nil && (p.entity.busy() || p.entity.party != nil || chebyshev(p.entity, player) > 1)) {
			continue
		}
		candidate := p.entity
		if candidate == nil {
			candidate = &entity{char: p.char, inv: parseInventory(p.char.Items)}
		}
		score := abs(candidate.char.Level - player.char.Level)
		// Prefer medical supplies when the party is missing them and levels are close.
		if needsMedic && w.recoveryItemSlot(candidate) < 0 {
			score += 2
		}
		if best == nil || score < bestScore {
			best, bestScore = p, score
		}
	}
	if best == nil {
		w.sysMsg(player, "目前没有空闲的陪玩。", colorYellow)
		return
	}
	if best.entity == nil && w.spawnAIActor(best, player, 1) == nil {
		w.sysMsg(player, "附近没有可以集合的空位。", colorYellow)
		return
	}
	w.attachCompanion(player, best)
}

func (w *World) attachCompanion(player *entity, p *aiActorProfile) {
	if p.resident != nil {
		p.resident.recruitmentLearning, p.resident.recruitmentTrace = false, nil
	}
	if p.resident != nil && p.resident.script != nil {
		w.finishResidentScript(p.entity, "先陪队友行动，之后再尝试脚本", false)
	}
	if p.resident != nil {
		// Owned companions no longer poll the resident pause deadline.
		// Retire a helper's return before the party takes control.
		if run := p.resident.sharedAssist; run != nil && (run.transferObjective != "" || (run.id == shinzoReturn || run.id == shinzoJade) && run.task != nil && run.task.training != nil && len(run.task.training.chain) == 0) {
			w.cancelResidentSharedAssist(p.entity, run, "先陪队友行动，之后重新规划路线")
		}
	}
	w.joinPartyMain(p.entity, player)
	p.owner, p.tactic = player, "balanced"
	w.sysMsg(player, fmt.Sprintf("%s（%s，等级 %d）加入了你的队伍。", p.entity.name, p.role, p.entity.char.Level), colorYellow)
}

func (w *World) aiActorTell(player, actor *entity, text string, color int) {
	w.sysMsg(player, fmt.Sprintf("你告诉%s：%s", actor.name, text), color)
	prior := player.petGuideTell
	player.petGuideTell = petGuideThread{}
	if actor.aiActor.resident != nil && w.aiActors.adaptiveTraining &&
		residentTrainingInvitation(text) && chebyshev(player, actor) <= 1 && w.canRecruitResident(player, actor) {
		w.residentTell(actor, player, "行，组上一起走。")
		w.recruitResident(player, actor)
		return
	}
	if actor.aiActor.resident != nil && heroGuideQuestion(text) {
		w.showHeroGuide(player, actor, color, text)
		return
	}
	if actor.aiActor.resident != nil {
		if note, ok := w.publicFieldGuide(text); ok {
			w.sysMsg(player, actor.name+"告诉你："+note.Text, color)
			return
		}
		answer := petRebirthAnswer(text)
		if answer == "" && prior.actor == actor && w.now().Before(prior.until) && implicitMarefiaQuestion(text) {
			answer = marefiaBox + marefiaRepeat
		}
		if answer != "" {
			if marefiaTopic(answer) {
				player.petGuideTell = petGuideThread{actor: actor, until: w.now().Add(90 * time.Second)}
			}
			w.showPetRebirthGuide(player, actor, color, answer)
			return
		}
	}
	if !w.modelAIActorTell(player, actor, text, color) {
		w.ruleAIActorReply(player, actor, text, color)
	}
}

func (w *World) ruleAIActorReply(player, actor *entity, text string, color int) {
	p := actor.aiActor
	var response string
	switch {
	case p.resident != nil && (strings.Contains(text, "练级") || strings.Contains(text, "练功")):
		if r := p.resident; r.training.measured && r.training.rate > 0 {
			response = fmt.Sprintf("我最近实测约 %.0f 经验/分。", r.training.rate)
			if r.intent.Reason != "" {
				response += "现在想" + residentIntentName(r.intent.Goal) + "。"
			}
		} else {
			response = "我刚开始试。渔村开荒可以先打村外，战宠和补给准备好后再去洞窟。"
		}
	case strings.Contains(text, "宠物"):
		if slot := actor.pets.Battle; slot >= 0 {
			pet := actor.pets.Pets[slot]
			response = fmt.Sprintf("我带着 %s，它现在 %d 级。", pet.Name, pet.Level)
		} else {
			response = "我现在没有带出战宠物。"
		}
	case p.owner == player:
		response = "我在队伍里。你往前走，我跟上。"
	default:
		response = fmt.Sprintf("我是%s，%d 级。想找人同行，可以用 /companion。", p.role, actor.char.Level)
	}
	w.sysMsg(player, fmt.Sprintf("%s告诉你：%s", actor.name, response), color)
}

func (w *World) tickAIActors() {
	roster := w.aiActors
	now := w.now()
	if roster == nil || now.Before(roster.nextTick) {
		return
	}
	w.tickResidentRecruitments(now)
	w.tickSummonSparring(now)
	w.observeHumanHabits()
	sharedPace := w.sharedResidentPace()
	battleInterval := w.residentBattleInterval(sharedPace)
	battleTick := !now.Before(roster.nextBattleTick)
	if battleTick {
		roster.nextBattleTick = now.Add(battleInterval)
	}
	roster.nextTick = roster.nextBattleTick
	if sharedPace {
		roster.nextTick = now.Add(min(baseWalkStep, roster.nextBattleTick.Sub(now)))
	}
	w.stepAIActors(now, battleTick, false, sharedPace)
}

func (w *World) stepAIActors(now time.Time, battleTick, fast, sharedPace bool) {
	roster := w.aiActors
	if w.residentPace != nil {
		w.residentPace.ticks++
		if fast {
			w.residentPace.acceleratedTicks++
		}
	}
	rooms := map[*battleRoom]bool{}
	profiles := roster.profiles
	if len(roster.sparring) > 0 {
		profiles = append(slices.Clip(profiles), roster.sparring...)
	}
	for _, p := range profiles {
		if p.suspended || p.sparring && p.owner == nil && p.resident.recruitmentLeader == nil && (p.entity == nil || !p.entity.busy()) {
			continue
		}
		e := p.entity
		if e == nil {
			if p.resident != nil && !now.Before(p.nextStep) {
				w.startAIResident(p)
			}
			continue
		}
		if roster.adaptiveTraining && p.resident != nil {
			p.resident.progress.tick(now, e.char)
		}
		if e.trade != nil && !now.Before(e.trade.aiDeadline) {
			w.expireAITrade(e)
		}
		if p.resident != nil && e.stall != nil && (w.vendorSoldOut(e) || !now.Before(p.resident.vendorUntil)) {
			w.vendorEnd(e)
			w.recordAIProfile(p, "收摊", "本次摆摊结束，继续原来的活动")
			w.saveAIActor(e)
		} else if e.stall != nil && e.stall.ad != nil {
			w.advertiseResidentStall(e, now)
		}
		if p.owner != nil && (w.players[p.owner.id] != p.owner || e.party == nil || e.party != p.owner.party) && !e.busy() {
			w.releaseCompanion(p)
			continue
		}
		if e.fight != nil {
			if battleTick && (!fast || residentOnlyBattle(e.fight.room)) {
				w.aiBattleCommands(e)
				rooms[e.fight.room] = true
			}
			continue
		}
		if roster.adaptiveTraining && p.resident != nil && p.owner != nil && !e.busy() {
			w.reviewResidentLivelihood(e)
		}
		ready := !now.Before(p.nextStep) || (fast && p.nextStep.Equal(p.pacedStep))
		if ready && roster.petFirstCampaign && e.party != nil && w.releaseShinzoParty(e) {
			continue
		}
		if p.resident != nil && p.owner == nil && !e.busy() && ready && (e.party == nil || residentOwnTeam(e)) {
			if e.party != nil {
				w.expireResidentTrainingTeam(e, now)
			}
			nextDecision := now.Add(residentStepGap)
			p.nextStep, p.pacedStep = nextDecision, nextDecision
			floor, x, y := e.floor, e.x, e.y
			if fast {
				// A scheduling slot supplies one movement token. Native movement
				// still checks collisions, battle state, warps and encounters.
				e.stepTokens = max(1, e.stepTokens)
			}
			if roster.pilot != nil {
				roster.pilot(e)
			} else {
				script := p.resident.script
				pendingPair := w.pendingCavePair(e)
				if !pendingPair && (script == nil || !script.mountChosen) {
					w.maintainAIActorMount(e)
				}
				if !pendingPair && roster.adaptiveTraining && (script == nil || !script.battleChosen) {
					w.improveResidentBattlePet(e)
				}
				w.stepAIResident(e)
			}
			if p.resident.escape.pending != nil && w.finishResidentReentry(e) {
				continue
			}
			w.observeResidentWorkLedger(e)
			if w.residentPace != nil {
				w.residentPace.actions++
			}
			if sharedPace && (e.floor != floor || e.x != x || e.y != y) {
				deadline := now.Add(baseWalkStep)
				if p.nextStep.Equal(nextDecision) || p.nextStep.Before(deadline) {
					p.nextStep, p.pacedStep = deadline, deadline
				}
			}
		}
	}
	for room := range rooms {
		if len(room.members) > 0 {
			w.tryResolve(room)
		}
	}
}

func residentOnlyBattle(room *battleRoom) bool {
	for _, member := range room.members {
		p := member.aiActor
		if p == nil || p.resident == nil {
			return false
		}
		if owner := p.owner; owner != nil && (owner.aiActor == nil || owner.aiActor.resident == nil) {
			return false
		}
	}
	return true
}

func (w *World) tendAIActor(e *entity) bool {
	maxHP, maxMP := w.maxHPMP(e)
	if e.char.HP >= 0 && (e.char.HP*4 < maxHP || (e.aiActor.goal == "rest" && e.char.HP < maxHP)) {
		// Spend this action resting after injuries instead of entering another encounter.
		e.char.HP, e.char.MP = min(maxHP, e.char.HP+max(1, maxHP/4)), maxMP
		if slot := e.pets.Battle; slot >= 0 {
			pet := e.pets.Pets[slot]
			pet.HP = max(1, pet.HP)
		}
		w.saveAIActor(e)
		return true
	}
	if e.aiActor.goal == "rest" {
		e.aiActor.goal = "explore"
	}
	return w.shopAIActor(e)
}

func (w *World) roamAIActor(e *entity) {
	if (w.residentPace == nil || e.aiActor.resident == nil) && w.tendAIActor(e) {
		return
	}
	if w.Rules.EncounterRate > 0 && (e.aiActor.goal == "train" || e.aiActor.goal == "" || w.aiActors.brain == nil) {
		if dir, ok := w.actorTrainingStep(e); ok {
			w.movePlayer(e, e.x, e.y, dir)
			return
		}
	}
	start := w.rnd.IntN(len(MOVE))
	for i := range MOVE {
		dir := (start + i) % len(MOVE)
		x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
		if w.aiCanStep(e.floor, e.x, e.y, x, y) {
			w.movePlayer(e, e.x, e.y, dir)
			return
		}
	}
}

func (w *World) aiBattleCommands(e *entity) {
	ft := e.fight
	if ft.rescuePending {
		return
	}
	player := ft.b.F[ft.slot]
	target := -1
	enemies := 0
	for _, f := range ft.b.F {
		if f.Alive() && f.Slot/battle.SideOffset != ft.slot/battle.SideOffset {
			enemies++
			if target < 0 || f.HP < ft.b.F[target].HP {
				target = f.Slot
			}
		}
	}
	p := e.aiActor
	baby, backup, protected := -1, -1, -1
	guardian := -1
	incoming, canFinish, petReliable := 0, false, false
	withdrawFromTraining := false
	adaptivePvE := p.owner == nil && p.resident != nil && w.aiActors.adaptiveTraining && !ft.room.pvp
	supportingResidentPair := p.owner != nil && w.aiActors.adaptiveTraining && !ft.room.pvp &&
		residentSupportTrainingPeer(p.owner) == e && p.owner.fight != nil && p.owner.fight.room == ft.room
	pairWithdraws := supportingResidentPair && w.residentSupportPairNeedsWithdrawal(p.owner, p.owner.fight) ||
		adaptivePvE && w.residentSupportPairNeedsWithdrawal(e, ft)
	petMayFall := (adaptivePvE || supportingResidentPair) && residentBattlePetMayFall(ft, ft.b.F[ft.slot+5])
	deferOptionalCapture := e.trainingPets() || petMayFall && (p.resident.script == nil || p.resident.script.entryID == residentCaptureScript.ID)
	if r := p.resident; r != nil && (r.doctorTraining != nil || r.doctorOut != nil || r.sharedAssist != nil && r.sharedAssist.doctorHome != nil) {
		deferOptionalCapture = true
	}
	// A native group may contain multiple babies. End recruitment as soon as the doctor has one.
	if t := e.assistTask; t != nil && t.capture != nil && t.capture.doctor && t.capture.caught {
		deferOptionalCapture = true
	}
	if p.owner == nil && p.resident != nil {
		guardian = w.residentGuardianTarget(e, ft)
		run := p.resident.script
		if run != nil && run.arrival != nil && run.arrival.pet != "" && w.commandArrivalCapture(e, run, player) {
			return
		}
		if e.assistTask != nil && e.assistTask.ranch != nil {
			baby = w.ranchEnemy(e)
		} else if !deferOptionalCapture && (run == nil || run.arrival == nil) {
			baby = w.residentCommissionCaptureTarget(e, player)
			if baby < 0 && p.resident.marlon == nil && p.resident.doctorFirst == nil {
				backup = guardian
				if backup < 0 && !w.reserveMilestonePetSlot(e) {
					backup = w.residentBackupCaptureTarget(e, player)
				}
			}
			if baby < 0 && backup < 0 && !w.reserveMilestonePetSlot(e) {
				baby = w.residentBabyTarget(e, player)
			}
		}
		protected = max(baby, backup)
		if protected >= 0 && target == protected && enemies > 1 {
			target = -1
			for _, f := range ft.b.F {
				if f.Alive() && f.Enemy() && f.Slot != protected && (target < 0 || f.HP < ft.b.F[target].HP) {
					target = f.Slot
				}
			}
		}
		if adaptivePvE && (ft.cmd == nil || ft.pet >= 0 && ft.petCmd == nil) {
			candidate, pressure, fastest, finish, reliable := w.residentCombatTarget(e, player, protected)
			incoming, canFinish, petReliable = pressure, finish, reliable
			withdrawFromTraining = w.residentTrainingNeedsWithdrawal(e, player, incoming, fastest, protected, candidate, canFinish)
			if candidate >= 0 {
				target = candidate
			}
		}
	}
	sharedAttack := false
	if !ft.room.pvp && protected < 0 {
		if focus := ft.b.AutoAttackTarget(player.Side()); focus >= 0 {
			target = focus
			sharedAttack = len(ft.room.members) > 1 || ft.b.F[ft.slot+5].Alive()
		}
	}
	if e.floor == 30605 && adaptivePvE && target >= 0 && protected < 0 && enemies > 1 {
		target = w.shinzoThreat(e, player, target)
	}
	mmGuard := adaptivePvE && protected < 0 && target >= 0 && w.mmBlessingFight(e, ft)
	// Only support the designated escort at its active stone site. Escape,
	// capture and the normal finish decision have priority over extra aid.
	mmHunt := adaptivePvE && protected < 0 && target >= 0 && enemies >= 2 &&
		p.mmTarget != nil && p.mmBinding.resolve(e) == p.mmTarget && w.petAt(e, ft.pet) == p.mmTarget && w.mmHunterGuard(e, ft)
	if mmGuard {
		target = mmGuardFocus(ft.b, target)
	}
	if p.owner != nil && p.tactic == "focus" && p.owner.fight != nil && p.owner.fight.room == ft.room {
		if cmd := p.owner.fight.cmd; cmd != nil && cmd.Kind == battle.Attack &&
			cmd.Target >= 0 && cmd.Target < len(ft.b.F) && ft.b.F[cmd.Target].Alive() &&
			cmd.Target/battle.SideOffset != ft.slot/battle.SideOffset {
			target = cmd.Target
			for _, current := range []*battle.Command{ft.cmd, ft.petCmd} {
				if current != nil && current.Kind == battle.Attack {
					current.Target = target
				}
			}
		}
	}
	defend := p.owner != nil && p.tactic == "defend"
	tiger := -1
	if adaptivePvE && p.resident.marlon != nil {
		tiger = w.marlonEnemy(e)
	}
	if adaptivePvE && p.resident.doctorFirst != nil {
		tiger = w.doctorFirstEnemy(e)
	}
	if adaptivePvE && e.assistTask != nil && e.assistTask.ranch != nil {
		tiger = baby
	}
	protectTiger := tiger >= 0 && target == tiger
	protectGoldBaby := false
	// Recovery can take priority even after mercy has put the lone baby
	// within capture range. Protect it independently of that HP threshold.
	if adaptivePvE && target >= 0 && enemies == 1 && ft.room.npc == nil &&
		ft.room.onEnd == nil && len(ft.room.members) == 1 {
		run, foe := p.resident.script, ft.b.F[target]
		protectGoldBaby = run != nil && run.entryID == goldCaptureScriptID && run.catch &&
			run.catchNames == foe.Name && run.catchLevel == foe.Level && run.catchHP > 0 &&
			foe.Seed != nil && foe.Seed.Capture && w.canCapture(e, foe)
	}
	var plannedPetHeal, plannedMercy *battle.Command
	if adaptivePvE && !canFinish && !petMayFall && player.HP*2 >= player.MaxHP && incoming*2 < player.HP {
		if pet := ft.b.F[ft.slot+5]; ft.pet >= 0 && pet.Alive() && ft.petCmd == nil {
			plannedPetHeal = w.residentPetHealingCommand(ft, pet)
		}
	}
	if player.Alive() && ft.cmd == nil {
		command := battle.Command{Kind: battle.Attack, Target: target}
		if protectTiger || defend || target < 0 || (player.HP*4 < player.MaxHP && p.role == "护卫") {
			command = battle.Command{Kind: battle.Guard, Target: -1}
		}
		escapeTravel := p.owner == nil && p.resident != nil && w.residentEscapesWildEncounter(e, ft)
		// A solo trainee can skip a crowded wild encounter. Do not override
		// a withdrawal that must record danger against this loadout.
		crowded := enemies > 2 && player.Level >= 45
		exposed := enemies > 1 && (incoming*2 >= player.HP || petMayFall)
		if adaptivePvE && !withdrawFromTraining && !canFinish &&
			e.soloTraining() != nil && ft.room.practiceArea != nil && protected < 0 &&
			ft.room.npc == nil && ft.room.onEnd == nil && len(ft.room.members) == 1 &&
			!slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
			// A training pet can lose its entire health bar to two
			// comparable endgame opponents focusing the same slot.
			peer := player.Level >= 114 && target >= 0 && ft.b.F[target].Level >= player.Level-8
			if crowded || exposed || peer && enemies > 1 {
				escapeTravel = true
			}
		}
		// Never clear escorts with ordinary attacks. Both a player's combo
		// and a queued pet hit can retarget the wanted guardian.
		pet := ft.b.F[ft.slot+5]
		if guardian >= 0 && (pet.Alive() && pet.Loyalty < guardianGuardLoyalty || deferOptionalCapture || backup != guardian ||
			enemies > 1 && battle.CaptureRate(player, ft.b.F[guardian]) < 8) {
			escapeTravel = true
		}
		if tiger >= 0 && baby != tiger {
			escapeTravel = true
		}
		if pairWithdraws || withdrawFromTraining && !escapeTravel {
			if ft.withdrawalLoadout == nil {
				ft.withdrawalLoadout = ft.initialTrainingLoadout
				if ft.withdrawalLoadout == nil {
					loadout := w.residentTrainingLoadout(e)
					if supportingResidentPair {
						loadout.Support = w.residentTrainingSupportAttack(p.owner, loadout)
					}
					ft.withdrawalLoadout = &loadout
				}
			}
			command = battle.Command{Kind: battle.Escape, Target: -1}
		} else if p.owner != nil {
			if recovery := w.companionHealingCommand(e); recovery != nil {
				command = *recovery
			}
		} else if p.resident != nil {
			if escapeTravel {
				command = battle.Command{Kind: battle.Escape, Target: -1}
			} else if protectGoldBaby && ft.b.F[target].HP > p.resident.script.catchHP && w.residentCaptureMercy(e, target) == nil {
				// Decide before recovery can leave either partner attacking the baby.
				command = battle.Command{Kind: battle.Escape, Target: -1}
			} else if plannedPetHeal != nil {
				// During group healing the pet cannot also use mercy.
				if protectGoldBaby || guardian >= 0 {
					command = battle.Command{Kind: battle.Guard, Target: -1}
				}
			} else if mmGuard && !canFinish && e.floor == 32020 && mmGuardBurst(player, pet, enemies, incoming) {
				command = battle.Command{Kind: battle.Guard, Target: -1}
			} else if recovery := w.mmBlessingHeal(e, ft, player, enemies, mmGuard || (mmHunt || (adaptivePvE && enemies >= 2 && protected < 0 && target >= 0 && w.mmFinalPracticeAid(e, ft))) && !canFinish && !protectGoldBaby && guardian < 0 && !w.residentShouldRetreat(e, player, incoming, canFinish)); recovery != nil {
				command = *recovery
			} else if aid := w.mmStoneAid(e, ft, player, adaptivePvE && target >= 0 && protected < 0 && enemies == 1 && p.mmTarget != nil && !canFinish && !protectGoldBaby && guardian < 0 && !w.residentShouldRetreat(e, player, incoming, canFinish)); aid != nil {
				command = *aid
			} else if recovery := w.residentTurnRecovery(e, player, adaptivePvE && e.soloTraining() != nil && target >= 0 && protected < 0 &&
				guardian < 0 && tiger < 0 && !protectGoldBaby && !petMayFall && incoming*2 < player.HP &&
				!w.residentShouldRetreat(e, player, incoming, canFinish)); recovery != nil {
				command = *recovery
			} else if protectGoldBaby && baby < 0 {
				command = battle.Command{Kind: battle.Escape, Target: -1}
			} else if w.aiActors.adaptiveTraining && w.residentShouldRetreat(e, player, incoming, canFinish) {
				command = battle.Command{Kind: battle.Escape, Target: -1}
			} else if aid := w.shinzoPairAid(e, player); aid != nil && adaptivePvE && protected < 0 && !canFinish && !protectGoldBaby && guardian < 0 {
				command = *aid
			} else if aid := w.residentBattleAssist(e); aid != nil {
				command = *aid
			} else if w.aiActors.adaptiveTraining && !p.resident.returning && !canFinish &&
				player.HP*3 < player.MaxHP && petReliable && incoming >= player.HP/2 {
				command = battle.Command{Kind: battle.Guard, Target: -1}
			} else if !w.aiActors.adaptiveTraining && p.resident.returning && w.residentShouldRetreat(e, player, 0, false) {
				command = battle.Command{Kind: battle.Escape, Target: -1}
			} else if target >= 0 && !p.resident.returning {
				if guardian >= 0 && enemies > 1 {
					command = battle.Command{Kind: battle.Capture, Target: guardian}
				} else if guardian >= 0 && e.char.Trans == 0 {
					// BATTLE_CaptureCheck rolls RAND(1,100) < rate. Take even a
					// slim chance instead of striking a wounded guardian again.
					foe := ft.b.F[guardian]
					if battle.CaptureRate(player, foe) > 1 {
						ft.backupCaptureAttempts++
						command = battle.Command{Kind: battle.Capture, Target: guardian}
					} else {
						command = battle.Command{Kind: battle.Escape, Target: -1}
						// Allow one melee hit at a time, leaving room for the
						// damage roll. Never queue the pet as a second attacker.
						hit := ft.b.EstimateNormalHit(player, foe)
						if player.NormalMelee() && hit > 0 && hit*10 < foe.HP*9 && ft.b.Turn < 12 {
							command = battle.Command{Kind: battle.Attack, Target: guardian}
						}
					}
				} else if target == backup && enemies == 1 && battle.CaptureRate(player, ft.b.F[target]) >= 8 {
					ft.backupCaptureAttempts++
					command = battle.Command{Kind: battle.Capture, Target: target}
				} else if backup >= 0 || deferOptionalCapture {
					command = battle.Command{Kind: battle.Attack, Target: target}
				} else if capture := w.residentCaptureCommand(e, player); capture != nil {
					command = *capture
				} else if baby == target && enemies == 1 {
					if mercy := w.residentCaptureMercy(e, target); mercy != nil {
						plannedMercy = mercy
						command = battle.Command{Kind: battle.Guard, Target: -1}
					} else if protectTiger {
						// Avoid a second queued hit. Ordinary damage can still
						// vary or crit, so leave a margin and reassess each turn.
						foe := ft.b.F[target]
						hit := ft.b.EstimateNormalHit(player, foe)
						command = battle.Command{Kind: battle.Escape, Target: -1}
						if e.pets.Ride < 0 && hit > 0 && 2*hit < foe.HP && ft.b.Turn < 12 {
							command = battle.Command{Kind: battle.Attack, Target: target}
						}
					}
				} else if baby < 0 {
					if trial := w.residentBabyTrialCommand(e, player); trial != nil {
						command = *trial
					} else if magic := w.residentBattleMagic(e, player, target, enemies); magic != nil &&
						(!sharedAttack || magic.Magic.Func != "MAGIC_AttMagic") {
						command = *magic
					}
				}
			}
		}
		if adaptivePvE && command.Kind == battle.Attack && target >= 0 && petReliable && !petMayFall && ft.petCmd == nil && w.guardSOTFinisher(e, ft, target) {
			command = battle.Command{Kind: battle.Guard, Target: -1}
		}
		if guardian >= 0 && command.Kind == battle.Capture {
			command.CaptureOnly = ft.b.F[guardian]
		} else if command.Kind == battle.Capture && adaptivePvE && p.resident.doctorFirst != nil {
			w.lockDoctorCapture(e, &command, p.resident.doctorFirst.huntArea())
		}
		if adaptivePvE && ft.brokenGear != 0 && command.Kind == battle.Attack && !canFinish && !petMayFall && !pairWithdraws && !withdrawFromTraining && protected < 0 && guardian < 0 && tiger < 0 && baby < 0 && backup < 0 {
			w.residentReplaceBrokenGear(e, player, &command)
		}
		ft.cmd = &command
	}
	if pet := ft.b.F[ft.slot+5]; ft.pet >= 0 && pet.Alive() && ft.petCmd == nil {
		if plannedMercy != nil {
			ft.petCmd = plannedMercy
			return
		}
		command := battle.Command{Kind: battle.Attack, Target: target}
		protectPet, canRemoveThreat := false, false
		if adaptivePvE {
			receivingCare := ft.cmd != nil && ft.cmd.Target == pet.Slot &&
				(ft.cmd.Kind == battle.Magic && recoverySpirit(ft.cmd.Magic) || ft.cmd.Kind == battle.UseItem && ft.cmd.ItemFunc == "ITEM_useRecovery")
			canRemoveThreat = petMayFall && petReliable && residentPetCanAttackToRemoveThreat(ft, player, pet, target)
			protectPet = receivingCare && (petMayFall || pet.HP*5 < pet.MaxHP*2) ||
				!canFinish && petMayFall && !canRemoveThreat
		}
		if adaptivePvE && e.soloTraining() != nil && player.Level >= 114 && target >= 0 &&
			ft.room.npc == nil && ft.room.onEnd == nil && len(ft.room.members) == 1 && ft.room.practiceArea != nil &&
			ft.b.F[target].Level >= player.Level-8 && pet.HP < pet.MaxHP*3/4 && !canRemoveThreat {
			protectPet = true
		}
		// Quest trainees need to survive to earn XP. Keep them guarding and
		// let the normal healing-skill check below decide when to intervene.
		trainee := p.resident != nil && p.resident.script != nil &&
			p.resident.script.practice.selected != nil && w.petAt(e, ft.pet) == p.resident.script.practice.selected
		if adaptivePvE && ft.room.npc == nil && ft.room.onEnd == nil && e.party == nil && w.doctorAtCamp(e, ft.room.practiceArea) {
			trainee = true
		}
		if adaptivePvE && ft.room.npc == nil && ft.room.onEnd == nil && len(ft.room.members) == 1 &&
			p.goal == residentAbuPetPracticeGoal && ft.room.practiceArea != nil && ft.room.practiceArea.Index == 72 &&
			e.floor == 10001 && ft.pet == e.pets.Battle && w.katanTrainee(e, ft.pet) {
			trainee = true
		}
		// If the hunter kills the adult first, a queued ordinary attack
		// would be redirected to the remaining capture target.
		guardRanch := baby >= 0 && e.assistTask != nil && e.assistTask.ranch != nil
		guardBaby := baby >= 0 && enemies == 2 && target != baby && ft.cmd != nil &&
			ft.cmd.Kind == battle.Attack && ft.cmd.Target == target &&
			(p.resident.marlon != nil || p.resident.doctorFirst != nil || p.resident.script != nil && p.resident.script.entryID == goldCaptureScriptID && p.resident.script.catch)
		// While harvesting, let a healthy bow user clear groups. The
		// escort can guard or heal rather than taking unnecessary hits.
		guardHunter := adaptivePvE && ft.cmd != nil && ft.cmd.Kind == battle.Attack && w.mmHunterGuard(e, ft)
		if target < 0 || target == backup || protectTiger || defend || protectPet || trainee || guardRanch || guardBaby || guardian >= 0 || guardHunter || protectGoldBaby || ft.cmd != nil && (ft.cmd.Kind == battle.Capture || ft.cmd.Kind == battle.PetSwap || ft.cmd.Kind == battle.Escape) {
			command = battle.Command{Kind: battle.Guard, Target: -1}
		}
		if (adaptivePvE || supportingResidentPair) && ft.cmd != nil && (ft.cmd.Kind == battle.Attack || ft.cmd.Kind == battle.Guard ||
			ft.cmd.Kind == battle.Magic || ft.cmd.Kind == battle.UseItem) && (!canFinish || ft.cmd.Kind != battle.Attack) &&
			(!petMayFall || pet.HP*5 > pet.MaxHP*2) {
			if plannedPetHeal != nil {
				command = *plannedPetHeal
			} else if heal := w.residentPetHealingCommand(ft, pet); heal != nil {
				command = *heal
			} else if adaptivePvE && !petMayFall && !canRemoveThreat && command.Kind == battle.Attack {
				if cure := residentRefreshCommand(ft, pet); cure != nil {
					command = *cure
				}
			}
		}
		if ft.room.pvp && w.aiActors.adaptiveTraining && command.Kind == battle.Attack && command.Skill == nil {
			command.Skill = residentDuelControl(e, ft, pet, target)
		}
		// The Genou guard is a full NPC formation, not a lone field enemy.
		// Use its own full-formation safety test after ordinary guard/heal decisions.
		if adaptivePvE && command.Kind == battle.Attack && command.Skill == nil && !petMayFall && protected < 0 && baby < 0 {
			command.Skill = w.genouBattleSkill(e, ft, pet, target)
		}
		if adaptivePvE && command.Kind == battle.Attack && command.Skill == nil && !petMayFall && !canFinish && enemies == 1 && incoming*5 < player.HP && protected < 0 && baby < 0 {
			command.Skill = residentDonationSkill(e, ft, pet, target)
			if command.Skill == nil && !canRemoveThreat {
				command.Skill = residentFieldAttack(e, ft, pet, target)
				if command.Skill != nil && (command.Skill.ID == 600 || command.Skill.ID == 612 || villageBoost(command.Skill)) {
					command.Target = pet.Slot
				}
			}
		}
		ft.petCmd = &command
		if canRemoveThreat && command.Kind == battle.Attack && !ft.residentPetThreatAttack {
			ft.residentPetThreatAttack = true
			w.recordAIProfile(p, "人宠配合", fmt.Sprintf("估算双方能先出手，尝试联手击倒%s", ft.b.F[target].Name))
		}
	}
}
