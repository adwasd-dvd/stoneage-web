package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	fishingElderHouse = 2006
	fishingVillage    = 2000
	fishingOutskirts  = 100
	fishingClinic     = 2005
)

type aiResident struct {
	petBuffer                                                       *residentPetBufferTrip
	bagBuffer                                                       *residentBagTrip
	bagRetry                                                        time.Time
	trio                                                            *trioResume
	mmSocket                                                        *mmSocketTrip
	katanTalk                                                       sceneryTalk
	kelTalk                                                         sceneryTalk
	forestTalk, qinuiTalk, quarryTalk, doorTalk, mineTalk, poolTalk sceneryTalk
	blueTalk                                                        sceneryTalk
	kinzoTalk                                                       [2]sceneryTalk
	sceneryWakeFloor                                                int
	abuVisit                                                        string // independent spring stops, never authorize a tour battle
	experienceDraft                                                 *experienceScriptDraft

	bbsTallies                   map[residentBBSSpotKey]*residentBBSTally // evidence toward forum posts (#525, #651)
	bbsField                     *residentBBSFieldRun                     // field battles outside training windows (#651)
	bbsFieldStart                residentBBSFieldStart
	bbsFieldPool                 map[residentBBSSpotKey]*residentBBSFieldRun // short field runs pooled per spot (#651)
	activity                     residentActivity                            // this step's activity category, diagnostics only
	nextBBSPost                  time.Time
	nextBBSEvent                 time.Time // routine updates do not block requests for help
	bbsEventExpiry               map[residentBBSEventKey]time.Time
	bbsCandidates                map[residentBBSCandidateKey]residentBBSCandidate // spots chosen from forum posts
	stall                        residentStall
	waitCap                      residentWaitCap
	decision                     residentDecisionPoint
	dispatchReceipt              *residentWorkResume // only while executing the current bid, no purchase authority
	workLedger                   *residentWorkLedger // #615
	downGuard                    residentDownGuard
	heroGuard                    *heroGuardLoss
	shinkuTicket                 *Item             // only the paid Uru feather, never travel authorization
	shinkuLoss                   *residentAreaLoss // session-local, never shared with other residents
	dreamGuard                   dreamGuardLoss
	petSwap                      *residentPetSwapHold // #610: a pet_swap the normal pet choice keeps
	assistTravel                 residentAssistTravel
	assistWorkflow               residentAssistWorkflow
	doorOffset, trainingSteps    int
	index                        int
	circuit                      *aiResidentCircuit
	nextPassCheck, nextCapture   time.Time
	nextSpiritNote, nextBabyHunt time.Time
	nextCaptureOpportunity       time.Time
	deferredHunt                 *residentDeferredHunt
	fordMiss                     *fordCaptureMiss // session-local evidence for a paid retry
	nextPetCare                  time.Time
	nextMountReview              time.Time
	abuPracticeRoute             string
	abuPracticeRouteUntil        time.Time
	// seaPetPrepUntil keeps the battle pet picker from undoing a sea pet
	// chosen for departure before the resident reaches the sea route (#523).
	seaPetPrepUntil                  time.Time
	abuPracticeTarget                int
	abuPracticePet                   *Pet
	abuPracticeInvestment            bool
	nextCharmCare                    time.Time
	nextBackupStorage                time.Time
	freshCapture                     *Pet // session only, latest eligible wild catch
	practicePet, previousBattlePet   *Pet
	campTrial                        *mountCampTrial
	mountCampArea                    int         // encounter index of the supervised trip, zero outside camp
	petChoiceRoom                    *battleRoom // the battle a pet is being chosen for while joining it (#652)
	mountHunt                        residentMountHunt
	nextPetMarket                    time.Time
	nextGearSupply, nextEnergySupply time.Time
	nextCampSupply                   time.Time
	// pendingSupply hands the planner's order to the resupply script as it
	// starts; nextSupplyRetry spaces out runs after one that did not finish.
	pendingSupply                                *playerAssistSupply
	nextSupplyRetry                              time.Time
	supplyGateMiss                               *residentSupplyGateMiss
	nextGearExchange                             time.Time
	nextCraftCredit                              time.Time
	nextFreightCredit                            time.Time
	marlon                                       *marlonTrip
	doctorFirst                                  *doctorFirstTrip
	doctorTraining                               *doctorTraining
	doctorOut                                    *doctorOutbound
	doctorPet                                    *Pet
	nextDoctor                                   time.Time
	marlonPrep                                   *marlonPreparation
	leaveMarlonUntil, nextMarlon                 time.Time
	babyHuntStarted                              time.Time
	nextRouteCheck                               time.Time
	nextCraft, nextPetQuest                      time.Time
	campaignVillageRetry                         time.Time // #647
	brudeHelpTarget                              int
	brudeHelpUntil, brudeWaitUntil               time.Time
	craftExperience                              map[string]residentCraftExperience
	nextClinicLoan                               time.Time
	nextRepaymentMeeting                         time.Time
	repaymentMeeting                             *residentRepaymentMeeting
	nextTravel, retryTrainingRoute               time.Time
	campaignRecallRetry                          time.Time            // see residentCampaignRecallRetry
	trainingRide                                 residentTrainingRide // see residentTrainingRideBlocked
	trainingRouteStep                            int
	trainingRoute                                *residentDungeonRoute
	trainingWaypoints                            []aiWaypoint
	fishingRetreatWaypoints                      []aiWaypoint
	namidaRetreatStep                            int
	namidaKinzoAttempted                         bool
	gemRestock                                   *residentGemRestock
	marjuRoad, yamRoad                           *assistRoutePoint
	drownSince                                   time.Time // 水下没有呼吸也没有鱼鳃草的开始时间（#633）
	waterComeBack                                time.Time // 因缺氧离开水下后，这之前不再选水下路线
	jiajiaCrystalRetreat                         *residentJiajiaCrystalRetreat
	nativeRouteID                                string
	nativeRouteCaptureStop                       bool
	nativeKinzoAttempted                         bool
	nativeKinzoPetTreated                        bool
	nativeRouteStep, nativeRouteFailures         int
	nativeRouteRetry                             time.Time
	airportWaitUntil                             time.Time
	quarryPaidRoute                              string // Paid walking suffix, independent of the short gate cooldown.
	nativeRouteFees                              map[string]time.Time
	samugirVisit                                 *samugirRescueVisit
	heroSlotMiss                                 bool // Only on the final failed island check, never saved.
	fordeShortcutLoadout                         *residentTrainingLoadout
	intent                                       residentIntent
	disposition                                  residentDisposition
	contacts                                     map[string]residentContact
	contributions                                []residentContribution
	nextIntent                                   time.Time
	nextPracticeShare                            time.Time
	nextSocial                                   time.Time
	supportAssembly                              *residentSupportAssembly
	fordeGather                                  *residentFordeGather
	recruitmentLeader                            *entity
	recruitmentLearning                          bool
	recruitmentFundsUntil                        time.Time
	recruitmentAidBudget                         int
	recruitmentTrace                             []assistRouteMove
	supportPeers                                 [2]*entity
	supportRoute                                 string
	supportTravelStep                            int
	supportPracticeArea                          *data.EncountArea
	supportGate                                  *residentSupportGate
	residentTeamUntil                            time.Time
	residentTeamTravelUntil                      time.Time
	gateFare                                     *residentEarnGoal
	gateBatch                                    *residentFareBatch
	heroSaleExit                                 bool
	gateForageUntil                              time.Time
	packedForage                                 *packedForage
	shinkuSale                                   *shinkuSaleTrip
	shinkuArrival                                *residentWorkResume // one local check after a reloaded departure
	gateSaleStopped                              bool
	stockTrip                                    *residentStockTrip
	stockRetry                                   time.Time
	materialFinds                                map[int]residentMaterialFind
	returning                                    bool
	defeats                                      int
	criticalSince                                time.Time
	lastProgress                                 time.Time
	review                                       string
	scriptReview                                 *residentScriptReview
	activityReview                               *activityReviewTicket
	resupplied                                   bool
	clinicVisited                                bool
	fundingTreatment                             bool
	alternateSpot                                bool
	path                                         []int
	pathFloor, pathX, pathY                      int
	destination                                  aiWaypoint
	blockedWalk                                  int
	escape                                       residentMapEscape
	routeIndex                                   int
	routeStarted, routeReturning, routeComplete  bool
	behaviorScore                                *residentBehaviorScore
	ledger                                       residentBehaviorLedger
	spendPending                                 bool
	spendRoom                                    *residentSpendRoom // #531: pet exchange waiting for a free pet slot
	nextBehaviorSpend, nextGift                  time.Time
	livelihood                                   *residentLivelihood
	nextLifeReview                               time.Time
	nextCashReturn                               time.Time
	training                                     residentTrainingTrial
	helpPoints                                   int
	milestones                                   map[string]int
	tradeMerit                                   residentTradeMerit
	credit                                       residentCredit
	deliveryStep                                 int
	freightWalkHome                              bool
	freightAccount                               residentFreightAccount
	freightRoadSeconds                           int
	recentFreightAt                              time.Time
	recentFreightLeg                             time.Duration
	nextFreight                                  time.Time
	progress                                     residentCareerProgress
	nextBattleReward                             time.Time
	nextHelpCheck, nextHelpGive, nextHelpReceive time.Time
	nextLootCheck, nextPublicReply               time.Time
	nextPetResourceCheck                         time.Time
	nextVendorOpen, nextVendorBuy, vendorUntil   time.Time
	stallWalk                                    int                 // 为找摆摊位置已走的步数（#658）
	listedSince                                  map[*Item]time.Time // stall listing clocks (#646)
	helpApproachUntil                            time.Time
	activityFloor, activityWaypoint              int
	activityRouteAt                              [2]int
	activityCheckpoints                          []activities.Point
	activityTask                                 string
	nextActivityReview                           time.Time
	script                                       *residentScriptRun
	katanRoad                                    []aiWaypoint
	katanConnection                              *Pet
	katanClinicUntil                             time.Time
	katanClinicTrainee                           *Pet
	katanUntil                                   time.Time
	scriptCheckpoint                             *scriptCheckpoint // a paused script to continue (#657)
	captureStorage                               *captureStorageTrip
	shinzoStorage                                *shinzoStorageTrip
	rescueStorage                                *rescueStorageTrip
	followStorage                                *followStorageTrip
	startingTransfer                             *residentTransfer
	sharedAssist                                 *residentSharedAssist
	nextScriptHelp                               time.Time
	sharedAssistHandback                         residentSharedAssistHandback
	sharedGoalRetry                              time.Time
	scriptExperience                             map[string]residentScriptExperience
	scriptSkipNotes                              map[string]time.Time
	afterSupply                                  *residentActivityReturn
	tripRetry                                    map[string]time.Time
	prepTrip                                     *residentPrepTrip // a purchase in another village (#683)
	earnGoal                                     *residentEarnGoal // gold to earn before a quest (#683)
	nextScriptTrial, mountHuntUntil              time.Time
	lastScript                                   string
	lastScriptUntil                              time.Time
	followUpUntil                                time.Time
	activityDetour                               residentActivityDetour
	fusion                                       residentFusionPlan
	recordPoint                                  residentRecordPoint // 切换记录点 (#592)
	fusionTrip                                   *residentFusionTrip
	fusionWalkFails                              int // unreachable fusion walks in a row
	lastMoved, lastXPAt                          time.Time
	lastBattleXP                                 int
}

type aiWaypoint struct {
	x, y, radius int
	exitFloor    int
	counter      bool
	office       bool
	kuga         bool
	love         bool
	princess     bool
}

type aiRouteNode struct{ x, y, prev, dir, depth int }

// The world processes path searches serially, so resident routes can reuse one search buffer.
type aiRouteSearch struct {
	queue      []aiRouteNode
	seen       []uint32
	generation uint32
	terrain    map[*data.Floor][]uint8
}

const (
	residentTileUnknown uint8 = iota
	residentTileBlocked
	residentTileOpen
	residentTileWarp
)

type aiResidentCircuit struct {
	homeFloor, villageFloor, clinicFloor                                                   int
	expedition                                                                             []aiWaypoint
	marketFloor, petShopFloor                                                              int
	gearShopFloor, accessoryShopFloor                                                      int
	enterGearShop, leaveGearShop, enterAccessoryShop, leaveAccessoryShop                   aiWaypoint
	enterMarket, leaveMarket, enterPetShop, leavePetShop                                   [2]aiWaypoint
	home, counter, nurse                                                                   aiWaypoint
	leaveHome, leaveVillage, returnVillage, returnHome, enterClinic, leaveClinic, training [2]aiWaypoint
}

var fishingCircuit = aiResidentCircuit{
	homeFloor: fishingElderHouse, villageFloor: fishingVillage, clinicFloor: fishingClinic,
	marketFloor: 2004, petShopFloor: 2003,
	gearShopFloor: 2001, enterGearShop: aiWaypoint{x: 92, y: 89, exitFloor: 2001},
	leaveGearShop:      aiWaypoint{x: 10, y: 15, exitFloor: 2000},
	accessoryShopFloor: 2002, enterAccessoryShop: aiWaypoint{x: 73, y: 73, exitFloor: 2002},
	leaveAccessoryShop: aiWaypoint{x: 15, y: 21, exitFloor: 2000},
	enterMarket:        [2]aiWaypoint{{x: 92, y: 77, exitFloor: 2004}, {x: 93, y: 77, exitFloor: 2004}},
	leaveMarket:        [2]aiWaypoint{{x: 15, y: 21, exitFloor: 2000}, {x: 16, y: 21, exitFloor: 2000}},
	enterPetShop:       [2]aiWaypoint{{x: 75, y: 57, exitFloor: 2003}, {x: 75, y: 58, exitFloor: 2003}},
	leavePetShop:       [2]aiWaypoint{{x: 10, y: 15, exitFloor: 2000}, {x: 10, y: 16, exitFloor: 2000}},
	home:               aiWaypoint{x: 20, y: 16, radius: 2}, counter: aiWaypoint{x: 67, y: 62, radius: 1},
	nurse:         aiWaypoint{x: 11, y: 8, radius: 2},
	leaveHome:     [2]aiWaypoint{{x: 20, y: 21, exitFloor: fishingVillage}, {x: 21, y: 21, exitFloor: fishingVillage}},
	leaveVillage:  [2]aiWaypoint{{x: 108, y: 81, exitFloor: fishingOutskirts}, {x: 108, y: 82, exitFloor: fishingOutskirts}},
	returnVillage: [2]aiWaypoint{{x: 113, y: 662, exitFloor: fishingVillage}, {x: 113, y: 663, exitFloor: fishingVillage}},
	returnHome:    [2]aiWaypoint{{x: 56, y: 48, exitFloor: fishingElderHouse}, {x: 57, y: 48, exitFloor: fishingElderHouse}},
	enterClinic:   [2]aiWaypoint{{x: 73, y: 92, exitFloor: fishingClinic}, {x: 73, y: 92, exitFloor: fishingClinic}},
	leaveClinic:   [2]aiWaypoint{{x: 0, y: 15, exitFloor: fishingVillage}, {x: 0, y: 15, exitFloor: fishingVillage}},
	training:      [2]aiWaypoint{{x: 118, y: 663, radius: 2}, {x: 122, y: 666, radius: 2}},
}

var samugirCircuit = aiResidentCircuit{
	homeFloor: 1006, villageFloor: 1000, clinicFloor: 1005,
	marketFloor: 1004, petShopFloor: 1003,
	gearShopFloor: 1001, enterGearShop: aiWaypoint{x: 63, y: 99, exitFloor: 1001},
	leaveGearShop:      aiWaypoint{x: 10, y: 15, exitFloor: 1000},
	accessoryShopFloor: 1002, enterAccessoryShop: aiWaypoint{x: 67, y: 108, exitFloor: 1002},
	leaveAccessoryShop: aiWaypoint{x: 10, y: 15, exitFloor: 1000},
	enterMarket:        [2]aiWaypoint{{x: 54, y: 81, exitFloor: 1004}, {x: 53, y: 81, exitFloor: 1004}},
	leaveMarket:        [2]aiWaypoint{{x: 16, y: 21, exitFloor: 1000}, {x: 15, y: 21, exitFloor: 1000}},
	enterPetShop:       [2]aiWaypoint{{x: 69, y: 72, exitFloor: 1003}, {x: 68, y: 72, exitFloor: 1003}},
	leavePetShop:       [2]aiWaypoint{{x: 16, y: 21, exitFloor: 1000}, {x: 15, y: 21, exitFloor: 1000}},
	home:               aiWaypoint{x: 15, y: 22, radius: 2}, counter: aiWaypoint{x: 64, y: 112, radius: 1},
	nurse:         aiWaypoint{x: 17, y: 13, radius: 2},
	leaveHome:     [2]aiWaypoint{{x: 10, y: 20, exitFloor: 1000}, {x: 10, y: 21, exitFloor: 1000}},
	leaveVillage:  [2]aiWaypoint{{x: 49, y: 117, exitFloor: fishingOutskirts}, {x: 49, y: 118, exitFloor: fishingOutskirts}},
	returnVillage: [2]aiWaypoint{{x: 638, y: 492, exitFloor: 1000}, {x: 638, y: 493, exitFloor: 1000}},
	returnHome:    [2]aiWaypoint{{x: 98, y: 44, exitFloor: 1006}, {x: 98, y: 45, exitFloor: 1006}},
	enterClinic:   [2]aiWaypoint{{x: 80, y: 66, exitFloor: 1005}, {x: 81, y: 66, exitFloor: 1005}},
	leaveClinic:   [2]aiWaypoint{{x: 15, y: 21, exitFloor: 1000}, {x: 16, y: 21, exitFloor: 1000}},
	training:      [2]aiWaypoint{{x: 633, y: 492, radius: 2}, {x: 633, y: 496, radius: 2}},
}

func (w *World) fishingResidentCircuit() *aiResidentCircuit {
	if w.game.FishingMarket == nil {
		return &fishingCircuit
	}
	c := fishingCircuit
	c.enterClinic = [2]aiWaypoint{{x: 66, y: 82, exitFloor: fishingClinic}, {x: 66, y: 82, exitFloor: fishingClinic}}
	c.leaveClinic = [2]aiWaypoint{{x: 10, y: 15, exitFloor: fishingVillage}, {x: 10, y: 16, exitFloor: fishingVillage}}
	return &c
}

func newAIResident(index int) *aiResident {
	return &aiResident{index: index, doorOffset: index % 2, circuit: &fishingCircuit}
}

func (w *World) startAIResident(p *aiActorProfile) {
	p.nextStep = w.now().Add(4 * time.Second)
	if w.resumeFreightShopResident(p) || w.resumeDannaClinicResident(p) || w.resumeSealResident(p) {
		return
	}
	if data.IsFishingArea(p.char.Floor) && w.game.FishingMarket != nil &&
		!w.game.Tiles.Walkable(w.game.Floors[p.char.Floor], p.char.X, p.char.Y) {
		h := w.validRecordPoint(p.char)
		p.char.Floor, p.char.X, p.char.Y = h.Floor, h.X, h.Y
	}
	if p.char.Floor != 0 {
		if f := w.game.Floors[p.char.Floor]; w.game.Tiles.Walkable(f, p.char.X, p.char.Y) {
			if w.aiWalkable(p.char.Floor, p.char.X, p.char.Y) {
				w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
				return
			}
			w.spawnAIActor(p, &entity{floor: p.char.Floor, x: p.char.X, y: p.char.Y}, 3)
			return
		}
	}
	circuit := p.resident.circuit
	home := circuit.home
	// A walkable tile can be cut off by furniture and NPCs. For new
	// residents require a route to their assigned exit before spawning.
	origin := &entity{floor: circuit.homeFloor, x: home.x + 2*p.resident.doorOffset, y: home.y, aiActor: p}
	exit := circuit.leaveHome[p.resident.doorOffset]
	w.spawnAIActorWhere(p, origin, 2+p.resident.index/4, func(x, y int) bool {
		return len(w.searchAIResidentPath(origin, x, y, exit, 0)) != 0
	})
}

func (w *World) stepAIResident(e *entity) {
	if roster := w.aiActors; roster != nil {
		roster.nativeSteps++
		if roster.pilot != nil {
			return
		}
	}
	w.expireResidentSupplyExperience(e)
	p, r := e.aiActor, e.aiActor.resident
	// An intervening controller also consumes the chance to resume on arrival.
	heroGate, original, reload := r.intent.heroGate, r.intent.Ranking, r.intent.heroReload
	r.intent.heroGate = false
	// Check the purchase deadline before finishing the entry script can
	// extend its cooldown. Consume the receipt before any other controller.
	rescue := r.intent.heroRescue
	if rescue != nil && (!rescue.fare.Equal(r.nativeRouteFees[heroEntryFareKey]) ||
		rescue.gateWait != nil && !rescue.gateWait.valid(e, w.now()) ||
		!rescue.recheckUntil.IsZero() && (e.floor != 500 || !w.now().Before(r.intent.Until) || e.eventNow(63))) {
		rescue = nil
		r.intent.heroRescue = nil
	}
	if e.floor != 1000 {
		r.intent.heroRescue = nil
	}
	takeoff := r.intent.heroTakeoff
	r.intent.heroTakeoff = nil
	departure := r.intent.heroDeparture
	r.intent.heroDeparture = nil
	genou := r.intent.genouReload
	r.intent.genouReload = nil
	arrival := r.shinkuArrival
	// A one-shot arrival receipt lives in locals during this tick. Neither
	// storage walk may displace its only opportunity to run.
	bufferAllowed := !heroGate && reload == nil && rescue == nil && takeoff == nil && departure == nil && genou == nil && arrival == nil
	if !bufferAllowed {
		r.petBuffer, r.bagBuffer = nil, nil
	}
	r.shinkuArrival = nil
	r.activity = ""
	// The retry probe is checked before any controller can take over.
	w.checkResidentRetryProbe(e)
	floor := e.floor
	stop := r.sceneryStop(floor)
	before := 0
	if stop.talk != nil {
		before = stop.talk.crowded
	}
	held := w.stepResidentSharedAssist(e) || e.assistTask != nil
	if stop.talk != nil && floor == e.floor {
		if !held {
			held = w.resumeSceneryTalk(e)
		}
		// Give the landing one last observation before a training recall,
		// including a walk that releases shared assist on this tick.
		if before < sceneryCrowdLimit && stop.talk.crowded >= sceneryCrowdLimit {
			p.nextStep = w.now().Add(sceneryLastObservation)
			return
		}
	}
	if held {
		w.traceLedgerFlight(e, "controller:assist_or_talk", 0)
		return
	}
	// Feeding the fusion egg comes first, mid-activity too: it is one item
	// use and the 2.5-hour penalty does not wait (#584).
	if w.feedResidentEgg(e) || w.stepMMSocketTrip(e) {
		return
	}
	if slot, m := w.resumedMMCare(e); slot >= 0 {
		before := m.HP
		w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), m)
		if m.HP > before {
			w.recordAIProfile(e.aiActor, "补给", "为重登后的 MM 恢复耐久")
			return
		}
	}
	if w.pauseUnboundMM(e) {
		return
	}
	if w.prepareShinzoParty(e) || w.packForestTickets(e) || w.resumeMMBlessing(e) {
		return
	}
	// A confirmed MM leg takes priority over unrelated training and shopping.
	// Keep the shared assist, existing contracts and recovery decisions intact.
	if w.resumeYoungMM(e) {
		return
	}
	focusedMM := false
	if w.aiActors.petFirstCampaign && residentCampaignProfile(e) && e.eventDone(70) && !e.eventNow(71) && e.char.Trans == 0 && e.pets != nil && e.inv != nil {
		if _, m, why := journeyPet(e); why == "" && m != nil && (m.Level >= 20 || m.Level == m.LimitLevel && (m.Level == 10 || m.Level == 15)) && m.Level < 79 {
			focusedMM = true
			if w.firstPetCampaignStep(e) {
				return
			}
		}
	}
	// After the crystal exchange a training recall during NPC cooldown
	// would leave the reward room before the onward trip can be scored.
	if w.aiActors.adaptiveTraining && e.floor == 31706 && antelopeAfterBrothers(e) && !r.returning && r.script == nil && w.now().Before(r.nextPetQuest) {
		p.nextStep = r.nextPetQuest
		return
	}
	if w.aiActors.adaptiveTraining && w.stepResidentFormation(e) {
		return
	}
	if w.stepFirstDoctor(e) || w.stepDoctorOutbound(e) || w.stepDoctorTraining(e) {
		w.traceLedgerFlight(e, "controller:doctor", 0)
		return
	}
	if r.clinicVisited && w.walkResidentDannaClinicExit(e) {
		return
	}
	if w.stepCommissionMeeting(e) {
		return
	}
	if r.supportGate != nil && w.stepResidentSupportGate(e) {
		return
	}
	if w.aiActors.adaptiveTraining && w.reviewResidentLivelihood(e) {
		return
	}
	if w.aiActors.adaptiveTraining && !r.training.start.IsZero() {
		defer func() {
			if p.goal != "train" {
				if !r.training.start.IsZero() {
					w.bumpSpotDiag("left_for:" + string(residentActivityOf(e)))
				}
				w.pauseResidentTraining(e)
			}
		}()
	}
	if r.rescueStorage != nil && w.stepRescueStorage(e) {
		return
	}
	if r.shinzoStorage != nil && w.stepShinzoStorage(e) {
		return
	}
	if r.marlonPrep != nil && w.stepMarlonDeparture(e) {
		return
	}
	if r.marlon != nil && w.stepMarlon(e) {
		return
	}
	if !r.leaveMarlonUntil.IsZero() {
		if e.floor == 3412 && w.now().Before(r.leaveMarlonUntil) && p.owner == nil && e.party == nil && r.script == nil && e.assistTask == nil && !r.returning && w.walkPublicResidentExitWithin(e, aiWaypoint{x: 10, y: 15, exitFloor: 3400}, "离开马伦的家", 0) {
			return
		}
		r.leaveMarlonUntil = time.Time{}
	}
	if l := r.workLedger; l != nil && l.planner.withdrawal != nil && w.stepLedgerWithdrawal(e, l) {
		return
	}
	if r.shinkuSale != nil && w.stepShinkuMarket(e) {
		return
	}
	if w.stepResidentStock(e) {
		return
	}
	if r.heroSaleExit {
		if e.floor == r.circuit.marketFloor {
			w.walkAIResident(e, r.circuit.leaveMarket[r.doorOffset])
			r.heroSaleExit = e.floor == r.circuit.marketFloor
			return
		}
		r.heroSaleExit = false
	}
	if !r.gateForageUntil.IsZero() && e.floor == r.circuit.marketFloor && w.stepGateSale(e) {
		return
	}
	if e.follow != nil && w.stepFollowStorage(e) {
		return
	}
	if r.petBuffer != nil && w.stepResidentPetBuffer(e) || r.bagBuffer != nil && w.stepResidentBagBuffer(e) {
		return
	}
	if w.stepCaptureStorage(e) || w.stepGemRestock(e) || w.stepQuarryExchange(e) {
		w.traceLedgerFlight(e, "controller:storage_or_exchange", 0)
		return
	}
	if w.prepareAIResident(e) {
		w.traceLedgerFlight(e, "controller:prepare", 0)
		return
	}
	if r.packedForage != nil && w.resumePackedForage(e) {
		return
	}
	if !r.gateForageUntil.IsZero() && w.resumeGateForage(e) {
		return
	}
	if w.stepResidentWaterBreath(e) {
		return
	}
	if w.residentRecruitments[e] != nil || w.stepResidentRecruitment(e) {
		return
	}
	if r.script != nil && r.script.recruitment != nil && w.stepResidentScript(e) {
		return
	}
	if r.jiajiaCrystalRetreat != nil && w.travelAIResident(e) {
		return
	}
	if r.prepTrip != nil && w.stepResidentPrepTrip(e) {
		return
	}
	// A village purchase may have just unblocked an older saved step.
	// Let the normal checkpoint checks below run before any fresh start.
	if next := r.afterSupply; next != nil && next.villageShop != 0 && r.scriptCheckpoint != nil {
		r.afterSupply = nil
	}
	// Consume this decision even when revalidation fails. Falling through
	// could immediately buy a second time for the still-active intent.
	if r.afterSupply != nil {
		w.resumeSuppliedActivity(e)
		return
	}
	if w.aiActors.adaptiveTraining && e.floor == 30305 && w.recoverResidentStoneHunt(e) {
		return
	}
	if w.waitForTransferredFare(e) {
		return
	}
	if bufferAllowed && w.aiActors.adaptiveTraining && r.bagBuffer == nil && r.petBuffer == nil &&
		!w.shinkuBeforeOptionalSpending(e) && (w.stepResidentBagBuffer(e) || w.stepResidentPetBuffer(e)) {
		return
	}
	// A resident that bounced through the village gate waits inside until
	// its recheck or a change of its own state, before any other plan can
	// walk it out to the same empty map again (#647).
	if w.aiActors.adaptiveTraining && w.stepResidentGateHold(e) {
		return
	}
	if w.aiActors.adaptiveTraining && (w.stepResidentAbuTrial(e) || w.stepResidentFordePractice(e) || w.stepResidentFordeGather(e)) {
		return
	}
	if w.stepCommissionHunt(e) {
		return
	}
	if w.aiActors.adaptiveTraining && r.supportAssembly != nil && w.stepResidentSupportAssembly(e) {
		return
	}
	if w.aiActors.adaptiveTraining && w.stepResidentBrudeRendezvous(e) {
		return
	}
	if w.aiActors.adaptiveTraining && w.startResidentCharmScript(e) {
		return
	}
	if w.aiActors.residentRescue && (w.stepResidentRepayment(e) || w.repayResidentFreightCredit(e)) {
		return
	}
	if r.script != nil && residentFreightProgram(r.script.entryID) {
		w.stepResidentScript(e)
		return
	}
	if w.aiActors.residentRescue && (w.stepResidentRebirthFare(e) || w.residentDeliveryStep(e)) {
		return
	}
	if w.aiActors.adaptiveTraining && r.freightWalkHome && w.stepResidentFreightWalkHome(e) {
		return
	}
	if w.aiActors.residentRescue && r.credit.FreightStake > 0 && w.residentWorkStep(e) {
		return
	}
	if w.aiActors.adaptiveTraining && w.stepResidentCommittedAbuPractice(e) {
		return
	}
	if w.packKelClinicSupplies(e) {
		return
	}
	// Kel drops can fill the two bag slots needed to start the airport
	// leg even outside the pet campaign. Only consolidate safe stacks.
	airportSlots := 2
	if w.aiActors.petFirstCampaign && residentCampaignProfile(e) {
		airportSlots += campDoses
	}
	if w.aiActors.adaptiveTraining && (e.floor == fishingVillage || e.floor == fishingElderHouse) && e.eventDone(70) && e.aiActor.owner == nil && e.party == nil && r.script == nil && w.freeBagSlots(e) < airportSlots && w.hasItem(e, 19624) && w.hasItem(e, 13065) {
		if m := w.pickSceneryPet(e, 25, 5542, true).pet; m != nil && w.packMarefiaSupplies(e, airportSlots) {
			return
		}
	}
	if w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && e.floor == adultRiteHall && e.eventDone(4) && e.char.Trans == 0 && e.char.Level == MaxLevel && e.party == nil && r.script == nil && r.scriptCheckpoint == nil && !e.busy() && !residentHasFreight(e) && w.rebirthCaveRequirement(e) != "" {
		if w.returnHome(e) || w.leaveResidentAdultRite(e) {
			return
		}
	}
	if w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && !w.residentOnPetCaveTrip(e) && (w.prepareResidentGuardianSlot(e) || !focusedMM && w.firstPetCampaignStep(e)) {
		return
	}
	if w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && e.char.Level >= 90 &&
		(e.char.Trans == 0 || e.char.Trans > 0 && e.char.Trans < len(transGuardians) && e.char.Level >= 100) && !(e.eventDone(40) && e.eventDone(39) && e.eventDone(46) && e.eventDone(42)) && r.script == nil && e.party == nil &&
		!residentHasFreight(e) {
		if e.char.Trans > 0 && (e.floor == 7402 || residentKutaiTrainingFloor(e.floor)) && !e.busy() && !r.returning &&
			w.residentQuestRecordInVillage(e) && w.recallResidentForRebirthWork(e) {
			return
		}
		if e.eventDone(4) && !r.returning && !e.busy() && e.char.Trans == 0 && e.char.Level == MaxLevel && r.scriptCheckpoint == nil && r.sharedAssist == nil {
			if r.circuit != nil && e.floor == r.circuit.homeFloor && r.doorOffset >= 0 && r.doorOffset < len(r.circuit.leaveHome) {
				w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
				return
			}
			if delay := r.nextPetQuest.Sub(w.now()); e.floor == fishingVillage && delay > 0 && delay <= 3*time.Minute {
				p.nextStep = r.nextPetQuest
				return
			}
		}
		quest, event := "shinku-cave", 40
		if e.eventDone(40) && e.eventDone(39) && e.eventDone(46) {
			quest, event = "genou-cave", 42
		} else if e.eventDone(40) && e.eventDone(39) {
			quest, event = "hekisei-cave", 46
		} else if e.eventDone(40) {
			quest, event = "ruri-cave", 39
		}
		// Both cave trips land in Kikaka. Keep the chosen quest through its
		// first native conversation instead of bidding for unrelated travel.
		if quest == "ruri-cave" && !e.eventNow(event) && !r.returning && !e.busy() {
			if e.floor == 3400 && w.walkPublicResidentExitWithin(e, aiWaypoint{x: 60, y: 40, exitFloor: 200}, "从奇喀喀北门前往东方小屋", 0) {
				return
			}
			if e.floor == 200 && w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: quest}) {
				return
			}
		}
		if e.floor == 3400 && quest == "hekisei-cave" && !e.eventNow(event) &&
			!r.returning && !e.busy() && w.pursueResidentActivity(e, quest) {
			return
		}
		if quest == "shinku-cave" && e.eventNow(event) && (e.floor == 3300 || e.floor == 30502) &&
			!r.returning && !e.busy() && w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: quest}) {
			return
		}
		if quest == "genou-cave" && e.eventNow(42) && e.floor >= 11201 && e.floor <= 11215 &&
			!r.returning && !e.busy() && w.now().Before(r.nextPetQuest) {
			p.nextStep = r.nextPetQuest
			return
		}
		if quest == "genou-cave" && e.eventNow(42) && (e.floor == 1400 || e.floor == fishingOutskirts || e.floor >= 11201 && e.floor <= 11215) &&
			!r.returning && !e.busy() && w.pursueResidentActivity(e, quest) {
			return
		}
		if quest == "genou-cave" && (e.eventNow(41) || e.floor == 1400) &&
			!r.returning && !e.busy() && w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: quest}) {
			return
		}
		if quest == "hekisei-cave" && (e.floor == 3400 || e.floor == 5000 || e.floor == 31301 || e.floor == 31302) && e.eventNow(event) &&
			!w.hasItem(e, 2767) && !w.hasItem(e, 2769) && !r.returning && !e.busy() &&
			w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: quest}) {
			return
		}
		if quest == "hekisei-cave" && e.eventNow(event) && !r.returning && !e.busy() &&
			(w.hasItem(e, 2769) || w.hasItem(e, 2767) && w.hasItem(e, 2768)) &&
			(e.floor == 3400 || e.floor == 200 || e.floor >= 21201 && e.floor <= 21315) &&
			w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: quest}) {
			return
		}
		if e.floor == fishingVillage {
			if quest == "ruri-cave" && e.char.Pool != "" && r.stockTrip == nil {
				if _, ok := w.planStockDeparture(e, nil, quest); ok {
					r.stockTrip = &residentStockTrip{ruriPool: e.char.Pool, until: w.now().Add(2 * time.Minute)}
					if w.stepResidentStock(e) {
						return
					}
				}
			}
			if w.pursueResidentActivity(e, quest) {
				return
			}
			// The quest cannot start in the village now. Whatever plan walks
			// the resident out next, it should not be walked straight back
			// in for the same quest at the gate (#647).
			r.campaignVillageRetry = w.now().Add(residentGateBounceWindow)
		}
		if e.floor == fishingOutskirts && (!e.eventNow(event) || quest == "hekisei-cave" || quest == "genou-cave") && !r.returning && !e.busy() &&
			!w.now().Before(r.campaignVillageRetry) {
			door := r.circuit.returnVillage[r.doorOffset]
			if max(abs(e.x-door.x), abs(e.y-door.y)) <= 8 &&
				w.walkPublicResidentExitWithin(e, door, "回渔村准备转生前置任务", 16) {
				return
			}
		}
	}
	if w.aiActors.adaptiveTraining && w.fixedResidentLeveling(e) {
		if w.stepCampaignYearBeastTransport(e) {
			return
		}
		if slot := w.residentCampaignYearBeast(e); slot >= 0 &&
			e.floor != fishingOutskirts && e.floor != r.circuit.villageFloor && e.floor != r.circuit.homeFloor {
			if !r.returning {
				r.returning = true
				w.pauseResidentTraining(e)
				w.recordAIProfile(p, "练宠计划", "离开年兽适级练习区，先返回村庄继续培养")
			}
			if w.travelAIResident(e) {
				return
			}
		}
		if w.residentCampaignYearBeast(e) >= 0 &&
			(e.floor == fishingOutskirts || e.floor == r.circuit.villageFloor || e.floor == r.circuit.homeFloor) &&
			(r.nativeRouteID != "" || r.trainingRoute != nil) {
			// A retreat from an unsuitable expedition can leave its route selected.
			// That route makes residentPetPracticeOffer reject the year-beast, so
			// the resident immediately walks back into the same expedition loop.
			r.nativeRouteID, r.nativeRouteStep, r.trainingRoute, r.trainingRouteStep = "", 0, nil, 0
			r.nativeRouteCaptureStop, r.returning = false, false
			r.path, r.destination = nil, aiWaypoint{}
			w.recordAIProfile(p, "练宠计划", "回到安全区后清除旧练级路线，优先培养随队年兽")
			w.saveAIActor(e)
		}
		if slot := w.residentPetPracticeOffer(e); slot >= 0 {
			pet := e.pets.Pets[slot]
			if pet.TempNo >= 901 && pet.TempNo <= 904 {
				if r.intent.Goal != "pet" {
					w.setResidentIntent(e, "pet", "按年兽当前等级到村外安全遇敌区培养")
				}
				if w.stepResidentPetPractice(e) {
					return
				}
			}
		}
	}
	if w.aiActors.adaptiveTraining && r.scriptCheckpoint == nil && (w.stepKatanReturn(e) || w.stepKatanApproach(e) || w.stepKatanAfterClinic(e)) {
		return
	}
	if r.katanConnection != nil && w.resumeKatanAfterCare(e) {
		return
	}
	if w.aiActors.adaptiveTraining && r.script == nil && !e.eventDone(4) {
		if e.floor == adultRiteHall && e.char.Level >= 30 && !r.returning && e.party == nil && w.now().Before(r.nextPetQuest) {
			// The entrance NPC just moved us inside. Wait for dialogue
			// instead of falling through to an unrelated training recall.
			p.nextStep = r.nextPetQuest
			return
		}
		if (e.floor == adultRiteHall || e.char.Level >= 60) && !w.residentContinuingSOT(e) && w.pursueResidentActivity(e, "adult-rite") {
			return
		}
	}
	if w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && e.char.Trans == 1 &&
		e.char.Level >= 70 && e.char.Level < 100 && e.eventDone(4) && r.script == nil &&
		!e.busy() && e.party == nil && !residentHasFreight(e) && w.residentCashShortfall(e) <= 0 &&
		!w.firstMarefiaBeforeTransport(e) {
		if !r.returning && w.game.Battle != nil && w.residentTrainingTransportReady(e) {
			anchor := r.training.replacement
			atStop := r.training.replacementFloor == e.floor
			if r.training.assigned && r.training.floor == e.floor {
				anchor, atStop = r.training.anchor, true
			}
			if atStop && w.grindAIResident(e, anchor) {
				return
			}
		}
		if e.floor == fishingOutskirts {
			door := r.circuit.returnVillage[r.doorOffset]
			if max(abs(e.x-door.x), abs(e.y-door.y)) <= 8 && w.walkPublicResidentExitWithin(e, door, "回村搭乘适级练级传送", 16) {
				return
			}
		}
		if e.floor == fishingVillage && w.residentTrainingTransportReady(e) {
			if w.takeResidentNativeTrainingTransport(e) {
				return
			}
			if npc := w.fishingTrainingTransport(); npc != nil {
				if stop, ok := w.residentTrainingTransportFallback(e); ok && w.stepResidentTrainingTransport(e, npc, stop) {
					if e.floor == stop.floor {
						r.returning = false
						r.training.replacementFloor = stop.floor
						r.training.replacement = aiWaypoint{x: stop.x, y: stop.y}
					}
					return
				}
			}
		}
	}
	// Check before optional village purchases. The flight still requires
	// healthy travelers, a free quote and the working balance.
	if takeoff != nil && w.aiActors.adaptiveTraining && r.intent.Ranking == original && w.takePaidHeroFlight(e, takeoff) {
		return
	}
	if w.aiActors.adaptiveTraining && (e.floor == r.circuit.homeFloor || e.floor == r.circuit.villageFloor) &&
		w.clearResidentFishingOverflow(e) {
		return
	}
	if w.aiActors.adaptiveTraining && w.stepResidentSpendRoom(e) {
		w.traceLedgerFlight(e, "controller:points_room", 0)
		return
	}
	if w.aiActors.adaptiveTraining {
		// Gifts, exchanges and experience boosts are instant and leave the
		// step to the resident's ordinary plan (#531).
		if w.stepResidentGiftPet(e) {
			w.traceLedgerFlight(e, "gift_action", 0)
		}
		if w.stepResidentBehaviorSpend(e) && r.spendPending {
			w.traceLedgerFlight(e, "controller:points_pending", 0)
			return
		}
		w.useResidentExperienceItem(e)
	}
	if w.aiActors.adaptiveTraining && (w.stepResidentUsefulItems(e) || w.collectResidentLoot(e) || (genou == nil && departure == nil && !heroGate && w.shopResidentVendors(e))) {
		return
	}
	// Give a paid departure one check before optional shopping on login.
	// Energy supply and clinic care still run.
	paidDeparture := genou != nil && genou.DepartureItem != 0 && w.now().Before(genou.Until) ||
		departure != nil && departure.valid(w.now(), r.nativeRouteFees[heroEntryFareKey])
	deferGear := paidDeparture && e.floor == r.circuit.villageFloor && r.intent == (residentIntent{})
	if w.aiActors.adaptiveTraining && w.startResidentSupply(e, false, deferGear) {
		return
	}
	if w.aiActors.residentRescue && (w.residentCreditStep(e) || w.stepResidentEmergencyForage(e)) {
		return
	}
	if w.aiActors.residentRescue && w.stepResidentCashReturn(e) {
		return
	}
	if w.aiActors.adaptiveTraining {
		// A script the roster paused continues from its checkpoint (#657).
		if w.waitingSOTSlot(e) {
			return
		}
		if w.resumeResidentScript(e) && e.assistTask != nil {
			return
		}
		entry := r.script
		if run := r.script; run != nil && w.stepResidentScript(e) {
			w.traceLedgerFlight(e, "controller:script", 0)
			// A decision may land inside the gate NPC's two-second delay.
			// Only that same entry script can retain the free onward walk.
			// A takeover, a full-roster retry or a new fare cannot inherit it.
			now := w.now()
			if rescue != nil && rescue.landed && rescue.recheckUntil.IsZero() && floor == 500 && e.floor == floor &&
				r.script == run && run.activityID == "hero-island-entry" && r.intent.Ranking == original &&
				now.Before(r.nextPetQuest) && now.Before(rescue.fare) &&
				r.intent.heroRescue == nil && r.intent.paidHeroWalk(rescue.fare) && rescue.fare.Equal(r.nativeRouteFees[heroEntryFareKey]) {
				if now.Before(r.intent.Until) {
					r.intent.heroRescue = rescue
				} else if r.fundedHeroGate() {
					if rescue.gateWait == nil {
						rescue.gateWait = &residentHeroGateWait{run: run, ranking: original, ready: r.nextPetQuest}
					}
					r.intent.heroRescue = rescue
				}
			}
			return
		}
		// The approach can finish on this tick, after ordinary field care.
		if w.prepareSOTGuard(e) {
			return
		}
		if w.answerResidentHelpCall(e) || w.answerResidentTeamCall(e) {
			return
		}
		if w.tryResidentCaptureOpportunity(e) {
			return
		}
		if w.stepResidentFusion(e) {
			return
		}
		if (r.nativeRouteID != "" || r.trainingRoute != nil) &&
			(r.returning || e.char.Gold >= w.residentCashReserve(e)+r.credit.Principal) && w.travelAIResident(e) {
			return
		}
		if w.retryPartialArrival(e) {
			return
		}
		if departure != nil && r.intent == (residentIntent{}) && w.continuePaidHeroTrip(e, departure) {
			return
		}
		if heroGate && r.intent.Ranking == original && r.intent.heroReload == reload && w.continuePaidHeroTrip(e, nil) {
			return
		}
		if genou != nil && r.intent == (residentIntent{}) && w.resumeReloadedGenou(e, genou) {
			return
		}
		if e.floor == 500 && rescue != nil && rescue.landed && r.intent.Ranking == original {
			if started, full := w.startPaidIslandRescue(e, rescue); started {
				return
			} else if full {
				// Only an otherwise eligible paid arrival may wait. Recheck on
				// the next decision, with one step of scheduling slack. Never
				// reserve a slot, renew the intent or retry a second time.
				now := w.now()
				if rescue.recheckUntil.IsZero() && now.Before(r.intent.Until) && rescue.fare.Equal(r.nativeRouteFees[heroEntryFareKey]) {
					rescue.recheckUntil = now.Add(2 * residentStepGap)
					r.intent.heroRescue = rescue
					p.goal = "已付费入岛，下一步再查委托名额"
					return
				}
				// A full roster alone does not prove the paid trip was lost.
				r.heroSlotMiss = true
				defer func() { r.heroSlotMiss = false }()
			}
		}
		// A completed paid entry must not immediately start unrelated
		// training on the same decision. A bound rescue still goes first.
		if entry != nil && entry.activityID == "hero-island-entry" && floor == 500 && e.floor == 500 && r.script == nil && !r.heroSlotMiss {
			return
		}
		if w.resumeReloadedShinku(e, arrival) {
			w.traceLedgerFlight(e, "controller:resume_market", 0)
			return
		}
		if w.chooseResidentIntent(e) {
			w.traceLedgerFlight(e, "controller:intent_action", 0)
			return
		}
		if r.shinkuSale != nil && w.stepShinkuMarket(e) {
			w.traceLedgerFlight(e, "controller:market", 0)
			return
		}
		// Settle a pending decision before acting. For a new request, let
		// the native action take its step first: it may cross a map or
		// start a script, invalidating a plan before the model even runs.
		if l := r.workLedger; l != nil && w.residentLedgerPlannerEnabled() {
			if l.planner.pending != nil {
				if w.stepResidentLedgerPlanner(e) {
					return
				}
			} else if l.planner.events != 0 || l.planner.flightRetry != nil || l.planner.localFirstFlight != nil {
				checked, used := w.stepOwnedLedgerFirstFlight(e, l)
				if used {
					return
				}
				floor, x, y := e.floor, e.x, e.y
				w.stepResidentRuleAction(e)
				switch {
				case e.aiActor != p || p.entity != e || p.resident != r || r.workLedger != l || l.planner.pending != nil:
					w.traceLedgerFlight(e, "rule_changed_binding", 0)
				case e.floor != floor:
					w.traceLedgerFlight(e, "rule_changed_floor", 0)
				case w.ledgerExitNext(e, x, y):
					w.traceLedgerFlight(e, "rule_exit_next", 0)
				case !checked:
					w.stepResidentLedgerPlanner(e)
				}
				return
			}
		}
	}
	w.stepResidentRuleAction(e)
}

func (w *World) stepResidentRuleAction(e *entity) {
	p, r := e.aiActor, e.aiActor.resident
	if w.aiActors.adaptiveTraining {
		if w.stepResidentSelectedSkill(e) {
			return
		}
		if e.floor == fishingOutskirts && w.stepResidentGateLayover(e) {
			return
		}
	}
	if w.aiActors.residentRescue && (r.returning || !w.aiActors.adaptiveTraining) {
		if w.residentWorkStep(e) {
			w.traceLedgerFlight(e, "rule:ledger_work", 0)
			return
		}
	}
	// A failed practice quote is not permission to spend on an
	// unrelated training route. Keep clinic and already-paid travel
	// ahead of the fallback, and leave the cave approach open at 79.
	if w.aiActors.adaptiveTraining && w.deferTrainingForMM(e) {
		if _, m, _ := journeyPet(e); m != nil && m.Level < 79 {
			p.goal = "MM 专训 · 等待安全带练条件"
			p.nextStep = w.now().Add(3 * time.Second)
			return
		}
	}
	if w.aiActors.adaptiveTraining && w.travelAIResident(e) {
		w.traceLedgerFlight(e, "rule:training_travel", 0)
		return
	}
	if w.aiActors.adaptiveTraining && e.floor != fishingOutskirts && w.stepResidentGateLayover(e) {
		return
	}
	var goal aiWaypoint
	side, circuit := r.doorOffset, r.circuit
	switch e.floor {
	case circuit.homeFloor:
		if r.returning && (r.clinicVisited || !w.residentReturnNeedsClinic(e)) {
			goal = circuit.home
			if goal.reached(e.x, e.y) {
				r.returning, r.trainingSteps = false, 0
				r.resupplied, r.clinicVisited = false, false
				r.defeats, r.criticalSince = 0, time.Time{}
				w.distributeResidentPoints(e, e.char.Points, e.char.Level)
				p.goal, p.nextStep = "rest", w.now().Add(w.residentRestDelay(r.index))
				w.saveAIActor(e)
				return
			}
		} else {
			goal = circuit.leaveHome[side]
		}
	case circuit.villageFloor:
		goal = circuit.leaveVillage[side]
		if w.residentClinicBeforeMarket(e) {
			p.goal = "rest"
			if w.startResidentReturnClinic(e) {
				return
			}
		}
		if (!w.aiActors.adaptiveTraining || r.returning) && w.walkResidentHomeMarket(e) {
			return
		}
		if trainer, _ := w.residentCraftTrainer(e, circuit.petShopFloor); trainer != nil {
			p.goal = "pet_shop"
			w.walkAIResident(e, circuit.enterPetShop[side])
			return
		}
		if r.returning {
			goal = circuit.returnHome[side]
			if !r.clinicVisited && w.residentReturnNeedsClinic(e) && w.startResidentReturnClinic(e) {
				return
			}
		} else if !r.resupplied {
			if w.aiActors.adaptiveTraining {
				r.resupplied = true
			} else {
				goal = circuit.counter
				if goal.reached(e.x, e.y) {
					r.resupplied = true
					p.nextStep = w.now().Add(6 * time.Second)
					w.saveAIActor(e)
					return
				}
			}
		}
	case circuit.marketFloor:
		goal = circuit.leaveMarket[side]
		shop := w.residentCounterSupply(e, false).shop
		if shop == nil {
			shop = w.residentJunkOffer(e, e.floor, false).shop // #646
		}
		if shop != nil && !w.residentClinicBeforeMarket(e) {
			p.goal = "market"
			w.walkAIResident(e, residentCounter(shop))
			return
		}
	case circuit.gearShopFloor, circuit.accessoryShopFloor:
		goal = circuit.leaveGearShop
		if e.floor == circuit.accessoryShopFloor {
			goal = circuit.leaveAccessoryShop
		}
		shop := w.residentGearOffer(e, e.floor, false).shop
		if shop == nil {
			shop = w.residentJunkOffer(e, e.floor, false).shop // #646
		}
		if shop != nil && !w.residentClinicBeforeMarket(e) {
			p.goal = "gear_shop"
			w.walkAIResident(e, residentCounter(shop))
			return
		}
	case circuit.petShopFloor:
		goal = circuit.leavePetShop[side]
		if w.residentClinicBeforeMarket(e) {
			p.goal = "rest"
			w.walkAIResident(e, goal)
			return
		}
		if w.storeResidentSpareCatch(e) {
			return
		}
		if buyer := w.residentPetBuyer(e, e.floor, w.residentSalePetSlot(e), false); buyer != nil {
			p.goal = "pet_shop"
			w.walkAIResident(e, residentCounter(buyer))
			return
		}
		if trainer, purchase := w.residentCraftTrainer(e, e.floor); trainer != nil {
			counter := residentCounter(trainer)
			if counter.reached(e.x, e.y) {
				w.trainResidentCrafter(e, trainer, purchase)
			} else {
				w.walkAIResident(e, counter)
			}
			return
		}
	case circuit.clinicFloor:
		goal = circuit.leaveClinic[side]
		if !r.clinicVisited && w.startResidentClinicScript(e) {
			return
		}
	case fishingOutskirts:
		adaptive := w.aiActors.adaptiveTraining && w.game.Battle != nil && w.Rules.EncounterRate > 0
		if w.aiActors.expeditions && circuit.villageFloor == fishingVillage &&
			e.char.Level >= 8 && (circuit == &fishingCircuit || (e.char.Level >= 12 && len(circuit.expedition) == 0)) &&
			!r.nextRouteCheck.After(w.now()) {
			r.nextRouteCheck = w.now().Add(15 * time.Second)
			if !w.advanceResidentExpedition(e) {
				w.advanceResidentFishingRoute(e)
			}
			if r.circuit != circuit && adaptive {
				if !r.training.start.IsZero() {
					w.bumpSpotDiag("reset:circuit_change")
				}
				r.training.start = time.Time{}
				r.training.assigned = false
			}
			circuit = r.circuit
		}
		if r.returning && adaptive {
			w.pauseResidentTraining(e)
		}
		if waypoint, moving := residentExpeditionWaypoint(e); moving {
			p.goal = "explore"
			markResidentActivity(e, activityExplore)
			w.walkAIResident(e, waypoint)
			return
		}
		if r.returning {
			goal = circuit.returnVillage[side]
		} else {
			goal = circuit.training[side]
			if r.alternateSpot && !adaptive {
				goal.y += 3
			}
			if goal.reached(e.x, e.y) || r.trainingSteps > 0 {
				r.trainingSteps++
				if !adaptive && r.trainingSteps >= 48+side*8+(r.index/2)*3 {
					r.returning = true
					w.saveAIActor(e)
					return
				}
				if adaptive {
					w.grindAIResident(e, goal)
					return
				}
				p.goal = "train"
				w.residentTrain(e, goal)
				return
			}
		}
	default:
		// A player may leave a former companion on another map. Resume local activity there.
		if w.aiActors.adaptiveTraining && !r.returning && w.trainResidentNearby(e) {
			return
		}
		if w.aiActors.adaptiveTraining && !r.returning && w.Rules.EncounterRate > 0 && w.game.Battle != nil && e.party == nil &&
			e.bus == nil && !noWarpFloors[e.floor] && w.elderPos(e).Floor != e.floor {
			w.seekResidentTraining(e)
			return
		}
		w.roamAIActor(e)
		return
	}
	p.goal = "explore"
	markResidentActivity(e, activityExplore)
	if res := r.unpaidHeroBagReturn(); res != nil && e.floor == fishingClinic && goal == circuit.leaveClinic[side] {
		if clinic := res.heroBagReturn.clinic; clinic != nil && clinic.phase == heroBagClinicTreated && w.canKeepHeroBagFare(e, r.workLedger, res) {
			w.walkAIResidentWithWarp(e, goal, func() {
				if e.floor == fishingVillage && e.moveEpoch == clinic.epoch+2 {
					clinic.phase, clinic.run = heroBagClinicExited, nil
				}
			})
			return
		}
	}
	w.walkAIResident(e, goal)
}

func (w *World) residentCashSaleTrip(e *entity) bool {
	r := e.aiActor.resident
	finalSale := r.livelihood != nil && w.now().Before(r.livelihood.FinalSaleUntil) && w.residentCashShortfall(e) > 0
	return !w.aiActors.adaptiveTraining || r.fundingTreatment || finalSale || ordinaryMarketTrip(r.intent) && (w.now().Before(r.intent.Until) || r.returning && r.intent.MarketReturn)
}

// A full bag can independently trigger a return on the tick after a
// decision, or survive a reload with no intent. Returning alone is not
// an instruction to sell a pet. Explicit market work and emergency
// treatment still use the complete market quote.
func (w *World) walkResidentHomeMarket(e *entity) bool {
	r := e.aiActor.resident
	// The short market intent may expire during the walk. An ordinary
	// market trip still gets a fresh quote, never a saved price or pet.
	if w.residentCashSaleTrip(e) {
		return w.walkResidentTownMarket(e, 0)
	}
	if e.floor != r.circuit.villageFloor || w.residentClinicBeforeMarket(e) {
		return false
	}
	offer, door := w.residentTownItemSale(e, true)
	if !residentSaleFreesSlot(e, offer) {
		return false
	}
	return w.walkResidentSale(e, offer, door, 0)
}

func (w *World) walkResidentTownMarket(e *entity, minimumProceeds int) bool {
	circuit := e.aiActor.resident.circuit
	if e.floor != circuit.villageFloor || w.residentClinicBeforeMarket(e) {
		return false
	}
	offer, door := w.residentBestTownSale(e)
	return w.walkResidentSale(e, offer, door, minimumProceeds)
}

func (w *World) walkResidentSale(e *entity, offer residentShopOffer, door aiWaypoint, minimumProceeds int) bool {
	p, circuit := e.aiActor, e.aiActor.resident.circuit
	if offer.shop == nil || offer.cashValue(minimumProceeds) < minimumProceeds {
		return false
	}
	switch door.exitFloor {
	case circuit.marketFloor:
		p.goal = "market"
	case circuit.petShopFloor:
		p.goal = "pet_shop"
	default:
		p.goal = "gear_shop"
	}
	w.walkAIResident(e, door)
	return true
}

func (w *World) stepResidentSelectedSkill(e *entity) bool {
	r := e.aiActor.resident
	if r.returning || r.script != nil || !w.now().Before(r.intent.Until) {
		return false
	}
	if selected := residentSelectedBid(r.intent); !w.residentWorkBlocked(e, selected) {
		if c := &r.waitCap; c.awaitingFreight(e) {
			if c.freightFull && !w.residentFreightHasCapacity(e) {
				return false
			}
			acted, why := w.tryResidentFreightPickup(e, true)
			c.freightFull, c.freightChecked = why == residentFreightFull, false
			return acted
		}
		if w.runResidentScoredAction(e, selected) {
			return true
		}
	}
	if r.intent.Goal == "train" || r.intent.Goal == "explore" || r.intent.Ranking == nil {
		return false
	}
	for _, candidate := range r.intent.Ranking {
		if candidate.Goal == "train" || candidate.Goal == "explore" {
			break
		}
		if candidate.Goal != "" && candidate.Goal != r.intent.Goal && !w.residentWorkBlocked(e, candidate) &&
			w.runResidentFallback(e, candidate) {
			return true
		}
	}
	return false
}

func (w *World) runResidentFallback(e *entity, bid residentBid) bool {
	r := e.aiActor.resident
	if bid.Goal != "quest" || bid.Quest != "hero-island-entry" || bid.Script != residentHeroIslandEntryScript.ID || r.intent.heroFallback != nil {
		return w.runResidentScoredAction(e, bid)
	}
	// Scope the dispatch to this call. A walk to the shop, a held ticket
	// or a rejected action must leave no proof of payment.
	receipt := &residentHeroFallback{ranking: r.intent.Ranking, goal: r.intent.Goal}
	r.intent.heroFallback = receipt
	acted := w.runResidentScoredAction(e, bid)
	if r.intent.heroFallback == receipt && receipt.until.IsZero() {
		r.intent.heroFallback = nil
	}
	return acted
}

func residentSelectedBid(intent residentIntent) residentBid {
	if intent.Ranking != nil {
		for _, bid := range intent.Ranking {
			if bid.Goal == intent.Goal {
				return bid
			}
		}
	}
	return residentBid{Goal: intent.Goal}
}

func (w *World) runResidentScoredAction(e *entity, bid residentBid) bool {
	r := e.aiActor.resident
	previousReceipt := r.dispatchReceipt
	r.dispatchReceipt = nil
	defer func() { r.dispatchReceipt = previousReceipt }()
	if r.workLedger != nil && r.script == nil && r.sharedAssist == nil {
		if res := r.workLedger.Resume; res != nil && bid.freightProof == res && bid.Goal == res.Bid.Goal && bid.Script == res.Bid.Script &&
			bid.Quest == res.Bid.Quest && (!res.fundedActivity() || bid.fundedDispatch == res) {
			r.dispatchReceipt = res
		}
	}
	switch bid.Goal {
	case "team":
		if bid.Goal == e.aiActor.resident.intent.Goal {
			return w.residentSocialStep(e)
		}
	case "craft":
		if bid.Recipe == wellAxe {
			return w.stepWellCraft(e)
		}
		return w.craftResidentEquipment(e)
	case "quest":
		// Model dispatch runs the selected bid immediately, before the next tick.
		if bid.Quest == "shinku-cave" && r.stockTrip != nil && r.stockTrip.ticket != nil {
			return w.stepResidentStock(e)
		}
		if bid.Quest == petBlessingQuest {
			return w.stepPetBlessing(e, bid)
		}
		if bid.Quest == shinzoQuest {
			return w.stepShinzo(e)
		}
		if bid.Quest == sealHuntQuest {
			return w.stepSealHunt(e)
		}
		if bid.Quest == sealQuest {
			return w.stepSealApproach(e)
		}
		if bid.Quest == sigQuest {
			return w.stepSigTrial(e)
		}
		if bid.Quest == skyQuest {
			return w.stepSkyTrial(e)
		}
		if bid.Quest == darkTrialQuest {
			return w.stepDarkTrial(e)
		}
		if bid.Quest == doctorQuest {
			return w.startResidentDoctor(e)
		}
		if bid.Quest == ranchID {
			if !w.residentRanchReady(e) {
				return false
			}
			a := w.ranchEntry(e)
			return w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: ranchID, ConfirmItems: a.MaterialIDs, ConfirmTicket: a.Ticket != ""}, ranchTitle, nil)
		}
		if bid.Quest == radishTradeID {
			return w.residentRadishTradeReady(e) && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: radishTradeID, ConfirmItems: []int{19703, 12093}}, radishTradeTitle, nil)
		}
		if bid.Quest == radishID {
			return w.residentRadishReady(e) && w.startResidentSharedAssist(e, radishID, radishTitle)
		}
		if garunaTask(bid.Quest) {
			a, v := w.residentOre(e)
			return v > 0 && a.ID == bid.Quest && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == dreamTripID {
			a, v := w.residentDreamTrip(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == antelopeID {
			a, v := w.residentAntelope(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: a.GoldBudget > 0, GoldLimit: a.GoldBudget}, a.Title, nil)
		}
		if bid.Quest == mengID {
			a, v := w.residentMeng(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: a.GoldBudget > 0, GoldLimit: a.GoldBudget}, a.Title, nil)
		}
		if bid.Quest == flowerDeparture {
			return w.stepNorthExchange(e, w.planFlowerDeparture(e), flowerTickets)
		}
		if bid.Quest == yamDeparture {
			return w.stepNorthExchange(e, w.planYamDeparture(e), yamTickets)
		}
		if bid.Quest == yamTripID {
			a, v := w.residentYamTrip(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: a.GoldBudget > 0, GoldLimit: a.GoldBudget}, a.Title, nil)
		}
		if bid.Quest == samugirStoreID {
			a, v := w.residentSamugirStore(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == mineID {
			a, v := w.residentMine(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: a.GoldBudget > 0, GoldLimit: a.GoldBudget}, a.Title, nil)
		}
		if bid.Quest == southTickets {
			return w.stepSouthTickets(e)
		}
		if bid.Quest == jajaReturnTicket {
			offer, _ := w.jajaReturnOffer(e, w.residentDecisionState(e))
			return w.stepSouthPurchase(e, offer)
		}
		if bid.Quest == karutaDepartureID {
			return w.stepKarutaDeparture(e)
		}
		if bid.Quest == marjuApproachID {
			return w.stepMarjuDeparture(e)
		}
		if bid.Quest == sadonDeparture {
			return w.stepSadonDeparture(e)
		}
		if bid.Quest == mengDeparture {
			return w.stepMengDeparture(e)
		}
		if bid.Quest == mineDeparture {
			return w.stepMineDeparture(e)
		}
		if bid.Quest == cedarDeparture {
			return w.stepCedarDeparture(e)
		}
		if bid.Quest == cedarID {
			a, v := w.residentCedar(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == dragonReturnID || dragonChoice(bid.Quest) != nil {
			a, v := w.residentDragon(e)
			return v > 0 && a.ID == bid.Quest && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == gemsID {
			a, v := w.residentGems(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == compassWalk || bid.Quest == compassPrizeID {
			a, v := w.residentCompass(e)
			return v > 0 && a.ID == bid.Quest && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == sadonID {
			a, v := w.residentSadon(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == rexID {
			a, v := w.residentRex(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == janID {
			a, v := w.residentJan(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: janID, ConfirmTicket: a.Ticket != "", ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == goayaMailID {
			a, v := w.residentGoayaMail(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == haroID {
			a, v := w.residentHaro(e)
			return v > 0 && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: haroID, ConfirmTicket: a.Ticket != "", ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if strings.HasPrefix(bid.Quest, sotPrefix) {
			a, v := w.residentSOT(e)
			if bid.Quest == sotCClinic {
				return v > 0 && a.ID == sotCClinic && w.stepSOTCClinic(e)
			}
			if bid.Quest == sotRejoinQuest && v > 0 && a.ID == sotRejoinQuest {
				path := w.sotRejoinPath(e)
				if len(path) == 0 {
					return false
				}
				goal := aiWaypoint{x: 29, y: 37}
				r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
				w.walkAIResident(e, goal)
				if sotVictoryLanding(e) {
					r.intent.Until, r.nextIntent = w.now(), w.now()
				}
				return true
			}
			if bid.Quest == sotHomeExit && v > 0 && a.ID == sotHomeExit {
				_, step := sotProgress(e)
				door, ok := w.residentSOTHomeExit(e, step)
				if !ok || !w.walkPublicResidentExitWithin(e, door, a.Title, 64) {
					return false
				}
				if e.floor == fishingVillage {
					r.intent.Until, r.nextIntent = w.now(), w.now()
				}
				return true
			}
			if route := sotWalkForBid(bid.Quest); route != "" {
				if v <= 0 || a.ID != bid.Quest {
					return false
				}
				if route == sotApproach || route == sotDMine || route == sotEleventhWalk {
					return w.startResidentSharedAssist(e, route, a.Title)
				}
				w.assignResidentScript(e, route)
				return e.aiActor.resident.script != nil && e.aiActor.resident.script.entryID == route
			}
			return v > 0 && a.ID == bid.Quest && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil)
		}
		if bid.Quest == jotA || bid.Quest == jotB {
			return w.startResidentJOT(e, bid.Quest)
		}
		if bid.Quest == katanCrossing {
			return w.stepKatanCrossing(e)
		}
		if bid.Quest == katanFirstDeparture || bid.Quest == katanDeparture {
			return w.takeKatanFlight(e, bid.Quest)
		}
		if bid.Quest == katanDeliveryQuest {
			return w.stepKatanDelivery(e)
		}
		if bid.Quest == katanFishQuest {
			return w.stepKatanRequest(e)
		}
		if bid.Quest == marlonQuest {
			if e.floor != 3400 && e.floor != 3412 && e.floor != 3406 {
				return w.beginMarlonDeparture(e)
			}
			return w.startMarlon(e)
		}
		// A native controller can keep ticking its own single-activity
		// interpreter. Never restart it or walk around it with a stale bid.
		if run := r.script; run != nil {
			program := w.aiActors.activityScripts[bid.Quest]
			if program == nil || run.script != program || run.entryID != program.ID ||
				run.activityID == "" || run.activityID != bid.Quest || bid.Script != "" ||
				bid.fundedDispatch != nil || bid.freightProof != nil || e.busy() ||
				e.assistTask != nil || r.returning || e.aiActor.owner != nil {
				return false
			}
			return w.stepResidentScript(e)
		}
		if res := bid.fundedDispatch; res != nil && (res.Bid.Quest != bid.Quest || res.Bid.Script != bid.Script || !w.validSupplyResume(e, res)) {
			return false
		}
		// A replayed bid can bypass scoring. Only a directed handoff
		// may start this pickup while the delivery leg remains manual.
		if bid.Quest == "dream-light" {
			return false
		}
		if w.fixedResidentReadyForRebirth(e) && !residentRebirthCavePlan(bid.Quest) {
			return false
		}
		// A previously scored alternative can outlive a failed island visit.
		if bid.Quest == "hero-island-entry" && bid.fundedDispatch == nil && bid.freightProof == nil && w.deferSamugirRescue(e) {
			return false
		}
		if bid.fundedDispatch != nil && w.deferHeroFeatherDispatch(e, bid) {
			return false
		}
		if bid.Quest == "hero-island-entry" && w.beginRescueStorage(e, bid) {
			return true
		}
		// Only a scored dispatch carrying the selected script can claim
		// a new savings goal. Cover the interpreter, full trial slots and
		// the village counter without arming a quote or a controller walk.
		if p := w.aiActors.activityScripts[bid.Quest]; p != nil && bid.Script == p.ID {
			r := e.aiActor.resident
			before := r.earnGoal
			defer func() {
				if g := r.earnGoal; g != nil && g != before && r.script == nil && g.For == residentLedgerQuestTitle(bid.Quest) {
					w.rememberFundedStart(e, p, bid.Quest, g.For, &scriptShortfall{Kind: shortfallGold, Need: g.Target, Detail: g.For + "：出发资金不足"})
				}
			}()
		}
		if program := w.aiActors.activityScripts[bid.Quest]; program != nil &&
			w.aiActors.activeScriptTrials < 6 && w.startResidentActivityScript(e, program, bid.Quest) {
			return true
		}
		if w.residentActivityRouteGap(e, bid.Quest) {
			return false
		}
		return w.pursueResidentActivity(e, bid.Quest)
	case "help":
		return w.helpNearbyResident(e)
	case "market":
		if bid.fareSale {
			return false
		} // Only the guarded counter walk may execute this bid.
		if bid.bagOnly {
			door, ok := w.residentBagSaleDoor(e)
			if !ok {
				return false
			}
			e.aiActor.goal = "整理背包 · 去道具店"
			w.walkAIResident(e, door)
			return true
		}
		shortfall := w.residentCashShortfall(e)
		if shortfall > 0 && w.walkResidentTownMarket(e, shortfall) {
			return true
		}
		if sale, _ := w.residentBestTownSale(e); w.residentDeferTrainingSale(e, max(sale.total, sale.batchTotal)) {
			return false
		}
		// A shop sale comes first: junk, and gear past its listing deadline,
		// go to the NPC; the stall is only for gear with a real market (#646).
		if w.walkResidentTownMarket(e, 0) || w.openResidentVendor(e) || w.stepResidentPetMarket(e) || w.stepResidentGearExchange(e) {
			return true
		}
		c := e.aiActor.resident.circuit
		if e.floor != c.villageFloor && e.floor != c.homeFloor && e.floor != c.clinicFloor &&
			!residentShopInterior(e) && !residentHasFreight(e) && !noWarpFloors[e.floor] {
			if shortfall <= 0 && (e.floor == 300 || e.floor == dannaVillageFloor || e.floor == dannaClinicFloor) &&
				w.residentFiveBrothersRetreat(e) {
				// An optional sale at the home market cannot justify using
				// the protected quest's local retreat as a trip home.
				return false
			}
			if sale, _ := w.residentBestTownSale(e); sale.shop == nil || w.residentDeferProtectedSeaMarketReturn(e, shortfall) {
				return false
			}
			r := e.aiActor.resident
			// A fallback bid can start a trip while another goal is selected.
			if !ordinaryMarketTrip(r.intent) {
				r.intent = residentIntent{Goal: "market", Until: w.now()}
			}
			r.intent.MarketReturn = true
			r.returning = true
			return w.travelAIResident(e)
		}
	case "freight":
		if bid.Script == residentJiajiaFreightScript.ID {
			if plan, _ := w.residentJiajiaFreightReady(e); plan.legs > 0 {
				w.startResidentScript(e, &residentJiajiaFreightScript)
				w.stepResidentScript(e)
				return true
			}
		}
		if residentFreightProgram(bid.Script) && w.residentFreightScriptReady(e) {
			w.startResidentScript(e, &residentFreightScript)
			r := e.aiActor.resident
			// A manual run or another scoring pass must never inherit an
			// outstanding order. Keep the key through long journeys.
			if f := bid.freightFiller; f != nil && r.workLedger != nil && w.residentLedgerMode() == residentLedgerOn && !r.workLedger.fromPreviousLife(e) {
				if b := r.workLedger.block(f.Frame.Key); b != nil && b.Filler == f && b.filling(w.now()) && w.now().Before(b.earnStartUntil) {
					r.script.freightParent = b.Key
					w.aiActors.workLedgerStats.FreightFunding.Started++
				}
			}
			w.stepResidentScript(e)
			return true
		}
		return w.stepResidentFreightWork(e, true)
	case "forage":
		if bid.Script == residentForageScript.ID && w.residentForageScriptReady(e) {
			w.startResidentScript(e, &residentForageScript)
			return w.stepResidentScript(e)
		}
		return w.forageResidentMeat(e)
	case "script":
		if bid.transfer != nil {
			return w.startResidentTransfer(e, bid)
		}
		if program := w.aiActors.scripts[bid.Script]; program != nil {
			if w.fixedResidentReadyForRebirth(e) && residentUnrelatedActivityScript(program) {
				return false
			}
			start, reachable := w.residentScriptStart(e, program)
			if !reachable {
				return w.returnFromMaterialTrip(e, program)
			}
			if t, ok := arrivalFor(program); ok && t.pet != "" && e.pets.free() < 0 {
				return w.beginCaptureStorage(e, program)
			}
			objective := ""
			fish := w.katanTarget(e, program)
			if fish != nil {
				if w.game.Battle == nil {
					return false
				}
				if area := w.game.Battle.AreaAt(fish.floor, fish.x, fish.y); area == nil || area.Index != fish.area {
					return false
				}
				if why := w.arrivalTargetDeparture(e, fish.arrivalTarget); why != "" {
					w.blockResidentWork(e, "script:"+program.ID, residentBlockPetWeak, why, residentWorkNeed{})
					return false
				}
			}
			if fish == nil && residentScriptIsTransport(program) {
				_, _, objective = w.residentTransportOpportunity(e, program, w.residentDecisionState(e))
				if objective == "" {
					return false
				}
			}
			// Check the requirements before the program starts: prepare
			// what can be prepared, skip the program otherwise.
			checkpoint := w.residentItemContinuation(e, program)
			prepare := w.residentScriptPreparation
			if checkpoint != nil {
				prepare = w.residentInterruptedPreparation
			}
			remedies, blocked := prepare(e, program)
			if blocked != nil {
				w.commitResidentGoldGap(e, program.Title, blocked)
				w.noteResidentScriptSkip(e, program, blocked)
				w.rememberFundedStart(e, program, "", program.Title, blocked)
				return false
			}
			if len(remedies) > 0 {
				if checkpoint == nil && remedies[0].kind == remedyTrip {
					return w.startQuestTrip(e, program, "", remedies[0])
				}
				started := w.prepareResidentScriptRemedies(e, program, remedies)
				if started && checkpoint == nil {
					w.bookVillageScriptReturn(e, program, remedies)
				}
				return started
			}
			if checkpoint != nil {
				if w.residentGapScript(e) != program {
					return false
				}
				run := checkpoint.run
				e.aiActor.resident.workLedger.Resume.checkpoint = nil
				run.retries, run.retryReason, run.backtrack = 0, "", true
				e.aiActor.resident.script = run
				w.aiActors.activeScriptTrials++
				return w.stepResidentScript(e)
			}
			if !start.reached(e.x, e.y) {
				e.aiActor.goal = "走去脚本入口 · " + program.Title
				w.walkAIResident(e, start)
				return true
			}
			// Verified field jobs need the resident interpreter to keep the battle goal after the last walk.
			if fish == nil && (objective == "" || isSeaPass(program.ID) || program.ID == officeWalkID || isDreamGuide(program.ID)) && w.residentUsesSharedExecutor(e, program) {
				// One assist (#532): a program the shared executor runs
				// goes through its internal entry, as on the human panel.
				if !w.startResidentSharedAssist(e, program.ID, program.Title) {
					return false
				}
				if isDreamGuide(program.ID) {
					e.aiActor.resident.sharedAssist.dreamObjective = objective
				} else if _, ok := villageCrossings[program.ID]; ok {
					e.aiActor.resident.sharedAssist.crossingObjective = objective
				}
				return true
			}
			if why := w.arrivalDeparture(e, program); why != "" {
				w.blockResidentWork(e, "script:"+program.ID, residentBlockPetWeak, why, residentWorkNeed{})
				return false
			}
			w.startResidentScript(e, program)
			run := e.aiActor.resident.script
			run.travelQuest = objective
			if fish != nil {
				run.fish = fish
				// Verified hunts can outlast a five-minute trial at world tick speed.
				if residentScriptDuration(program) == 5*time.Minute {
					switch program.ID {
					case airlineFishPrepared, airlineFishQika:
						run.expires = run.entryAt.Add(10 * time.Minute)
					case airlineFishSam:
						// Cross the field and Kuo before hunting in the cave.
						run.expires = run.entryAt.Add(15 * time.Minute)
					}
				}
				run.battleChosen = true
			}
			if !w.equipVillageWalk(e, program, run) {
				w.finishResidentScript(e, "交通所需首饰不可用", false)
				return false
			}
			return w.stepResidentScript(e)
		}
	case "pet":
		if bid.Script == trainingCampaignID {
			pets, cmd := w.residentPracticeGoals(e)
			if pets == [PetSlots]*Pet{} || pets != bid.practiceGoals || !w.startResidentSharedGoal(e, cmd, "渔村自选练级", nil) {
				return false
			}
			e.assistTask.training.pairPractice = true
			return true
		}
		if bid.Script == trioTrainingID {
			return e.char.Level < MaxLevel && bid.trainingPets == w.selectedTrainingPair(e) && w.residentPairPractice(e) && w.startResidentSharedAssist(e, trioTrainingID, "人物与双宠同练")
		}
		if bid.Script == petTrainingID {
			if bid.trainingPets != w.selectedTrainingPair(e) || !w.residentPairPractice(e) || !w.startResidentPetTraining(e) {
				return false
			}
			e.assistTask.training.pairPractice = true
			return true
		}
		if bid.trainee != nil {
			if bid.marefiaLeg != "" {
				return bid.Script == "" && w.takeResidentMarefiaLeg(e, bid)
			}
			if e.floor == 1400 {
				return bid.Script == "" && w.flyToPractice(e, bid)
			}
			return bid.Script == "" && w.stepResidentPetPracticeFor(e, bid.trainee)
		}
		if bid.Script == residentFusionScript.ID {
			return w.startResidentFusion(e, bid.Reason)
		}
		if (w.residentAbuPetPractice(e).target > 0 || w.residentCanRecruitBackup(e)) && w.travelAIResident(e) {
			return true
		}
		if bid.Script == residentCaptureScript.ID && w.startResidentCaptureScript(e) {
			w.stepResidentScript(e)
			return true
		}
		return w.stepResidentBackupStorage(e) || w.stepResidentBabyHunt(e) || w.stepResidentPetPractice(e)
	case "build":
		if e.char.Points >= 6 {
			before := e.char.Points
			w.distributeResidentPoints(e, before, e.char.Level)
			e.aiActor.goal = "分配能力点"
			w.recordAIProfile(e.aiActor, "加点", fmt.Sprintf("按游玩风格分配了 %d 点", before-e.char.Points))
			w.saveAIActor(e)
			return true
		}
	}
	return false
}

func (w *World) residentRestDelay(index int) time.Duration {
	if w.residentIdleSpeed(w.now()) > 1 {
		return time.Duration(500+(index%8)*250) * time.Millisecond
	}
	return time.Duration(3+index%8) * time.Second
}

// Advance to a verified encounter area using native movement.
func (w *World) advanceResidentFishingRoute(e *entity) bool {
	r := e.aiActor.resident
	if e.char.Level < 8 || e.floor != fishingOutskirts || r.returning || r.circuit != &fishingCircuit || e.busy() {
		return false
	}
	goal := aiWaypoint{x: 156, y: 628, radius: 1}
	area := w.game.Battle.AreaAt(e.floor, goal.x, goal.y)
	if area == nil || area.Index != 64 || !w.aiWalkable(e.floor, goal.x, goal.y) {
		return false
	}
	if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 100)) == 0 {
		return false
	}
	circuit := fishingCircuit
	circuit.training = [2]aiWaypoint{goal, goal}
	r.circuit = &circuit
	r.trainingSteps = 0
	r.path = nil
	return true
}

var fishingExpedition = []aiWaypoint{
	{x: 156, y: 628, radius: 1}, {x: 188, y: 596, radius: 1}, {x: 220, y: 564, radius: 1},
	{x: 252, y: 532, radius: 1}, {x: 284, y: 500, radius: 1}, {x: 316, y: 472, radius: 1},
	{x: 348, y: 444, radius: 1}, {x: 365, y: 440, radius: 0},
}

func (w *World) advanceResidentExpedition(e *entity) bool {
	r := e.aiActor.resident
	if r.circuit.villageFloor != fishingVillage || e.char.Level < 12 || e.floor != fishingOutskirts ||
		len(r.circuit.expedition) > 0 || e.busy() {
		return false
	}
	// Do not install a competing expedition in the step that is taking an
	// authorized full-bag return home. Ordinary retreats still use this trail.
	if res := r.unpaidHeroBagReturn(); r.returning && res != nil && w.canKeepHeroBagFare(e, r.workLedger, res) {
		return false
	}
	stop := fishingExpedition[len(fishingExpedition)-1]
	area := w.game.Battle.AreaAt(fishingOutskirts, stop.x, stop.y)
	if area == nil || area.Index != 37 {
		return false
	}
	near := false
	for _, point := range fishingExpedition {
		if max(abs(e.x-point.x), abs(e.y-point.y)) <= 42 {
			near = true
			break
		}
	}
	if !near {
		return false
	}
	circuit := *r.circuit
	circuit.expedition = fishingExpedition
	circuit.training = [2]aiWaypoint{stop, stop}
	r.circuit = &circuit
	r.trainingSteps = 0
	r.path = nil
	r.routeStarted = false
	return true
}

// An expedition follows validated short path segments in either direction.
func residentExpeditionWaypoint(e *entity) (aiWaypoint, bool) {
	r := e.aiActor.resident
	trail := r.circuit.expedition
	if len(trail) == 0 {
		return aiWaypoint{}, false
	}
	if !r.routeStarted || r.routeReturning != r.returning {
		r.routeIndex = 0
		best := max(abs(e.x-trail[0].x), abs(e.y-trail[0].y))
		for index, at := range trail[1:] {
			distance := max(abs(e.x-at.x), abs(e.y-at.y))
			if distance < best {
				best, r.routeIndex = distance, index+1
			}
		}
		r.routeStarted, r.routeReturning, r.routeComplete = true, r.returning, false
	}
	if r.routeComplete {
		return aiWaypoint{}, false
	}
	at := trail[r.routeIndex]
	if at.reached(e.x, e.y) {
		if r.returning {
			if r.routeIndex == 0 {
				r.routeComplete = true
				return aiWaypoint{}, false
			}
			r.routeIndex--
		} else {
			if r.routeIndex == len(trail)-1 {
				r.routeComplete = true
				return aiWaypoint{}, false
			}
			r.routeIndex++
		}
	}
	return trail[r.routeIndex], true
}

// Retain the server's configured number of points while allocating each
// level separately so a multi-level win respects the level breakpoints.
func (w *World) distributeResidentPoints(e *entity, points, level int) {
	c := &e.char
	style := ""
	if e.aiActor != nil && e.aiActor.resident != nil {
		style = e.aiActor.resident.disposition.Style
	}
	for i := range min(points, c.Points) {
		stat := 3
		switch {
		case e.soloTraining() != nil:
			// On the solo circuit there is no party tank. Spend the normal
			// level grants on endurance and offense before raising speed.
			stat = [...]int{0, 1, 2, 1, 2, 3}[((level%2)*3+i)%6]
		case style == "养宠" && level <= 30 && i%3 == 1:
			stat = 0
		case style == "冲级" && level <= 30 && i%3 == 1:
			stat = 1
		case level <= 30 && i%3 == 2, level <= 60 && level > 30 && i%3 == 1, level > 60 && i%3 != 0:
			stat = 2
		case level > 30 && level <= 60 && i%3 == 2:
			stat = 1
		}
		if !spendStatPoint(e, stat) {
			spendStatPoint(e, 0)
		}
	}
}

func (w *World) prepareAIResident(e *entity) bool {
	// Route previews may share inventory and pets with the live resident.
	if (e.floor == 10103 || e.floor == 5540) && e.aiActor.entity != e {
		return false
	}
	r := e.aiActor.resident
	now := w.now()
	if w.reviewResidentStall(e, now) {
		return true
	}
	if w.stepResidentWaitCap(e) {
		return true
	}
	if r.review != "" && w.planAIActor(e, r.review) {
		r.review = ""
	}
	// Keep the exact post-guard landing until the resident can rank
	// the walk to D11. Ordinary pet care only starts below half HP.
	if sotVictoryLanding(e) && w.residentIslandQuestAvailable(e) && !residentHasFreight(e) && w.belowEncounterHP(e, 65) {
		if w.sotDWalkAllowed(e, sotDThieves) {
			if w.recoverWithAssist(e, basicResidentFieldRecovery()) {
				return true
			}
			if e.party == nil && e.bus == nil && w.encounterHPReason(e, 65) == assistReasonPlayerHP {
				r.returning, r.clinicVisited = true, false
				w.recordAIProfile(e.aiActor, "补给", "过关后无法恢复体力，回诊后重新挑战")
				return true
			}
		}
	}
	if nearSOT(e, sotStops[0][6], 4) && sotCHolds(e, 7) && w.residentIslandQuestAvailable(e) && w.belowEncounterHP(e, 65) && w.recoverWithAssist(e, basicResidentFieldRecovery()) {
		return true
	}
	if w.prepareYamBridge(e) {
		return true
	}
	// The approach task releases field care at the third floor.
	if e.floor >= 31603 && e.floor <= 31610 && w.aiActors.adaptiveTraining && w.belowEncounterHP(e, 65) && w.recoverWithAssist(e, basicResidentFieldRecovery()) {
		return true
	}
	// Re-entering the thieves' cave after a reload requires the same
	// field care as the ongoing expedition, before quest readiness is scored.
	if sadonCave(e.floor) && w.aiActors.adaptiveTraining && e.eventNow(13) && !e.eventDone(13) &&
		w.belowEncounterHP(e, 65) && w.recoverWithAssist(e, basicResidentFieldRecovery()) {
		return true
	}
	// A reload after the bandits loses the shared task's recovery policy.
	// Cover the gap between ordinary field care and the 65% readiness check.
	if (e.floor == 20607 || e.floor == 20608) && w.aiActors.adaptiveTraining && e.eventDone(20) &&
		!e.eventDone(21) && w.belowEncounterHP(e, 65) {
		if phase, why := w.janProgress(e); why == "" && phase >= janDaughter && w.recoverWithAssist(e, basicResidentFieldRecovery()) {
			return true
		}
	}
	// A reload after Bacchus can leave the pet between the usual field
	// ration trigger (50%) and the quest readiness threshold (65%).
	if e.floor == 31805 && e.eventNow(27) && !e.eventDone(27) && w.hasItem(e, 2533) &&
		w.aiActors.adaptiveTraining && w.belowEncounterHP(e, 65) && w.recoverWithAssist(e, basicResidentFieldRecovery()) {
		return true
	}
	// Shared navigation releases its recovery policy on arrival. Keep the
	// same care available between stationary battles in the seal maze.
	if (e.floor >= 30611 && e.floor <= 30619 || e.floor >= 60040 && e.floor <= 60044 || e.floor == 30689 || e.floor >= 30691 && e.floor <= 30699) &&
		w.belowEncounterHP(e, 65) && (w.sealHuntEligible(e) || w.skyEligible(e) || w.darkTrialEligible(e) || w.sigEligible(e)) {
		if w.recoverWithAssist(e, basicResidentFieldRecovery()) {
			return true
		}
	}
	hp, mp := w.maxHPMP(e)
	if (e.floor == 10006 || e.floor == 10007 || r.abuVisit != "") && w.stepAbuVisit(e, mp) {
		return true
	}
	hurt, depleted := e.char.HP >= 0 && e.char.HP*2 < hp, e.char.MP*5 < mp*2
	traveling := !r.returning && (r.nativeRouteID != "" || r.trainingRoute != nil &&
		(e.floor == fishingOutskirts || residentDungeonAt(e.floor) == r.trainingRoute))
	inField := e.floor == fishingOutskirts || e.floor == 300 || residentDungeonAt(e.floor) != nil
	if w.aiActors.adaptiveTraining && w.mmPracticeCarePending(e) {
		return w.prepareResidentFieldRecovery(e, hp, e.char.HP >= 0 && e.char.HP*4 < hp*3, false, true)
	}
	if (mmPracticeFloor(e) || w.quarryAtHome(e)) && w.aiActors.adaptiveTraining && r.practicePet == nil && w.prepareBlueDeparture(e, hp, mp) {
		return true
	}
	// Keep the normal recovery margin at MM practice sites outside
	// the usual dungeon circuits.
	poruCare := e.floor == 5540 && (w.aiActors.petFirstCampaign && residentCampaignProfile(e) || w.supervisedPoruPractice(e))
	mmTraining := (mmPracticeFloor(e) || e.floor == 10103 || poruCare) && r.practicePet != nil && r.practicePet == w.petAt(e, e.pets.Battle) && (fordTraining(e, r.practicePet) || kelReturnStage(e, r.practicePet) || e.floor == 10103 && kelPracticeStage(e, r.practicePet) || poruPracticeStage(e, r.practicePet)) && w.residentMarefiaTrainee(e, r.practicePet)
	// A relog loses the practice pointer. Keep the nursery's admission
	// margin while the same resident is still escorting the island trainee.
	if poruCare && !mmTraining && e.aiActor.owner == nil && e.party == nil && !residentHasFreight(e) {
		if _, pet, why := journeyPet(e); why == "" && pet != nil && poruPracticeStage(e, pet) && w.residentMarefiaTrainee(e, pet) {
			mmTraining = true
		}
	}
	preparing := w.aiActors.adaptiveTraining && (mmTraining || inField || traveling || r.script != nil && r.script.activityID != "" ||
		e.floor == r.circuit.villageFloor || e.floor == r.circuit.homeFloor)
	recoverHP := hurt || preparing && e.char.HP >= 0 && e.char.HP*5 < hp*4
	if run := r.script; run != nil && run.recovery != nil {
		if w.tickFieldRecovery(e) {
			return true
		}
	} else if w.prepareResidentFieldRecovery(e, hp, recoverHP, depleted, preparing) {
		return true
	}
	if w.aiActors.adaptiveTraining && !hurt && (inField || residentInTown(e)) && w.packBeforeForage(e) {
		return true
	}
	if inField {
		// Make room for the next route's supplies before deciding to turn
		// back with a bag full of unsellable duplicates from encounters.
		if w.aiActors.adaptiveTraining && !r.returning && r.script == nil && !residentHasFreight(e) &&
			w.freeBagSlots(e) < 3 && (w.discardResidentOverflow(e, true) || w.dropResidentFieldJunk(e)) {
			return true
		}
		// Ordinary attacks still work at zero MP. Keep HP, defeats and a full bag as independent reasons to retreat.
		critical := e.char.HP >= 0 && e.char.HP*10 < hp*3
		if !critical {
			r.criticalSince = time.Time{}
		} else if r.criticalSince.IsZero() {
			r.criticalSince = now
		}
		canUnload := residentFullBag(e) && !residentHasFreight(e) && (!w.aiActors.adaptiveTraining ||
			w.residentOverflowSlot(e, false) >= 0 || w.residentSupplyOffer(e, r.circuit.marketFloor, false, !w.residentCashSaleTrip(e)).shop != nil ||
			w.residentGearOffer(e, r.circuit.gearShopFloor, false).shop != nil ||
			w.residentGearOffer(e, r.circuit.accessoryShopFloor, false).shop != nil ||
			w.residentHasHomeJunkSale(e))
		withoutRecovery := false
		if w.aiActors.adaptiveTraining && hurt {
			cost, clinic := w.residentHPTreatmentCost(e)
			withoutRecovery = clinic && e.char.Gold >= cost || critical && residentDungeonAt(e.floor) != nil
		}
		if !r.returning {
			reason := ""
			switch {
			case r.defeats >= 2:
				reason = "连续战败，回村休整"
			case withoutRecovery:
				reason = "耐久不足一半且野外无法继续补血，回村治疗"
			case !r.criticalSince.IsZero() && now.Sub(r.criticalSince) >= 2*time.Minute:
				reason = "耐久连续两分钟低于三成，回村治疗"
			case canUnload:
				if !hurt && w.prepareMiningBeforeUnload(e) {
					return true
				}
				// A second drop on the walk back can fill the last slot.
				// Keep the checked market return unless care takes priority.
				if !hurt && now.Before(r.gateForageUntil) && w.savingResidentQuestFare(e) && w.resumeGateForage(e) {
					return true
				}
				w.beginHeroBagReturn(e)
				reason = "背包已满，有货可出售，回村卸货"
			}
			if reason != "" {
				r.intent.MarketReturn = false
				r.returning = true
				w.recordAIProfile(e.aiActor, "补给", reason)
			}
		}
		if r.trainingSteps > 0 && !w.aiActors.adaptiveTraining {
			if r.lastProgress.IsZero() {
				r.lastProgress = now
			} else if now.Sub(r.lastProgress) >= 20*time.Minute {
				r.review = "在练级区很久没有经验进展"
				r.lastProgress = now
				r.returning = true
			}
		}
	}
	if w.aiActors.adaptiveTraining && (w.packResidentQuestEquipment(e) || w.useResidentBlessing(e) || w.equipResidentLoot(e) || w.prepareResidentPetGear(e)) {
		return true
	}
	if w.aiActors.adaptiveTraining && w.residentNeedsTrainingPetClinic(e) {
		w.rememberResidentFordeFailure(e)
		r.returning, r.clinicVisited = true, false
		w.recordAIProfile(e.aiActor, "补给", "回医院治疗战宠，再评估后续行程")
		w.saveAIActor(e)
	}

	if w.aiActors.adaptiveTraining && w.stepResidentPetCare(e) {
		return true
	}
	if w.aiActors.adaptiveTraining && recoverHP &&
		(e.floor == r.circuit.villageFloor || e.floor == r.circuit.homeFloor) {
		if cost, found := w.residentHPTreatmentCost(e); found && e.char.Gold >= cost {
			r.returning, r.clinicVisited = true, false
		}
	}
	if residentShopInterior(e) && w.residentClinicBeforeMarket(e) {
		return false
	}
	if (e.floor == r.circuit.marketFloor && w.sellResidentHomeSupply(e)) ||
		((e.floor == r.circuit.gearShopFloor || e.floor == r.circuit.accessoryShopFloor) && w.sellResidentGear(e)) {
		return true
	}
	if residentShopInterior(e) && e.floor != r.circuit.petShopFloor && w.sellResidentJunk(e) || w.dropResidentTownJunk(e) {
		return true
	}
	if e.floor == r.circuit.petShopFloor && w.sellResidentPet(e) {
		return true
	}
	return w.shopAIActor(e)
}

func (w *World) prepareResidentFieldRecovery(e *entity, hp int, recoverHP, depleted, preparing bool) bool {
	if w.aiActors.adaptiveTraining && w.residentFieldSpirit(e, hp, preparing) {
		return true
	}
	if recoverHP || depleted {
		if slot := w.residentRecoverySlot(e, recoverHP, false); slot >= 0 {
			def := w.itemDef(e.inv[slot])
			before := e.char.HP
			w.useRecoveryField(e, e, slot, def, nil)
			if recoverHP && residentMeat(def) {
				after := e.char.HP
				if after < 0 {
					after = hp
				}
				if after > before {
					w.sysMsg(e, fmt.Sprintf("经济：吃%s，恢复%d点耐久。", def.Name, after-before), colorWhite)
				}
			}
			return true
		}
		if depleted && recoverHP {
			if slot := w.residentRecoverySlot(e, false, false); slot >= 0 {
				w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
				return true
			}
		}
	}
	return preparing && !recoverHP && w.recoverResidentFieldPet(e)
}

func (w *World) residentNeedsClinic(e *entity) bool {
	hp, mp := w.maxHPMP(e)
	return (e.char.HP >= 0 && e.char.HP < hp) || e.char.MP < mp || w.petsHurt(e)
}

// On the way home, avoid an MP-only detour the nurse would decline
// under the resident's own reserve rule. Requote on every return so a
// market sale can fund the visit. HP and free pet care keep priority.
func (w *World) residentReturnNeedsClinic(e *entity) bool {
	if !w.aiActors.adaptiveTraining {
		return w.residentNeedsClinic(e)
	}
	hp, mp := w.residentClinicNeeds(e)
	if hp || w.petsHurt(e) {
		return true
	}
	if !mp {
		return false
	}
	nurse := w.careNurse(e.aiActor.resident.circuit)
	return nurse != nil && !w.residentReservesMPFee(e, nurse)
}

// residentClinicNeeds is what the resident's own rule wants treated at the
// nurse, before asking what it can pay for. HP always counts. MP counts for
// a plain resident whenever it is short; an adaptive resident only needs MP
// when it is under 40% and a healing spirit would use it.
func (w *World) residentClinicNeeds(e *entity) (health, energy bool) {
	hp, mp := w.maxHPMP(e)
	health, energy = e.char.HP >= 0 && e.char.HP < hp, e.char.MP < mp
	// On a fare-bound final-sale detour, request only the free pet
	// treatment while the character is already fit to travel.
	if isResident(e) && e.floor == fishingClinic && w.aiActors.adaptiveTraining && decisionHP(e.char.HP, hp) >= 80 && w.petsHurt(e) {
		r := e.aiActor.resident
		if w.now().Before(r.gateForageUntil) && w.gateFareMatches(e, r.gateFare) &&
			w.residentQuestTravelPet(e) < 0 && w.surplusCoveringFare(e, r.gateFare.Target) > 0 {
			health = false
		}
	}
	if w.aiActors.adaptiveTraining {
		energy = energy && e.char.MP*5 < mp*2 && w.residentHasHealingSpirit(e)
		if w.reservedMarefiaFordTrip(e) && e.char.MP >= 0 && e.char.MP*2 < mp {
			energy = true
		}
	}
	return health, energy
}

func (w *World) residentReservesMPFee(e, nurse *entity) bool {
	return w.aiActors.adaptiveTraining && w.residentDiscretionaryGold(e) < 2*healerCost(e, nurse, false, true)
}

func (w *World) residentClinicTreatment(e, nurse *entity) (health, energy bool) {
	health, energy = w.residentClinicNeeds(e)
	energy = energy && !w.residentReservesMPFee(e, nurse)
	if (health || energy) && e.char.Gold >= healerCost(e, nurse, health, energy) {
		return health, energy
	}
	return w.aiActors.adaptiveTraining && health && e.char.Gold >= healerCost(e, nurse, true, false), false
}

func (w *World) residentClinic(e *entity) {
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.npc.Function != "WindowHealer" || !nearDialogueNPC(e, n) || chebyshev(e, n) > healerRange(n) {
			continue
		}
		health, energy := w.residentClinicTreatment(e, n)
		w.residentClinicAt(e, n, health, energy)
		return
	}
}

// Keep the NPC used for a quoted treatment through the actual payment.
func (w *World) residentClinicAt(e, n *entity, healHealth, healEnergy bool) {
	if n == nil || n.npc == nil || n.npc.Function != "WindowHealer" || !nearDialogueNPC(e, n) || chebyshev(e, n) > healerRange(n) {
		return
	}
	if w.residentNeedsClinic(e) {
		hp, _ := w.maxHPMP(e)
		oldHP, oldGold := e.char.HP, e.char.Gold
		if healHealth || healEnergy {
			choice := healAll
			switch {
			case !healEnergy:
				choice = healHP
			case !healHealth:
				choice = healMP
			}
			w.face(e, n)
			w.healerReply(e, n, choice, BtnYes, "")
			e.window = nil
		}
		if w.aiActors.adaptiveTraining && w.petsHurt(e) {
			w.face(e, n)
			w.healerReply(e, n, healStart, 0, "6")
			e.window = nil
			w.recordAIProfile(e.aiActor, "补给", "在医院使用免费宠物回复")
			w.saveAIActor(e)
		}
		if oldHP >= 0 && oldHP < hp && (e.char.HP < 0 || e.char.HP > oldHP) {
			if credit := &e.aiActor.resident.credit; oldGold > e.char.Gold && credit.Principal > 0 && !credit.Relay && credit.Purpose == "" {
				credit.Used = true
			}
			w.recordAIProfile(e.aiActor, "治疗", fmt.Sprintf("在%s治疗耐久，实付 %d 石币", n.name, oldGold-e.char.Gold))
			w.saveAIActor(e)
		}
	}
}

func residentFullBag(e *entity) bool {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			return false
		}
	}
	return true
}

func (goal aiWaypoint) reached(x, y int) bool {
	dx, dy := abs(goal.x-x), abs(goal.y-y)
	distance := max(dx, dy)
	return distance <= goal.radius && (!goal.counter || distance <= 1 || dx == 0 || dy == 0 || dx == dy)
}

func (w *World) residentTrain(e *entity, anchor aiWaypoint) {
	if w.game.Battle == nil {
		return
	}
	trial := &e.aiActor.resident.training
	area := -1
	if !trial.start.IsZero() {
		area = trial.area
	}
	w.walkResidentPracticeArea(e, anchor, area)
}

func (w *World) walkResidentPracticeArea(e *entity, anchor aiWaypoint, area int) {
	if w.walkResidentEncounterArea(e, anchor, area) {
		return
	}
	// A shore or fence can split an encounter rectangle. The monsters on
	// the resident's side are the same, so use the reachable part.
	if here := w.game.Battle.AreaAt(e.floor, e.x, e.y); here != nil && here.Index == area &&
		len(w.aiResidentPath(e, anchor)) == 0 &&
		w.walkResidentEncounterArea(e, aiWaypoint{x: e.x, y: e.y}, area) {
		return
	}
	w.walkAIResident(e, anchor)
}

func (w *World) walkResidentEncounterArea(e *entity, anchor aiWaypoint, area int) bool {
	start := w.rnd.IntN(len(MOVE))
	for i := range MOVE {
		dir := (start + i) % len(MOVE)
		x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
		a := w.game.Battle.AreaAt(e.floor, x, y)
		if max(abs(x-anchor.x), abs(y-anchor.y)) <= 5 && a != nil && a.ProbMax > 0 &&
			(area < 0 || a.Index == area) && w.residentCanStep(e, x, y) {
			w.movePlayer(e, e.x, e.y, dir)
			return true
		}
	}
	return false
}

func residentShopInterior(e *entity) bool {
	circuit := e.aiActor.resident.circuit
	return e.floor == circuit.marketFloor || e.floor == circuit.petShopFloor || e.floor == circuit.gearShopFloor || e.floor == circuit.accessoryShopFloor
}

func (w *World) residentCanStep(e *entity, x, y int) bool {
	return w.residentWalkable(e, x, y) && w.game.Tiles.ClearStepSides(w.game.Floors[e.floor], e.x, e.y, x, y)
}

func (w *World) residentWalkable(e *entity, x, y int) bool {
	return w.residentWalkTile(e, x, y, false)
}

func (w *World) residentWalkTile(e *entity, x, y int, transit bool) bool {
	return w.aiWalkTile(e.floor, x, y, transit, w.aiActors.adaptiveTraining || residentShopInterior(e))
}

func (w *World) walkAIResident(e *entity, goal aiWaypoint) {
	w.walkAIResidentWithWarp(e, goal, nil)
}

// A script must advance past the exit before its new position and
// checkpoint are serialized together. Other walks have no cursor.
func (w *World) walkAIResidentWithWarp(e *entity, goal aiWaypoint, beforeSave func()) {
	r := e.aiActor.resident
	// Public shop doors can place arrivals on the very tile that returns them.
	// Walking off and back on lets the normal movement code activate it.
	if goal.exitFloor != 0 && goal.reached(e.x, e.y) {
		if warp, ok := w.game.WarpAt(e.floor, e.x, e.y); ok && w.waypointExit(e, warp, goal) {
			for dir, move := range MOVE {
				if w.residentCanStep(e, e.x+move[0], e.y+move[1]) {
					r.path = nil
					w.movePlayer(e, e.x, e.y, dir)
					return
				}
			}
		}
	}
	if goal != r.destination || e.floor != r.pathFloor || e.x != r.pathX || e.y != r.pathY {
		r.destination, r.path = goal, nil
		r.blockedWalk = 0
	}
	if len(r.path) == 0 {
		r.path = w.aiResidentPath(e, goal)
	}
	if len(r.path) == 0 {
		e.aiActor.nextStep = w.now().Add(5 * time.Second)
		w.noteResidentNoPath(e, goal)
		return
	}
	r.blockedWalk = 0
	if !r.returning && (e.floor == r.circuit.villageFloor || e.floor == fishingOutskirts) {
		w.considerResidentPass(e)
	}
	dir := r.path[0]
	x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
	wp, warp := w.game.WarpAt(e.floor, x, y)
	if !w.game.Tiles.ClearStepSides(w.game.Floors[e.floor], e.x, e.y, x, y) ||
		w.blockedByGround(e.floor, x, y) || (!warp && !w.residentWalkTile(e, x, y, len(r.path) > 1)) ||
		(warp && (!goal.reached(x, y) || !w.waypointExit(e, wp, goal))) {
		r.path = nil
		return
	}
	floor := e.floor
	w.movePlayer(e, e.x, e.y, dir)
	r.path = r.path[1:]
	r.pathFloor, r.pathX, r.pathY = floor, x, y
	if e.floor != floor {
		if beforeSave != nil {
			beforeSave()
		}
		if floor == fishingVillage && e.floor == fishingOutskirts && r.script != nil &&
			r.training.gateBounces > 0 && w.now().Before(r.training.gateRecheck) {
			for _, exit := range fishingCircuit.leaveVillage {
				if x == exit.x && y == exit.y {
					r.training.gateScriptID = r.script.entryID
					r.script.crossedHeldGate = true
					break
				}
			}
		}
		w.saveAIActor(e)
	}
}

func (w *World) resetResidentAtRecordPoint(e *entity, reason string) {
	island := e.floor == 500
	h := w.elderPos(e)
	f := w.game.Floors[h.Floor]
	if f == nil || e.floor == h.Floor && e.x == h.X && e.y == h.Y ||
		!w.game.Tiles.Walkable(f, h.X, h.Y) || !w.returnHome(e) {
		return
	}
	r := e.aiActor.resident
	r.path, r.destination, r.blockedWalk = nil, aiWaypoint{}, 0
	if island && r.heroSlotMiss && e.floor != 500 {
		// Use the existing failure memory, separate from the fee cooldown.
		r.nativeRouteFees[heroSlotRecallKey] = w.now().Add(residentScriptFailMemory)
	}
	w.recordAIProfile(e.aiActor, "路线恢复", reason)
	w.saveAIActor(e)
}

// During the fixed year-beast campaign, discard the demonstrated route pass
// or any original-rule recall blocker after an impossible quest route is
// abandoned. This never runs during ordinary quest or route execution.
func (w *World) discardResidentYearBeastRecallItems(e *entity) bool {
	r := e.aiActor.resident
	if !w.fixedResidentLeveling(e) || !r.returning || w.residentCampaignYearBeast(e) < 0 ||
		e.busy() || e.party != nil || r.script != nil {
		return false
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		if item == nil {
			continue
		}
		def := w.itemDef(item)
		if item.ID != 2422 && (def == nil || def.Type != data.ItemWares && !def.DropAtLogout) {
			continue
		}
		name := w.itemName(item)
		w.dropItem(e, slot)
		if e.inv[slot] != nil {
			return false
		}
		r.nextTravel = w.now()
		w.recordAIProfile(e.aiActor, "整理背包", "任务路线无法继续，按练宠计划丢弃回记录点禁止携带的"+name)
		w.saveAIActor(e)
		return true
	}
	return false
}

// Plan through ordinary walkable tiles and allow only the expected public exit at the destination.
func (w *World) aiResidentPath(e *entity, goal aiWaypoint) []int {
	path, _ := w.aiResidentPathSource(e, goal)
	return path
}

// Return the source selected by the walker, which may differ from the
// route available when a help request was sent.
func (w *World) aiResidentPathSource(e *entity, goal aiWaypoint) (path []int, learned bool) {
	if path := w.learnedAssistPath(e, goal); len(path) != 0 {
		return path, true
	}
	return w.searchAIResidentPath(e, e.x, e.y, goal, 0), false
}

func (w *World) searchAIResidentPath(e *entity, startX, startY int, goal aiWaypoint, maxSteps int) []int {
	return w.findAIResidentPath(e, startX, startY, goal, maxSteps, true)
}

func (w *World) findAIResidentPath(e *entity, startX, startY int, goal aiWaypoint, maxSteps int, avoidOccupants bool) []int {
	return w.findAIPath(e, startX, startY, goal, maxSteps, avoidOccupants, nil)
}

func (w *World) findAIPath(e *entity, startX, startY int, goal aiWaypoint, maxSteps int, avoidOccupants bool, match func(int, int) bool) []int {
	return w.findAIPathWithin(e, startX, startY, goal, maxSteps, avoidOccupants, match, nil)
}
func (w *World) findAIPathWithin(e *entity, startX, startY int, goal aiWaypoint, maxSteps int, avoidOccupants bool, match, allowed func(int, int) bool) []int {
	f := w.game.Floors[e.floor]
	if f == nil || !f.In(startX, startY) {
		return nil
	}
	search := &w.playerRoutes
	if e.aiActor != nil && w.aiActors != nil {
		search = &w.aiActors.routeSearch
	}
	search.queue = append(search.queue[:0], aiRouteNode{x: startX, y: startY, prev: -1})
	if len(search.seen) < f.W*f.H {
		search.seen = make([]uint32, f.W*f.H)
	}
	search.generation++
	if search.generation == 0 {
		clear(search.seen)
		search.generation = 1
	}
	seen, mark := search.seen, search.generation
	seen[startY*f.W+startX] = mark
	if search.terrain == nil {
		search.terrain = make(map[*data.Floor][]uint8)
	}
	terrain := search.terrain[f]
	if terrain == nil {
		terrain = make([]uint8, f.W*f.H)
		search.terrain[f] = terrain
	}
	sharedResidentPath := w.aiActors != nil && e.aiActor != nil && e.aiActor.resident != nil &&
		(w.aiActors.adaptiveTraining || residentShopInterior(e))
	if avoidOccupants {
		for _, o := range w.floors[e.floor] {
			if o.kind == "item" && (o.ground == nil || !o.ground.blocksWalk) {
				continue
			}
			if o != e && f.In(o.x, o.y) && o.kind != "gold" && !o.hidden() && !o.isAIActorPet() &&
				!(sharedResidentPath && isResident(o)) &&
				!(o.passableVillager() && match == nil && !goal.reached(o.x, o.y)) {
				seen[o.y*f.W+o.x] = mark
			}
		}
	}
	const maxVisited = 22000
	// A blocked tile near the shore should never make a short route search the island.
	local := match == nil && e.floor == fishingOutskirts && max(abs(startX-goal.x), abs(startY-goal.y)) <= 24
	xMin, xMax := min(startX, goal.x)-8, max(startX, goal.x)+8
	yMin, yMax := min(startY, goal.y)-8, max(startY, goal.y)+8
	for i := 0; i < len(search.queue) && i < maxVisited; i++ {
		at := search.queue[i]
		if match == nil && goal.reached(at.x, at.y) || match != nil && match(at.x, at.y) {
			var path []int
			for n := at; n.prev >= 0; n = search.queue[n.prev] {
				path = append(path, n.dir)
			}
			for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
				path[left], path[right] = path[right], path[left]
			}
			return path
		}
		if maxSteps > 0 && at.depth == maxSteps {
			continue
		}
		for dir, offset := range MOVE {
			x, y := at.x+offset[0], at.y+offset[1]
			if !f.In(x, y) || (local && (x < xMin || x > xMax || y < yMin || y > yMax)) {
				continue
			}
			point := y*f.W + x
			if seen[point] == mark || allowed != nil && !allowed(x, y) {
				continue
			}
			if terrain[point] == residentTileUnknown {
				terrain[point] = residentTileBlocked
				if w.game.Tiles.Walkable(f, x, y) {
					terrain[point] = residentTileOpen
					if _, warp := w.game.WarpAt(e.floor, x, y); warp {
						terrain[point] = residentTileWarp
					}
				}
			}
			wantsExit := goal.exitFloor != 0 && goal.reached(x, y)
			switch terrain[point] {
			case residentTileOpen:
				if wantsExit {
					continue
				}
			case residentTileWarp:
				if !wantsExit {
					continue
				}
				wp, _ := w.game.WarpAt(e.floor, x, y)
				if !w.waypointExit(e, wp, goal) {
					continue
				}
			default:
				continue
			}
			if !w.game.Tiles.ClearStepSides(f, at.x, at.y, x, y) {
				continue // Another approach to this tile may still be legal.
			}
			seen[point] = mark
			search.queue = append(search.queue, aiRouteNode{x: x, y: y, prev: i, dir: dir, depth: at.depth + 1})
		}
	}
	return nil
}
